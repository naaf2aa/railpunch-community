package main

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func closePair(t *testing.T) (*Server, *Session, *Session) {
	t.Helper()
	s, x, _ := replyServer(t)
	s.home, s.state = t.TempDir(), t.TempDir()
	t.Setenv("HOME", s.home)
	p := s.get(x.ReplyTo)
	p.CreatedAt = time.Now()
	x.Depth, x.Replied, x.State = 1, true, "idle"
	x.requestLife = requestLife{Request: true, ParentAt: p.CreatedAt}
	t.Cleanup(func() { s.shelf.builds.Wait() })
	return s, p, x
}

const closeTrash = `{"ticket":"R-09-R7","mode":"trash"}`
const closeArchive = `{"ticket":"R-09-R7","mode":"archive"}`

func TestRequestClosePermissionAndRace(t *testing.T) {
	s, p, x := closePair(t)
	reject := func(me *Session, args string) {
		t.Helper()
		if text, bad := s.mcpCall(me, "railpunch_close", json.RawMessage(args)); !bad {
			t.Fatalf("닫기 허용 %s", text)
		}
	}
	reject(p, closeTrash) // Replied 표시만
	s.deliverResult(x, p.ID, "[맡긴 일 끝남]", "끝남")
	reject(p, closeArchive)
	s.deliverResult(x, p.ID, "[R-09-R7 결과]", "완료")
	if !x.requestLife.Delivered {
		t.Fatal("자동 전달 누락")
	}
	reject(x, closeArchive)
	reject(s.get("R-01"), closeTrash)
	reject(p, `{"ticket":"R-09-R7","mode":"delete"}`)
	p.CreatedAt = p.CreatedAt.Add(time.Hour)
	reject(p, closeArchive)
	p.CreatedAt = x.requestLife.ParentAt
	x.requestLife.Request = false
	reject(p, closeArchive)
	x.requestLife.Request = true
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { s.mcpClose(p, json.RawMessage(closeTrash)) })
	}
	wg.Wait()
	it, ok := s.shelf.get(x.ID)
	if s.get(x.ID) != nil || !ok || it.Status != "trash" || len(s.shelf.items) != 1 || it.DropTrans || it.DeletedAt.IsZero() {
		t.Fatalf("휴지통 %+v", it)
	}
}

func TestRequestCloseOnceManual(t *testing.T) {
	s, p, x := closePair(t)
	x.requestLife.Once = true
	_ = s.projects.SetAutoSend(DefaultID, false)
	s.deliverResult(x, p.ID, "[R-09-R7 결과]", "완료")
	s.replyWatchOnce()
	if s.get(x.ID) == nil || len(p.Pending) != 1 {
		t.Fatal("전달 전 보관")
	}
	msg := p.Pending[0]
	p.Pending = nil
	s.restorePending()
	if len(p.Pending) != 1 || p.Pending[0].ID != msg.ID {
		t.Fatal("대기 복원 실패")
	}
	p.Wait = &Wait{}
	if s.deliverNow(p, msg, false) == nil || x.requestLife.Delivered {
		t.Fatal("전송 실패 처리")
	}
	p.Wait = nil
	prev := x.requestLife
	if err := s.deliverNow(p, msg, false); err != nil {
		t.Fatal(err)
	}
	if !x.requestLife.Delivered {
		t.Fatal("수동 전달 누락")
	}
	x.requestLife = prev
	s.restorePending()
	if !x.requestLife.Delivered {
		t.Fatal("저장 시점 차이 복원 누락")
	}
	x.Ask = &SessionAsk{}
	s.replyWatchOnce()
	if s.get(x.ID) == nil {
		t.Fatal("질문 도중 보관")
	}
	x.Ask = nil
	s.replyWatchOnce()
	s.shelf.builds.Wait()
	it, ok := s.shelf.get(x.ID)
	if !ok || it.Keep != "transcript" || it.Status != "archived" || it.Summary != "" || it.Error != "" || it.Doc == "" {
		t.Fatalf("자동 보관 %+v", it)
	}
}

