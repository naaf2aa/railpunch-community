package main

import (
	"encoding/json"
	"log"
	"slices"
	"time"
)

// 화면·메시지용 번호만 고정한다. 터미널, 훅, 보관함과 권한 확인은 실제 실행 ID로 구분한다.
func (s *Server) ticketSession(ticket string) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *Session
	for _, x := range s.sessions {
		x.mu.Lock()
		match := !x.Exited && !x.Ended && !x.shelving && (x.ID == ticket || x.TaskLife.Ticket == ticket || slices.Contains(x.TaskLife.History, ticket))
		x.mu.Unlock()
		if match {
			if target != nil {
				return nil
			}
			target = x
		}
	}
	return target
}

// 직접 맡긴 자식만 이동한다. 검토·계획, 다른 부모 인스턴스, 인계 중인 자식은 보류한다.
func (s *Server) canMoveChildren(parent *Session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.sessions {
		c.mu.Lock()
		blocked := c.ReplyTo == parent.ID && !c.Ended && !c.Exited &&
			(!c.requestLife.Request || c.Depth != 1 || !c.requestLife.ParentAt.Equal(parent.CreatedAt) || c.handoffPending || c.shelving)
		c.mu.Unlock()
		if blocked {
			return false
		}
	}
	return true
}

// 호출자는 generationMu를 잡고 원본의 보관 권한을 확보했다. 결과 전송과 세션 저장은 전환을 가로지르지 않는다.
func (s *Server) promoteGeneration(old, next *Session) {
	src := old.snapshot()
	ticket := firstNonEmpty(src.TaskLife.Ticket, src.ID)
	meter := old.meter.read(&src)
	old.mu.Lock()
	carry := old.handoff.Prior
	carry.add(meter.Total)
	warned := old.handoff.Warned
	old.mu.Unlock()
	next.mu.Lock()
	next.TaskLife.Ticket = ticket
	next.TaskLife.History = append(slices.Clone(src.TaskLife.History), old.ID)
	next.TaskLife.Origin = firstNonEmpty(src.TaskLife.Origin, old.CreatedAt.UTC().Format(time.RFC3339Nano)) // taskOrigin과 같은 값
	next.TaskLife.Generation = max(1, src.TaskLife.Generation) + 1
	next.TaskLife.ContinuedFrom = old.ID
	next.handoff.Prior = carry
	next.handoff.Warned = warned
	next.Links = append(append([]Link(nil), src.Links...), next.Links...)
	next.mu.Unlock()
	// 대기분 옮기기(합치기 → capQuiet → 메시지함 주소)와 자식의 부모 연결 갱신을 두 세션의 inMu 안에서 한 번에 한다.
	// 그사이 사람의 보내기·버리기(deliverPending은 generationMu를 거치지 않음)가 끼면 결과 전달 확인이 옛 부모로 가서 남는다(R-13 5차 감사 ②, 7667 ①).
	// 잠금 순서: generationMu → old.inMu → next.inMu → s.mu → 세션 mu(다른 곳도 inMu → s.mu).
	old.inMu.Lock()
	defer old.inMu.Unlock()
	next.inMu.Lock()
	defer next.inMu.Unlock()
	s.mu.Lock() // 자식의 부모 연결을 먼저 바꾼다(전달은 inMu로 막혀 있다)
	for _, c := range s.sessions {
		c.mu.Lock()
		if c.ReplyTo == old.ID && c.requestLife.Request && c.requestLife.ParentAt.Equal(old.CreatedAt) && c.Depth == 1 {
			c.ReplyTo = next.ID
			c.requestLife.ParentAt = next.CreatedAt
		}
		c.mu.Unlock()
	}
	s.mu.Unlock()
	// 메시지함은 바로 기록되고 세션 목록은 1초마다 저장되므로, 메시지 주소를 옮기기 전에 세션 목록(이어받은 원본 고유값·부모 연결)을 먼저 쓴다.
	// 그사이 서버가 꺼져도 다시 켠 뒤 메시지의 받는 쪽 원본 고유값과 세션 값이 어긋나 결과가 만료되지 않게(R-13 6차 감사 ②).
	if err := s.saveSessionsLocked(); err != nil {
		// 세션 목록을 못 썼으면 메시지 주소를 옮기지 않는다: 다음 저장이 성공한 뒤 saveLoop가 옮긴다(R-13 7차 감사 ④).
		// 그 전에 꺼지면 다시 켤 때 저장된 쪽(앞 세대 그대로)과 메시지함이 맞는다.
		log.Printf("세대 승격 저장 실패, 대기 메시지 이동을 미룸 %s → %s: %v", old.ID, next.ID, err)
		s.deferredMoves = append(s.deferredMoves, deferredMove{old, next, ticket})
		return
	}
	s.movePending(old, next, ticket)
	if promoteMovedHook != nil {
		promoteMovedHook()
	}
}

