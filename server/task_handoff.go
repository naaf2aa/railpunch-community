package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var errHandoff = errors.New("새 세션으로 넘기는 중입니다. 이어갈 내용은 새 세션으로 보내 주세요.")

// 화면용 meta와 분리해 저장한다. 원본에는 다음 세션의 번호·생성 시각과
// 요청 시점의 완료 차례 수, 새 세션에는 첫 지시 제출 여부가 남는다.
type taskHandoff struct {
	InheritedName string      `json:"inheritedName,omitempty"`
	Prior         tokenCounts `json:"priorTokens,omitzero"`
	Warned        bool        `json:"usageWarned,omitempty"`
	Limit         int         `json:"compactLimit,omitempty"`
	AutoContext   bool        `json:"autoContext,omitempty"`
	AutoTried     bool        `json:"autoTried,omitempty"`
	Recovery      bool        `json:"recovery,omitempty"`
	Source        string      `json:"source,omitempty"`
	Permission    string      `json:"permission,omitempty"`
	Next          string      `json:"next,omitempty"`
	NextAt        time.Time   `json:"nextAt,omitzero"`
	Turns         int         `json:"turns,omitempty"`
	Sent          bool        `json:"sent,omitempty"`
	Failed        bool        `json:"failed,omitempty"`
	StopFailed    bool        `json:"stopFailed,omitempty"` // 인계 중 원본의 본 차례가 실패함
	Advised       int         `json:"advised,omitempty"`    // 넘기기를 권한 단계(dispatch_size.go, 같은 단계는 한 번만)
}

// 부모가 발권한 세션이 살아 있는 동안에는 결과가 돌아올 주소를 없애지 않는다.
func (s *Server) hasLiveChild(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.sessions {
		x.mu.Lock()
		live := x.ReplyTo == id && !x.Exited && !x.Ended
		x.mu.Unlock()
		if live {
			return true
		}
	}
	return false
}

// 원본이 인계를 마치기 전에 새 세션이 결과를 돌려줘도 once가 먼저 보관하지 않는다.
func (s *Server) handoffIncoming(next *Session) bool {
	next.mu.Lock()
	id := next.handoff.Source
	next.mu.Unlock()
	if id == "" {
		return false
	}
	old := s.get(id)
	if old == nil {
		return false
	}
	old.mu.Lock()
	defer old.mu.Unlock()
	return old.handoffPending && old.handoff.Next == next.ID && old.handoff.NextAt.Equal(next.CreatedAt) && !old.Exited && !old.Ended
}

