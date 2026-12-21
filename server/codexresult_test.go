package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 12/11 검토: Codex 맡긴 일 결과가 일찍(서브에이전트 턴의 notify를 본 세션 Stop으로 봄),
// 화면 글로(lastWords가 Codex 원문을 읽지 않음)왔던 것

const (
	cxMainSID  = "019b0000-0000-7000-8000-0000000000a1"
	cxChildSID = "019b0000-0000-7000-8000-0000000000b2"
)

func cxSend(t *testing.T, s *Server, body string) {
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

func cxState(sess *Session) (state, sid, reply string) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.State, sess.CodexSID, sess.lastReply
}

// 훅을 믿은 세션: 서브에이전트 턴의 notify(thread-id가 자식)가 와도 본 세션은 일하는 중이고,
// 본 세션 Stop 훅에서만 쉬는 중이 되며 그 last_assistant_message가 결과 본문이 된다.
func TestCodexSubagentNotifyNotTurnEnd(t *testing.T) {
	s, sess, _ := codexPermServer(t)
	cxSend(t, s, `{"hook_event_name":"SessionStart","session_id":"`+cxMainSID+`"}`)
	cxSend(t, s, `{"hook_event_name":"UserPromptSubmit","session_id":"`+cxMainSID+`"}`)
	cxSend(t, s, `{"hook_event_name":"SubagentStart","session_id":"`+cxMainSID+`","agent_id":"a1","agent_type":"worker"}`)
	cxSend(t, s, `{"hook_event_name":"SubagentStop","session_id":"`+cxMainSID+`","agent_id":"a1","agent_type":"worker","last_assistant_message":"하위 검토 끝"}`)
	cxSend(t, s, `{"type":"agent-turn-complete","thread-id":"`+cxChildSID+`","turn-id":"t9","last-assistant-message":"하위 검토 끝"}`)
	if st, sid, reply := cxState(sess); st != "working" || sid != cxMainSID || reply != "" {
		t.Fatalf("서브에이전트 notify 뒤: state %s sid %s reply %q", st, sid, reply)
	}
	if sn := sess.snapshot(); sn.State != "working" {
		t.Fatalf("내보내는 상태 %s", sn.State)
	}
	// 본 세션 턴 끝(Stop 훅) 뒤에 오는 본 스레드 notify도 상태를 다시 건드리지 않는다
	cxSend(t, s, `{"hook_event_name":"Stop","session_id":"`+cxMainSID+`","last_assistant_message":"  diff를 만들었습니다: /tmp/a.diff  "}`)
	cxSend(t, s, `{"type":"agent-turn-complete","thread-id":"`+cxMainSID+`","last-assistant-message":"다른 글"}`)
	if st, sid, reply := cxState(sess); st != "idle" || sid != cxMainSID || reply != "diff를 만들었습니다: /tmp/a.diff" {
		t.Fatalf("Stop 뒤: state %s sid %s reply %q", st, sid, reply)
	}
	if got := lastWords(sess); got != "diff를 만들었습니다: /tmp/a.diff" {
		t.Fatalf("결과 본문 %q", got)
	}
	// 다음 턴이 시작되면 앞 턴의 답을 결과로 쓰지 않는다
	cxSend(t, s, `{"hook_event_name":"UserPromptSubmit","session_id":"`+cxMainSID+`"}`)
	if _, _, reply := cxState(sess); reply != "" {
		t.Fatalf("새 턴에 앞 답이 남음 %q", reply)
	}
}

