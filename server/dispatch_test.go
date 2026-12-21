package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// S38: 디스패처 담당 고르기·Codex 대신·에이전트 고르기·한도 피하기·reuse 에이전트 조건. 에이전트 호출은 바꿔 끼운다.
func TestDispatchAgents(t *testing.T) {
	st := t.TempDir()
	withStateRoot(t, st)
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s.mu.Lock()
	s.sessions["R-1"] = &Session{ID: "R-1", Project: DefaultID, Agent: "codex", State: "idle", GateState: "ok", CreatedAt: now, LastOut: now, Meta: json.RawMessage(`{"id":"D-01","text":"이전 일"}`)}
	s.sessions["R-2"] = &Session{ID: "R-2", Project: DefaultID, Agent: "claude", State: "idle", GateState: "ok", CreatedAt: now, LastOut: now.Add(-time.Minute), Meta: json.RawMessage(`{"id":"D-02","text":"다른 일"}`)}
	s.mu.Unlock()

	installed := map[string]bool{"claude": true, "codex": true}
	oldHas, oldRun := hasCLI, dispatchRun
	defer func() { hasCLI, dispatchRun = oldHas, oldRun }()
	hasCLI = func(p string) bool { return installed[p] }
	var calls []string
	var lastSys string
	answer := map[string]string{}
	fail := map[string]string{}
	dispatchRun = func(_ context.Context, _, agent, model, sys string, _, input []byte) (json.RawMessage, error) {
		calls = append(calls, agent+"/"+model)
		lastSys = sys
		if e := fail[agent]; e != "" {
			return nil, &testErr{e}
		}
		return json.RawMessage(answer[agent]), nil
	}
	task := func(agent, reuse string) string {
		return `{"tasks":[{"project":"` + DefaultID + `","text":"고쳐 줘","reuse":"` + reuse + `","sameTask":true,"clear":false,"why":"기본","agent":"` + agent + `","agentWhy":"검토라 다른 쪽"}],"ask":""}`
	}

	// 1) 옛 화면(agent 없음): Claude가 맡고, 에이전트는 정하지 않는다. 지금 동작 그대로
	answer["claude"] = task("codex", "D-02")
	out, err := s.decide(context.Background(), "고쳐 줘", "", "")
	if err != nil || out.By != "claude" || out.Model != "sonnet" || out.Confirm || out.Tasks[0].Agent != "" || out.Tasks[0].Reuse != "D-02" || strings.Contains(lastSys, "에이전트 고르기") {
		t.Fatalf("옛 경로: %+v %v", out, err)
	}

	// 2) 요청 창에서 claude: reuse는 claude 세션만(codex 세션 D-01은 버림)
	answer["claude"] = task("claude", "D-01")
	out, _ = s.decide(context.Background(), "고쳐 줘", "claude", "")
	if out.Tasks[0].Agent != "claude" || out.Tasks[0].AgentBy != "user" || out.Tasks[0].Reuse != "" {
		t.Fatalf("claude 고정: %+v", out.Tasks[0])
	}

	// 3) auto: 디스패처가 codex를 고름 → 그대로, reuse도 codex 세션이면 유지
	answer["claude"] = task("codex", "D-01")
	out, _ = s.decide(context.Background(), "검토해 줘", "auto", "")
	if tk := out.Tasks[0]; tk.Agent != "codex" || tk.AgentBy != "auto" || tk.AgentWhy != "검토라 다른 쪽" || tk.Reuse != "D-01" || !strings.Contains(lastSys, "에이전트 고르기") {
		t.Fatalf("auto codex: %+v", tk)
	}

	// 4) Claude 한도 → Codex가 대신 판단, Claude를 피함, 고른 claude는 codex로 바뀌고 이유에 한도
	calls = nil
	fail["claude"] = "exit status 1 You've hit your limit · resets 3am"
	answer["codex"] = task("claude", "")
	out, err = s.decide(context.Background(), "고쳐 줘", "auto", "")
	if err != nil || out.By != "codex" || out.Model != "gpt-6-luna" || out.FellBack == "" || len(calls) != 2 || out.Confirm {
		t.Fatalf("대신: %+v %v %v", out, err, calls)
	}
	if tk := out.Tasks[0]; tk.Agent != "codex" || !strings.Contains(tk.AgentWhy, "한도") || !strings.Contains(tk.AgentWhy, "03:00") {
		t.Fatalf("한도 이유: %+v", tk)
	}
	if !isLimited("claude") {
		t.Fatal("한도 기록 안 됨")
	}
	// Codex가 둘로 나누면 확인받는다
	answer["codex"] = `{"tasks":[{"project":"` + DefaultID + `","text":"a","reuse":"","sameTask":true,"clear":false,"why":"","agent":"codex","agentWhy":""},{"project":"` + DefaultID + `","text":"b","reuse":"","sameTask":true,"clear":false,"why":"","agent":"codex","agentWhy":""}],"ask":""}`
	if out, _ := s.decide(context.Background(), "a와 b", "auto", ""); !out.Confirm || len(out.Tasks) != 2 {
		t.Fatalf("Codex 나눔 확인: %+v", out)
	}
	answer["codex"] = task("claude", "")
	// 다음 판단은 한도인 Claude를 뒤로
	calls = nil
	delete(fail, "claude")
	_, _ = s.decide(context.Background(), "고쳐 줘", "auto", "")
	if calls[0] != "codex/gpt-6-luna" {
		t.Fatalf("한도인 쪽을 먼저 부름: %v", calls)
	}

	// 5) 「한도 풀림」 + 설정
	w := httptest.NewRecorder()
	s.dispatchLimitsClear(w, httptest.NewRequest("DELETE", "/api/dispatch/limits?agent=claude", nil))
	if w.Code != 200 || isLimited("claude") {
		t.Fatalf("한도 풀림: %d", w.Code)
	}
	w = httptest.NewRecorder()
	s.dispatchPrefsHandler(w, httptest.NewRequest("PATCH", "/api/dispatch/prefs", bytes.NewReader([]byte(`{"prefer":"codex"}`))))
	if p := s.loadDispatchPrefs(); w.Code != 200 || p.Prefer != "codex" || p.Agent != "auto" {
		t.Fatalf("설정: %d %+v", w.Code, p)
	}
	w = httptest.NewRecorder()
	s.dispatchPrefsHandler(w, httptest.NewRequest("PATCH", "/api/dispatch/prefs", bytes.NewReader([]byte(`{"agent":"gemini"}`))))
	if w.Code != 400 {
		t.Fatalf("잘못된 값: %d", w.Code)
	}

	// 6) Codex만 설치: Codex가 판단, 고른 claude는 codex로(설치 안 됨)
	installed["claude"] = false
	calls = nil
	answer["codex"] = task("claude", "")
	out, err = s.decide(context.Background(), "고쳐 줘", "auto", "")
	if err != nil || len(calls) != 1 || calls[0] != "codex/gpt-6-luna" || out.Tasks[0].Agent != "codex" {
		t.Fatalf("Codex만: %+v %v %v", out, err, calls)
	}
	// 7) 아무것도 없음
	installed["codex"] = false
	if _, err := s.decide(context.Background(), "고쳐 줘", "auto", ""); err == nil {
		t.Fatal("에이전트 없이 성공")
	}
}

