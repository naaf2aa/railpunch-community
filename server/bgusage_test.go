package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 뒤 호출 사용량: claude json 응답의 usage·비용·모델을 종류별로 더하고, 저장·다시 읽기, GET 합, Codex·읽지 못한 답은 횟수만, 본문은 남기지 않음.
func TestBgUsage(t *testing.T) {
	dir := t.TempDir()
	old := bgUsage.Load()
	bgUsage.Store(loadBgUsage(dir))
	t.Cleanup(func() { bgUsage.Store(old) })

	out := []byte(`{"type":"result","is_error":false,"result":"비밀 요약 본문","total_cost_usd":0.0123,
		"usage":{"input_tokens":1200,"output_tokens":300,"cache_creation_input_tokens":5000,"cache_read_input_tokens":800},
		"modelUsage":{"claude-haiku-x":{},"claude-sonnet-5-5":{}}}`)
	bgNoteClaude("summary", "sonnet", out)
	bgNoteClaude("summary", "sonnet", out)
	bgNoteClaude("plan", "sonnet", []byte("한도 안내 같은 글"))                            // 읽지 못함: 횟수만
	bgNote("dispatch", bgAgg{NoUsage: 1, Models: map[string]int{"codex:gpt-x": 1}}) // Codex

	b, err := os.ReadFile(filepath.Join(dir, "usage-background.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "비밀 요약 본문") {
		t.Fatal("응답 본문이 저장됨")
	}
	u := loadBgUsage(dir) // 다시 읽어도 같은 합
	bgUsage.Store(u)
	v := u.view(time.Now())
	today := v["today"].(map[string]*bgAgg)
	sm := today["summary"]
	if sm == nil || sm.Calls != 2 || sm.Input != 2400 || sm.Output != 600 || sm.CacheWrite != 10000 || sm.CacheRead != 1600 || sm.Models["claude-sonnet-5-5"] != 2 {
		t.Fatalf("summary 합: %+v", sm)
	}
	if d := sm.CostUSD - 0.0246; d > 1e-9 || d < -1e-9 {
		t.Fatalf("비용 %v", sm.CostUSD)
	}
	if p := today["plan"]; p == nil || p.Calls != 1 || p.NoUsage != 1 || p.Input != 0 {
		t.Fatalf("plan: %+v", p)
	}
	if d := today["dispatch"]; d == nil || d.Calls != 1 || d.NoUsage != 1 || d.Models["codex:gpt-x"] != 1 {
		t.Fatalf("dispatch: %+v", d)
	}
	if a := today["all"]; a.Calls != 4 || a.Input != 2400 || a.NoUsage != 2 {
		t.Fatalf("all: %+v", a)
	}

	// 7일 안·밖: 8일 전 칸은 week에 들지 않는다
	u.mu.Lock()
	u.Days[time.Now().AddDate(0, 0, -3).Format("2006-01-02")] = map[string]*bgAgg{"objects": {Calls: 5, Input: 10}}
	u.Days[time.Now().AddDate(0, 0, -7).Format("2006-01-02")] = map[string]*bgAgg{"objects": {Calls: 9, Input: 99}}
	u.mu.Unlock()
	v = u.view(time.Now())
	if o := v["week"].(map[string]*bgAgg)["objects"]; o == nil || o.Calls != 5 || o.Input != 10 {
		t.Fatalf("week objects: %+v", o)
	}
	if _, ok := v["today"].(map[string]*bgAgg)["objects"]; ok {
		t.Fatal("오늘에 지난 날 섞임")
	}

	// 60일 넘으면 오래된 날부터 지운다
	u.mu.Lock()
	for i := 10; i < 80; i++ {
		u.Days[time.Now().AddDate(0, 0, -i).Format("2006-01-02")] = map[string]*bgAgg{"x": {Calls: 1}}
	}
	u.mu.Unlock()
	bgNote("summary", bgAgg{Models: map[string]int{"m": 1}})
	if n := len(u.Days); n != bgUsageKeep {
		t.Fatalf("보관 날짜 %d", n)
	}

	// GET 처리기
	w := httptest.NewRecorder()
	(&Server{}).bgUsageGet(w, httptest.NewRequest("GET", "/api/usage/background", nil))
	var got struct {
		Today, Week map[string]bgAgg
		WeekSince   string
	}
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Today["summary"].Calls != 3 || got.Week["objects"].Calls != 5 || got.WeekSince == "" {
		t.Fatalf("GET %d %s", w.Code, w.Body)
	}
}
