package main

// 첫 지시문을 실행 인자로 넘기지 않는다(12/7 S48b). 지시문이 claude·codex·holder 명령줄(ps)에 보이면
// 다른 세션의 `pkill -f <낱말>`에 함께 죽는다. 그래서:
//   - 대화형 claude·codex: 지시문 없이 띄우고, 화면이 준비되면 서버가 글자로 넣는다(feedPrompt).
//     괄호 붙여넣기(ESC[200~)로 넣으면 Claude가 <pasted_content>로 감싸 대화 기록 첫 메시지가 원문과 달라진다.
//     글자로 넣고 줄바꿈은 LF(Ctrl+J, 입력 칸 안 줄바꿈), 마지막에 CR(Enter)로 보낸다. 12/7 실제 claude·codex에
//     10KB·한글·코드 블록 지시문으로 시험해 대화 기록 첫 사용자 메시지가 원문과 같음을 확인했다.
//   - 준비: 시작 2초 뒤, 마지막 출력에서 1.2초 조용하고, 마지막 화면 묶음(burst)에 확인 화면 낱말(믿기·훅 검토·허락 등)이
//     없을 때. 믿기 창에는 절대 글자를 넣지 않는다(사람이 답한 뒤 화면이 다시 그려지면 넣는다).
//     Claude는 사람이 먼저 보낸 요청으로 일하는 중이면 끝날 때까지 기다린다. 치는 중이면(typingHold) 기다리고 덮어쓰지 않는다.
//   - Codex는 확인 화면 낱말이 없다는 것만으로는 준비로 보지 않는다(12/12 검토). 업데이트 안내(「1. Update now」 선택 창)가
//     입력 칸 위에 뜬 채 글자와 Enter를 넣어 서버가 사람 대신 「Update now」를 고른 일이 있었다(brew upgrade가 돌고 Codex가 끝남).
//     그래서 빈 입력 칸 표지(codexInputRe)가 나온 뒤로 선택 창 표지(codexBlockRe)가 다시 나오지 않았을 때만 준비로 본다.
//     선택 창이 떠 있으면 넣지 않고, 곧바로 한 번 「확인 필요」로 알려 사람에게 넘긴다. 표지는 출력 전체에서 순서로 잡는다(codexMarks).
//   - 2분 안에 못 넣으면 한 번 알리고 계속 기다린다(세션이 끝나거나 1시간까지). 서버를 다시 켜도 InitPending으로 이어 넣는다.
//   - 대화형이 아닌 codex exec(계획 비교): ~/.hatch/prompts(0700)에 0600 파일로 쓰고, 셸이 그 파일을 열자마자 지운 뒤
//     표준 입력으로 넘긴다(runInShellStdin). 명령줄에는 파일 경로만 보인다.

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

// 첫 지시문 고리의 시작 대기·고리 간격(기본 2초·0.3초). atomic인 까닭: 시험이 줄이는데, 앞 시험이 남긴 고리(feedPrompt)가 읽는다(-race 보고, 12/12).
var feedStartWaitNs, feedTickNs atomic.Int64

func init() {
	feedStartWaitNs.Store(int64(2 * time.Second))
	feedTickNs.Store(int64(300 * time.Millisecond))
}

func feedStartWait() time.Duration { return time.Duration(feedStartWaitNs.Load()) }
func feedTick() time.Duration      { return time.Duration(feedTickNs.Load()) }

const confirmWords = `need\s*review|new\s+or\s+changed|approve|\ballow\b|would\s+you\s+like|do\s+you\s+want|\b(?:sign|log)\s*in\b|press\s+enter`

