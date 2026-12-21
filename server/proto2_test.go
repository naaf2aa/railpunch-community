package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// p2Conn: sink로 rp 평문을, pingSink로 rp-ping 봉한 프레임을 모으는 시험 연결. 휴대폰 쪽 ping 키도 돌려준다.
type p2Conn struct {
	c     *rtcConn
	mu    sync.Mutex
	rp    [][]byte
	pings [][]byte
	phone *pingChan // 휴대폰: 보내기 phone->mac, 받기 mac->phone
}

func newP2Conn(t *testing.T) *p2Conn {
	t.Helper()
	ssK, ssX := seqBytes(32, 1), seqBytes(32, 2)
	pm, mp, _ := pqDerive(ssK, ssX, "o", "a")
	ppm, pmp, _ := pqDeriveInfo(ssK, ssX, "o", "a", pqInfoPingPM, pqInfoPingMP)
	pc, _ := newPQChan(mp, pm)
	pc.ping, _ = newPingChan(append([]byte(nil), pmp...), append([]byte(nil), ppm...))
	phone, _ := newPingChan(ppm, pmp)
	p := &p2Conn{phone: phone}
	p.c = &rtcConn{device: "p1", subs: map[string]context.CancelFunc{}, sink: func(b []byte) {
		p.mu.Lock()
		p.rp = append(p.rp, b)
		p.mu.Unlock()
	}, pingSink: func(b []byte) {
		p.mu.Lock()
		p.pings = append(p.pings, b)
		p.mu.Unlock()
	}}
	p.c.pq.Store(pc)
	t.Cleanup(func() { p.c.closed.Store(true) })
	return p
}

func (p *p2Conn) take() (rp, pings [][]byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rp, pings = p.rp, p.pings
	p.rp, p.pings = nil, nil
	return
}

func (p *p2Conn) caps(v ...string) {
	b, _ := json.Marshal(map[string]any{"t": "caps", "v": v})
	p.c.onCaps(b)
}

func bigJSON(n int) []byte {
	b, _ := json.Marshal(map[string]any{"t": "res", "id": 9, "body": strings.Repeat("가", n/3)})
	return b
}

// caps: 아는 것만 골라 답하고, 답이 켜기보다 먼저 나가며, 두 번째는 무시. 옛 휴대폰(caps 없음)은 조각 없음.
func TestProto2Caps(t *testing.T) {
	p := newP2Conn(t)
	big := bigJSON(100 << 10)
	_ = p.c.sendMsg(big)
	if rp, _ := p.take(); len(rp) != 1 || rp[0][0] != '{' {
		t.Fatalf("caps 전에는 한 메시지: %d", len(rp))
	}
	p.caps("ping1", "zzz", "frag1")
	rp, _ := p.take()
	if len(rp) != 1 || string(rp[0]) != `{"t":"caps","v":["frag1","ping1"]}` || !p.c.frag1.Load() || !p.c.ping1.Load() {
		t.Fatalf("caps 답: %q frag %v ping %v", rp, p.c.frag1.Load(), p.c.ping1.Load())
	}
	p.c.pingOff("시험")
	p.caps("frag1")
	if rp, _ := p.take(); len(rp) != 0 || p.c.ping1.Load() {
		t.Fatalf("두 번째 caps가 답함·켬: %q", rp)
	}
	q := newP2Conn(t)
	q.caps()
	if rp, _ := q.take(); len(rp) != 1 || string(rp[0]) != `{"t":"caps","v":[]}` || q.c.frag1.Load() || q.c.ping1.Load() {
		t.Fatalf("빈 caps: %q", rp)
	}
	_ = q.c.sendMsg(big)
	if rp, _ := q.take(); len(rp) != 1 || rp[0][0] != '{' {
		t.Fatal("frag1 없이 조각냄")
	}
}

