package main

// 사람이 치던 글 지키기(12/5 S16). 기준: 사람이 입력창에 치던 글은 절대 다른 세션 메시지와 함께 보내지 않는다.
//
// 예전에는 자동 전달(deliverNow)이 사람이 치는 중이어도 괄호 붙여넣기 + Enter를 보내서, 치다 만 글이 메시지와 함께 전송됐다.
//
//   - 사람 입력(Mac 웹소켓, 데이터 채널 "in", API 입력)은 humanWrite로 넣고 humanAt과 typed(입력창에 글이 남았나)를 적는다.
//     서버 자신의 입력(훅 답의 방향키, MCP send, 셸 첫 명령)은 여기를 거치지 않는다.
//   - typed: 마지막 사람 키가 Enter면 false, Ctrl-C·Ctrl-U(입력 비우기)면 false, 그 밖(글자, 방향키, 붙여넣기, Esc, 줄바꿈 Enter)은 true.
//     판단이 틀릴 수 있는 경우는 typed 쪽으로 기운다. 포커스 알림(ESC[I·ESC[O)과 마우스 보고는 사람 입력으로 치지 않는다.
//   - 자동 전달은 typed이거나 마지막 사람 키가 typingQuiet 안이면 넣지 않고 대기(Pending, auto 표시)로 남긴다(errTyping).
//     사람이 직접 누른 '보내기'는 typed일 때만 막는다(409, 입력창을 보내거나 지우라는 안내).
//   - 대기 고리(pendingLoop): auto 메시지는 typed가 아니고 typingQuiet 동안 조용하고 세션이 쉬는 중일 때 하나씩 넣는다.
//     typed가 남아 있으면(치다가 자리를 뜸) 넣지 않는다. 사용자가 직접 '보내기'를 누르거나 입력창을 비우면 들어간다.
//   - 붙여넣기와 Enter 사이(80ms)에 사람 키가 끼어들지 않게, 전달하는 동안 inMu로 사람 입력을 잠깐 기다리게 한다(버리지 않는다).

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"regexp"
	"time"
	"unicode/utf8"
)

const typingQuiet = 5 * time.Second

var errStaged = fmt.Errorf("%w. 터미널의 입력을 확인해 주세요", errWaiting)

// errPasteWrite: errStaged와 같지만 붙여넣기(첫 쓰기)부터 실패해 글이 입력 줄에 들어갔는지 모를 때(감사 검토 ④).
// errors.Is(err, errStaged)도 참이라 기존 처리(대기로 두기)는 그대로고, 글이 들어간 것을 전제로 한 일만 이것으로 가른다.
var errPasteWrite error = pasteWriteErr{}

type pasteWriteErr struct{}

func (pasteWriteErr) Error() string        { return errStaged.Error() }
func (pasteWriteErr) Is(target error) bool { return target == errStaged || target == errWaiting }

var errTyping = errors.New("이 세션의 터미널 입력 줄에 치던 글이 있어 지금은 보낼 수 없습니다. 터미널에서 그 글을 보내거나 지운 뒤 다시 누르세요")

// 사람이 친 것이 아닌 터미널 보고. 웹 xterm.js는 이런 자동 응답을 사람 키와 같은 길("in")로 보낸다(12/5 S29).
//   - 포커스 들어옴·나감(ESC[I·ESC[O), SGR·옛 마우스 보고
//   - 장치 속성 답(ESC[?…c, ESC[>…c, ESC[=…c), 커서 위치 답(ESC[행;열R), 모드 보고(ESC[?…$y), 키보드 모드 답(ESC[?…u)
//   - OSC 답(ESC]10;rgb:… BEL 또는 ESC\ 로 끝남: 색 질문 등), DCS 답(ESC P … ESC\)
var termReports = regexp.MustCompile(`\x1b\[[IO]|\x1b\[<\d+;\d+;\d+[Mm]|\x1b\[M[\s\S]{3}` +
	`|\x1b\[[?>=][\d;]*c|\x1b\[\d+;\d+R|\x1b\[\??[\d;]*\$y|\x1b\[\?\d*u` +
	`|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1bP[\s\S]*?\x1b\\`)

// 키 조각 하나: CSI(ESC[ … 끝 글자), SS3(ESC O x), 괄호 붙여넣기, Alt+키(ESC x), 단독 ESC, 글자 하나.
var keyToken = regexp.MustCompile(`\x1b\[200~[\s\S]*?(?:\x1b\[201~|$)|\x1b\[[0-9;?]*[ -/]*[@-~]|\x1bO.|\x1b[\s\S]|\x1b|[\s\S]`)

