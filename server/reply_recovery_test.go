package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// saveLoop가 내보낼 레코드를 JSON으로 왕복한다. 메모리 전용인 running은 이때 사라진다.
func savedRequest(t *testing.T, s *Server, x *Session) requestLife {
	t.Helper()
	for _, rec := range s.records() {
		if rec.ID != x.ID {
			continue
		}
		b, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		var stored sessRec
		if err := json.Unmarshal(b, &stored); err != nil {
			t.Fatal(err)
		}
		if !stored.Replied || stored.RequestLife.Delivered || len(stored.RequestLife.Preparing) != 1 || len(stored.RequestLife.PendingResults) != 1 {
			t.Fatalf("준비 상태 저장 누락: %+v", stored.RequestLife)
		}
		return stored.RequestLife
	}
	t.Fatal("세션 누락")
	return requestLife{}
}

func TestReplyRecoveryReservation(t *testing.T) {
	for _, tc := range []struct {
		name           string
		followup, held bool
	}{{"first", false, false}, {"followup", true, false}, {"held", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			s, p, x := closePair(t)
			_ = s.projects.SetAutoSend(DefaultID, false)
			x.Replied = tc.followup
			x.Agent, x.lastReply = "codex", "원래 답"
			if tc.followup {
				x.requestLife.Delivered = true
				x.askBack, x.requestLife.Followup = askTurn, askTurn
			}
			if x.claimResult("res", tc.held) != p.ID {
				t.Fatal("회신 예약 실패")
			}
			s.replyWatchOnce()
			if len(p.Pending) != 0 {
				t.Fatal("작업 중에 재전송")
			}
			stored := savedRequest(t, s, x)
			x.requestLife = stored
			x.lastReply = ""
			x.Transcript = replyTranscript(t, "원래 답")
			s.restorePending()
			s.replyWatchOnce()
			if len(p.Pending) != 1 || p.Pending[0].ID != "res" || len(x.requestLife.Preparing) != 0 || x.requestLife.Delivered {
				t.Fatal("등록 전 재시작 복구 실패")
			}
			// 등록 직후 서버가 꺼지면 디스크의 세션 표에는 아직 준비 중으로 남을 수 있다.
			x.requestLife = stored
			p.Pending = nil
			s.restorePending()
			s.replyWatchOnce()
			if len(p.Pending) != 1 || len(s.msgs.order[DefaultID]) != 1 || len(x.requestLife.Preparing) != 0 {
				t.Fatal("대기 결과 중복 전송")
			}
			if err := s.deliverNow(p, p.Pending[0], false); err != nil {
				t.Fatal(err)
			}
			x.requestLife = stored
			s.restorePending()
			s.replyWatchOnce()
			if !x.requestLife.Delivered || len(p.Pending) != 0 || len(s.msgs.order[DefaultID]) != 1 {
				t.Fatal("전달 완료 결과 중복 전송")
			}
		})
	}
}

func TestReplyRecoveryRefusesStale(t *testing.T) {
	s, p, x := closePair(t)
	_ = s.projects.SetAutoSend(DefaultID, false)
	x.Replied = false
	x.claimResult("res", false)
	x.requestLife = savedRequest(t, s, x)
	p.CreatedAt = p.CreatedAt.Add(time.Second)
	s.replyWatchOnce()
	p.CreatedAt = x.requestLife.ParentAt
	x.TaskLife.Turns++
	s.replyWatchOnce()
	if len(p.Pending) != 0 || x.requestLife.Delivered {
		t.Fatal("다른 부모나 새 턴의 답 전달")
	}
	x.TaskLife.Turns--
	s.msgs.add(Msg{ID: "res", Project: DefaultID, FromSession: x.ID, ToSession: p.ID, Status: msgStDrop})
	s.replyWatchOnce()
	if len(p.Pending) != 0 || x.requestLife.Delivered || len(x.requestLife.Preparing) != 0 {
		t.Fatal("거절한 메시지 재전송")
	}
}

func TestReplyFollowupIdentity(t *testing.T) {
	s, p, x := closePair(t)
	sn := x.snapshot()
	msg := PendingMsg{ID: "M", From: p.ID}
	if s.fromParent(&sn, msg) {
		t.Fatal("출처 없는 메시지")
	}
	for _, tc := range []struct {
		id, from, to string
		ok           bool
	}{{"A", "", x.ID, false}, {"B", "R-01", x.ID, false}, {"C", p.ID, "R-01", false}, {"D", p.ID, x.ID, true}} {
		msg.ID = tc.id
		s.msgs.add(Msg{ID: msg.ID, From: p.ID, Project: DefaultID, FromSession: tc.from, ToSession: tc.to})
		if s.fromParent(&sn, msg) != tc.ok {
			t.Fatalf("발신·수신 대조 실패: %s", tc.id)
		}
	}
	p.CreatedAt = p.CreatedAt.Add(time.Second)
	if s.fromParent(&sn, msg) {
		t.Fatal("부모 번호 재사용")
	}
}

func replyTranscript(t *testing.T, text string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "sessions", "2026", "12", "14")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-reply.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"`+text+`"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReplyRecoveryMissingAnswer(t *testing.T) {
	s, p, x := closePair(t)
	x.Agent, x.lastReply, x.Replied, x.requestLife.Once = "codex", "원래 답", false, true
	x.claimResult("res", false)
	x.requestLife = savedRequest(t, s, x)
	x.lastReply = ""
	s.restorePending()
	s.replyWatchOnce()
	x.Transcript = replyTranscript(t, "다른 차례의 답")
	s.replyWatchOnce()
	s.replyWatchOnce()
	if len(p.Pending) != 0 || len(s.msgs.order[DefaultID]) != 0 || s.get(x.ID) != x || x.requestLife.Delivered || len(x.requestLife.PendingResults) != 1 {
		t.Fatal("답이 없거나 달라졌는데 전달·보관")
	}
}

func TestReplyBindsStopText(t *testing.T) {
	s, p, x := closePair(t)
	_ = s.projects.SetAutoSend(DefaultID, false)
	x.Agent, x.lastReply, x.Replied = "codex", "첫 답", false
	x.mu.Lock()
	first := x.takeReplyLocked(false)
	x.TaskLife.Turns++
	x.lastReply, x.askBack = "후속 답", askTurn
	second := x.takeReplyLocked(false)
	x.TaskLife.Turns++
	x.lastReply = "사람이 직접 입력한 턴의 답"
	x.mu.Unlock()
	s.sendClaimed(x, first)
	s.sendClaimed(x, second)
	if len(p.Pending) != 2 || p.Pending[0].Text != "첫 답" || p.Pending[1].Text != "후속 답" {
		t.Fatal("서로 다른 턴의 결과가 섞임")
	}
}

func TestReplyWaitsForLateTranscript(t *testing.T) {
	s, p, x := closePair(t)
	x.Replied = false
	x.Agent = "codex"
	x.mu.Lock()
	job := x.takeReplyLocked(false)
	x.mu.Unlock()
	s.sendClaimed(x, job)
	if len(x.requestLife.Preparing) != 1 || x.requestLife.Preparing[0].running || x.requestLife.Delivered || len(p.Pending) != 0 {
		t.Fatal("원문 기록이 늦으면 재조회해야 함")
	}
}
