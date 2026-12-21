package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func resetRejected() {
	rejectedModels.Lock()
	rejectedModels.m = nil
	rejectedModels.Unlock()
}

// M1: tier·model·effort → 실행 인자, 검사, 거절 기억
func TestResolveModel(t *testing.T) {
	resetRejected()
	defer resetRejected()
	now := time.Now()
	tiers := dispatchPrefs{}.tiers()
	cat := testCatalog(t)
	cases := []struct {
		agent, tier, model, effort string
		args                       string
	}{
		{"claude", "thorough", "", "", "--model opus --effort high"},
		{"claude", "fast", "", "", "--model sonnet --effort low"},
		{"claude", "normal", "", "", ""},
		{"claude", "thorough", "opusplan", "", "--model opusplan --effort high"},
		{"claude", "", "opus[1m]", "max", "--model opus[1m] --effort max"},
		{"codex", "fast", "", "", `-c model_reasoning_effort="low"`},
		{"codex", "thorough", "", "", `-c model_reasoning_effort="high"`},
		{"codex", "fast", "gpt-x.1", "", `-m gpt-x.1 -c model_reasoning_effort="low"`},
	}
	for _, c := range cases {
		sel, err := resolveModel(c.agent, c.tier, "user", c.model, c.effort, tiers, cat, now)
		if err != nil || sel == nil {
			t.Fatalf("%+v: %v %v", c, sel, err)
		}
		if got := strings.Join(sel.args(c.agent), " "); got != c.args {
			t.Fatalf("%+v 인자: %q", c, got)
		}
		if c.tier != "" && (sel.Tier != c.tier || sel.TierBy != "user") {
			t.Fatalf("%+v tier: %+v", c, sel)
		}
	}
	// 보통으로 정해진 세션도 칸이 있다(웹 ①), 아무것도 안 고르면 nil, 셸은 늘 nil
	if sel, _ := resolveModel("claude", "normal", "auto", "", "", tiers, cat, now); sel == nil || sel.Tier != "normal" || sel.TierBy != "auto" {
		t.Fatalf("normal: %+v", sel)
	}
	if sel, _ := resolveModel("claude", "", "", "", "", tiers, cat, now); sel != nil {
		t.Fatalf("고른 것 없음: %+v", sel)
	}
	if sel, err := resolveModel("shell", "thorough", "", "x", "", tiers, cat, now); sel != nil || err != nil {
		t.Fatalf("셸: %+v %v", sel, err)
	}
	if sel, _ := resolveModel("claude", "fast", "hacker", "", "", tiers, cat, now); sel.TierBy != "" {
		t.Fatalf("모르는 tierBy가 남음: %+v", sel)
	}
	for _, bad := range [][4]string{{"claude", "huge", "", ""}, {"claude", "", "opus; rm -rf", ""}, {"claude", "", "", "turbo"}, {"codex", "", "", "Max"}, {"codex", "", "gpt-5.6-luna", "ultra"}, {"claude", "", "--dangerously", ""}} {
		if _, err := resolveModel(bad[0], bad[1], "", bad[2], bad[3], tiers, cat, now); err == nil {
			t.Fatalf("통과하면 안 됨: %v", bad)
		}
	}
	// 거절 기억: 24시간 동안 그 모델 없이, fellBack remembered
	noteRejected("claude", "opus", "", now)
	sel, _ := resolveModel("claude", "thorough", "user", "", "", tiers, cat, now)
	if sel.Model != "" || sel.FellBack == nil || sel.FellBack.Code != "remembered" || sel.FellBack.From != "opus" || strings.Join(sel.args("claude"), " ") != "--effort high" {
		t.Fatalf("거절 기억: %+v", sel)
	}
	if sel, _ := resolveModel("codex", "thorough", "", "opus", "", tiers, cat, now); sel.Model != "opus" {
		t.Fatal("다른 에이전트까지 막음")
	}
	if sel, _ := resolveModel("claude", "thorough", "", "", "", tiers, cat, now.Add(25*time.Hour)); sel.Model != "opus" {
		t.Fatal("24시간 뒤에도 막음")
	}
	if l := rejectedList(now); len(l) != 1 || l[0].Model != "opus" {
		t.Fatalf("rejected 목록: %+v", l)
	}
}

