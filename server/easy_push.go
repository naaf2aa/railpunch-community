package main

// 이지 「알림은 일 하나에 하나」 서버 몫(1.4.1, DESIGN 6ccc407, 개발총괄 12/13 밤 「확장 쪽」).
// 서버는 기기 모드를 모르므로 모든 기기에 같은 푸시를 보내되, 차장이 연 작업 세션(카드·일꾼)의 알림이면
// 감싼 내용에 card·cardTitle·cardText(·cardQuiet)를 더한다. 이지 모드 iPhone의 알림 확장이
// 제목·본문을 그것으로 바꾸고 같은 card 알림을 바꿔 끼운다. 일반 세션·비서 자신·직접 하는 일에는 넣지 않는다.
//   - 확인 필요(ask) → 「차장 · 확인할 것이 있습니다」
//   - 답을 마쳤습니다(done) → 「차장 · 맡긴 일을 마쳤습니다」. 같은 일의 다른 작업 세션이 아직 일하면 cardQuiet(소리 없이 바꿔 끼움)
//   - 그 밖(새 티켓 발권 등)은 넣지 않는다

const easyPushTitleMax = 40

func (s *Server) easyPushCard(snap *Session, m *pushMsg) {
	if s.easy == nil || snap.Kind == easyKind || snap.ReplyTo == "" || (m.Kind != "ask" && m.Kind != "done") {
		return
	}
	e := s.easy
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.cardLocked(snap.ID)
	if c == nil {
		c, _ = e.workerLocked(snap.ID)
	}
	if c == nil || c.Self {
		return
	}
	m.Card, m.CardTitle = c.Ticket, clipRunes(oneLine(c.Title), easyPushTitleMax)
	if m.Kind == "ask" {
		m.CardText = "차장 · 확인할 것이 있습니다"
		return
	}
	m.CardText = "차장 · 맡긴 일을 마쳤습니다"
	for _, t := range easyTicketsLocked(c) { // 마지막 작업 세션이 마친 뒤에 한 번만 소리
		if t == snap.ID {
			continue
		}
		done := c.DoneAt
		if t != c.Ticket {
			_, w := e.workerLocked(t)
			done = w.DoneAt
		}
		if st, _ := s.workerStateLocked(&easyWorker{Ticket: t, DoneAt: done}); st == "working" || st == "waiting" {
			m.CardQuiet = true
			return
		}
	}
}