// typedAfter: 사람 입력 조각 p 뒤에 입력 줄에 글이 남았는지. 키를 하나씩 읽고 마지막으로 정해진 값을 쓴다.
// ok=false면 바꾸지 않는다(자동 응답만 왔거나, 입력 줄을 바꾸지 않는 키만 왔을 때). kind는 마지막 키 종류(로그용, 내용 없음).
// menu: 세션이 권한·질문 창(waiting)이라 숫자 한 글자가 메뉴 고르기일 때.
//
//	true(글이 남음): 글자, 붙여넣기, ↑(Claude가 이전 글을 불러옴), Shift+Enter·\+Enter(줄바꿈), Tab·Backspace 등 그 밖 키(판단이 틀릴 수 있으면 남은 쪽)
//	false(비었음): Enter, Ctrl-C, Ctrl-U
//	바꾸지 않음: 자동 응답, 단독 Esc(멈추기), Shift+Tab(ESC[Z 모드 바꾸기), ↓←→, 메뉴의 숫자 한 글자
func typedAfter(p []byte, menu bool) (typed, ok bool, kind string) {
	n, ok, kind := lineAfter(p, menu, 0)
	return n != 0, ok, kind
}

// lineAfter: 입력 줄 글자 수를 대강 센다(1.1.5, 내용은 적지 않고 수만). prev는 앞의 값, -1은 「모름(남았을 수 있음)」.
//
//	+: 글자, 붙여넣기(글자 수), Shift+Enter·\+Enter(줄바꿈)
//	−1: Backspace(0 아래로 내려가지 않음)
//	0: Enter, Ctrl-C, Ctrl-U
//	모름(-1): ↑(지난 글 불러오기), Ctrl-W·Option-Backspace(단어 지우기), 그 밖 모르는 제어 키. 모름은 마지막 사람 키에서 typingStale 뒤 풀린다(typingNow)
//	바꾸지 않음: 자동 응답, 단독 Esc, Tab, Shift+Tab, ↓←→, Delete 등 CSI, 메뉴의 숫자 한 글자
func lineAfter(p []byte, menu bool, prev int) (n int, ok bool, kind string) {
	n = prev
	r := termReports.ReplaceAll(p, nil)
	if len(r) == 0 {
		return n, false, "응답"
	}
	if menu && len(r) == 1 && r[0] >= '1' && r[0] <= '9' {
		return n, false, "메뉴 숫자"
	}
	add := func(k int) {
		if n >= 0 {
			n += k
		}
	}
	last := byte(0)
	for _, tk := range keyToken.FindAll(r, -1) {
		set, k := true, "글자"
		switch {
		case bytes.HasPrefix(tk, []byte("\x1b[200~")):
			k = "붙여넣기"
			add(max(1, utf8.RuneCount(bytes.TrimSuffix(tk[6:], []byte("\x1b[201~")))))
		case bytes.Equal(tk, []byte("\x1b")):
			set, k = false, "Esc"
		case bytes.Equal(tk, []byte("\x1b\r")):
			k = "Shift+Enter"
			add(1)
		case bytes.Equal(tk, []byte("\x1b\x7f")):
			k, n = "단어 지우기", -1
		case bytes.HasPrefix(tk, []byte("\x1b[")) || bytes.HasPrefix(tk, []byte("\x1bO")):
			set, k = false, "방향·모드"
			if tk[len(tk)-1] == 'A' {
				set, k = true, "↑"
				if n == 0 {
					n = -1
				}
			}
		case tk[0] == 0x1b:
			set, k = false, "Alt"
		case tk[0] == '\r':
			k = "Enter"
			if last == '\\' {
				add(1) // \ + Enter는 줄바꿈
			} else {
				n = 0
			}
		case tk[0] == 0x03 || tk[0] == 0x15:
			k, n = "Ctrl", 0
		case tk[0] == 0x7f || tk[0] == 0x08:
			k = "Backspace"
			if n > 0 {
				n--
			}
		case tk[0] == 0x17:
			k, n = "단어 지우기", -1
		case tk[0] == '\t':
			set, k = false, "Tab"
		case tk[0] < 0x20:
			set, k = false, "Ctrl"
		default:
			add(1)
		}
		if set {
			ok = true
		}
		kind = k
		last = tk[len(tk)-1]
	}
	return n, ok, kind
}

