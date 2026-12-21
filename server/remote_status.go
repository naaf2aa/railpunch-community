package main

// 원격 SSH 세션 상태(1.3.0 ①, 설계 문서). 원격 PTY 출력에서 에이전트 상태를 읽어
// 로컬과 같은 State·Wait 칸에 싣고, 잠긴 휴대폰 알림을 보낸다.
//
// 원격 출력은 믿을 수 없는 입력이다.
//   - 받는 것은 정해진 값(enum)과 0~100 정수뿐. 원격이 보낸 글(7501 msg·title, OSC 9 글, 화면 글)은 State·Wait·알림·로그 어디에도 넣지 않는다.
//   - 원격 세션 상태는 표시·알림에만 쓴다. Wait는 늘 Manual(답 단추 없음, /answer 거절), 입력 줄 세우기(queueHuman)에 쓰지 않고,
//     Mac 깨워 두기(awake)는 마지막 원격 신호 뒤 10분만, 짐작 waiting은 Live Activity 수(askSummary)에 넣지 않는다.
//   - 원격 입력으로 들어가는 바이트는 OSC 7501 질의에 대한 고정 답 10바이트뿐(살아 있는 출력에만, 초당 1·분당 10).
//
// 신호(우선순위): ① OSC 7501(명시, 오면 ②~④ 짐작을 끈다) ② OSC 9;4 진행률 ③ OSC 9·777·99 알림(글은 읽지 않음) ④ 화면 모양.

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	rsOSCMax        = 4096             // OSC 하나의 최대 길이(7501 규격과 같음). 넘으면 버린다
	rsTailMax       = 600              // 화면 짐작용 글 꼬리
	rsFresh         = 10 * time.Minute // awake: 마지막 원격 신호 뒤 이만큼만 센다
	rsNoteGap       = 60 * time.Second // 세션당 알림 간격
	rsNoteHour      = 20               // 세션당 시간당 알림
	rsGuessHour     = 30               // Mac 전체 짐작 알림 시간당
	rsReplyPerMin   = 10               // 7501 질의 답 분당
	rsReplyInterval = time.Second
	rsEchoHold      = 10 * time.Minute // 메아리 판정 뒤 답하지 않는 시간
)

// osc7501Reply: 질의(ESC ] 7501 ; ? ST)에 대한 답. 정확히 이 10바이트(CR·LF·다른 제어 문자 없음).
var osc7501Reply = []byte("\x1b]7501;?\x1b\\")

// remoteState: 세션마다(s.mu 아래).
type remoteState struct {
	osc      []byte // 끝나지 않은 ESC ] … 꼬리
	tail     []byte // 화면 짐작용(제어 문자 뺀 글)
	explicit bool   // 7501을 한 번이라도 받음 → 짐작 끔
	lastSig  time.Time
	replies  []time.Time
	notes    []time.Time
	echo     bool      // 답한 뒤 1초 안에 우리 답과 같은 꼴(ESC \ 끝)의 질의가 돌아옴 = 메아리하는 원격 → 답하지 않는다(⑥ nit 3)
	echoTill time.Time // 메아리 판정 만료(잘못 판정해도 세션 끝까지 굳지 않게, ⑥ r2 nit)
}

var (
	rsValRe       = regexp.MustCompile(`^[A-Za-z0-9_.,+/=-]*$`)
	claudePermRe  = regexp.MustCompile(`(?is)do\s+you\s+want\s+to\s+[a-z][^?]{0,120}\?.{0,600}1\.\s*yes`)
	claudeAskRe   = regexp.MustCompile(`(?is)enter\s+to\s+select.{0,80}(esc|tab)`)
	rsGuessMu     sync.Mutex
	rsGuessTimes  []time.Time
	remoteNowFunc = time.Now
)

// remoteWaitText: 서버 고정 문구(원격 글을 쓰지 않는다).
var remoteWaitText = map[string]string{
	"permission": "원격 에이전트가 실행 허락을 기다립니다. 터미널에서 직접 답하세요",
	"question":   "원격 에이전트가 질문에 답을 기다립니다. 터미널에서 직접 답하세요",
	"auth":       "원격 에이전트가 로그인·인증을 기다립니다. 터미널에서 직접 답하세요",
	"trust":      "원격 Claude가 이 폴더를 믿을지 묻습니다. 터미널에서 직접 답하세요",
	"attention":  "원격 에이전트가 사람을 부릅니다. 터미널을 확인하세요",
}

