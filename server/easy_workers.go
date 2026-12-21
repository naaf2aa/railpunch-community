package main

// 이지 「일꾼 목록」(1.4.1, 사용자 12/13 밤, 검토 설계 문서).
//   - 비서가 railpunch_request에 card를 주면 새 카드 대신 그 카드의 일꾼으로 붙는다. role은 역할 이름(24자).
//   - 일꾼도 카드처럼 다룬다: 끝남 기록, 자동 보관(easy_shelf.go), 「끝난 것 같음」·새 대화 셈(카드 상태 합침), 저장소 결과물.
//   - GET /api/easy/cards/{ticket}/workers → {card, workers}. 관문은 저장소 읽기와 같고 감사 기록은 없다.

import (
	"log"
	"net/http"
	"time"
)

const easyRoleMax = 24

// easyWorker: 카드에 딸린 일꾼(첫 일꾼인 카드 자신은 넣지 않는다).
type easyWorker struct {
	Ticket    string    `json:"ticket"`
	Role      string    `json:"role,omitempty"`
	Agent     string    `json:"agent"`
	Project   string    `json:"project"`
	CreatedAt time.Time `json:"createdAt"`
	DoneAt    time.Time `json:"doneAt,omitempty"`
	DoneText  string    `json:"doneText,omitempty"`
}

// easyWorkerView: 일꾼 목록 한 줄.
type easyWorkerView struct {
	ID        string     `json:"id"`              // 들여다볼 세션 id(= ticket, 보관되면 보관함 항목 id와 같다. 검토 웹 이름)
	Ticket    string     `json:"ticket"`          // 보관되면 보관함 항목 id와 같다
	Doing     string     `json:"doing,omitempty"` // 하는 일 한 줄(첫 일꾼: 비서가 railpunch_status lines에 쓴 첫 줄)
	Role      string     `json:"role,omitempty"`
	Agent     string     `json:"agent"`
	Project   string     `json:"project"`
	State     string     `json:"state"` // working | waiting | queued | done | stopped | failed
	Waiting   string     `json:"waiting,omitempty"`
	Shelved   bool       `json:"shelved,omitempty"`
	Direct    bool       `json:"direct,omitempty"` // 비서가 직접 하는 일(ticket은 비서 세션 id)
	CreatedAt time.Time  `json:"createdAt"`
	DoneAt    *time.Time `json:"doneAt,omitempty"`
	Summary   string     `json:"summary,omitempty"`
}

// workerLocked: ticket이 어느 카드의 일꾼인가.
func (e *easyStore) workerLocked(ticket string) (*easyCard, *easyWorker) {
	for _, c := range e.st.Cards {
		for _, w := range c.Workers {
			if w.Ticket == ticket {
				return c, w
			}
		}
	}
	return nil, nil
}

// easyTicketsLocked: 카드와 그 일꾼의 세션 번호(카드 자신이 처음).
func easyTicketsLocked(c *easyCard) []string {
	out := []string{c.Ticket}
	for _, w := range c.Workers {
		out = append(out, w.Ticket)
	}
	return out
}

// easyCardOK: 그 비서가 맡긴 일(카드)인가. 직접 카드도 된다.
func (s *Server) easyCardOK(assistant, ticket string) bool {
	if s.easy == nil {
		return false
	}
	s.easy.mu.Lock()
	defer s.easy.mu.Unlock()
	if assistant != s.easy.st.Assistant {
		return false
	}
	return s.easy.cardLocked(ticket) != nil
}

