package main

// 객실 처리 속도(1.4.1.1 S1, 12/17 사용자 결정, Codex R-12 기록 대조):
//   - 진행 줄: 맡긴 일이 몇 분씩 말이 없을 때, 서버가 일꾼의 마지막 도구 종류와 할 일 목록 진척을 카드에 싣는다(모델 호출 없음).
//   - 중간 말: 비서가 도구를 부르기 전에 쓴 말을 차례가 끝나기 전에 화면에 흘려보낸다(지금은 Stop 때에만 들어감).
//   - 단계 시간: 접수 → 발권 → 일꾼 첫 도구 → 끝남 → 비서 안내를 카드에 적고 로그 한 줄로 남긴다.

import (
	"encoding/json"
	"hash/fnv"
	"log"
	"strings"
	"time"
	"unicode/utf8"
)

// actKind: 도구 이름을 화면 진행 줄의 종류로. 입력 내용(경로·명령)은 싣지 않는다.
// web | read | write | run | agent | tool, 할 일 목록 도구는 빈 값(종류를 바꾸지 않음).
func actKind(tool string) string {
	t := strings.ToLower(tool)
	switch {
	case t == "" || t == "todowrite" || t == "update_plan":
		return ""
	case strings.HasPrefix(t, "mcp__"):
		if strings.Contains(t, "search") || strings.Contains(t, "fetch") || strings.Contains(t, "browser") || strings.Contains(t, "chrome") {
			return "web"
		}
		return "tool"
	case strings.Contains(t, "websearch") || strings.Contains(t, "webfetch") || strings.Contains(t, "web_search") || strings.Contains(t, "web_fetch"):
		return "web"
	case t == "read" || t == "grep" || t == "glob" || t == "ls" || t == "read_file" || t == "list_dir" || t == "view_image":
		return "read"
	case t == "write" || t == "edit" || t == "multiedit" || t == "notebookedit" || t == "apply_patch":
		return "write"
	case t == "bash" || t == "shell" || t == "exec_command" || t == "local_shell" || t == "write_stdin":
		return "run"
	case t == "task" || t == "agent":
		return "agent"
	}
	return "tool"
}

// easyAct: 카드 진행 줄(화면이 언어별 문장으로: 「웹에서 찾는 중 · 3/5」).
type easyAct struct {
	Kind  string    `json:"kind"`
	At    time.Time `json:"at"`
	Done  int       `json:"done,omitempty"`  // 할 일 목록 끝난 칸
	Total int       `json:"total,omitempty"` // 할 일 목록 전체 칸
}

// actOf: 일하는 세션의 진행 줄. 이번 차례에 도구를 아직 안 썼거나 일하는 중이 아니면 nil.
// todos=false면 할 일 진척을 싣지 않는다(비서 세션의 할 일 목록은 지난 직접 일의 것일 수 있음, 감사 ⑤).
// 할 일 목록은 snapshot에 없어 잠금을 잡고 센다.
func actOf(x *Session, todos bool) *easyAct {
	sn := x.snapshot()
	if sn.State != "working" || sn.act == "" {
		return nil
	}
	a := &easyAct{Kind: sn.act, At: sn.actAt}
	if todos {
		x.mu.Lock()
		cur := x.todosLive // 이번 차례에 갱신한 할 일 목록만(지난 일의 5/5가 후속 일에 붙지 않게, 감사 R6N0 ⑤). 복구용 Todos는 그대로 둔다
		for _, t := range x.Todos {
			if !cur {
				break
			}
			a.Total++
			if t.Status == "completed" {
				a.Done++
			}
		}
		x.mu.Unlock()
	}
	return a
}

// easyCardActLocked: 카드(직접 카드면 비서)와 더 연 일꾼 가운데 지금 일하는 세션의 가장 최근 진행 줄. e.mu를 잡고 부른다.
// 일꾼은 끝난 적이 있어도(DoneAt) 후속 일로 다시 일할 수 있어 지금 상태로만 고른다(감사 ⑤).
func (s *Server) easyCardActLocked(c *easyCard) *easyAct {
	var best *easyAct
	pick := func(id string, todos bool) {
		if x := s.get(id); x != nil {
			if a := actOf(x, todos); a != nil && (best == nil || a.At.After(best.At)) {
				best = a
			}
		}
	}
	if c.Self {
		if c.DoneAt.IsZero() { // 끝난 직접 카드에 비서의 다음 일 도구가 붙지 않게(감사 6L9Q ⑤)
			pick(c.Owner, false)
		}
	} else {
		pick(c.Ticket, true)
	}
	for _, wk := range c.Workers {
		pick(wk.Ticket, true)
	}
	return best
}

