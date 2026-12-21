package main

// 「Codex를 Claude만큼」 10(1.2.0): Codex 세션 한도 신호. Codex에는 Claude StopFailure(rate_limit) 같은 훅이 없어,
// 화면에 Codex 자신의 한도 문구가 보이면 디스패처와 같은 기록(limits.go markLimited)에 남긴다.
//   - 잡는 문구는 Codex 0.174가 내는 「You've hit your usage limit」·「Usage limit reached」만(limitText에도 맞는 꼴).
//     화면의 아무 「rate limit」 글(코드·문서)로는 잡지 않는다(limits.go 주석의 이유).
//   - 풀리는 시각: 「Try again at Dec 10th, 2026 3:15 PM」(Codex 형식 %b %-d, %Y %-I:%M %p) 또는 「try again at 3:15 PM」.
//     날짜가 있으면 그날(주간 한도라 최대 7일), 없으면 오늘 그 시각(지났으면 다음 날). 못 읽으면 디스패처 parseReset(「resets …」, 없으면 3시간).
//   - 같은 풀림 시각이면 다시 쓰지 않는다(화면이 다시 그려져도 로그·파일이 한 번).
//   - 12/14: 세션 화면에서 본 한도는 하던 일 멈춤(stopped.go markStopped)도 기록한다 — Claude StopFailure와 같은 수준
//     (바뀐 파일·알림·이어서 하기·넘기기·되돌리기). 같은 풀림 시각의 멈춤은 한 번만.

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	codexLimitRe = regexp.MustCompile(`(?i)you(?:'|’)?ve\s+hit\s+your\s+usage\s+limit|usage\s+limit\s+reached\.\s*you(?:'|’)?ve\s+reached\s+your\s+usage\s+limit`)
	codexRetryRe = regexp.MustCompile(`(?i)try again at\s+(?:([a-z]{3})[a-z]*\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+(\d{4})\s+(?:at\s+)?)?(\d{1,2}):(\d{2})\s*([ap]\.?m\.?)?`)
)

const codexLimitMax = 7 * 24 * time.Hour

var monthAbbr = map[string]time.Month{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}

// codexLimitUntil: 글에 Codex 한도 문구가 있으면 풀리는 시각. ready=false면 문구가 출력 끝에 걸려 시각이 아직 덜 나왔을 수 있다.
func codexLimitUntil(text string, now time.Time) (until time.Time, found, ready bool) {
	text = strings.Join(strings.Fields(text), " ") // 화면 이동 코드를 공백으로 바꾼 뒤라 띄어쓰기가 여럿일 수 있다
	loc := codexLimitRe.FindStringIndex(text)
	if loc == nil {
		return time.Time{}, false, false
	}
	rest := text[loc[0]:]
	if m := codexRetryRe.FindStringSubmatch(rest); m != nil {
		if t, ok := codexRetryTime(m, now); ok {
			return t, true, true
		}
	}
	if len(rest) < 160 { // 「… or try again at …」이 다음 출력에 올 수 있다
		return time.Time{}, true, false
	}
	return parseReset(rest, now), true, true
}

func codexRetryTime(m []string, now time.Time) (time.Time, bool) {
	h, _ := strconv.Atoi(m[4])
	min, _ := strconv.Atoi(m[5])
	switch strings.ReplaceAll(strings.ToLower(m[6]), ".", "") {
	case "am":
		if h == 12 {
			h = 0
		}
	case "pm":
		if h != 12 {
			h += 12
		}
	}
	if h > 23 || min > 59 {
		return time.Time{}, false
	}
	if m[1] != "" {
		mon, ok := monthAbbr[strings.ToLower(m[1])]
		d, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		if !ok || d < 1 || d > 31 {
			return time.Time{}, false
		}
		t := time.Date(y, mon, d, h, min, 0, 0, now.Location())
		if !t.After(now) {
			return time.Time{}, false // 지난 시각(옛 화면)은 한도로 치지 않는다
		}
		if t.Sub(now) > codexLimitMax {
			t = now.Add(codexLimitMax)
		}
		return t, true
	}
	t := time.Date(now.Year(), now.Month(), now.Day(), h, min, 0, 0, now.Location())
	if !t.After(now) {
		t = t.AddDate(0, 0, 1)
	}
	return t, true
}

// noteCodexLimit: Codex 화면 글에서 한도를 보면 기록한다(잠금 없이, 파일을 쓰므로 따로 돌린다).
// 돌려주는 값: 풀리는 시각, 기록했거나 이미 같은(또는 더 늦은) 시각으로 기록돼 있음.
func noteCodexLimit(text string) (time.Time, bool) {
	until, found, ready := codexLimitUntil(text, time.Now())
	if !found || !ready {
		return time.Time{}, false
	}
	if cur, ok := limitedNow()["codex"]; ok && !cur.Until.Before(until) {
		return until, true // 이미 같거나 더 늦게 피하는 중
	}
	markLimited("codex", until, "Codex 화면 한도 문구: "+clip(codexLimitWhy(text), 100))
	return until, true
}

// codexLimitWhy: 한도 문구부터의 글(띄어쓰기 정리).
func codexLimitWhy(text string) string {
	why := strings.Join(strings.Fields(text), " ")
	if loc := codexLimitRe.FindStringIndex(why); loc != nil {
		why = why[loc[0]:]
	}
	return why
}

// 재접속으로 받은 과거 화면과 앞 차례의 잘린 문장을 새 한도 신호로 쓰지 않는다.
func (s *Session) beginLimitTurnLocked() {
	s.limitTurn++
	s.limitTail = nil
	s.limitSeen = time.Time{}
}

func (s *Session) scanLimitLocked(chunk []byte, replay bool) {
	if replay {
		s.limitTail = nil
		return
	}
	text := csiRe.ReplaceAll(append(s.limitTail, chunk...), []byte(" "))
	s.limitTail = append([]byte(nil), text[max(0, len(text)-512):]...)
	if !codexLimitRe.Match(text) {
		return
	}
	now := time.Now()
	until, found, ready := codexLimitUntil(string(text), now)
	if !found || !ready {
		return
	}
	s.limitTail = nil
	if !s.limitSeen.IsZero() && !until.After(s.limitSeen.Add(time.Minute)) {
		return
	}
	s.limitSeen = until
	turn, callback := s.limitTurn, s.onLimit
	why := "Codex 화면 한도 문구: " + clip(codexLimitWhy(string(text)), 100)
	go func() {
		s.mu.Lock()
		if turn != s.limitTurn || !s.limitSeen.Equal(until) || s.Exited || s.Ended {
			s.mu.Unlock()
			return
		}
		if cur, ok := limitedNow()["codex"]; !ok || cur.Until.Before(until) {
			markLimited("codex", until, why)
		}
		s.mu.Unlock()
		if callback != nil {
			callback(until, turn)
		}
	}()
}
