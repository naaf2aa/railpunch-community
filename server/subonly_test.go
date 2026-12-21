package main

// 「서브에이전트만 일하는 중」(개발총괄 12/10, 기획 ①~④와 확인 셋).

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func subOnlySess(id, agent string, start time.Time) *Session {
	return &Session{ID: id, Agent: agent, State: "idle", GateState: "ok", StateAt: start, hookToken: "tok", Meta: json.RawMessage(`{"id":"` + id + `"}`), subs: map[chan struct{}]struct{}{},
		Subagents: &Subagents{Running: 1, Total: 1, Items: []SubItem{{ID: "a1", State: "running", Async: true, StartAt: start}}}}
}

// ① 본 세션 idle + 서브에이전트 1개 이상 → 내보내는 상태 working + subOnly. 안쪽은 idle. Claude만, 2시간 넘으면 끝.
func TestSubOnlySnapshot(t *testing.T) {
	now := time.Now()
	sess := subOnlySess("R-1", "claude", now.Add(-time.Minute))
	sn := sess.snapshot()
	if sn.State != "working" || !sn.SubOnly || sn.Subagents.Running != 1 || sess.State != "idle" {
		t.Fatalf("서브에이전트만: %q %v %+v 안쪽 %q", sn.State, sn.SubOnly, sn.Subagents, sess.State)
	}
	b, _ := json.Marshal(&sn)
	if !strings.Contains(string(b), `"state":"working"`) || !strings.Contains(string(b), `"subOnly":true`) {
		t.Fatalf("JSON: %s", b)
	}
	// Codex도 같다(12/10 「Codex를 Claude만큼」 5)
	if sn := subOnlySess("C-1", "codex", now).snapshot(); sn.State != "working" || !sn.SubOnly {
		t.Fatalf("Codex 서브에이전트만: %q %v", sn.State, sn.SubOnly)
	}
	// 셸·waiting·끝난 세션·2시간 넘은 것은 아님
	cx := subOnlySess("C-2", "zsh", now)
	wt := subOnlySess("R-2", "claude", now)
	wt.State = "waiting"
	en := subOnlySess("R-3", "claude", now)
	en.Ended = true
	old := subOnlySess("R-4", "claude", now.Add(-subStale-time.Minute))
	for _, x := range []*Session{cx, wt, en, old} {
		if sn := x.snapshot(); sn.SubOnly || (sn.State == "working") {
			t.Fatalf("%s: %q %v", x.ID, sn.State, sn.SubOnly)
		}
	}
	// 끝난 서브에이전트만 있으면 쉬는 중
	sess.Subagents.Items[0].State = "done"
	if sn := sess.snapshot(); sn.State != "idle" || sn.SubOnly {
		t.Fatalf("다 끝남: %q", sn.State)
	}
}

// ① 마지막 서브에이전트가 끝나는 훅에서 바로 쉬는 중(목록은 읽을 때 만들어 다음 갱신에 바로 보임), stateAt도 그때로.
// ② 「답을 마쳤습니다」 알림은 본 세션 Stop 때가 아니라 마지막 서브에이전트가 끝날 때.
func TestSubOnlyHookNotify(t *testing.T) {
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{ID: "s1", Agent: "claude", hookToken: "tok", Meta: json.RawMessage(`{"id":"R-03"}`), subs: map[chan struct{}]struct{}{}}
	s.mu.Lock()
	s.sessions["s1"] = sess
	s.mu.Unlock()
	hook := func(body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/hook/s1", strings.NewReader(body))
		r.SetPathValue("id", "s1")
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		s.hook(w, r)
		if w.Code != 200 {
			t.Fatalf("훅 %d: %s", w.Code, w.Body)
		}
	}
	done := func() bool { // 알림은 go로 나가 Push.last에 남는다(받을 기기가 없어도)
		time.Sleep(30 * time.Millisecond)
		s.push.mu.Lock()
		defer s.push.mu.Unlock()
		for k := range s.push.last {
			if strings.Contains(k, "답을 마쳤습니다") {
				return true
			}
		}
		return false
	}
	hook(`{"hook_event_name":"UserPromptSubmit"}`)
	hook(`{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_input":{"description":"조사"},"tool_response":{"agentId":"a1","isAsync":true,"status":"async_launched"}}`)
	hook(`{"hook_event_name":"SubagentStart","agent_id":"a1","agent_type":"general-purpose"}`)
	hook(`{"hook_event_name":"Stop"}`)
	if sn := sess.snapshot(); sn.State != "working" || !sn.SubOnly {
		t.Fatalf("Stop 뒤: %q %v", sn.State, sn.SubOnly)
	}
	if done() {
		t.Fatal("서브에이전트가 도는데 「답을 마쳤습니다」가 먼저 나감")
	}
	at0 := sess.snapshot().StateAt
	time.Sleep(5 * time.Millisecond)
	hook(`{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"general-purpose"}`)
	sn := sess.snapshot()
	if sn.State != "idle" || sn.SubOnly || !sn.StateAt.After(at0) {
		t.Fatalf("마지막 서브에이전트 끝: %q %v %v", sn.State, sn.SubOnly, sn.StateAt.After(at0))
	}
	if !done() {
		t.Fatal("마지막 서브에이전트가 끝났는데 알림이 없음")
	}
}