// deferredMove: 즉시 저장이 실패해 미룬 대기 메시지 이동(generationMu로 지킨다).
type deferredMove struct {
	old, next *Session
	ticket    string
}

// runDeferredMoves: 세션 목록 저장이 성공한 뒤 미뤄 둔 이동을 한다(saveLoop가 generationMu 쓰기 잠금 밖에서 부른다).
func (s *Server) runDeferredMoves() {
	s.generationMu.Lock()
	defer s.generationMu.Unlock()
	for _, d := range s.deferredMoves {
		d.old.inMu.Lock()
		d.next.inMu.Lock()
		s.movePending(d.old, d.next, d.ticket)
		d.next.inMu.Unlock()
		d.old.inMu.Unlock()
	}
	s.deferredMoves = nil
}

// promoteMovedHook: 시험 전용(대기분을 옮긴 뒤, 자식의 부모 연결을 바꾸기 전). 운영에서는 nil.
var promoteMovedHook func()

// movePending: old의 대기 메시지를 모두 next 앞쪽으로 옮기고 메시지함 주소도 옮긴다(세대 넘김). 한도 뒤 넘김(Recovery)은 옮기지 않는다.
// 호출자(promoteGeneration)는 generationMu와 두 세션의 inMu를 잡고 있다.
func (s *Server) movePending(old, next *Session, ticket string) {
	origin := originKey(next) // 이어받은 원본(promoteGeneration이 먼저 정했다)
	oldOrigin, oldOwn := originKeys(old)
	nextOwn := next.CreatedAt.UTC().Format(time.RFC3339Nano)
	ofOld := func(o string) bool { return o == "" || o == oldOrigin || o == oldOwn }
	old.mu.Lock()
	moved := append([]PendingMsg(nil), old.Pending...) // 옛 배열과 나눠 쓰지 않는 복사본
	old.Pending = nil
	old.mu.Unlock()
	// 받는 쪽 원본 고유값을 이어받은 원본으로 맞춘다: 옮기는 것 중 원본 과제의 것, 그리고 승격 전에 새 세션이 받은 것(자신의 생성 시각 값).
	// 다음 승격(A→B→C)에서도 같은 과제로 보게(R-13 7차 감사 ①). 다른 과제의 것(번호가 다시 쓰인 글)은 그대로 둬 넣을 때 만료된다.
	retag := map[string]bool{}
	for i := range moved {
		if ofOld(moved[i].ToOrigin) {
			moved[i].ToOrigin = origin
			retag[moved[i].ID] = true
		}
	}
	next.mu.Lock()
	for i := range next.Pending {
		if p := &next.Pending[i]; p.ToOrigin == nextOwn && nextOwn != origin {
			p.ToOrigin = origin
			retag[p.ID] = true
		}
	}
	merged := make([]PendingMsg, 0, len(moved)+len(next.Pending))
	merged = append(append(merged, moved...), next.Pending...)
	next.Pending = merged
	next.mu.Unlock()
	if len(moved) > 0 {
		s.capQuiet(next) // 합쳐서 쌓인 칸이 넘치면 오래된 것부터 보통 대기로(nowake.go). 주소를 옮기기 전에 해도 메시지함 id는 같다
	}
	movedID := map[string]bool{}
	for _, msg := range moved {
		movedID[msg.ID] = true
	}
	for id := range retag {
		s.msgs.update(id, func(m *Msg) {
			if movedID[id] && m.ToSession == old.ID && !m.done() {
				m.ToSession, m.To, m.ToOrigin = next.ID, ticket, origin
			} else if m.ToSession == next.ID && m.ToOrigin == nextOwn {
				m.ToOrigin = origin
			}
		})
	}
	for _, msg := range moved { // 다른 과제의 글도 주소는 옮긴다(넣을 때 만료)
		if !retag[msg.ID] {
			s.msgs.update(msg.ID, func(m *Msg) {
				if m.ToSession == old.ID && !m.done() {
					m.ToSession, m.To = next.ID, ticket
				}
			})
		}
	}
	s.msgs.retargetLeft(old.ID, next.ID, ticket, origin, ofOld) // 메모리 대기열에 없던(복원 전·일부만 옮긴) 메시지함 기록도
}