func remoteWait(kind string) *Wait {
	t, ok := remoteWaitText[kind]
	if !ok {
		kind, t = "attention", remoteWaitText["attention"]
	}
	return &Wait{Kind: kind, Text: t, Manual: true}
}

// remoteNote: pump가 잠금 밖에서 보낼 알림.
type remoteNote struct{ title, body string }

// rsSignal: 해석한 신호 하나.
type rsSignal struct {
	kind     string // 7501 | query | progress | attention
	esc      bool   // ST가 ESC \ 였나(BEL이 아니라). 우리 답과 같은 꼴인지 메아리 판정에 쓴다
	state    string // 7501: idle | working | done | blocked | error | clear
	wkind    string // 7501 blocked의 kind
	progress int    // -1 = 없음
	pclear   bool   // 9;4;0: 진행률만 지움
}

// scanOSC: 꼬리+새 조각에서 끝난 OSC를 모두 꺼내 해석하고, 끝나지 않은 꼬리를 남긴다.
func (rs *remoteState) scanOSC(chunk []byte) []rsSignal {
	data := chunk
	if len(rs.osc) > 0 {
		data = append(append([]byte(nil), rs.osc...), chunk...)
		rs.osc = nil
	}
	var out []rsSignal
	for {
		i := bytes.Index(data, []byte("\x1b]"))
		if i < 0 {
			if len(data) > 0 && data[len(data)-1] == 0x1b { // ESC만 끝에 걸림
				rs.osc = []byte{0x1b}
			}
			return out
		}
		data = data[i+2:]
		end, stLen, restart := -1, 0, -1
		for j := 0; j < len(data) && j <= rsOSCMax; j++ {
			if data[j] == 0x07 {
				end, stLen = j, 1
				break
			}
			if data[j] == 0x1b && j+1 < len(data) {
				if data[j+1] == '\\' {
					end, stLen = j, 2
				} else {
					restart = j // ST가 아닌 ESC: 닫히지 않은 앞 OSC는 버리고 여기서 다시 본다(⑥ nit 1)
				}
				break
			}
			if data[j] == 0x1b && j+1 == len(data) {
				break // ST가 다음 조각에 걸칠 수 있다
			}
		}
		if restart >= 0 {
			data = data[restart:]
			continue
		}
		if end < 0 {
			if len(data) <= rsOSCMax { // 아직 안 끝남: 다음 조각에서
				rs.osc = append([]byte("\x1b]"), data...)
				return out
			}
			data = data[rsOSCMax:] // 너무 긴 것은 버리고 나머지를 계속 본다(⑥ nit 1)
			continue
		}
		if sig, ok := parseOSC(string(data[:end])); ok {
			sig.esc = stLen == 2
			out = append(out, sig)
		}
		data = data[end+stLen:]
	}
}

// parseOSC: 본문(ESC ] 와 ST 사이)을 신호로. 모르는 것은 버린다. 글 칸은 읽지 않는다.
func parseOSC(body string) (rsSignal, bool) {
	for _, r := range body {
		if r < 0x20 || r == 0x7f {
			return rsSignal{}, false // 제어 문자가 섞인 것은 통째로 버림
		}
	}
	switch {
	case body == "7501;?":
		return rsSignal{kind: "query", progress: -1}, true
	case strings.HasPrefix(body, "7501;"):
		return parse7501(body[len("7501;"):])
	case strings.HasPrefix(body, "9;4;") || body == "9;4":
		return parse94(strings.TrimPrefix(strings.TrimPrefix(body, "9;4"), ";"))
	case strings.HasPrefix(body, "9;"), strings.HasPrefix(body, "777;notify;"), strings.HasPrefix(body, "99;"):
		return rsSignal{kind: "attention", progress: -1}, true
	}
	return rsSignal{}, false
}

// parse7501: k=v:k=v. 뿌리 기록(id 없음)만, state 필수, 값 문자 집합·progress 0~100을 벗어나면 통째로 버림.
func parse7501(pairs string) (rsSignal, bool) {
	sig := rsSignal{kind: "7501", progress: -1}
	for _, kv := range strings.Split(pairs, ":") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || len(k) == 0 || len(k) > 16 || !rsValRe.MatchString(v) {
			return rsSignal{}, false
		}
		switch k {
		case "state":
			switch v {
			case "idle", "working", "done", "blocked", "error", "clear":
				sig.state = v
			default:
				return rsSignal{}, false
			}
		case "id":
			if v != "" {
				return rsSignal{}, false // 자식 기록은 쓰지 않는다
			}
		case "kind":
			switch v {
			case "permission", "question", "auth":
				sig.wkind = v
			}
		case "progress":
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 100 || len(v) > 3 {
				return rsSignal{}, false
			}
			sig.progress = n
		}
	}
	if sig.state == "" {
		return rsSignal{}, false
	}
	return sig, true
}

