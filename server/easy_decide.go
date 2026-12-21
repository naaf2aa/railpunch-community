package main

// 이지 모드 E2: 비서 전용 MCP 도구 둘(서버·MCP 목록 3·4).
//   railpunch_status: 맡긴 일 카드의 화면 상태(제목·단계 2~4칸·지금 칸·누가 무엇을 줄·끝난 일 한 문장). 준 칸만 바꾼다.
//   railpunch_decide: 사람에게 결정을 묻는다(질문·근거·사실 셋·동사 단추 1~2개·바뀐 파일). 화면은 승인 시트로 그린다.
//
// railpunch_decide를 railpunch_ask를 넓히지 않고 새 도구로 둔 까닭(E2 판단):
//   - 입력 꼴이 다르다(단추 id·주 단추·사실 셋·파일). ask의 options(글 2~4개)에 끼우면 1.2.0 화면·알림(QASK2~4 번호 단추)이 결정을 번호 고르기로 그린다.
//   - 결정은 잠금 화면 번호 단추로 바로 답하지 않고 시트를 열어 답하게 한다(알림 Opts 0, 동작 없는 category QASK).
//   - 저장·답하기 길은 ask와 같다: 세션의 열린 질문(SessionAsk) 하나, POST /api/sessions/{id}/ask/answer {id, choice}, 409 stale, 휴대폰 입력 본인 확인,
//     결정 대기(decidePendingOK), 분당·시간당 한도. 그래서 새 답하기 경로·새 문지기가 없다.
// 중대 결정 관문과의 관계: 결정의 답은 비서 세션 입력에 글(「[사람 → 답] ask-…」)로 들어갈 뿐이고, 어떤 도구 호출도 허용하지 않는다.
// 관문(PreToolUse)은 그 뒤 실제 도구 호출마다 서버가 따로 붙잡는다. 화면 kind는 decide(보통 승인 시트)이고 gate(중대 결정 시트)가 되지 않는다.
//
// 묶음 결정(items 2~8, 설계 문서, 12/13 확정): 한 질문·한 단추를 맡긴 일 여럿에 같이 적용한다.
//   - 물을 때 항목마다 검사(이 비서의 카드·세션 ReplyTo가 이 비서·겹침·Queued·Failed·중대 결정 대기). 하나라도 걸리면 질문 전체를 만들지 않는다.
//   - 답할 때 {items:[티켓…]}(빼면 전부)로 고른 항목만 단추를 적용하고, 고른 항목은 다시 검사해 chosen | blocked(gate·gone), 뺀 항목은 skipped.
//   - 답은 여전히 글일 뿐이라 중대 결정 관문은 항목마다 따로 뜬다. 세션을 열지 않으므로 maxChildren·maxDepth는 비서가 railpunch_request를 부를 때 지금대로 탄다.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// ---- railpunch_status ----

const (
	statusTitleMax   = 60
	statusStepMax    = 16
	statusLineMax    = 100
	statusLinesMax   = 4
	statusSummaryMax = 160
)

func runesOK(t string, max int) bool { n := utf8.RuneCountInString(t); return n >= 1 && n <= max }

