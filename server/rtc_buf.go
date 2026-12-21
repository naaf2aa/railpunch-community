package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode"
)

// rtcBufHigh: 휴대폰 데이터 채널에 쌓아 둘 최대 바이트. 넘으면 터미널 출력 보내기를 잠깐 멈춘다.
// 1MB였을 때 느린 망(셀룰러)에서 pong·작은 res가 쌓인 출력 뒤에서 5초 넘게 기다려
// 휴대폰이 no-rx로 끊기를 되풀이했다(12/10 검토 iPhone 기록). Mac 사이(peerclient.go)는 그대로 1MB.
const rtcBufHigh = 256 << 10

// rtcBigRes: 이보다 큰 res는 경로 틀·크기·버퍼가 비기까지 걸린 시간을 로그로 남긴다(실제 경로·주소·토큰·본문 없음).
const rtcBigRes = 64 << 10

// rtcBigResMax: 한 연결에서 동시에 지켜볼 큰 res 수. 넘는 것은 로그 없이 보내기만 한다.
const rtcBigResMax = 32

// bigRes: 다 나가기를 지켜보는 큰 res 하나. mark는 이 메시지까지 채널에 넘긴 누적 바이트.
type bigRes struct {
	tag          string
	status, size int
	start        time.Time
	mark         int64
	frag         bool // 규약 2 'f' 조각으로 나감(로그 끝 「, 조각」)
}

// rtcResLog: 큰 res 로그(시험이 바꿔 본다).
var rtcResLog = log.Printf

// buffered: 데이터 채널에 아직 나가지 않고 쌓인 바이트.
func (c *rtcConn) buffered() uint64 {
	if c.bufTest != nil {
		return c.bufTest()
	}
	if c.dc == nil {
		return 0
	}
	return c.dc.BufferedAmount()
}

// waitBuf: 쌓인 양이 rtcBufHigh 아래로 내려갈 때까지 20ms씩 기다린다.
func (c *rtcConn) waitBuf(ctx context.Context) error {
	for c.buffered() > rtcBufHigh {
		if c.closed.Load() {
			return errors.New("연결 닫힘")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return nil
}

// sendRes: res 한 메시지를 보낸다. rtcBigRes보다 크면 다 나갈 때까지 지켜보고 로그를 남긴다.
// tag는 resRouteTag로 만든 경로 틀. 규약 2 frag1 연결이면 16KB 'f' 조각으로 나가고, 로그 끝에 「조각」을 붙인다(마지막 조각까지 다 나간 때를 잰다).
func (c *rtcConn) sendRes(tag string, status int, v any) {
	b, _ := json.Marshal(v)
	if len(b) <= rtcBigRes {
		_ = c.send(b, true)
		return
	}
	start := time.Now()
	if err := c.sendMsg(b); err != nil { // 규약 2 frag1이면 조각으로(rtc_proto2.go)
		if errors.Is(err, errFragTooBig) { // 휴대폰이 모을 수 없는 크기: 요청이 기다리지 않게 오류 res로
			var id any
			if m, ok := v.(map[string]any); ok {
				id = m["id"]
			}
			rtcResLog("WebRTC %s: 큰 응답 %s %d %dKB, 32MB 넘어 413으로 대신함", c.device, tag, status, len(b)>>10)
			_ = c.send(jsonBytes(map[string]any{"t": "res", "id": id, "status": 413, "body": map[string]string{"error": "응답이 너무 큽니다", "code": "too-large"}}), true)
		}
		return
	}
	// sent는 이 연결이 채널에 넘긴 누적 바이트. 「sent − 쌓인 양」이 mark에 닿으면 이 메시지까지 다 나갔다
	r := bigRes{tag: tag, status: status, size: len(b), start: start, mark: c.sent.Load(), frag: c.frag1.Load()}
	c.bigMu.Lock()
	if len(c.bigQ) >= rtcBigResMax {
		c.bigMu.Unlock()
		return
	}
	c.bigQ = append(c.bigQ, r)
	run := !c.bigRun
	c.bigRun = true
	c.bigMu.Unlock()
	if run {
		go c.watchBigRes()
	}
}

// watchBigRes: 연결당 고루틴 하나가 지켜볼 큰 res를 20ms마다 보고, 다 나간 것·닫힘·2분 넘긴 것을 로그로 남긴다.
// 지켜볼 것이 없으면 끝난다(다음 큰 res가 다시 띄운다). 검토 nit ②: 예전에는 큰 res마다 고루틴 하나였다.
func (c *rtcConn) watchBigRes() {
	for {
		out := c.bigRes(time.Now())
		for _, l := range out {
			rtcResLog("%s", l)
		}
		c.bigMu.Lock()
		if len(c.bigQ) == 0 {
			c.bigRun = false
			c.bigMu.Unlock()
			return
		}
		c.bigMu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
}

// bigRes: 지켜볼 것 중 끝난 것을 빼고 그 로그 줄을 돌려준다.
func (c *rtcConn) bigRes(now time.Time) []string {
	done := c.sent.Load() - int64(c.buffered())
	closed := c.closed.Load()
	var out []string
	c.bigMu.Lock()
	defer c.bigMu.Unlock()
	keep := c.bigQ[:0]
	for _, r := range c.bigQ {
		ms := now.Sub(r.start).Milliseconds()
		how := ""
		if r.frag {
			how = ", 조각"
		}
		switch {
		case done >= r.mark:
			out = append(out, fmt.Sprintf("WebRTC %s: 큰 응답 %s %d %dKB, 보내기 시작부터 버퍼 비움까지 %dms%s", c.device, r.tag, r.status, r.size>>10, ms, how))
		case closed || now.Sub(r.start) > 2*time.Minute:
			out = append(out, fmt.Sprintf("WebRTC %s: 큰 응답 %s %d %dKB, %dms 뒤에도 다 나가지 않음(연결 닫힘 또는 2분)%s", c.device, r.tag, r.status, r.size>>10, ms, how))
		default:
			keep = append(keep, r)
		}
	}
	clear(c.bigQ[len(keep):])
	c.bigQ = keep
	return out
}

// resRouteTag: 큰 res 로그에 찍을 것. 실제 경로(노트 제목·세션 번호 같은 경로 변수) 대신 mux가 고른 경로 틀
// (req.Pattern, 예 「GET /api/wiki/{project}/{title}」)만 남긴다(검토 nit ①). 맞는 틀이 없으면 그렇다고만.
func resRouteTag(r *http.Request) string {
	p := r.Pattern
	if p == "" {
		return resPathTag(r.Method) + " (맞는 경로 틀 없음)"
	}
	m, path, ok := strings.Cut(p, " ")
	if !ok {
		m, path = r.Method, p
	}
	return resPathTag(m) + " " + resPathTag(path)
}

// resPathTag: 로그에 찍을 경로. 쿼리(토큰이 실릴 수 있다)를 떼고, 제어 문자·공백은 _로, 80바이트까지.
func resPathTag(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	var b strings.Builder
	for _, r := range p {
		if b.Len() >= 80 {
			b.WriteString("…")
			break
		}
		if unicode.IsPrint(r) && r != ' ' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