var (
	feedQuiet     = 1200 * time.Millisecond
	feedWarnAfter = 2 * time.Minute
	feedGiveUp    = time.Hour
	burstGap      = time.Second // 이만큼 쉬었다 나온 출력은 새 화면 묶음
	// 확인 화면 낱말: 이게 마지막 화면 묶음에 있으면 글자를 넣지 않는다
	claudeStartupRe = regexp.MustCompile(`(?i)quick\s+safety\s+check|trust\s+this\s+folder|security\s+notes:|press\s+enter\s+to\s+continue|enter\s+to\s+confirm`)
	claudeReadyRe   = regexp.MustCompile(`(?i)❯\s*T\s*ry\s+"|\?\s*for\s+shortcuts|(?:manual|auto|plan)\s+mode\s+on|shift\s*\+\s*tab\s+to\s+cycle|←\s*for\s+agents`)
	confirmRe       = regexp.MustCompile(`(?i)trust|` + confirmWords)
	// Codex 빈 입력 칸 표지(0.177 자리 글자, 입력 칸이 비었을 때만 그려진다). 이게 보여야만 준비로 본다
	codexInputRe = regexp.MustCompile(`Ask\s+Codex\s+to\s+do\s+anything`)
	// codexBlockRe는 선택 창 바닥글과 첫 번호 줄, 업데이트·신뢰 확인 등 명확한 표지다. 입력 중에도 항상 막는다.
	// Codex가 직접 내는 상태 신호 OSC 7501 state=blocked(예: kind=question:id=startup/update)도 선택 창으로 본다. state=clear는 풀림 신호지만
	// 입력 칸이 다시 그려져 표지가 나올 때까지 기다린다(감사 검토 권고).
	// Codex는 바뀐 칸만 다시 그려 「enter to continue」가 「enter continue」로, 「Update」가 「Updat」로 끊겨 올 수 있어 사이 낱말은 빼도 맞게 둔다(12/12 실제 화면)
	codexBlockRe = regexp.MustCompile(`(?i)\x1b\]7501;state=blocked|enter(\s+to)?\s+(continue|confirm|select|choose|submit)|esc(\s+to)?\s+(skip|cancel|go\s+back|dismiss|close|exit)|press\s+a\s+number|updat\w*\s+(available|now)|›\s*1\.|\buntrusted\s|do\s+you\s+trust|trust\s+(this|the)\s+(directory|folder|project)|allow\s+access\b|would\s+you\s+like\s+to\s+run\b`)
	// 일반 확인 낱말은 입력한 문맥까지 비교한다. 교차 검토 태그의 untrusted 안쪽 trust는 제외한다.
	codexConfirmRe = regexp.MustCompile(`(?i)\btrust|` + confirmWords)
)

// LF·개행과 CSI 이외의 행 이동도 출력 순서대로 처리한다.
// OSC 7501 등 다른 이스케이프 신호는 원래 바이트를 남겨 조각 경계에서도 감지한다.
var codexDrawRe = regexp.MustCompile(csiRe.String() + `|[\r\n\v\f]|\x1b[78DEM]|\x1b`)

const codexMarkTail = 96 // 조각 경계에 걸친 표지를 잡으려고 앞 조각 끝을 이만큼 붙여 찾는다

const burstMax = 4096

// noteBurst: 새 출력 조각을 화면 묶음에 더한다(s.mu를 잡은 채, pump에서). 쉬었다 나오면 새 묶음.
func (s *Session) noteBurst(chunk []byte, now time.Time) {
	if !s.burstAt.IsZero() && now.Sub(s.burstAt) > burstGap {
		s.burst = s.burst[:0]
	}
	s.burstAt = now
	s.burst = append(s.burst, csiRe.ReplaceAll(chunk, []byte(" "))...)
	if len(s.burst) > burstMax {
		s.burst = append([]byte(nil), s.burst[len(s.burst)-burstMax:]...)
	}
	if s.Agent == "claude" && s.deliveredAt.IsZero() && (s.initPending || s.claudeStartupBlocked) {
		if claudeStartupRe.Match(s.burst) {
			s.claudeStartupBlocked = true
		}
		if s.claudeStartupBlocked {
			// 한 묶음에 이전 확인 창과 새 입력 칸이 함께 올 수 있다. 마지막 확인 문구 뒤만 본다.
			tail := s.burst
			if hits := claudeStartupRe.FindAllIndex(tail, -1); len(hits) > 0 {
				tail = tail[hits[len(hits)-1][1]:]
			}
			if claudeReadyRe.Match(tail) && !confirmRe.Match(tail) {
				s.claudeStartupBlocked = false
				s.burst = tail
			}
		}
	}
	if s.Agent == "codex" {
		s.codexMarks(chunk)
	}
}

