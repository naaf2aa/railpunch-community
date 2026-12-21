package main

// 에이전트 사용량(대시보드 집계 줄, 12/12 U1). 「쓴 %」와 풀리는 시각만 다룬다. 토큰·자격 증명은 읽지 않는다.
//   - Codex: 턴 끝(Stop 훅·notify)에 그 세션의 대화 원문(rollout jsonl, validCodexTranscript 안)의 끝 usageTailMax 바이트만 읽어
//     마지막 event_msg token_count 줄의 rate_limits.primary·secondary {used_percent, window_minutes, resets_at(epoch초)}를 쓴다.
//     대화 내용 줄은 풀지 않는다(「"token_count"」가 든 줄만 JSON으로 읽는다). 끝 구간에 없으면 이번에는 건너뛴다.
//   - Claude(U2): Railpunch가 연 Claude 세션의 --settings에 statusLine 명령(hooks.go statusCmd)을 넣고, 그 입력 JSON을
//     훅 토큰으로 /api/hook/{id}?status=1에 받아 rate_limits.five_hour·seven_day {used_percentage, resets_at(epoch초)}만 쓴다.
//     공식 문서: 구독(Pro·Max·Ultra)일 때만, 첫 API 응답 뒤부터 들어 있다. 나머지 칸(작업 폴더·비용 등)은 풀지 않는다.
//     사용자·프로젝트 설정에 statusLine이 이미 있으면 넣지 않는다(키 이름만 본다, userHasStatusLine).
//   - 값은 에이전트마다 하나(같은 계정 한도라 세션별로 두지 않는다), 관측 시각이 늦은 것이 이긴다. 메모리에만 두고 서버를 다시 켜면 다음 턴에 다시 찬다.
//   - GET /api/usage는 풀리는 시각이 지난 창과 usageStale보다 오래된 값을 빼고 준다. 한도 기록(limits.json)이 있으면 limitedUntil을 함께 준다.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	usageTailMax = 256 << 10 // rollout 끝에서 읽는 크기 상한
	usageStale   = 6 * time.Hour
)

type usageWindow struct {
	Kind     string  `json:"kind"`               // "5h" | "7d" | "<분>m"
	UsedPct  float64 `json:"usedPct"`            // 0~100, 쓴 양
	ResetsAt int64   `json:"resetsAt,omitempty"` // ms, 모르면 0
}

type agentUsage struct {
	Agent        string        `json:"agent"`            // claude | codex
	Source       string        `json:"source,omitempty"` // statusline | rollout(한도 기록만 있으면 없음)
	At           int64         `json:"at,omitempty"`     // 관측 시각(ms)
	Windows      []usageWindow `json:"windows"`
	LimitedUntil int64         `json:"limitedUntil,omitempty"` // ms, limits.json에 한도가 잡혀 있을 때
}

var usageStore struct {
	sync.Mutex
	m map[string]agentUsage
}

// setUsage: 같은 에이전트의 더 늦은 관측만 받고, 창마다 합친다(mergeWindows). 창이 하나도 없으면 무시.
func setUsage(u agentUsage) {
	if u.Agent == "" || len(u.Windows) == 0 {
		return
	}
	usageStore.Lock()
	defer usageStore.Unlock()
	if usageStore.m == nil {
		usageStore.m = map[string]agentUsage{}
	}
	if cur, ok := usageStore.m[u.Agent]; ok {
		if cur.At > u.At {
			return
		}
		u.Windows = mergeWindows(cur.Windows, u.Windows)
	}
	usageStore.m[u.Agent] = u
}

// sameWindowMs: 같은 창으로 볼 풀리는 시각 차이(초 반올림·두 출처 차이).
const sameWindowMs = 60_000

