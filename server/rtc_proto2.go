package main

// 휴대폰 채널 규약 2(설계 문서, 검토 반영 1~3).
//
//   - caps: 휴대폰이 rp 채널 첫 메시지로 {"t":"caps","v":["frag1","ping1"]}. 서버는 아는 것만 골라 같은 모양으로 답한다.
//     연결마다 한 번. 옛 휴대폰은 보내지 않으므로 규약 1 그대로다.
//   - frag1: 64KB(rtcBigRes) 넘는 JSON을 'f' · mid(4) · total(4) · off(4) · data(16KB까지)로 나눠 rp로 보낸다.
//     mid는 첫 조각을 보내는 잠금 안에서 1부터 매긴다(휴대폰은 앞보다 큰 mid만 새로 받는다).
//   - ping1: rp-ping(순서 없음·재전송 없음, 0xE2 프레임, pq_ping.go)으로 온 ping에 그 채널로 pong.
//     ping1이면 rp가 오래 조용하지 않게 마지막 rp 보내기 10초 뒤 {"t":"tick"}(휴대폰 rp 30초 상한용).

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

const (
	rtcPingLabel = "rp-ping"
	rtcFragChunk = 16 << 10
	rtcFragHead  = 13 // 'f' + mid(4) + total(4) + off(4)

	rtcTickPoll   = time.Second
	rtcPingFailsN = 3
	// 휴대폰 다시 모으기 상한(위키 규약 2 검토 반영 1): 한 묶음·동시 합 32MB, 동시 8묶음. 서버가 넘기지 않는다
	rtcFragMaxTotal = 32 << 20
	rtcFragMaxOpen  = 8
)

// rtcCaps: 이 서버가 아는 규약 2 낱말(답에 실리는 차례).
var rtcCaps = []string{"frag1", "ping1"}

// rtcTickEvery·rtcTickIdle(나노초): 시험이 줄여 본다. 앞 시험의 tickLoop가 아직 돌 수 있어 atomic.
var rtcTickEvery, rtcTickIdle atomic.Int64

func init() {
	rtcTickEvery.Store(int64(rtcTickPoll))
	rtcTickIdle.Store(int64(10 * time.Second))
}

func (c *rtcConn) onCaps(raw []byte) {
	if c.capsGot.Swap(true) {
		log.Printf("WebRTC %s: caps 두 번째는 무시", c.device)
		return
	}
	var in struct {
		V []string `json:"v"`
	}
	_ = json.Unmarshal(raw, &in)
	asked := map[string]bool{}
	for i, v := range in.V {
		if i >= 16 {
			break
		}
		asked[v] = true
	}
	out := []string{}
	for _, k := range rtcCaps {
		if asked[k] {
			out = append(out, k)
		}
	}
	// 답을 먼저 보내고 켠다: 휴대폰이 caps 답보다 'f'를 먼저 받지 않게(같은 rp 순서)
	_ = c.send(jsonBytes(map[string]any{"t": "caps", "v": out}), true)
	for _, k := range out {
		switch k {
		case "frag1":
			c.frag1.Store(true)
		case "ping1":
			c.ping1.Store(true)
			go c.tickLoop()
		}
	}
	log.Printf("WebRTC %s: caps %v", c.device, out)
}

func jsonBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// sendMsg: JSON 한 메시지. frag1이고 64KB를 넘으면 조각으로, 아니면 한 메시지로.
func (c *rtcConn) sendMsg(b []byte) error {
	if len(b) <= rtcBigRes || !c.frag1.Load() || b[0] != '{' { // 휴대폰은 다 모은 것이 '{'가 아니면 위반으로 본다
		return c.send(b, true)
	}
	return c.sendFrags(b)
}

var errFragTooBig = errors.New("조각낼 메시지가 32MB를 넘음")