func TestModelNameNoDash(t *testing.T) {
	if err := checkModelEffort("claude", "--settings", "", nil); err == nil {
		t.Fatal("-로 시작하는 이름이 통과")
	}
}

func TestPickTier(t *testing.T) {
	cases := []struct{ req, got, why, proj, tier, by, code string }{
		{"", "thorough", "x", "fast", "", "", ""},
		{"fast", "thorough", "x", "thorough", "fast", "user", "user"},
		{"auto", "thorough", "x", "fast", "fast", "project", "project"},
		{"auto", "thorough", "여러 파일", "", "thorough", "auto", "model"},
		{"auto", "huge", "", "", "normal", "auto", "default"},
		{"weird", "fast", "", "", "", "", ""},
	}
	for _, c := range cases {
		tier, by, _, rs := pickTier(c.req, c.got, c.why, c.proj)
		code := ""
		if rs != nil {
			code = rs.Code
		}
		if tier != c.tier || by != c.by || code != c.code {
			t.Fatalf("%+v: %s %s %s", c, tier, by, code)
		}
	}
}

// 디스패처: tier auto면 스키마·규칙에 tier, 프로젝트 기본값이 이긴다, 옛 화면은 칸 없음
func TestDispatchTier(t *testing.T) {
	st := t.TempDir()
	withStateRoot(t, st)
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s.mu.Lock() // 놀고 있는 꼼꼼하게 세션: 같은 tier일 때만 reuse
	s.sessions["R-1"] = &Session{ID: "R-1", Project: DefaultID, Agent: "claude", State: "idle", GateState: "ok", CreatedAt: now, LastOut: now, Meta: json.RawMessage(`{"id":"D-01","text":"이전 일"}`), Model: &ModelSel{Tier: "thorough"}}
	s.mu.Unlock()
	oldHas, oldRun := hasCLI, dispatchRun
	defer func() { hasCLI, dispatchRun = oldHas, oldRun }()
	hasCLI = func(p string) bool { return p == "claude" }
	var lastSys, lastSchema string
	dispatchRun = func(_ context.Context, _, _, _, sys string, schema, _ []byte) (json.RawMessage, error) {
		lastSys, lastSchema = sys, string(schema)
		return json.RawMessage(`{"tasks":[{"project":"` + DefaultID + `","text":"t","reuse":"D-01","sameTask":true,"clear":false,"why":"w","agent":"claude","agentWhy":"선호 에이전트","tier":"thorough","tierWhy":"several files"}],"ask":""}`), nil
	}
	ctx := context.WithValue(context.Background(), dispatchLangKey{}, "en")
	out, err := s.decide(ctx, "설계 바꿔 줘", "claude", "auto")
	if err != nil {
		t.Fatal(err)
	}
	tk := out.Tasks[0]
	if tk.Tier != "thorough" || tk.TierBy != "auto" || tk.TierWhy != "several files" || tk.TierReason.Code != "model" || tk.Reuse != "D-01" {
		t.Fatalf("알아서: %+v", tk)
	}
	if !strings.Contains(lastSchema, `"tierWhy"`) || !strings.Contains(lastSys, "일의 크기 고르기") || !strings.Contains(lastSys, "tierWhy field(s) in English") || strings.Contains(lastSys, "agentWhy and") {
		t.Fatalf("스키마·규칙: %s / %s", lastSchema, lastSys)
	}
	// 프로젝트 기본값이 디스패처 판단보다 먼저
	if err := s.projects.SetTier(DefaultID, "fast"); err != nil {
		t.Fatal(err)
	}
	out, _ = s.decide(ctx, "설계 바꿔 줘", "auto", "auto")
	if tk := out.Tasks[0]; tk.Tier != "fast" || tk.TierBy != "project" || tk.TierReason.Code != "project" || !strings.Contains(lastSys, "agentWhy and tierWhy") || tk.Reuse != "" {
		t.Fatalf("프로젝트 기본값: %+v / %s", tk, lastSys)
	}
	// 사용자가 고르면 그대로, 디스패처에게 묻지 않는다
	out, _ = s.decide(ctx, "설계 바꿔 줘", "claude", "normal")
	if tk := out.Tasks[0]; tk.Tier != "normal" || tk.TierBy != "user" || strings.Contains(lastSchema, "tierWhy") || strings.Contains(lastSys, "일의 크기") || tk.Reuse != "" {
		t.Fatalf("사용자 tier: %+v", tk)
	}
	// 옛 화면: 칸 없음
	out, _ = s.decide(ctx, "설계 바꿔 줘", "claude", "")
	b, _ := json.Marshal(out.Tasks[0])
	if strings.Contains(string(b), "tier") || out.Tasks[0].Reuse != "D-01" {
		t.Fatalf("옛 화면에 tier: %s", b)
	}
	// HTTP: 모르는 tier는 옛 화면으로
	r := httptest.NewRequest("POST", "/api/dispatch", strings.NewReader(`{"text":"고쳐 줘","agent":"claude","tier":"huge"}`))
	w := httptest.NewRecorder()
	s.dispatch(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), `"tier"`) {
		t.Fatalf("모르는 tier: %d %s", w.Code, w.Body)
	}
}