// humanWrite: 사람이 친 키를 세션에 넣고 입력 상태를 적는다.
func (s *Session) humanWrite(p []byte) error {
	s.inMu.Lock()
	defer s.inMu.Unlock()
	s.mu.Lock()
	if s.shelving {
		s.mu.Unlock()
		return errWaiting
	}
	menu := s.State == "waiting"
	prev := s.lineN
	if !s.typingNowLocked(time.Now()) { // 만료로 풀린 「치는 중」은 빈 줄에서 다시 센다(모름이 남아 계속 막히지 않게)
		prev = 0
	}
	n, ok, kind := lineAfter(p, menu, prev)
	// 터미널의 자동 응답과 작업 중단·선택 창 응답은 계속 받는다.
	if s.handoffPending && !menu && kind != "응답" && !(len(p) == 1 && (p[0] == 3 || p[0] == 27)) {
		s.mu.Unlock()
		return errHandoff
	}
	s.humanKind = kind
	if kind != "응답" { // 터미널이 저절로 보낸 응답(포커스·커서 보고)은 사람 키가 아니다
		s.humanAny = time.Now()
		if !menu && kind == "Enter" && n == 0 && (prev != 0 || len(p) > 1) {
			s.beginLimitTurnLocked()
			s.clearStoppedLocked()
		}
		if s.requestLife.Request {
			s.requestLife.Human = true
			if !menu && kind == "Enter" && n == 0 && (prev != 0 || len(p) > 1) {
				s.requestLife.InputPending = true
			}
		}
	}
	if ok {
		s.humanAt, s.lineN, s.typed = time.Now(), n, n != 0
		if !menu && n == 0 {
			s.stagedInput = false
		}
	}
	s.mu.Unlock()
	return s.write(p)
}

// holdNote: 치던 글 때문에 막을 때 로그에 붙이는 말(마지막 사람 키 종류와 지난 시간, 내용 없음).
func (s *Session) holdNote(now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ago := "기록 없음"
	if !s.humanAt.IsZero() {
		ago = now.Sub(s.humanAt).Round(time.Second).String() + " 전"
	}
	k := s.humanKind
	if k == "" {
		k = "없음"
	}
	return fmt.Sprintf("마지막 사람 키 %s, 글이 남았다고 본 때 %s, 남음=%v", k, ago, s.typed)
}

// humanSubmitted: API 입력처럼 글 전체 + Enter를 한 번에 넣었다(입력창이 비었다). inMu를 잡은 채 부른다.
func (s *Session) humanSubmitted() {
	s.mu.Lock()
	s.beginLimitTurnLocked()
	s.clearStoppedLocked()
	if s.requestLife.Request {
		s.requestLife.Human, s.requestLife.InputPending = true, true
	}
	s.humanAt, s.typed, s.lineN, s.stagedInput = time.Now(), false, 0, false
	s.mu.Unlock()
}

// typingHold: 지금 메시지를 넣으면 안 되나. auto면 최근 사람 키도 본다.
func (s *Session) typingHold(auto bool, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.typingNowLocked(now) || (auto && now.Sub(s.humanAt) < typingQuiet)
}

type pasteState struct {
	context    bool
	resume     *Checkpoint
	fromParent bool
	need       []string    // 넣기 직전까지 Pending에 남아 있어야 하는 메시지(버려졌으면 errGone, nowake.go)
	gone       func() bool // need 중 메시지함에서 이미 끝난(만료·버림) 것이 있나. 세션 잠금 밖에서 부른다(메시지함 잠금 순서)
	state      string
	at         time.Time
}

func (s *Session) pasteState(auto bool) (pasteState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pasteAllowedLocked(auto) {
		return pasteState{}, errWaiting
	}
	return pasteState{state: s.State, at: s.StateAt}, nil
}

func (s *Session) pasteAllowedLocked(auto bool) bool {
	return !s.Exited && !s.Ended && !s.handoffPending && !s.initPending && s.State != "waiting" && s.Wait == nil && !s.approvalHiddenLocked() &&
		s.decideHold.Load() == nil && (!auto || (s.gateAutoOK() && (s.State == "idle" || s.State == "working")))
}

