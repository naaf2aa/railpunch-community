package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ③ 쌓인 양이 256KB를 넘으면 출력을 멈추고, 256KB 이하로 내려가면 다시 보낸다(옛 1MB면 300KB에서 보냈다).
func TestRTCBufHighWaits(t *testing.T) {
	var buf atomic.Uint64
	var n atomic.Int32
	c := &rtcConn{device: "p1", sink: func([]byte) { n.Add(1) }, bufTest: buf.Load}
	buf.Store(300 << 10)
	done := make(chan error, 1)
	go func() { done <- c.sendOut(context.Background(), "s1", 10, []byte("0123456789")) }()
	time.Sleep(150 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatalf("300KB 쌓였는데 보냄(%d)", n.Load())
	}
	buf.Store(rtcBufHigh)
	select {
	case err := <-done:
		if err != nil || n.Load() != 1 {
			t.Fatalf("256KB에서 못 보냄: %v %d", err, n.Load())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("256KB로 내려가도 멈춰 있음")
	}
	// 기다리는 중 끊기면(ctx) 그만둔다
	buf.Store(1 << 30)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { done <- c.sendOut(ctx, "s1", 10, []byte("x")) }()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ctx 끝났는데 nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ctx 끝나도 기다림")
	}
}

// ③ 느린 휴대폰: 채널이 조금씩만 비어도 2MB 출력이 끊기지 않고 순서대로 다 가고, 쌓인 양은 256KB+한 조각을 넘지 않는다.
func TestRTCSendOutSlowPhoneCompletes(t *testing.T) {
	var mu sync.Mutex
	var pending, peak uint64
	var got []byte
	var lastEnd uint64
	bad := ""
	c := &rtcConn{device: "p1", bufTest: func() uint64 {
		mu.Lock()
		defer mu.Unlock()
		return pending
	}, sink: func(f []byte) {
		mu.Lock()
		defer mu.Unlock()
		pending += uint64(len(f))
		peak = max(peak, pending)
		if f[0] != 'o' || string(f[2:4]) != "s1" {
			bad = "머리"
		}
		data := f[12:]
		end := binary.BigEndian.Uint64(f[4:12])
		if end != lastEnd+uint64(len(data)) {
			bad = fmt.Sprintf("끝 위치 %d, 앞 %d + %d", end, lastEnd, len(data))
		}
		lastEnd = end
		got = append(got, data...)
	}}
	stop := make(chan struct{})
	defer close(stop)
	go func() { // 5ms에 32KB씩 빠진다(약 6MB/s)
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
			mu.Lock()
			pending -= min(pending, 32<<10)
			mu.Unlock()
		}
	}()
	data := make([]byte, 2<<20)
	for i := range data {
		data[i] = byte(i * 7)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.sendOut(ctx, "s1", int64(len(data)), data); err != nil {
		t.Fatalf("출력이 멈춤: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if bad != "" || string(got) != string(data) || lastEnd != uint64(len(data)) {
		t.Fatalf("출력이 다르다: %s 받은 %d", bad, len(got))
	}
	if peak > rtcBufHigh+16<<10+16 {
		t.Fatalf("쌓인 양 최대 %d", peak)
	}
}

// ④ 64KB가 넘는 res: 다 나간 뒤 경로(쿼리 뗌)·상태·크기·걸린 시간만 로그로. 64KB 이하는 로그 없음.
func TestRTCBigResLog(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	old := rtcResLog
	rtcResLog = func(f string, a ...any) {
		mu.Lock()
		logs = append(logs, fmt.Sprintf(f, a...))
		mu.Unlock()
	}
	t.Cleanup(func() { rtcResLog = old })
	take := func(wait time.Duration) []string {
		deadline := time.Now().Add(wait)
		for {
			mu.Lock()
			out := logs
			mu.Unlock()
			if len(out) > 0 || time.Now().After(deadline) {
				mu.Lock()
				logs = nil
				mu.Unlock()
				return out
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	var pending atomic.Int64
	var frames atomic.Int32
	c := &rtcConn{device: "p1", sink: func(b []byte) { pending.Add(int64(len(b))); frames.Add(1) }, bufTest: func() uint64 { return uint64(pending.Load()) }}
	secret := strings.Repeat("BODYSECRET", 7000) // 70KB
	c.sendRes("GET /api/sessions", 200, map[string]any{"t": "res", "id": 1, "status": 200, "body": secret})
	if frames.Load() != 1 {
		t.Fatalf("한 메시지로 보내지 않음: %d", frames.Load())
	}
	if out := take(150 * time.Millisecond); len(out) != 0 {
		t.Fatalf("아직 버퍼에 있는데 로그: %q", out)
	}
	time.Sleep(50 * time.Millisecond)
	pending.Store(0)
	out := take(2 * time.Second)
	if len(out) != 1 || !strings.Contains(out[0], " GET /api/sessions 200 68KB,") || strings.Contains(out[0], "BODYSECRET") {
		t.Fatalf("큰 응답 로그: %q", out)
	}
	var ms int
	if _, err := fmt.Sscanf(out[0][strings.Index(out[0], "버퍼 비움까지 ")+len("버퍼 비움까지 "):], "%dms", &ms); err != nil || ms < 200 {
		t.Fatalf("걸린 시간 %d (%v): %q", ms, err, out[0])
	}
	// 뒤에 다른 출력이 계속 쌓여도, 이 메시지 몫이 빠지면 로그(쌓인 양이 0이 될 때까지 기다리지 않는다)
	s0 := c.sent.Load()
	c.sendRes("GET /api/projects", 200, map[string]any{"body": secret})
	mine := c.sent.Load() - s0
	_ = c.send(make([]byte, 200<<10), false) // 뒤에 쌓인 터미널 출력
	if out := take(150 * time.Millisecond); len(out) != 0 {
		t.Fatalf("다 나가기 전 로그: %q", out)
	}
	pending.Add(-mine) // 이 응답 몫만 빠짐
	if out := take(time.Second); len(out) != 1 || !strings.Contains(out[0], " /api/projects 200 ") {
		t.Fatalf("뒤에 쌓인 출력 때문에 로그가 안 나옴: %q", out)
	}
	pending.Store(0)
	// 작은 res는 로그 없음
	c.sendRes("GET /api/sessions", 200, map[string]any{"body": strings.Repeat("a", 60<<10)})
	pending.Store(0) // 다 나가도
	if out := take(150 * time.Millisecond); len(out) != 0 {
		t.Fatalf("작은 응답 로그: %q", out)
	}
	// 다 나가기 전에 연결이 닫히면 그렇게 남긴다
	c2 := &rtcConn{device: "p2", sink: func([]byte) {}, bufTest: func() uint64 { return 1 << 30 }}
	c2.sendRes("GET /api/sessions", 200, map[string]any{"body": secret})
	c2.closed.Store(true)
	if out := take(2 * time.Second); len(out) != 1 || !strings.Contains(out[0], "다 나가지 않음") {
		t.Fatalf("닫힌 연결 로그: %q", out)
	}
}

func TestResPathTag(t *testing.T) {
	for in, want := range map[string]string{
		"/api/sessions?token=x":        "/api/sessions",
		"/api/a#frag":                  "/api/a",
		"/api/s/기-01/x":                "/api/s/기-01/x",
		"/api/a\nWebRTC 가짜 줄":          "/api/a_WebRTC_가짜_줄",
		"/" + strings.Repeat("a", 100): "/" + strings.Repeat("a", 79) + "…",
	} {
		if got := resPathTag(in); got != want {
			t.Errorf("%q → %q, 바람 %q", in, got, want)
		}
	}
}

// resLogs: rtcResLog를 바꿔 로그 줄을 모은다. take는 wait 안에 한 줄이라도 오면 모은 것을 비우고 돌려준다.
func resLogs(t *testing.T) func(wait time.Duration) []string {
	var mu sync.Mutex
	var logs []string
	old := rtcResLog
	rtcResLog = func(f string, a ...any) {
		mu.Lock()
		logs = append(logs, fmt.Sprintf(f, a...))
		mu.Unlock()
	}
	t.Cleanup(func() { rtcResLog = old })
	return func(wait time.Duration) []string {
		deadline := time.Now().Add(wait)
		for {
			mu.Lock()
			out := logs
			if len(out) > 0 || time.Now().After(deadline) {
				logs = nil
				mu.Unlock()
				return out
			}
			mu.Unlock()
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// 검토 nit ①: 큰 응답 로그에는 실제 경로(노트 제목·프로젝트·쿼리) 대신 mux 경로 틀만 남는다.
func TestRTCBigResRoutePattern(t *testing.T) {
	take := resLogs(t)
	mux := http.NewServeMux()
	big := strings.Repeat("BODYSECRET", 7000)
	mux.HandleFunc("GET /api/wiki/{project}/{title}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, "{\"body\":%q}", big)
	})
	var pending atomic.Int64
	c := &rtcConn{r: &RTC{s: &Server{mux: mux}}, device: "p1", sink: func(b []byte) { pending.Add(int64(len(b))) }, bufTest: func() uint64 { return uint64(pending.Load()) }}
	c.request(rtcMsg{ID: 1, Method: "GET", Path: "/api/wiki/projSECRET/Note%20TITLESECRET?token=TOKSECRET#x", Lang: "ko"})
	pending.Store(0)
	out := take(2 * time.Second)
	if len(out) != 1 || !strings.Contains(out[0], " GET /api/wiki/{project}/{title} 200 ") {
		t.Fatalf("경로 틀이 아님: %q", out)
	}
	for _, bad := range []string{"projSECRET", "TITLESECRET", "TOKSECRET", "BODYSECRET"} {
		if strings.Contains(out[0], bad) {
			t.Fatalf("%s가 로그에 남음: %q", bad, out[0])
		}
	}
	// 맞는 틀이 없으면(404) 경로를 남기지 않는다. 메서드 칸도 제어 문자를 거른다
	r := httptest.NewRequest("GET", "/api/nothing/SECRETPATH", nil)
	r.Method = "GE\nT"
	if got := resRouteTag(r); got != "GE_T (맞는 경로 틀 없음)" {
		t.Fatalf("틀 없음: %q", got)
	}
	r.Pattern = "/api/plain/{id}" // 메서드 없는 틀
	if got := resRouteTag(r); got != "GE_T /api/plain/{id}" {
		t.Fatalf("메서드 없는 틀: %q", got)
	}
}

// 검토 nit ②: 큰 응답이 여럿이어도 지켜보는 고루틴은 연결당 하나, 다 끝나면 그 고루틴도 끝난다. 32개를 넘으면 로그 없이 보내기만.
func TestRTCBigResOneWatcher(t *testing.T) {
	take := resLogs(t)
	var pending atomic.Int64
	var frames atomic.Int32
	c := &rtcConn{device: "p1", sink: func(b []byte) { pending.Add(int64(len(b))); frames.Add(1) }, bufTest: func() uint64 { return uint64(pending.Load()) }}
	big := map[string]any{"body": strings.Repeat("a", 70<<10)}
	g0 := runtime.NumGoroutine()
	for range 10 {
		c.sendRes("GET /api/x", 200, big)
	}
	c.bigMu.Lock()
	n, run := len(c.bigQ), c.bigRun
	c.bigMu.Unlock()
	if n != 10 || !run {
		t.Fatalf("지켜볼 것 %d개, 도는 중 %v", n, run)
	}
	if d := runtime.NumGoroutine() - g0; d > 2 { // 지켜보는 고루틴은 하나(큰 res마다 띄우면 +10). 다른 시험이 남긴 고루틴 여유 1
		t.Fatalf("고루틴이 %d개 늘었다", d)
	}
	if out := take(100 * time.Millisecond); len(out) != 0 {
		t.Fatalf("다 나가기 전 로그: %q", out)
	}
	pending.Store(0)
	var got []string
	for end := time.Now().Add(2 * time.Second); len(got) < 10 && time.Now().Before(end); {
		got = append(got, take(200*time.Millisecond)...)
	}
	if len(got) != 10 {
		t.Fatalf("로그 %d줄: %q", len(got), got)
	}
	waitFor(t, "지켜보기 끝", func() bool { c.bigMu.Lock(); defer c.bigMu.Unlock(); return !c.bigRun && len(c.bigQ) == 0 })
	// 32개 상한: 버퍼가 막힌 채 40개 → 지켜보는 것은 32개, 보내기는 40개 모두
	f0 := frames.Load()
	pending.Store(1 << 30)
	for range 40 {
		c.sendRes("GET /api/x", 200, big)
	}
	c.bigMu.Lock()
	n = len(c.bigQ)
	c.bigMu.Unlock()
	if n != rtcBigResMax || frames.Load()-f0 != 40 {
		t.Fatalf("상한: 지켜봄 %d, 보냄 %d", n, frames.Load()-f0)
	}
	// 연결이 닫히면 남은 것을 「다 나가지 않음」으로 한꺼번에 남기고 끝난다
	c.closed.Store(true)
	got = nil
	for end := time.Now().Add(2 * time.Second); len(got) < rtcBigResMax && time.Now().Before(end); {
		got = append(got, take(200*time.Millisecond)...)
	}
	if len(got) != rtcBigResMax || !strings.Contains(got[0], "다 나가지 않음") {
		t.Fatalf("닫힘 로그 %d줄: %q", len(got), got)
	}
	waitFor(t, "닫힌 뒤 끝", func() bool { c.bigMu.Lock(); defer c.bigMu.Unlock(); return !c.bigRun })
}