// Claude 거절: StopFailure model_not_found → /model default + 첫 지시문 다시, 한 번만, 기억
func TestClaudeModelRejected(t *testing.T) {
	resetRejected()
	defer resetRejected()
	oldPre, oldSettle := modelRejectPreWait, modelSwitchSettle
	modelRejectPreWait, modelSwitchSettle = time.Millisecond, time.Millisecond
	defer func() { modelRejectPreWait, modelSwitchSettle = oldPre, oldSettle }()
	done := make(chan struct{}, 4)
	switchToDefaultModelHook = func(*Session) { done <- struct{}{} }
	defer func() { switchToDefaultModelHook = nil }()

	dir := t.TempDir()
	ft := &fakeTerm{}
	sess := &Session{ID: "s1", Agent: "claude", Prompt: "설계를 바꿔 줘", hookToken: "tok", Meta: json.RawMessage(`{"id":"R-03"}`), subs: map[chan struct{}]struct{}{}, term: ft,
		Model: &ModelSel{Tier: "thorough", TierBy: "user", Model: "opus", Effort: "high"}}
	s := &Server{sessions: map[string]*Session{"s1": sess}, push: loadPush(dir), pii: &PII{}}
	hook := func(body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/hook/s1", strings.NewReader(body))
		r.SetPathValue("id", "s1")
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		s.hook(w, r)
		if w.Code != 200 {
			t.Fatalf("훅 실패 %d", w.Code)
		}
	}
	// 다른 오류는 그대로
	hook(`{"hook_event_name":"StopFailure","error":"server_error"}`)
	time.Sleep(20 * time.Millisecond)
	if sess.snapshot().Model.FellBack != nil {
		t.Fatal("다른 오류에 반응")
	}
	hook(`{"hook_event_name":"StopFailure","error":"model_not_found","last_assistant_message":"There's an issue with the selected model (opus)."}`)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("기본 모델로 바꾸지 않음")
	}
	m := sess.snapshot().Model
	if m.Model != "" || m.FellBack == nil || m.FellBack.Code != "rejected" || m.FellBack.From != "opus" || m.Tier != "thorough" || m.Effort != "high" {
		t.Fatalf("model 칸: %+v", m)
	}
	ft.mu.Lock()
	typed := ft.buf.String()
	ft.mu.Unlock()
	if !strings.Contains(typed, "/model default\r") || !strings.Contains(typed, "\x1b[200~설계를 바꿔 줘\x1b[201~\r") || strings.Index(typed, "/model") > strings.Index(typed, "설계") {
		t.Fatalf("입력: %q", typed)
	}
	if !isRejected("claude", "opus", "", time.Now()) {
		t.Fatal("거절을 기억하지 않음")
	}
	// 두 번째 거절은 무시(이미 기본 모델). 상태를 idle로 돌려 둔다(working→idle 뒤 처리는 이 시험 서버에 없음)
	sess.setState("idle")
	hook(`{"hook_event_name":"StopFailure","error":"model_not_found"}`)
	select {
	case <-done:
		t.Fatal("두 번 바꿈")
	case <-time.After(50 * time.Millisecond):
	}
	// 모델을 고르지 않은 세션은 그대로
	sess2 := &Session{ID: "s2", Agent: "claude", term: &fakeTerm{}, Model: &ModelSel{Tier: "normal"}}
	s.modelRejected(sess2, time.Now())
	if sess2.Model.FellBack != nil {
		t.Fatal("고른 모델 없는 세션이 바뀜")
	}
	// 저장·다시 켜기에도 남는다
	s.mu.Lock()
	s.sessions = map[string]*Session{"s1": sess}
	s.mu.Unlock()
	recs := s.records()
	if recs[0].Model == nil || recs[0].Model.FellBack == nil {
		t.Fatalf("저장: %+v", recs[0].Model)
	}
	if r := resumeSession(sessRec{ID: "x", Exited: true, Model: recs[0].Model}); r.Model == nil || r.Model.FellBack.Code != "rejected" {
		t.Fatal("다시 켠 뒤 사라짐")
	}
}

