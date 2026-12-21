package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// 「Codex를 Claude만큼」 4·5: notify 칸 이름(물어본 듯·세션 번호), 서브에이전트 이벤트

func TestCodexNotifyFields(t *testing.T) {
	s, sess, _ := codexPermServer(t)
	send := func(body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/hook/C-01", strings.NewReader(body))
		r.SetPathValue("id", "C-01")
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		s.hook(w, r)
		if w.Code != 200 {
			t.Fatalf("훅 %d", w.Code)
		}
	}
	sess.mu.Lock()
	sess.State = "working"
	sess.mu.Unlock()
	send(`{"type":"agent-turn-complete","thread-id":"019a2b3c-0000-7000-8000-00000000000a","turn-id":"t1","cwd":"/x","input-messages":["hi"],"last-assistant-message":"이 방식으로 바꿀까요?"}`)
	sess.mu.Lock()
	askQ, st, sid := sess.askQ, sess.State, sess.CodexSID
	sess.mu.Unlock()
	if !askQ || st != "idle" || sid != "019a2b3c-0000-7000-8000-00000000000a" {
		t.Fatalf("notify 칸: askQ %v state %s sid %q", askQ, st, sid)
	}
	send(`{"type":"agent-turn-complete","thread-id":"019a2b3c-0000-7000-8000-00000000000a","last-assistant-message":"다 했습니다."}`)
	sess.mu.Lock()
	askQ, sid = sess.askQ, sess.CodexSID
	sess.mu.Unlock()
	if askQ || sid != "019a2b3c-0000-7000-8000-00000000000a" {
		t.Fatalf("물음표 아님: askQ %v sid %q", askQ, sid)
	}
	// 훅(Stop)의 last_assistant_message가 있으면 그것이 먼저
	send(`{"hook_event_name":"Stop","last_assistant_message":"끝났나요?","last-assistant-message":"아님."}`)
	sess.mu.Lock()
	askQ = sess.askQ
	sess.mu.Unlock()
	if !askQ {
		t.Fatal("훅 칸이 먼저여야 함")
	}
}

func TestCodexSubagents(t *testing.T) {
	withCodexMCP(t, false, "")
	m := cPairs(codexArgs(false))
	for _, ev := range []string{"SubagentStart", "SubagentStop"} {
		if v := m["hooks."+ev]; !strings.Contains(v, "timeout=5") || strings.Contains(v, "wait=1") {
			t.Fatalf("%s 훅 등록: %q", ev, v)
		}
	}
	s, sess, _ := codexPermServer(t)
	send := func(body string) {
		r := httptest.NewRequest("POST", "/api/hook/C-01", strings.NewReader(body))
		r.SetPathValue("id", "C-01")
		r.Header.Set("Authorization", "Bearer tok")
		s.hook(httptest.NewRecorder(), r)
	}
	send(`{"hook_event_name":"UserPromptSubmit"}`)
	send(`{"hook_event_name":"SubagentStart","agent_id":"a1","agent_type":"worker"}`)
	if sn := sess.snapshot(); sn.Subagents.Running != 1 {
		t.Fatalf("서브에이전트 시작: %+v", sn.Subagents)
	}
	send(`{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"worker"}`)
	if sn := sess.snapshot(); sn.Subagents.Running != 0 || sn.Subagents.Total != 1 {
		t.Fatalf("서브에이전트 끝: %+v", sn.Subagents)
	}
}

// 9: 서브에이전트가 보낸 메시지 표시 — Codex 도구 이름(같은 mcp__서버__도구 꼴, 이름이 부딪히면 railpunch_session)
func TestRailpunchToolName(t *testing.T) {
	for name, want := range map[string]bool{
		"mcp__railpunch__railpunch_send":         true,
		"mcp__railpunch_session__railpunch_send": true,
		"mcp__railpunch__railpunch_sessions":     false,
		"mcp__other__railpunch_send":             false,
		"railpunch_send":                         false,
		"mcp__railpunch__railpunch_send_x":       false,
	} {
		if isRailpunchTool(name, "railpunch_send") != want {
			t.Errorf("%s: %v 기대", name, want)
		}
	}
}
