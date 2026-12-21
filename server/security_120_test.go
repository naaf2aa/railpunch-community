package main

// 1.2.0 새 경로 보안 점검(12/10, 코드 멈춤 전 감사 1단계). README 「1.2.0 새 경로 문지기 표」와 짝.
// 한 줄 = 한 확인: 문지기(누가), 입력 한도, 휴대폰 경유(via_allow) 밖.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func secReq(method, path, body, actor string, pv map[string]string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range pv {
		r.SetPathValue(k, v)
	}
	if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	return r
}

// 문지기: 이 Mac 화면만인 경로는 휴대폰(device)·주인 Mac 링크(device, kind mac)·이름 없는 쪽에 403
func TestSec120MacOnly(t *testing.T) {
	s := &Server{sessions: map[string]*Session{}, wsync: &wikiSync{}}
	h := &macHub{s: s}
	rc := &RTC{s: s}
	routes := []struct {
		name string
		call func(w http.ResponseWriter, r *http.Request)
		path string
		pv   map[string]string
		body string
	}{
		{"setup/install", s.setupInstall, "/api/setup/install", nil, `{"install":"git"}`},
		{"projects DELETE", s.deleteProject, "/api/projects/x", map[string]string{"id": "x"}, ""},
		{"rtc devices via", rc.setViaMacs, "/api/rtc/devices/d/via", map[string]string{"id": "d"}, `{"on":true}`},
		{"rtc devices label 1.3.0", rc.setLabel, "/api/rtc/devices/d/label", map[string]string{"id": "d"}, `{"label":"x"}`},
		{"macs session message ⑧", h.sessionMessage, "/api/macs/m/sessions/s1/message", map[string]string{"id": "m", "sid": "s1"}, `{"text":"hi"}`},
		{"macs wiki key", s.macWikiKey, "/api/macs/m/wiki/key/offer", map[string]string{"id": "m", "op": "offer"}, ""},
		{"peer wiki key", s.peerWikiKey, "/api/peer/wiki/key/accept", map[string]string{"op": "accept"}, ""},
		{"decide touch 1.3.0", s.decideTouchPost, "/api/decide/d1/touch", map[string]string{"id": "d1"}, ""},
		{"decide touch end", s.decideTouchEnd, "/api/decide/d1/touch/end", map[string]string{"id": "d1"}, `{"seq":1,"why":"cancel"}`},
		{"decide touch wait", s.decideTouchWait, "/api/decide/touch/wait", nil, ""},
	}
	for _, rt := range routes {
		for _, actor := range []string{"", "device:phone1", "device:master1", "hook:R-1"} {
			w := httptest.NewRecorder()
			rt.call(w, secReq("POST", rt.path, rt.body, actor, rt.pv))
			if w.Code != 403 {
				t.Errorf("%s / %q: %d, 바람 403", rt.name, actor, w.Code)
			}
		}
	}
}

// 문지기: 세션 hook 토큰은 사람 경로(s.auth)를 통과하지 못한다(MCP·훅 경로만)
func TestSec120HookTokenNotScreen(t *testing.T) {
	s := &Server{token: strings.Repeat("a", 48), origins: map[string]bool{}}
	hit := false
	next := s.auth(func(http.ResponseWriter, *http.Request) { hit = true })
	for _, p := range []string{"/api/setup/install", "/api/projects/x", "/api/sessions/s1/ask/answer", "/api/rtc/devices/d/via", "/api/rtc/devices/d/label", "/api/wiki/p/t"} {
		r := httptest.NewRequest("POST", p, nil)
		r.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 48)) // 세션 hook 토큰 모양
		w := httptest.NewRecorder()
		next(w, r)
		if hit || w.Code != 401 {
			t.Fatalf("%s: hook 토큰이 통과(%d)", p, w.Code)
		}
	}
}

// 문지기: 질문 답하기는 사람 화면(이 Mac·휴대폰·주인 Mac)만, 이름 없는 쪽·hook은 403 forbidden
func TestSec120AskAnswerGate(t *testing.T) {
	s := &Server{sessions: map[string]*Session{"s1": {ID: "s1"}}}
	for _, actor := range []string{"", "hook:s1", "device:unknown"} {
		w := httptest.NewRecorder()
		s.askAnswer(w, secReq("POST", "/api/sessions/s1/ask/answer", `{"id":"a","choice":1}`, actor, map[string]string{"id": "s1"}))
		if w.Code != 403 || !strings.Contains(w.Body.String(), "forbidden") {
			t.Errorf("%q: %d %s", actor, w.Code, w.Body)
		}
	}
}

