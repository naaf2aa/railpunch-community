package main

// 보안 점검 diff A: 브라우저 세션·WebSocket 일회 표·옛 쿠키 거절(①), 짝 기기 기존 폴더·민감 경로(②), 채널 요청 검사(③).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWebSessionAuth(t *testing.T) {
	dir := t.TempDir()
	s := &Server{token: "maintok", origins: map[string]bool{}, webs: loadWebSessions(dir)}
	ok := s.auth(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(actorOf(r))) })
	do := func(method, path, auth string, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		if cookie {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: "maintok"})
		}
		w := httptest.NewRecorder()
		ok(w, r)
		return w
	}
	// login → session(주 토큰 아님), 쿠키를 넣지 않음
	w := httptest.NewRecorder()
	s.login(w, httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"token":"maintok"}`)))
	var lr struct{ Session string }
	_ = json.Unmarshal(w.Body.Bytes(), &lr)
	if len(lr.Session) != 64 || strings.Contains(lr.Session, "maintok") || strings.Contains(w.Header().Get("Set-Cookie"), "maintok") {
		t.Fatalf("login: %s %v", w.Body, w.Header())
	}
	b, _ := os.ReadFile(filepath.Join(dir, "web-sessions.json"))
	if strings.Contains(string(b), lr.Session) {
		t.Fatal("세션 원문이 저장됨")
	}
	if w := do("GET", "/api/x", "Session "+lr.Session, false); w.Code != 200 || w.Body.String() != "mac" {
		t.Fatalf("세션 %d", w.Code)
	}
	if w := do("GET", "/api/x", "Bearer maintok", false); w.Code != 200 {
		t.Fatal("Bearer 주 토큰")
	}
	// 옛 쿠키는 받지 않고 지우게 한다
	if w := do("GET", "/api/x", "", true); w.Code != 401 || !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("옛 쿠키 %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	if w := do("GET", "/api/x", "Session "+strings.Repeat("a", 64), false); w.Code != 401 {
		t.Fatal("모르는 세션")
	}
	// WebSocket 일회 표: ws 길에서 한 번만, 30초 안, 다른 길은 안 됨
	tw := httptest.NewRecorder()
	tr := httptest.NewRequest("POST", "/api/ws-ticket", nil)
	tr = tr.WithContext(context.WithValue(tr.Context(), actorKey{}, "mac"))
	s.wsTicket(tw, tr)
	var tk struct{ Ticket string }
	_ = json.Unmarshal(tw.Body.Bytes(), &tk)
	if w := do("GET", "/api/sessions/R-1/files?ticket="+tk.Ticket, "", false); w.Code != 401 {
		t.Fatal("ws 아닌 길에 표")
	}
	if w := do("GET", "/api/sessions/R-1/ws?ticket="+tk.Ticket, "", false); w.Code != 200 {
		t.Fatalf("표 %d", w.Code)
	}
	if w := do("GET", "/api/sessions/R-1/ws?ticket="+tk.Ticket, "", false); w.Code != 401 {
		t.Fatal("표 두 번")
	}
	v := s.webs.ticket(time.Now().Add(-time.Minute))
	if s.webs.useTicket(v, time.Now()) {
		t.Fatal("만료 표")
	}
	// 짝 기기는 표를 받지 못한다
	dw := httptest.NewRecorder()
	dr := httptest.NewRequest("POST", "/api/ws-ticket", nil)
	dr = dr.WithContext(context.WithValue(dr.Context(), rtcAuthKey{}, "phone1"))
	s.wsTicket(dw, dr)
	if dw.Code != 403 {
		t.Fatal("짝 기기 표")
	}
	// logout은 세션을 지운다
	lw := httptest.NewRecorder()
	lq := httptest.NewRequest("POST", "/api/logout", nil)
	lq.Header.Set("Authorization", "Session "+lr.Session)
	s.logout(lw, lq)
	if w := do("GET", "/api/x", "Session "+lr.Session, false); w.Code != 401 {
		t.Fatal("로그아웃 뒤 세션")
	}
	// 오래된 세션
	s.webs.mu.Lock()
	s.webs.Items[webHash("x")] = time.Now().Add(-webSessionTTL - time.Hour)
	s.webs.mu.Unlock()
}

func TestChannelReqOK(t *testing.T) {
	for _, c := range []struct {
		m, p string
		ok   bool
	}{
		{"GET", "/api/sessions", true}, {"", "/api/easy/today?x=1", true}, {"POST", "/api/rtc/leave", true},
		{"G ET", "/api/x", false}, {"CONNECT", "/api/x", false}, {"GET", "/api/../x", false}, {"GET", "/api//x", false},
		{"GET", "api/x", false}, {"GET", "/api/x#y", false}, {"GET", "/api/x\n", false}, {"GET", "/api/a%2Fb", false},
		{"GET", "http://h/api/x", false}, {"GET", "/api/x/", false}, {"GET", "/api/x y", false},
	} {
		if got := channelReqOK(c.m, c.p); got != c.ok {
			t.Errorf("%q %q: %v", c.m, c.p, got)
		}
	}
}

func TestSensitiveAndRemoteDir(t *testing.T) {
	home := t.TempDir()
	st := filepath.Join(home, "state")
	for _, d := range []string{".ssh", "state", "proj", "Library/Keychains"} {
		_ = os.MkdirAll(filepath.Join(home, d), 0o700)
	}
	_ = os.WriteFile(filepath.Join(home, ".ssh", "id"), []byte("k"), 0o600)
	_ = os.WriteFile(filepath.Join(home, "proj", "a.txt"), []byte("hi"), 0o600)
	s := &Server{home: home, state: st}
	h, _ := filepath.EvalSymlinks(home)
	if !s.sensitivePath(filepath.Join(h, ".ssh", "id")) || !s.sensitivePath(filepath.Join(h, "state")) || !s.sensitivePath(filepath.Join(h, "Library/Keychains")) {
		t.Fatal("민감 경로를 못 막음")
	}
	if !s.sensitivePath(filepath.Join(h, ".SSH", "id")) || !s.sensitivePath(filepath.Join(h, ".Hatch")) || !s.sensitivePath(filepath.Join(h, "library/keychains")) || !s.sensitivePath(filepath.Join(h, ".docker", "config.json")) {
		t.Fatal("대소문자만 바꾼 민감 경로를 못 막음")
	}
	if _, _, err := (&Server{home: home, state: st, projects: &Registry{list: []Project{{ID: "h", Dir: home}}}}).projectPath("h", ".SSH/id"); err == nil {
		t.Fatal("projectPath가 .SSH로 열림")
	}
	if s.sensitivePath(filepath.Join(h, "proj", "a.txt")) || s.sensitivePath(filepath.Join(h, ".sshx")) {
		t.Fatal("보통 경로를 막음")
	}

	// 짝 기기는 이미 있는 폴더를 프로젝트로 등록할 수 없다(새 폴더는 됨)
	s2, _, _, _, dir := newMsgServer(t)
	s2.projects.home = home
	call := func(actorCtx func(*http.Request) *http.Request, body string) int {
		r := actorCtx(httptest.NewRequest("POST", "/api/projects", strings.NewReader(body)))
		w := httptest.NewRecorder()
		s2.createProject(w, r)
		return w.Code
	}
	dev := func(r *http.Request) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "phone1"))
	}
	mac := func(r *http.Request) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	}
	if c := call(dev, `{"name":"홈","dir":"`+home+`"}`); c != 403 {
		t.Fatalf("짝 기기 기존 폴더 %d", c)
	}
	if c := call(mac, `{"name":"플젝","dir":"`+filepath.Join(home, "proj")+`"}`); c != 200 {
		t.Fatalf("Mac 기존 폴더 %d", c)
	}
	_ = dir
}