func (s *Server) easyStatusCall(me *Session, args json.RawMessage) (string, bool) {
	if me.kind() != easyKind || s.easy == nil {
		return "railpunch_status는 이지 모드 비서 세션만 씁니다.", true
	}
	var a struct {
		Ticket  string      `json:"ticket"`
		Title   *string     `json:"title"`
		Steps   []string    `json:"steps"`
		Step    *int        `json:"step"`
		Lines   *[]easyLine `json:"lines"`
		Summary *string     `json:"summary"`
		Chat    *string     `json:"chat"`    // 지금 대화 한 문장 요약(저장소 「이전 대화」, easy_store.go)
		Suggest *[]string   `json:"suggest"` // 대화 끝 추천 행동 2~3개(easy_more.go)
		Pair    bool        `json:"pair"`    // 휴대폰 연결 QR 카드(easy_pair.go)
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "인자를 읽지 못했습니다.", true
	}
	clean := func(t string) string { return safeShow(strings.Join(strings.Fields(t), " ")) }
	if a.Title != nil {
		if *a.Title = clean(*a.Title); *a.Title != "" && !runesOK(*a.Title, statusTitleMax) {
			return fmt.Sprintf("title은 %d자까지입니다.", statusTitleMax), true
		}
	}
	if a.Steps != nil {
		if len(a.Steps) < 2 || len(a.Steps) > 4 {
			return "steps는 2~4칸입니다.", true
		}
		for i := range a.Steps {
			if a.Steps[i] = clean(a.Steps[i]); !runesOK(a.Steps[i], statusStepMax) {
				return fmt.Sprintf("steps 한 칸은 1~%d자입니다.", statusStepMax), true
			}
		}
	}
	if a.Lines != nil {
		if len(*a.Lines) > statusLinesMax {
			return fmt.Sprintf("lines는 %d줄까지입니다.", statusLinesMax), true
		}
		for i := range *a.Lines {
			l := &(*a.Lines)[i]
			if l.Text = clean(l.Text); !runesOK(l.Text, statusLineMax) {
				return fmt.Sprintf("lines 한 줄은 1~%d자입니다.", statusLineMax), true
			}
			if l.Agent != "" && l.Agent != "claude" && l.Agent != "codex" {
				return "lines의 agent는 claude·codex·빈 값입니다.", true
			}
		}
	}
	if a.Summary != nil {
		if *a.Summary = clean(*a.Summary); *a.Summary != "" && !runesOK(*a.Summary, statusSummaryMax) {
			return fmt.Sprintf("summary는 %d자까지입니다.", statusSummaryMax), true
		}
	}
	if a.Chat != nil {
		if *a.Chat = clean(*a.Chat); *a.Chat != "" && !runesOK(*a.Chat, statusSummaryMax) {
			return fmt.Sprintf("chat은 %d자까지입니다.", statusSummaryMax), true
		}
	}
	if a.Suggest != nil {
		if n := len(*a.Suggest); n != 0 && (n < 2 || n > easySuggestN) {
			return fmt.Sprintf("suggest는 2~%d개입니다.", easySuggestN), true
		}
		for i := range *a.Suggest {
			if (*a.Suggest)[i] = clean((*a.Suggest)[i]); !runesOK((*a.Suggest)[i], easySuggestMax) {
				return fmt.Sprintf("suggest 하나는 1~%d자입니다.", easySuggestMax), true
			}
		}
	}
	e := s.easy
	e.mu.Lock()
	defer e.mu.Unlock()
	if me.ID != e.st.Assistant {
		return "지금 비서 세션이 아닙니다.", true
	}
	if a.Pair {
		msg, ok := s.easyPairLocked()
		if a.Suggest == nil && a.Chat == nil && a.Ticket == "" {
			return msg, !ok
		}
	}
	if a.Suggest != nil {
		e.st.Suggest = *a.Suggest
		if a.Chat == nil && a.Ticket == "" {
			e.saveLocked()
			return "추천 행동을 적었습니다.", false
		}
	}
	if a.Chat != nil {
		e.st.ChatSum = *a.Chat
		if a.Ticket == "" {
			e.saveLocked()
			return "이 대화 요약을 적었습니다.", false
		}
	}
	if a.Ticket == "self" { // 비서가 직접 하는 일 카드: 열린 것이 있으면 그것, 없으면 새로(easy.go closeSelfLocked가 차례 끝에 닫음)
		var open *easyCard
		for _, x := range e.st.Cards {
			if x.Self && x.Owner == me.ID && x.DoneAt.IsZero() {
				open = x
			}
		}
		if open == nil {
			sn := me.snapshot()
			now := time.Now()
			open = &easyCard{Ticket: me.ID + "~" + randHex(3), Project: DefaultID, Agent: sn.Agent, Title: "…", CreatedAt: now, StartedAt: now, Self: true, Owner: me.ID}
			if a.Title != nil && *a.Title != "" {
				open.Title = *a.Title
			}
			e.st.Cards = append(e.st.Cards, open)
			e.trimCardsLocked()
			e.addLocked(easyItem{Role: "card", Ticket: open.Ticket})
		}
		open.claimedAt = time.Now() // 이 차례가 쓴 직접 카드: 앞 차례 Stop이 닫지 않게(감사 4VDK ①)
		a.Ticket = open.Ticket
	}
	c := e.cardLocked(a.Ticket)
	if c == nil {
		return a.Ticket + "은 이 비서가 맡긴 일이 아닙니다. railpunch_request가 돌려준 번호를 쓰세요.", true
	}
	st := easyStatus{}
	if c.Status != nil {
		st = *c.Status
	}
	if a.Title != nil {
		st.Title = *a.Title
	}
	if a.Steps != nil {
		st.Steps = a.Steps
		if a.Step == nil && st.Step >= len(st.Steps) {
			st.Step = len(st.Steps) - 1
		}
	}
	if a.Step != nil {
		st.Step = *a.Step
	}
	if len(st.Steps) > 0 && (st.Step < 0 || st.Step >= len(st.Steps)) {
		return fmt.Sprintf("step은 0~%d입니다(지금 칸, 0부터).", len(st.Steps)-1), true
	}
	if len(st.Steps) == 0 {
		st.Step = 0
	}
	if a.Lines != nil {
		st.Lines = *a.Lines
	}
	if a.Summary != nil {
		st.Summary = *a.Summary
	}
	st.At = time.Now()
	c.Status = &st
	e.saveLocked()
	return a.Ticket + " 카드를 바꿨습니다.", false
}

