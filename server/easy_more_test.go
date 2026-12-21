package main

// 이지 1.4.1 실사용 의견: 결과물 링크 제목·직접 카드 주소, 마무리하는 중(phase wrapping), 추천 행동(suggest), 검토 맡기기(POST /api/easy/review).

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const easyDocLine = "레포트를 다 썼습니다: [‘운수 좋은 날’의 문학사적 위상](https://claude.ai/artifact/ExampleDocument0000000)\n\n확인해 주세요."

func assistantGet(t *testing.T, s *Server) map[string]any {
	t.Helper()
	var m map[string]any
	_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/assistant", "").Body.Bytes(), &m)
	return m
}

func phaseOf(m map[string]any) string {
	as, _ := m["assistant"].(map[string]any)
	p, _ := as["phase"].(string)
	return p
}

func TestEasyDirectDocOutputs(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_status", json.RawMessage(`{"ticket":"self","title":"레포트"}`)); bad {
		t.Fatal(out)
	}
	a.mu.Lock()
	a.Outputs = nil // 터미널 화면에서는 링크 글자만 보여 주소를 못 잡은 경우(12/13 실사용)
	a.mu.Unlock()
	s.easyOnStop(a, easyDocLine)
	s.easy.mu.Lock()
	last := s.easy.items[len(s.easy.items)-1]
	var self *easyCard
	for _, c := range s.easy.st.Cards {
		if c.Self {
			self = c
		}
	}
	s.easy.mu.Unlock()
	if len(last.Outputs) != 1 || last.Outputs[0].Title != "‘운수 좋은 날’의 문학사적 위상" {
		t.Fatalf("비서 말 결과물 제목 %+v", last.Outputs)
	}
	if self == nil || len(self.Outputs) != 1 || self.Outputs[0].URL != "https://claude.ai/artifact/ExampleDocument0000000" {
		t.Fatalf("직접 카드 결과물 %+v", self)
	}
	outs := storeOuts(t, s, "?kind=artifact")
	if len(outs) != 1 || outs[0].Ticket != self.Ticket || outs[0].Title == "" {
		t.Fatalf("저장소 결과물(카드에 묶이고 한 번만) %+v", outs)
	}
	if d := storeOuts(t, s, "?kind=done"); len(d) != 1 || d[0].Title != "레포트를 다 썼습니다: ‘운수 좋은 날’의 문학사적 위상" {
		t.Fatalf("끝난 일 문장에 주소가 남음 %+v", d)
	}
	if mdLinkTitle("[a]\n(b](https://x)", "https://x") != "" || mdLinkTitle("주소 https://x", "https://x") != "" {
		t.Fatal("링크 꼴이 아닌 글에서 제목을 뽑음")
	}
}

