package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// 1.0.5: 안내 서버가 4029·4003으로 닫으면 코드·이유를 기억해 /api/system edge와 라이선스 오류에 싣는다
func TestEdgeCloseReason(t *testing.T) {
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil || s.rtc == nil {
		t.Fatal(err)
	}
	if s.rtc.edgeStatus() != nil {
		t.Fatal("안내 서버를 안 쓰는데 상태가 있음")
	}
	if _, err := s.edgeLicense("refresh", nil); err == nil || !strings.Contains(err.Error(), "인터넷 연결을 확인") {
		t.Fatalf("이유 없을 때 옛 문구: %v", err)
	}
	closeWith := func(code websocket.StatusCode, reason string) string {
		hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"challenge","n":"`+strings.Repeat("ab", 16)+`"}`))
			_, _, _ = c.Read(ctx) // 서명
			c.Close(code, reason)
		}))
		t.Cleanup(hub.Close)
		return "ws" + strings.TrimPrefix(hub.URL, "http") + "/mac/connect"
	}
	s.rtc.linkSet(func(l *edgeLink) { l.Configured = true })
	now := time.Now()

	// 4029: 고정 문구, 거절, 다시 시도 예정
	err = s.edgeOnce(closeWith(4029, "오늘 이 접속지에서 새 Mac을 더 등록할 수 없습니다"), true)
	if code := s.rtc.linkDown(err, now); code != 4029 {
		t.Fatalf("4029 코드: %d (%v)", code, err)
	}
	l := s.rtc.edgeStatus()
	if l == nil || l.Connected || l.Code != 4029 || l.Message != edgeMsg4029 || l.Reason != "오늘 이 접속지에서 새 Mac을 더 등록할 수 없습니다" || !l.Refused {
		t.Fatalf("4029 상태: %+v", l)
	}
	if _, err := s.edgeLicense("activate", map[string]any{"key": "x"}); err == nil || !strings.Contains(err.Error(), "너무 많이 등록") {
		t.Fatalf("라이선스 오류에 이유 없음: %v", err)
	}
	// 같은 이유로 또 끊기면 처음 끊긴 때를 그대로
	err = s.edgeOnce(closeWith(4029, "오늘 이 접속지에서 새 Mac을 더 등록할 수 없습니다"), true)
	s.rtc.linkDown(err, now.Add(time.Minute))
	if !s.rtc.edgeStatus().Since.Equal(now) {
		t.Fatal("since가 바뀜")
	}

	// 4003: 이유 그대로
	err = s.edgeOnce(closeWith(4003, "Mac 서명이 맞지 않습니다"), true)
	s.rtc.linkDown(err, now)
	if l := s.rtc.edgeStatus(); l.Code != 4003 || l.Message != "Mac 서명이 맞지 않습니다" || !l.Refused {
		t.Fatalf("4003 상태: %+v", l)
	}
	// 4000(새 연결로 바뀜): 이유는 싣되 거절은 아님
	err = s.edgeOnce(closeWith(4000, "새 연결로 바뀜"), true)
	s.rtc.linkDown(err, now)
	if l := s.rtc.edgeStatus(); l.Code != 4000 || l.Refused {
		t.Fatalf("4000 상태: %+v", l)
	}
	// 닿지 않음: 코드 0, detail, 라이선스 오류는 옛 문구
	err = s.edgeOnce("ws://127.0.0.1:1/mac/connect", true)
	if code := s.rtc.linkDown(err, now); code != 0 {
		t.Fatalf("닿지 않음 코드: %d", code)
	}
	if l := s.rtc.edgeStatus(); l.Code != 0 || l.Message != "" || l.Detail == "" || l.Refused {
		t.Fatalf("닿지 않음 상태: %+v", l)
	}
	if _, err := s.edgeLicense("refresh", nil); err == nil || !strings.Contains(err.Error(), "다시 연결하는 중입니다(") {
		t.Fatalf("닿지 않음 라이선스 오류: %v", err)
	}
	// 붙으면 이유를 지운다
	s.rtc.linkUp(now)
	if l := s.rtc.edgeStatus(); !l.Connected || l.Code != 0 || l.Message != "" {
		t.Fatalf("붙음: %+v", l)
	}
	// /api/system에 edge 칸
	if s.health != nil {
		s.health.mu.Lock()
		snap := s.health.snapshotLocked()
		s.health.mu.Unlock()
		if e, ok := snap["edge"].(*edgeLink); !ok || !e.Connected {
			t.Fatalf("system edge: %#v", snap["edge"])
		}
	}
}

// 1.0.5(사용자 결정 12/8): 끊겨 있을 때 라이선스·짝 요청 → 바로 당기고 즉시 503 reconnecting, 1분 창(시험은 짧게),
// 붙으면 성공, 창이 끝나면 최종 문구, 거절(4029)이면 이유, 주소가 바뀌면 바로 다시 붙기
func TestEdgeReconnectWindow(t *testing.T) {
	oldRefused, oldWin, oldGrace, oldPoll, oldEvery, oldAddrs := edgeRefusedWait, edgeWindow, edgeWindowGrace, edgePollEvery, edgeNetEvery, edgeAddrsNow
	defer func() {
		edgeRefusedWait, edgeWindow, edgeWindowGrace, edgePollEvery, edgeNetEvery, edgeAddrsNow = oldRefused, oldWin, oldGrace, oldPoll, oldEvery, oldAddrs
	}()
	edgeRefusedWait = time.Hour // 당기지 않으면 한 시간 동안 다시 붙지 않는다
	edgeWindow, edgeWindowGrace, edgePollEvery = 3*time.Second, time.Second, 100*time.Millisecond
	edgeNetEvery = 20 * time.Millisecond
	var addrMu sync.Mutex
	addr := "10.0.0.2"
	edgeAddrsNow = func() string { addrMu.Lock(); defer addrMu.Unlock(); return addr }

	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil || s.rtc == nil {
		t.Fatal(err)
	}
	var mode atomic.Value // refuse | accept | down
	mode.Store("refuse")
	var accepts atomic.Int32
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode.Load() == "down" {
			http.Error(w, "down", 503)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ctx := r.Context()
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"challenge","n":"`+strings.Repeat("ab", 16)+`"}`))
		if _, _, err := c.Read(ctx); err != nil {
			return
		}
		if mode.Load() == "refuse" {
			c.Close(4029, "오늘 이 접속지에서 새 Mac을 더 등록할 수 없습니다")
			return
		}
		accepts.Add(1)
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"ok"}`))
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var m struct {
				T   string `json:"t"`
				RID int64  `json:"rid"`
			}
			if json.Unmarshal(data, &m) == nil && m.T == "license" {
				_ = c.Write(ctx, websocket.MessageText, []byte(fmt.Sprintf(`{"t":"license","rid":%d,"ok":true}`, m.RID)))
			}
		}
	}))
	defer hub.Close()
	stop, cancel := context.WithCancel(context.Background())
	ran := make(chan struct{})
	go func() { s.edgeRun(stop, "ws"+strings.TrimPrefix(hub.URL, "http")+"/mac/connect", true); close(ran) }()
	defer func() { // 다시 붙기 고루틴을 끝낸다
		cancel()
		if c := s.rtc.box().cur.Load(); c != nil {
			(*c)()
		}
		<-ran
	}()

	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for i := 0; i < 250; i++ {
			if ok() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s: 기다려도 안 됨 (%+v)", what, s.rtc.edgeStatus())
	}
	fail := func(err error) (int, map[string]any) {
		w := httptest.NewRecorder()
		licenseFail(w, err)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	waitFor("4029로 거절됨", func() bool { l := s.rtc.edgeStatus(); return l != nil && l.Code == 4029 })

	// ① 기다리는 중(한 시간) 요청 → 즉시 503 reconnecting, 당겨 붙어 다음 다시 시도에 성공
	mode.Store("accept")
	err = s.edgeReady(time.Now())
	code, m := fail(err)
	if code != 503 || m["code"] != "reconnecting" || m["retryIn"].(float64) < 1 || m["until"] == nil {
		t.Fatalf("503 reconnecting: %d %v", code, m)
	}
	if l := s.rtc.edgeStatus(); !l.Reconnecting || l.RetryIn < 1 || l.Until.IsZero() {
		t.Fatalf("system edge 창: %+v", l)
	}
	waitFor("당겨 붙기", func() bool { return s.edgeReady(time.Now()) == nil })
	if out, err := s.edgeLicense("refresh", nil); err != nil || out["ok"] != true {
		t.Fatalf("붙은 뒤 라이선스: %v %v", out, err)
	}
	if l := s.rtc.edgeStatus(); !l.Connected || l.Reconnecting || l.Code != 0 {
		t.Fatalf("붙은 뒤 상태: %+v", l)
	}

	// ③ 주소가 바뀌면 붙어 있던 길을 끊고 바로 다시 붙는다
	before := accepts.Load()
	addrMu.Lock()
	addr = "192.168.0.7"
	addrMu.Unlock()
	waitFor("주소 바뀜 뒤 다시 붙기", func() bool { return accepts.Load() > before && s.rtc.edgeStatus().Connected })

	// ② 닿지 않으면 창 동안 503, 창이 끝나면 최종 문구(400 offline)
	mode.Store("down")
	if c := s.rtc.box().cur.Load(); c != nil {
		(*c)()
	}
	waitFor("끊김", func() bool { return !s.rtc.edgeStatus().Connected })
	t0 := time.Now()
	if _, ok := s.edgeReady(t0).(*edgeReconnecting); !ok {
		t.Fatal("창이 열리지 않음")
	}
	waitFor("창 끝", func() bool { _, ok := s.edgeReady(time.Now()).(*edgeReconnecting); return !ok })
	if time.Since(t0) < 2*time.Second {
		t.Fatalf("창이 너무 일찍 끝남: %s", time.Since(t0))
	}
	err = s.edgeReady(time.Now())
	code, m = fail(err)
	if code != 400 || m["code"] != "offline" || !strings.Contains(m["error"].(string), "잠시 뒤 다시 눌러 주세요") || s.rtc.edgeStatus().Reconnecting {
		t.Fatalf("최종: %d %v", code, m)
	}

	// 4029: 유예(1초) 뒤 새 창을 열고, 당긴 시도가 거절되면 창이 끝나기 전에도 최종(이유·edgeCode)
	mode.Store("refuse")
	time.Sleep(1100 * time.Millisecond)
	if _, ok := s.edgeReady(time.Now()).(*edgeReconnecting); !ok {
		t.Fatal("새 창이 열리지 않음")
	}
	waitFor("거절 최종", func() bool { _, ok := s.edgeReady(time.Now()).(*edgeReconnecting); return !ok })
	code, m = fail(s.edgeReady(time.Now()))
	if code != 400 || !strings.Contains(m["error"].(string), "너무 많이 등록") || m["edgeCode"].(float64) != 4029 || m["reason"] == nil || s.rtc.edgeStatus().Reconnecting {
		t.Fatalf("4029 최종: %d %v", code, m)
	}

	// 짝 번호: 끊겨 있을 때 만든 번호 → 창을 열고 당겨, 붙은 뒤 알린다
	mode.Store("accept")
	time.Sleep(10 * time.Millisecond)
	done := make(chan struct{})
	go func() { s.rtc.edgeSendCode("123456", time.Now().Add(5*time.Second)); close(done) }()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatalf("짝 번호를 알리지 못함 (%+v)", s.rtc.edgeStatus())
	}
	if !s.rtc.edgeStatus().Connected {
		t.Fatal("짝 번호 뒤 붙지 않음")
	}
}
