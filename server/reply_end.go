package main

// 맡긴 일이 답 없이 끝났을 때 알림(12/7 S48). railpunch_request로 맡긴 세션(ReplyTo 있고 Replied=false)이
// 보관·끝내기·지우기·스스로/비정상 종료·서버 재시작 중 끊김으로 끝나면, 맡긴 세션에 한 줄을 보낸다.
//   - 한 번만: claimReply가 Replied=true로 바꾼 쪽만 보낸다. 정상 끝(Stop→idle)의 결과 돌려주기(replyBack)도
//     같은 claimReply를 써서 두 번 가지 않는다.
//   - 맡긴 세션이 없거나 끝났으면 조용히 버린다.
//   - 메시지에는 세션 번호·끝난 방식·보관 문서 경로만 넣는다(대화 내용·비밀값 없음).

import (
	"fmt"
	"log"
	"strings"
	"time"
)

// 끝난 뒤 이만큼 지나도 결과 돌려주기가 없으면 「답 없이 끝남」으로 본다(Stop 훅과 프로세스 종료가 거의 같이 올 때)
var replyGrace = 3 * time.Second

// claimReply: 아직 답하지 않은 맡긴 일이면 Replied=true로 바꾸고 맡긴 세션 번호를 돌려준다(한 번만).
func (c *Session) claimReply() string {
	return c.claimResult("", false)
}

// claimResult: 결과를 맡는 표시와 재시작에 필요한 번호를 같은 잠금에서 저장한다.
// id가 비면 종료 알림이다. 미룬 첫 결과(held)는 후속 턴을 가져가지 않는다.
func (c *Session) claimResult(id string, held bool) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.claimResultLocked(id, held)
}

func (c *Session) claimResultLocked(id string, held bool) string {
	if c.ReplyTo == "" || (c.Replied && (id == "" || held || c.askBack != askTurn)) || (id != "" && (c.handoffPending || c.requestLife.Unfinished)) {
		return ""
	}
	c.Replied = true
	if id != "" && c.requestLife.Request {
		c.prepareResultLocked(id, held)
	}
	if c.askBack == askTurn { // 첫 회신이 이미 읽은 후속 요청의 답도 겸한다.
		c.askBack, c.requestLife.Followup = askNone, askNone
	}
	return c.ReplyTo
}

// byWho: 감사 기록의 행위자를 사람이 읽을 말로(토큰·기기 번호는 넣지 않는다).
func byWho(actor string) string {
	switch {
	case actor == "mac":
		return "Mac에서 "
	case strings.HasPrefix(actor, "device:"):
		return "휴대폰에서 "
	case strings.HasPrefix(actor, "hook:"):
		return strings.TrimPrefix(actor, "hook:") + " 세션이 "
	}
	return ""
}

// endNotice: 맡긴 세션 to에 「답 없이 끝남」 한 줄. how 예: "Mac에서 보관", "비정상 종료(코드 -1)".
func (s *Server) endNotice(child *Session, to, how, doc string) {
	csn := child.snapshot()
	cid, _ := ticketOf(&csn)
	text := fmt.Sprintf("%s: 답 없이 끝났습니다 — %s", cid, how)
	if doc != "" {
		text += " — 보관 문서: " + doc
	}
	if s.deliverResult(child, to, "[맡긴 일 끝남]", text) {
		log.Printf("맡긴 일 답 없이 끝남 알림 %s → %s (%s)", cid, to, how)
	}
}

// noticeAfterArchive: 보관 요약이 끝나 문서 경로가 생기면 알린다(최대 3분, 못 기다리면 보관함 번호로).
func (s *Server) noticeAfterArchive(child *Session, to, how, id string, wait time.Duration) {
	deadline := time.Now().Add(wait)
	doc := ""
	for {
		s.shelf.mu.Lock()
		building := false
		for _, it := range s.shelf.items {
			if it.ID == id {
				doc, building = it.Doc, it.Building
			}
		}
		s.shelf.mu.Unlock()
		if (doc != "" && !building) || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	if doc == "" {
		doc = "보관함 " + id + "(요약을 만드는 중)"
	}
	s.endNotice(child, to, how, doc)
}

// replyWatch: 스스로·비정상 종료와 서버 재시작 중 끊김을 잡는다(2초마다).
func (s *Server) replyWatch() {
	for {
		time.Sleep(2 * time.Second)
		s.replyWatchOnce()
	}
}

// 서브에이전트 때문에 미룬 결과 돌려주기를 이만큼 기다린 뒤에는 그때의 마지막 말로 보낸다(끝 신호를 놓친 경우, S51b)
var replyHoldMax = 30 * time.Minute

// holdReply: 아직 답하지 않은 맡긴 일인데 서브에이전트가 돌고 있으면 미룬 때를 적고 true.
func (c *Session) holdReplyLocked(now time.Time) bool {
	if c.ReplyTo == "" || c.Replied || c.Subagents == nil {
		return false
	}
	c.Subagents.recount(now)
	if c.Subagents.Running == 0 {
		return false
	}
	if c.replyHeldAt.IsZero() {
		c.replyHeldAt = now
		log.Printf("맡긴 일 결과 미룸 %s: 서브에이전트 %d개가 돌고 있음", c.ID, c.Subagents.Running)
	}
	return true
}

func (s *Server) replyWatchOnce() {
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	for _, x := range list {
		x.mu.Lock()
		due := x.ReplyTo != "" && !x.Replied && x.Exited && !x.exitAt.IsZero() && time.Since(x.exitAt) >= replyGrace
		lost, code := x.lost, x.ExitCode
		handing := x.handoffPending
		preparing := x.requestLife.Preparing
		once, parent := x.requestLife.Once && x.requestLife.Delivered && !x.Exited && !x.Ended && x.State == "idle", x.ReplyTo
		held := x.ReplyTo != "" && !x.Replied && !x.Exited && !x.replyHeldAt.IsZero() && time.Since(x.replyHeldAt) >= replyHoldMax
		x.mu.Unlock()
		if handing {
			s.finishHandoff(x)
			continue
		}
		for _, prep := range preparing {
			if !prep.running {
				s.retryResult(x, prep)
			}
		}
		if once {
			if p := s.get(parent); p != nil && p != x {
				s.closeRequest(p, x, "archive", true)
			}
		}
		if held { // 미룬 지 30분: 그때의 마지막 말로 보낸다
			x.mu.Lock()
			job := x.takeReplyLocked(true)
			x.mu.Unlock()
			if job.to != "" {
				go s.sendClaimed(x, job)
			}
			continue
		}
		if !due {
			continue
		}
		to := x.claimReply()
		if to == "" {
			continue
		}
		how := fmt.Sprintf("비정상 종료(코드 %d)", code)
		switch {
		case lost:
			how = "서버 재시작 중 끊김"
		case code == 0:
			how = "스스로 종료(코드 0)"
		}
		go s.endNotice(x, to, how, "")
	}
}