// parse94: ConEmu 진행률 st;pr. st 0 지움, 1 보통, 2 오류, 3 알 수 없음, 4 멈춤.
func parse94(rest string) (rsSignal, bool) {
	f := strings.Split(rest, ";")
	st, err := strconv.Atoi(f[0])
	if err != nil || st < 0 || st > 4 || len(f[0]) > 1 {
		return rsSignal{}, false
	}
	sig := rsSignal{kind: "progress", progress: -1}
	if st == 0 {
		sig.pclear = true
		return sig, true
	}
	if st != 3 && len(f) > 1 && f[1] != "" {
		n, err := strconv.Atoi(f[1])
		if err != nil || n < 0 || n > 100 || len(f[1]) > 3 {
			return rsSignal{}, false
		}
		sig.progress = n
	}
	return sig, true
}

// remoteStatus: pump가 s.mu를 잡은 채로 부른다. 원격 입력에 쓸 답과 보낼 알림을 돌려준다(잠금 밖에서 처리).
// replay: 다시 붙을 때 보관이 보내는 옛 출력 — 상태만 맞추고 답·알림은 없다.
func (s *Session) remoteStatus(chunk []byte, replay bool, now time.Time) (reply []byte, note *remoteNote) {
	if s.rs == nil {
		s.rs = &remoteState{}
	}
	rs := s.rs
	prevWaiting, prevResult := s.State == "waiting", s.Result
	guessed := false

	// 사람 키가 온 뒤 새 출력이면 짐작 기다림을 푼다(7501 상태는 원격이 바꿀 때까지 둔다)
	if s.State == "waiting" && s.StateGuess && s.humanAny.After(s.StateAt) {
		s.setRemoteLocked(rsAfterHuman(s), nil, now, true)
	}

	for _, sig := range rs.scanOSC(chunk) {
		rs.lastSig = now
		switch sig.kind {
		case "query":
			if !replay && rs.replyOK(now, sig.esc) {
				reply = osc7501Reply
			}
		case "7501":
			rs.explicit = true
			s.StateGuess = false
			s.apply7501(sig, now)
		case "progress":
			if rs.explicit {
				continue
			}
			if sig.pclear {
				s.Progress = nil
				continue
			}
			s.Progress = intPtr(sig.progress)
			if s.State != "waiting" {
				s.setRemoteLocked("working", nil, now, true)
			}
		case "attention":
			if rs.explicit || s.State == "waiting" {
				continue
			}
			s.setRemoteLocked("waiting", remoteWait("attention"), now, true)
			guessed = true
		}
	}

	// 화면 모양 짐작
	if !rs.explicit {
		plain := csiRe.ReplaceAll(chunk, []byte(" "))
		rs.tail = append(rs.tail, plain...)
		if len(rs.tail) > rsTailMax {
			rs.tail = append([]byte(nil), rs.tail[len(rs.tail)-rsTailMax:]...)
		}
		if s.State != "waiting" {
			kind := ""
			switch {
			case trustRe.Match(rs.tail):
				kind = "trust"
			case claudePermRe.Match(rs.tail), codexAskRe.Match(rs.tail):
				kind = "permission"
			case claudeAskRe.Match(rs.tail):
				kind = "question"
			}
			if kind != "" {
				rs.lastSig = now
				rs.tail = nil // 같은 글로 다시 잡히지 않게
				s.setRemoteLocked("waiting", remoteWait(kind), now, true)
				guessed = true
			}
		}
	}

	if replay {
		return nil, nil
	}
	switch {
	case s.State == "waiting" && !prevWaiting:
		note = &remoteNote{"확인 필요", s.remoteLabel() + ": 원격 에이전트가 사람을 기다립니다"}
	case s.Result == "done" && prevResult != "done" && !s.StateGuess:
		note = &remoteNote{"원격 작업 끝", s.remoteLabel() + ": 원격 작업이 끝났습니다"}
	case s.Result == "error" && prevResult != "error" && !s.StateGuess:
		note = &remoteNote{"원격 작업 실패", s.remoteLabel() + ": 원격 작업이 실패했습니다"}
	}
	if note != nil && !rs.noteOK(now, guessed && s.StateGuess) {
		note = nil
	}
	return reply, note
}