// codexMarks: 출력 전체에서 Codex 입력 칸 표지와 선택 창 표지가 마지막으로 나온 자리(누적 바이트)를 적는다(s.mu를 잡은 채).
// 앞 조각 끝(codexMarkTail)을 붙여 다시 찾으므로 같은 표지는 같은 자리로 잡혀 두 번 세지 않는다.
func (s *Session) codexMarks(chunk []byte) {
	var c []byte
	if s.codexTyping == "" {
		c = csiRe.ReplaceAll(chunk, []byte(" "))
	} else {
		c = codexDrawRe.ReplaceAllFunc(chunk, s.codexCursorSpace)
	}
	win := append(append([]byte(nil), s.markTail...), c...)
	base := s.markPos - int64(len(s.markTail))
	last := func(re *regexp.Regexp) int64 {
		// 앞 조각만 다시 읽으면 잘린 첫 글자가 단어 경계로 바뀔 수 있다.
		if m := re.FindAllIndex(win, -1); len(m) > 0 && m[len(m)-1][1] > len(s.markTail) {
			return base + int64(m[len(m)-1][1])
		}
		return 0
	}
	// 입력 중에 다시 그린 본문의 자리 글자가 이미 뜬 선택 창을 해제하지 못하게 한다.
	if s.codexTyping == "" {
		s.inputPos = max(s.inputPos, last(codexInputRe))
	}
	s.blockPos = max(s.blockPos, last(codexBlockRe))
	// 창의 번호·상태·선택 방법은 항상 차단한다. 일반 낱말은 한 조각에
	// 실제 확인 창과 입력 칸이 함께 그려져도 각각 판정한다.
	for _, m := range codexConfirmRe.FindAllIndex(win, -1) {
		if m[1] > len(s.markTail) && !s.codexWordEcho(win[:m[0]], win[m[0]:m[1]]) {
			s.blockPos = max(s.blockPos, base+int64(m[1]))
		}
	}
	s.markPos += int64(len(c))
	if len(win) > codexMarkTail {
		win = win[len(win)-codexMarkTail:]
	}
	s.markTail = win
}

// 같은 행의 가로 이동만 입력 문맥을 잇는다. 행을 모르거나 화면이 바뀌면
// 줄바꿈으로 구분한다. 두 경우 모두 한 바이트라 표지의 누적 위치는 같다.
func (s *Session) codexCursorSpace(seq []byte) []byte {
	if len(seq) < 3 {
		s.codexRow = 0
		if len(seq) == 1 && seq[0] == 0x1b {
			return seq
		}
		return []byte("\n")
	}
	switch seq[len(seq)-1] {
	case 'H', 'f': // CUP, HVP
		first, _, _ := strings.Cut(string(seq[2:len(seq)-1]), ";")
		row, err := strconv.Atoi(first)
		if err == nil && row > 0 {
			old := s.codexRow
			s.codexRow = row
			if old == row {
				return []byte(" ")
			}
			return []byte("\n")
		}
	case 'm', 'C', 'D', 'G', '`': // 글자 속성 또는 가로 이동
		return []byte(" ")
	}
	s.codexRow = 0
	return []byte("\n")
}

