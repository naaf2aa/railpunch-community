package main

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

const heldResultNote = "\n(서브에이전트가 아직 도는 중일 수 있음)"

// 결과를 맡고 대화 원문을 기다리는 사이에 서버가 다시 켜져도 같은 번호를 쓴다.
// 본문은 여기에 저장하지 않는다. running은 이 프로세스가 이미 처리 중인 번호라
// 세션 표에서 읽으면 false가 되어 replyWatch가 이어받는다.
type resultPreparation struct {
	ID      string `json:"id"`
	Turns   int    `json:"turns"`
	Held    bool   `json:"held,omitempty"`
	Digest  string `json:"digest,omitempty"`
	running bool
}

func resultDigest(text string) string {
	if text == "" {
		return ""
	}
	hash := sha256.Sum256([]byte(text))
	return hex.EncodeToString(hash[:])
}

func (c *Session) prepareResultLocked(id string, held bool) {
	c.trackResultLocked(id)
	r := &c.requestLife
	r.Preparing = append(slices.Clone(r.Preparing), resultPreparation{ID: id, Turns: c.TaskLife.Turns, Held: held, Digest: resultDigest(clipMid(c.lastReply, resultMax)), running: true})
}

// 첫 조회 때 원문이 아직 없으면 같은 차례의 재조회만 허용한다.
func (c *Session) retryPreparationLocked(id string) {
	r := &c.requestLife
	if i := slices.IndexFunc(r.Preparing, func(p resultPreparation) bool { return p.ID == id }); i >= 0 {
		r.Preparing = slices.Clone(r.Preparing)
		r.Preparing[i].running = false
	}
}

func (c *Session) finishPreparation(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := &c.requestLife
	if i := slices.IndexFunc(r.Preparing, func(p resultPreparation) bool { return p.ID == id }); i >= 0 {
		r.Preparing = slices.Delete(slices.Clone(r.Preparing), i, i+1)
	}
}

// replyWatch만 호출한다. 메시지함에 이미 올라간 번호(거절·만료도 포함)는
// 절대 재전송하지 않는다. 전달 여부는 restorePending과 deliverNow에서만 반영한다.
func (s *Server) retryResult(c *Session, prep resultPreparation) {
	if s.msgs == nil || prep.ID == "" || s.get(c.ID) != c {
		return
	}
	s.msgs.mu.Lock()
	registered := s.msgs.byID[prep.ID] != nil
	s.msgs.mu.Unlock()
	if registered {
		c.finishPreparation(prep.ID)
		return
	}
	sn := c.snapshot()
	if !sn.requestLife.Request || !sn.Replied || sn.Ended || sn.Exited || sn.ReplyTo == "" ||
		!slices.Contains(sn.requestLife.PendingResults, prep.ID) || sn.TaskLife.Turns != prep.Turns ||
		(sn.State != "idle" && !(prep.Held && sn.SubOnly)) || sn.requestLife.InputPending || sn.requestLife.Unfinished {
		return
	}
	p := s.get(sn.ReplyTo)
	if p == nil || !p.CreatedAt.Equal(sn.requestLife.ParentAt) {
		return
	}
	if ps := p.snapshot(); ps.Ended || ps.Exited || !ordinaryAgent(&ps) {
		return
	}
	// 재시작으로 메모리의 Stop 본문을 잃었다. 원문에서 같은 답을 확인할 수 있을 때만 복구한다.
	text := transcriptAnswer(c, resultMax)
	if text == "" || (prep.Digest != "" && resultDigest(text) != prep.Digest) {
		return
	}
	c.mu.Lock()
	r := &c.requestLife
	i := slices.Index(r.Preparing, prep)
	if i < 0 || c.Ended || c.Exited || c.State != "idle" || c.TaskLife.Turns != prep.Turns || r.InputPending || r.Unfinished || c.handoffPending {
		c.mu.Unlock()
		return
	}
	r.Preparing = slices.Clone(r.Preparing)
	r.Preparing[i].running = true
	c.mu.Unlock()
	if prep.Held {
		text += heldResultNote
	}
	cid, _ := ticketOf(&sn)
	s.deliverResultID(c, sn.ReplyTo, "["+cid+" 결과]", text, prep.ID)
}
