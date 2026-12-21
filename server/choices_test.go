package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const twoSuggestions = `[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"git push:*"}],"behavior":"allow","destination":"localSettings"},{"type":"setMode","mode":"acceptEdits","destination":"session"}]`

// 제안 2개면 선택지는 허락 + 제안 2 + 거절 = 4개, 제안이 없으면 허락·거절 2개(화면은 Suggest 수로 버튼을 만든다).
func TestSuggestionsBecomeChoices(t *testing.T) {
	opts := []PermOpt{}
	for _, sg := range splitSuggestions(json.RawMessage(twoSuggestions)) {
		opts = append(opts, describeSuggestion(sg))
	}
	if len(opts) != 2 || 2+len(opts) != 4 {
		t.Fatalf("제안 수: %d", len(opts))
	}
	if opts[0].Kind != "rules" || opts[0].Items[0] != "Bash(git push:*)" || opts[0].Scope != "localSettings" || !strings.Contains(opts[0].Text, "이 프로젝트") {
		t.Fatalf("규칙 제안: %+v", opts[0])
	}
	if opts[1].Kind != "mode" || opts[1].Mode != "acceptEdits" || !strings.Contains(opts[1].Text, "이 세션 동안") {
		t.Fatalf("모드 제안: %+v", opts[1])
	}
	for _, empty := range []string{``, `null`, `[]`} {
		if n := len(splitSuggestions(json.RawMessage(empty))); 2+n != 2 {
			t.Fatalf("빈 제안 %q: %d", empty, n)
		}
	}
}

// 고른 제안 하나만 updatedPermissions로 간다. 없는 번호는 거절.
func TestAlwaysSendsOnlyChosen(t *testing.T) {
	s := testServer()
	pr := &permReq{id: "r1", ch: make(chan []byte, 1), suggestions: splitSuggestions(json.RawMessage(twoSuggestions))}
	wt := &Wait{Kind: "permission", Text: "명령", ReqID: "r1"}
	for _, sg := range pr.suggestions {
		wt.Suggest = append(wt.Suggest, describeSuggestion(sg))
	}
	s.sessions["R-1"] = &Session{ID: "R-1", Agent: "claude", State: "waiting", Wait: wt, perm: pr}
	if w := answerReq(s, "R-1", `{"choice":"always","index":2,"reqId":"r1"}`); w.Code != 400 {
		t.Fatalf("없는 제안이 받아들여짐: %d", w.Code)
	}
	if w := answerReq(s, "R-1", `{"choice":"always","index":1,"reqId":"r1"}`); w.Code != 200 {
		t.Fatalf("답 거절: %d %s", w.Code, w.Body)
	}
	var out struct {
		H struct {
			Decision struct {
				Behavior string            `json:"behavior"`
				Updated  []json.RawMessage `json:"updatedPermissions"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	_ = json.Unmarshal(<-pr.ch, &out)
	if out.H.Decision.Behavior != "allow" || len(out.H.Decision.Updated) != 1 || !strings.Contains(string(out.H.Decision.Updated[0]), "acceptEdits") {
		t.Fatalf("고른 제안만 가야 함: %+v", out.H.Decision)
	}
}

// 거절 이유는 deny message로 Claude에 돌아간다.
func TestDenyWithReason(t *testing.T) {
	s := testServer()
	pr := &permReq{id: "r2", ch: make(chan []byte, 1)}
	s.sessions["R-2"] = &Session{ID: "R-2", Agent: "claude", State: "waiting", Wait: &Wait{Kind: "permission", Text: "명령", ReqID: "r2"}, perm: pr}
	if w := answerReq(s, "R-2", `{"choice":"deny","reqId":"r2","message":"main 말고 새 브랜치에 올려"}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	out := string(<-pr.ch)
	if !strings.Contains(out, `"behavior":"deny"`) || !strings.Contains(out, "새 브랜치에 올려") {
		t.Fatalf("거절 이유가 안 감: %s", out)
	}
}

// 질문: 여러 질문·여러 개 고르기·직접 입력이 updatedInput.answers로 간다. 보인 질문은 그대로.
func TestQuestionAnswersByHook(t *testing.T) {
	s := testServer()
	input := json.RawMessage(`{"questions":[{"question":"어느 쪽?","header":"방식","options":[{"label":"A"},{"label":"B"}]},{"question":"무엇을 넣을까?","header":"기능","options":[{"label":"x"},{"label":"y"}],"multiSelect":true}]}`)
	qs := parseQuestions(input)
	pr := &permReq{id: "q1", ch: make(chan []byte, 1), input: input, questions: qs}
	wt := questionWait(qs)
	wt.ReqID, wt.Hooked = "q1", true
	s.sessions["R-3"] = &Session{ID: "R-3", Agent: "claude", State: "waiting", Wait: wt, perm: pr}
	if len(wt.Questions) != 2 || !wt.Questions[1].Multi {
		t.Fatalf("질문 읽기: %+v", wt.Questions)
	}
	if w := answerReq(s, "R-3", `{"choice":"option","index":0,"reqId":"q1"}`); w.Code != 400 {
		t.Fatalf("질문이 둘인데 번호 하나로 답함: %d", w.Code)
	}
	if w := answerReq(s, "R-3", `{"choice":"answers","reqId":"q1","answers":{"어느 쪽?":"A"}}`); w.Code != 400 {
		t.Fatalf("질문 하나만 답했는데 받아들여짐: %d", w.Code)
	}
	if w := answerReq(s, "R-3", `{"choice":"answers","reqId":"q1","answers":{"어느 쪽?":"둘 다 아님, C로","무엇을 넣을까?":["x","y"]}}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var out struct {
		H struct {
			Decision struct {
				Behavior string `json:"behavior"`
				Input    struct {
					Questions []Question        `json:"questions"`
					Answers   map[string]string `json:"answers"`
				} `json:"updatedInput"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	_ = json.Unmarshal(<-pr.ch, &out)
	d := out.H.Decision
	if d.Behavior != "allow" || len(d.Input.Questions) != 2 || d.Input.Answers["어느 쪽?"] != "둘 다 아님, C로" || d.Input.Answers["무엇을 넣을까?"] != "x, y" {
		t.Fatalf("답이 이상함: %+v", d)
	}
}

// 질문이 하나이고 한 개 고르기면 번호로도 답한다(알림 버튼).
func TestQuestionOptionByIndex(t *testing.T) {
	s := testServer()
	input := json.RawMessage(`{"questions":[{"question":"어느 쪽?","options":[{"label":"A"},{"label":"B"}]}]}`)
	qs := parseQuestions(input)
	pr := &permReq{id: "q2", ch: make(chan []byte, 1), input: input, questions: qs}
	wt := questionWait(qs)
	wt.ReqID, wt.Hooked = "q2", true
	s.sessions["R-4"] = &Session{ID: "R-4", Agent: "claude", State: "waiting", Wait: wt, perm: pr}
	if w := answerReq(s, "R-4", `{"choice":"option","index":1,"reqId":"q2"}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if out := string(<-pr.ch); !strings.Contains(out, `"answers":{"어느 쪽?":"B"}`) {
		t.Fatalf("번호 답: %s", out)
	}
}
