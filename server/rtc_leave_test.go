package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func asDevice(r *http.Request, dev string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, dev))
}

func hasDevice(rc *RTC, id string) bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	for _, d := range rc.devices {
		if d.ID == id {
			return true
		}
	}
	return false
}

// 12/12 i7: 기기가 「이 기기 짝 끊기」로 스스로 나가면 기기 기록과 푸시 열쇠·APNs 토큰이 함께 지워진다. 남은 기기는 그대로
func TestRTCLeaveSelf(t *testing.T) {
	s, rc := newTestRTC(t)
	addTestDevice(t, rc, "dev-a", false)
	addTestDevice(t, rc, "dev-b", false)
	s.push.mu.Lock()
	s.push.APNs = append(s.push.APNs, apnsDevice{Token: strings.Repeat("ab", 32), Env: "production", Device: "dev-a"}, apnsDevice{Token: strings.Repeat("cd", 32), Env: "production", Device: "dev-b"})
	s.push.mu.Unlock()
	old := rtcLeaveCloseAfter
	rtcLeaveCloseAfter = time.Millisecond
	defer func() { rtcLeaveCloseAfter = old }()

	w := httptest.NewRecorder()
	rc.leave(w, asDevice(httptest.NewRequest("POST", "/api/rtc/leave", nil), "dev-a"))
	if w.Code != 200 {
		t.Fatalf("leave: %d %s", w.Code, w.Body.String())
	}
	if hasDevice(rc, "dev-a") || !hasDevice(rc, "dev-b") {
		t.Fatal("자기 자신만 지워져야 함")
	}
	s.push.mu.Lock()
	n := len(s.push.APNs)
	left := s.push.APNs[0].Device
	s.push.mu.Unlock()
	if n != 1 || left != "dev-b" {
		t.Fatalf("APNs 토큰: %d %s", n, left)
	}
}