func (s *Server) mcpHandoff(me *Session, args json.RawMessage) (string, bool) {
	var a struct{ Note string }
	if json.Unmarshal(args, &a) != nil || strings.TrimSpace(a.Note) == "" || utf8.RuneCountInString(a.Note) > 4000 {
		return "이어갈 내용을 note에 1~4000자로 적어 주세요.", true
	}
	if s.lic != nil {
		if no, msg := s.lic.blocked(); no {
			return msg, true
		}
	}
	if s.get(me.ID) != me {
		return "이미 끝난 세션입니다.", true
	}
	s.generationMu.RLock()
	defer s.generationMu.RUnlock()
	if s.handoffIncoming(me) {
		return "이전 세션이 인계를 마칠 때까지 기다려 주세요.", true
	}
	if !me.inMu.TryLock() {
		return "입력이 끝난 뒤 다시 시도해 주세요.", true
	}
	me.mu.Lock()
	r := me.requestLife
	// 같은 세션의 병렬 발권과 새 세션 첫 지시에서의 연쇄 발권을 막는다.
	if !ordinaryAgent(me) || me.Ended || me.Exited || me.shelving || me.handoffPending || me.spawning > 0 ||
		me.State != "working" || me.initPending || me.Wait != nil || me.Ask != nil || me.perm != nil ||
		me.decideHold.Load() != nil || me.typingNowLocked(time.Now()) || !me.noLivePendingLocked() || // 쌓인(깨우지 않음) 것은 promoteGeneration이 새 세션으로 옮긴다
		me.Subagents.live(time.Now()) > 0 || len(r.PendingResults) > 0 || r.InputPending || me.askBack == askMarked ||
		(me.TaskLife.ContinuedFrom != "" && (!me.handoff.Sent || me.TaskLife.Turns == 0)) ||
		(me.ReplyTo != "" && (!r.Request || me.Depth != 1)) || (me.ReplyTo == "" && me.Depth != 0) {
		me.mu.Unlock()
		me.inMu.Unlock()
		return "지금은 이 과제를 새 세션으로 넘길 수 없습니다.", true
	}
	me.handoffPending, me.handoff.StopFailed = true, false
	permission := me.handoff.Permission
	turns := me.TaskLife.Turns
	limit := me.handoff.lifeLimit()
	carryAuto := me.handoff.AutoContext && (me.contextRequested || !me.handoff.AutoTried)
	me.mu.Unlock()
	me.inMu.Unlock()
	started := false
	defer func() {
		if !started {
			s.cancelHandoff(me, taskHandoff{Turns: turns})
		}
	}()
	src := me.snapshot()
	if !s.canMoveChildren(me) {
		return "직접 맡긴 세션을 먼저 정리한 뒤 넘겨 주세요.", true
	}
	var parent *Session
	if src.ReplyTo != "" {
		parent = s.get(src.ReplyTo)
		if parent == nil || !parent.CreatedAt.Equal(r.ParentAt) {
			return "맡긴 세션과의 연결을 확인할 수 없습니다.", true
		}
		ps := parent.snapshot()
		parent.mu.Lock()
		switching := parent.handoffPending
		parent.mu.Unlock()
		if switching || ps.Ended || ps.Exited || !ordinaryAgent(&ps) || ps.Depth != 0 {
			return "맡긴 세션이 종료되었습니다.", true
		}
		permission = permAgentDefault // requestSpawn에서 고른 값
	}
	if permission == "" || !validPermission(permission) { // 서버가 기록하기 전의 세션
		permission = permAsk
	}
	dir, err := s.projects.Dir(src.Project)
	if err != nil || (src.Dir != "" && src.Dir != dir) {
		return "원래 프로젝트 폴더를 확인할 수 없습니다.", true
	}
	from, _ := ticketOf(&src)
	id, err := s.reserveDerivedID(from)
	if err != nil {
		return err.Error(), true
	}
	defer s.unreserve(id)
	prompt := markedBody(PendingMsg{From: src.ID, Text: "같은 과제를 이어서 진행해 주세요.\n" + strings.TrimSpace(a.Note)})
	boundary := s.projects.Boundary(src.Project)
	cmd, err := command(src.Agent, prompt, permission, boundary, dir)
	if err != nil {
		return err.Error(), true
	}
	cmd = append(cmd, src.Model.args(src.Agent)...)
	if src.Agent == "claude" {
		cmd = s.withProjectDirs(src.Project, cmd)
		if src.Chrome {
			cmd = append(cmd, chromeArg)
		}
	}
	meta := handoffDisplayMeta(&src, id, permission)
	if parent != nil {
		ps := parent.snapshot()
		meta["parentId"], _ = ticketOf(&ps)
	}
	mb, _ := json.Marshal(meta)
	token := newToken()
	next, err := startSessionFn(s.state, id, src.Project, dir, src.Agent, prompt, cmd, mb, s.sessionEnv(id, token, boundary), token)
	if err != nil {
		return "새 세션을 시작하지 못했습니다. 원본을 유지합니다.", true
	}
	s.bindRecovery(next)
	next.mu.Lock()
	next.Dir, next.CreatedBy, next.CreatedName = dir, src.CreatedBy, src.CreatedName
	next.Model, next.Chrome = src.Model, src.Chrome
	next.Name = src.Name
	if _, title := ticketOf(&src); title != "" && title != requestOf(&src) {
		next.Name = title
	}
	next.handoff.InheritedName = next.Name
	next.onReject = func(kind string) { s.onReject(next, kind) }

	next.Seen, next.Tags, next.Mark = src.Seen, src.Tags, src.Mark
	next.Outputs, next.Artifacts = src.Outputs, src.Artifacts
	next.TaskLife.ContinuedFrom = from
	next.TaskLife.Origin = taskOrigin(&src) // 같은 계보 표시(dispatch.go sameLineage)
	next.handoff.Permission, next.handoff.Source = permission, src.ID
	next.handoff.AutoContext = carryAuto
	next.handoff.Limit = limit
	next.ReplyTo, next.Depth = src.ReplyTo, src.Depth
	if parent != nil {
		next.Replied = true // 첫 지시 제출 전 종료 알림은 원본이 담당한다
		next.requestLife = requestLife{Request: true, Unfinished: true, Uncertain: r.Uncertain, ParentAt: r.ParentAt, Once: r.Once, Human: r.Human || !src.humanAny.IsZero()}
	}
	next.initPending = true
	next.mu.Unlock()
	if src.Agent == "codex" {
		next.setState("working")
	}

	s.mu.Lock()
	me.mu.Lock()
	if s.sessions[me.ID] != me || s.sessions[id] != nil || (parent != nil && s.sessions[parent.ID] != parent) || me.Exited || me.Ended || me.shelving {
		me.mu.Unlock()
		s.mu.Unlock()
		next.kill()
		return "넘기는 도중 세션이 바뀌었습니다.", true
	}
	s.sessions[id] = next
	me.handoff.Next, me.handoff.NextAt, me.handoff.Turns = id, next.CreatedAt, turns
	me.mu.Unlock()
	s.mu.Unlock()
	started = true
	if parent != nil {
		parent.mu.Lock()
		parent.Links = append(parent.Links, Link{To: id, Note: src.ID + "에서 이어받음", At: time.Now()})
		parent.mu.Unlock()
	}
	s.audit.log("hook:"+src.ID, "handoff", id, src.Agent)
	go s.feedPrompt(next)
	return fmt.Sprintf("%s 세션을 열었습니다. 지금 차례를 마쳐 주세요. 첫 지시가 전달된 뒤 원본을 보관합니다.", id), false
}