// Codex가 커서 이동으로 대체한 공백을 제외하고 대소문자와 문장 부호를 보존한다.
func compactDraw(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// 확인 낱말만 같아서는 부족하다. 입력 중에만, 같은 줄의 바로 앞 문맥까지
// 방금 보낸 글에 그대로 있을 때만 입력 칸을 다시 그린 것으로 본다.
func (s *Session) codexWordEcho(before, word []byte) bool {
	if s.codexTyping == "" || strings.ContainsAny(string(word), "\r\n") {
		return false
	}
	context := string(before[max(0, len(before)-codexMarkTail):])
	if i := strings.LastIndexAny(context, "\r\n"); i >= 0 {
		context = context[i+1:]
	}
	prefix := []rune(compactDraw(context))
	if len(prefix) < 5 {
		return false
	}
	// 앞의 다섯 글자 이상이 일치해야 한다. 화면 이전 줄이 붙는 경우도 있어
	// 더 긴 문맥이 입력의 맨 앞에 걸리면 그 시작까지 대조한다.
	key := compactDraw(string(word))
	tail := string(prefix[max(0, len(prefix)-12):])
	if strings.Contains(s.codexTyping, tail+key) {
		return true
	}
	if i := strings.Index(s.codexTyping, key); i > 0 {
		start := s.codexTyping[:i]
		return len([]rune(start)) >= 5 && strings.HasSuffix(tail, start)
	}
	return false
}

// codexBlocked: Codex 화면에 입력 칸 대신 선택 창이 떠 있나(마지막 표지가 선택 창, s.mu를 잡은 채)
func (s *Session) codexBlocked() bool { return s.blockPos > s.inputPos }

// cleanInitPrompt: 입력 칸에 글자로 넣을 모양. 줄바꿈은 LF 하나로, 탭은 공백 넷(Claude에서 탭은 자동 완성), 그 밖의 제어 문자는 뺀다.
//   - 첫 글자가 「!」「#」「?」「/」면 앞에 공백 한 칸: 입력 칸 첫 글자로 치면 셸 모드(!)·메모(#)·단축키 도움말(?)·
//     슬래시 명령(/clear·/logout·MCP 명령)으로 바뀐다. 특히 「!」는 지시문이 곧바로 명령으로 실행된다(12/7 기획 감사).
//     「/」는 예전 실행 인자 방식에서는 명령으로 읽혔지만 막는 쪽으로 정했다(R-09).
//   - 마지막 낱말이 「@…」(파일 고르기 자동 완성)면 끝에 공백 한 칸: 자동 완성 창이 열린 채 Enter가 고르기로 먹히지 않게.
func cleanInitPrompt(p string) string {
	p = strings.ReplaceAll(p, "\r\n", "\n")
	p = strings.ReplaceAll(p, "\r", "\n")
	p = strings.ReplaceAll(p, "\t", "    ")
	p = strings.Map(func(r rune) rune {
		if r == '\n' || r >= 0x20 && r != 0x7f && !(r >= 0x80 && r < 0xa0) {
			return r
		}
		return -1
	}, p)
	if p != "" && strings.ContainsRune("!#?/", rune(p[0])) {
		p = " " + p
	}
	if f := strings.Fields(p); len(f) > 0 && strings.HasPrefix(f[len(f)-1], "@") && !strings.HasSuffix(p, " ") {
		p += " "
	}
	return p
}

// promptReady: 지금 첫 지시문을 넣어도 되나.
func (s *Session) promptReady(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Exited || s.term == nil || s.LastOut.IsZero() {
		return false
	}
	if now.Sub(s.CreatedAt) < feedStartWait() || now.Sub(s.LastOut) < feedQuiet {
		return false
	}
	if s.State == "waiting" && (s.Wait == nil || (s.Wait.Kind != "trust" && s.Wait.Kind != "hooks")) {
		return false // 권한 창 등(믿기·훅 검토는 아래 화면 묶음으로 본다)
	}
	if s.approvalHiddenLocked() {
		return false // 아직 내보내지 않은 승인 대기(permShowDelay)
	}
	if s.Agent == "claude" && s.State == "working" {
		return false // 사람이 먼저 보낸 요청으로 일하는 중
	}
	if s.claudeStartupBlocked || confirmRe.Match(s.burst) {
		return false
	}
	if s.Agent == "codex" && (s.inputPos == 0 || s.codexBlocked()) {
		return false // 빈 입력 칸이 보이고 그 뒤로 선택 창이 없을 때만(알려진 표지만 받는다)
	}
	return true
}

// blockedNow: 지금 Codex 선택 창 때문에 못 넣고 있나(출력이 멎은 뒤에만, 알림용)
func (s *Session) blockedNow(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Agent == "codex" && !s.Exited && s.codexBlocked() && now.Sub(s.CreatedAt) >= feedStartWait() && now.Sub(s.LastOut) >= feedQuiet
}

// 첫 지시문을 못 넣고 있을 때의 문구(알림과 확인 필요 칸에 같이 쓴다, 서버 번역 사전 i18n/*.json)
const (
	codexChoiceText = "Codex 화면에 선택 창이 떠 있어 첫 지시문을 넣지 않았습니다. 터미널에서 직접 답해 주세요. 입력 칸이 보이면 이어서 넣습니다"
	codexHeldText   = "첫 지시문을 넣는 중에 Codex 선택 창이 떠 Enter를 보내지 않았습니다. 터미널에서 창에 직접 답한 뒤 입력 칸의 지시문을 확인하고 보내 주세요"
)

// holdForChoice: 첫 지시문을 넣기 전 Codex 선택 창(업데이트·모델·믿기 안내 등)에 막혔으면 「일하는 중」 대신 확인 필요로 둔다(12/13 A13).
// Codex 세션은 만들 때 working으로 잡혀(main.go) 막힌 채로 두면 아이콘·일하는 중 숫자·잠자기 방지가 계속 붙잡힌다.
// working일 때만 바꾼다(훅 다시 믿기 등 화면으로 짐작한 확인 필요는 그대로). 버튼 없이 터미널에서 직접 답한다(manual). 바꿨으면 true.
func (s *Session) holdForChoice(text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Agent != "codex" || s.Exited || s.State != "working" {
		return false
	}
	w := &Wait{Kind: "question", Text: text, Manual: true}
	s.State, s.Wait, s.StateAt, s.holdWait = "waiting", w, time.Now(), w
	return true
}

// releaseChoice: 선택 창이 사라지고 빈 입력 칸이 다시 보이면 holdForChoice가 건 확인 필요를 working으로 되돌린다(곧 첫 지시문을 넣는다).
// 그 사이 훅 등이 상태를 바꿨으면 건드리지 않는다. 되돌렸으면 true.
func (s *Session) releaseChoice() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.holdWait == nil || s.Wait != s.holdWait || s.inputPos == 0 || s.codexBlocked() { // 빈 입력 칸 표지가 선택 창 뒤에 보여야만
		return false
	}
	s.State, s.Wait, s.StateAt, s.holdWait = "working", nil, time.Now(), nil
	s.turnEnded = false
	return true
}