// frag1: 64KB 넘는 것만 16KB 'f'로, 머리가 벡터 FragSplit과 같고, 휴대폰 기준 구현(fragAsm)이 원래대로 모은다.
func TestProto2FragSplit(t *testing.T) {
	p := newP2Conn(t)
	p.caps("frag1")
	p.take()
	small, _ := json.Marshal(map[string]any{"t": "res", "body": strings.Repeat("a", rtcBigRes-len(`{"body":"","t":"res"}`))})
	if len(small) != rtcBigRes {
		t.Fatalf("시험 준비: %d", len(small))
	}
	_ = p.c.sendMsg(small)
	if rp, _ := p.take(); len(rp) != 1 || rp[0][0] != '{' {
		t.Fatal("정확히 64KB를 조각냄")
	}
	v := genPhoneVectors(t)
	for i, sp := range v.FragSplit {
		b, _ := json.Marshal(map[string]any{"t": "res", "body": strings.Repeat("b", sp.Size-len(`{"body":"","t":"res"}`))})
		_ = p.c.sendMsg(b)
		rp, _ := p.take()
		var a fragAsm
		var got []vecFragHead
		var out []byte
		for _, f := range rp {
			if len(f) < rtcFragHead || f[0] != 'f' {
				t.Fatalf("%d: 조각 아님 %q", sp.Size, f[:min(len(f), 20)])
			}
			got = append(got, vecFragHead{int(binary.BigEndian.Uint32(f[1:5])), int(binary.BigEndian.Uint32(f[5:9])), int(binary.BigEndian.Uint32(f[9:13])), len(f) - rtcFragHead})
			o, bad := a.push(f)
			if bad != "" {
				t.Fatalf("%d: 서버 조각이 위반 %s", sp.Size, bad)
			}
			if o != nil {
				out = o
			}
		}
		for j := range sp.Frags {
			sp.Frags[j].Mid = i + 1
		}
		if fmt.Sprint(got) != fmt.Sprint(sp.Frags) || string(out) != string(b) {
			t.Fatalf("%d: 머리 %v 바람 %v, 모은 것 같음 %v", sp.Size, got, sp.Frags, string(out) == string(b))
		}
	}
}

// 두 큰 메시지를 동시에: 조각이 섞여도 mid는 첫 조각 차례대로 커지고(휴대폰 mid-order 위반 없음), 사이에 작은 메시지가 낀다.
func TestProto2FragInterleave(t *testing.T) {
	p := newP2Conn(t)
	p.caps("frag1")
	p.take()
	var gate atomic.Int32 // 조각마다 잠깐 쉬어 섞이게
	p.c.bufTest = func() uint64 {
		if gate.Add(1)%3 == 0 {
			time.Sleep(time.Millisecond)
		}
		return 0
	}
	a, b := bigJSON(300<<10), bigJSON(200<<10)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%4 == 0 {
				_ = p.c.sendMsg(a)
			} else if i%4 == 1 {
				_ = p.c.sendMsg(b)
			} else {
				p.c.sendJSON(map[string]any{"t": "pong", "ts": i})
			}
		}()
	}
	wg.Wait()
	rp, _ := p.take()
	var asm fragAsm
	full, small, mixed := 0, 0, false
	lastMid := uint32(0)
	for i, f := range rp {
		if f[0] == 'f' && i > 0 && rp[i-1][0] == 'f' && binary.BigEndian.Uint32(rp[i-1][1:5]) != binary.BigEndian.Uint32(f[1:5]) {
			mixed = true
		}
		if f[0] == 'f' && binary.BigEndian.Uint32(f[9:13]) == 0 {
			m := binary.BigEndian.Uint32(f[1:5])
			if m <= lastMid {
				t.Fatalf("mid 차례 어긋남: %d 뒤 %d", lastMid, m)
			}
			lastMid = m
		}
		o, bad := asm.push(f)
		if bad != "" {
			t.Fatalf("휴대폰 기준 구현 위반: %s", bad)
		}
		if o != nil {
			if strings.Contains(string(o), `"pong"`) {
				small++
			} else if string(o) == string(a) || string(o) == string(b) {
				full++
			} else {
				t.Fatal("모은 것이 다름")
			}
		}
	}
	if full != 4 || small != 4 || lastMid != 4 {
		t.Fatalf("큰 것 %d·작은 것 %d·mid %d", full, small, lastMid)
	}
	if !mixed {
		t.Log("조각이 섞이지 않았음(스케줄에 따라 그럴 수 있음)")
	}
}

// 조각도 256KB 대기를 지나고, 기다리는 중 연결이 닫히면 남은 조각을 버리고 그만둔다.
func TestProto2FragWaitAndClose(t *testing.T) {
	p := newP2Conn(t)
	p.caps("frag1")
	p.take()
	var buf atomic.Uint64
	p.c.bufTest = buf.Load
	buf.Store(rtcBufHigh + 1)
	done := make(chan error, 1)
	go func() { done <- p.c.sendMsg(bigJSON(100 << 10)) }()
	time.Sleep(100 * time.Millisecond)
	if rp, _ := p.take(); len(rp) != 0 {
		t.Fatalf("버퍼가 찼는데 조각 %d", len(rp))
	}
	p.c.closed.Store(true)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("닫혔는데 nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("닫혀도 기다림")
	}
}