// easySayMid: 비서가 차례 중간에 쓴 말(도구를 부르기 전의 글)을 바로 화면에 넣는다. 본 차례 PostToolUse 훅에서 따로 돈다.
// 대화 원문의 마지막 답(context_meter.go answer)을 읽고, e.mu를 잡은 채 세션 잠금으로 다음을 확인한 뒤에만 넣는다(감사 검토 ②③):
//   - 훅 때의 차례 번호와 같고 차례가 아직 안 끝났다(Stop이 먼저 처리됐거나 늦게 끝난 앞 차례 고루틴이면 버림).
//     Stop은 turnEnded를 켠 뒤에 easyOnStop을 띄우고, easyOnStop도 e.mu 안에서 saidMid를 보므로 순서가 뒤집히지 않는다.
//   - 이번 차례에 이미 넣은 말(saidMid)이나 바로 앞 비서 말과 다르다.
//
// Claude 비서만(Codex 원문은 answer가 없음).
func (s *Server) easySayMid(sess *Session, turn int) {
	if s.easy == nil {
		return
	}
	sess.midMu.Lock() // 같은 세션의 중간 말은 하나씩: 늦게 잡은 쪽은 더 새 원문을 읽으므로 앞 말이 뒤에 들어가지 않는다(감사 K4M3 ④)
	defer sess.midMu.Unlock()
	sn := sess.snapshot()
	if sn.Kind != easyKind || sn.Agent != "claude" {
		return
	}
	d := sess.meter.read(&sn)
	if !answerFresh(sess, &sn, d) { // 답이 이번 차례 경계 앞에 쓰인 것: 앞 차례 답이다(감사 9KEO ①·6LU0 ②)
		return
	}
	ans := d.long                                        // 한 메시지의 글 블록을 이은 것: 빈 Stop(easyTurnAnswer)과 같은 기준이라 saidMidSame이 맞는다(감사 7D3K ①)
	if ans == "" || utf8.RuneCountInString(ans) > 3000 { // 잘린 긴 답은 흘려보내지 않는다: Stop이 전문을 넣는다(감사 K4M3 ①)
		return
	}
	e := s.easy
	e.mu.Lock()
	defer e.mu.Unlock()
	if sn.ID != e.st.Assistant {
		return
	}
	if e.saidSinceUserLocked(clipTail(ans, easySayMax)) { // 이번 사람 말 뒤에 같은 비서 말이 이미 있으면(앞 차례 답이 다시 읽힌 경우) 넣지도 saidMid로 적지도 않는다(감사 K4M3 ⑤)
		return
	}
	sess.mu.Lock()
	ok := sess.turnNo == turn && !sess.turnEnded && sess.stopPend == 0 && sess.saidMid != ans
	if ok {
		sess.saidMid = ans
	}
	sess.mu.Unlock()
	if !ok {
		return
	}
	s.easyTimeLocked(time.Now())
	e.addLocked(easyItem{Role: "assistant", Text: clipTail(ans, easySayMax), Outputs: s.easySayOutputsLocked(ans, sess)})
}

// saidSinceUserLocked: 지금 대화에서 마지막 사람 말 뒤(사람 말이 없으면 대화 시작 뒤)에 같은 비서 말이 있는가.
func (e *easyStore) saidSinceUserLocked(text string) bool {
	text = strings.TrimSpace(text)
	chat := e.items[e.chatStartLocked():]
	for i := len(chat) - 1; i >= 0; i-- {
		switch chat[i].Role {
		case "user":
			return false
		case "assistant":
			if strings.TrimSpace(chat[i].Text) == text {
				return true
			}
		}
	}
	return false
}

// saidMidSame: easyOnStop이 e.mu 안에서 부른다. Stop 답을 원문 answer와 같은 꼴(clip 3000)로 바꿔 이번 차례 중간 말과 같은지(감사 ④ 긴 답).
func saidMidSame(sess *Session, last string) bool {
	sess.mu.Lock()
	mid := sess.saidMid
	sess.mu.Unlock()
	return mid != "" && clip(last, 3000) == mid
}

