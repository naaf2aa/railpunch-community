package main

import (
	"encoding/json"
	"slices"
	"time"
)

// requestSpawn만 발급한다. 예전 ReplyTo와 화면의 parentId만으로는 닫을 권한이 없다.
// ParentAt은 번호가 재사용된 경우까지 구별한다. 두 조각은 저장·snapshot과
// 공유하므로 새 조각으로만 교체한다.
type requestLife struct {
	Unfinished     bool                `json:"unfinished,omitempty"`
	Uncertain      bool                `json:"uncertain,omitempty"`
	Request        bool                `json:"request"`
	ParentAt       time.Time           `json:"parentAt"`
	ParentOrigin   string              `json:"parentOrigin,omitempty"` // railpunch_review로 연 세션: 부모 과제 원본 고유값. 결과를 돌려줄 때 같은 과제인지 본다(번호가 다시 쓰인 새 과제에 넣지 않게)
	Once           bool                `json:"once,omitempty"`
	Human          bool                `json:"human,omitempty"`
	Delivered      bool                `json:"delivered,omitempty"`
	PendingResults []string            `json:"pendingResults,omitempty"`
	Preparing      []resultPreparation `json:"preparing,omitempty"`
	InputPending   bool                `json:"inputPending,omitempty"`
	Followup       int                 `json:"followup,omitempty"`
}

func ordinaryAgent(x *Session) bool {
	return x.Kind == "" && !x.EasyWork && x.Remote == "" && (x.Agent == "claude" || x.Agent == "codex")
}

func (x *Session) trackResultLocked(id string) {
	r := &x.requestLife
	if r.Request && !slices.Contains(r.PendingResults, id) {
		r.Delivered = false
		r.PendingResults = append(slices.Clone(r.PendingResults), id)
	}
}

// 결과 전송을 시도했거나 메시지함에 올린 것만으로는 닫지 않는다.
// deliverNow가 Enter까지 성공한 바로 그 메시지만 인정한다(수동 보내기 포함).
func (s *Server) requestDelivered(parent *Session, from, id string) {
	x := s.get(from)
	if x == nil || x == parent {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	r := &x.requestLife
	if !r.Request || x.ReplyTo != parent.ID || !r.ParentAt.Equal(parent.CreatedAt) {
		return
	}
	if i := slices.Index(r.PendingResults, id); i >= 0 {
		r.PendingResults = slices.Delete(slices.Clone(r.PendingResults), i, i+1)
		r.Delivered = len(r.PendingResults) == 0
	}
}

func (s *Server) mcpClose(me *Session, args json.RawMessage) (string, bool) {
	var a struct{ Ticket, Mode string }
	if json.Unmarshal(args, &a) != nil || a.Ticket == "" || (a.Mode != "archive" && a.Mode != "trash") {
		return "ticket과 mode(archive 또는 trash)가 필요합니다.", true
	}
	x := s.ticketSession(a.Ticket)
	if x == nil || x == me || s.get(me.ID) != me {
		return "직접 맡긴 세션을 찾을 수 없습니다.", true
	}
	return s.closeRequest(me, x, a.Mode, false)
}

func (s *Server) closeRequest(me, x *Session, mode string, once bool) (string, bool) {
	if s.handoffIncoming(x) {
		return "이전 세션이 인계를 마칠 때까지 기다려 주세요.", true
	}
	p := me.snapshot()
	if !ordinaryAgent(&p) || p.Depth != 0 || p.ReplyTo != "" || p.Ended || p.Exited {
		return "일을 맡긴 일반 세션에서만 닫을 수 있습니다.", true
	}
	actor := "hook:" + me.ID
	if once {
		actor = "once:" + me.ID
	}
	reason := "작업이나 입력이 남아 있어 지금 닫을 수 없습니다."
	check := func(c *Session) bool {
		if c.handoffPending || c.askBack != askNone || c.requestLife.Followup != askNone {
			return false
		}
		r := c.requestLife
		if !r.Request || c.Depth != 1 || c.ReplyTo != me.ID || !r.ParentAt.Equal(p.CreatedAt) || (once && !r.Once) {
			reason = "직접 railpunch_request로 맡긴 세션만 닫을 수 있습니다."
			return false
		}
		if r.Unfinished || !c.Replied || !r.Delivered || len(r.PendingResults) > 0 {
			reason = "아직 결과가 전달되지 않았습니다."
			return false
		}
		if mode == "trash" && r.Uncertain {
			reason = "재시작 뒤에는 직접 입력 여부를 확인할 수 없어 보관만 할 수 있습니다."
			return false
		}
		if mode == "trash" && (r.Human || !c.humanAny.IsZero()) {
			reason = "사람이 직접 입력한 세션은 mode=archive로만 보관할 수 있습니다."
			return false
		}
		return true
	}
	if mode == "trash" {
		if !s.claimIdle(x, check) {
			return reason, true
		}
		s.trashClaimed(x, actor, false)
		return x.ID + " 세션을 휴지통으로 옮겼습니다.", false
	}
	if !s.archiveIdle(x, actor, check) {
		return reason, true
	}
	return x.ID + " 세션을 요약 없이 보관했습니다.", false
}

// inMu로 입력과 순서를 정하고, 검사와 종료 표시를 같은 잠금에서 마친다.
// checkLocked는 x.mu 아래에서 실행하므로 다른 잠금을 잡지 않는다.
func (s *Server) claimIdle(x *Session, checkLocked func(*Session) bool) bool {
	return s.claimIdleFor(x, false, checkLocked)
}
func (s *Server) claimIdleFor(x *Session, transfer bool, checkLocked func(*Session) bool) bool {
	if !x.inMu.TryLock() {
		return false
	}
	defer x.inMu.Unlock()
	if s.get(x.ID) != x || s.shelf == nil {
		return false
	}
	if _, ok := s.shelf.get(x.ID); ok {
		return false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	now := time.Now()
	if !ordinaryAgent(x) || x.shelving || x.Ended || x.Exited || x.State != "idle" ||
		x.Ask != nil || x.Wait != nil || x.perm != nil || x.decideHold.Load() != nil || x.initPending ||
		x.subOnlyLocked(now) || (!transfer && len(x.Pending) > 0) || x.askBack == askMarked || x.requestLife.Followup == askMarked ||
		x.requestLife.InputPending || x.typed || x.typingNowLocked(now) || now.Sub(x.humanAt) < typingQuiet ||
		!checkLocked(x) {
		return false
	}
	x.shelving, x.Ended = true, true
	return true
}

func (s *Server) archiveIdle(x *Session, actor string, checkLocked func(*Session) bool) bool {
	if !s.claimIdle(x, checkLocked) {
		return false
	}
	s.archiveClaimed(x, actor, "transcript", "ko", false)
	return true
}