// 입력 한도: 경로마다 몸통 상한·글자 상한이 걸린다
func TestSec120Limits(t *testing.T) {
	s := &Server{sessions: map[string]*Session{"s1": {ID: "s1"}}}
	big := func(n int) string { return strings.Repeat("가", n) }
	for _, c := range []struct {
		name string
		call func(w http.ResponseWriter, r *http.Request)
		body string
		pv   map[string]string
		want int
	}{
		{"ask/answer 글 2000자 넘음", s.askAnswer, `{"id":"a","text":"` + big(askTextMax+1) + `"}`, map[string]string{"id": "s1"}, 400},
		{"ask/answer 몸통 16KB 넘음", s.askAnswer, `{"id":"a","text":"` + strings.Repeat("x", 1<<14) + `"}`, map[string]string{"id": "s1"}, 400},
		{"⑧ 보내기 4000자 넘음", (&macHub{s: s}).sessionMessage, `{"text":"` + big(peerMsgMax+1) + `"}`, map[string]string{"id": "m", "sid": "s1"}, 413},
		{"⑧ 보내기 몸통 64KB 넘음", (&macHub{s: s}).sessionMessage, `{"text":"` + strings.Repeat("x", 64<<10) + `"}`, map[string]string{"id": "m", "sid": "s1"}, 400},
		{"⑧ 보내기 세션 id 규칙 밖", (&macHub{s: s}).sessionMessage, `{"text":"hi"}`, map[string]string{"id": "m", "sid": "../x"}, 404},
		{"setup/install 몸통 4KB 넘음", s.setupInstall, `{"install":"` + strings.Repeat("x", 5<<10) + `"}`, nil, 400},
		{"rtc via 몸통 1KB 넘음", (&RTC{s: s}).setViaMacs, `{"on":true,"x":"` + strings.Repeat("x", 2<<10) + `"}`, map[string]string{"id": "d"}, 400},
	} {
		w := httptest.NewRecorder()
		c.call(w, secReq("POST", "/x", c.body, "mac", c.pv))
		if w.Code != c.want {
			t.Errorf("%s: %d, 바람 %d", c.name, w.Code, c.want)
		}
	}
	if wikiReplaceMax > 1<<17-1024 { // 바꾸기 상한은 PUT 몸통 한도(128KB) 안이어야 413이 먼저 난다
		t.Fatalf("wikiReplaceMax %d가 몸통 한도에 닿음", wikiReplaceMax)
	}
}

// 휴대폰 경유: 1.2.0 새 경로 중 사람 손으로만 하는 것은 via_allow 밖(ask/answer만 안)
func TestSec120ViaAllow(t *testing.T) {
	for _, c := range []struct {
		method, path string
		ok           bool
	}{
		{"POST", "/api/sessions/s1/ask/answer", true},
		{"POST", "/api/setup/install", false},
		{"GET", "/api/setup/install", false},
		{"DELETE", "/api/projects/p1", false},
		{"GET", "/api/projects?deleted=1", true}, // 목록 읽기(새 요청 칸)는 원래 허용, 쿼리는 버려져 지운 목록은 안 감
		{"POST", "/api/rtc/devices/d1/via", false},
		{"PUT", "/api/wiki/p/t", false},
		{"GET", "/api/wiki/p/t", false},
		{"POST", "/api/macs/m/wiki/key/offer", false},
		{"POST", "/api/peer/wiki/key/accept", false},
		{"PATCH", "/api/system/prefs", false},
		{"GET", "/api/system", false},
	} {
		fwd, ok := allowVia(c.method, c.path)
		if ok != c.ok {
			t.Errorf("%s %s: %v, 바람 %v", c.method, c.path, ok, c.ok)
		}
		if ok && strings.Contains(fwd, "deleted") {
			t.Errorf("%s %s: 쿼리가 넘어감 %s", c.method, c.path, fwd)
		}
	}
}
