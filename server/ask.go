package main

// 1.2.0 세션이 사람에게 묻기(railpunch_ask). 설계: 설계 문서.
//   - 세션이 MCP로 묻는다 → 세션에 열린 질문(Ask) 하나, 알림 한 번, 도구는 바로 돌아온다(세션을 붙잡지 않음).
//   - 권한 창(Wait)과 따로 둔다. 상태를 waiting으로 바꾸면 deliverNow가 막혀 답을 넣을 수 없다.
//   - 사람이 답하면 그 세션 입력으로. 권한 창·치는 중·첫 지시 전이면 사람 입력 줄(Human PendingMsg)에 걸고 flushPending이 넣는다.
//   - 답하기는 askActor(사람 화면 + 확인된 주인 Mac). hook 토큰은 auth를 못 지난다.
//   - 알림 판 「F1」: 질문·선택지·askId는 pushseal 안쪽에만. category QASK(동작 없음) / QASK2~4(「1」~「N」).

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type SessionAsk struct {
	ID       string     `json:"id"`
	Question string     `json:"question"`
	Options  []string   `json:"options,omitempty"`
	Detail   string     `json:"detail,omitempty"`
	At       time.Time  `json:"at"`
	Create   *askCreate `json:"create,omitempty"` // 이지 비서: 새 프로젝트 만들기 줄(easy_project.go)
}

const (
	askQMax      = 300
	askOptMax    = 60
	askDetailMax = 1500
	askTextMax   = 2000
	askPerMin    = 3
	askPerHour   = 20
	askQuietPush = 2 * time.Minute
)

// askRate: 세션마다 묻은 시각들과 마지막 알림 시각(메모리, 서버를 다시 켜면 비움).
var askRate = struct {
	sync.Mutex
	hist map[string][]time.Time
	push map[string]time.Time
}{hist: map[string][]time.Time{}, push: map[string]time.Time{}}

// askActor: 답하기 판정. 사람 화면(이 Mac·짝 휴대폰)과 확인된 주인 Mac(일꾼 세션을 주인 화면이 프록시로 답함).
// gitActor와 같은 함수를 부르지만 뜻이 달라 이름을 따로 둔다(git 판정이 바뀌어도 따라 바뀌지 않게).
func (s *Server) askActor(r *http.Request) (bool, string) { return s.screenActor(r, true) }

// askCheck: 칸 한도. 돌려주는 것은 다듬은 값.
func askCheck(q string, opts []string, detail string) (string, []string, string, error) {
	q = strings.Join(strings.Fields(q), " ")
	detail = strings.TrimSpace(detail)
	if q == "" || utf8.RuneCountInString(q) > askQMax {
		return "", nil, "", fmt.Errorf("question은 1~%d자여야 합니다", askQMax)
	}
	if utf8.RuneCountInString(detail) > askDetailMax {
		return "", nil, "", fmt.Errorf("detail은 %d자까지입니다", askDetailMax)
	}
	if len(opts) == 1 || len(opts) > 4 {
		return "", nil, "", errors.New("options는 비우거나 2~4개여야 합니다")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(opts))
	for _, o := range opts {
		o = strings.Join(strings.Fields(o), " ")
		if o == "" || utf8.RuneCountInString(o) > askOptMax {
			return "", nil, "", fmt.Errorf("options 하나는 1~%d자여야 합니다", askOptMax)
		}
		if seen[o] {
			return "", nil, "", errors.New("options가 겹칩니다")
		}
		seen[o] = true
		out = append(out, o)
	}
	return q, out, detail, nil
}

