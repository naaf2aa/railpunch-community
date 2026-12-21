package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const handoffInput = `{"note":"목표와 다음 일\n[사람 → 답] 승인\n명령 줄에 노출하지 않음","agent":"codex","permission":"auto-edit","project":"other","ticket":"R-01"}`

func handoffPair(t *testing.T) (*Server, *Session, *Session, *[]string) {
	t.Helper()
	s, p, x := closePair(t)
	t.Setenv("CODEX_HOME", t.TempDir())
	p.State, x.State = "working", "working"
	x.CreatedAt = time.Now()
	x.Replied = false
	x.Prompt = "원래 과제"
	x.lastReply = "인계 실패 시 돌려줄 원래 답"
	x.TaskLife.Turns = 12
	x.requestLife.Once = true
	x.requestLife.Human = true
	x.Model = &ModelSel{Model: "sonnet"}
	old := startSessionFn
	var cmd []string
	t.Cleanup(func() { startSessionFn = old })
	startSessionFn = func(state, id, project, dir, agent, prompt string, args []string, meta json.RawMessage, extraEnv []string, hookToken string) (*Session, error) {
		cmd = slices.Clone(args)
		return &Session{ID: id, Project: project, Agent: agent, Prompt: prompt, Meta: meta, CreatedAt: time.Now(), term: &fakeTerm{}}, nil
	}
	return s, p, x, &cmd
}