func TestRequestCloseIdle(t *testing.T) {
	s, p, x := closePair(t)
	x.requestLife.Delivered = true
	hold := func() {
		t.Helper()
		if _, bad := s.mcpClose(p, json.RawMessage(closeArchive)); !bad {
			t.Fatal("보류 안 함")
		}
	}
	x.Wait = &Wait{}
	hold()
	x.Wait = nil
	x.State = "working"
	hold()
	x.State = "idle"
	x.initPending = true
	hold()
	x.initPending = false
	x.handoffPending = true
	hold()
	x.handoffPending = false
	x.decideHold.Store(&decision{})
	hold()
	x.decideHold.Store(nil)
	x.Pending = []PendingMsg{{}}
	hold()
	x.Pending = nil
	x.Subagents = subOnlySess("S", "claude", time.Now()).Subagents
	hold()
	x.Subagents = nil
	x.askBack = askTurn
	hold()
	x.askBack = askNone
	x.requestLife.Followup = askMarked
	hold()
	x.requestLife.Followup = askNone
	x.inMu.Lock()
	hold()
	x.inMu.Unlock()
	if err := x.humanWrite([]byte("\x1b[I")); err != nil || x.requestLife.Human {
		t.Fatal("터미널 응답을 사람 입력으로 기록")
	}
	_ = x.humanWrite([]byte("글"))
	hold()
	_ = x.humanWrite([]byte("\x15"))
	x.humanAt, x.humanAny = time.Time{}, time.Time{}
	for _, r := range s.records() {
		if r.ID == x.ID {
			b, _ := json.Marshal(r)
			var restored sessRec
			if json.Unmarshal(b, &restored) != nil || !restored.RequestLife.Human {
				t.Fatal("직접 입력 기록 누락")
			}
			x.requestLife = restored.RequestLife
		}
	}
	if _, bad := s.mcpClose(p, json.RawMessage(closeTrash)); !bad {
		t.Fatal("사람이 쓴 세션을 지움")
	}
	if text, bad := s.mcpClose(p, json.RawMessage(closeArchive)); bad {
		t.Fatal(text)
	}
}

func TestRequestCloseFollowup(t *testing.T) {
	s, p, x := closePair(t)
	x.requestLife.Delivered = true
	x.GateState = "ok"
	s.msgs.add(Msg{ID: "new", From: p.ID, FromSession: p.ID, ToSession: x.ID, Project: DefaultID})
	if err := s.deliverNow(x, PendingMsg{ID: "new", From: p.ID, Text: "한 번 더"}, false); err != nil {
		t.Fatal(err)
	}
	if _, bad := s.mcpClose(p, json.RawMessage(closeTrash)); !bad || x.askBack != askMarked {
		t.Fatal("후속 턴 전 닫기")
	}
	x.askBack, x.requestLife.Followup, x.requestLife.InputPending = askTurn, askTurn, false
	_ = s.projects.SetAutoSend(DefaultID, false)
	if text, bad := s.mcpCall(x, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"다시 완료"}`)); bad {
		t.Fatal(text)
	}
	if _, bad := s.mcpClose(p, json.RawMessage(closeTrash)); !bad {
		t.Fatal("후속 결과 미전달")
	}
	if err := s.deliverNow(p, p.Pending[0], false); err != nil {
		t.Fatal(err)
	}
	if text, bad := s.mcpClose(p, json.RawMessage(closeTrash)); bad {
		t.Fatal(text)
	}
}

func TestRequestCloseIssuance(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	s, _, calls := chromeSrv(t)
	p := &Session{ID: "P", Agent: "claude", Project: DefaultID, CreatedAt: time.Now()}
	for _, tc := range []struct {
		name, args    string
		request, once bool
	}{
		{"railpunch_request", `{"prompt":"일반"}`, true, false},
		{"railpunch_request", `{"prompt":"일회","lifetime":"once"}`, true, true},
		{"railpunch_review", `{"mode":"plan","plan":"계획"}`, false, false},
	} {
		if text, bad := s.mcpAgents(p, tc.name, json.RawMessage(tc.args)); bad {
			t.Fatal(text)
		}
		x := s.get((*calls)[len(*calls)-1].id)
		sn := x.snapshot()
		if sn.requestLife.Request != tc.request || sn.requestLife.Once != tc.once || sn.TaskLife.Once != tc.once ||
			(tc.request && !sn.requestLife.ParentAt.Equal(p.CreatedAt)) {
			t.Fatalf("%s: %+v", tc.args, sn.requestLife)
		}
	}
	if _, bad := s.mcpAgents(p, "railpunch_request", json.RawMessage(`{"prompt":"x","lifetime":"trash"}`)); !bad {
		t.Fatal("허용하지 않은 lifetime")
	}
}
