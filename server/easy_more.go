package main

// 이지 1.4.1 실사용 의견(12/13 밤, 개발총괄): 「마무리하는 중」(phase wrapping), 대화 끝 추천 행동(suggest),
// 「다른 에이전트에게 검토 맡기기」(POST /api/easy/review).
//
// 검토 맡기기는 서버가 작업 세션을 바로 열지 않고, 비서에게 정해진 꼴의 사람 말을 넣는다. 결과물이 claude.ai 아티팩트·Docs면
// 다른 에이전트(특히 Codex)는 그 주소를 열 수 없어(로그인한 사람만 봄), 본문을 지시문에 붙일 수 있는 것은 비서뿐이기 때문이다
// (12/13 실사용에서도 비서가 문서 전문을 붙여 맡겨 검토가 됐다). 서버가 직접 열면 파일 결과물만 검토되고 문서 검토는 빈손이 된다.

import (
	"encoding/json"
	"net/http"
	"time"
)

const (
	easySuggestN   = 3
	easySuggestMax = 30
)

// easyWrappingLocked: 비서가 맡긴 일 결과를 받아 최종 대답을 쓰는 중인가.
// 비서가 working이고, 열린 직접 카드가 없고, 지금 대화의 맡긴 일(카드·일꾼)이 모두 끝났고, 그중 하나가 비서의 마지막 말과 사람의 마지막 말 뒤에 끝났을 때.
func (s *Server) easyWrappingLocked(a *Session) bool {
	if a == nil {
		return false
	}
	sn := a.snapshot()
	if sn.State != "working" || sn.Wait != nil || sn.Ask != nil {
		return false
	}
	e := s.easy
	var since time.Time // 사람·비서의 마지막 말
	start := e.chatStartLocked()
	for i := len(e.items) - 1; i >= start; i-- {
		if r := e.items[i].Role; r == "user" || r == "assistant" {
			since = e.items[i].At
			break
		}
	}
	fresh := false
	for i := start; i < len(e.items); i++ {
		if e.items[i].Role != "card" {
			continue
		}
		c := e.cardLocked(e.items[i].Ticket)
		if c == nil {
			continue
		}
		if c.Self {
			if c.DoneAt.IsZero() {
				return false // 비서가 직접 하는 일이 열려 있음: 마무리가 아니라 일하는 중
			}
			continue
		}
		v := s.easyViewLocked(c)
		if v.State != "done" && v.State != "stopped" && v.State != "failed" {
			return false
		}
		for _, t := range easyTicketsLocked(c) {
			done := c.DoneAt
			if t != c.Ticket {
				_, w := e.workerLocked(t)
				done = w.DoneAt
			}
			if !done.IsZero() && done.After(since) {
				fresh = true
			}
		}
	}
	return fresh
}