// rememberChoiceHold: 다시 켠 서버가 불러온 세션이 holdForChoice가 건 확인 필요 그대로면 다시 알아본다(holdWait는 저장하지 않는다).
func (s *Session) rememberChoiceHold() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.Wait; s.Agent == "codex" && s.State == "waiting" && w != nil && w.Kind == "question" && w.Manual && w.ReqID == "" && (w.Text == codexChoiceText || w.Text == codexHeldText) {
		s.holdWait = w
	}
}

// choiceHeld: 지금 holdForChoice가 건 확인 필요 그대로인가(잠자기 방지에서 뺀다, awake.go)
func (s *Session) choiceHeld() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holdWait != nil && s.State == "waiting" && s.Wait == s.holdWait
}

// typeInitPrompt: 첫 지시문을 글자로 넣는다(사람 키와 섞이지 않게 inMu). 넣었으면 true.
func (s *Session) typeInitPrompt(text string, now time.Time) (bool, error) {
	s.inMu.Lock()
	defer s.inMu.Unlock()
	if s.typingHold(true, now) {
		return false, nil
	}
	if s.Agent == "codex" {
		defer func() {
			s.mu.Lock()
			s.codexTyping, s.codexRow = "", 0
			s.mu.Unlock()
		}()
	}
	b := []byte(text)
	for i := 0; i < len(b); { // 512바이트씩, 받는 쪽이 읽을 틈을 준다(pty 입력 버퍼가 작다)
		if s.blockedWhileTyping() { // 넣는 도중 Codex 선택 창이 뜨면 나머지 글자(숫자 등)와 Enter를 그 창에 넣지 않는다
			return s.holdEnter(i)
		}
		j := min(i+512, len(b))
		for j < len(b) && j > i+1 && b[j]&0xc0 == 0x80 { // UTF-8 글자 중간에서 자르지 않는다
			j--
		}
		if s.Agent == "codex" {
			// 최근 세 조각만 비교한다. 아직 넣지 않은 본문은 판정에 쓰지 않는다.
			// 늦게 그린 세 조각의 첫 낱말도 화면과 대조할 앞 문맥을 남긴다.
			start := max(0, j-3*512-codexMarkTail)
			for start < j && b[start]&0xc0 == 0x80 {
				start++
			}
			typing := compactDraw(text[start:j])
			s.mu.Lock()
			s.codexTyping = typing
			s.mu.Unlock()
		}
		if err := s.write(b[i:j]); err != nil {
			return false, err
		}
		if i = j; i < len(b) {
			time.Sleep(20 * time.Millisecond)
		}
	}
	// Claude의 첫 화면에서는 긴 붙여넣기 직후 Enter가 줄바꿈으로 소비될 수 있다.
	if s.Agent == "claude" && len(b) > 64 {
		time.Sleep(400 * time.Millisecond)
	} else {
		time.Sleep(150 * time.Millisecond)
	}
	if s.blockedWhileTyping() { // Enter 직전에 다시 본다(감사 검토 권고)
		return s.holdEnter(len(b))
	}
	if err := s.write([]byte("\r")); err != nil {
		return false, err
	}
	s.mu.Lock()
	s.initPending, s.deliveredAt = false, time.Now()
	if s.TaskLife.ContinuedFrom != "" {
		s.handoff.Sent = true
		s.Replied = false // 첫 지시 전 실패로 부모에게 끝남을 보내지 않도록 막아 뒀다
	}
	s.mu.Unlock()
	return true, nil
}

