package main

// 「깨우지 않음」 메시지와 중복 결과 줄이기(1.4.1.1 S2, PRODUCT.md 「1.4.1 다음 판」 ③, 12/14 사용자 결정, 감사 검토 반영).
//
// 깨우지 않음(railpunch_send no_wake):
//   - 받는 세션이 쉬는 중(서브에이전트만 도는 중 포함)이면 바로 넣지 않고 Pending에 Quiet로 쌓는다. 알림(푸시)도 보내지 않는다.
//     일하는 중·권한 창이면 보통 send와 같다(지금처럼 다음 차례에).
//   - 그 세션에 다음 메시지·맡긴 일 결과가 실제로 들어갈 때(deliverNow) 쌓인 것을 그 앞에 붙여 한 번에 넣는다.
//     사람 입력·터미널 타자·재개처럼 deliverNow를 거치지 않고 깨어나면, 1초 검사(flushPending)에서 일하는 중으로 보일 때 한 번에 넣는다(다음 차례).
//     짧은 차례(사람 입력 뒤 5초 막는 동안 끝남 등)를 놓치면 다음에 깨어날 때까지 남는다. 깨우지 않음이라 늦게 가는 쪽을 택했다(R-13 재감사 결정).
//   - 서버가 사람 확인 없이 넣는 것은 넣는 순간 다시 판정한다: 보낸 세션(또는 그 다음 세대)의 지금 프로젝트 = 받는 세션의 지금 프로젝트,
//     그 프로젝트 자동 전달 켜짐, 받는 세션의 결정 관문 확인(보통 send와 같은 조건, 이지 비서 예외 없음). 아니면 사람 확인 대기로 남긴다(알림 없음).
//   - 고르기·넣기·Pending에서 빼기는 모두 inMu 안에서 한다(deliverWith). 그래서 같은 묶음을 두 번 넣지 않는다.
//   - 묶을 때 같은 세션이 보낸 같은 글(공백 정리 뒤 같음)은 한 번만 넣는다(쌓아 둔 send와 그 자식의 자동 결과 등).
//   - 저장: 메시지함 reason "quiet"(자동이면 status auto, 아니면 pending). 붙여 넣었는데 Enter가 보류되면 "quiet-staged"(사람 확인, 서버가 다시 넣지 않음).
//     서버를 다시 켜면 restorePending이 쌓인 칸으로 되살린다.
//   - 한도: 쌓인 것은 따로 10개. 보통 대기 10개 한도에는 세지 않는다. 쌓인 것은 어떤 경우에도 보통 칸으로 옮기지 않는다.
//   - 쌓인 send는 「직접 보냈으니 자동 회신 생략」(askBack)에 세지 않는다. 실제로 들어간 send만 센다.
//   - 세대 넘김(promoteGeneration)은 쌓인 것을 새 세대로 옮기고, 합쳐 10개를 넘으면 오래된 것부터 보통 대기로 바꾼다(재시작 복원도 같음).
//   - 번호가 다시 쓰여도 섞이지 않게 메시지에 받는 쪽 원본 고유값(toOrigin)을 적는다. 다르면 복원·전달하지 않고 만료(7667 ②).
//   - 받아들인 한계(R-13 4차 감사 결정): 한도 뒤 다른 에이전트로 넘길 때(Recovery)는 쌓인 메시지가 원래 세션에 남는다(원래 세션 화면에서 보내기·버리기).
//     세대 승격 전 짧은 넘김 창에서 다음 세션이 보낸 쌓인 글은 보낸 세션 판정에 실패해 사람 확인으로 갈 수 있고(안전한 쪽),
//     부모 후속 요청이면 fromParent에서 빠져 후속 결과가 자동으로 돌아오지 않을 수 있다.
//
// 중복 결과(deliverResultID): 맡은 세션이 railpunch_send로 직접 보내 전달까지 끝난 최근 글과 자동 결과를 견준다(앞선 자동 결과와는 견주지 않음).
//   - 공백을 정리해 완전히 같으면 「위에서 보낸 결과와 같음」 한 줄.
//   - 새 결과가 앞서 보낸 글(40자 이상)을 낱말 경계까지 그대로 앞에 담고 뒤에 덧붙였으면 덧붙인 부분만(줄바꿈 유지).
//   - 그 밖에는(새 결과가 앞 글의 앞부분뿐인 경우 포함) 그대로 보낸다.

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	quietReason   = "quiet"
	quietStaged   = "quiet-staged" // 쌓였던 것을 붙여 넣었는데 Enter가 보류됨: 사람 확인으로만
	quietMax      = 10             // 세션 하나에 쌓아 둘 수 있는 깨우지 않음 메시지
	pendingMax    = 10             // 보통 대기(확인·자동 대기·사람 줄). 맡긴 일 결과는 넘쳐도 버리지 않는다
	dupMinPrefix  = 40             // 덧붙인 부분만 보내려면 앞서 보낸 글이 이만큼은 돼야 한다(글자)
	dupRecentMsgs = 3              // 맡은 세션 → 부모로 직접 보낸 최근 글 몇 개와 견주나
)

