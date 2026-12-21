package main

// 이지 「저장소」(1.4.1, 사용자 12/13 밤): 이지 모드에서 보관함 대신 보이는 자리. 서버 몫은 읽기 셋과 이어서 하기 하나.
//
//   - 이전 대화: 대화를 닫을 때(새 대화·이어서 하기) 기록 하나를 easy.json chats에 남긴다(200개). 대화 줄은 1000줄을 넘으면
//     앞에서 지워지므로 목록·요약은 이 기록으로 남고, 원문 줄은 남아 있는 만큼만 보인다(trimmed).
//   - 요약: 비서가 railpunch_status chat으로 쓴 것이 있으면 그것, 없으면 서버가 엮는다(끝난 일 한 문장 둘 + 마지막 비서 말 첫 문장, 사용량 없음).
//   - 결과물: 이미 있는 세션 산출물(Session.Outputs, 보관된 세션은 ShelfItem.Outputs)과 비서 말 속 주소(PR·배포·아티팩트, 파일 경로는 뺌).
//     새로 출력 원문을 훑지 않는다. 터미널 출력·대화 원문 파일·요약 문서 본문은 싣지 않는다.
//   - 이어서 하기: 지금 대화를 새 대화처럼 닫고, 그 대화 끝 12줄(줄마다 300자, 없으면 요약)을 다음 비서 첫 입력에 참고 자료로 붙인다.
//   - 읽기는 감사 기록에 남기지 않는다(개발총괄 12/13 동의).

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	easyChatMax      = 200
	easyChatTitleMax = 40
	easyOutListMax   = 500
)

// easyChatRec: 닫은 대화 하나. id는 c<시작 경계 seq>(처음 대화는 c0).
type easyChatRec struct {
	ID          string    `json:"id"`
	StartSeq    int64     `json:"startSeq"`
	EndSeq      int64     `json:"endSeq"`
	StartedAt   time.Time `json:"startedAt"`
	EndedAt     time.Time `json:"endedAt"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary,omitempty"`
	ByAssistant bool      `json:"byAssistant,omitempty"` // 요약을 비서가 씀
	Tickets     []string  `json:"tickets,omitempty"`
}

type easyOutput struct {
	Session string `json:"session,omitempty"`
	Output
	Shelved bool   `json:"shelved,omitempty"` // kind done: 그 세션이 보관됨(자세히 보기는 보관함 항목 id=ticket)
	Workers int    `json:"workers,omitempty"` // kind done: 그 일의 작업 세션 수(2 이상이면 화면은 일꾼 목록)
	Project string `json:"project,omitempty"`
	Ticket  string `json:"ticket,omitempty"` // 빈 값이면 비서 말에서
	Chat    string `json:"chat"`
}

type easyChatView struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Summary     string     `json:"summary,omitempty"`
	ByAssistant bool       `json:"byAssistant,omitempty"`
	StartedAt   time.Time  `json:"startedAt"`
	EndedAt     *time.Time `json:"endedAt,omitempty"`
	Current     bool       `json:"current,omitempty"`
	Tasks       int        `json:"tasks"`
	Outputs     int        `json:"outputs"`
}

// currentChatLocked: 지금 대화를 기록 꼴로(닫지 않음).
func (s *Server) currentChatLocked() *easyChatRec {
	e := s.easy
	start := e.chatStartLocked()
	rec := &easyChatRec{ID: "c0", EndSeq: e.st.Seq}
	if start < len(e.items) {
		it := e.items[start]
		rec.StartedAt = it.At
		if it.Role == "system" && (it.Code == "new-chat" || it.Code == "resume") {
			rec.StartSeq, rec.ID = it.Seq, "c"+strconv.FormatInt(it.Seq, 10)
		}
	}
	var firstUser, lastSay string
	seen := map[string]bool{}
	for _, it := range e.items[start:] {
		switch it.Role {
		case "user":
			if firstUser == "" {
				firstUser = it.Text
			}
		case "assistant":
			lastSay = it.Text
		case "card":
			if it.Ticket != "" && !seen[it.Ticket] {
				seen[it.Ticket] = true
				rec.Tickets = append(rec.Tickets, it.Ticket)
			}
		}
	}
	rec.Title = clip(oneLine(firstUser), easyChatTitleMax)
	var sums []string
	titled := ""
	n := 0
	for _, t := range rec.Tickets {
		c := e.cardLocked(t)
		if c == nil {
			continue
		}
		v := s.easyViewLocked(c)
		if c.Status != nil && c.Status.Title != "" {
			titled, n = c.Status.Title, n+1
		}
		if v.Summary != "" && len(sums) < 2 {
			sums = append(sums, v.Summary)
		}
	}
	if n == 1 {
		rec.Title = clip(titled, easyChatTitleMax)
	}
	if e.st.ChatSum != "" {
		rec.Summary, rec.ByAssistant = e.st.ChatSum, true
	} else {
		if t := firstSentence(lastSay, easySummaryMax); t != "" {
			sums = append(sums, t)
		}
		rec.Summary = strings.Join(sums, " ")
	}
	return rec
}