func rsAfterHuman(s *Session) string {
	if s.Progress != nil {
		return "working"
	}
	return ""
}

// apply7501: 명시 상태. blocked → waiting(kind), done·error → idle + result.
func (s *Session) apply7501(sig rsSignal, now time.Time) {
	if sig.progress >= 0 && (sig.state == "working" || sig.state == "blocked") {
		s.Progress = intPtr(sig.progress)
	} else {
		s.Progress = nil
	}
	switch sig.state {
	case "working":
		s.Result = ""
		s.setRemoteLocked("working", nil, now, false)
	case "blocked":
		k := sig.wkind
		if k == "" {
			k = "attention"
		}
		s.setRemoteLocked("waiting", remoteWait(k), now, false)
	case "idle":
		s.setRemoteLocked("idle", nil, now, false)
	case "done", "error":
		s.Result = sig.state
		s.setRemoteLocked("idle", nil, now, false)
	case "clear":
		s.Result = ""
		s.setRemoteLocked("", nil, now, false)
	}
}

// setRemoteLocked: s.mu 아래. 같은 상태면 StateAt을 바꾸지 않는다.
func (s *Session) setRemoteLocked(st string, w *Wait, now time.Time, guess bool) {
	same := s.State == st && ((s.Wait == nil) == (w == nil)) && (w == nil || s.Wait.Kind == w.Kind)
	s.State, s.Wait, s.StateGuess = st, w, guess && st != ""
	if !same {
		s.StateAt = now
	}
}

// replyOK: 분당 10번, 1초에 1번. 답한 뒤 1초 안에 우리 답과 같은 꼴(ESC \ 끝)의 질의가 오면 메아리로 보고
// 10분 동안 답하지 않는다. BEL로 끝난 질의는 우리 답이 돌아온 것이 아니므로 판정하지 않는다(그냥 1초 간격만).
func (rs *remoteState) replyOK(now time.Time, esc bool) bool {
	if rs.echo {
		if now.Before(rs.echoTill) {
			return false
		}
		rs.echo = false
	}
	if n := len(rs.replies); n > 0 && now.Sub(rs.replies[n-1]) < rsReplyInterval {
		if esc {
			rs.echo, rs.echoTill = true, now.Add(rsEchoHold)
		}
		return false
	}
	keep := rs.replies[:0]
	for _, t := range rs.replies {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	rs.replies = keep
	if len(keep) >= rsReplyPerMin {
		return false
	}
	rs.replies = append(rs.replies, now)
	return true
}

// noteOK: 세션당 60초 1번·시간당 20번, 짐작이면 Mac 전체 시간당 30번.
func (rs *remoteState) noteOK(now time.Time, guess bool) bool {
	keep := rs.notes[:0]
	for _, t := range rs.notes {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	rs.notes = keep
	if len(keep) >= rsNoteHour || (len(keep) > 0 && now.Sub(keep[len(keep)-1]) < rsNoteGap) {
		return false
	}
	if guess {
		rsGuessMu.Lock()
		g := rsGuessTimes[:0]
		for _, t := range rsGuessTimes {
			if now.Sub(t) < time.Hour {
				g = append(g, t)
			}
		}
		rsGuessTimes = g
		if len(g) >= rsGuessHour {
			rsGuessMu.Unlock()
			return false
		}
		rsGuessTimes = append(rsGuessTimes, now)
		rsGuessMu.Unlock()
	}
	rs.notes = append(rs.notes, now)
	return true
}

// remoteFresh: awake용. 원격 세션은 마지막 원격 신호 뒤 10분 안일 때만 「바쁨」으로 센다.
func (s *Session) remoteFresh(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rs != nil && !s.rs.lastSig.IsZero() && now.Sub(s.rs.lastSig) < rsFresh
}

// remoteLabel: 알림에 쓰는 원격지 이름(서버가 만든 Prompt 「SSH <이름> (user@host:port)」에서). 원격 글이 아니다.
func (s *Session) remoteLabel() string {
	p := strings.TrimPrefix(s.Prompt, "SSH ")
	if i := strings.LastIndex(p, " ("); i > 0 {
		p = p[:i]
	}
	if p == "" {
		return "원격 세션"
	}
	return clipRunes(p, 40)
}

func intPtr(n int) *int { return &n }