// finished: 메시지함에서 이미 끝난(전달·버림·만료) 메시지인가. 기록이 없으면 거짓(아직 기록하지 않은 새 결과).
func (st *msgStore) finished(id string) bool {
	if st == nil {
		return false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	m := st.byID[id]
	return m != nil && m.done()
}

// finishedOrPurged: 끝났거나, 끝난 기록을 GC로 지운 id인가(넣기 직전 확인, R-13 6차 감사 ④). 기록이 없는 새 결과는 거짓.
func (st *msgStore) finishedOrPurged(id string) bool {
	if st == nil {
		return false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if m := st.byID[id]; m != nil {
		return m.done()
	}
	_, ok := st.purged[id]
	return ok
}

// pendGone: 대기열의 사본이 끝난 것인가. 메시지함 기록이 끝났거나, 끝난 기록을 보관 기간·개수(GC)로 지웠으면 참(R-13 5차 감사 ⑤).
// 사람이 직접 입력한 것은 기록이 없으니 그대로 둔다.
func (st *msgStore) pendGone(p PendingMsg) bool {
	if st == nil || p.Human || p.ID == "" {
		return false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	m := st.byID[p.ID]
	if m == nil {
		_, ok := st.purged[p.ID]
		return ok
	}
	return m.done()
}

// anyFinishedFn: ids 중 메시지함에서 끝난 것이 있는지 보는 함수(넣기 직전 확인용). 기록이 없는 새 결과는 끝나지 않은 것으로 본다.
func (st *msgStore) anyFinishedFn(ids []string) func() bool {
	return func() bool {
		for _, id := range ids {
			if st.finishedOrPurged(id) {
				return true
			}
		}
		return false
	}
}

// hasAllPendingLocked: ids가 모두 아직 Pending에 있나(넣기 직전 다시 확인, 버려졌으면 멈춤). s.mu를 잡은 채로.
func (s *Session) hasAllPendingLocked(ids []string) bool {
	for _, id := range ids {
		ok := false
		for _, p := range s.Pending {
			ok = ok || p.ID == id
		}
		if !ok {
			return false
		}
	}
	return true
}

var errNoQuiet = errors.New("넣을 쌓인 메시지가 없습니다")
var errGone = errors.New("이미 처리한 메시지입니다")

// isResult: 맡긴 일 결과·끝남 알림(표식 Head를 단 것은 deliverResultID만 만든다). 한도로 버리지 않고 칸도 따로 센다.
func (m PendingMsg) isResult() bool { return m.Head != "" && !m.Human }

// pendingCountsLocked: 보통 대기 수(결과 제외)와 쌓인(Quiet) 수. 결과는 세지 않는다(따로 resultBacklog). s.mu를 잡은 채로.
func (s *Session) pendingCountsLocked() (normal, quiet int) {
	for i := range s.Pending {
		switch p := s.Pending[i]; {
		case p.Quiet:
			quiet++
		case p.isResult():
		default:
			normal++
		}
	}
	return
}

// noLivePendingLocked: 쌓인(깨우지 않음) 것 말고 기다리는 입력(결과 포함)이 없나. s.mu를 잡은 채로.
func (s *Session) noLivePendingLocked() bool {
	for _, p := range s.Pending {
		if !p.Quiet {
			return false
		}
	}
	return true
}

// resultBacklogMax: 한 부모에게 전달되지 않은 결과가 이만큼 쌓이면 그 부모의 새 맡기기를 거절한다(결과는 버리지 않으므로 늘지 않게 막는 쪽, R-13 재감사 ②).
const resultBacklogMax = 20

// undeliveredResults: toSession에 아직 전달되지 않은 맡긴 일 결과 수(메시지함 기준, 재시작 뒤도 같음).
// 같은 실행 ID를 다시 쓴 새 과제가 지난 과제의 결과로 막히지 않게, 받는 쪽 원본 고유값이 origin·own인 것(또는 값이 없는 옛 기록)만 센다(R-13 6차 감사 ③).
func (st *msgStore) undeliveredResults(toSession, origin, own string) int {
	if st == nil {
		return 0
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	n := 0
	for _, ms := range st.order {
		for _, m := range ms {
			if m.ToSession == toSession && m.Via == "result" && !m.done() && (m.ToOrigin == "" || m.ToOrigin == origin || m.ToOrigin == own) {
				n++
			}
		}
	}
	return n
}

// capQuiet: 쌓인 것이 quietMax를 넘으면(세대 넘김으로 합침·재시작 복원) 오래된 것부터 보통 대기(사람 확인)로 바꾸고 메시지함도 맞춘다.
func (s *Server) capQuiet(x *Session) {
	x.mu.Lock()
	var ids []string
	for {
		if _, q := x.pendingCountsLocked(); q <= quietMax {
			break
		}
		oldest := -1
		for i, p := range x.Pending {
			if p.Quiet && (oldest < 0 || p.At.Before(x.Pending[oldest].At)) {
				oldest = i
			}
		}
		p := &x.Pending[oldest]
		p.Quiet, p.Auto, p.Reason = false, false, ""
		ids = append(ids, p.ID)
	}
	x.mu.Unlock()
	for _, id := range ids {
		s.msgs.update(id, func(m *Msg) {
			if !m.done() {
				m.Status, m.Reason = msgStPend, ""
			}
		})
	}
}

// pruneFinished: 메시지함에서 이미 끝난(전달·버림·만료) 메시지를 대기열에서 뺀다. 사람 줄처럼 기록이 없는 것은 그대로. inMu를 잡은 채로.
func (s *Server) pruneFinished(x *Session) {
	x.mu.Lock()
	list := append([]PendingMsg(nil), x.Pending...)
	x.mu.Unlock()
	gone := map[string]bool{}
	for _, p := range list {
		if !sameTask(x, p.ToOrigin) { // 번호가 다시 쓰인 새 과제: 넣지 않고 만료(7667 ②)
			s.msgs.update(p.ID, func(m *Msg) {
				if !m.done() {
					m.Status = msgStExpire
				}
			})
			gone[p.ID] = true
			continue
		}
		if s.msgs.pendGone(p) {
			gone[p.ID] = true
		}
	}
	if len(gone) == 0 {
		return
	}
	x.mu.Lock()
	keep := x.Pending[:0]
	for _, p := range x.Pending {
		if !gone[p.ID] {
			keep = append(keep, p)
		}
	}
	x.Pending = keep
	x.mu.Unlock()
}

// ticketInUse: 그 티켓을 쓰는 다른 세션(살아 있음)이나 휴지통이 아닌 보관 항목이 있나. except는 지우는 항목의 실행 ID.
func (s *Server) ticketInUse(ticket, except string) bool {
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	for _, x := range list {
		if sn := x.snapshot(); x.ID != except {
			if t, _ := ticketOf(&sn); t == ticket {
				return true
			}
		}
	}
	if s.shelf == nil {
		return false
	}
	s.shelf.mu.Lock()
	defer s.shelf.mu.Unlock()
	for _, it := range s.shelf.items {
		if it.ID != except && it.Ticket == ticket && it.Status != "trash" {
			return true
		}
	}
	return false
}

// forgetMessages: 완전히 지운 보관 항목의 메시지를 지우고, 만료시킨 대기 메시지는 세션 대기열에서도 뺀다(7667 ③).
func (s *Server) forgetMessages(it ShelfItem) {
	own := ""
	if !it.CreatedAt.IsZero() {
		own = it.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	expired := s.msgs.forgetKeys(it.Ticket, it.ID, s.ticketInUse(it.Ticket, it.ID), firstNonEmpty(it.Origin, own), own)
	if len(expired) > 0 {
		s.dropPendingIDs(expired)
	}
}

// dropPendingIDs: 끝난 메시지를 모든 세션 대기열에서 뺀다. 넣는 중(inMu)과 겹치지 않게 inMu 안에서.
func (s *Server) dropPendingIDs(ids []string) {
	gone := map[string]bool{}
	for _, id := range ids {
		gone[id] = true
	}
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	for _, x := range list {
		x.inMu.Lock()
		x.mu.Lock()
		keep := x.Pending[:0]
		for _, p := range x.Pending {
			if !gone[p.ID] {
				keep = append(keep, p)
			}
		}
		x.Pending = keep
		x.mu.Unlock()
		x.inMu.Unlock()
	}
}

// quietTarget: 깨우지 않음으로 쌓을 때인가(본 세션이 쉬는 중). 스냅샷 기준.
func quietTarget(sn *Session) bool {
	return sn.State == "idle" || sn.SubOnly
}

// originKey: 세션 과제의 원본 고유값. 첫 세대는 생성 시각, 다음 세대는 이어받은 TaskLife.Origin(promoteGeneration과 같은 식).
func originKey(x *Session) string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return firstNonEmpty(x.TaskLife.Origin, x.CreatedAt.UTC().Format(time.RFC3339Nano))
}

// originKeys: 이 세션의 과제 원본 고유값(이어받은 것)과 이 세션 자신의 생성 시각 값.
// 세대 승격 전에 새 세션이 받은 메시지는 자신의 생성 시각 값을 적고 있어 둘 다 같은 과제로 본다(R-13 6차 감사 ①).
func originKeys(x *Session) (origin, own string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	own = x.CreatedAt.UTC().Format(time.RFC3339Nano)
	return firstNonEmpty(x.TaskLife.Origin, own), own
}

// sameTask: 메시지에 적힌 받는 쪽 원본 고유값 o가 이 세션 과제의 것인가. 비면(옛 메시지) 참.
func sameTask(x *Session, o string) bool {
	if o == "" {
		return true
	}
	origin, own := originKeys(x)
	return o == origin || o == own
}

// quietSender: 쌓인 메시지를 보낸 세션(넘겨받은 다음 세대 포함). 번호와 원본 고유값이 둘 다 맞아야 한다(번호가 다시 쓰인 다른 세션이면 nil, R-13 재감사 ④).
func (s *Server) quietSender(q PendingMsg) *Session {
	if q.FromSession == "" || q.FromOrigin == "" {
		return nil
	}
	for _, x := range []*Session{s.get(q.FromSession), s.ticketSession(q.FromSession)} {
		if x == nil || originKey(x) != q.FromOrigin {
			continue
		}
		if sn := x.snapshot(); !sn.Exited && !sn.Ended {
			return x
		}
	}
	return nil
}

// quietAutoOK: 지금 이 쌓인 메시지를 사람 확인 없이 넣어도 되나. 보통 send의 자동 전달과 같은 조건을 지금 값으로 본다.
func (s *Server) quietAutoOK(q PendingMsg, recv *Session) bool {
	from := s.quietSender(q)
	if from == nil || q.Reason == quietStaged {
		return false
	}
	fsn := from.snapshot()
	return fsn.Project == recv.Project && s.projects.AutoSend(recv.Project) && recv.gateAutoOK()
}

// pickQuiet: inMu를 잡은 채 부른다. 이번에 넣을 메시지와 그 앞에 붙일 쌓인 것(stack), 같은 글이라 한 번만 넣을 것(dups)을 고른다.
// want가 nil이면 쌓인 것만 넣는 경우: 세션이 다른 길로 깨어나 일하는 중일 때만.
func (s *Server) pickQuiet(sess *Session, want *PendingMsg, stamp pasteState) (msg PendingMsg, stack, dups []PendingMsg, err error) {
	s.pruneFinished(sess) // 만료·버림된 것은 대기열에서 빼고 다시 넣지 않는다(R-13 4차 감사 ④)
	sn := sess.snapshot()
	sess.mu.Lock()
	var cand []PendingMsg
	found := false
	for _, p := range sess.Pending {
		if want != nil && p.ID == want.ID {
			found = true
			continue
		}
		if p.Quiet && p.Reason != quietStaged {
			cand = append(cand, p)
		}
	}
	sess.mu.Unlock()
	if want != nil && !found && (want.Quiet || s.msgs.pendGone(*want)) { // 다른 전달이 먼저 넣었거나 사람이 버렸거나 기록이 지워졌다(기록한 새 결과·사람 입력은 지나감)
		return msg, nil, nil, errGone
	}
	if want == nil {
		if sn.SubOnly || sn.State != "working" || sn.State != stamp.state || !sn.StateAt.Equal(stamp.at) {
			return msg, nil, nil, errNoQuiet
		}
	}
	if want != nil && want.Human {
		cand = nil // 사람 입력 줄에는 붙이지 않는다
	}
	var ok []PendingMsg
	for _, q := range cand {
		if s.quietAutoOK(q, &sn) {
			ok = append(ok, q)
		} else if q.Auto { // 조건이 바뀌었다: 사람 확인 대기로(화면에 보내기 버튼)
			sess.setPendingAuto(q.ID, q.Reason, false)
			s.msgs.update(q.ID, func(m *Msg) {
				if !m.done() { // 끝난 상태는 되살리지 않는다(hold·delivered와 같은 보호)
					m.Status = msgStPend
				}
			})
		}
	}
	if want == nil {
		if len(ok) == 0 {
			return msg, nil, nil, errNoQuiet
		}
		msg, ok = ok[len(ok)-1], ok[:len(ok)-1] // 앞의 것은 이 메시지 앞에 붙는다(쌓인 순서 유지)
	} else {
		msg = *want
	}
	// 같은 세션이 보낸 같은 글은 한 번만(감사 ⑥). 이번 메시지와 같으면 이번 메시지만 넣는다.
	seen := map[string]bool{}
	key := func(m PendingMsg) string { return m.FromSession + "\x00" + dupNorm(m.Text) }
	if msg.FromSession != "" {
		seen[key(msg)] = true
	}
	for _, q := range ok {
		if q.FromSession != "" && seen[key(q)] {
			dups = append(dups, q)
			continue
		}
		seen[key(q)] = true
		stack = append(stack, q)
	}
	return msg, stack, dups, nil
}

// quietBody: 쌓인 메시지들 + 이번 메시지를 한 입력으로. 저마다 표식 줄을 가진다(첫 줄이 늘 표식).
func quietBody(stack []PendingMsg, msg PendingMsg) string {
	var b strings.Builder
	for _, q := range stack {
		b.WriteString(markedBody(q))
		b.WriteString("\n\n")
	}
	b.WriteString(markedBody(msg))
	return b.String()
}

// flushQuiet: 다른 길(사람 입력·재개 등)로 깨어난 세션에 쌓인 메시지를 한 번에 넣는다. flushPending이 1초마다 부른다.
// 쉬는 중이면 계속 쌓아 둔다. 실제 판정과 넣기는 deliverWith(inMu 안)가 한다.
func (s *Server) flushQuiet(sess *Session, now time.Time) {
	sn := sess.snapshot()
	if sn.Exited || sn.Ended || shellKinds[sn.Agent] || sn.SubOnly {
		return
	}
	if sn.State != "working" || sess.typingHold(true, now) { // 쉬는 세션은 그대로 쌓아 둔다
		return
	}
	if err := s.deliverWith(sess, nil, true); err == nil {
		to, _ := ticketOf(&sn)
		s.audit.log("server", "send-quiet-flush", sess.ID, "")
		log.Printf("쌓인 메시지를 깨어난 %s에 넣음", to)
	}
}

// ---------- 중복 결과 ----------

// dupClean: 비교용 원문 정리(제어 문자, 꼬리 안내 줄).
func dupClean(s string) string {
	return strings.TrimSuffix(strings.TrimSpace(cleanPaste(s)), strings.TrimSpace(heldResultNote))
}

// dupNorm: 비교용. 정리한 뒤 공백을 한 칸으로.
func dupNorm(s string) string {
	return strings.Join(strings.Fields(dupClean(s)), " ")
}

// dupJudge: 새 결과 cur가 앞서 보낸 prev와 겹치나. same: 공백 정리 뒤 완전히 같음.
// tail: cur가 prev 전체를 낱말 경계까지 그대로 앞에 담고 덧붙인 부분(원문 줄바꿈 유지). 둘 다 아니면 그대로 보낸다.
func dupJudge(prev, cur string) (same bool, tail string) {
	pf, cf := strings.Fields(dupClean(prev)), strings.Fields(dupClean(cur))
	if len(pf) == 0 || len(cf) == 0 {
		return false, ""
	}
	if strings.Join(pf, " ") == strings.Join(cf, " ") {
		return true, ""
	}
	if len(cf) <= len(pf) || utf8.RuneCountInString(strings.Join(pf, " ")) < dupMinPrefix {
		return false, ""
	}
	for i := range pf {
		if pf[i] != cf[i] { // 낱말 하나라도 다르면(낱말 중간에서 갈림 포함) 다른 글
			return false, ""
		}
	}
	// 원문에서 앞 낱말 len(pf)개가 끝나는 자리 뒤가 덧붙인 부분
	src, pos := dupClean(cur), 0
	for _, f := range pf {
		i := strings.Index(src[pos:], f)
		if i < 0 {
			return false, ""
		}
		pos += i + len(f)
	}
	return false, strings.TrimSpace(src[pos:])
}

// dedupResult: 맡은 세션 child가 부모 parent에 직접 보내 전달된 최근 글과 견줘 결과 본문을 줄인다. 바꿀 게 없으면 text 그대로.
func (s *Server) dedupResult(child *Session, parentID, cid, text string) string {
	if s.msgs == nil {
		return text
	}
	held := strings.HasSuffix(text, heldResultNote)
	for _, m := range s.msgs.recentDirect(child.ID, originKey(child), parentID, dupRecentMsgs) {
		same, tail := dupJudge(m.Text, text)
		at := m.At.Local().Format("15:04")
		var out string
		switch {
		case same:
			out = fmt.Sprintf("위에서 보낸 결과와 같음(%s가 %s에 보낸 메시지).", cid, at)
		case tail != "":
			out = fmt.Sprintf("앞부분은 위에서 보낸 결과(%s가 %s에 보낸 메시지)와 같아 줄였습니다. 이어진 부분:\n%s", cid, at, tail)
		default:
			continue
		}
		if held {
			out += heldResultNote
		}
		log.Printf("맡긴 일 결과 중복 줄임 %s → %s (같음=%v)", cid, parentID, same)
		return out
	}
	return text
}

// recentDirect: fromSession이 toSession에 railpunch_send로 직접 보내 실제 전달된 최근 글 n개(새것부터). 자동 결과·표식 붙은 알림은 뺀다.
func (st *msgStore) recentDirect(fromSession, fromOrigin, toSession string, n int) []Msg {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []Msg
	for _, ms := range st.order {
		for _, m := range ms {
			if m.FromSession == fromSession && m.FromOrigin == fromOrigin && m.ToSession == toSession && m.Status == msgStSent && m.DeliveredAt != nil && m.Via != "result" && m.Head == "" {
				out = append(out, *m)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].DeliveredAt.After(*out[j].DeliveredAt) }) // 전달된 차례로 새것부터
	if len(out) > n {
		out = out[:n]
	}
	return out
}
