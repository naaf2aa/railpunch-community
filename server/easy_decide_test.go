package main

// 이지 모드 E2(easy_decide.go): railpunch_status·railpunch_decide는 비서만, 꼴 검사, 준 칸만 바뀜, 결정은 ask와 같은 답하기 길(409 stale·고른 id),
// 결정 답은 중대 결정 관문을 건드리지 않음, 비서 세션의 휴대폰 관문은 이지 판정(ref easy).

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func easyStarted(t *testing.T) (*Server, *Session) {
	t.Helper()
	s, _ := easySrv(t)
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"x"}`); w.Code != 200 {
		t.Fatalf("비서 열기 %d", w.Code)
	}
	a := s.easyAssistant()
	a.mu.Lock()
	a.initPending = false
	a.mu.Unlock()
	return s, a
}

func mcpTools(t *testing.T, s *Server, sess *Session) string {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/mcp/"+sess.ID, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	r.SetPathValue("id", sess.ID)
	r.Header.Set("Authorization", "Bearer "+sess.hookToken)
	w := httptest.NewRecorder()
	s.mcp(w, r)
	return w.Body.String()
}

func TestEasyStatusTool(t *testing.T) {
	s, a := easyStarted(t)
	out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"RSS 고치기","agent":"claude"}`))
	if bad {
		t.Fatal(out)
	}
	ticket := s.easy.st.Cards[0].Ticket
	child := s.get(ticket)
	// 도구 목록: 비서에게만
	if l := mcpTools(t, s, a); !strings.Contains(l, "railpunch_status") || !strings.Contains(l, "railpunch_decide") {
		t.Fatal("비서 도구 목록에 없음")
	}
	if l := mcpTools(t, s, child); strings.Contains(l, "railpunch_status") || strings.Contains(l, "railpunch_decide") {
		t.Fatal("작업 세션 도구 목록에 비서 도구가 보임")
	}
	if out, bad := s.mcpCall(child, "railpunch_status", json.RawMessage(`{"ticket":"`+ticket+`"}`)); !bad || !strings.Contains(out, "비서 세션만") {
		t.Fatalf("작업 세션이 씀: %s", out)
	}
	call := func(args string) (string, bool) { return s.mcpCall(a, "railpunch_status", json.RawMessage(args)) }
	for _, bad := range []string{
		`{"ticket":"X-99"}`,
		`{"ticket":"` + ticket + `","steps":["하나"]}`,
		`{"ticket":"` + ticket + `","steps":["a","b","c","d","e"]}`,
		`{"ticket":"` + ticket + `","steps":["쓰기","검토"],"step":2}`,
		`{"ticket":"` + ticket + `","lines":[{"agent":"gpt","text":"x"}]}`,
		`{"ticket":"` + ticket + `","lines":[{"text":""}]}`,
		`{"ticket":"` + ticket + `","title":"` + strings.Repeat("가", 61) + `"}`,
	} {
		if out, isErr := call(bad); !isErr {
			t.Errorf("받으면 안 됨 %s: %s", bad, out)
		}
	}
	if out, isErr := call(`{"ticket":"` + ticket + `","title":"RSS 날짜","steps":["쓰기","검토","승인"],"step":1,"lines":[{"agent":"claude","text":"문구 2곳 · 테스트 14개 통과","done":true},{"agent":"codex","text":"읽기 전용으로 검토 중"}]}`); isErr {
		t.Fatal(out)
	}
	// 준 칸만 바뀜
	if out, isErr := call(`{"ticket":"` + ticket + `","summary":"RSS 날짜 형식을 고쳤습니다.‮"}`); isErr {
		t.Fatal(out)
	}
	var d struct{ Working []easyCardView }
	_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/today", "").Body.Bytes(), &d)
	v := d.Working[0]
	if v.Title != "RSS 날짜" || v.Status == nil || v.Status.Step != 1 || len(v.Status.Steps) != 3 || len(v.Status.Lines) != 2 || v.Line != nil {
		t.Fatalf("카드: %+v", v)
	}
	if !strings.Contains(v.Status.Summary, "⟪U+202E⟫") {
		t.Fatalf("방향 문자가 보이게 바뀌지 않음: %q", v.Status.Summary)
	}
	// steps를 줄이면 step이 맞게 당겨짐
	call(`{"ticket":"` + ticket + `","step":2}`)
	if _, isErr := call(`{"ticket":"` + ticket + `","steps":["쓰기","끝"]}`); isErr {
		t.Fatal("steps 줄이기")
	}
	if st := s.easy.cardLocked(ticket).Status; st.Step != 1 {
		t.Fatalf("step %d", st.Step)
	}
}