// easyAddWorker: 그 카드에 일꾼을 붙인다. card 확인(easyCardOK)과 세션 열기 사이에 카드가 사라졌으면(200장 넘김 등)
// 그 세션을 새 카드로 넣는다. 카드·일꾼 어디에도 없으면 끝남·자동 보관·결과물에서 빠지기 때문이다(감사 검토 nit ②).
func (s *Server) easyAddWorker(card string, w *easyWorker, title string) {
	e := s.easy
	e.mu.Lock()
	c := e.cardLocked(card)
	if c != nil {
		c.Workers = append(c.Workers, w)
		e.saveLocked()
	}
	e.mu.Unlock()
	if c == nil {
		log.Printf("이지 일꾼을 붙일 카드가 없어 새 카드로 넣음 %s (카드 %s)", w.Ticket, card)
		s.easyAddCard(&easyCard{Ticket: w.Ticket, Project: w.Project, Agent: w.Agent, Role: w.Role, Title: title, CreatedAt: w.CreatedAt, StartedAt: w.CreatedAt})
	}
}

// workerStateLocked: 일꾼 하나의 상태(카드 보기와 같은 규칙).
func (s *Server) workerStateLocked(w *easyWorker) (state, waiting string) {
	x := s.get(w.Ticket)
	if x == nil {
		if !w.DoneAt.IsZero() {
			return "done", ""
		}
		return "stopped", ""
	}
	sn := x.snapshot()
	switch {
	case sn.Exited || sn.Ended:
		if !w.DoneAt.IsZero() {
			return "done", ""
		}
		return "stopped", ""
	case sn.State == "waiting" || sn.Ask != nil:
		waiting = "ask"
		if sn.Wait != nil {
			waiting = sn.Wait.Kind
		}
		return "waiting", waiting
	case sn.State == "working" || w.DoneAt.IsZero():
		return "working", ""
	}
	return "done", ""
}

func (s *Server) shelvedLocked(ticket string) bool {
	if s.get(ticket) != nil || s.shelf == nil {
		return false
	}
	it, ok := s.shelf.get(ticket)
	return ok && it.Status == "archived"
}

// GET /api/easy/cards/{ticket}/workers → {card, workers}
func (s *Server) easyWorkers(w http.ResponseWriter, r *http.Request) {
	if !s.easyReadOK(w, r) {
		return
	}
	e := s.easy
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.cardLocked(r.PathValue("ticket"))
	if c == nil {
		writeCode(w, 404, "no-card", "없는 일입니다", nil)
		return
	}
	cv := s.easyViewLocked(c)
	first := easyWorkerView{Ticket: c.Ticket, Role: c.Role, Agent: c.Agent, Project: c.Project, CreatedAt: c.CreatedAt, Summary: c.DoneText}
	if c.Self { // 직접 하는 일: 일꾼은 비서 자신
		first.Ticket, first.Direct = c.Owner, true
	}
	// 첫 일꾼 상태: 카드 자신의 세션 상태(일꾼 합침 전)
	switch {
	case c.Queued:
		first.State = "queued"
	case c.Failed != "":
		first.State = "failed"
	case c.Self:
		first.State = cv.State
	default:
		first.State, first.Waiting = s.workerStateLocked(&easyWorker{Ticket: c.Ticket, DoneAt: c.DoneAt})
		first.Shelved = s.shelvedLocked(c.Ticket)
	}
	if !c.DoneAt.IsZero() {
		t := c.DoneAt
		first.DoneAt = &t
	}
	if c.Status != nil && c.Status.Summary != "" {
		first.Summary = c.Status.Summary
	}
	if c.Status != nil && len(c.Status.Lines) > 0 && first.State != "done" {
		first.Doing = c.Status.Lines[0].Text
	}
	out := []easyWorkerView{first}
	for _, wk := range c.Workers {
		v := easyWorkerView{Ticket: wk.Ticket, Role: wk.Role, Agent: wk.Agent, Project: wk.Project, CreatedAt: wk.CreatedAt, Summary: wk.DoneText, Shelved: s.shelvedLocked(wk.Ticket)}
		v.State, v.Waiting = s.workerStateLocked(wk)
		if !wk.DoneAt.IsZero() {
			t := wk.DoneAt
			v.DoneAt = &t
		}
		out = append(out, v)
	}
	for i := range out {
		out[i].ID = out[i].Ticket
	}
	writeJSON(w, map[string]any{"card": cv, "workers": out})
}