// leave는 기기만, 경유(주인 Mac을 거친 휴대폰)는 막는다(그때 actor가 주인 Mac이라 주인 기록을 지우게 됨)
func TestRTCLeaveOnlyDevice(t *testing.T) {
	_, rc := newTestRTC(t)
	addTestDevice(t, rc, "dev-a", false)
	for name, r := range map[string]*http.Request{
		"mac": macReq("POST", "/api/rtc/leave", ""),
		"없음":  httptest.NewRequest("POST", "/api/rtc/leave", nil),
		"경유":  asDevice(httptest.NewRequest("POST", "/api/rtc/leave", nil), "dev-a").WithContext(context.WithValue(asDevice(httptest.NewRequest("POST", "/", nil), "dev-a").Context(), viaCtxKey{}, &viaTag{K: "phone", Dev: "p1"})),
	} {
		w := httptest.NewRecorder()
		rc.leave(w, r)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "leave-device-only") {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if !hasDevice(rc, "dev-a") {
		t.Fatal("막힌 요청이 기기를 지움")
	}
}

// DELETE /api/rtc/devices/{id}: Mac 화면이나 그 기기 자신만. 다른 휴대폰·경유는 403
func TestRTCForgetActor(t *testing.T) {
	_, rc := newTestRTC(t)
	old := rtcLeaveCloseAfter
	rtcLeaveCloseAfter = time.Millisecond
	defer func() { rtcLeaveCloseAfter = old }()
	addTestDevice(t, rc, "dev-a", false)
	addTestDevice(t, rc, "dev-b", false)
	addTestDevice(t, rc, "dev-c", false)
	del := func(r *http.Request, id string) int {
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		rc.forget(w, r)
		return w.Code
	}
	if c := del(asDevice(httptest.NewRequest("DELETE", "/api/rtc/devices/dev-b", nil), "dev-a"), "dev-b"); c != 403 || !hasDevice(rc, "dev-b") {
		t.Fatalf("다른 기기 지우기: %d", c)
	}
	via := asDevice(httptest.NewRequest("DELETE", "/", nil), "dev-a")
	via = via.WithContext(context.WithValue(via.Context(), viaCtxKey{}, &viaTag{K: "phone", Dev: "p1"}))
	if c := del(via, "dev-a"); c != 403 || !hasDevice(rc, "dev-a") {
		t.Fatalf("경유 자기 지우기: %d", c)
	}
	if c := del(asDevice(httptest.NewRequest("DELETE", "/", nil), "dev-a"), "dev-a"); c != 200 || hasDevice(rc, "dev-a") {
		t.Fatalf("자기 자신: %d", c)
	}
	if c := del(macReq("DELETE", "/", ""), "dev-b"); c != 200 || hasDevice(rc, "dev-b") {
		t.Fatalf("Mac 화면: %d", c)
	}
	if !hasDevice(rc, "dev-c") {
		t.Fatal("남은 기기")
	}
}

// 검토: 휴대폰은 데이터 채널(rtcConn.request)로 부른다. /api/rtc/ 막이에서 정확히 POST /api/rtc/leave만 지나간다.
// 지운 뒤 닫히기까지의 틈에 오는 요청은 거절. 같은 길의 DELETE·쿼리 붙은 leave는 여전히 403
func TestRTCLeaveViaChannel(t *testing.T) {
	s, rc := newTestRTC(t)
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("POST /api/rtc/leave", s.auth(rc.leave))
	s.mux.HandleFunc("DELETE /api/rtc/devices/{id}", s.auth(rc.forget))
	s.mux.HandleFunc("GET /api/projects", s.auth(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, []string{}) }))
	old := rtcLeaveCloseAfter
	rtcLeaveCloseAfter = time.Hour // 닫히기 전 틈을 시험하려고 닫지 않는다
	defer func() { rtcLeaveCloseAfter = old }()
	addTestDevice(t, rc, "dev-a", false)
	addTestDevice(t, rc, "dev-b", false)
	var mu sync.Mutex
	got := map[int64]int{}
	conn := &rtcConn{r: rc, device: "dev-a", subs: map[string]context.CancelFunc{}, sink: func(b []byte) {
		var m struct {
			T      string `json:"t"`
			ID     int64  `json:"id"`
			Status int    `json:"status"`
		}
		if json.Unmarshal(b, &m) == nil && m.T == "res" {
			mu.Lock()
			got[m.ID] = m.Status
			mu.Unlock()
		}
	}}
	rc.mu.Lock()
	rc.conns["dev-a"] = conn
	rc.mu.Unlock()
	status := func(id int64) int { mu.Lock(); defer mu.Unlock(); return got[id] }

	conn.request(rtcMsg{T: "req", ID: 1, Method: "DELETE", Path: "/api/rtc/devices/dev-b"})
	conn.request(rtcMsg{T: "req", ID: 2, Method: "POST", Path: "/api/rtc/leave?x=1"})
	conn.request(rtcMsg{T: "req", ID: 3, Method: "GET", Path: "/api/rtc/leave"})
	if status(1) != 403 || status(2) != 403 || status(3) != 403 || !hasDevice(rc, "dev-a") || !hasDevice(rc, "dev-b") {
		t.Fatalf("막혀야 함: %v", got)
	}
	conn.request(rtcMsg{T: "req", ID: 4, Method: "POST", Path: "/api/rtc/leave"})
	if status(4) != 200 || hasDevice(rc, "dev-a") || !hasDevice(rc, "dev-b") {
		t.Fatalf("leave: %v", got)
	}
	conn.request(rtcMsg{T: "req", ID: 5, Method: "GET", Path: "/api/projects"})
	if status(5) != 403 {
		t.Fatalf("지운 뒤 틈의 요청: %v", got)
	}
}

// 검토 권고: 지운 기기의 연결은 req 말고 다른 프레임도 버린다(닫히기까지 2초 틈). req는 403으로 답한다
func TestRTCDropIfLeft(t *testing.T) {
	_, rc := newTestRTC(t)
	var mu sync.Mutex
	var out []string
	conn := &rtcConn{r: rc, device: "dev-a", subs: map[string]context.CancelFunc{}, sink: func(b []byte) {
		mu.Lock()
		out = append(out, string(b))
		mu.Unlock()
	}}
	frames := []string{`{"t":"in","s":"R-01","d":"rm -rf /"}`, `{"t":"take","s":"R-01","c":80,"r":24}`, `{"t":"resize","s":"R-01","c":80,"r":24}`, `{"t":"sub","s":"R-01"}`, `{"t":"ping"}`, `{"t":"gate","op":"begin"}`}
	for _, f := range frames {
		if conn.dropIfLeft([]byte(f)) {
			t.Fatalf("지우기 전에는 버리지 않음: %s", f)
		}
	}
	conn.left.Store(true)
	for _, f := range frames {
		if !conn.dropIfLeft([]byte(f)) {
			t.Fatalf("지운 뒤에는 버림: %s", f)
		}
	}
	mu.Lock()
	n := len(out)
	mu.Unlock()
	if n != 0 {
		t.Fatalf("req가 아닌 프레임에 답함: %v", out)
	}
	if !conn.dropIfLeft([]byte(`{"t":"req","id":7,"method":"GET","path":"/api/projects"}`)) {
		t.Fatal("req도 버림")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(out) != 1 || !strings.Contains(out[0], `"status":403`) || !strings.Contains(out[0], `"id":7`) {
		t.Fatalf("req 403: %v", out)
	}
}