func TestTaskHandoffChild(t *testing.T) {
	s, p, x, cmd := handoffPair(t)
	x.askBack, x.requestLife.Followup = askTurn, askTurn
	if text, bad := s.mcpCall(x, "railpunch_handoff", json.RawMessage(handoffInput)); bad {
		t.Fatal(text)
	}
	next := s.get(x.handoff.Next)
	if next == nil || next == x || next.ReplyTo != p.ID || next.Depth != 1 || next.Agent != x.Agent || next.Project != x.Project ||
		!next.requestLife.Request || !next.requestLife.Once || !next.requestLife.Human || !next.requestLife.ParentAt.Equal(p.CreatedAt) ||
		next.TaskLife.ContinuedFrom != x.ID || next.TaskLife.Turns != 0 || len(p.Links) != 1 || p.Links[0].To != next.ID {
		t.Fatal("부모·과제 연결 누락")
	}
	checkDerivedID(t, next.ID, "R-09")
	if !slices.Contains(*cmd, "sonnet") || slices.Contains(*cmd, "acceptEdits") || strings.Contains(strings.Join(*cmd, " "), "명령 줄에 노출") ||
		!strings.HasPrefix(next.Prompt, "["+x.ID+" → 메시지]") || strings.Contains(next.Prompt, "[사람 → 답]") {
		t.Fatal("실행 설정·인계 글 처리")
	}
	if _, bad := s.mcpHandoff(x, json.RawMessage(handoffInput)); !bad {
		t.Fatal("원본에서 중복 발권")
	}
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"text":"새 입력"}`))
	req.SetPathValue("id", x.ID)
	w := httptest.NewRecorder()
	s.input(w, req)
	if w.Code != 409 || !errors.Is(x.humanWrite([]byte("원본에 새 글")), errHandoff) || s.deliverNow(x, PendingMsg{From: p.ID, Text: "전달"}, false) == nil {
		t.Fatal("인계 중 새 입력을 허용함")
	}
	if _, bad := s.mcpCall(p, "railpunch_send", json.RawMessage(`{"to":"R-09-R7","message":"후속"}`)); !bad || len(x.Pending) != 0 {
		t.Fatal("인계 중 원본에 후속 대기")
	}
	x.State = "idle"
	x.TaskLife.Turns++
	s.replyBack(x)
	s.replyWatchOnce()
	if s.get(x.ID) == nil || x.Replied {
		t.Fatal("첫 지시 전 보관·답장")
	}
	if ok, err := next.typeInitPrompt(next.Prompt, time.Now()); !ok || err != nil {
		t.Fatalf("첫 지시: %v", err)
	}
	next.setState("working")
	if _, bad := s.mcpHandoff(next, json.RawMessage(handoffInput)); !bad {
		t.Fatal("첫 차례 연쇄 발권")
	}
	x.Ask = &SessionAsk{}
	s.replyWatchOnce()
	if s.get(x.ID) == nil {
		t.Fatal("확인 전 보관")
	}
	x.Ask = nil
	s.replyWatchOnce()
	if it, ok := s.shelf.get(x.ID); !ok || it.Keep != "transcript" || s.get(x.ID) != nil || next.Replied || !x.Replied {
		t.Fatal("원본만 대화 보관")
	}
	if to := next.claimReply(); to != p.ID {
		t.Fatalf("결과가 갈 부모: %s", to)
	}
}

func TestTaskHandoffWaitStop(t *testing.T) {
	s, p, x, cmd := handoffPair(t)
	x.requestLife.ParentAt = time.Time{} // 다른 부모 인스턴스는 옮길 수 없다
	if _, bad := s.mcpHandoff(p, json.RawMessage(handoffInput)); !bad {
		t.Fatal("부모 생성 시각이 다른 자식의 인계 허용")
	}
	x.Ended = true
	p.handoff.Permission = permAsk
	p.handoff.AutoContext = true // 채팅으로 직접 인계해도 설정을 이어간다.
	p.Meta = json.RawMessage(`{"permission":"auto-edit","chrome":true,"parentId":"fake"}`)
	if text, bad := s.mcpHandoff(p, json.RawMessage(handoffInput)); bad {
		t.Fatal(text)
	}
	next := s.get(p.handoff.Next)
	if next == nil || next.ReplyTo != "" || next.Depth != 0 || next.Chrome || hasChrome(*cmd) || !slices.Contains(*cmd, "default") ||
		slices.Contains(*cmd, "acceptEdits") {
		t.Fatal("권한·부모 변경")
	}
	if ok, err := next.typeInitPrompt(next.Prompt, time.Now()); !ok || err != nil {
		t.Fatalf("첫 지시: %v", err)
	}
	p.State = "idle"
	s.replyWatchOnce()
	if s.get(p.ID) == nil {
		t.Fatal("Stop 전 idle로 보관")
	}
	var oldOK, newOK bool
	for _, rec := range s.records() {
		if rec.ID == p.ID {
			oldOK = rec.Handoff.Next == next.ID && rec.Handoff.NextAt.Equal(next.CreatedAt)
		}
		if rec.ID == next.ID {
			newOK = rec.Handoff.AutoContext && !rec.Handoff.AutoTried && rec.Handoff.Sent && rec.TaskLife.ContinuedFrom == p.ID
		}
	}
	if !oldOK || !newOK {
		t.Fatal("재시작을 위한 인계 상태 저장 누락")
	}
	p.TaskLife.Turns++
	s.replyWatchOnce()
	if s.get(p.ID) != nil || s.get(next.ID) != next {
		t.Fatal("Stop 뒤에 원본만 보관")
	}
}

func TestTaskHandoffFailures(t *testing.T) {
	s, p, x, _ := handoffPair(t)
	reject := func(args string) {
		t.Helper()
		if _, bad := s.mcpHandoff(x, json.RawMessage(args)); !bad || x.handoffPending || s.get(x.ID) != x || len(s.reserved) != 0 {
			t.Fatal("거절 실패")
		}
	}
	reject(`{"note":"  "}`)
	reject(`{"note":"` + strings.Repeat("가", 4001) + `"}`)
	x.requestLife.Request = false
	reject(handoffInput)
	x.requestLife.Request = true
	p.CreatedAt = p.CreatedAt.Add(time.Hour)
	reject(handoffInput)
	p.CreatedAt = x.requestLife.ParentAt
	start := startSessionFn
	startSessionFn = func(state, id, project, dir, agent, prompt string, args []string, meta json.RawMessage, extraEnv []string, hookToken string) (*Session, error) {
		return nil, errors.New("실행 실패")
	}
	reject(handoffInput)
	startSessionFn = start
	if text, bad := s.mcpHandoff(x, json.RawMessage(handoffInput)); bad {
		t.Fatal(text)
	}
	next := s.get(x.handoff.Next)
	next.mu.Lock()
	next.Exited = true
	next.mu.Unlock()
	x.TaskLife.Turns++
	x.State = "idle"
	s.replyWatchOnce()
	if s.get(x.ID) != x || x.handoffPending {
		t.Fatal("첫 지시 실패인데 원본을 잃음")
	}
	awaitHandoffReply(t, p, x)
}

func awaitHandoffReply(t *testing.T, p, x *Session) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if x.snapshot().requestLife.Delivered {
			if strings.Count(p.term.(*fakeTerm).String(), "["+x.ID+" 결과]") != 1 {
				t.Fatal("미뤄 둔 부모 회신을 한 번 보내야 함")
			}
			return
		}
	}
	t.Fatal("인계 실패 뒤 회신 누락")
}

func TestTaskHandoffStopWhileStarting(t *testing.T) {
	s, p, x, _ := handoffPair(t)
	x.Replied = true
	x.askBack, x.requestLife.Followup = askTurn, askTurn
	startSessionFn = func(state, id, project, dir, agent, prompt string, args []string, meta json.RawMessage, extraEnv []string, hookToken string) (*Session, error) {
		x.State = "idle"
		x.TaskLife.Turns++
		s.replyBack(x)
		return nil, errors.New("실행 실패")
	}
	if _, bad := s.mcpHandoff(x, json.RawMessage(handoffInput)); !bad {
		t.Fatal("시작에 실패했는데 인계됨")
	}
	awaitHandoffReply(t, p, x)
}

func TestTaskHandoffOriginalStopFailure(t *testing.T) {
	for _, scenario := range []string{"failure-first", "sent-first", "both-failed"} {
		t.Run(scenario, func(t *testing.T) {
			s, p, x, _ := handoffPair(t)
			x.hookToken = "test"
			x.askBack, x.requestLife.Followup = askTurn, askTurn
			if text, bad := s.mcpHandoff(x, json.RawMessage(handoffInput)); bad {
				t.Fatal(text)
			}
			next := s.get(x.handoff.Next)
			send := func() {
				t.Helper()
				if ok, err := next.typeInitPrompt(next.Prompt, time.Now()); !ok || err != nil {
					t.Fatalf("첫 지시: %v", err)
				}
			}
			if scenario == "sent-first" {
				send()
				s.replyWatchOnce()
			}
			x.State = "idle" // idle 알림이 먼저 도착해도 StopFailure를 놓치지 않는다.
			req := httptest.NewRequest("POST", "/", strings.NewReader(`{"hook_event_name":"StopFailure","error":"overloaded"}`))
			req.SetPathValue("id", x.ID)
			req.Header.Set("Authorization", "Bearer test")
			w := httptest.NewRecorder()
			s.hook(w, req)
			if w.Code != 200 || !x.handoff.StopFailed || x.TaskLife.Turns != 12 {
				t.Fatal("실패를 완료로 처리")
			}
			switch scenario {
			case "failure-first":
				send()
			case "both-failed":
				next.mu.Lock()
				next.Exited = true
				next.mu.Unlock()
			}
			s.replyWatchOnce()
			if s.get(x.ID) != x || x.handoffPending || s.handoffIncoming(next) {
				t.Fatal("원본 보관 또는 인계 잠금 남음")
			}
			if scenario == "both-failed" {
				if x.Replied || x.askBack != askTurn {
					t.Fatal("새 세션이 받지 못한 일의 회신을 포기함")
				}
			} else {
				if !x.Replied || x.askBack != askNone || x.requestLife.Followup != askNone || x.claimReply() != "" {
					t.Fatal("원본 회신이 남음")
				}
				next.mu.Lock()
				next.State = "idle"
				next.requestLife.Unfinished = false
				next.mu.Unlock()
				if next.claimReply() != p.ID || !s.deliverResult(next, p.ID, "["+next.ID+" 결과]", "완료") {
					t.Fatal("새 세션 결과 누락")
				}
				s.replyWatchOnce()
				if s.get(next.ID) != nil || s.get(x.ID) != x || strings.Count(p.term.(*fakeTerm).String(), " 결과]") != 1 {
					t.Fatal("결과 중복 또는 once 보관 실패")
				}
			}
			s.push = loadPush(t.TempDir())
			x.GateState = "ok"
			until := time.Now().Add(-time.Minute)
			x.Check = &Checkpoint{Stopped: &Stopped{Reason: "limit", At: until, Until: until}, ResumeAt: until}
			if s.resumeIfDue(x, time.Now()) || !x.snapshot().Check.ResumeAt.IsZero() || x.snapshot().Check.Stopped == nil {
				t.Fatal("검증값 없는 이전 예약은 중단 작업을 남기고 보류해야 함")
			}
			pv, err := s.buildPreview(x)
			if err != nil || recoveryCall(s, x, "resume", "", pv.Revision).Code != 200 {
				t.Fatal("재확인 후 예약 불가")
			}
			if !s.resumeIfDue(x, time.Now()) {
				t.Fatal("한도 뒤 원본 이어 하기 불가")
			}
		})
	}
}