// ③ 오래 조용해도 subOnly 동안은 「멈춤」·「대답 기다림?」으로 보지 않는다(④ askGuess 끔). 2시간 넘으면 그때는 끝으로 본다.
func TestSubOnlyQuietNotStalled(t *testing.T) {
	now := time.Now()
	sess := subOnlySess("R-1", "claude", now.Add(-90*time.Minute))
	sess.StateAt, sess.LastOut, sess.askQ = now.Add(-90*time.Minute), now.Add(-90*time.Minute), true
	sess.mu.Lock()
	guess := sess.askGuessLocked(now)
	sess.mu.Unlock()
	if sn := sess.snapshot(); sn.State != "working" || guess || sn.AskGuess {
		t.Fatalf("90분 조용: %q guess %v", sn.State, guess)
	}
	sess.mu.Lock()
	guess = sess.askGuessLocked(now.Add(31 * time.Minute)) // 시작에서 2시간 넘음: 서브에이전트는 끝으로, 질문 추정은 평소대로
	sess.mu.Unlock()
	if !guess {
		t.Fatal("2시간 넘은 뒤에도 askGuess가 꺼져 있음")
	}
}

// ③ railpunch_send(자동 전달 켠 프로젝트)·사람 보내기·줄 선 자동 전달·입력은 subOnly여도 그대로 간다(안쪽 상태 idle).
func TestSubOnlySendsGoThrough(t *testing.T) {
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, filepath.Join(dir, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	_ = reg.SetAutoSend(DefaultID, true)
	me := &Session{ID: "R-01", Agent: "claude", Project: DefaultID, GateState: "ok", Meta: json.RawMessage(`{"id":"R-01"}`)}
	ft := &fakeTerm{}
	to := subOnlySess("R-02", "claude", time.Now())
	to.Project, to.term = DefaultID, ft
	s := &Server{sessions: map[string]*Session{"R-01": me, "R-02": to}, projects: reg}
	if sn := to.snapshot(); sn.State != "working" || !sn.SubOnly {
		t.Fatal("전제: subOnly")
	}
	if out, isErr := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"세션 글"}`)); isErr || !strings.Contains(ft.String(), "세션 글") {
		t.Fatalf("railpunch_send가 subOnly에서 멈춤: %s / %q", out, ft.String())
	}
	if err := s.deliverNow(to, PendingMsg{ID: "p1", From: "사람", Text: "사람 글", At: time.Now()}, false); err != nil || !strings.Contains(ft.String(), "사람 글") {
		t.Fatalf("사람 보내기: %v", err)
	}
	to.mu.Lock()
	to.Pending = append(to.Pending, PendingMsg{ID: "p2", From: "R-01", Text: "줄 선 글", Auto: true, At: time.Now()})
	to.deliveredAt = time.Time{}
	to.mu.Unlock()
	s.flushPending(time.Now())
	if !strings.Contains(ft.String(), "줄 선 글") {
		t.Fatalf("자동 전달 줄이 subOnly에서 멈춤: %q", ft.String())
	}
	if queued, _, _ := to.queueHuman("입력", false); queued {
		t.Fatal("사람 입력이 subOnly에서 줄에 섬")
	}
}

// ② 알아서 전체 길: 판단이 서브에이전트만 일하는 세션을 reuse로 줘도 뒤거르기가 지운다(새 세션).
// 모든 에이전트가 한도여도 그대로다. 재료에는 「working」으로 보인다.
func TestSubOnlyDecide(t *testing.T) {
	st := t.TempDir()
	withStateRoot(t, st)
	defer func() {
		limits.Lock()
		limits.loaded = false
		limits.Unlock()
	}()
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	x := subOnlySess("R-1", "claude", time.Now())
	x.Project, x.CreatedAt, x.LastOut, x.Meta = DefaultID, time.Now(), time.Now(), json.RawMessage(`{"id":"D-01","text":"이전 일"}`)
	s.mu.Lock()
	s.sessions[x.ID] = x
	s.mu.Unlock()
	oldHas, oldRun := hasCLI, dispatchRun
	defer func() { hasCLI, dispatchRun = oldHas, oldRun }()
	hasCLI = func(p string) bool { return p == "claude" }
	var input string
	dispatchRun = func(_ context.Context, _, _, _, _ string, _, in []byte) (json.RawMessage, error) {
		input = string(in)
		return json.RawMessage(`{"tasks":[{"project":"` + DefaultID + `","text":"고쳐 줘","reuse":"D-01","sameTask":true,"clear":false,"why":"기본","agent":"claude","agentWhy":"선호"}],"ask":""}`), nil
	}
	out, err := s.decide(context.Background(), "고쳐 줘", "claude", "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Tasks[0].Reuse != "" || out.Tasks[0].SameTask || !strings.Contains(input, `"working"`) {
		t.Fatalf("열 수 있는데 서브에이전트 세션으로: %+v / %s", out.Tasks[0], input)
	}
	markLimited("claude", time.Now().Add(time.Hour), "시험")
	out, err = s.decide(context.Background(), "고쳐 줘", "claude", "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Tasks[0].Reuse != "" || out.Tasks[0].SameTask {
		t.Fatalf("한도라 못 열 때: %+v", out.Tasks[0])
	}
}
