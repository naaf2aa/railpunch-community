package main

import (
	"strings"
	"testing"
)

func TestTaskLifeCountsMainTurns(t *testing.T) {
	s, x, hook := codexPermServer(t)
	x.mu.Lock()
	x.base = 100
	x.buf = []byte("abc")
	x.mu.Unlock()
	submit := func() { <-hook(`{"hook_event_name":"UserPromptSubmit"}`) }
	stop := func() { <-hook(`{"hook_event_name":"Stop","last_assistant_message":"완료"}`) }
	submit()
	<-hook(`{"hook_event_name":"Stop","agent_id":"other"}`)
	if x.snapshot().TaskLife.Turns != 0 {
		t.Fatal("하위 작업도 집계됨")
	}
	stop()
	stop()
	if v := x.snapshot().TaskLife; v.Turns != 1 || v.OutputBytes != 103 {
		t.Fatalf("중복 종료 뒤 집계 %+v", v)
	}
	submit()
	stop()
	got, failed := s.mcpCall(x, "railpunch_sessions", nil)
	if failed || !strings.Contains(got, "완료 2회") || !strings.Contains(got, "103바이트") {
		t.Fatal("자기 세션 집계 오류")
	}
}

func TestTaskLifeRestartDraft(t *testing.T) {
	s, _, x := closePair(t)
	x.requestLife.Delivered = true
	_ = x.humanWrite([]byte("글"))
	for _, r := range s.records() {
		if r.ID != x.ID {
			continue
		}
		r.Sock = ""
		y := resumeSession(r)
		if !y.typed || y.lineN != 1 || y.humanAt.IsZero() || !y.requestLife.Uncertain {
			t.Fatal("재시작 시 미제출 입력 보호 누락")
		}
		return
	}
	t.Fatal("복구 자료 없음")
}

func TestTaskLifeRequiresMainStop(t *testing.T) {
	s, p, x := closePair(t)
	x.requestLife.Once = true
	x.requestLife.Delivered = true
	x.requestLife.Unfinished = true
	if _, bad := s.closeRequest(p, x, "archive", true); !bad {
		t.Fatal("미완료 차례 보관")
	}
	x.requestLife.Unfinished = false
	x.requestLife.Uncertain = true
	if _, bad := s.closeRequest(p, x, "trash", false); !bad {
		t.Fatal("입력 이력 불명인 세션 삭제")
	}
}