// ping1: rp-ping으로 온 ping에 rp-ping pong(휴대폰이 열 수 있는 0xE2). ping1 전·되풀이는 버리고, 복호 실패 3번이면 끈다.
func TestProto2Ping(t *testing.T) {
	p := newP2Conn(t)
	ping := func(ts float64) []byte {
		f, _ := p.phone.seal([]byte(fmt.Sprintf(`{"t":"ping","ts":%v}`, ts)))
		return f
	}
	msg := func(f []byte) webrtc.DataChannelMessage { return webrtc.DataChannelMessage{Data: f} }
	p.c.onPing(msg(ping(1)))
	if _, pings := p.take(); len(pings) != 0 {
		t.Fatal("ping1 전에 pong")
	}
	p.caps("ping1")
	p.take()
	f2 := ping(2.5)
	p.c.onPing(msg(f2))
	_, pings := p.take()
	if len(pings) != 1 || pings[0][0] != pingFrameTag {
		t.Fatalf("pong 없음: %d", len(pings))
	}
	pt, err := p.phone.open(pings[0])
	if err != nil || string(pt) != `{"t":"pong","ts":2.5}` {
		t.Fatalf("pong: %q %v", pt, err)
	}
	p.c.onPing(msg(f2)) // 되풀이: 버리기만(실패로 세지 않음)
	p.c.onPing(msg(f2))
	p.c.onPing(msg(f2))
	if _, pings := p.take(); len(pings) != 0 || !p.c.ping1.Load() || p.c.pingFails.Load() != 0 {
		t.Fatalf("되풀이에 pong %d·ping1 %v·실패 %d", len(pings), p.c.ping1.Load(), p.c.pingFails.Load())
	}
	p.c.onPing(webrtc.DataChannelMessage{Data: []byte(`{"t":"ping"}`), IsString: true}) // 글자 메시지는 세지도 않는다
	bad := ping(3)
	bad[len(bad)-1] ^= 1
	p.c.onPing(msg(bad))
	p.c.onPing(msg([]byte{0xE1, 1, 2}))
	if !p.c.ping1.Load() {
		t.Fatal("실패 2번에 꺼짐")
	}
	p.c.onPing(msg(ping(4))) // 정상은 계속 답한다
	if _, pings := p.take(); len(pings) != 1 {
		t.Fatal("실패 뒤 정상 ping에 답 없음")
	}
	bad6 := ping(6) // 새 seq로 실패(이미 받은 seq보다 작은 실패 프레임은 「old」로 세지 않는다)
	bad6[len(bad6)-1] ^= 1
	p.c.onPing(msg(bad))
	if p.c.pingFails.Load() != 2 {
		t.Fatalf("작은 seq 실패 프레임을 셈: %d", p.c.pingFails.Load())
	}
	p.c.onPing(msg(bad6))
	if p.c.ping1.Load() {
		t.Fatal("실패 3번에도 켜짐")
	}
	p.c.onPing(msg(ping(7)))
	if _, pings := p.take(); len(pings) != 0 {
		t.Fatal("꺼진 뒤 pong")
	}
}

// tick: ping1일 때만, rp로 10초 넘게 보낸 것이 없을 때만. ping1이 꺼지면 멈춘다.
func TestProto2Tick(t *testing.T) {
	oe, oi := rtcTickEvery.Load(), rtcTickIdle.Load()
	rtcTickEvery.Store(int64(5 * time.Millisecond))
	rtcTickIdle.Store(int64(100 * time.Millisecond))
	t.Cleanup(func() { rtcTickEvery.Store(oe); rtcTickIdle.Store(oi) })
	ticks := func(rp [][]byte) int {
		n := 0
		for _, f := range rp {
			if string(f) == `{"t":"tick"}` {
				n++
			}
		}
		return n
	}
	q := newP2Conn(t) // ping1 아님: tick 없음
	q.caps("frag1")
	time.Sleep(300 * time.Millisecond)
	if rp, _ := q.take(); ticks(rp) != 0 {
		t.Fatal("ping1 아닌데 tick")
	}
	p := newP2Conn(t)
	p.caps("ping1")
	stop := make(chan struct{})
	go func() { // 출력이 흐르는 동안(30ms마다 보냄)은 tick 없음
		for {
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
				_ = p.c.send([]byte{'o', 0}, false)
			}
		}
	}()
	time.Sleep(300 * time.Millisecond)
	close(stop)
	if rp, _ := p.take(); ticks(rp) != 0 {
		t.Fatalf("보내는 중인데 tick %d", ticks(rp))
	}
	time.Sleep(350 * time.Millisecond) // 조용하면 100ms마다
	rp, _ := p.take()
	if n := ticks(rp); n < 2 || n > 4 {
		t.Fatalf("조용할 때 tick %d", n)
	}
	p.c.pingOff("시험")
	time.Sleep(30 * time.Millisecond)
	p.take()
	time.Sleep(300 * time.Millisecond)
	if rp, _ := p.take(); ticks(rp) != 0 {
		t.Fatal("ping1 꺼진 뒤 tick")
	}
}