// mergeWindows: 창 이름마다 옛 값과 새 값을 합친다.
// statusLine 입력에는 rate_limits를 언제 받았는지가 없어, 쉬던 세션의 statusLine이 다시 돌면 옛 값이 「늦은 관측」으로 온다(U2 감사).
//   - 같은 창(풀리는 시각이 ±1분 안): 한 창 안에서 쓴 %는 줄지 않으므로 큰 값.
//   - 새 값의 창이 더 이르다(지난 창의 옛 값): 옛 값 그대로.
//   - 새 값의 창이 더 늦다(새 창)·풀리는 시각을 모름: 새 값.
//   - 새 값에 없는 창은 옛 값을 남긴다(풀리면 usageNow가 뺀다).
func mergeWindows(old, nw []usageWindow) []usageWindow {
	out := make([]usageWindow, 0, len(old)+len(nw))
	seen := map[string]bool{}
	for _, w := range nw {
		seen[w.Kind] = true
		for _, o := range old {
			if o.Kind != w.Kind || o.ResetsAt == 0 || w.ResetsAt == 0 {
				continue
			}
			switch d := w.ResetsAt - o.ResetsAt; {
			case d >= -sameWindowMs && d <= sameWindowMs:
				w.UsedPct = max(w.UsedPct, o.UsedPct)
			case d < -sameWindowMs:
				w = o
			}
		}
		out = append(out, w)
	}
	for _, o := range old {
		if !seen[o.Kind] {
			out = append(out, o)
		}
	}
	return out
}

// windowKind: 창 길이(분)를 이름으로. Codex는 300(5시간)·10080(7일)이다.
func windowKind(min int) string {
	switch min {
	case 300:
		return "5h"
	case 10080:
		return "7d"
	}
	return fmt.Sprintf("%dm", min)
}

