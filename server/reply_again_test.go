package main

// 맡긴 세션의 두 번째 결과: 부모 메시지로 시작한 턴 끝에 다시 돌려줌, 직접 send했으면·사람이 친 턴·다른 세션 메시지면 돌려주지 않음.

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReplyAgainAfterParentMessage(t *testing.T) {
	s, child, ft := replyServer(t)
	child.Agent, child.Replied, child.hookToken, child.State = "codex", true, "ct", "idle" // 첫 결과는 이미 돌려줌
	hook := func(body string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/hook/"+child.ID, strings.NewReader(body))
		r.SetPathValue("id", child.ID)
		r.Header.Set("Authorization", "Bearer ct")
		s.hook(w, r)
	}
	results := func() int {
		time.Sleep(50 * time.Millisecond)
		return strings.Count(ft.String(), "[R-09-R7 결과]")
	}
	turn := func(reply string) { // 부모 메시지로 시작한 턴 → 일 → 끝(replyBack은 직접 불러 시간을 맞춤)
		hook(`{"hook_event_name":"UserPromptSubmit"}`)
		child.mu.Lock()
		child.lastReply = reply
		child.mu.Unlock()
		s.replyBack(child)
	}
	fromParent := func(id string) {
		s.msgs.add(Msg{ID: id, From: "R-02", FromSession: "R-02", ToSession: child.ID, Project: DefaultID})
		if err := s.deliverNow(child, PendingMsg{ID: id, From: "R-02", Text: "감사 지적 고쳐 줘"}, false); err != nil {
			t.Fatal(err)
		}
	}

	// 사람이 직접 친 턴: 돌려주지 않는다
	turn("사람 턴 답")
	if n := results(); n != 0 {
		t.Fatalf("사람 턴인데 결과 %d", n)
	}

	// 부모 메시지가 들어갔지만 아직 그 메시지로 턴이 시작되지 않음(일하는 중 들어감): 지금 턴 끝에는 돌려주지 않는다
	fromParent("m1")
	s.replyBack(child)
	if n := results(); n != 0 {
		t.Fatalf("메시지를 읽기 전 턴 끝에 결과 %d", n)
	}
	turn("다 고쳤습니다")
	if n := results(); n != 1 || !strings.Contains(ft.String(), "다 고쳤습니다") {
		t.Fatalf("두 번째 결과 %d: %q", n, ft.String())
	}
	s.replyBack(child) // 한 번만
	if n := results(); n != 1 {
		t.Fatalf("같은 턴 두 번 %d", n)
	}

	// 그 턴에 부모에게 직접 send했으면 건너뛴다
	fromParent("m2")
	hook(`{"hook_event_name":"UserPromptSubmit"}`)
	if out, bad := s.mcpCall(child, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"끝났습니다"}`)); bad {
		t.Fatal(out)
	}
	s.replyBack(child)
	if n := results(); n != 1 {
		t.Fatalf("직접 send한 턴에도 결과 %d", n)
	}

	// 부모가 아닌 세션의 메시지는 표시를 세우지 않는다
	if err := s.deliverNow(child, PendingMsg{ID: "m3", From: "R-01", Text: "참고"}, false); err != nil {
		t.Fatal(err)
	}
	turn("참고 답")
	if n := results(); n != 1 {
		t.Fatalf("다른 세션 메시지에 결과 %d", n)
	}
}

// 재시작 전에 시작해 재시작 뒤에 끝난 도구(결정 id가 옛 서버 메모리에만 있음)의 PostToolUse만 와도 꺼짐이 아니다(12/13 23:16 배포 뒤 검토).
// 이 서버에서 턴 경계를 본 뒤의 결정 훅 없는 도구는 그대로 꺼짐.
func TestGateNoDeadForToolAcrossRestart(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	sess.Agent, sess.GateState, sess.CreatedAt = "codex", "", decideBoot.Add(-time.Hour)
	send := func(body string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/hook/"+sess.ID, strings.NewReader(body))
		r.SetPathValue("id", sess.ID)
		r.Header.Set("Authorization", "Bearer tok")
		s.hook(w, r)
	}
	sess.mu.Lock()
	sess.decideGot = true // 재시작 뒤 결정 훅 하나를 받음
	sess.decidePendAddLocked("new1")
	sess.mu.Unlock()
	send(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"old1"}`) // 재시작 전에 시작한 Bash
	if st := sess.snapshot().GateState; st == "dead" {
		t.Fatal("재시작 전에 시작한 도구의 PostToolUse만 와도 꺼짐")
	}
	send(`{"hook_event_name":"Stop"}`)
	send(`{"hook_event_name":"UserPromptSubmit"}`)
	send(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"x2"}`)
	if st := sess.snapshot().GateState; st != "dead" {
		t.Fatalf("턴 경계 뒤 결정 훅 없는 도구는 꺼짐: %q", st)
	}
}