// recoverMoves: 다시 켤 때 끝나지 않은 세대 이동을 마친다(R-13 7차 감사 ②). 승격하면 세션 목록(History·이어받은 원본·자식 부모 연결)을
// 먼저 저장하므로, 메시지 주소를 다 옮기기 전에 꺼졌으면 앞 세대 실행 ID로 남은 기록을 후계로 옮긴다. 같은 이동을 몇 번 해도 결과가 같다.
// 앞 세대 번호를 다른 과제가 다시 쓰고 있으면 이 과제 원본이 적힌 것만 옮긴다.
func (s *Server) recoverMoves() {
	if s.msgs == nil {
		return
	}
	s.mu.Lock()
	all := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		all = append(all, x)
	}
	s.mu.Unlock()
	for _, n := range all {
		sn := n.snapshot()
		if len(sn.TaskLife.History) == 0 || sn.TaskLife.Origin == "" {
			continue
		}
		prev := sn.TaskLife.History[len(sn.TaskLife.History)-1]
		origin := sn.TaskLife.Origin
		ticket, _ := ticketOf(&sn)
		ok := func(o string) bool { return o == origin }
		if p := s.get(prev); p == nil {
			ok = func(o string) bool { return o == "" || o == origin }
		} else if pOrigin, pOwn := originKeys(p); pOrigin == origin {
			ok = func(o string) bool { return o == "" || o == pOrigin || o == pOwn }
		}
		if n := s.msgs.retargetLeft(prev, n.ID, ticket, origin, ok); n > 0 {
			log.Printf("끝나지 않은 세대 이동을 마침 %s → %s (%d개)", prev, sn.ID, n)
		}
	}
}

func handoffDisplayMeta(src *Session, id, permission string) map[string]any {
	_, title := ticketOf(src)
	meta := map[string]any{"id": id, "projectId": src.Project, "agent": src.Agent, "status": "running", "createdAt": time.Now().UnixMilli(), "text": title, "request": requestOf(src), "permission": permission}
	var previous map[string]json.RawMessage
	if json.Unmarshal(src.Meta, &previous) == nil {
		for _, key := range []string{"attachments", "dispatch", "tierMark", "group", "why", "dispatched", "route"} {
			if v, ok := previous[key]; ok {
				meta[key] = v
			}
		}
	}
	return meta
}

// handoffMovingMax: 세대 넘김 중 메시지를 만료시키지 않고 기다리는 최대 시간(원본이 Stop 없이 끝나면 영영 기다리지 않게).
const handoffMovingMax = 30 * time.Minute

// handoffInFlight: 세대 넘김이 진행 중인가(expireGone용). 원본이 끝났거나(Exited) 넘김 시작 뒤 30분이 지나면 거짓.
func (x *Session) handoffInFlight(now time.Time) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.handoffPending && x.handoff.Next != "" && !x.Exited && now.Sub(x.handoff.NextAt) < handoffMovingMax
}

func (x *Session) handoffRetired() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.handoffPending && x.handoff.Next != ""
}

const lifetimeWarning int64 = 10_000_000

func (x *Session) lifetimeMeter(current meterData) meterData {
	x.mu.Lock()
	defer x.mu.Unlock()
	current.Total.add(x.handoff.Prior)
	return current
}

func (x *Session) claimUsageWarning(total tokenCounts) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.Ended || x.Exited || x.handoffPending || x.handoff.Warned || total.contextSize()+total.Output < lifetimeWarning {
		return false
	}
	x.handoff.Warned = true
	return true
}