// ⑥ 보류 고침: 큰 요청이 동시에 많아도 서버가 휴대폰 상한(열린 묶음 8·합 32MB)을 넘기지 않는다.
func TestProto2FragManyConcurrent(t *testing.T) {
	for range 3 {
		p := newP2Conn(t)
		p.caps("frag1")
		p.take()
		p.c.bufTest = func() uint64 { time.Sleep(200 * time.Microsecond); return 0 }
		big := bigJSON(200 << 10)
		var wg sync.WaitGroup
		for range 12 {
			wg.Add(1)
			go func() { defer wg.Done(); _ = p.c.sendMsg(big) }()
		}
		wg.Wait()
		rp, _ := p.take()
		var asm fragAsm
		done, maxOpen := 0, 0
		for _, f := range rp {
			o, bad := asm.push(f)
			if bad != "" {
				t.Fatalf("휴대폰 기준 구현 위반 %s", bad)
			}
			maxOpen = max(maxOpen, len(asm.open))
			if o != nil {
				done++
			}
		}
		if done != 12 || maxOpen > rtcFragMaxOpen || p.c.fragOpen != 0 || p.c.fragSum != 0 {
			t.Fatalf("다 옴 %d·최대 열림 %d·남은 예약 %d/%d", done, maxOpen, p.c.fragOpen, p.c.fragSum)
		}
	}
}

// 예약: 8묶음째까지 바로, 9번째는 하나가 끝날 때까지 기다림. 합 32MB를 넘으면 기다림, 한 묶음이 32MB를 넘으면 바로 오류, 닫히면 그만둠.
func TestProto2FragAcquire(t *testing.T) {
	c := &rtcConn{device: "p1"}
	waits := func(total int) chan error {
		ch := make(chan error, 1)
		go func() { ch <- c.fragAcquire(total) }()
		return ch
	}
	blocked := func(ch chan error) bool {
		select {
		case <-ch:
			return false
		case <-time.After(60 * time.Millisecond):
			return true
		}
	}
	for range rtcFragMaxOpen {
		if err := c.fragAcquire(100); err != nil {
			t.Fatal(err)
		}
	}
	ninth := waits(100)
	if !blocked(ninth) {
		t.Fatal("9번째가 기다리지 않음")
	}
	c.fragRelease(100)
	if err := <-ninth; err != nil {
		t.Fatalf("자리가 났는데 %v", err)
	}
	for range rtcFragMaxOpen {
		c.fragRelease(100)
	}
	if err := c.fragAcquire(20 << 20); err != nil {
		t.Fatal(err)
	}
	if err := c.fragAcquire(12 << 20); err != nil { // 합 정확히 32MB는 된다
		t.Fatal(err)
	}
	over := waits(1)
	if !blocked(over) {
		t.Fatal("합 32MB를 넘는데 기다리지 않음")
	}
	c.fragRelease(12 << 20)
	if err := <-over; err != nil {
		t.Fatal(err)
	}
	if err := c.fragAcquire(rtcFragMaxTotal + 1); !errors.Is(err, errFragTooBig) {
		t.Fatalf("32MB 넘는 한 묶음: %v", err)
	}
	stuck := waits(20 << 20)
	if !blocked(stuck) {
		t.Fatal("자리 없는데 기다리지 않음")
	}
	c.closed.Store(true)
	select {
	case err := <-stuck:
		if err == nil {
			t.Fatal("닫혔는데 예약됨")
		}
	case <-time.After(time.Second):
		t.Fatal("닫혀도 기다림")
	}
}