// easyRecordChatLocked: 지금 대화를 닫으며 기록한다(사람·비서 말이나 카드가 하나라도 있을 때만). ChatSum은 비운다.
func (s *Server) easyRecordChatLocked(now time.Time) {
	e := s.easy
	rec := s.currentChatLocked()
	e.st.ChatSum = ""
	if rec.Title == "" && rec.Summary == "" && len(rec.Tickets) == 0 {
		return
	}
	rec.EndedAt = now
	if rec.StartedAt.IsZero() {
		rec.StartedAt = now
	}
	e.st.Chats = append(e.st.Chats, rec)
	if len(e.st.Chats) > easyChatMax {
		e.st.Chats = append([]*easyChatRec(nil), e.st.Chats[len(e.st.Chats)-easyChatMax:]...)
	}
}

// chatRecLocked: id의 대화(지금 대화면 current=true). 없으면 nil.
func (s *Server) chatRecLocked(id string) (rec *easyChatRec, current bool) {
	if cur := s.currentChatLocked(); cur.ID == id {
		return cur, true
	}
	for _, c := range s.easy.st.Chats {
		if c.ID == id {
			return c, false
		}
	}
	return nil, false
}

// chatOutputsLocked: 대화 하나의 결과물(카드 세션 산출물 + 비서 말 속 주소). e.mu 아래(세션·보관함 잠금을 잠깐 잡는다).
func (s *Server) chatOutputsLocked(rec *easyChatRec, current bool) []easyOutput {
	var out []easyOutput
	seen := map[string]bool{}
	add := func(o Output, project, ticket string) {
		k := o.Kind + "|" + o.URL + "|" + o.Path + "|" + ticket
		if seen[k] {
			return
		}
		seen[k] = true
		row := easyOutput{Output: o, Project: project, Ticket: ticket, Chat: rec.ID}
		if o.Kind == "file" {
			if c := s.easy.cardLocked(ticket); c != nil && c.Self && c.Owner != "" {
				// 직접 처리한 카드의 가상 번호는 출처로 남기고, 실제 파일이 등록된 세션으로 연다.
				if _, files, ok := s.outputsOf(c.Owner); ok && hasFileOutput(files, o.Path) {
					row.Session = c.Owner
				}
			}
		}
		out = append(out, row)
	}
	var tickets []string
	for _, t := range rec.Tickets { // 카드와 그 일꾼(easy_workers.go)
		tickets = append(tickets, t)
		if c := s.easy.cardLocked(t); c != nil {
			for _, w := range c.Workers {
				tickets = append(tickets, w.Ticket)
			}
		}
	}
	for _, t := range tickets {
		project := ""
		if c := s.easy.cardLocked(t); c != nil {
			project = c.Project
		} else if _, w := s.easy.workerLocked(t); w != nil {
			project = w.Project
		}
		var outs []Output
		if c := s.easy.cardLocked(t); c != nil && c.Self {
			outs = c.Outputs
			if x := s.liveAssistant(c.Owner); x != nil && c.DoneAt.IsZero() { // 아직 하는 중: 지금까지 생긴 것
				for _, o := range x.snapshot().Outputs {
					if !o.At.Before(c.CreatedAt) {
						outs = append(outs, o)
					}
				}
			}
		} else if x := s.get(t); x != nil {
			outs = x.snapshot().Outputs
		} else if s.shelf != nil {
			if it, ok := s.shelf.get(t); ok {
				outs = it.Outputs
			}
		}
		for _, o := range outs {
			add(o, project, t)
		}
	}
	have := map[string]bool{} // 카드에 이미 묶인 주소는 비서 말에서 또 싣지 않는다(직접 카드가 마지막 말의 주소를 가짐)
	for _, o := range out {
		if o.URL != "" {
			have[o.URL] = true
		}
	}
	for _, it := range s.chatItemsLocked(rec, current) {
		if it.Role != "assistant" {
			continue
		}
		for _, o := range sayLinks(it.Text, it.At) { // 파일 경로는 쓰지 않는다
			if !have[o.URL] {
				add(o, "", "")
			}
		}
	}
	return out
}