// errEnterHeld: 넣는 도중 Codex 선택 창이 떠 Enter를 보내지 않았다(글자 일부는 이미 들어갔을 수 있어 다시 넣지 않는다).
var errEnterHeld = errors.New("Codex 선택 창이 떠 Enter를 보내지 않음")

// blockedWhileTyping: 글자를 넣는 동안 Codex 화면에 선택 창 표지가 새로 나왔나(pump가 출력을 받으며 blockPos를 올린다)
func (s *Session) blockedWhileTyping() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Agent == "codex" && s.codexBlocked()
}

// holdEnter: 선택 창 때문에 멈춤. 다시 넣으면 글자가 겹치므로 initPending을 풀고, feedPrompt가 사람에게 알린다.
func (s *Session) holdEnter(sent int) (bool, error) {
	s.mu.Lock()
	s.initPending = false
	s.mu.Unlock()
	log.Printf("첫 지시문 넣다 멈춤 %s (Codex 선택 창, %d바이트 넣음, Enter 안 보냄)", s.ID, sent)
	return false, errEnterHeld
}

// startFeed: 이 세션의 첫 지시문을 준비되면 넣는다.
func (s *Server) startFeed(sess *Session) {
	sess.mu.Lock()
	if strings.TrimSpace(sess.Prompt) == "" || (sess.Agent != "claude" && sess.Agent != "codex") {
		sess.mu.Unlock()
		return
	}
	sess.initPending = true
	sess.mu.Unlock()
	go s.feedPrompt(sess)
}

