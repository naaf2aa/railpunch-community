package main

// 맡긴 세션의 두 번째 결과부터도 돌려주기(1.4.1, 사용자 12/14 「코덱스가 일 다 하고 보고 안 하고 있었다」, 개발총괄 계약).
// 첫 결과는 Stop에 한 번(Replied, replyBack). 그 뒤 부모(ReplyTo)가 보낸 메시지가 실제로 들어가면(자동 전달·사람의 보내기 둘 다)
// askBack을 세우고, 그 턴이 끝나 쉬는 중이 되면 마지막 말을 「[R-… 결과]」로 다시 돌려준다.
//   - 그 턴에 세션이 railpunch_send로 부모에게 직접 보냈으면 건너뛴다(mcp.go에서 askBack을 내림).
//   - 사람이 그 세션에 직접 친 턴, 부모가 아닌 세션의 메시지는 표시를 세우지 않는다.
//   - 일반 request 세션은 재시작 뒤에도 후속 작업 대기를 이어 간다.

// askBack 단계: 메시지가 들어감(askMarked) → 그 메시지로 새 턴이 시작됨(askTurn, UserPromptSubmit) → 그 턴의 Stop에 돌려줌.
// 일하는 중에 들어간 메시지는 지금 턴 끝(아직 그 메시지를 읽기 전)에 돌려주지 않게 한 단계를 더 둔다.
const (
	askNone = iota
	askMarked
	askTurn
)

// Enter를 쓰기 전에 보낸 쪽을 확인한다. 실제 표시는 submitIfCurrent가
// 쓰기 성공 직후, UserPromptSubmit 훅이 볼 수 있게 잠금을 놓기 전에 세운다.
func (s *Server) fromParent(sn *Session, msg PendingMsg) bool {
	if sn.ReplyTo == "" || msg.From == "" || msg.PeerMac != "" || s.msgs == nil {
		return false
	}
	// 화면 번호는 겹칠 수 있어 메시지함에 기록한 실제 두 세션을 확인한다.
	s.msgs.mu.Lock()
	m := s.msgs.byID[msg.ID]
	ok := m != nil && !m.done() && m.PeerMac == "" && m.ToSession == sn.ID && m.From == msg.From
	var fromSession, fromOrigin string
	if m != nil {
		fromSession, fromOrigin = m.FromSession, m.FromOrigin
	}
	s.msgs.mu.Unlock()
	if !ok {
		return false
	}
	p := s.get(sn.ReplyTo)
	if p == nil {
		return false
	}
	// 보낸 세션이 지금 부모이거나, 부모가 세대를 넘겼으면 같은 과제(원본 고유값)인 옛 세대(쌓였다 늦게 들어가는 후속 요청, R-13 3차 감사 ④)
	if fromSession != sn.ReplyTo && (fromOrigin == "" || fromOrigin != originKey(p)) {
		return false
	}
	psn := p.snapshot()
	pid, _ := ticketOf(&psn)
	return pid == msg.From && (!sn.requestLife.Request || sn.requestLife.ParentAt.Equal(psn.CreatedAt))
}
