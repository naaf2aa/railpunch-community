package main

// 에이전트 한도 기록(12/6 S38). 디스패처가 한도에 닿은 에이전트를 피한다.
//   - Claude: 세션 훅 StopFailure의 error가 rate_limit이면(Claude Code 2.1.x 스키마) 「한도」.
//     풀리는 시각은 문구 「resets 3am」·「resets 3:30pm」·「resets 15:00」을 Mac 지역 시각으로 읽는다. 지났으면 다음 날, 최대 24시간.
//     못 읽으면 3시간.
//   - Codex: 받는 훅에 실패 이벤트가 없다. 두 길로 잡는다.
//       ① 디스패처의 codex exec 실패 문구가 한도로 보이면(limitText) 재시도 시각 또는 parseReset, 못 읽으면 3시간.
//       ② 세션 화면 출력은 Codex 자신의 한도 문구(codexLimitRe, 「You've hit your usage limit」 꼴)만 본다(codex_limit.go).
//          아무 「rate limit」·「usage limit」 글로는 잡지 않는다(코드·글에 흔해 잘못 막을 수 있다).
//          풀리는 시각은 「try again at …」(날짜가 있으면 최대 7일). 하던 일 멈춤 기록도 같이 남긴다(stopped.go).
//   - 기록은 <state>/limits.json. 설정 「한도 풀림」(DELETE /api/dispatch/limits?agent=…)으로 바로 지운다.

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const limitDefault = 3 * time.Hour

type agentLimit struct {
	Until time.Time `json:"until"`
	Why   string    `json:"why"`
}

var limits struct {
	sync.Mutex
	loaded bool
	m      map[string]agentLimit
}

func limitsFile() string { return filepath.Join(curStateDir(), "limits.json") }

func loadLimitsLocked() {
	if limits.loaded {
		return
	}
	limits.loaded, limits.m = true, map[string]agentLimit{}
	b, _ := os.ReadFile(limitsFile())
	_ = json.Unmarshal(b, &limits.m)
}

func saveLimitsLocked() {
	b, _ := json.Marshal(limits.m)
	_ = writeFileAtomic(limitsFile(), b, 0o600)
}

// markLimited: agent를 until까지 피한다(이미 더 늦게 잡혀 있으면 그대로).
func markLimited(agent string, until time.Time, why string) {
	limits.Lock()
	defer limits.Unlock()
	loadLimitsLocked()
	if cur, ok := limits.m[agent]; ok && cur.Until.After(until) {
		return
	}
	limits.m[agent] = agentLimit{until, clip(why, 120)}
	saveLimitsLocked()
	log.Printf("에이전트 한도: %s를 %s까지 피함 (%s)", agent, until.Format("01-02 15:04"), clip(why, 80))
}

// clearLimit: 설정의 「한도 풀림」. agent가 비면 모두.
func clearLimit(agent string) {
	limits.Lock()
	defer limits.Unlock()
	loadLimitsLocked()
	if agent == "" {
		limits.m = map[string]agentLimit{}
	} else {
		delete(limits.m, agent)
	}
	saveLimitsLocked()
}

// limitedNow: 지금 피하는 에이전트와 풀리는 시각(지난 기록은 뺀다).
func limitedNow() map[string]agentLimit {
	limits.Lock()
	defer limits.Unlock()
	loadLimitsLocked()
	out := map[string]agentLimit{}
	for k, v := range limits.m {
		if time.Now().Before(v.Until) {
			out[k] = v
		}
	}
	return out
}

func isLimited(agent string) bool { _, ok := limitedNow()[agent]; return ok }

var (
	resetRe   = regexp.MustCompile(`(?i)resets?\s+(?:at\s+)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)?`)
	limitText = regexp.MustCompile(`(?i)hit your (usage )?limit|usage[ _]limit[ _](reached|exceeded)|usage_limit|rate[ _]limit(ed)?\b|quota[ _]exceeded`)
)

// parseReset: 「resets 3am」 같은 문구에서 다음 풀림 시각(Mac 지역 시각). 없으면 now+3시간. 최대 24시간.
func parseReset(text string, now time.Time) time.Time {
	m := resetRe.FindStringSubmatch(text)
	if m == nil {
		return now.Add(limitDefault)
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	switch strings.ToLower(m[3]) {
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
		return now.Add(limitDefault)
	}
	t := time.Date(now.Year(), now.Month(), now.Day(), h, min, 0, 0, now.Location())
	if !t.After(now) {
		t = t.AddDate(0, 0, 1)
	}
	if t.Sub(now) > 24*time.Hour {
		t = now.Add(24 * time.Hour)
	}
	return t
}

// noteLimitFromText: 실패 문구가 한도로 보이면 기록한다(디스패처 실행 실패에서).
func noteLimitFromText(agent, text string) bool {
	if !limitText.MatchString(text) {
		return false
	}
	now := time.Now()
	until := parseReset(text, now)
	if agent == "codex" {
		if m := codexRetryRe.FindStringSubmatch(text); m != nil {
			if retry, ok := codexRetryTime(m, now); ok {
				until = retry
			}
		}
	}
	markLimited(agent, until, text)
	return true
}