func (s *Server) feedPrompt(sess *Session) {
	defer func() {
		sess.mu.Lock()
		if sess.TaskLife.ContinuedFrom != "" && !sess.handoff.Sent {
			sess.handoff.Failed = true
			sess.initPending = false // 일부만 썼을 수 있어 재시작 뒤 중복 입력하지 않는다
		}
		source := sess.handoff.Source
		sess.mu.Unlock()
		if source != "" {
			if old := s.get(source); old != nil {
				old.mu.Lock()
				recovery := old.handoff.Recovery
				old.mu.Unlock()
				if recovery {
					s.finishHandoff(old)
				}
			}
		}
	}()
	start := time.Now()
	warned := false
	for {
		time.Sleep(feedTick())
		now := time.Now()
		sess.mu.Lock()
		pending, exited, prompt := sess.initPending, sess.Exited, sess.Prompt
		sess.mu.Unlock()
		if !pending || exited {
			return
		}
		if now.Sub(start) > feedGiveUp {
			log.Printf("첫 지시문을 1시간 동안 넣지 못해 그만둠 %s", sess.ID)
			return
		}
		if sess.blockedNow(now) {
			if sess.holdForChoice(codexChoiceText) {
				log.Printf("첫 지시문 전 Codex 선택 창 %s: 확인 필요로 둠", sess.ID)
			}
		} else if sess.releaseChoice() {
			log.Printf("Codex 선택 창 사라짐 %s: 일하는 중으로", sess.ID)
		}
		if sess.promptReady(now) {
			ok, err := sess.typeInitPrompt(cleanInitPrompt(prompt), now)
			if errors.Is(err, errEnterHeld) {
				sess.holdForChoice(codexHeldText) // 사람이 답하고 보내면 Codex 훅이 다시 working으로 바꾼다
				if sess.notify != nil {
					sess.notify("확인 필요", codexHeldText)
				}
				return
			}
			if err != nil {
				log.Printf("첫 지시문 넣기 실패 %s: %v", sess.ID, err)
				return
			}
			if ok {
				log.Printf("첫 지시문 넣음 %s (%d자, 시작 뒤 %.1f초)", sess.ID, len([]rune(prompt)), now.Sub(start).Seconds())
				return
			}
		}
		if !warned && (now.Sub(start) > feedWarnAfter || sess.blockedNow(now)) { // Codex 선택 창은 곧바로 사람에게
			warned = true
			blocked := sess.blockedNow(now)
			log.Printf("첫 지시문 대기 중 %s (확인 화면·치는 중, Codex 선택 창 %v)", sess.ID, blocked)
			if sess.notify != nil {
				if blocked {
					sess.notify("확인 필요", codexChoiceText)
				} else {
					sess.notify("확인 필요", "첫 지시문을 아직 넣지 못했습니다. 터미널에 확인 화면이 떠 있으면 답해 주세요")
				}
			}
		}
	}
}

// writePromptFile: codex exec용 지시문 파일(~/.hatch/prompts, 폴더 0700·파일 0600, 셸이 열자마자 지운다).
func writePromptFile(state, id, prompt string) (string, error) {
	dir := filepath.Join(state, "prompts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(filepath.Join(dir, safeName(id)+"-"+randHex(4)+".txt"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString(prompt)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// prunePromptFiles: 셸이 지우지 못하고 남은 지시문 파일(시작 실패 등)을 지운다(서버 켤 때, 10분 넘은 것).
func prunePromptFiles(state string) {
	dir := filepath.Join(state, "prompts")
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 10*time.Minute {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