// chatItemsLocked: 그 대화의 남아 있는 줄.
func (s *Server) chatItemsLocked(rec *easyChatRec, current bool) []easyItem {
	var items []easyItem
	for _, it := range s.easy.items {
		if it.Seq >= rec.StartSeq && (current || it.Seq <= rec.EndSeq) {
			items = append(items, it)
		}
	}
	return items
}

func (s *Server) chatViewLocked(rec *easyChatRec, current bool) easyChatView {
	v := easyChatView{ID: rec.ID, Title: rec.Title, Summary: rec.Summary, ByAssistant: rec.ByAssistant, StartedAt: rec.StartedAt, Current: current,
		Tasks: len(rec.Tickets), Outputs: len(s.chatOutputsLocked(rec, current))}
	if !current {
		at := rec.EndedAt
		v.EndedAt = &at
	}
	return v
}

// chatMatchLocked: 목록 거르기(project·agent·kind·q·since·before).
func (s *Server) chatMatchLocked(rec *easyChatRec, current bool, q map[string]string) bool {
	if p := q["project"]; p != "" || q["agent"] != "" {
		ok := false
		for _, t := range rec.Tickets {
			if c := s.easy.cardLocked(t); c != nil && (p == "" || c.Project == p) && (q["agent"] == "" || c.Agent == q["agent"]) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if k := q["kind"]; k != "" {
		ok := false
		for _, o := range s.chatOutputsLocked(rec, current) {
			ok = ok || o.Kind == k
		}
		if !ok {
			return false
		}
	}
	if t, ok := parseTimeQ(q["since"]); ok && !current && rec.EndedAt.Before(t) {
		return false
	}
	if t, ok := parseTimeQ(q["before"]); ok && !rec.StartedAt.Before(t) {
		return false
	}
	if w := strings.ToLower(strings.TrimSpace(q["q"])); w != "" {
		if !strings.Contains(strings.ToLower(rec.Title+" "+rec.Summary), w) {
			return false
		}
	}
	return true
}

func queryMap(r *http.Request, keys ...string) map[string]string {
	m := map[string]string{}
	for _, k := range keys {
		m[k] = clip(r.URL.Query().Get(k), 200)
	}
	return m
}

func (s *Server) easyReadOK(w http.ResponseWriter, r *http.Request) bool {
	return s.easyActor(w, r) && s.easyOnOK(w)
}

// GET /api/easy/chats?q=&project=&agent=&kind=&since=&before= → [easyChatView] 지금 대화가 맨 위, 나머지는 최신부터.
func (s *Server) easyChats(w http.ResponseWriter, r *http.Request) {
	if !s.easyReadOK(w, r) {
		return
	}
	q := queryMap(r, "q", "project", "agent", "kind", "since", "before")
	e := s.easy
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []easyChatView{}
	if cur := s.currentChatLocked(); (cur.Title != "" || len(cur.Tickets) > 0) && s.chatMatchLocked(cur, true, q) {
		out = append(out, s.chatViewLocked(cur, true))
	}
	for i := len(e.st.Chats) - 1; i >= 0; i-- {
		if c := e.st.Chats[i]; s.chatMatchLocked(c, false, q) {
			out = append(out, s.chatViewLocked(c, false))
		}
	}
	writeJSON(w, out)
}

// GET /api/easy/chats/{id} → {chat, items, cards, decisions, outputs, trimmed}
func (s *Server) easyChatGet(w http.ResponseWriter, r *http.Request) {
	if !s.easyReadOK(w, r) {
		return
	}
	e := s.easy
	e.mu.Lock()
	rec, current := s.chatRecLocked(r.PathValue("id"))
	if rec == nil {
		e.mu.Unlock()
		writeCode(w, 404, "no-chat", "없는 대화입니다", nil)
		return
	}
	items := s.chatItemsLocked(rec, current)
	trimmed := len(e.items) > 0 && e.items[0].Seq > max(rec.StartSeq, 1)
	cards := map[string]easyCardView{}
	for _, t := range rec.Tickets {
		if c := e.cardLocked(t); c != nil {
			cards[t] = s.easyViewLocked(c)
		}
	}
	decisions := map[string]easyAsk{}
	for _, it := range items {
		if it.Role == "review" {
			if d := e.askLocked(it.Decide); d != nil {
				decisions[it.Decide] = *d
			}
		}
	}
	view := s.chatViewLocked(rec, current)
	outs := s.chatOutputsLocked(rec, current)
	e.mu.Unlock()
	for id, d := range decisions {
		s.easyFillClosed(&d)
		decisions[id] = d
	}
	if items == nil {
		items = []easyItem{}
	}
	if outs == nil {
		outs = []easyOutput{}
	}
	writeJSON(w, map[string]any{"chat": view, "items": items, "cards": cards, "decisions": decisions, "outputs": outs, "trimmed": trimmed})
}

// GET /api/easy/outputs?kind=&excludeDone=1&chat=&project=&ticket=&since= → [easyOutput] 최신부터(500개).
func (s *Server) easyOutputs(w http.ResponseWriter, r *http.Request) {
	if !s.easyReadOK(w, r) {
		return
	}
	q := queryMap(r, "kind", "chat", "project", "ticket", "since", "q", "excludeDone")
	excludeDone := q["excludeDone"] == "1"
	word := strings.ToLower(strings.TrimSpace(q["q"]))
	since, _ := parseTimeQ(q["since"]) // 빈 값이면 0(parseSince는 오늘 0시로 채운다)
	e := s.easy
	e.mu.Lock()
	type one struct {
		rec     *easyChatRec
		current bool
	}
	chats := []one{{s.currentChatLocked(), true}}
	for _, c := range e.st.Chats {
		chats = append(chats, one{c, false})
	}
	out := []easyOutput{}
	for _, c := range chats {
		if q["chat"] != "" && c.rec.ID != q["chat"] {
			continue
		}
		list := s.chatOutputsLocked(c.rec, c.current)
		if !excludeDone {
			list = append(list, s.chatDoneLocked(c.rec)...)
		}
		for _, o := range list {
			if excludeDone && o.Kind == "done" {
				continue
			}
			if (q["kind"] == "" || o.Kind == q["kind"]) && (q["project"] == "" || o.Project == q["project"]) && (q["ticket"] == "" || o.Ticket == q["ticket"]) && (since.IsZero() || !o.At.Before(since)) &&
				(word == "" || strings.Contains(strings.ToLower(o.Title+" "+o.URL+" "+o.Path+" "+c.rec.Title), word)) { // q: 제목·주소·경로·대화 제목(상한 500 앞에서 거름)
				out = append(out, o)
			}
		}
	}
	e.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > easyOutListMax {
		out = out[:easyOutListMax]
	}
	writeJSON(w, out)
}

// POST /api/easy/chats/{id}/resume → {ok, seq, running}: 그 대화 이어서 하기. 관문은 새 대화와 같다(중대 결정 대기면 409).
func (s *Server) easyChatResume(w http.ResponseWriter, r *http.Request) {
	if !s.easyCloseOK(w, r) {
		return
	}
	id := r.PathValue("id")
	e := s.easy
	e.mu.Lock()
	rec, current := s.chatRecLocked(id)
	ctx := ""
	if rec != nil && !current {
		var lines []string
		items := s.chatItemsLocked(rec, false)
		for i := len(items) - 1; i >= 0 && len(lines) < 12; i-- {
			switch items[i].Role {
			case "user":
				lines = append(lines, "사용자: "+clip(oneLine(items[i].Text), 300))
			case "assistant":
				lines = append(lines, "비서: "+clip(oneLine(items[i].Text), 300))
			}
		}
		for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
			lines[i], lines[j] = lines[j], lines[i]
		}
		ctx = strings.Join(lines, "\n")
		if ctx == "" && rec.Summary != "" { // 원문 줄이 한도로 지워졌으면 요약으로
			ctx = "(지난 대화 요약) " + rec.Summary
		}
		if ctx == "" {
			ctx = "(지난 대화 제목) " + rec.Title
		}
	}
	e.mu.Unlock()
	switch {
	case rec == nil:
		writeCode(w, 404, "no-chat", "없는 대화입니다", nil)
		return
	case current:
		writeCode(w, 400, "current", "지금 대화입니다", nil)
		return
	}
	seq, running := s.easyCloseChat(actorWithVia(r), easyItem{Role: "system", Code: "resume", Chat: rec.ID}, clip(ctx, 6000))
	writeJSON(w, map[string]any{"ok": true, "seq": seq, "running": running})
}

// chatDoneLocked: 대화의 끝난 일 줄(kind done). 끝난(done·stopped이고 끝난 때가 있는) 카드마다 하나: title은 한 문장(요약, 없으면 일 이름), at은 끝난 때.
func (s *Server) chatDoneLocked(rec *easyChatRec) []easyOutput {
	var out []easyOutput
	for _, t := range rec.Tickets {
		c := s.easy.cardLocked(t)
		if c == nil {
			continue
		}
		v := s.easyViewLocked(c)
		if (v.State != "done" && v.State != "stopped") || v.DoneAt == nil {
			continue
		}
		title := v.Summary
		if title == "" {
			title = v.Title
		}
		out = append(out, easyOutput{Output: Output{Kind: "done", Title: title, At: *v.DoneAt}, Shelved: v.Shelved, Workers: v.Workers, Project: c.Project, Ticket: c.Ticket, Chat: rec.ID})
	}
	return out
}