// easyReviewAsk: POST /api/easy/review {ticket?} → {ok, agent, card, queued, item}: 마지막 결과(또는 그 카드)를 작성한 에이전트와 다른 에이전트에게 검토 맡기기.
// 비서에게 「<일 이름>을 <에이전트>에게 검토 맡겨 줘」를 사람 말로 넣는다(대화에 user 줄). 관문은 새 대화와 같다(+ 휴대폰 입력 관문은 easyPost).
func (s *Server) easyReviewAsk(w http.ResponseWriter, r *http.Request) {
	if !s.easyActor(w, r) || !s.easyOnOK(w) {
		return
	}
	if s.lic != nil {
		if no, msg := s.lic.blocked(); no {
			writeCode(w, http.StatusPaymentRequired, "license", msg, nil)
			return
		}
	}
	var in struct {
		Ticket string `json:"ticket"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
			writeCode(w, 400, "bad-request", "요청 형식이 올바르지 않습니다", nil)
			return
		}
	}
	e := s.easy
	e.mu.Lock()
	c, other := s.easyReviewPickLocked(in.Ticket)
	title := ""
	if c != nil {
		title = c.Title
	}
	e.mu.Unlock()
	if c == nil {
		writeCode(w, 404, "no-card", "검토할 끝난 일이 없습니다", nil)
		return
	}
	if !easyAgentFree(other) {
		writeCode(w, 409, "no-agent", easyAgentShort(other)+"를 지금 쓸 수 없습니다", map[string]any{"agent": other})
		return
	}
	out, ok := s.easyPost(w, r, "「"+clipRunes(oneLine(title), 60)+"」을 "+easyAgentShort(other)+"에게 검토 맡겨 줘")
	if !ok {
		return
	}
	out["agent"], out["card"] = other, c.Ticket
	h, _ := out["hold"].(string)
	out["queued"] = h != "" && h != "dup"
	writeJSON(w, out)
}

// easyReviewPickLocked: 검토할 카드와 맡길 에이전트(작성 에이전트의 반대쪽). 작성 에이전트는 마지막 일꾼, 없으면 카드 에이전트
// (직접 카드는 그 비서의 에이전트). GET /api/easy/assistant의 review 칸(검토 칩 이름)과 POST review가 이 하나로 정한다(감사 검토).
func (s *Server) easyReviewPickLocked(ticket string) (*easyCard, string) {
	c := s.easyReviewCardLocked(ticket)
	if c == nil {
		return nil, ""
	}
	by := c.Agent
	if n := len(c.Workers); n > 0 {
		by = c.Workers[n-1].Agent
	}
	if by == "codex" {
		return c, "claude"
	}
	return c, "codex"
}

// easyAgentFree: 그 에이전트를 지금 쓸 수 있나(설치됨·한도 아님).
func easyAgentFree(a string) bool {
	_, lim := limitedNow()[a]
	return hasCLI(a) && !lim
}

// easyReviewCardLocked: 검토할 카드. ticket을 주면 지금 비서가 맡긴 그 카드(끝난 것), 없으면 지금 대화의 마지막 끝난 카드.
func (s *Server) easyReviewCardLocked(ticket string) *easyCard {
	e := s.easy
	ok := func(c *easyCard) bool {
		if c == nil || c.Queued || c.Failed != "" {
			return false
		}
		v := s.easyViewLocked(c)
		return v.State == "done"
	}
	if ticket != "" {
		if c := e.cardLocked(ticket); ok(c) {
			return c
		}
		return nil
	}
	for i := len(e.items) - 1; i >= e.chatStartLocked(); i-- {
		if e.items[i].Role == "card" {
			if c := e.cardLocked(e.items[i].Ticket); ok(c) {
				return c
			}
		}
	}
	return nil
}

// easyAgentShort: 사람에게 보이는 짧은 이름(이지 화면은 「Claude」·「Codex」).
func easyAgentShort(a string) string {
	if a == "codex" {
		return "Codex"
	}
	return "Claude"
}

// easyReviewRole: 검토 맡기기(POST /api/easy/review)로 비서에게 시키는 역할 이름. 지시문과 같은 글.
const easyReviewRole = "검토 담당"

// easyReviewingLocked: 비서가 검토 결과를 기다리는 중인가(phase reviewing). 비서가 사람 답을 기다리지 않고,
// 지금 대화 카드의 role 「검토 담당」 작업 세션(첫 일꾼 또는 일꾼)이 일하는 중·기다림·줄에 섬일 때.
func (s *Server) easyReviewingLocked(a *Session) bool {
	if a == nil {
		return false
	}
	if sn := a.snapshot(); sn.Wait != nil || sn.Ask != nil {
		return false
	}
	e := s.easy
	for i := e.chatStartLocked(); i < len(e.items); i++ {
		if e.items[i].Role != "card" {
			continue
		}
		c := e.cardLocked(e.items[i].Ticket)
		if c == nil || c.Self {
			continue
		}
		if c.Role == easyReviewRole && (c.Queued || c.Failed == "") {
			if c.Queued {
				return true
			}
			if st, _ := s.workerStateLocked(&easyWorker{Ticket: c.Ticket, DoneAt: c.DoneAt}); st == "working" || st == "waiting" {
				return true
			}
		}
		for _, w := range c.Workers {
			if w.Role != easyReviewRole {
				continue
			}
			if st, _ := s.workerStateLocked(w); st == "working" || st == "waiting" {
				return true
			}
		}
	}
	return false
}