func clampPct(p float64) float64 {
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

// rolloutUsage: Codex rollout 끝 구간에서 마지막 token_count의 사용량. 경로 검사는 부르는 쪽이 한다.
func rolloutUsage(path string) (agentUsage, bool) {
	f, err := os.Open(path)
	if err != nil {
		return agentUsage{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return agentUsage{}, false
	}
	off := st.Size() - usageTailMax
	if off < 0 {
		off = 0
	}
	buf, err := io.ReadAll(io.NewSectionReader(f, off, st.Size()-off))
	if err != nil {
		return agentUsage{}, false
	}
	lines := bytes.Split(buf, []byte("\n"))
	if off > 0 && len(lines) > 0 {
		lines = lines[1:] // 잘려 시작한 첫 줄
	}
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if !bytes.Contains(l, []byte(`"token_count"`)) || !bytes.Contains(l, []byte(`"rate_limits"`)) {
			continue
		}
		var x struct {
			Timestamp string `json:"timestamp"`
			Type      string `json:"type"`
			Payload   struct {
				Type       string `json:"type"`
				RateLimits *struct {
					Primary   *codexWindow `json:"primary"`
					Secondary *codexWindow `json:"secondary"`
				} `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal(l, &x) != nil || x.Type != "event_msg" || x.Payload.Type != "token_count" || x.Payload.RateLimits == nil {
			continue
		}
		u := agentUsage{Agent: "codex", Source: "rollout", At: st.ModTime().UnixMilli()}
		if t, err := time.Parse(time.RFC3339Nano, x.Timestamp); err == nil {
			u.At = t.UnixMilli()
		}
		for _, w := range []*codexWindow{x.Payload.RateLimits.Primary, x.Payload.RateLimits.Secondary} {
			if w == nil || w.WindowMinutes <= 0 {
				continue
			}
			u.Windows = append(u.Windows, usageWindow{Kind: windowKind(w.WindowMinutes), UsedPct: clampPct(w.UsedPercent), ResetsAt: w.ResetsAt * 1000})
		}
		if len(u.Windows) == 0 {
			return agentUsage{}, false
		}
		return u, true
	}
	return agentUsage{}, false
}

type codexWindow struct {
	UsedPercent   float64 `json:"used_percent"`
	WindowMinutes int     `json:"window_minutes"`
	ResetsAt      int64   `json:"resets_at"` // epoch초
}

// codexUsageFrom: 턴 끝에 부른다(따로 도는 고루틴). 원문 경로는 Codex sessions 안이어야 한다.
// 경로를 아직 모르면(훅을 믿기 전 notify) 본 세션 번호 thread로 원문을 찾는다(codexThreadPath).
func codexUsageFrom(path, thread string) {
	if !validCodexTranscript(path) {
		path = codexThreadPath(thread)
	}
	if !validCodexTranscript(path) {
		return
	}
	if u, ok := rolloutUsage(path); ok {
		setUsage(u)
	}
}

// usageNow: 웹에 줄 목록. 지난 창·오래된 값은 빼고, 한도 기록을 덧붙인다. 순서는 claude, codex.
func usageNow(now time.Time) []agentUsage {
	lim := limitedNow()
	usageStore.Lock()
	defer usageStore.Unlock()
	out := []agentUsage{}
	for _, ag := range []string{"claude", "codex"} {
		u, ok := usageStore.m[ag]
		if ok && now.Sub(time.UnixMilli(u.At)) > usageStale {
			ok = false
		}
		var ws []usageWindow
		if ok {
			for _, w := range u.Windows {
				if w.ResetsAt > 0 && w.ResetsAt <= now.UnixMilli() {
					continue
				}
				ws = append(ws, w)
			}
		}
		l, limited := lim[ag]
		if len(ws) == 0 && !limited {
			continue
		}
		x := agentUsage{Agent: ag, Source: u.Source, At: u.At, Windows: ws}
		if x.Windows == nil {
			x.Windows = []usageWindow{}
		}
		if limited {
			x.LimitedUntil = l.Until.UnixMilli()
		}
		out = append(out, x)
	}
	return out
}

// GET /api/usage → {"agents":[{agent, source, at, windows:[{kind, usedPct, resetsAt}], limitedUntil?}]}
func (s *Server) usageGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"agents": usageNow(time.Now())})
}

// hookStatus: Claude statusLine 입력. 세션 상태·hookAt은 바꾸지 않고 사용량만 받는다. 늘 200(Claude 쪽은 출력을 버린다).
func hookStatus(w http.ResponseWriter, r *http.Request, sess *Session) {
	sess.mu.Lock()
	agent := sess.Agent
	sess.mu.Unlock()
	var x struct {
		Cost struct {
			USD float64 `json:"total_cost_usd"`
		} `json:"cost"`
		RateLimits *struct {
			FiveHour *claudeWindow `json:"five_hour"`
			SevenDay *claudeWindow `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&x) != nil || (agent != "claude" && !shellKinds[agent]) {
		w.WriteHeader(http.StatusOK)
		return
	}
	if agent == "claude" {
		sess.meter.mu.Lock()
		sess.meter.cost = x.Cost.USD
		if x.RateLimits != nil {
			sess.meter.status = &quotaReport{Primary: x.RateLimits.FiveHour.quotaWindow(300), Secondary: x.RateLimits.SevenDay.quotaWindow(10080)}
			sess.meter.statusAt = time.Now()
		}
		sess.meter.mu.Unlock()
	}
	if x.RateLimits == nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	if u, ok := statusUsage(x.RateLimits.FiveHour, x.RateLimits.SevenDay, time.Now()); ok {
		setUsage(u)
	}
	w.WriteHeader(http.StatusOK)
}

type claudeWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       int64    `json:"resets_at"` // epoch초
}

func statusUsage(five, seven *claudeWindow, now time.Time) (agentUsage, bool) {
	u := agentUsage{Agent: "claude", Source: "statusline", At: now.UnixMilli()}
	for _, x := range []struct {
		kind string
		w    *claudeWindow
	}{{"5h", five}, {"7d", seven}} {
		if x.w == nil || x.w.UsedPercentage == nil {
			continue
		}
		u.Windows = append(u.Windows, usageWindow{Kind: x.kind, UsedPct: clampPct(*x.w.UsedPercentage), ResetsAt: x.w.ResetsAt * 1000})
	}
	return u, len(u.Windows) > 0
}

// userHasStatusLine: 사용자(~/.claude 또는 CLAUDE_CONFIG_DIR의 settings.json)나 dir의 프로젝트 설정
// (.claude/settings.json·settings.local.json)에 statusLine 키가 있나. 맨 위 키 이름만 보고 값은 풀지 않는다.
// 읽지 못하거나 깨진 파일은 「없음」으로 본다(Claude도 깨진 설정은 쓰지 않는다).
func userHasStatusLine(dir string) bool {
	files := []string{filepath.Join(claudeHome(), "settings.json")}
	if dir != "" && filepath.IsAbs(dir) {
		files = append(files, filepath.Join(dir, ".claude", "settings.json"), filepath.Join(dir, ".claude", "settings.local.json"))
	}
	for _, f := range files {
		if hasTopKey(f, "statusLine") {
			return true
		}
	}
	return false
}

func hasTopKey(path, key string) bool {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var m map[string]json.RawMessage // 값은 RawMessage로 두고 풀지 않는다
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	_, ok := m[key]
	return ok
}
