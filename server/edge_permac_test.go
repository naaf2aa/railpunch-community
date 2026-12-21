package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// S36: Mac마다 나누는 안내 서버 길 — mac·pub를 붙여 열고, nonce에 서명해 답한 뒤에야 요청을 넘겨받는다.
func TestEdgePerMac(t *testing.T) {
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil || s.rtc == nil {
		t.Fatal(err)
	}
	id := macID(s.rtc.pubB64)
	if !regexp.MustCompile(`^[a-z2-7]{26}$`).MatchString(id) {
		t.Fatalf("Mac id 모양: %q", id)
	}
	nonce := strings.Repeat("ab", 16)
	got := make(chan string, 4)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("mac") != id || q.Get("pub") != s.rtc.pubB64 || q.Get("sig") != "" {
			got <- "bad-query:" + r.URL.RawQuery
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"challenge","n":"`+nonce+`"}`))
		_, data, _ := c.Read(ctx)
		var a struct{ T, Sig string }
		_ = json.Unmarshal(data, &a)
		if a.T != "auth" || !verifySig(s.rtc.pubB64, "railpunch-mac2\n"+id+"\n"+nonce, a.Sig) {
			got <- "bad-sig"
			return
		}
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"ok"}`))
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"id":7,"path":"/api/sessions","body":""}`))
		_, data, _ = c.Read(ctx)
		got <- string(data)
	}))
	defer hub.Close()
	go func() { _ = s.edgeOnce("ws"+strings.TrimPrefix(hub.URL, "http")+"/mac/connect", true) }()
	select {
	case m := <-got:
		var r struct {
			ID     int64
			Status int
		}
		if json.Unmarshal([]byte(m), &r) != nil || r.ID != 7 || r.Status != 403 {
			t.Fatalf("넘겨받기: %s", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("응답 없음")
	}

	// 도전이 아닌 첫 메시지면 붙지 않는다
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"id":1,"path":"/api/rtc/pair","body":""}`))
		time.Sleep(time.Second)
	}))
	defer bad.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(bad.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := edgeAuth(ctx, c, id, s.rtc.sign); err == nil {
		t.Fatal("도전 없이 붙음")
	}
}

// S36 2단계: 붙을 때 plan을 받고, turn.json이 없으면 TURN 자격을 안내 서버에 받는다. plan의 throttle이면 중계 속도를 낮춘다.
func TestEdgePerMacTurnPlan(t *testing.T) {
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil || s.rtc == nil {
		t.Fatal(err)
	}
	nonce := strings.Repeat("cd", 16)
	sendPlan := make(chan bool)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"challenge","n":"`+nonce+`"}`))
		_, _, _ = c.Read(ctx)
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"ok","trial":{"start":1765000000000,"days":14},"plan":{"month":"2026-12","relay":10,"limit":100,"throttle":false}}`))
		go func() {
			<-sendPlan
			_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"plan","month":"2026-12","relay":200,"limit":100,"throttle":true}`))
		}()
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var q struct {
				T   string
				RID int64
			}
			if json.Unmarshal(data, &q) == nil && q.T == "turn" {
				b, _ := json.Marshal(map[string]any{"t": "turn", "rid": q.RID, "ttl": 14400,
					"iceServers": []map[string]any{{"urls": []string{"turn:turn.example:3478?transport=udp"}, "username": "u", "credential": "c"}}})
				_ = c.Write(ctx, websocket.MessageText, b)
			}
		}
	}))
	defer hub.Close()
	go func() { _ = s.edgeOnce("ws"+strings.TrimPrefix(hub.URL, "http")+"/mac/connect", true) }()
	deadline := time.Now().Add(5 * time.Second)
	for s.rtc.turn.edge.Load() == nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if p := s.rtc.relay.planNow(); p.Limit != 100 || p.Throttle {
		t.Fatalf("붙을 때 plan: %+v", p)
	}
	ice := s.rtc.turn.ice()
	if len(ice) < 2 || ice[len(ice)-1].Username != "u" || time.Until(s.rtc.turn.until) < 3*time.Hour {
		t.Fatalf("안내 서버 TURN: %+v", ice)
	}
	sendPlan <- true
	for !s.rtc.relay.throttle.Load() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !s.rtc.relay.throttle.Load() {
		t.Fatal("throttle을 받지 못함")
	}
	// 낮춘 뒤 128KB를 보내면 버킷(64KB)을 쓰고 남은 만큼 1초쯤 기다린다
	m := s.rtc.relay
	t0 := time.Now()
	m.add(context.Background(), 128<<10, true)
	if d := time.Since(t0); d < 700*time.Millisecond || d > 3*time.Second {
		t.Fatalf("64KB/s로 낮추지 않음: %v", d)
	}
	if m.pending.Load() != 128<<10 {
		t.Fatalf("센 값: %d", m.pending.Load())
	}
}

// 안내 서버는 정상 연결 상태이나 구독 조회 응답만 없는 경우다.
func TestRelayLookupLeavesTimeForDirect(t *testing.T) {
	s, r := newTestRTC(t)
	stop := make(chan struct{})
	received := make(chan struct{}, 1)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := req.Context()
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"challenge","n":"`+strings.Repeat("cd", 16)+`"}`))
		if _, _, err := c.Read(ctx); err != nil {
			return
		}
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"t":"ok","plan":{"month":"2026-12","relayTier":"paid"}}`))
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if strings.Contains(string(data), "relay-sync") {
				received <- struct{}{}
				<-stop
				return
			}
		}
	}))
	defer hub.Close()
	defer close(stop)
	go func() { _ = s.edgeOnce("ws"+strings.TrimPrefix(hub.URL, "http")+"/mac/connect", true) }()
	deadline := time.Now().Add(5 * time.Second)
	for r.turn.edge.Load() == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if r.turn.edge.Load() == nil {
		t.Fatal("no edge connection")
	}
	start := time.Now()
	servers, ttl, direct := r.connectionICE()
	if !direct || ttl != 0 || len(servers) != len(stunOnly) || len(received) != 1 || time.Since(start) > 5*time.Second {
		t.Fatal("no time for direct ICE")
	}
}
