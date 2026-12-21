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

// usageTestIsolate: 상태 폴더(limits.json)와 사용량 기록을 시험마다 따로.
func usageTestIsolate(t *testing.T) {
	t.Helper()
	withStateRoot(t, t.TempDir())
	usageStore.Lock()
	usageStore.m = nil
	usageStore.Unlock()
	t.Cleanup(func() {
		usageStore.Lock()
		usageStore.m = nil
		usageStore.Unlock()
	})
}

func tokenCountLine(ts string, p5, p7 float64, r5, r7 int64) string {
	return `{"timestamp":"` + ts + `","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1}},` +
		`"rate_limits":{"limit_id":"x","primary":{"used_percent":` + jsonNum(p5) + `,"window_minutes":300,"resets_at":` + jsonNum(float64(r5)) + `},` +
		`"secondary":{"used_percent":` + jsonNum(p7) + `,"window_minutes":10080,"resets_at":` + jsonNum(float64(r7)) + `},"plan_type":"pro"}}}`
}

func jsonNum(f float64) string { b, _ := json.Marshal(f); return string(b) }

func TestRolloutUsageLastTokenCount(t *testing.T) {
	usageTestIsolate(t)
	trans := codexTestHome(t)
	r := time.Now().Add(2 * time.Hour).Unix()
	body := strings.Join([]string{
		`{"timestamp":"2026-12-12T10:00:00.000Z","type":"session_meta","payload":{"id":"` + codexTestSID + `"}}`,
		tokenCountLine("2026-12-12T10:01:00.000Z", 10, 20, r, r+86400),
		`{"timestamp":"2026-12-12T10:02:00.000Z","type":"response_item","payload":{"type":"message","content":"token_count rate_limits 글이 든 대화"}}`,
		tokenCountLine("2026-12-12T10:03:00.500Z", 23.5, 41, r, r+86400),
		`{"timestamp":"2026-12-12T10:04:00.000Z","type":"event_msg","payload":{"type":"task_complete"}}`,
		`{"timestamp":"2026-12-12T10:05:00.000Z","type":"event_msg","payload":{"type":"token_coun`, // 덜 쓰인 마지막 줄
	}, "\n")
	if err := os.WriteFile(trans, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	u, ok := rolloutUsage(trans)
	if !ok || u.Agent != "codex" || u.Source != "rollout" || len(u.Windows) != 2 {
		t.Fatalf("마지막 token_count를 못 읽음: %+v %v", u, ok)
	}
	if w := u.Windows[0]; w.Kind != "5h" || w.UsedPct != 23.5 || w.ResetsAt != r*1000 {
		t.Fatalf("5h 창: %+v", w)
	}
	if w := u.Windows[1]; w.Kind != "7d" || w.UsedPct != 41 {
		t.Fatalf("7d 창: %+v", w)
	}
	want, _ := time.Parse(time.RFC3339Nano, "2026-12-12T10:03:00.500Z")
	if u.At != want.UnixMilli() {
		t.Fatalf("관측 시각은 그 줄의 timestamp: %d", u.At)
	}
}

func TestRolloutUsageTailOnly(t *testing.T) {
	usageTestIsolate(t)
	trans := codexTestHome(t)
	r := time.Now().Add(time.Hour).Unix()
	// token_count는 맨 앞에만 있고, 그 뒤 상한보다 긴 다른 줄 → 끝 구간에 없으니 읽지 않는다
	pad := `{"type":"response_item","payload":{"x":"` + strings.Repeat("a", usageTailMax) + `"}}`
	if err := os.WriteFile(trans, []byte(tokenCountLine("2026-12-12T10:00:00Z", 5, 5, r, r)+"\n"+pad+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if u, ok := rolloutUsage(trans); ok {
		t.Fatalf("상한 밖을 읽음: %+v", u)
	}
	// 끝 구간이 줄 중간에서 시작해도 그 조각은 버리고 다음 줄부터 읽는다
	if err := os.WriteFile(trans, []byte(pad+"\n"+tokenCountLine("2026-12-12T10:00:00Z", 7, 8, r, r)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if u, ok := rolloutUsage(trans); !ok || u.Windows[0].UsedPct != 7 {
		t.Fatalf("끝 줄을 못 읽음: %+v %v", u, ok)
	}
}

func TestCodexUsageFromPathRules(t *testing.T) {
	usageTestIsolate(t)
	trans := codexTestHome(t)
	r := time.Now().Add(time.Hour).Unix()
	line := tokenCountLine(time.Now().UTC().Format(time.RFC3339Nano), 30, 40, r, r+86400) + "\n"
	// sessions 밖 파일은 내용이 맞아도 읽지 않는다
	out := filepath.Join(t.TempDir(), "rollout-2026-12-12T10-00-00-"+codexTestSID+".jsonl")
	if err := os.WriteFile(out, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	codexUsageFrom(out, "")
	if len(usageNow(time.Now())) != 0 {
		t.Fatal("sessions 밖 원문을 읽음")
	}
	// 경로를 모르면 본 세션 번호로 찾는다(실제 이름 꼴 rollout-<시각>-<thread>.jsonl)
	trans = filepath.Join(filepath.Dir(trans), "rollout-2026-12-12T10-00-00-"+codexTestSID+".jsonl")
	if err := os.WriteFile(trans, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	codexUsageFrom("", "../"+codexTestSID) // glob 글자·경로 조각은 거절
	if len(usageNow(time.Now())) != 0 {
		t.Fatal("잘못된 thread로 찾음")
	}
	codexUsageFrom("", codexTestSID)
	got := usageNow(time.Now())
	if len(got) != 1 || got[0].Agent != "codex" || got[0].Windows[0].UsedPct != 30 {
		t.Fatalf("thread로 찾은 원문: %+v", got)
	}
}

func TestUsageNowFilters(t *testing.T) {
	usageTestIsolate(t)
	now := time.Now()
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	setUsage(agentUsage{Agent: "codex", Source: "rollout", At: ms(-time.Minute), Windows: []usageWindow{
		{Kind: "5h", UsedPct: 50, ResetsAt: ms(-time.Second)}, // 풀린 창은 뺌
		{Kind: "7d", UsedPct: 60, ResetsAt: ms(48 * time.Hour)},
	}})
	// 더 이른 관측은 늦은 값을 덮지 못한다
	setUsage(agentUsage{Agent: "codex", Source: "rollout", At: ms(-time.Hour), Windows: []usageWindow{{Kind: "5h", UsedPct: 1, ResetsAt: ms(time.Hour)}}})
	setUsage(agentUsage{Agent: "claude", Source: "statusline", At: ms(-7 * time.Hour), Windows: []usageWindow{{Kind: "5h", UsedPct: 9, ResetsAt: ms(time.Hour)}}}) // 오래됨
	got := usageNow(now)
	if len(got) != 1 || got[0].Agent != "codex" || len(got[0].Windows) != 1 || got[0].Windows[0].Kind != "7d" || got[0].Windows[0].UsedPct != 60 {
		t.Fatalf("거르기: %+v", got)
	}
	// 한도 기록만 있어도 그 에이전트를 준다(창은 빈 배열)
	until := now.Add(3 * time.Hour)
	markLimited("claude", until, "시험")
	got = usageNow(now)
	if len(got) != 2 || got[0].Agent != "claude" || got[0].LimitedUntil != until.UnixMilli() || got[0].Windows == nil || len(got[0].Windows) != 0 {
		t.Fatalf("한도 기록: %+v", got)
	}
}

func TestUsageGetShape(t *testing.T) {
	usageTestIsolate(t)
	setUsage(agentUsage{Agent: "codex", Source: "rollout", At: time.Now().UnixMilli(), Windows: []usageWindow{{Kind: "5h", UsedPct: 12.5, ResetsAt: time.Now().Add(time.Hour).UnixMilli()}}})
	w := httptest.NewRecorder()
	(&Server{}).usageGet(w, httptest.NewRequest("GET", "/api/usage", nil))
	var out struct {
		Agents []map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Agents) != 1 {
		t.Fatalf("응답: %s", w.Body.String())
	}
	a := out.Agents[0]
	ws, _ := a["windows"].([]any)
	if a["agent"] != "codex" || a["source"] != "rollout" || len(ws) != 1 {
		t.Fatalf("꼴: %s", w.Body.String())
	}
	if _, has := a["limitedUntil"]; has {
		t.Fatal("한도가 없으면 limitedUntil을 넣지 않는다")
	}
	if wm := ws[0].(map[string]any); wm["kind"] != "5h" || wm["usedPct"] != 12.5 {
		t.Fatalf("창 꼴: %v", wm)
	}
	// 비어 있으면 빈 배열
	usageStore.Lock()
	usageStore.m = nil
	usageStore.Unlock()
	w = httptest.NewRecorder()
	(&Server{}).usageGet(w, httptest.NewRequest("GET", "/api/usage", nil))
	if strings.TrimSpace(w.Body.String()) != `{"agents":[]}` {
		t.Fatalf("빈 응답: %s", w.Body.String())
	}
}

// U2: Claude statusLine 입력은 훅 토큰으로 받고, 사용량만 쓰며 세션 상태는 건드리지 않는다.
func TestHookStatusLine(t *testing.T) {
	usageTestIsolate(t)
	sess := &Session{ID: "s1", Agent: "claude", State: "working", hookToken: "tok", Meta: json.RawMessage(`{"id":"R-03"}`), subs: map[chan struct{}]struct{}{}}
	s := &Server{sessions: map[string]*Session{"s1": sess}, push: loadPush(t.TempDir()), pii: &PII{}}
	post := func(tok, body string) int {
		r := httptest.NewRequest("POST", "/api/hook/s1?status=1", strings.NewReader(body))
		r.SetPathValue("id", "s1")
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		s.hook(w, r)
		return w.Code
	}
	r5 := time.Now().Add(2 * time.Hour).Unix()
	body := `{"session_id":"x","workspace":{"current_dir":"/tmp"},"cost":{"total_cost_usd":1.2},` +
		`"rate_limits":{"five_hour":{"used_percentage":23.5,"resets_at":` + jsonNum(float64(r5)) + `},"seven_day":{"used_percentage":0,"resets_at":` + jsonNum(float64(r5+86400)) + `}}}`
	if c := post("bad", body); c != 401 {
		t.Fatalf("틀린 토큰이 지남: %d", c)
	}
	if len(usageNow(time.Now())) != 0 {
		t.Fatal("틀린 토큰으로 사용량이 들어감")
	}
	if c := post("tok", body); c != 200 {
		t.Fatalf("statusLine 실패: %d", c)
	}
	got := usageNow(time.Now())
	if len(got) != 1 || got[0].Agent != "claude" || got[0].Source != "statusline" || len(got[0].Windows) != 2 {
		t.Fatalf("Claude 사용량: %+v", got)
	}
	if w := got[0].Windows[0]; w.Kind != "5h" || w.UsedPct != 23.5 || w.ResetsAt != r5*1000 {
		t.Fatalf("5h: %+v", w)
	}
	if w := got[0].Windows[1]; w.Kind != "7d" || w.UsedPct != 0 { // 0%도 값이다
		t.Fatalf("7d: %+v", w)
	}
	sess.mu.Lock()
	st, hookAt := sess.State, sess.hookAt
	sess.mu.Unlock()
	if st != "working" || !hookAt.IsZero() {
		t.Fatalf("statusLine이 세션 상태를 바꿈: %s %v", st, hookAt)
	}
	// rate_limits가 없거나(첫 응답 전·API 키) 깨진 입력도 200, 사용량은 그대로
	for _, b := range []string{`{"model":{"id":"x"}}`, `{"rate_limits":{}}`, `not json`} {
		if c := post("tok", b); c != 200 {
			t.Fatalf("%s → %d", b, c)
		}
	}
	if g := usageNow(time.Now()); len(g) != 1 || g[0].Windows[0].UsedPct != 23.5 {
		t.Fatalf("빈 입력이 값을 지움: %+v", g)
	}
	// Codex 세션의 status 요청은 받지 않는다(statusLine은 Claude만)
	sess.mu.Lock()
	sess.Agent = "codex"
	sess.mu.Unlock()
	usageStore.Lock()
	usageStore.m = nil
	usageStore.Unlock()
	if c := post("tok", body); c != 200 || len(usageNow(time.Now())) != 0 {
		t.Fatalf("Codex 세션 status를 받음: %d", c)
	}
}

// U2: 사용자·프로젝트 설정에 statusLine 키가 있으면 넣지 않는다. 명령은 화면에 아무것도 내지 않는다.
func TestClaudeSettingsStatusLine(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	proj := t.TempDir()
	has := func(dir string) bool {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(claudeSettings(dir)), &m); err != nil {
			t.Fatal(err)
		}
		_, ok := m["statusLine"]
		return ok
	}
	if !has("") || !has(proj) {
		t.Fatal("설정이 없으면 statusLine을 넣어야 함")
	}
	if !strings.Contains(claudeSettings(""), `?status=1`) || !strings.Contains(statusCmd, ">/dev/null 2>&1; true") || strings.Contains(statusCmd, "echo") {
		t.Fatalf("statusLine 명령: %s", statusCmd)
	}
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// 다른 키 안에 든 statusLine 글자나 깨진 파일은 「없음」
	write(filepath.Join(cfg, "settings.json"), `{"env":{"statusLine":"x"},"model":"opus"}`)
	write(filepath.Join(proj, ".claude", "settings.json"), `{"statusLine":`)
	if !has(proj) {
		t.Fatal("맨 위 키가 아닌데 statusLine을 뺌")
	}
	// 프로젝트 local 설정에 있으면 그 폴더에서만 뺀다
	write(filepath.Join(proj, ".claude", "settings.local.json"), `{"statusLine":{"type":"command","command":"my-line"}}`)
	if has(proj) || !has("") {
		t.Fatal("프로젝트 statusLine 판단")
	}
	// 사용자 설정에 있으면 어디서나 뺀다
	write(filepath.Join(cfg, "settings.json"), `{"statusLine":{"type":"command","command":"my-line"}}`)
	if has("") {
		t.Fatal("사용자 statusLine이 있는데 덮음")
	}
	if has("relative/dir") {
		t.Fatal("상대 경로")
	}
}

// U2 감사: statusLine의 옛 값(쉬던 세션)이 늦게 와도 같은 창의 쓴 %는 뒤로 가지 않는다. 지난 창 값은 새 창을 덮지 못하고, 새 창이면 바꾼다.
func TestSetUsageSameWindowNeverDecreases(t *testing.T) {
	usageTestIsolate(t)
	now := time.Now()
	r5 := now.Add(2 * time.Hour).UnixMilli()
	r7 := now.Add(72 * time.Hour).UnixMilli()
	put := func(at time.Duration, p5 float64, reset5 int64, w7 ...usageWindow) {
		ws := append([]usageWindow{{Kind: "5h", UsedPct: p5, ResetsAt: reset5}}, w7...)
		setUsage(agentUsage{Agent: "claude", Source: "statusline", At: now.Add(at).UnixMilli(), Windows: ws})
	}
	get := func(kind string) usageWindow {
		for _, w := range usageNow(now)[0].Windows {
			if w.Kind == kind {
				return w
			}
		}
		t.Fatalf("%s 창 없음", kind)
		return usageWindow{}
	}
	put(-time.Minute, 40, r5, usageWindow{Kind: "7d", UsedPct: 30, ResetsAt: r7})
	put(0, 10, r5+999) // 쉬던 세션의 옛 값(같은 창, 초 반올림 차이), 7d 없음
	if w := get("5h"); w.UsedPct != 40 {
		t.Fatalf("같은 창에서 쓴 %%가 줄어듦: %+v", w)
	}
	if w := get("7d"); w.UsedPct != 30 {
		t.Fatalf("새 값에 없는 창을 잃음: %+v", w)
	}
	put(time.Second, 5, r5-5*3600_000) // 지난 창의 옛 값
	if w := get("5h"); w.UsedPct != 40 || w.ResetsAt < r5-sameWindowMs {
		t.Fatalf("지난 창 값이 덮음: %+v", w)
	}
	put(2*time.Second, 3, r5+5*3600_000) // 새 창
	if w := get("5h"); w.UsedPct != 3 || w.ResetsAt != r5+5*3600_000 {
		t.Fatalf("새 창으로 바뀌지 않음: %+v", w)
	}
	put(3*time.Second, 7, r5+5*3600_000) // 같은 새 창에서 올라감
	if w := get("5h"); w.UsedPct != 7 {
		t.Fatalf("올라간 값: %+v", w)
	}
}