// 예약 검증 뒤 새 차례·질문·대기 입력이 생기면 붙여넣기와 Enter를 모두 막는다.
func (s *Session) resumeCurrentLocked(c *Checkpoint) bool {
	return c == nil || (s.Check == c && s.State == "idle" && !s.shelving && s.Ask == nil &&
		s.perm == nil && s.noLivePendingLocked() && s.Subagents.live(time.Now()) == 0)
}

// pasteAndSubmit는 inMu를 잡은 채 호출한다. 제출을 보류한 입력은 사람이 확인할 때까지 그대로 둔다.
func (s *Session) pasteAndSubmit(body string, before pasteState, auto bool) error {
	if len(before.need) > 0 {
		s.mu.Lock()
		ok := s.hasAllPendingLocked(before.need)
		s.mu.Unlock()
		if !ok || before.gone != nil && before.gone() {
			return errGone
		}
	}
	// 첫 쓰기 직전에 늘 다시 본다(감사 검토 ①): pasteState 뒤에 권한 창(waiting)·새 차례가 생겼으면 본문도 넣지 않는다.
	// 이어 하기·인계(resume·context)는 전처럼 쓰는 동안 잠금을 쥔다. 보통 전달은 긴 본문을 쓰는 동안 출력 읽기를 막지 않게 검사 직후 놓는다.
	guarded := before.resume != nil || before.context
	s.mu.Lock()
	if !s.pasteAllowedLocked(auto) || !s.resumeCurrentLocked(before.resume) || (before.context && !s.canContinueLocked()) || s.State != before.state || !s.StateAt.Equal(before.at) {
		s.mu.Unlock()
		return errWaiting
	}
	if !guarded {
		s.mu.Unlock()
	}
	err := s.write([]byte("\x1b[200~" + body + "\x1b[201~"))
	if guarded {
		s.mu.Unlock()
	}
	pasted := err == nil
	if err == nil {
		time.Sleep(80 * time.Millisecond)
		err = s.submitIfCurrent([]byte("\r"), before, auto)
	}
	if err != nil && !errors.Is(err, errDecidePending) {
		s.mu.Lock()
		s.stagedInput, s.lineN = true, -1
		s.mu.Unlock()
		if errors.Is(err, errGone) { // 붙여 넣은 뒤 Enter 직전에 버려짐: 상태를 되살리지 않고 멈춘다(입력창 글은 사람이 본다)
			return errGone
		}
		if !pasted {
			return errPasteWrite
		}
		return errStaged
	}
	return err
}

func (s *Session) submitIfCurrent(keys []byte, before pasteState, auto bool) error {
	if before.gone != nil && before.gone() { // Enter 직전: 메시지함에서 그사이 만료·버림됐으면 넣지 않는다(7667 ③)
		return errGone
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pasteAllowedLocked(auto) || !s.resumeCurrentLocked(before.resume) || (before.context && !s.canContinueLocked()) || s.State != before.state || !s.StateAt.Equal(before.at) {
		return errWaiting
	}
	if !s.hasAllPendingLocked(before.need) { // Enter 직전: 그사이 버려졌으면 넣지 않는다
		return errGone
	}
	err := s.write(keys)
	if errors.Is(err, errDecidePending) {
		return errWaiting
	}
	if err == nil && bytes.Equal(keys, []byte("\r")) {
		s.beginLimitTurnLocked()
		s.clearStoppedLocked()
		if before.context {
			s.contextRequested = true
			if s.handoff.AutoContext {
				s.handoff.AutoTried = true
			}
			s.State, s.StateAt, s.turnEnded = "working", time.Now(), false
			s.humanAt = time.Now()
		}
		if before.resume != nil || before.context {
			s.deliveredAt = time.Now()
			// 훅을 신뢰하기 전에는 notify만 오므로 재개 시점에 같은 잠금에서 차례를 연다.
			if s.Agent == "codex" {
				s.State, s.StateAt, s.turnEnded = "working", s.deliveredAt, false
				s.requestLife.Unfinished = s.requestLife.Request
			}
		}
		if s.requestLife.Request {
			s.requestLife.InputPending = true
		}
		if before.fromParent {
			s.askBack = askMarked
			if s.requestLife.Request {
				s.requestLife.Followup = askMarked
			}
		}
	}
	return err
}

// setPendingAuto: 이미 등록된 메시지의 자동 전달 여부와 대기 사유를 바꾼다.
func (s *Session) setPendingAuto(id, reason string, auto bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.Pending {
		if s.Pending[i].ID == id {
			s.Pending[i].Auto, s.Pending[i].Reason = auto, reason
		}
	}
}

// pendingLoop: 치는 중·권한 창 때문에 대기로 남은 자동 전달 메시지를 조건이 맞을 때 넣는다.
func (s *Server) pendingLoop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for now := range t.C {
		s.flushPending(now)
	}
}

