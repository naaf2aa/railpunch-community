package main

// 뒤에서 부르는 Claude·Codex 호출의 실제 사용량(1.4.1, 사용자 12/14 「응」, 개발총괄 계약).
// 대상: 보관 요약(summary), 위키 오브젝트(objects), 맡길 곳 고르기(dispatch), 계획 비교(plan).
// claude -p --output-format json 응답의 usage(입력·출력·캐시 쓰기·캐시 읽기)·total_cost_usd·모델을 종류별·날짜별로 더해
// <state>/usage-background.json에 둔다(본문·비밀값 없음, 60일). 호출마다 로그 한 줄. Codex dispatch는 사용량이 없어 횟수만.
// 읽는 길: GET /api/usage/background {today, week(오늘 포함 7일), days}. 화면은 아직 없음.

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type bgAgg struct {
	Skipped    int            `json:"skipped,omitempty"` // 짧아서 생략한 세션·노트
	Notes      int            `json:"notes,omitempty"`   // 실제 오브젝트 호출에 넣은 노트 수
	Calls      int            `json:"calls"`
	Input      int64          `json:"input"`
	Output     int64          `json:"output"`
	CacheWrite int64          `json:"cacheWrite"`
	CacheRead  int64          `json:"cacheRead"`
	CostUSD    float64        `json:"costUsd"`
	NoUsage    int            `json:"noUsage,omitempty"` // 사용량을 받지 못한 호출(Codex·읽지 못한 답)
	Models     map[string]int `json:"models,omitempty"`  // 모델 → 횟수
}

func (a *bgAgg) add(b bgAgg) {
	a.Skipped += b.Skipped
	a.Notes += b.Notes
	a.Calls += b.Calls
	a.Input += b.Input
	a.Output += b.Output
	a.CacheWrite += b.CacheWrite
	a.CacheRead += b.CacheRead
	a.CostUSD += b.CostUSD
	a.NoUsage += b.NoUsage
	for m, n := range b.Models {
		if a.Models == nil {
			a.Models = map[string]int{}
		}
		a.Models[m] += n
	}
}

type bgUsageStore struct {
	mu   sync.Mutex
	path string
	Days map[string]map[string]*bgAgg `json:"days"` // 날짜(로컬 YYYY-MM-DD) → 종류 → 합
}

const bgUsageKeep = 60 // 날짜 수

// bgUsage: 서버가 켜질 때 상태 폴더로 연다(main.go). 비면 기록하지 않는다(시험·도구). 맡길 곳 고르기(dispatchRun)는 서버를 모르는 함수라 전역으로 둔다.
var bgUsage atomic.Pointer[bgUsageStore]

func loadBgUsage(dir string) *bgUsageStore {
	u := &bgUsageStore{path: filepath.Join(dir, "usage-background.json"), Days: map[string]map[string]*bgAgg{}}
	if b, err := os.ReadFile(u.path); err == nil {
		_ = json.Unmarshal(b, u)
		if u.Days == nil {
			u.Days = map[string]map[string]*bgAgg{}
		}
	}
	return u
}

// claudeUsageOf: claude -p --output-format json 응답에서 사용량만 읽는다. 모델은 modelUsage의 이름(없으면 요청한 이름).
func claudeUsageOf(out []byte, model string) (bgAgg, bool) {
	var r struct {
		Usage *struct {
			In     int64 `json:"input_tokens"`
			Out    int64 `json:"output_tokens"`
			CacheW int64 `json:"cache_creation_input_tokens"`
			CacheR int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
		Cost       float64                    `json:"total_cost_usd"`
		ModelUsage map[string]json.RawMessage `json:"modelUsage"`
	}
	if json.Unmarshal(out, &r) != nil || r.Usage == nil {
		return bgAgg{}, false
	}
	if len(r.ModelUsage) > 0 { // 실제 모델 이름. 여러 개면 요청한 이름을 담은 것, 없으면 이름 순 첫째
		ms := make([]string, 0, len(r.ModelUsage))
		for m := range r.ModelUsage {
			ms = append(ms, m)
		}
		sort.Strings(ms)
		pick := ms[0]
		for _, m := range ms {
			if strings.Contains(m, model) {
				pick = m
				break
			}
		}
		model = pick
	}
	return bgAgg{Input: r.Usage.In, Output: r.Usage.Out, CacheWrite: r.Usage.CacheW, CacheRead: r.Usage.CacheR, CostUSD: r.Cost, Models: map[string]int{model: 1}}, true
}

// bgNoteClaude: claude -p 응답 하나를 기록한다. 응답을 읽지 못해도 횟수는 센다.
func bgNoteClaude(kind, model string, out []byte) {
	bgNoteClaudeBatch(kind, model, out, 0)
}

func bgNoteClaudeBatch(kind, model string, out []byte, notes int) {
	a, ok := claudeUsageOf(out, model)
	if !ok {
		a = bgAgg{NoUsage: 1, Models: map[string]int{model: 1}}
	}
	a.Notes = notes
	bgNote(kind, a)
}

// bgNote: 호출 하나(Calls는 1로 맞춘다)를 오늘 칸에 더하고 저장, 로그 한 줄.
func bgNote(kind string, a bgAgg) {
	a.Calls = 1
	model := ""
	for m := range a.Models {
		model = m
	}
	if a.NoUsage > 0 {
		log.Printf("뒤 호출 %s %s (사용량 없음)", kind, model)
	} else {
		log.Printf("뒤 호출 %s %s in=%d out=%d cache_w=%d cache_r=%d $%.4f", kind, model, a.Input, a.Output, a.CacheWrite, a.CacheRead, a.CostUSD)
	}
	bgAdd(kind, a)
}

func bgAdd(kind string, a bgAgg) {
	u := bgUsage.Load()
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	day := time.Now().Format("2006-01-02")
	if u.Days[day] == nil {
		u.Days[day] = map[string]*bgAgg{}
	}
	if u.Days[day][kind] == nil {
		u.Days[day][kind] = &bgAgg{}
	}
	u.Days[day][kind].add(a)
	if len(u.Days) > bgUsageKeep {
		ds := make([]string, 0, len(u.Days))
		for d := range u.Days {
			ds = append(ds, d)
		}
		sort.Strings(ds)
		for _, d := range ds[:len(ds)-bgUsageKeep] {
			delete(u.Days, d)
		}
	}
	if b, err := json.Marshal(u); err == nil {
		_ = writeFileAtomic(u.path, b, 0o600)
	}
}

// view: 오늘·오늘 포함 7일의 종류별 합과 모든 종류 합(all).
func (u *bgUsageStore) view(now time.Time) map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	sum := func(days int) map[string]*bgAgg {
		out := map[string]*bgAgg{"all": {}}
		for i := 0; i < days; i++ {
			for k, a := range u.Days[now.AddDate(0, 0, -i).Format("2006-01-02")] {
				if out[k] == nil {
					out[k] = &bgAgg{}
				}
				out[k].add(*a)
				out["all"].add(*a)
			}
		}
		return out
	}
	return map[string]any{"today": sum(1), "week": sum(7), "weekSince": now.AddDate(0, 0, -6).Format("2006-01-02")}
}

// GET /api/usage/background
func (s *Server) bgUsageGet(w http.ResponseWriter, r *http.Request) {
	u := bgUsage.Load()
	if u == nil {
		u = &bgUsageStore{Days: map[string]map[string]*bgAgg{}}
	}
	writeJSON(w, u.view(time.Now()))
}
