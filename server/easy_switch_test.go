package main

// 이지 모드 스위치(easy.go easyEnabled, 1.4.0은 끔): 꺼져 있으면 비서를 여는 길·줄 세우기·결정 카드·브리핑이 서고, 읽기는 그대로.

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// 이지 시험은 켠 채로 돈다(1.4.0 빌드 값은 끔). 끈 경우는 아래 시험이 서버마다 s.easyOn을 바꿔 본다.
func init() { easyEnabled = true }

func TestEasyOffFresh(t *testing.T) {
	s, calls := easySrv(t)
	s.easyOn = false
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/easy/message", `{"text":"블로그 고쳐 줘"}`},
		{"PATCH", "/api/easy/prefs", `{"agent":"codex"}`},
		{"PATCH", "/api/easy/prefs", `{"brief":{"on":true}}`},
	} {
		if w := easyDo(s, "mac", c.method, c.path, c.body); w.Code != 404 || !strings.Contains(w.Body.String(), "easy-off") {
			t.Fatalf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
	if len(*calls) != 0 || s.easyAssistant() != nil {
		t.Fatalf("꺼져 있는데 비서가 열림: %d", len(*calls))
	}
	if b := s.easy.briefLocked(); b.On || s.easy.st.Agent != "" {
		t.Fatalf("꺼져 있는데 설정이 바뀜: %+v %q", b, s.easy.st.Agent)
	}
	// 읽기는 그대로
	for _, p := range []string{"/api/easy/assistant", "/api/easy/today", "/api/easy/prefs"} {
		if w := easyDo(s, "mac", "GET", p, ""); w.Code != 200 {
			t.Fatalf("읽기 %s: %d %s", p, w.Code, w.Body)
		}
	}
	// 차례 기다림 줄이 돌지 않음: once가 쓰이지 않았다
	s2 := &Server{easy: &easyStore{}}
	s2.easyStartPump()
	ran := false
	s2.easy.once.Do(func() { ran = true })
	if !ran {
		t.Fatal("꺼져 있는데 easyPump 고리가 시작됨")
	}
}

// 켜진 판에서 쓰던 비서가 남아 있을 때 꺼짐: 결정 도구·줄 세우기·브리핑이 서고, 설정 값은 지우지 않는다.
func TestEasyOffExistingAssistant(t *testing.T) {
	s, a := easyStarted(t)
	if w := easyDo(s, "mac", "PATCH", "/api/easy/prefs", `{"brief":{"on":true,"at":"07:30"}}`); w.Code != 200 {
		t.Fatalf("브리핑 켜기 %d", w.Code)
	}
	loc := time.Local
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, loc)
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	s.easy.mu.Lock()
	s.easy.st.Cards = append(s.easy.st.Cards, &easyCard{Ticket: "PA-01-R9", Title: "새벽 끝남", CreatedAt: at(1, 0), DoneAt: at(5, 0)})
	s.easy.mu.Unlock()
	seen := fmt.Sprint(at(-12, 0).UnixMilli())
	if s.easyBriefFor(at(8, 0), seen, nil) == nil {
		t.Fatal("켜져 있을 때 브리핑이 없음(시험 준비)")
	}

	s.easyOn = false
	if s.easyBriefFor(at(8, 0), seen, nil) != nil {
		t.Fatal("꺼져 있는데 브리핑을 실음")
	}
	var today map[string]any
	_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/today?seen="+seen, "").Body.Bytes(), &today)
	if _, ok := today["brief"]; ok {
		t.Fatalf("today에 brief: %v", today)
	}
	if b := s.easy.briefLocked(); !b.On || b.At != "07:30" {
		t.Fatalf("꺼짐이 설정 값을 지움: %+v", b)
	}
	if w := easyDo(s, "mac", "GET", "/api/easy/prefs", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":true`) {
		t.Fatalf("prefs 읽기: %d %s", w.Code, w.Body)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"이어서"}`); w.Code != 404 {
		t.Fatalf("말하기 %d", w.Code)
	}

	// 결정 도구: 목록에서 빠지고 부르면 거절(이지 알림을 내지 않음), status는 남음
	tools := mcpTools(t, s, a)
	if strings.Contains(tools, "railpunch_decide") || !strings.Contains(tools, "railpunch_status") {
		t.Fatalf("도구 목록: %s", tools)
	}
	if out, bad := s.mcpCall(a, "railpunch_decide", json.RawMessage(`{"question":"q","choices":["a","b"]}`)); !bad || !strings.Contains(out, "이지 모드가 꺼져") {
		t.Fatalf("decide: %v %s", bad, out)
	}
	if a.snapshot().Ask != nil {
		t.Fatal("꺼져 있는데 결정 질문이 생김")
	}

}

// 꺼진 판에서 남은 비서 세션은 일을 맡기거나 검토를 열지 못한다(자리가 남아 있어도, 개발총괄 12/13).
func TestEasyOffAssistantNoSpawn(t *testing.T) {
	s, a := easyStarted(t)
	s.easyOn = false
	before := len(s.easy.st.Cards)
	for _, c := range []struct{ name, args string }{
		{"railpunch_request", fmt.Sprintf(`{"project":"%s","prompt":"일 하나","agent":"claude"}`, DefaultID)},
		{"railpunch_review", `{"mode":"review","plan":"계획","agent":"codex"}`},
	} {
		out, bad := s.mcpCall(a, c.name, json.RawMessage(c.args))
		if !bad || !strings.Contains(out, "이지 모드가 꺼져") {
			t.Fatalf("%s: %v %s", c.name, bad, out)
		}
	}
	if n := s.liveChildren(a.ID); n != 0 || len(s.easy.st.Cards) != before || s.easyQueued() != 0 {
		t.Fatalf("꺼져 있는데 일이 열림: 자식 %d, 카드 %d→%d, 줄 %d", n, before, len(s.easy.st.Cards), s.easyQueued())
	}
	// 켜면 다시 맡길 수 있다(1.4.1)
	s.easyOn = true
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(fmt.Sprintf(`{"project":"%s","prompt":"일 하나","agent":"claude"}`, DefaultID))); bad {
		t.Fatalf("켠 뒤 맡기기: %s", out)
	}
}

// 1.4.1 줄에서 켬(사용자 12/13 「지금 켜자」): 빌드 값은 true. 켜도 지금 쓰는 사람(비서를 연 적 없음)에게는
// 저절로 세션이 열리거나 브리핑·줄이 생기지 않는다. 이지는 사람이 이지 모드를 골라 비서에게 말할 때부터다.
func TestEasyOnBuildValueAndQuietStart(t *testing.T) {
	src, err := os.ReadFile("easy.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^var easyEnabled = true\b`).Match(src) {
		t.Fatal("easy.go 빌드 값이 켜져 있지 않음")
	}
	s, calls := easySrv(t)
	if !s.easyOn {
		t.Fatal("서버 스위치가 꺼져 있음")
	}
	s.easyStartPump()
	for _, p := range []string{"/api/easy/assistant", "/api/easy/today", "/api/easy/prefs"} {
		w := easyDo(s, "mac", "GET", p, "")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", p, w.Code, w.Body)
		}
		if p == "/api/easy/today" && strings.Contains(w.Body.String(), `"brief"`) {
			t.Fatalf("브리핑을 켠 적 없는데 today에 brief: %s", w.Body)
		}
	}
	if len(*calls) != 0 || s.easyAssistant() != nil || s.easyQueued() != 0 {
		t.Fatalf("켜기만 했는데 세션 %d·비서 %v·줄 %d", len(*calls), s.easyAssistant() != nil, s.easyQueued())
	}
	if b := s.easy.briefLocked(); b.On {
		t.Fatalf("브리핑 기본값이 켜짐: %+v", b)
	}
}
