package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func subHook(sess *Session, ev, id, typ, tool string, ti, tr any, now time.Time) {
	in := hookIn{Event: ev, AgentID: id, AgentType: typ, ToolName: tool}
	if ti != nil {
		in.ToolInput, _ = json.Marshal(ti)
	}
	if tr != nil {
		in.ToolResp, _ = json.Marshal(tr)
	}
	sess.mu.Lock()
	sess.subagentHook(in, now)
	sess.mu.Unlock()
}

// S51: 실제 2.1.337 훅 순서(병렬 비동기 둘: Pre → Post(agentId) → Start → Stop, 짝 없는 내부 Stop)
func TestSubagentsParallel(t *testing.T) {
	sess := &Session{ID: "R-1", Agent: "claude"}
	t0 := time.Now()
	post := func(desc, id string) {
		subHook(sess, "PostToolUse", "", "", "Agent", map[string]string{"description": desc, "subagent_type": "general-purpose", "prompt": "비밀 프롬프트"},
			map[string]any{"agentId": id, "isAsync": true, "status": "async_launched", "prompt": "비밀 프롬프트"}, t0)
	}
	post("덧셈 시험", "a1")
	post("곱셈\x1b[31m 시험\n", "a2")
	subHook(sess, "SubagentStart", "a1", "general-purpose", "", nil, nil, t0)
	subHook(sess, "SubagentStart", "a2", "general-purpose", "", nil, nil, t0)
	sa := sess.Subagents
	if sa.Running != 2 || sa.Total != 2 || sa.Items[1].Desc != "곱셈 시험" || sa.Items[0].Type != "general-purpose" {
		t.Fatalf("시작: %+v", sa)
	}
	subHook(sess, "Stop", "", "", "", nil, nil, t0) // 부모 턴이 끝나도 비동기는 계속
	if sa.Running != 2 {
		t.Fatalf("부모 Stop에 비동기가 끝남: %d", sa.Running)
	}
	subHook(sess, "SubagentStop", "a2", "general-purpose", "", nil, nil, t0.Add(time.Second))
	subHook(sess, "SubagentStop", "a2", "general-purpose", "", nil, nil, t0.Add(time.Second)) // 두 번 와도
	subHook(sess, "SubagentStop", "zz", "", "", nil, nil, t0)                                 // 짝 없는 끝
	if sa.Running != 1 || sa.Total != 2 || len(sa.Items) != 2 || sa.Items[1].State != "done" || sa.Items[1].EndAt.IsZero() {
		t.Fatalf("끝: %+v", sa)
	}
	b, _ := json.Marshal(sess.snapshot())
	if strings.Contains(string(b), "비밀 프롬프트") || !strings.Contains(string(b), `"subagents":{"running":1,"total":2`) {
		t.Fatalf("상태: %s", b)
	}
	// 세션이 끝나면 정리
	sess.Subagents.closeRunning(time.Now(), false)
	if sa.Running != 0 {
		t.Fatal("끝난 세션에 running이 남음")
	}
}