// easyTimeLocked: 비서 말이 들어갈 때 단계 시간을 적는다. e.mu를 잡고, 말을 넣기 전에 부른다.
//   - 마지막 사람 말 뒤 첫 비서 말이면 「첫 답」 시간을 로그에.
//   - 끝났는데 아직 안내하지 않은 카드는 이번 말을 안내로 보고 단계 시간을 로그에.
func (s *Server) easyTimeLocked(now time.Time) {
	e := s.easy
	for i := len(e.items) - 1; i >= 0; i-- {
		it := e.items[i]
		if it.Role == "assistant" {
			break
		}
		if it.Role == "user" {
			log.Printf("객실 시간: 첫 답 %s(접수 %s)", secs(now.Sub(it.At)), it.At.Format("15:04:05"))
			break
		}
	}
	// 안내로 볼 카드(감사 GWW6 ⑥·K4M3 ⑥): 지금 대화의 카드, 직접 일이 아님, 아직 안내 안 함,
	// 카드와 일꾼이 지금 아무도 일하지 않고, 그중 마지막으로 끝난 때가 마지막 비서 말 뒤
	lastSay := time.Time{}
	for i := len(e.items) - 1; i >= 0; i-- {
		if e.items[i].Role == "assistant" {
			lastSay = e.items[i].At
			break
		}
	}
	idle := func(id string) bool {
		x := s.get(id)
		return x == nil || x.snapshot().State != "working"
	}
	for _, c := range e.st.Cards {
		if c.Self || c.DoneAt.IsZero() || !c.ToldAt.IsZero() || !e.cardInChatLocked(c.Ticket) || !idle(c.Ticket) {
			continue
		}
		done, busy := c.DoneAt, false
		for _, wk := range c.Workers {
			if wk.DoneAt.IsZero() || !idle(wk.Ticket) {
				busy = true
				break
			}
			if wk.DoneAt.After(done) {
				done = wk.DoneAt
			}
		}
		if busy || !done.After(lastSay) {
			continue
		}
		c.ToldAt = now
		var first time.Time
		if x := s.get(c.Ticket); x != nil {
			first = x.snapshot().firstActAt
		}
		log.Printf("객실 시간 %s: %s", c.Ticket, cardTimes(c, first, done))
	}
}

// cardTimes: done은 카드와 일꾼 가운데 마지막으로 끝난 때. 「접수→발권 9초 · 발권→첫 도구 5초 · 일 3분59초 · 끝→안내 16초」. 모르는 칸은 뺀다.
func cardTimes(c *easyCard, first, done time.Time) string {
	var p []string
	add := func(name string, a, b time.Time) {
		if !a.IsZero() && !b.IsZero() && !b.Before(a) {
			p = append(p, name+" "+secs(b.Sub(a)))
		}
	}
	add("접수→발권", c.AskedAt, c.CreatedAt)
	start := c.StartedAt
	if start.IsZero() {
		start = c.CreatedAt
	}
	add("줄 대기", c.CreatedAt, c.StartedAt)
	add("시작→첫 도구", start, first)
	if !first.IsZero() {
		add("일", first, done)
	} else {
		add("일", start, done)
	}
	add("끝→안내", done, c.ToldAt)
	add("모두", c.AskedAt, c.ToldAt)
	return strings.Join(p, " · ")
}

func secs(d time.Duration) string { return d.Round(time.Second).String() }

// lastUserAtLocked: 마지막 사람 말 시각(카드 접수 시각).
func (e *easyStore) lastUserAtLocked() time.Time {
	for i := len(e.items) - 1; i >= 0; i-- {
		if e.items[i].Role == "user" {
			return e.items[i].At
		}
	}
	return time.Time{}
}

// easyStopDone: 객실 비서 Stop 처리가 끝났다. 그동안 미룬 새 차례 중간 말을 한 번 다시 본다(감사 6L9Q ③).
func (s *Server) easyStopDone(sess *Session) {
	sess.mu.Lock()
	sess.stopPend--
	turn, live := sess.turnNo, sess.stopPend == 0 && !sess.turnEnded
	sess.mu.Unlock()
	if live {
		s.easySayMid(sess, turn)
	}
}

// 카드 모습 순번(이어 읽기 crev): 카드 모습(easyCardView JSON)이 바뀔 때마다 순번을 올린다. 순번은 서버 실행 세대(cepoch)마다 0부터이고,
// 화면은 받은 crev·cepoch를 다음 요청에 실어 그 뒤 바뀐 카드만 받는다. 세대가 다르면 서버가 모두 다시 싣는다. 저장하지 않는다.
type cardRev struct {
	sum uint64
	rev int64
}

func (e *easyStore) crevNowLocked() int64 {
	return e.crevSeq
}

func (e *easyStore) crevEpochLocked() string {
	if e.cepoch == "" {
		e.cepoch = randHex(6)
	}
	return e.cepoch
}

func (s *Server) easyCardRevLocked(c *easyCard) (easyCardView, int64) {
	e := s.easy
	v := s.easyViewLocked(c)
	b, _ := json.Marshal(v)
	h := fnv.New64a()
	h.Write(b)
	sum := h.Sum64()
	if e.crev == nil {
		e.crev = map[string]cardRev{}
	}
	r, ok := e.crev[c.Ticket]
	if !ok || r.sum != sum {
		e.crevSeq++
		r = cardRev{sum: sum, rev: e.crevSeq}
		e.crev[c.Ticket] = r
	}
	return v, r.rev
}