func (s *Server) flushPending(now time.Time) {
	s.mu.Lock()
	var list []*Session
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	for _, sess := range list {
		sess.mu.Lock()
		var msg *PendingMsg
		quiet := false
		for i := range sess.Pending {
			if sess.Pending[i].Quiet { // 깨우지 않음: 쉬는 세션에 혼자 넣지 않는다(nowake.go)
				quiet = quiet || sess.Pending[i].Reason != quietStaged
				continue
			}
			if sess.Pending[i].Human && !sess.Pending[i].Auto {
				break
			}
			if sess.Pending[i].Auto {
				m := sess.Pending[i]
				msg = &m
				break
			}
		}
		// 앞서 넣은 메시지를 세션이 받아 다시 쉬는 중이 될 때까지(또는 30초) 다음 것을 넣지 않는다
		busy := !sess.deliveredAt.IsZero() && !sess.StateAt.After(sess.deliveredAt) && now.Sub(sess.deliveredAt) < 30*time.Second
		sess.mu.Unlock()
		if sn0 := sess.snapshot(); (sn0.Exited || sn0.Ended) && sess.dropHuman() {
			continue
		}
		if msg == nil && quiet && !busy {
			s.flushQuiet(sess, now) // 다른 길로 일하기 시작했으면 다음 차례로 넣는다
		}
		if msg == nil || busy {
			continue
		}
		if msg.Human {
			s.flushHuman(sess, *msg)
			continue
		}
		sn := sess.snapshot()
		if sn.Exited || sn.Ended || shellKinds[sn.Agent] || (sn.State != "idle" && !sn.SubOnly) {
			continue
		}
		if !(s.projects.AutoSend(sn.Project) || sn.Kind == easyKind) || !sn.gateAutoOK() || sess.typingHold(true, now) { // 결정 훅 설정과 확인 상태를 보고 자동 전달(decide.go). 이지 비서는 결과를 늘 받는다(easy.go)
			continue // 자동 전달을 껐으면 사람 확인으로 남는다
		}
		if err := s.deliverNow(sess, *msg, true); err == nil {
			to, _ := ticketOf(&sn)
			s.audit.log("server", "send-auto-later", sess.ID, msg.Text)
			log.Printf("대기했던 메시지 자동 전달 %s → %s", msg.From, to)
		}
	}
}

// queueHuman: 사람 입력(/input)을 줄에 둘지. 권한·질문 창(waiting)이 떠 있거나 앞서 줄 선 사람 입력이 있으면(순서 지키기) 줄에 둔다.
func (s *Session) queueHuman(text string, clear bool) (bool, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handoffPending {
		return false, "", errHandoff
	}
	if s.shelving {
		return false, "", errors.New("이미 정리 중인 세션입니다")
	}
	ahead := false
	for i := range s.Pending {
		if s.Pending[i].Human {
			ahead = true
		}
	}
	if s.Agent == sshAgentKind || (s.State != "waiting" && !s.approvalHiddenLocked() && !ahead) { // 원격 SSH 세션: 원격 출력이 만든 기다림으로 입력을 묶지 않는다(1.3.0 ①, ⑥ 감사)
		return false, "", nil
	}
	if normal, _ := s.pendingCountsLocked(); normal >= pendingMax {
		return false, "", errors.New("이 세션에 기다리는 입력이 너무 많습니다. 창에 먼저 답해 주세요")
	}
	if s.requestLife.Request {
		s.requestLife.Human = true
	}
	m := PendingMsg{ID: randHex(4), From: "사람", Text: text, At: time.Now(), Auto: true, Reason: "waiting", Human: true, Clear: clear}
	s.Pending = append(s.Pending, m)
	return true, m.ID, nil
}