// S51: 동기 서브에이전트(Start → Stop → Post), Start를 놓친 동기 Post, 부모 Stop은 동기만 정리, 2시간 넘으면 끝
func TestSubagentsSyncAndLeaks(t *testing.T) {
	sess := &Session{ID: "R-1", Agent: "claude"}
	t0 := time.Now()
	subHook(sess, "SubagentStart", "s1", "Explore", "", nil, nil, t0)
	subHook(sess, "SubagentStop", "s1", "Explore", "", nil, nil, t0)
	subHook(sess, "PostToolUse", "", "", "Task", map[string]string{"description": "찾기"}, map[string]any{"agentId": "s1", "status": "completed"}, t0)
	subHook(sess, "PostToolUse", "", "", "Agent", map[string]string{"description": "놓침"}, map[string]any{"agentId": "s2", "status": "completed"}, t0)
	sa := sess.Subagents
	if sa.Running != 0 || sa.Total != 2 || sa.Items[0].Desc != "찾기" || sa.Items[0].Type != "Explore" {
		t.Fatalf("동기: %+v", sa)
	}
	subHook(sess, "SubagentStart", "s3", "x", "", nil, nil, t0) // 끝 신호를 놓친 동기
	subHook(sess, "Stop", "", "", "", nil, nil, t0)
	if sa.Running != 0 {
		t.Fatalf("부모 Stop 뒤 동기가 남음: %+v", sa)
	}
	subHook(sess, "SubagentStart", "s4", "x", "", nil, nil, t0)
	subHook(sess, "PostToolUse", "", "", "Agent", nil, map[string]any{"agentId": "s4", "isAsync": true, "status": "async_launched"}, t0)
	subHook(sess, "UserPromptSubmit", "", "", "", nil, nil, t0.Add(3*time.Hour))
	if sa.Running != 0 {
		t.Fatal("2시간 넘은 running이 남음")
	}
	for i := 0; i < 30; i++ {
		subHook(sess, "SubagentStart", "n"+string(rune('a'+i)), "x", "", nil, nil, t0)
	}
	if len(sa.Items) != subKeep || sa.Total != 34 || sa.Running != subKeep {
		t.Fatalf("20개: %d %d %d", len(sa.Items), sa.Total, sa.Running)
	}
	// 셸은 싣지 않음(Codex는 12/10부터 실림, codexhooks_test.go)
	cx := &Session{ID: "R-2", Agent: "zsh"}
	subHook(cx, "SubagentStart", "c1", "x", "", nil, nil, t0)
	if cx.Subagents != nil {
		t.Fatal("셸에 실림")
	}
}

// S51: 다시 켤 때 running 정리, 훅 설정에 SubagentStart·SubagentStop
func TestSubagentsRestoreAndSettings(t *testing.T) {
	r := sessRec{ID: "R-1", Agent: "claude", Exited: true, Subagents: &Subagents{Running: 1, Total: 3, Items: []SubItem{{ID: "a", State: "running", StartAt: time.Now()}}}}
	s := resumeSession(r)
	if s.Subagents.Running != 0 || s.Subagents.Total != 3 || s.Subagents.Items[0].State != "done" {
		t.Fatalf("되살림: %+v", s.Subagents)
	}
	st := claudeSettings("")
	if !strings.Contains(st, `"SubagentStart"`) || !strings.Contains(st, `"SubagentStop"`) {
		t.Fatal("훅 설정")
	}
}

// S51: 서브에이전트가 railpunch_send로 보낸 메시지에 보낸 서브에이전트 표시
func TestMarkFromAgent(t *testing.T) {
	s, from, to, _, _ := newMsgServer(t)
	from.mu.Lock()
	from.Agent = "claude"
	from.mu.Unlock()
	subHook(from, "PostToolUse", "", "", "Agent", map[string]string{"description": "조사 담당"}, map[string]any{"agentId": "ag1", "isAsync": true, "status": "async_launched"}, time.Now())
	s.msgs.add(Msg{ID: "m1", Project: DefaultID, FromSession: from.ID, ToSession: to.ID, Text: "결과 보냄", At: time.Now()})
	s.msgs.add(Msg{ID: "m2", Project: DefaultID, FromSession: from.ID, ToSession: to.ID, Text: "다른 글", At: time.Now()})
	s.markFromAgent(from, json.RawMessage(`{"to":"x","message":"결과 보냄"}`), "ag1")
	s.msgs.mu.Lock()
	defer s.msgs.mu.Unlock()
	if s.msgs.byID["m1"].FromAgent != "조사 담당" || s.msgs.byID["m2"].FromAgent != "" {
		t.Fatalf("표시: %q %q", s.msgs.byID["m1"].FromAgent, s.msgs.byID["m2"].FromAgent)
	}
}