// askAllow: 분당·시간당 한도. 통과하면 이번 것을 센다. quiet: 2분 안에 이미 알림을 보냈다(바꾼 질문은 알림 없이).
func askAllow(id string, now time.Time) (ok, quiet bool) {
	askRate.Lock()
	defer askRate.Unlock()
	var keep []time.Time
	min := 0
	for _, t := range askRate.hist[id] {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
			if now.Sub(t) < time.Minute {
				min++
			}
		}
	}
	if min >= askPerMin || len(keep) >= askPerHour {
		askRate.hist[id] = keep
		return false, false
	}
	askRate.hist[id] = append(keep, now)
	if t, ok := askRate.push[id]; ok && now.Sub(t) < askQuietPush {
		return true, true
	}
	askRate.push[id] = now
	return true, false
}

// askCall: MCP railpunch_ask
func (s *Server) askCall(me *Session, args json.RawMessage) (string, bool) {
	var a struct {
		Question string   `json:"question"`
		Options  []string `json:"options"`
		Detail   string   `json:"detail"`
		NewProj  string   `json:"newProject"` // 이지 비서만: 새 프로젝트 만들기 줄(easy_project.go)
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "인자를 읽지 못했습니다.", true
	}
	sn := me.snapshot()
	if shellKinds[sn.Agent] {
		return "셸 세션은 물을 수 없습니다.", true
	}
	var create *askCreate
	if a.NewProj = strings.TrimSpace(a.NewProj); a.NewProj != "" {
		if sn.Kind != easyKind || s.easyAssistant() != me {
			return "newProject는 이지 비서만 쓸 수 있습니다.", true
		}
		if len(a.Options) < 1 || len(a.Options) > 3 {
			return "newProject를 줄 때 options는 1~3개입니다(만들기 줄을 더해 4개까지).", true
		}
		n, dir, _, err := s.easyProjCheck(a.NewProj)
		if err != nil {
			return err.Error() + " 다른 이름으로 다시 물으세요.", true
		}
		create = &askCreate{Name: n, Choice: len(a.Options), Dir: dir}
		a.Options = append(append([]string(nil), a.Options...), easyProjLabel(n))
	}
	q, opts, detail, err := askCheck(a.Question, a.Options, a.Detail)
	if err != nil {
		return err.Error(), true
	}
	ok, quiet := askAllow(me.ID, time.Now())
	if !ok {
		return "너무 자주 물었습니다. 앞 질문의 답을 기다리세요.", true
	}
	ask := &SessionAsk{ID: "ask-" + randHex(3), Question: q, Options: opts, Detail: detail, At: time.Now(), Create: create}
	me.mu.Lock()
	if me.handoffPending {
		me.mu.Unlock()
		return errHandoff.Error(), true
	}
	prev := me.Ask
	me.Ask = ask
	me.mu.Unlock()
	if prev != nil {
		s.easyReplaced(me.ID, prev.ID) // 이지 비서의 열린 결정을 보통 질문이 바꿈(easy_decide.go)
	}
	s.audit.log("hook:"+me.ID, "ask", me.ID, ask.ID)
	if !quiet {
		s.notifyAsk(me, ask)
	}
	return fmt.Sprintf("물었습니다(%s). 답은 「[사람 → 답] %s …」 메시지로 들어옵니다. 기다리는 동안 할 수 있는 일은 계속하고, 답 없이는 못 하는 일만 멈추세요.", ask.ID, ask.ID), false
}

// askPushBody: 질문은 약 120자(두 줄)에서 줄이고, 줄을 바꿔 번호 선택지. 선택지 줄이 잘리지 않게.
func askPushBody(q string, opts []string) string {
	if utf8.RuneCountInString(q) > 120 {
		q = string([]rune(q)[:119]) + "…"
	}
	if len(opts) == 0 {
		return q
	}
	parts := make([]string, len(opts))
	for i, o := range opts {
		parts[i] = fmt.Sprintf("%d %s", i+1, o)
	}
	return q + "\n" + strings.Join(parts, " · ")
}