var statusTool = map[string]any{
	"name":        "railpunch_status",
	"description": "(이지 모드 비서 전용) 맡긴 일 카드의 화면 상태를 쓴다. 준 칸만 바뀐다. 사용자는 이 카드로 진행을 본다. chat·suggest만 줄 때는 ticket을 비운다.",
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"ticket":  map[string]any{"type": "string", "description": "railpunch_request가 돌려준 번호. 맡기지 않고 직접 하는 일이면 \"self\""},
			"title":   map[string]any{"type": "string", "description": "짧은 일 이름(60자, 사용자 언어)"},
			"steps":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "단계 이름 2~4칸(각 16자, 예: 쓰기·검토·승인)"},
			"step":    map[string]any{"type": "integer", "description": "지금 칸(0부터)"},
			"lines":   map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"agent": map[string]any{"type": "string", "enum": []string{"claude", "codex", ""}}, "text": map[string]any{"type": "string"}, "done": map[string]any{"type": "boolean"}}, "required": []string{"text"}}, "description": "누가 무엇을 하는지 4줄까지(각 100자)"},
			"summary": map[string]any{"type": "string", "description": "끝났을 때 한 문장(160자). 「끝난 일」에 보인다"},
			"chat":    map[string]any{"type": "string", "description": "대화가 끝났다 싶을 때 이 대화가 무엇이었는지 한 문장(160자). 저장소 「이전 대화」 요약이 된다"},
			"pair":    map[string]any{"type": "boolean", "description": "사용자가 휴대폰을 이 Mac에 연결하려 할 때 true. 대화에 휴대폰 연결 QR 카드가 뜬다(짝 번호는 화면이 직접 보인다). ticket은 비운다"},
			"suggest": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "대화가 끝났다 싶을 때 사용자가 바로 이어서 할 만한 일 2~3개(각 30자, 사용자 언어, 누르면 그 글이 사용자 말로 간다). 되돌리기 어려운 일은 넣지 않는다"},
		},
		"required": []string{},
	},
}

// ---- railpunch_decide ----

type easyFacts struct {
	Where string `json:"where,omitempty"`
	Who   string `json:"who,omitempty"`
	Undo  string `json:"undo,omitempty"` // yes | no | 짧은 글(「됩니다(PR 닫기)」의 괄호 안)
}

type easyAction struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// easyAsk: 비서 결정 하나(열린 것은 세션 Ask와 같은 id, 답한 것은 기록으로 남김).
type easyAsk struct {
	ID       string        `json:"id"`
	Question string        `json:"question"`
	Detail   string        `json:"detail,omitempty"`
	Facts    *easyFacts    `json:"facts,omitempty"`
	Actions  []easyAction  `json:"actions"`
	Primary  string        `json:"primary"`
	Files    []string      `json:"files,omitempty"`
	Ticket   string        `json:"ticket,omitempty"` // 자세히 보기로 열 일(비서가 맡긴 카드)
	Items    []easyAskItem `json:"items,omitempty"`  // 묶음 결정 항목(2~8). 있으면 Ticket·Files는 비운다
	At       time.Time     `json:"at"`
	State    string        `json:"state"`            // open | answered | dismissed | replaced
	Choice   string        `json:"choice,omitempty"` // 고른 action id
	DoneAt   *time.Time    `json:"doneAt,omitempty"`
}

// easyAskItem: 묶음 결정 항목 하나. Result·Why는 답한 뒤에, Closed는 보여 줄 때 채운다(저장 값이 아님).
type easyAskItem struct {
	Ticket string   `json:"ticket"`
	Title  string   `json:"title"`
	Files  []string `json:"files,omitempty"`
	Undo   string   `json:"undo,omitempty"`
	Closed bool     `json:"closed,omitempty"` // 그 세션이 닫힘(Exited·Ended·목록에 없음). 화면이 「닫힘」을 보인다
	Result string   `json:"result,omitempty"` // chosen | skipped | blocked
	Why    string   `json:"why,omitempty"`    // blocked일 때 gate | gone
}