// Codex 거절 문구: 고른 모델이 있고 처음 5분, 한 번만
func TestCodexRejectCheck(t *testing.T) {
	now := time.Now()
	mk := func() *Session {
		return &Session{Agent: "codex", CreatedAt: now, Model: &ModelSel{Tier: "fast", Model: "gpt-x", Effort: "low"}}
	}
	line := []byte("\x1b[31m■ unexpected status 400 Bad Request: {\"detail\":\"The 'gpt-x' model is not supported when using Codex with a ChatGPT account.\"}\x1b[0m")
	s := mk()
	if s.codexRejectCheck(line, now) != "model" || s.codexRejectCheck(line, now) != "" {
		t.Fatal("한 번만 참이어야 함")
	}
	if mk().codexRejectCheck([]byte("model_not_found 이라는 낱말이 든 코드"), now) != "" {
		t.Fatal("오류 줄이 아닌데 참")
	}
	if mk().codexRejectCheck([]byte("error: model_not_found"), now) != "model" {
		t.Fatal("model_not_found")
	}
	if mk().codexRejectCheck(line, now.Add(6*time.Minute)) != "" {
		t.Fatal("5분 뒤에도 봄")
	}
	s = mk()
	s.Model.Model = ""
	if s.codexRejectCheck(line, now) != "" {
		t.Fatal("고른 모델 없이 참")
	}
	s = &Session{Agent: "claude", CreatedAt: now, Model: &ModelSel{Model: "opus"}}
	if s.codexRejectCheck(line, now) != "" {
		t.Fatal("Claude에서 참")
	}
}