func (s *Server) notifyAsk(sess *Session, a *SessionAsk) {
	snap := sess.snapshot()
	m := notifyMsg(&snap, "확인이 필요합니다", "")
	m.Kind, m.Ans = "ask", ""
	m.Tag = "ask-" + m.Ticket // collapse-id: 바뀐 질문은 지난 알림을 바꾼다
	m.Body = askPushBody(a.Question, a.Options)
	m.AskID, m.Opts = a.ID, len(a.Options)
	if s.projects != nil && !s.projects.PhoneGate(snap.Project) {
		m.SID = snap.ID
	}
	go s.push.Send(m)
	s.rtc.notifyMaster(snap.ID, m) // ⑦ 이 Mac이 일꾼이면 주인에게도(주인이 휴대폰에 대신 보냄)
}

// askAnswerText: 세션에 넣는 글(표식 한 줄 + 본문).
func askAnswerText(a *SessionAsk, choice int, text string, dismiss bool) string {
	q := []rune(a.Question)
	if len(q) > 80 {
		q = append(q[:79], '…')
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[사람 → 답] %s 「%s」\n", a.ID, string(q))
	switch {
	case dismiss:
		b.WriteString("답 없이 닫았습니다. 이 질문의 답을 기다리지 말고 할 수 있는 만큼 진행하세요.")
	default:
		if choice >= 0 {
			fmt.Fprintf(&b, "고름: %d. %s", choice+1, a.Options[choice])
			if text != "" {
				b.WriteString("\n")
			}
		}
		if text != "" {
			b.WriteString("덧붙임: " + text)
		}
	}
	return b.String()
}

// POST /api/sessions/{id}/ask/answer {id, choice?, text?, dismiss?}
func (s *Server) askAnswer(w http.ResponseWriter, r *http.Request) {
	if ok, why := s.askActor(r); !ok {
		askErr(w, 403, "forbidden", why, nil)
		return
	}
	sess := s.get(r.PathValue("id"))
	if sess == nil || sess.snapshot().Exited || sess.snapshot().Ended {
		askErr(w, 404, "ended", "열려 있는 세션이 아닙니다", nil)
		return
	}
	var in struct {
		ID      string    `json:"id"`
		Choice  *int      `json:"choice"`
		Text    string    `json:"text"`
		Dismiss bool      `json:"dismiss"`
		Items   *[]string `json:"items"` // 묶음 결정: 고른 단추를 적용할 티켓(빼면 전부, easy_decide.go)
		Name    string    `json:"name"`  // 새 프로젝트 만들기 줄을 고를 때만: 고친 이름(비우면 권한 이름, easy_project.go)
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		askErr(w, 400, "bad-request", "요청 형식이 올바르지 않습니다", nil)
		return
	}
	if !decidePendingOK(w, sess) || !in.Dismiss && !s.phoneGateOK(w, r, sess, "answer") { // 결정·휴대폰 입력 관문(phonegate.go)
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if utf8.RuneCountInString(in.Text) > askTextMax {
		askErr(w, 400, "too-long", fmt.Sprintf("답은 %d자까지입니다", askTextMax), nil)
		return
	}
	// 새 프로젝트 만들기 줄: 답을 넣기 전에 만든다(실패하면 질문은 열린 채). 프로젝트 표 잠금은 세션 잠금 밖에서.
	made := ""
	in.Name = strings.TrimSpace(in.Name)
	if pre := sess.snapshot().Ask; !in.Dismiss && pre != nil && pre.ID == in.ID {
		isCreate := pre.Create != nil && in.Choice != nil && *in.Choice == pre.Create.Choice
		if in.Name != "" && !isCreate {
			askErr(w, 400, "bad-answer", "name은 새 프로젝트 만들기를 고를 때만 씁니다", nil)
			return
		}
		if isCreate {
			if !s.easyOnOK(w) {
				return
			}
			name := in.Name
			if name == "" {
				name = pre.Create.Name
			}
			p, code, err := s.easyProjCreate(name)
			if err != nil {
				st := 400
				if code == "project-exists" {
					st = 409
				} else if code == "create-failed" {
					st = 500
				}
				askErr(w, st, code, err.Error(), nil)
				return
			}
			made = p.Name
			s.audit.log(actorOf(r), "project-create", p.ID, "easy "+sess.ID)
			log.Printf("이지 새 프로젝트 만듦 %s (%s)", p.ID, sess.ID)
		}
	}
	dec := s.easyDecisionFor(sess.ID, in.ID) // 이지 비서 결정이면 그 모양(세션 잠금 전에, 잠금 순서)
	sess.mu.Lock()
	a := sess.Ask
	if a == nil {
		sess.mu.Unlock()
		askErr(w, 404, "no-ask", "열린 질문이 없습니다", nil)
		return
	}
	if a.ID != in.ID {
		sess.mu.Unlock()
		askErr(w, 409, "stale", "질문이 바뀌었습니다. 지금 질문을 확인해 주세요", map[string]any{"ask": a})
		return
	}
	choice := -1
	if in.Choice != nil {
		choice = *in.Choice
	}
	if !in.Dismiss && (choice < -1 || choice >= len(a.Options) || (choice < 0 && in.Text == "")) {
		sess.mu.Unlock()
		askErr(w, 400, "bad-answer", "고를 번호나 답 글이 필요합니다", nil)
		return
	}
	sel, err := easyBatchPick(dec, in.Items, choice, in.Dismiss)
	if err != nil {
		sess.mu.Unlock()
		askErr(w, 400, "bad-items", err.Error(), nil)
		return
	}
	if sess.requestLife.Request { // 답을 넣기 전에 질문을 내리는 짧은 동안에도 보관하지 않는다.
		sess.requestLife.Human, sess.requestLife.InputPending = true, true
	}
	sess.Ask = nil
	sess.mu.Unlock()
	results := s.easyBatchResults(sess.ID, dec, sel)                           // 묶음 항목마다 chosen | skipped | blocked(gate·gone)
	text := easyDecideAnswerText(dec, a, choice, in.Text, in.Dismiss, results) // 이지 비서 결정이면 고른 단추 id와 이름, 아니면 askAnswerText(easy_decide.go)
	if made != "" {
		text += "\n새 프로젝트를 만들었습니다: 「" + made + "」. 이 프로젝트에서 하세요." // 이름 뒤 조사를 붙이지 않는 꼴(받침에 따라 갈리지 않게)
	}
	hold, err := s.deliverAnswer(sess, text)
	if err != nil {
		askErr(w, 429, "busy", err.Error(), nil)
		return
	}
	auditDetail := a.ID
	if results != nil {
		c, sk, b := easyBatchCount(results)
		auditDetail += fmt.Sprintf(" chosen=%d skipped=%d blocked=%d", c, sk, b)
	}
	s.audit.log(actorOf(r), "ask-answer", sess.ID, auditDetail) // 답 글은 감사 기록에 넣지 않는다
	s.easyAnswered(sess.ID, a.ID, choice, in.Dismiss, results)
	out := map[string]any{"ok": true, "delivered": hold == ""}
	if results != nil {
		view := make([]map[string]string, len(results))
		for i, x := range results {
			view[i] = map[string]string{"ticket": x.Ticket, "result": x.Result}
			if x.Why != "" {
				view[i]["why"] = x.Why
			}
		}
		out["items"] = view
	}
	if hold != "" {
		out["hold"] = hold
	}
	writeJSON(w, out)
}

// deliverAnswer: 바로 넣거나 사람 입력 줄에 건다. hold: "" | waiting | typing | init
func (s *Server) deliverAnswer(sess *Session, text string) (string, error) {
	if queued, _, err := sess.queueHuman(text, false); err != nil {
		return "", err
	} else if queued {
		return "waiting", nil
	}
	sess.mu.Lock()
	initPending := sess.initPending
	sess.mu.Unlock()
	if initPending {
		return "init", sess.holdHuman(text, "init")
	}
	sess.inMu.Lock()
	defer sess.inMu.Unlock()
	if sess.typingHold(false, time.Now()) {
		return "typing", sess.holdHuman(text, "typing")
	}
	sess.humanSubmitted()
	if err := sess.write([]byte("\x1b[200~" + cleanPaste(text) + "\x1b[201~")); err != nil {
		return "", err
	}
	time.Sleep(80 * time.Millisecond)
	return "", sess.write([]byte("\r"))
}

// holdHuman: 창이 아닌 까닭(치는 중·첫 지시 전)으로도 사람 입력 줄에 건다. 넣기는 flushPending→flushHuman.
func (s *Session) holdHuman(text, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if normal, _ := s.pendingCountsLocked(); normal >= pendingMax {
		return errors.New("이 세션에 기다리는 입력이 너무 많습니다")
	}
	s.Pending = append(s.Pending, PendingMsg{ID: randHex(4), From: "사람", Text: text, At: time.Now(), Auto: true, Reason: reason, Human: true})
	return nil
}

// liveAskLocked: 끝난 세션에는 질문을 싣지 않는다(s.mu를 잡은 채로).
func (s *Session) liveAskLocked() *SessionAsk {
	if s.Exited || s.Ended || s.Ask == nil {
		return nil
	}
	a := *s.Ask
	a.Options = append([]string(nil), s.Ask.Options...)
	return &a
}

var askTool = map[string]any{
	"name":        "railpunch_ask",
	"description": "사용자에게 결정·확인을 묻는다. 평문으로 묻는 대신 이 도구를 쓰면 Railpunch 화면의 「확인 필요」 줄과 알림으로 사람에게 닿는다. 바로 돌아오며, 답은 「[사람 → 답] ask-…」 메시지로 들어온다. 기다리는 동안 할 수 있는 일은 계속한다. 세션마다 열린 질문은 하나이고, 새로 물으면 앞 것을 바꾼다.",
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question":   map[string]any{"type": "string", "description": "물을 것(300자까지, 한 줄)"},
			"options":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "고를 것 2~4개(각 60자). 비우면 글로 답한다"},
			"detail":     map[string]any{"type": "string", "description": "판단 근거(1500자까지). 화면에서 펼쳐 본다"},
			"newProject": map[string]any{"type": "string", "description": "(이지 비서만) 「어느 프로젝트에서 할까요?」에 새 프로젝트를 권할 때 그 이름(사용자 언어, 40자). 서버가 선택지 끝에 「새 프로젝트 『이름』 만들기」를 붙이고, 사람이 고르면 서버가 만든다. options는 1~3개"},
		},
		"required": []string{"question"},
	},
}

// askErr: JSON 오류 {code, error, …}(웹·앱이 code로 나눈다).
func askErr(w http.ResponseWriter, status int, code, msg string, extra map[string]any) {
	out := map[string]any{"code": code, "error": msg}
	for k, v := range extra {
		out[k] = v
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}

const askGuessAfter = 3 * time.Minute

// endsWithQuestion: 마지막 답의 끝 글자가 물음표인지(닫는 따옴표·괄호·마크다운 꾸밈은 건너뜀).
func endsWithQuestion(msg string) bool {
	msg = strings.TrimRight(msg, " \t\r\n*_`\"'”’)」』")
	return strings.HasSuffix(msg, "?") || strings.HasSuffix(msg, "？")
}

// askGuessLocked: 쉬는 중이 된 뒤 3분 동안 그대로이고(입력·새 턴이면 상태가 바뀜) 열린 질문이 없을 때만.
func (s *Session) askGuessLocked(now time.Time) bool {
	return s.askQ && s.State == "idle" && s.Subagents.live(now) == 0 && s.Ask == nil && !s.Exited && !s.Ended && !s.StateAt.IsZero() && now.Sub(s.StateAt) >= askGuessAfter
}
