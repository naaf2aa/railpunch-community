package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// /api/rtc/ice 응답 ttl = 받아 둔 TURN 자격이 끝날 때까지 남은 초(다시 주는 자격은 24시간·4시간보다 짧을 수 있다).
// STUN만이면 ttl을 싣지 않는다(웹·iOS는 없으면 4시간으로 보지만 STUN에는 자격이 없다).
func TestRTCIceTTL(t *testing.T) {
	_, rc := newTestRTC(t)
	d := addTestDevice(t, rc, "dev-ok", false)
	call := func() (servers []iceServer, ttl *float64) {
		t.Helper()
		ts := time.Now().UnixMilli()
		body, _ := json.Marshal(map[string]any{"device": d.id, "ts": ts, "sig": d.sign(fmt.Sprintf("railpunch-ice\n%d", ts))})
		w := httptest.NewRecorder()
		rc.iceHandler(w, httptest.NewRequest("POST", "/api/rtc/ice", strings.NewReader(string(body))))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var out struct {
			IceServers []iceServer `json:"iceServers"`
			TTL        *float64    `json:"ttl"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.IceServers, out.TTL
	}
	near := func(got *float64, want time.Duration) bool {
		return got != nil && *got <= want.Seconds() && *got >= want.Seconds()-5
	}

	// STUN만(turn.json·안내 서버 없음): ttl 없음
	if s, ttl := call(); len(s) != len(stunOnly) || ttl != nil {
		t.Fatalf("STUN만인데 %v ttl=%v", s, ttl)
	}

	// 받아 둔 자격이 1시간 30분 남음: 다시 주면서 ttl도 그만큼(4시간·24시간이 아님)
	turnSrv := iceServer{URLs: []string{"turn:turn.example:3478?transport=udp"}, Username: "u", Credential: "c"}
	rc.turn.mu.Lock()
	rc.turn.servers, rc.turn.until = append(append([]iceServer{}, stunOnly...), turnSrv), time.Now().Add(90*time.Minute)
	rc.turn.mu.Unlock()
	if s, ttl := call(); len(s) != len(stunOnly)+1 || !near(ttl, 90*time.Minute) {
		t.Fatalf("받아 둔 자격 ttl=%v (원함 약 5400초)", deref(ttl))
	}

	// 1시간보다 적게 남음 → 안내 서버에서 새로 받음: 새 자격의 ttl
	f := func() ([]iceServer, time.Duration, error) { return []iceServer{turnSrv}, 4 * time.Hour, nil }
	rc.turn.edge.Store(&f)
	rc.turn.mu.Lock()
	rc.turn.until = time.Now().Add(30 * time.Minute)
	rc.turn.mu.Unlock()
	if _, ttl := call(); !near(ttl, 4*time.Hour) {
		t.Fatalf("새로 받은 자격 ttl=%v (원함 약 14400초)", deref(ttl))
	}

	// 새로 받기에 실패하면 STUN만: ttl 없음
	g := func() ([]iceServer, time.Duration, error) { return nil, 0, fmt.Errorf("안내 서버 없음") }
	rc.turn.edge.Store(&g)
	rc.turn.mu.Lock()
	rc.turn.until = time.Now().Add(10 * time.Minute)
	rc.turn.mu.Unlock()
	if s, ttl := call(); len(s) != len(stunOnly) || ttl != nil {
		t.Fatalf("받기 실패인데 %v ttl=%v", s, deref(ttl))
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
