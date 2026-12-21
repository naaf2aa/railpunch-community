package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func viaCall(s *Server, id, actor string, on bool) int {
	b, _ := json.Marshal(map[string]bool{"on": on})
	r := httptest.NewRequest("POST", "/api/rtc/devices/"+id+"/via", bytes.NewReader(b))
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	r.SetPathValue("id", id)
	w := httptest.NewRecorder()
	s.rtc.setViaMacs(w, r)
	return w.Code
}

// ⑦ 휴대폰 단추: 기본 꺼짐, 이 Mac 화면만 켬, 휴대폰(web·app)만, 승인 전·Mac 기기는 안 됨, 끄면 일꾼 구독을 닫음, /api/system에 그 기기 값.
func TestViaMacsToggle(t *testing.T) {
	s := newMacTestServer(t)
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices,
		rtcDevice{ID: "p1", Kind: "web"}, rtcDevice{ID: "p2", Kind: "app", Pending: true},
		rtcDevice{ID: "m1", Kind: "mac"}, rtcDevice{ID: "o1"})
	s.rtc.mu.Unlock()
	if s.rtc.viaMacsOn("p1") {
		t.Fatal("기본이 켜짐")
	}
	if c := viaCall(s, "p1", "device:p1", true); c != 403 { // 휴대폰이 스스로 못 켬
		t.Fatalf("휴대폰 스스로: %d", c)
	}
	for _, id := range []string{"m1", "o1", "없음"} {
		if c := viaCall(s, id, "mac", true); c != 404 {
			t.Fatalf("%s: %d", id, c)
		}
	}
	if c := viaCall(s, "p1", "mac", true); c != 200 || !s.rtc.viaMacsOn("p1") {
		t.Fatalf("켜기: %d", c)
	}
	if c := viaCall(s, "p2", "mac", true); c != 200 || s.rtc.viaMacsOn("p2") {
		t.Fatalf("승인 전 기기가 켜짐: %d", c)
	}
	// 끄면 「<mac>/<sid>」 구독만 닫힌다
	conn := &rtcConn{r: s.rtc, device: "p1", subs: map[string]context.CancelFunc{}}
	var peerClosed, localClosed bool
	conn.subs["dc6ccpbkie57er2vvcf5xpu33u/s1"] = func() { peerClosed = true }
	conn.subs["s2"] = func() { localClosed = true }
	s.rtc.mu.Lock()
	s.rtc.conns["p1"] = conn
	s.rtc.mu.Unlock()
	if c := viaCall(s, "p1", "mac", false); c != 200 || s.rtc.viaMacsOn("p1") || !peerClosed || localClosed || len(conn.subs) != 1 {
		t.Fatalf("끄기: %d peer %v local %v subs %d", c, peerClosed, localClosed, len(conn.subs))
	}
	s.rtc.mu.Lock()
	delete(s.rtc.conns, "p1")
	s.rtc.mu.Unlock()
	// /api/system: 휴대폰에게만 viaMacs
	sys := func(actor string) map[string]any {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/system", nil)
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		s.systemStatus(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	viaCall(s, "p1", "mac", true)
	if v, ok := sys("device:p1")["viaMacs"]; !ok || v != true {
		t.Fatalf("휴대폰 viaMacs: %v %v", v, ok)
	}
	if _, ok := sys("mac")["viaMacs"]; ok {
		t.Fatal("Mac 화면에 viaMacs가 실림")
	}
	if _, ok := sys("device:m1")["viaMacs"]; ok {
		t.Fatal("다른 Mac에 viaMacs가 실림")
	}
}