// 설정 tiers: 칸별 덮기, {}는 기본으로, 잘못된 값 400
func TestDispatchPrefsTiers(t *testing.T) {
	resetRejected()
	defer resetRejected()
	st := t.TempDir()
	s := &Server{state: st, audit: newAudit(st)}
	oldHas := hasCLI
	defer func() { hasCLI = oldHas }()
	hasCLI = func(string) bool { return true }
	call := func(method, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, "/api/dispatch/prefs", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.dispatchPrefsHandler(w, r)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	tier := func(m map[string]any, ag, t string) map[string]any {
		return m["tiers"].(map[string]any)[ag].(map[string]any)[t].(map[string]any)
	}
	_, m := call("GET", "")
	if tier(m, "claude", "thorough")["model"] != "opus" || len(tier(m, "codex", "normal")) != 0 || m["rejected"] == nil {
		t.Fatalf("기본: %v", m)
	}
	code, m := call("PATCH", `{"tiers":{"claude":{"thorough":{"model":"opus","effort":"max"}},"codex":{"fast":{"model":"gpt-x-mini"}}}}`)
	if code != 200 || tier(m, "claude", "thorough")["effort"] != "max" || tier(m, "claude", "fast")["model"] != "sonnet" || tier(m, "codex", "fast")["model"] != "gpt-x-mini" || tier(m, "codex", "fast")["effort"] != nil {
		t.Fatalf("덮기: %d %v", code, m)
	}
	if code, m = call("PATCH", `{"prefer":"codex"}`); tier(m, "claude", "thorough")["effort"] != "max" || m["prefer"] != "codex" {
		t.Fatalf("다른 칸 PATCH가 tiers를 지움: %v", m)
	}
	if code, m = call("PATCH", `{"tiers":{"claude":{"thorough":{}}}}`); tier(m, "claude", "thorough")["effort"] != nil || tier(m, "claude", "thorough")["model"] != nil || tier(m, "codex", "fast")["model"] != "gpt-x-mini" {
		t.Fatalf("{}는 인자 없음: %v", m)
	}
	if sel, _ := resolveModel("claude", "thorough", "", "", "", s.loadDispatchPrefs().tiers(), nil, time.Now()); sel == nil || sel.Model != "" || sel.Effort != "" || len(sel.args("claude")) != 0 {
		t.Fatalf("인자 없음 칸으로 연 세션: %+v", sel)
	}
	if code, m = call("PATCH", `{"tiers":{"claude":{"thorough":null}}}`); tier(m, "claude", "thorough")["effort"] != "high" || tier(m, "codex", "fast")["model"] != "gpt-x-mini" {
		t.Fatalf("null은 처음 값으로: %v", m)
	}
	for _, bad := range []string{`{"tiers":{"gemini":{"fast":{"model":"x"}}}}`, `{"tiers":{"claude":{"huge":{"model":"x"}}}}`, `{"tiers":{"codex":{"fast":{"effort":"MAX"}}}}`, `{"tiers":{"claude":{"fast":{"model":"-p"}}}}`} {
		if code, _ := call("PATCH", bad); code != 400 {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	// 저장된 값으로 세션 인자가 바뀐다
	sel, _ := resolveModel("codex", "fast", "", "", "", s.loadDispatchPrefs().tiers(), s.loadModelCatalog(), time.Now())
	if strings.Join(sel.args("codex"), " ") != "-m gpt-x-mini" {
		t.Fatalf("설정 반영: %v", sel.args("codex"))
	}
}

// 프로젝트 기본 tier
func TestProjectTier(t *testing.T) {
	st := t.TempDir()
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	set := func(actor, body string) (int, string) {
		w := doOut(s.setProjectTier, actor, DefaultID, body)
		return w.Code, w.Body.String()
	}
	if code, body := set("mac", `{"tier":"thorough"}`); code != 200 || !strings.Contains(body, `"tier":"thorough"`) || s.projects.Tier(DefaultID) != "thorough" {
		t.Fatalf("mac: %d %s", code, body)
	}
	var list []Project
	_ = json.Unmarshal(mustJSON(s.projects.List()), &list)
	if list[0].Tier != "thorough" {
		t.Fatalf("목록에 tier 없음: %+v", list[0])
	}
	if code, body := set("device:abc", `{"tier":"auto"}`); code != 200 || !strings.Contains(body, `"tier":"auto"`) || s.projects.Tier(DefaultID) != "" {
		t.Fatalf("auto: %d %s", code, body)
	}
	if code, _ := set("hook:R-1", `{"tier":"fast"}`); code != 403 {
		t.Fatalf("hook: %d", code)
	}
	if code, _ := set("mac", `{"tier":"huge"}`); code != 400 {
		t.Fatalf("잘못된 tier: %d", code)
	}
	if w := doOut(s.setProjectTier, "mac", "없음", `{"tier":"fast"}`); w.Code != 404 {
		t.Fatalf("없는 프로젝트: %d", w.Code)
	}
	b, _ := json.Marshal(s.projects.List())
	if bytes.Contains(b, []byte(`"tier"`)) {
		t.Fatalf("auto인데 tier 칸: %s", b)
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// testCatalog: 빈 HOME·빈 상태(계정 캐시·설정 없음)에서 내장 목록만.
func testCatalog(t *testing.T) modelCatalog {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	st := t.TempDir()
	return (&Server{state: st}).loadModelCatalog()
}
