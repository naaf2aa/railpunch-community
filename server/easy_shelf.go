package main

// 이지 자동 보관과 끝난 비서 세션 정리(1.4.1, 사용자 12/13 밤 결정).
//
//   - 비서가 연 작업 세션(카드가 있는 세션)은 쉬는 중이고 결과를 비서에게 넘긴 뒤 easyShelfIdle(30분) 동안 다시 쓰이지 않으면 보관한다.
//     「새 대화」 때는 옛 비서가 맡긴 쉬는 세션을 바로 보관한다. 일하는 중·대기 창·열린 질문·줄 선 입력·치는 중이면 두고 다음에 본다.
//   - 보관은 사람의 보관 단추와 같은 본체(archiveNow)이고 keep=transcript라 요약을 만들지 않는다(에이전트 사용량 없음).
//     보관함(이지 「저장소」)에서 다시 열 수 있다. 카드는 shelved로 보관함 항목을 가리킨다.
//   - 사람이 직접 연 세션(카드가 없는 세션)은 자동 보관하지 않는다.
//   - 끝난 비서 세션(새 대화·에이전트 바꿈·죽은 뒤 새로 엶)은 세션 표(sessions.json)에서 뺀다. 대화(easy-chat.jsonl)와 Claude 대화 원문은 남는다.

import (
	"log"
	"regexp"
	"strconv"
	"time"
)

var easyNoRe = regexp.MustCompile(`^PA-(\d+)$`)

// noteNoLocked: 비서 id의 번호를 LastNo에 올린다(더 크면). 저장은 부르는 쪽이 한다.
func (e *easyStore) noteNoLocked(id string) {
	if m := easyNoRe.FindStringSubmatch(id); m != nil {
		if n, _ := strconv.Atoi(m[1]); n > e.st.LastNo {
			e.st.LastNo = n
		}
	}
}

const (
	easyShelfIdle = 30 * time.Minute
	easyShelfTick = time.Minute
)

// easyShelfLoop: 1분마다 끝난 비서 세션을 빼고, 때가 된 작업 세션을 보관한다(스위치가 켜진 판만, easyStartPump에서).
func (s *Server) easyShelfLoop() {
	for {
		s.easyShelfOnce(time.Now())
		time.Sleep(easyShelfTick)
	}
}

func (s *Server) easyShelfOnce(now time.Time) {
	e := s.easy
	e.mu.Lock()
	s.easyDropEndedLocked()
	due := s.easyShelfDueLocked(now, false)
	e.mu.Unlock()
	s.easyShelve(due, "idle")
}

// easyShelfDueLocked: 보관할 작업 세션. oldOnly면 「새 대화」 때: 지금 비서가 맡기지 않은(옛 비서가 맡긴) 쉬는 세션을 시간과 상관없이.
func (s *Server) easyShelfDueLocked(now time.Time, oldOnly bool) []*Session {
	cur := s.easy.st.Assistant
	var out []*Session
	type one struct {
		ticket string
		done   time.Time
	}
	var list []one
	for _, c := range s.easy.st.Cards {
		if c.Queued || c.Failed != "" {
			continue
		}
		list = append(list, one{c.Ticket, c.DoneAt})
		for _, w := range c.Workers { // 일꾼도 같은 규칙(easy_workers.go)
			list = append(list, one{w.Ticket, w.DoneAt})
		}
	}
	for _, it := range list {
		x := s.get(it.ticket)
		if x == nil {
			continue
		}
		sn := x.snapshot()
		if sn.Kind == easyKind || sn.ReplyTo == "" {
			continue
		}
		old := sn.ReplyTo != cur // 옛 비서가 맡긴 일: 결과를 받을 비서가 없다(끝난 비서로 가 버려짐)
		quiet := sn.Exited || (sn.State == "idle" && !sn.SubOnly && sn.Wait == nil && sn.Ask == nil && len(sn.Pending) == 0 && !sn.Typing)
		if !quiet || (!sn.Exited && it.done.IsZero()) { // 한 번도 일을 마치지 않은 세션(첫 지시문 전 등)은 두지 않는다
			continue
		}
		if !(sn.Replied || old || sn.Exited) { // 결과를 비서에게 넘긴 뒤만
			continue
		}
		if oldOnly {
			if old {
				out = append(out, x)
			}
			continue
		}
		if now.Sub(sn.StateAt) >= easyShelfIdle {
			out = append(out, x)
		}
	}
	return out
}

// easyShelve: 고른 세션을 보관한다(e.mu 밖에서: archiveNow가 세션 표·보관함을 잡는다).
func (s *Server) easyShelve(list []*Session, why string) {
	for _, x := range list {
		if s.get(x.ID) == nil { // 그 사이 사람이 보관·지움
			continue
		}
		it := s.archiveNow(x, "easy:auto", "transcript", "ko")
		log.Printf("이지 자동 보관 %s (%s)", it.ID, why)
	}
}

// easyDropEndedLocked: 지금 비서가 아닌 끝난 비서 세션을 세션 표에서 뺀다(e.mu 아래).
func (s *Server) easyDropEndedLocked() {
	cur := s.easy.st.Assistant
	var drop []*Session
	s.mu.Lock()
	for id, x := range s.sessions {
		if id == cur {
			continue
		}
		sn := x.snapshot()
		if sn.Kind == easyKind && (sn.Ended || sn.Exited) {
			drop = append(drop, x)
		}
	}
	s.mu.Unlock()
	for _, x := range drop {
		x.kill()
		s.removeSession(x.ID)
		s.audit.log("easy:auto", "easy-drop", x.ID, "")
		log.Printf("끝난 이지 비서 세션 정리 %s", x.ID)
	}
}
