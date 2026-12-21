package main

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 첫 글은 받았지만 마지막 Enter를 쓰지 못한 터미널.
type failedRecoveryTerm struct{ fakeTerm }

func (ft *failedRecoveryTerm) Write(p []byte) (int, error) {
	if string(p) == "\r" {
		return 0, errors.New("시험 입력 실패")
	}
	return ft.fakeTerm.Write(p)
}

func TestRecoveryFirstInputFailure(t *testing.T) {
	withStateRoot(t, t.TempDir())
	oldCLI := hasCLI
	hasCLI = func(string) bool { return true }
	t.Cleanup(func() { hasCLI = oldCLI })
	s, _, calls := chromeSrv(t)
	dir, _ := s.projects.Dir(DefaultID)
	x := &Session{ID: "T-98", Agent: "codex", Project: DefaultID, Dir: dir, State: "idle", Prompt: "계속", Check: &Checkpoint{Stopped: &Stopped{Reason: "limit", At: time.Now()}}, handoff: taskHandoff{Permission: permAsk}}
	s.mu.Lock()
	s.sessions[x.ID] = x
	s.mu.Unlock()
	pv, err := s.buildPreview(x)
	if err != nil || !pv.CanHandoff {
		t.Fatal(err)
	}
	if w := recoveryCall(s, x, "handoff", "", pv.Revision); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	next := s.get((*calls)[0].id)
	if !strings.Contains(strings.Join((*calls)[0].args, " "), "--permission-mode default") {
		t.Fatal("권한 승계 누락")
	}
	ft := &failedRecoveryTerm{}
	next.mu.Lock()
	next.term = ft
	next.LastOut = time.Now().Add(-time.Minute)
	next.mu.Unlock()
	deadline := time.Now().Add(6 * time.Second)
	for {
		x.mu.Lock()
		pending := x.handoffPending
		x.mu.Unlock()
		if !pending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("인계 실패 후에도 원본 잠금 유지")
		}
		time.Sleep(20 * time.Millisecond)
	}
	next.mu.Lock()
	failed := next.handoff.Failed && !next.handoff.Sent && !next.initPending
	next.mu.Unlock()
	if !failed || ft.String() == "" || x.snapshot().Check.HandedTo != "" || !s.canRecoverHandoff(x) {
		t.Fatal("실패한 인계가 확정되거나 재시도 불가")
	}
}

func TestRecoveryUnsupportedHandoff(t *testing.T) {
	for name, restrict := range map[string]func(*Session){
		"읽기 전용": func(x *Session) { x.handoff.Permission = "" },
		"요청": func(x *Session) {
			x.ReplyTo = "R-01"
			x.Depth = 1
			x.requestLife.Request = true
			x.requestLife.Once = true
		},
		"검토": func(x *Session) { x.ReplyTo = "R-01" },
		"이지": func(x *Session) { x.EasyWork = true },
		"비서": func(x *Session) { x.Kind = easyKind },
		"원격": func(x *Session) { x.Remote = "worker" },
	} {
		t.Run(name, func(t *testing.T) {
			s, _, x, _, dir := newMsgServer(t)
			x.Dir = dir
			x.Check = &Checkpoint{Stopped: &Stopped{Reason: "limit", At: time.Now()}}
			x.handoff.Permission = permAsk
			restrict(x)
			pv, err := s.buildPreview(x)
			if err != nil || pv.CanHandoff {
				t.Fatal("승계할 수 없는 세션 인계 가능", err)
			}
			if w := recoveryCall(s, x, "handoff", "", pv.Revision); w.Code < 400 {
				t.Fatal("직접 요청으로 인계됨")
			}
		})
	}
}

func TestRecoveryPhoneAndNewTurn(t *testing.T) {
	s, x, ft := newDecideServer(t)
	if err := s.projects.SetPhoneGate(DefaultID, true); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	x.Check = &Checkpoint{Stopped: &Stopped{Reason: "limit", At: now, Until: now}, None: true}
	pv, err := s.buildPreview(x)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"resume", "handoff"} {
		r := devReq("POST", "/", `{"revision":"`+pv.Revision+`"}`)
		r.SetPathValue("id", x.ID)
		r.SetPathValue("action", action)
		w := httptest.NewRecorder()
		s.stoppedAction(w, r)
		if w.Code != 403 || !strings.Contains(w.Body.String(), `"kind":"input"`) || !x.Check.ResumeAt.IsZero() {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if w := recoveryCall(s, x, "resume", "", pv.Revision); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`))
	r.SetPathValue("id", x.ID)
	r.Header.Set("Authorization", "Bearer "+x.hookToken)
	s.hook(httptest.NewRecorder(), r)
	x.setState("idle")
	if x.Check.Stopped != nil || x.Check.ResumeRevision != "" || !x.Check.ResumeAt.IsZero() || s.resumeIfDue(x, now) || ft.String() != "" {
		t.Fatal("새 차례에 이전 예약이 남음")
	}
}

func TestRecoveryResumeChangedDuringPaste(t *testing.T) {
	s, _, x, ft, dir := newMsgServer(t)
	s.push = loadPush(dir)
	now := time.Now()
	x.Check = &Checkpoint{Stopped: &Stopped{Reason: "limit", At: now, Until: now}}
	pv, err := s.buildPreview(x)
	if err != nil || recoveryCall(s, x, "resume", "", pv.Revision).Code != 200 {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- s.resumeIfDue(x, now) }()
	deadline := time.Now().Add(time.Second)
	for ft.String() == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	x.mu.Lock()
	x.clearStoppedLocked()
	x.mu.Unlock()
	if <-done || !strings.Contains(ft.String(), resumeText) || strings.Contains(ft.String(), "\r") || x.Check.Stopped != nil {
		t.Fatal("재개 중 상태 변경 후에도 제출")
	}
}

func TestRecoveryFailureNoReply(t *testing.T) {
	for _, easy := range []bool{false, true} {
		s, x, ft := replyServer(t)
		x.State, x.EasyWork, x.lastReply = "working", easy, "이전 차례"
		for _, payload := range []string{`{"hook_event_name":"StopFailure","error":"overloaded"}`, `{"hook_event_name":"Stop","last_assistant_message":"실패"}`} {
			r := httptest.NewRequest("POST", "/", strings.NewReader(payload))
			r.SetPathValue("id", x.ID)
			s.hook(httptest.NewRecorder(), r)
		}
		if x.Replied || !x.requestLife.Unfinished || x.TaskLife.Turns != 0 || ft.String() != "" {
			t.Fatal("실패한 차례의 회신·완료 처리")
		}
	}
}