// fragAcquire: 열린 묶음 8개·total 합 32MB 안에 자리가 날 때까지 기다려 예약한다(mid를 매기기 전에). 닫히면 그만둔다.
func (c *rtcConn) fragAcquire(total int) error {
	if total > rtcFragMaxTotal {
		return errFragTooBig
	}
	for {
		c.fragMu.Lock()
		if c.fragOpen < rtcFragMaxOpen && c.fragSum+total <= rtcFragMaxTotal {
			c.fragOpen++
			c.fragSum += total
			c.fragMu.Unlock()
			return nil
		}
		c.fragMu.Unlock()
		if c.closed.Load() {
			return errors.New("연결 닫힘")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (c *rtcConn) fragRelease(total int) {
	c.fragMu.Lock()
	c.fragOpen--
	c.fragSum -= total
	c.fragMu.Unlock()
}

// sendFrags: 'f' 조각들. 조각마다 waitBuf(256KB)를 거치고 잠금을 놓으므로 그 사이에 다른 메시지가 끼어든다.
// 마지막 조각을 넘긴 뒤에 자리를 내놓는다: rp가 순서 채널이라 휴대폰이 그 묶음을 다 모은 뒤에 다음 묶음의 첫 조각을 본다.
func (c *rtcConn) sendFrags(b []byte) error {
	if err := c.fragAcquire(len(b)); err != nil {
		return err
	}
	defer c.fragRelease(len(b))
	total := uint32(len(b))
	var mid uint32
	off := 0
	// 조각을 하나라도 보낸 뒤 그만두면 휴대폰에 그 묶음이 열린 채 남는다(상한을 먹는다). 닫힘이 아니면 끊어 다시 붙게(⑥ nit ①)
	stop := func(err error) error {
		if off > 0 && !c.closed.Load() {
			log.Printf("WebRTC %s: 조각 mid %d를 %d/%d바이트에서 그만둠(%v) → 끊음", c.device, mid, off, total, err)
			go c.close()
		}
		return err
	}
	for off < len(b) {
		if err := c.waitBuf(context.Background()); err != nil {
			return stop(err)
		}
		n := min(len(b)-off, rtcFragChunk)
		o := off
		err := c.sendBuild(rtcFragHead+n, func() []byte {
			if mid == 0 { // 첫 조각: 보내는 차례대로 번호(잠금 안)
				mid = c.mid.Add(1)
			}
			f := make([]byte, 0, rtcFragHead+n)
			f = append(f, 'f')
			f = binary.BigEndian.AppendUint32(f, mid)
			f = binary.BigEndian.AppendUint32(f, total)
			f = binary.BigEndian.AppendUint32(f, uint32(o))
			return append(f, b[o:o+n]...)
		})
		if err != nil {
			return stop(err)
		}
		off += n
	}
	return nil
}

// onPing: rp-ping 프레임. ping1이 아니면 버린다. 오류는 끊지 않고 세며, 3번이면 ping1을 끈다.
func (c *rtcConn) onPing(m webrtc.DataChannelMessage) {
	if !c.personalTURN && c.relay.Load() && c.r != nil && c.r.relay != nil {
		c.r.relay.add(context.Background(), len(m.Data), false)
	}
	p := c.pq.Load()
	if p == nil || p.ping == nil || !c.ping1.Load() || m.IsString {
		return
	}
	pt, err := p.ping.open(m.Data)
	if errors.Is(err, errPingOld) {
		return
	}
	if err != nil {
		if c.pingFails.Add(1) >= rtcPingFailsN {
			c.pingOff("decrypt3")
		}
		return
	}
	var msg struct {
		T  string  `json:"t"`
		TS float64 `json:"ts"`
	}
	if json.Unmarshal(pt, &msg) != nil || msg.T != "ping" {
		return
	}
	_ = c.sendPing(jsonBytes(map[string]any{"t": "pong", "ts": msg.TS}))
}

// sendPing: rp-ping으로 한 메시지(pong). 채널이 없거나 ping1이 꺼졌으면 보내지 않는다.
func (c *rtcConn) sendPing(b []byte) error {
	p := c.pq.Load()
	if p == nil || p.ping == nil || !c.ping1.Load() {
		return errors.New("ping1 아님")
	}
	f, err := p.ping.seal(b)
	if err != nil {
		c.pingOff("seq")
		return err
	}
	if c.pingSink != nil {
		c.pingSink(f)
		return nil
	}
	dc := c.pingDC.Load()
	if dc == nil {
		return errors.New("rp-ping 없음")
	}
	return dc.Send(f)
}

// pingOff: ping1을 끈다(휴대폰은 rp-ping이 닫히거나 pong이 없으면 rp ping으로 돌아간다). 연결은 그대로.
func (c *rtcConn) pingOff(why string) {
	if c.ping1.Swap(false) {
		log.Printf("WebRTC %s: ping-ch off %s", c.device, why)
	}
}

// tickLoop: ping1인 동안, rp로 10초 넘게 보낸 것이 없으면 {"t":"tick"}.
func (c *rtcConn) tickLoop() {
	for {
		time.Sleep(time.Duration(rtcTickEvery.Load()))
		if c.closed.Load() || !c.ping1.Load() {
			return
		}
		if time.Since(time.Unix(0, c.lastSend.Load())) >= time.Duration(rtcTickIdle.Load()) {
			_ = c.send([]byte(`{"t":"tick"}`), true)
		}
	}
}