const (
	decideItemsMin = 2
	decideItemsMax = 8
	decideFactMax  = 120
	decideUndoMax  = 60
	decideLabelMax = 20
	decideFilesMax = 50
	decideFileMax  = 300
	easyAsksKeep   = 100
)

var decideActionID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,23}$`)

func easyDecideCheck(a *easyAsk) error {
	q, _, detail, err := askCheck(a.Question, nil, a.Detail)
	if err != nil {
		return err
	}
	a.Question, a.Detail = safeShow(q), safeShow(detail)
	if a.Facts != nil {
		f := a.Facts
		for _, p := range []*string{&f.Where, &f.Who} {
			*p = safeShow(strings.Join(strings.Fields(*p), " "))
			if utf8.RuneCountInString(*p) > decideFactMax {
				return fmt.Errorf("facts의 where·who는 %d자까지입니다", decideFactMax)
			}
		}
		f.Undo = safeShow(strings.Join(strings.Fields(f.Undo), " "))
		if utf8.RuneCountInString(f.Undo) > decideUndoMax {
			return fmt.Errorf("facts.undo는 yes·no나 %d자까지의 글입니다", decideUndoMax)
		}
		if *f == (easyFacts{}) {
			a.Facts = nil
		}
	}
	if len(a.Actions) < 1 || len(a.Actions) > 2 {
		return errors.New("actions는 1~2개입니다(하는 일을 그대로 말하는 동사, 예: 올리기·나중에)")
	}
	seen := map[string]bool{}
	for i := range a.Actions {
		x := &a.Actions[i]
		x.Label = safeShow(strings.Join(strings.Fields(x.Label), " "))
		if !decideActionID.MatchString(x.ID) || seen[x.ID] {
			return errors.New("actions의 id는 영문 소문자로 시작하는 24자까지(겹치지 않게)입니다")
		}
		if !runesOK(x.Label, decideLabelMax) {
			return fmt.Errorf("actions의 label은 1~%d자입니다", decideLabelMax)
		}
		seen[x.ID] = true
	}
	if a.Primary == "" {
		a.Primary = a.Actions[0].ID
	}
	if !seen[a.Primary] {
		return errors.New("primary는 actions의 id 중 하나입니다")
	}
	if len(a.Files) > decideFilesMax {
		return fmt.Errorf("files는 %d개까지입니다", decideFilesMax)
	}
	if err := decideFilesCheck(a.Files); err != nil {
		return err
	}
	if a.Items == nil {
		return nil
	}
	if len(a.Items) == 0 { // items:[]는 빼먹은 것과 다르다. ticket과 같이 와도 이 오류가 먼저
		return fmt.Errorf("items가 비었습니다. 묶음은 %d~%d개이고, 묶음이 아니면 items를 빼세요", decideItemsMin, decideItemsMax)
	}
	if len(a.Items) == 1 {
		return errors.New("items가 하나면 묶음이 아닙니다. ticket을 쓰세요")
	}
	if len(a.Items) > decideItemsMax {
		return fmt.Errorf("items는 %d~%d개입니다", decideItemsMin, decideItemsMax)
	}
	if a.Ticket != "" || len(a.Files) > 0 {
		return errors.New("items를 쓰면 ticket·files는 비우고 항목마다 적습니다")
	}
	seenT := map[string]bool{}
	for i := range a.Items {
		x := &a.Items[i]
		x.Ticket = strings.TrimSpace(x.Ticket)
		if x.Ticket == "" {
			return errors.New("items의 ticket이 비었습니다")
		}
		if seenT[x.Ticket] {
			return errors.New(x.Ticket + "이 items에 두 번 있습니다")
		}
		seenT[x.Ticket] = true
		x.Title = safeShow(strings.Join(strings.Fields(x.Title), " "))
		if utf8.RuneCountInString(x.Title) > statusTitleMax {
			return fmt.Errorf("items의 title은 %d자까지입니다", statusTitleMax)
		}
		x.Undo = safeShow(strings.Join(strings.Fields(x.Undo), " "))
		if utf8.RuneCountInString(x.Undo) > decideUndoMax {
			return fmt.Errorf("items의 undo는 %d자까지입니다", decideUndoMax)
		}
		if err := decideFilesCheck(x.Files); err != nil {
			return err
		}
		x.Closed, x.Result, x.Why = false, "", ""
	}
	return nil
}

func decideFilesCheck(files []string) error {
	if len(files) > decideFilesMax {
		return fmt.Errorf("files는 %d개까지입니다", decideFilesMax)
	}
	for i := range files {
		files[i] = safeShow(strings.TrimSpace(files[i]))
		if !runesOK(files[i], decideFileMax) {
			return fmt.Errorf("files 하나는 1~%d자입니다", decideFileMax)
		}
	}
	return nil
}

// easyItemsCheckLocked: 묶음 항목의 카드 검사(e.mu 아래). 이 비서의 카드여야 하고 줄에 서거나 열지 못한 카드는 안 된다. 빈 title은 카드 제목으로 채운다.
func (e *easyStore) easyItemsCheckLocked(items []easyAskItem) error {
	for i := range items {
		x := &items[i]
		c := e.cardLocked(x.Ticket)
		if c == nil {
			return errors.New(x.Ticket + "은 이 비서가 맡긴 일이 아닙니다")
		}
		if c.Queued {
			return errors.New(x.Ticket + "은 아직 차례를 기다리는 중이라 묶음에 넣을 수 없습니다")
		}
		if c.Failed != "" {
			return errors.New(x.Ticket + "은 열지 못한 일이라 묶음에 넣을 수 없습니다")
		}
		if x.Title == "" {
			x.Title = c.Title
			if c.Status != nil && c.Status.Title != "" {
				x.Title = c.Status.Title
			}
		}
	}
	return nil
}

// easyItemSessCheck: 항목 세션 검사(잠금 없이). 세션이 목록에 있고 결과가 이 비서에게 돌아오게 맡겨졌어야 한다(gone),
// 중대 결정을 기다리는 중이면 안 된다(gate). 문제없으면 "".
func (s *Server) easyItemSessCheck(asstID, ticket string) string {
	x := s.get(ticket)
	if x == nil {
		return "gone"
	}
	if sn := x.snapshot(); sn.ReplyTo != asstID || sn.ID == asstID {
		return "gone"
	}
	if x.decideHold.Load() != nil {
		return "gate"
	}
	return ""
}

func (s *Server) easyDecideCall(me *Session, args json.RawMessage) (string, bool) {
	if me.kind() == easyKind && s.easy != nil && !s.easyOn { // 1.4.0: 결정 카드·이지 알림을 내지 않는다
		return "이 판에서는 이지 모드가 꺼져 있어 railpunch_decide를 쓸 수 없습니다. 사람에게 물을 때는 railpunch_ask를 쓰세요.", true
	}
	if me.kind() != easyKind || s.easy == nil {
		return "railpunch_decide는 이지 모드 비서 세션만 씁니다. 사람에게 물을 때는 railpunch_ask를 쓰세요.", true
	}
	var d easyAsk
	if err := json.Unmarshal(args, &d); err != nil {
		return "인자를 읽지 못했습니다.", true
	}
	if err := easyDecideCheck(&d); err != nil {
		return err.Error(), true
	}
	e := s.easy
	e.mu.Lock()
	if me.ID != e.st.Assistant {
		e.mu.Unlock()
		return "지금 비서 세션이 아닙니다.", true
	}
	if d.Ticket != "" && e.cardLocked(d.Ticket) == nil {
		e.mu.Unlock()
		return d.Ticket + "은 이 비서가 맡긴 일이 아닙니다.", true
	}
	if err := e.easyItemsCheckLocked(d.Items); err != nil {
		e.mu.Unlock()
		return err.Error() + ". 묶음 질문을 만들지 않았습니다.", true
	}
	e.mu.Unlock()
	for _, x := range d.Items {
		switch s.easyItemSessCheck(me.ID, x.Ticket) {
		case "gone":
			return x.Ticket + "은 이 비서에게 결과가 돌아오는 세션이 아닙니다. 묶음 질문을 만들지 않았습니다.", true
		case "gate":
			return x.Ticket + "은 중대 결정을 기다리는 중입니다. 그 확인은 따로 받습니다. 묶음 질문을 만들지 않았습니다.", true
		}
	}
	ok, quiet := askAllow(me.ID, time.Now()) // ask와 같은 한도(분당 3·시간당 20)를 같이 센다
	if !ok {
		return "너무 자주 물었습니다. 앞 결정의 답을 기다리세요.", true
	}
	labels := make([]string, len(d.Actions))
	for i, x := range d.Actions {
		labels[i] = x.Label
	}
	d.ID, d.At, d.State, d.Choice, d.DoneAt = "ask-"+randHex(3), time.Now(), "open", "", nil
	ask := &SessionAsk{ID: d.ID, Question: d.Question, Options: labels, Detail: d.Detail, At: d.At}
	me.mu.Lock()
	prev := me.Ask
	me.Ask = ask
	me.mu.Unlock()
	e.mu.Lock()
	if prev != nil {
		if p := e.askLocked(prev.ID); p != nil && p.State == "open" {
			p.State = "replaced"
		}
	}
	e.st.Asks = append(e.st.Asks, &d)
	if len(e.st.Asks) > easyAsksKeep {
		e.st.Asks = e.st.Asks[len(e.st.Asks)-easyAsksKeep:]
	}
	e.addLocked(easyItem{Role: "review", Decide: d.ID})
	e.mu.Unlock()
	audit := d.ID
	if len(d.Items) > 0 {
		ts := make([]string, len(d.Items))
		for i, x := range d.Items {
			ts[i] = x.Ticket
		}
		audit += fmt.Sprintf(" n=%d %s", len(d.Items), strings.Join(ts, ","))
	}
	s.audit.log("hook:"+me.ID, "easy-decide", me.ID, audit)
	if !quiet {
		s.notifyEasyDecide(me, ask, len(d.Items))
	}
	return fmt.Sprintf("사용자에게 결정을 물었습니다(%s). 답은 「[사람 → 답] %s …」 메시지로 들어오고 고른 단추 id가 적혀 있습니다. 이 답은 중대 결정 확인을 대신하지 않습니다(위험한 명령은 서버가 따로 확인합니다). 기다리는 동안 할 수 있는 일은 계속하세요.", d.ID, d.ID), false
}

// notifyDecide: ask 알림과 같은 길이지만 번호 단추를 싣지 않는다(잠금 화면에서 바로 고르지 않고 시트를 열게).
func (s *Server) notifyEasyDecide(sess *Session, a *SessionAsk, n int) {
	snap := sess.snapshot()
	m := notifyMsg(&snap, "확인이 필요합니다", "")
	m.Kind, m.Ans = "ask", ""
	m.Tag = "ask-" + m.Ticket
	m.Body = askPushBody(a.Question, nil)
	if n > 0 {
		m.Body += fmt.Sprintf(" · 일 %d개", n) // 화면 규칙 DESIGN ui21 「묶음 결정」. 기기 언어는 trParts가 조각마다 바꾼다(i18n 「일 {}개」)
	}
	m.AskID, m.Opts = a.ID, 0
	go s.push.Send(m)
	s.rtc.notifyMaster(snap.ID, m)
}

func (e *easyStore) askLocked(id string) *easyAsk {
	for i := len(e.st.Asks) - 1; i >= 0; i-- {
		if e.st.Asks[i].ID == id {
			return e.st.Asks[i]
		}
	}
	return nil
}

// easyDecisionFor: 열린 질문 askID가 비서 결정이면 그 모양.
func (s *Server) easyDecisionFor(sessID, askID string) *easyAsk {
	if s.easy == nil {
		return nil
	}
	e := s.easy
	e.mu.Lock()
	var c *easyAsk
	if sessID == e.st.Assistant {
		if d := e.askLocked(askID); d != nil {
			cp := *d
			c = &cp
		}
	}
	e.mu.Unlock()
	if c != nil {
		s.easyFillClosed(c)
	}
	return c
}

// easyFillClosed: 항목을 복사해 세션이 닫혔는지 채운다(e.mu를 잡지 않은 채로. s.mu·세션 잠금을 잡는다).
func (s *Server) easyFillClosed(d *easyAsk) {
	if len(d.Items) == 0 {
		return
	}
	d.Items = append([]easyAskItem(nil), d.Items...)
	for i := range d.Items {
		x := s.get(d.Items[i].Ticket)
		if x == nil {
			d.Items[i].Closed = true
			continue
		}
		sn := x.snapshot()
		d.Items[i].Closed = sn.Exited || sn.Ended
	}
}

// easyBatchPick: 묶음 결정 답의 items를 검사해 고른 티켓 집합을 돌려준다(잠금 없음). 묶음이 아니면 items가 없어야 한다.
// pick nil이면 전부. 단추를 고르지 않은 답(닫기·글만)에는 items를 줄 수 없다.
func easyBatchPick(d *easyAsk, pick *[]string, choice int, dismiss bool) (map[string]bool, error) {
	if d == nil || len(d.Items) == 0 {
		if pick != nil {
			return nil, errors.New("묶음 결정이 아닙니다")
		}
		return nil, nil
	}
	sel := map[string]bool{}
	if pick == nil {
		if dismiss || choice < 0 {
			return sel, nil
		}
		for _, x := range d.Items {
			sel[x.Ticket] = true
		}
		return sel, nil
	}
	if dismiss || choice < 0 {
		return nil, errors.New("단추를 고른 답에만 items를 씁니다")
	}
	if len(*pick) == 0 {
		return nil, errors.New("items가 비었습니다. 아무것도 하지 않으려면 다른 단추나 닫기를 쓰세요")
	}
	in := map[string]bool{}
	for _, x := range d.Items {
		in[x.Ticket] = true
	}
	for _, t := range *pick {
		if !in[t] {
			return nil, errors.New(t + "은 이 결정의 항목이 아닙니다")
		}
		if sel[t] {
			return nil, errors.New(t + "이 두 번 있습니다")
		}
		sel[t] = true
	}
	return sel, nil
}

// easyBatchResults: 항목마다 결과. 고른 항목은 지금 다시 검사(카드·소속은 gone, 중대 결정 대기는 gate), 고르지 않은 항목은 skipped.
func (s *Server) easyBatchResults(asstID string, d *easyAsk, sel map[string]bool) []easyAskItem {
	if d == nil || len(d.Items) == 0 {
		return nil
	}
	out := append([]easyAskItem(nil), d.Items...)
	for i := range out {
		x := &out[i]
		x.Closed, x.Why = false, ""
		if !sel[x.Ticket] {
			x.Result = "skipped"
			continue
		}
		why := ""
		if s.easy != nil {
			s.easy.mu.Lock()
			if s.easy.cardLocked(x.Ticket) == nil || asstID != s.easy.st.Assistant {
				why = "gone"
			}
			s.easy.mu.Unlock()
		}
		if why == "" {
			why = s.easyItemSessCheck(asstID, x.Ticket)
		}
		if why != "" {
			x.Result, x.Why = "blocked", why
		} else {
			x.Result = "chosen"
		}
	}
	return out
}

// easyBatchCount: chosen·skipped·blocked 수.
func easyBatchCount(items []easyAskItem) (c, sk, b int) {
	for _, x := range items {
		switch x.Result {
		case "chosen":
			c++
		case "skipped":
			sk++
		case "blocked":
			b++
		}
	}
	return
}

// easyDecideAnswerText: 결정 답(고른 단추 id와 이름). d가 nil이면 보통 ask 글.
// d와 results는 askAnswer가 이미 읽고 계산한 값을 그대로 받는다(다시 읽지 않음: 비서가 바뀌는 경계에서도 응답 JSON과 답 글이 같게, 검토 ③).
// results: 묶음 결정 항목 결과(easyBatchResults). 항목마다 한 줄로 적는다(응답 JSON items와 같은 값).
func easyDecideAnswerText(d *easyAsk, a *SessionAsk, choice int, text string, dismiss bool, results []easyAskItem) string {
	if d == nil {
		return askAnswerText(a, choice, text, dismiss)
	}
	q := []rune(a.Question)
	if len(q) > 80 {
		q = append(q[:79], '…')
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[사람 → 답] %s 「%s」\n", a.ID, string(q))
	switch {
	case dismiss:
		b.WriteString("답 없이 닫았습니다. 이 결정은 하지 않은 것으로 보고, 할 수 있는 만큼 진행하세요.")
	case choice >= 0 && choice < len(d.Actions):
		fmt.Fprintf(&b, "고름: %s 「%s」", d.Actions[choice].ID, d.Actions[choice].Label)
		if len(results) > 0 {
			c, _, _ := easyBatchCount(results)
			fmt.Fprintf(&b, " — %d개 중 %d개", len(results), c)
		}
		if text != "" {
			b.WriteString("\n덧붙임: " + text)
		}
	default:
		b.WriteString("덧붙임: " + text)
	}
	for _, x := range results {
		b.WriteString("\n- " + x.Ticket + " ")
		switch {
		case x.Result == "chosen":
			b.WriteString(d.Actions[choice].ID)
		case x.Result == "blocked" && x.Why == "gate":
			b.WriteString("막힘(중대 결정 대기 중, 따로 확인)")
		case x.Result == "blocked":
			b.WriteString("막힘(이 비서의 일이 아니게 됨, 하지 않음)")
		default:
			b.WriteString("빠짐(사람이 뺌, 하지 않음)")
		}
	}
	if len(results) > 0 {
		b.WriteString("\n(이 답은 중대 결정 확인을 대신하지 않습니다. 고른 항목마다 기존 길(railpunch_send·railpunch_request)로 하세요. 새 세션은 동시 6개 한도를 따르고, 위험한 명령은 서버가 하나씩 확인합니다.)")
	} else {
		b.WriteString("\n(이 답은 중대 결정 확인을 대신하지 않습니다.)")
	}
	return b.String()
}

// easyAnswered: ask/answer가 결정에 답했을 때 기록(대화의 review 줄이 「답함」으로 바뀐다).
func (s *Server) easyAnswered(sessID, askID string, choice int, dismiss bool, results []easyAskItem) {
	if s.easy == nil {
		return
	}
	e := s.easy
	e.mu.Lock()
	defer e.mu.Unlock()
	if sessID != e.st.Assistant {
		return
	}
	d := e.askLocked(askID)
	if d == nil {
		return
	}
	now := time.Now()
	d.DoneAt = &now
	switch {
	case dismiss:
		d.State = "dismissed"
	default:
		d.State = "answered"
		if choice >= 0 && choice < len(d.Actions) {
			d.Choice = d.Actions[choice].ID
		}
	}
	if len(results) == len(d.Items) && len(results) > 0 {
		d.Items = results
	}
	e.saveLocked()
}

var decideTool = map[string]any{
	"name":        "railpunch_decide",
	"description": "(이지 모드 비서 전용) 사용자에게 결정을 묻는다. 화면에 승인 시트(질문·사실 셋·동사 단추)로 뜬다. 바로 돌아오며, 답은 「[사람 → 답] ask-…」 메시지로 고른 단추 id와 함께 들어온다. 세션마다 열린 질문은 하나(railpunch_ask와 같이 셈). 중대 결정 확인(위험한 명령 관문)은 이것으로 대신할 수 없다.",
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question": map[string]any{"type": "string", "description": "물을 것 한 줄(300자, 사용자 언어)"},
			"detail":   map[string]any{"type": "string", "description": "설명 한두 줄(1500자까지)"},
			"facts": map[string]any{"type": "object", "properties": map[string]any{
				"where": map[string]any{"type": "string", "description": "어디로(프로젝트·대상, 120자)"},
				"who":   map[string]any{"type": "string", "description": "누가(「Claude가 쓰고 Codex가 검토」, 120자)"},
				"undo":  map[string]any{"type": "string", "description": "되돌리기: yes | no | 짧은 글(「PR 닫기」, 60자)"},
			}},
			"actions": map[string]any{"type": "array", "minItems": 1, "maxItems": 2, "items": map[string]any{"type": "object", "properties": map[string]any{
				"id":    map[string]any{"type": "string", "description": "영문 소문자 id(예: push, later)"},
				"label": map[string]any{"type": "string", "description": "하는 일을 그대로 말하는 동사(20자, 예: 올리기·나중에)"},
			}, "required": []string{"id", "label"}}},
			"primary": map[string]any{"type": "string", "description": "주 단추 id(비우면 첫 것)"},
			"files":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "바뀐 파일(50개까지)"},
			"ticket":  map[string]any{"type": "string", "description": "이 결정이 닿는 맡긴 일 번호(자세히 보기로 연다)"},
			"items": map[string]any{"type": "array", "minItems": 2, "maxItems": 8, "description": "묶음 결정: 같은 단추를 맡긴 일 여럿에 한 번에 묻는다(2~8개). 쓰면 ticket·files는 비우고 항목마다 적는다. 사용자는 항목을 뺄 수 있고, 답에 항목마다 고름·빠짐·막힘이 적힌다. 중대 결정을 기다리는 일은 넣을 수 없다", "items": map[string]any{"type": "object", "properties": map[string]any{
				"ticket": map[string]any{"type": "string", "description": "railpunch_request가 돌려준 번호"},
				"title":  map[string]any{"type": "string", "description": "항목 이름(60자, 비우면 카드 제목)"},
				"files":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "바뀐 파일(50개까지)"},
				"undo":   map[string]any{"type": "string", "description": "되돌리기(60자)"},
			}, "required": []string{"ticket"}}},
		},
		"required": []string{"question", "actions"},
	},
}

// easyReplaced: 비서의 열린 결정이 새 질문(ask·decide)으로 바뀜.
func (s *Server) easyReplaced(sessID, askID string) {
	if s.easy == nil {
		return
	}
	e := s.easy
	e.mu.Lock()
	defer e.mu.Unlock()
	if sessID != e.st.Assistant {
		return
	}
	if d := e.askLocked(askID); d != nil && d.State == "open" {
		d.State = "replaced"
		e.saveLocked()
	}
}