type testErr struct{ s string }

func (e *testErr) Error() string { return e.s }

func TestParseReset(t *testing.T) {
	loc := time.Local
	at := func(h, m int) time.Time { return time.Date(2026, 12, 6, h, m, 0, 0, loc) }
	for _, c := range []struct {
		text string
		now  time.Time
		want time.Time
	}{
		{"You've hit your limit · resets 3am", at(1, 0), at(3, 0)},
		{"You've hit your limit · resets 3am", at(4, 0), at(3, 0).AddDate(0, 0, 1)},
		{"resets 3:30pm (Asia/Seoul)", at(12, 0), at(15, 30)},
		{"resets 12am", at(20, 0), at(0, 0).AddDate(0, 0, 1)},
		{"limit reached", at(10, 0), at(13, 0)},
		{"resets 99pm", at(10, 0), at(13, 0)},
	} {
		if got := parseReset(c.text, c.now); !got.Equal(c.want) {
			t.Errorf("%q @%s: %s, want %s", c.text, c.now.Format("15:04"), got, c.want)
		}
	}
	if limitText.MatchString("이 함수는 usage limit 문구를 다룬다") {
		t.Error("일반 글을 한도로 봄")
	}
	if !limitText.MatchString("ERROR: You've hit your usage limit.") || !limitText.MatchString("usage_limit_reached") {
		t.Error("한도 문구를 못 봄")
	}
}