func TestEasyDecideTool(t *testing.T) {
	s, a := easyStarted(t)
	s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"PR 만들기","agent":"claude"}`))
	ticket := s.easy.st.Cards[0].Ticket
	call := func(args string) (string, bool) { return s.mcpCall(a, "railpunch_decide", json.RawMessage(args)) }
	for _, bad := range []string{
		`{"question":"올릴까요?","actions":[]}`,
		`{"question":"올릴까요?","actions":[{"id":"a","label":"1"},{"id":"b","label":"2"},{"id":"c","label":"3"}]}`,
		`{"question":"올릴까요?","actions":[{"id":"Push","label":"올리기"}]}`,
		`{"question":"올릴까요?","actions":[{"id":"push","label":"올리기"},{"id":"push","label":"다시"}]}`,
		`{"question":"올릴까요?","actions":[{"id":"push","label":"올리기"}],"primary":"later"}`,
		`{"question":"","actions":[{"id":"push","label":"올리기"}]}`,
		`{"question":"올릴까요?","actions":[{"id":"push","label":"올리기"}],"ticket":"Z-01"}`,
		`{"question":"올릴까요?","actions":[{"id":"push","label":"올리기"}],"facts":{"undo":"` + strings.Repeat("가", 61) + `"}}`,
	} {
		if out, isErr := call(bad); !isErr {
			t.Errorf("받으면 안 됨 %s: %s", bad, out)
		}
	}
	if out, bad := s.mcpCall(s.get(ticket), "railpunch_decide", json.RawMessage(`{"question":"q","actions":[{"id":"a","label":"b"}]}`)); !bad || !strings.Contains(out, "railpunch_ask") {
		t.Fatalf("작업 세션이 결정을 씀: %s", out)
	}
	out, bad := call(`{"question":"shop-app PR을 올릴까요?","detail":"테스트 통과","facts":{"where":"shop-app · main","who":"Claude가 쓰고 Codex가 검토","undo":"PR 닫기"},"actions":[{"id":"push","label":"올리기"},{"id":"later","label":"나중에"}],"files":["a.go","b.go"],"ticket":"` + ticket + `"}`)
	if bad || !strings.Contains(out, "대신하지 않습니다") {
		t.Fatalf("결정: %v %s", bad, out)
	}
	ask := a.snapshot().Ask
	if ask == nil || len(ask.Options) != 2 || ask.Options[0] != "올리기" {
		t.Fatalf("열린 질문: %+v", ask)
	}
	// 확인할 것: kind decide + 결정 모양, 대화에 review 줄
	w := easyDo(s, "mac", "GET", "/api/easy/today", "")
	if !strings.Contains(w.Body.String(), `"kind":"decide"`) || !strings.Contains(w.Body.String(), `"primary":"push"`) || !strings.Contains(w.Body.String(), `"undo":"PR 닫기"`) {
		t.Fatalf("today: %s", w.Body)
	}
	if b := easyDo(s, "mac", "GET", "/api/easy/assistant", "").Body.String(); !strings.Contains(b, `"role":"review"`) || !strings.Contains(b, `"decisions":{"`+ask.ID) {
		t.Fatalf("대화: %s", b)
	}
	// 관문을 건드리지 않는다
	gs := a.snapshot().GateState
	// 다른 id면 409 stale
	answer := func(body string) *httptest.ResponseRecorder {
		r := macReq("POST", "/api/sessions/"+a.ID+"/ask/answer", body)
		r.SetPathValue("id", a.ID)
		w := httptest.NewRecorder()
		s.askAnswer(w, r)
		return w
	}
	if w := answer(`{"id":"ask-zzz","choice":0}`); w.Code != 409 {
		t.Fatalf("stale %d", w.Code)
	}
	if w := answer(`{"id":"` + ask.ID + `","choice":0}`); w.Code != 200 {
		t.Fatalf("답 %d %s", w.Code, w.Body)
	}
	got := a.term.(*fakeTerm).String()
	if !strings.Contains(got, "고름: push 「올리기」") || !strings.Contains(got, "중대 결정 확인을 대신하지 않습니다") {
		t.Fatalf("넣은 답: %q", got)
	}
	if a.snapshot().GateState != gs || a.decideHold.Load() != nil {
		t.Fatal("결정 답이 관문 상태를 바꿈")
	}
	d := s.easyDecisionFor(a.ID, ask.ID)
	if d == nil || d.State != "answered" || d.Choice != "push" || d.DoneAt == nil {
		t.Fatalf("결정 기록: %+v", d)
	}
	if strings.Contains(easyDo(s, "mac", "GET", "/api/easy/today", "").Body.String(), `"kind":"decide"`) {
		t.Fatal("답한 결정이 확인할 것에 남음")
	}
	// 새 결정을 보통 질문이 바꾸면 replaced
	call(`{"question":"배포할까요?","actions":[{"id":"deploy","label":"배포하기"}]}`)
	d2 := a.snapshot().Ask
	s.mcpCall(a, "railpunch_ask", json.RawMessage(`{"question":"어느 쪽?","options":["가","나"]}`))
	if x := s.easyDecisionFor(a.ID, d2.ID); x == nil || x.State != "replaced" {
		t.Fatalf("바뀐 결정: %+v", x)
	}
	// 보통 ask 답은 그대로(고름: 1. 가)
	ask3 := a.snapshot().Ask
	if w := answer(`{"id":"` + ask3.ID + `","choice":0}`); w.Code != 200 || !strings.Contains(a.term.(*fakeTerm).String(), "고름: 1. 가") {
		t.Fatalf("보통 ask 답 %d", w.Code)
	}
}

// 비서 세션에 직접 넣는 입력(자세히 보기)도 이지 판정: 관문 켠 프로젝트가 있으면 막고 ref는 easy.
func TestEasyAssistantInputGate(t *testing.T) {
	s, a := easyStarted(t)
	s.projects.mu.Lock()
	s.projects.find(DefaultID).PhoneGate = true
	s.projects.mu.Unlock()
	w := httptest.NewRecorder()
	r := devReq("POST", "/", `{"text":"x"}`)
	r.SetPathValue("id", a.ID)
	s.input(w, r)
	var e map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	if w.Code != 403 || e["code"] != "gate-required" || e["ref"] != "easy" {
		t.Fatalf("비서 입력 관문: %d %v", w.Code, e)
	}
	if gateRef(&Session{ID: "R-01"}) != "R-01" {
		t.Fatal("보통 세션 ref")
	}
}