func TestEasyWrapping(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"조사","agent":"codex"}`)); bad {
		t.Fatal(out)
	}
	child := s.get(s.easy.st.Cards[0].Ticket)
	s.easy.add(easyItem{Role: "assistant", Text: "맡겼습니다."})
	a.mu.Lock()
	a.State = "idle"
	a.mu.Unlock()
	if p := phaseOf(assistantGet(t, s)); p != "" {
		t.Fatalf("쉬는 중에 %q", p)
	}
	// 맡긴 일이 아직 일하는 중이면 마무리가 아니다
	a.mu.Lock()
	a.State = "working"
	a.mu.Unlock()
	child.mu.Lock()
	child.State = "working"
	child.mu.Unlock()
	if p := phaseOf(assistantGet(t, s)); p != "" {
		t.Fatalf("맡긴 일이 도는데 %q", p)
	}
	// 결과가 와서(비서 마지막 말 뒤에 끝남) 비서가 최종 대답을 쓰는 중
	time.Sleep(5 * time.Millisecond)
	doneQuiet(s, child, 0, true)
	if p := phaseOf(assistantGet(t, s)); p != "wrapping" {
		t.Fatalf("마무리하는 중이 아님 %q", p)
	}
	// 비서가 직접 하는 일을 열었으면 마무리가 아니라 일하는 중
	if out, bad := s.mcpCall(a, "railpunch_status", json.RawMessage(`{"ticket":"self","title":"정리"}`)); bad {
		t.Fatal(out)
	}
	if p := phaseOf(assistantGet(t, s)); p != "" {
		t.Fatalf("직접 하는 일이 열려 있는데 %q", p)
	}
	s.easy.mu.Lock()
	for _, c := range s.easy.st.Cards {
		if c.Self {
			c.DoneAt = time.Now().Add(-time.Hour)
		}
	}
	s.easy.mu.Unlock()
	// 비서가 대답한 뒤 사람이 새로 물어 다시 일하면(끝난 일은 지난 말보다 앞) 마무리가 아니다
	s.easy.add(easyItem{Role: "assistant", Text: "끝났습니다."})
	s.easy.add(easyItem{Role: "user", Text: "하나 더"})
	if p := phaseOf(assistantGet(t, s)); p != "" {
		t.Fatalf("새 물음에 %q", p)
	}
}

func TestEasySuggest(t *testing.T) {
	s, a := easyStarted(t)
	st := func(args string) (string, bool) { return s.mcpCall(a, "railpunch_status", json.RawMessage(args)) }
	if _, bad := st(`{"suggest":["하나만"]}`); !bad {
		t.Fatal("하나짜리 suggest를 받음")
	}
	if _, bad := st(`{"suggest":["가","나","다","라"]}`); !bad {
		t.Fatal("넷짜리 suggest를 받음")
	}
	if _, bad := st(`{"suggest":["` + strings.Repeat("가", easySuggestMax+1) + `","나"]}`); !bad {
		t.Fatal("긴 suggest를 받음")
	}
	if out, bad := st(`{"chat":"레포트를 씀","suggest":["참고 문헌 확인해 줘","Codex로 검토해 줘"]}`); bad {
		t.Fatal(out)
	}
	s.easy.add(easyItem{Role: "assistant", Text: "다 썼습니다."})
	if _, ok := assistantGet(t, s)["suggest"]; ok {
		t.Fatal("끝난 것 같음 전에 suggest가 옴")
	}
	doneQuiet(s, a, time.Minute, true)
	m := assistantGet(t, s)
	sg, _ := m["suggest"].([]any)
	if m["settled"] == float64(0) || len(sg) != 2 || sg[1] != "Codex로 검토해 줘" {
		t.Fatalf("suggest %v settled %v", m["suggest"], m["settled"])
	}
	s.easy.add(easyItem{Role: "user", Text: "참고 문헌 확인해 줘"})
	s.easy.mu.Lock()
	n := len(s.easy.st.Suggest)
	s.easy.mu.Unlock()
	if n != 0 {
		t.Fatal("사람 말 뒤에도 지난 추천 행동이 남음")
	}
}

func TestEasyReviewAsk(t *testing.T) {
	s, a := easyStarted(t)
	if w := easyDo(s, "mac", "POST", "/api/easy/review", ""); w.Code != 404 {
		t.Fatalf("끝난 일 없음 %d %s", w.Code, w.Body)
	}
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"레포트 써 줘","agent":"claude"}`)); bad {
		t.Fatal(out)
	}
	c := s.easy.st.Cards[0]
	doneQuiet(s, s.get(c.Ticket), time.Minute, true)
	doneQuiet(s, a, time.Minute, true)
	s.easy.add(easyItem{Role: "assistant", Text: "다 썼습니다."})
	if rv, _ := assistantGet(t, s)["review"].(map[string]any); rv["agent"] != "codex" || rv["card"] != c.Ticket {
		t.Fatalf("검토 칩 %v", rv)
	}
	w := easyDo(s, "mac", "POST", "/api/easy/review", "")
	var out struct {
		Agent, Card string
		Queued      bool
		Item        easyItem
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || out.Agent != "codex" || out.Card != c.Ticket || out.Item.Role != "user" || out.Item.Text != "「레포트 써 줘」을 Codex에게 검토 맡겨 줘" {
		t.Fatalf("검토 맡기기 %d %s", w.Code, w.Body)
	}
	// 마지막 작업 세션이 Codex면 Claude에게, 그 에이전트를 쓸 수 없으면 409
	s.easy.mu.Lock()
	c.Workers = append(c.Workers, &easyWorker{Ticket: "PA-01-R999", Agent: "codex", DoneAt: time.Now()})
	s.easy.mu.Unlock()
	s.easy.add(easyItem{Role: "assistant", Text: "맡겼습니다."})
	doneQuiet(s, a, time.Minute, true)
	if rv, _ := assistantGet(t, s)["review"].(map[string]any); rv["agent"] != "claude" { // 칩도 서버와 같은 규칙(마지막 일꾼의 반대)
		t.Fatalf("일꾼 뒤 검토 칩 %v", rv)
	}
	old := hasCLI
	hasCLI = func(p string) bool { return p == "codex" }
	w = easyDo(s, "mac", "POST", "/api/easy/review", `{"ticket":"`+c.Ticket+`"}`)
	hasCLI = old
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"no-agent"`) || !strings.Contains(w.Body.String(), `"agent":"claude"`) {
		t.Fatalf("쓸 수 없는 에이전트 %d %s", w.Code, w.Body)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/review", `{"ticket":"PA-77-R1"}`); w.Code != 404 {
		t.Fatalf("없는 카드 %d", w.Code)
	}
	if w := easyDo(s, "", "POST", "/api/easy/review", ""); w.Code == 200 {
		t.Fatal("주체 없는 요청을 받음")
	}
}

func TestEasyReviewingPhase(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"레포트","agent":"claude"}`)); bad {
		t.Fatal(out)
	}
	c := s.easy.st.Cards[0]
	doneQuiet(s, s.get(c.Ticket), time.Minute, true)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"검토","agent":"codex","role":"검토 담당","card":"`+c.Ticket+`"}`)); bad {
		t.Fatal(out)
	}
	rev := s.get(c.Workers[0].Ticket)
	rev.mu.Lock()
	rev.State = "working"
	rev.mu.Unlock()
	a.mu.Lock()
	a.State = "idle"
	a.mu.Unlock()
	if p := phaseOf(assistantGet(t, s)); p != "reviewing" {
		t.Fatalf("검토 기다리는 중이 아님 %q", p)
	}
	rev.mu.Lock()
	rev.State = "idle"
	rev.mu.Unlock()
	s.easyOnStop(rev, "검토 끝.")
	if p := phaseOf(assistantGet(t, s)); p == "reviewing" {
		t.Fatal("검토가 끝났는데 reviewing")
	}
}