// 훅을 믿기 전(notify만 옴): 본 스레드 번호를 안 뒤 다른 thread-id의 notify는 그 스레드 원문 첫 줄로 가린다.
// 서브에이전트 → 턴 끝 아님. /new 등으로 바뀐 본 스레드 → 턴 끝이고 번호를 바꿈. 원문 없음 → 건너뜀(감사).
func TestCodexNotifyChildThreadBeforeTrust(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "sessions", "2026", "12", "11")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta := func(id, rest string) {
		t.Helper()
		line := `{"timestamp":"x","type":"session_meta","payload":{"id":"` + id + `","base_instructions":{"text":"` + strings.Repeat("긴 지시문 ", 20000) + `"},` + rest + `}}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-11T11-22-41-"+id+".jsonl"), []byte(line+`{"type":"event_msg","payload":{"type":"task_started"}}`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const newSID, lostSID = "019b0000-0000-7000-8000-0000000000c3", "019b0000-0000-7000-8000-0000000000d4"
	meta(cxChildSID, `"session_id":"`+cxMainSID+`","source":{"subagent":{"thread_spawn":{"parent_thread_id":"`+cxMainSID+`","depth":1}}},"thread_source":"subagent","parent_thread_id":"`+cxMainSID+`"`)
	meta(newSID, `"session_id":"`+newSID+`","source":"cli","thread_source":"user"`)
	meta(cxMainSID, `"session_id":"`+cxMainSID+`","source":"cli","thread_source":"user"`)
	if k := codexThreadKind(cxChildSID); k != "subagent" {
		t.Fatalf("자식 원문 판정 %q", k)
	}
	if k := codexThreadKind("*"); k != "" {
		t.Fatalf("번호 아닌 글 %q", k)
	}

	s, sess, _ := codexPermServer(t)
	working := func() {
		sess.mu.Lock()
		sess.State = "working"
		sess.mu.Unlock()
	}
	working()
	sess.mu.Lock()
	sess.requestLife.Request, sess.requestLife.Unfinished = true, true
	sess.mu.Unlock()
	cxSend(t, s, `{"type":"agent-turn-complete","thread-id":"`+cxChildSID+`","last-assistant-message":"하위 먼저 끝"}`)
	if st, sid, _ := cxState(sess); st != "working" || sid != "" || sess.snapshot().TaskLife.Turns != 0 {
		t.Fatal("첫 하위 알림이 본 작업을 종료함")
	}
	cxSend(t, s, `{"type":"agent-turn-complete","thread-id":"`+cxMainSID+`","last-assistant-message":"첫 턴 끝"}`)
	if st, sid, _ := cxState(sess); st != "idle" || sid != cxMainSID {
		t.Fatalf("본 스레드 notify: state %s sid %s", st, sid)
	}
	working()
	cxSend(t, s, `{"type":"agent-turn-complete","thread-id":"`+cxChildSID+`","last-assistant-message":"하위 끝"}`)
	if st, sid, _ := cxState(sess); st != "working" || sid != cxMainSID {
		t.Fatalf("자식 스레드 notify: state %s sid %s(본 세션 번호를 덮으면 안 됨)", st, sid)
	}
	cxSend(t, s, `{"type":"agent-turn-complete","thread-id":"`+lostSID+`","last-assistant-message":"모름"}`)
	if st, sid, _ := cxState(sess); st != "working" || sid != cxMainSID {
		t.Fatalf("원문 없는 스레드 notify: state %s sid %s", st, sid)
	}
	// 사용자가 /new: 새 본 스레드의 턴 끝은 턴 끝이고, 다시 열기 번호도 새 대화로
	cxSend(t, s, `{"type":"agent-turn-complete","thread-id":"`+newSID+`","last-assistant-message":"새 대화 끝"}`)
	if st, sid, _ := cxState(sess); st != "idle" || sid != newSID {
		t.Fatalf("/new 뒤 notify: state %s sid %s", st, sid)
	}
	working()
	cxSend(t, s, `{"type":"agent-turn-complete","thread-id":"`+newSID+`","last-assistant-message":"둘째 턴 끝"}`)
	if st, sid, _ := cxState(sess); st != "idle" || sid != newSID {
		t.Fatalf("/new 뒤 둘째 턴: state %s sid %s", st, sid)
	}
}

// 결과 본문: 화면 글(TUI 줄)을 긁지 않는다. 원문의 턴 끝 → 마지막 assistant 글 → 사실대로 알림.
func TestCodexLastWordsNoScreenScrape(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "sessions", "2026", "12", "11")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	trans := filepath.Join(dir, "rollout-x.jsonl")
	write := func(lines ...string) {
		t.Helper()
		if err := os.WriteFile(trans, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sess := &Session{ID: "C-01", Agent: "codex", buf: []byte("▸ 10 tool calls\r\n• Started `/root/review`\r\n•••")}
	if got := lastWords(sess); strings.Contains(got, "tool calls") || !strings.Contains(got, "읽지 못했습니다") {
		t.Fatalf("원문·훅 답이 없을 때 %q", got)
	}
	sess.Transcript = trans
	write(
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"중간 설명"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"첫 턴 답"}}`,
		`깨진 줄`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"요청 원문"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"둘째 "},{"type":"output_text","text":"턴 답"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t2","last_agent_message":"둘째 턴 최종 답"}}`,
	)
	if got := lastWords(sess); got != "둘째 턴 최종 답" {
		t.Fatalf("턴 끝 기록 %q", got)
	}
	// 턴 끝에 답이 null이면 앞 턴 답을 내지 않고 그 턴의 assistant 글을 쓴다
	write(
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"첫 턴 답"}}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"둘째 턴 글"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t2","last_agent_message":null}}`,
	)
	if got := lastWords(sess); got != "둘째 턴 글" {
		t.Fatalf("null 턴 끝 %q", got)
	}
	// 훅이 준 답이 원문보다 먼저
	sess.lastReply = "훅 답"
	if got := lastWords(sess); got != "훅 답" {
		t.Fatalf("훅 답 우선 %q", got)
	}
	// Codex sessions 밖 원문은 읽지 않는다
	out := filepath.Join(t.TempDir(), "rollout-y.jsonl")
	_ = os.WriteFile(out, []byte(`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"밖"}}`+"\n"), 0o600)
	sess.lastReply, sess.Transcript = "", out
	if got := lastWords(sess); got == "밖" {
		t.Fatal("sessions 밖 원문을 읽음")
	}
}