// 32MB 넘는 res: frag1 연결이면 같은 id의 413 오류 res(요청이 기다리지 않게), frag1 아니면 예전처럼 한 메시지.
func TestProto2TooLargeRes(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	old := rtcResLog
	rtcResLog = func(f string, a ...any) { mu.Lock(); logs = append(logs, fmt.Sprintf(f, a...)); mu.Unlock() }
	t.Cleanup(func() { rtcResLog = old })
	huge := strings.Repeat("a", rtcFragMaxTotal)
	p := newP2Conn(t)
	p.caps("frag1")
	p.take()
	p.c.sendRes("GET /api/x", 200, map[string]any{"t": "res", "id": 77, "status": 200, "body": huge})
	rp, _ := p.take()
	if len(rp) != 1 || string(rp[0]) != `{"body":{"code":"too-large","error":"응답이 너무 큽니다"},"id":77,"status":413,"t":"res"}` {
		t.Fatalf("413 대신 %d개 %q", len(rp), rp[0][:min(len(rp[0]), 80)])
	}
	mu.Lock()
	if len(logs) != 1 || !strings.Contains(logs[0], "/api/x 200 ") || strings.Contains(logs[0], "token") {
		t.Fatalf("로그: %q", logs)
	}
	mu.Unlock()
	q := newP2Conn(t)
	q.c.sendRes("GET /api/x", 200, map[string]any{"t": "res", "id": 78, "status": 200, "body": huge})
	if rp, _ := q.take(); len(rp) != 1 || len(rp[0]) <= rtcFragMaxTotal {
		t.Fatal("frag1 아닌 연결이 바뀜")
	}
	for deadline := time.Now().Add(2 * time.Second); ; { // 큰 응답 로그 고루틴이 끝나기를 기다린다(rtcResLog를 되돌리기 전에)
		mu.Lock()
		n := len(logs)
		mu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("frag1 아닌 연결의 큰 응답 로그 %d", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ⑥ nit ①: 조각을 하나라도 보낸 뒤 send 오류로 그만두면 연결을 닫는다(휴대폰에 열린 묶음이 남지 않게). 첫 조각 전 오류는 닫지 않는다.
func TestProto2FragStopCloses(t *testing.T) {
	for _, failAt := range []int{0, 2} {
		p := newP2Conn(t)
		p.caps("frag1")
		p.take()
		pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
		p.c.pc = pc
		sent := 0
		sink := p.c.sink
		p.c.sink = func(b []byte) {
			sink(b)
			sent++
			if sent == failAt { // 다음 send부터 sink 없음·채널 없음 → 오류
				p.c.sink = nil
			}
		}
		if failAt == 0 {
			p.c.sink = nil
		}
		err := p.c.sendMsg(bigJSON(200 << 10))
		if err == nil {
			t.Fatalf("%d: 오류 없음", failAt)
		}
		deadline := time.Now().Add(time.Second)
		for !p.c.closed.Load() && failAt > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if failAt == 0 {
			time.Sleep(100 * time.Millisecond) // 닫기는 고루틴이라, 닫히지 않아야 할 때도 잠깐 본다
		}
		if p.c.closed.Load() != (failAt > 0) {
			t.Fatalf("조각 %d개 보낸 뒤 오류: 닫힘 %v", failAt, p.c.closed.Load())
		}
		if p.c.fragOpen != 0 || p.c.fragSum != 0 {
			t.Fatalf("%d: 예약이 남음", failAt)
		}
		_ = pc.Close()
	}
}

// ⑥ nit ②: res가 아닌 sendJSON이 32MB를 넘으면 버리되 로그 한 줄(t·크기만).
func TestProto2TooLargeJSONLogged(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	old := rtcResLog
	rtcResLog = func(f string, a ...any) { mu.Lock(); logs = append(logs, fmt.Sprintf(f, a...)); mu.Unlock() }
	t.Cleanup(func() { rtcResLog = old })
	p := newP2Conn(t)
	p.caps("frag1")
	p.take()
	p.c.sendJSON(map[string]any{"t": "notify", "body": strings.Repeat("S", rtcFragMaxTotal)})
	rp, _ := p.take()
	mu.Lock()
	defer mu.Unlock()
	if len(rp) != 0 || len(logs) != 1 || !strings.Contains(logs[0], "버림(t notify, 32768KB)") || strings.Contains(logs[0], "SSS") {
		t.Fatalf("보냄 %d, 로그 %q", len(rp), logs)
	}
	logs = nil
	p.c.sendJSON(map[string]any{"t": "x", "body": strings.Repeat("S", 100<<10)}) // 32MB 아래는 로그 없이 조각
	if rp, _ := p.take(); len(rp) == 0 || len(logs) != 0 {
		t.Fatalf("보통 큰 것: %d, %q", len(rp), logs)
	}
}