// 발권 중이나 첫 입력 대기 중 원본의 Stop이 먼저 왔다면 미뤄 둔 답을 보낸다.
// 늦게 실행된 원래 replyBack과 겹쳐도 claimResult가 한 번만 받아 간다.
func (s *Server) cancelHandoff(me *Session, h taskHandoff) {
	me.mu.Lock()
	if !me.handoffPending || me.handoff.Next != h.Next || !me.handoff.NextAt.Equal(h.NextAt) {
		me.mu.Unlock()
		return
	}
	me.handoff.Next, me.handoff.NextAt, me.handoffPending = "", time.Time{}, false
	me.handoff.Recovery = false
	me.contextRequested = false
	reply := !h.Recovery && !me.handoff.StopFailed && me.ReplyTo != "" && me.TaskLife.Turns > h.Turns && me.State == "idle" && !me.Exited && !me.Ended
	var job replyJob
	if reply {
		job = me.takeReplyLocked(false)
	}
	me.mu.Unlock()
	if job.to != "" {
		go s.sendClaimed(me, job)
	}
}

// replyWatch에서 두 신호를 순서와 무관하게 기다린다. idle 통지·선택 창으로 인한
// initPending 해제는 성공으로 세지 않는다. 서버를 다시 켠 뒤에도 같은 조건으로 재검사한다.
func (s *Server) finishHandoff(me *Session) {
	me.mu.Lock()
	h, pending := me.handoff, me.handoffPending
	me.mu.Unlock()
	if !pending || h.Next == "" {
		return
	}
	next := s.get(h.Next)
	failed := next == nil || !next.CreatedAt.Equal(h.NextAt)
	if !failed {
		next.mu.Lock()
		failed = next.Exited || next.Ended || next.handoff.Failed
		sent := next.handoff.Sent
		next.mu.Unlock()
		if h.Recovery && sent {
			me.mu.Lock()
			if me.handoffPending && me.handoff.Next == h.Next && me.handoff.NextAt.Equal(h.NextAt) && me.handoff.Recovery {
				if me.Check != nil && me.Check.Stopped != nil {
					c := *me.Check
					c.HandedTo = h.Next
					me.Check = &c
				}
				me.handoff.Next, me.handoff.NextAt, me.handoffPending, me.handoff.Recovery = "", time.Time{}, false, false
			}
			me.mu.Unlock()
			return // 대기 메시지(쌓인 것·결과)는 원래 세션에 남는다(R-13 4차 감사 결정, nowake.go 한계)
		}
		if !failed && !sent {
			return
		}
		if h.StopFailed && sent {
			// 원본은 한도 뒤 이어 할 수 있게 남기고, 이미 새 세션이 받은
			// 과제의 회신은 새 세션에서만 보낸다. 이전 결과로 once가 닫지 않게 한다.
			me.mu.Lock()
			if me.handoffPending && me.handoff.Next == h.Next && me.handoff.NextAt.Equal(h.NextAt) {
				me.Replied = me.ReplyTo != ""
				me.requestLife.Delivered = false
				me.askBack, me.requestLife.Followup = askNone, askNone
				me.handoff.Next, me.handoff.NextAt, me.handoffPending = "", time.Time{}, false
			}
			me.mu.Unlock()
			return
		}
	}
	if failed {
		s.cancelHandoff(me, h)
		return
	}
	s.generationMu.Lock()
	if !s.canMoveChildren(me) {
		s.generationMu.Unlock()
		return
	}
	note := ""
	claimed := s.claimIdleFor(me, true, func(x *Session) bool {
		for _, msg := range x.Pending {
			if !msg.Quiet && (msg.Human || msg.Head == "") { // 쌓인(깨우지 않음) 것은 promoteGeneration이 새 세대로 옮긴다
				return false
			}
		}
		if !x.handoffPending || x.handoff.StopFailed || x.handoff.Next != h.Next || !x.handoff.NextAt.Equal(h.NextAt) ||
			x.TaskLife.Turns <= h.Turns || len(x.requestLife.PendingResults) > 0 {
			return false
		}
		if x.contextRequested {
			note = strings.TrimSpace(strings.TrimPrefix(next.Prompt, markedBody(PendingMsg{From: x.ID, Text: "같은 과제를 이어서 진행해 주세요.\n"})))
		}
		x.Replied = x.ReplyTo != "" // 결과는 새 세션에서만 돌아간다
		x.askBack, x.requestLife.Followup = askNone, askNone
		return true
	})
	if claimed {
		s.promoteGeneration(me, next)
	}
	s.generationMu.Unlock()
	if claimed {
		s.archiveClaimedNote(me, "hook:"+me.ID, "transcript", "ko", false, note)
	}
}