// flushHuman: 줄 선 사람 입력을 창이 풀린 뒤(idle·working) 넣는다. 표식 없이 사람이 보낸 그대로(/input과 같게).
func (s *Server) flushHuman(sess *Session, msg PendingMsg) {
	sn := sess.snapshot()
	// 창이 풀린 직후 바로 다음 창이 뜨는 경우(연달아 묻기)가 있어 풀린 뒤 humanSettle만큼 그대로인지 본다
	if sn.Exited || sn.Ended || sn.State == "waiting" || time.Since(sn.StateAt) < humanSettle {
		return
	}
	sess.mu.Lock()
	initPending := sess.initPending
	sess.mu.Unlock()
	if initPending {
		return
	}
	sess.inMu.Lock()
	defer sess.inMu.Unlock()
	if sess.typingHold(false, time.Now()) { // 사람이 터미널 입력 줄에 치던 글이 있으면 섞지 않는다
		return
	}
	if sn2 := sess.snapshot(); sn2.State == "waiting" || !sn2.StateAt.Equal(sn.StateAt) { // 잠금을 잡는 사이 상태가 바뀌었다(새 창 등): 다음 차례에 다시 본다
		return
	}
	stamp, err := sess.pasteState(false)
	if err != nil || (stamp.state != "idle" && stamp.state != "working") {
		return
	}
	stamp.need = []string{msg.ID} // 고른 뒤 사람이 버렸으면 /clear·붙여넣기·Enter 모두 하지 않는다(R-13 3차 감사 ②)
	sess.mu.Lock()
	still := sess.hasAllPendingLocked(stamp.need)
	sess.mu.Unlock()
	if !still {
		return
	}
	if msg.Clear && sess.Agent == "claude" {
		if err := sess.submitIfCurrent([]byte("/clear\r"), stamp, false); err != nil {
			return
		}
		time.Sleep(600 * time.Millisecond)
		stamp, err = sess.pasteState(false)
		if err != nil || (stamp.state != "idle" && stamp.state != "working") {
			return
		}
		stamp.need = []string{msg.ID}
	}
	sess.humanSubmitted()
	if err := sess.pasteAndSubmit(cleanPaste(msg.Text), stamp, false); err != nil {
		if errors.Is(err, errStaged) {
			sess.setPendingAuto(msg.ID, "waiting", false)
		}
		return
	}
	sess.mu.Lock()
	sess.deliveredAt = time.Now()
	for i := range sess.Pending {
		if sess.Pending[i].ID == msg.ID {
			sess.Pending = append(sess.Pending[:i], sess.Pending[i+1:]...)
			break
		}
	}
	sess.mu.Unlock()
	if sess.Agent == "codex" {
		sess.setState("working")
	}
	s.audit.log("server", "input-queued-sent", sess.ID, msg.Text)
	log.Printf("줄 선 입력을 넣음 %s", sess.ID)
}

// humanSettle: 창이 풀린 뒤 이만큼 상태가 그대로여야 줄 선 사람 입력을 넣는다(연달아 묻는 창에 Enter가 들어가지 않게)
var humanSettle = 1500 * time.Millisecond

// dropHuman: 끝난 세션의 줄 선 사람 입력을 버리고, 버렸다는 줄을 세션 출력 끝에 남긴다. 버린 것이 있으면 true.
func (s *Session) dropHuman() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	keep, n := s.Pending[:0], 0
	for _, m := range s.Pending {
		if m.Human {
			n++
			continue
		}
		keep = append(keep, m)
	}
	s.Pending = keep
	if n == 0 {
		return false
	}
	s.buf = append(s.buf, []byte(fmt.Sprintf("\r\n[Railpunch] 세션이 끝나 줄에 있던 입력 %d개를 보내지 않고 버렸습니다.\r\n", n))...)
	s.wakeLocked()
	log.Printf("끝난 세션 %s: 줄 선 입력 %d개 버림", s.ID, n)
	return true
}

// typingStale: 마지막 사람 키에서 이만큼 지나면 「치던 글」을 풀어 준다(1.1.5). 셀 수 없는 키(전체 화면 프로그램의 q,
// 단어 지우기, ↑)로 영원히 막히지 않게. 셸은 top·less·vim 키를 늘 잘못 세므로 더 짧게.
var (
	typingStale      = 2 * time.Minute // dispatchHumanQuiet와 같은 값
	typingStaleShell = 60 * time.Second
)

// typingNow: 지금 입력 줄에 사람 글이 남았다고 보나(세션 목록 Typing과 보내기 막기가 같이 쓴다).
func (s *Session) typingNow(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.typingNowLocked(now)
}

func (s *Session) typingNowLocked(now time.Time) bool {
	if s.stagedInput {
		return true
	}
	if !s.typed {
		return false
	}
	stale := typingStale
	if shellKinds[s.Agent] {
		stale = typingStaleShell
	}
	return now.Sub(s.humanAt) < stale
}
