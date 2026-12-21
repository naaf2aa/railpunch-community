package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 내장 목록(server/models_default.json, edge가 같은 파일을 railpun.ch/models.json으로 냄)은 검사를 모두 통과해야 한다.
func TestBuiltinModels(t *testing.T) {
	l, dropped, err := parseModelList(builtinModels)
	if err != nil || len(dropped) > 0 {
		t.Fatalf("내장 목록: err=%v dropped=%v", err, dropped)
	}
	for _, ag := range []string{"claude", "codex"} {
		a := l.Agents[ag]
		if len(a.Efforts) == 0 || len(a.Models) == 0 {
			t.Fatalf("%s 비었음", ag)
		}
		for _, m := range a.Models {
			if m.Name == "" {
				t.Fatalf("%s:%s 이름 없음", ag, m.ID)
			}
			effs := m.Efforts
			if len(effs) == 0 {
				effs = a.Efforts
			}
			if m.DefaultEffort != "" && !hasStr(effs, m.DefaultEffort) {
				t.Fatalf("%s:%s 기본 강도 %s가 목록 밖", ag, m.ID, m.DefaultEffort)
			}
		}
	}
}

func TestParseModelListDrops(t *testing.T) {
	b := []byte(`{"version":2,"agents":{"claude":{"efforts":["low","HIGH"],"models":[
		{"id":"opus","name":"Opus"},{"id":"--settings","name":"x"},{"id":"opus","name":"겹침"},
		{"id":"sonnet","efforts":["max","bad effort"],"defaultEffort":"Max!"}]},"gemini":{"models":[{"id":"g"}]}}}`)
	l, dropped, err := parseModelList(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Agents["gemini"]; ok {
		t.Fatal("모르는 에이전트가 남음")
	}
	c := l.Agents["claude"]
	if len(c.Models) != 2 || c.Models[0].ID != "opus" || c.Models[1].ID != "sonnet" {
		t.Fatalf("모델: %+v", c.Models)
	}
	if strings.Join(c.Efforts, ",") != "low" || strings.Join(c.Models[1].Efforts, ",") != "max" || c.Models[1].DefaultEffort != "" {
		t.Fatalf("강도: %+v %+v", c.Efforts, c.Models[1])
	}
	if len(dropped) != 5 {
		t.Fatalf("버린 것 %d: %v", len(dropped), dropped)
	}
	for _, bad := range []string{`{`, `{"version":0,"agents":{"claude":{}}}`, `{"version":1}`, `[]`} {
		if _, _, err := parseModelList([]byte(bad)); err == nil {
			t.Fatalf("깨진 목록이 통과: %s", bad)
		}
	}
}

// 받은 목록 → 캐시. 깨진 응답·실패는 마지막 캐시를 둔다. 받을 때 식별 정보를 붙이지 않는다.
func TestFetchModels(t *testing.T) {
	body := `{"version":7,"updated":"2027-01-01","agents":{"claude":{"efforts":["low","max"],"models":[{"id":"opus","name":"Opus","short":"opus"},{"id":"claude-new-6","name":"New 6","short":"new6"}]},"codex":{"efforts":["low"],"models":[]}}}`
	var gotQuery, gotAuth, gotCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotAuth, gotCookie = r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Cookie")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	old := modelsURL
	modelsURL = srv.URL
	t.Cleanup(func() { modelsURL = old })
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	s := &Server{state: t.TempDir()}

	if _, from, _ := s.currentList(); from != "builtin" {
		t.Fatalf("처음엔 내장본: %s", from)
	}
	if err := s.fetchModels(); err != nil {
		t.Fatal(err)
	}
	if gotQuery != "" || gotAuth != "" || gotCookie != "" {
		t.Fatalf("받을 때 식별 정보: q=%q auth=%q cookie=%q", gotQuery, gotAuth, gotCookie)
	}
	cat, info := s.loadModelCatalogInfo()
	if info.From != "remote" || info.Version != 7 || cat.find("claude", "claude-new-6") == nil {
		t.Fatalf("받은 목록이 안 쓰임: %+v", info)
	}
	body = `{"version":8,"agents":` // 깨짐
	if err := s.fetchModels(); err == nil {
		t.Fatal("깨진 응답이 통과")
	}
	if _, info := s.loadModelCatalogInfo(); info.Version != 7 {
		t.Fatalf("마지막 캐시를 지키지 않음: %+v", info)
	}
	srv.Close()
	if err := s.fetchModels(); err == nil {
		t.Fatal("끊겼는데 통과")
	}
	if _, info := s.loadModelCatalogInfo(); info.Version != 7 {
		t.Fatalf("끊긴 뒤 캐시: %+v", info)
	}
}

// Codex 계정 캐시로 거르기, CLI 기본 모델 더하기, 고급 사용자 설정(더하기·덮기·숨기기).
func TestModelCatalogSources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	write := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".codex", "models_cache.json"), `{"models":[{"slug":"gpt-6.2-sol"},{"slug":"gpt-5.6-luna"},{"slug":"gpt-9-beta"}]}`)
	write(filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-9-beta\"\nmodel_reasoning_effort = \"ultra\"\n[profiles.x]\nmodel = \"other\"\n")
	write(filepath.Join(home, ".claude", "settings.json"), `{"model":"claude-custom-1"}`)
	st := t.TempDir()
	write(filepath.Join(st, "models.json"), `{"models":[{"agent":"codex","id":"gpt-5.6-luna","short":"루나"},{"agent":"claude","id":"my-model","efforts":["low"]},{"agent":"x","id":"y"}],"hide":["claude:haiku"]}`)
	s := &Server{state: st}
	cat := s.loadModelCatalog()

	var ids []string
	for _, m := range cat["codex"].Models {
		ids = append(ids, m.ID+"/"+m.Source)
	}
	if strings.Join(ids, ",") != "gpt-6.3-astra/list,gpt-6.2-sol/list,gpt-5.6-luna/list,gpt-9-beta/cli-config" { // 6.3 astra는 verified라 계정 캐시에 없어도 남음
		t.Fatalf("codex: %v", ids)
	}
	if m := cat.find("codex", "gpt-5.6-luna"); m.Short != "루나" || hasStr(m.Efforts, "ultra") {
		t.Fatalf("설정 덮기·모델별 강도: %+v", m)
	}
	if cat.find("claude", "haiku") != nil || cat.find("claude", "claude-custom-1") == nil || cat.find("claude", "my-model") == nil {
		t.Fatal("claude 숨기기·더하기")
	}
	// 강도 검사: 모델별 목록 → 모르는 Codex 모델은 받아 줌 → 기본 모델(-m 없음)은 config.toml 모델로
	if checkModelEffort("codex", "gpt-5.6-luna", "ultra", cat) == nil {
		t.Fatal("luna에 ultra가 통과")
	}
	if err := checkModelEffort("codex", "gpt-6.2-sol", "ultra", cat); err != nil {
		t.Fatal(err)
	}
	if err := checkModelEffort("codex", "gpt-unknown", "turbo", cat); err != nil {
		t.Fatalf("모르는 모델·강도는 받아야 함: %v", err)
	}
	if err := checkModelEffort("codex", "", "ultra", cat); err != nil { // gpt-9-beta: 목록에 강도가 없어 에이전트 목록
		t.Fatal(err)
	}
	if checkModelEffort("claude", "my-model", "max", cat) == nil {
		t.Fatal("설정 강도 목록 밖이 통과")
	}

	// GET /api/models 모양
	w := httptest.NewRecorder()
	s.modelsList(w, httptest.NewRequest("GET", "/api/models", nil))
	var out map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"claude", "codex", "list", "rejected"} {
		if _, ok := out[k]; !ok {
			t.Fatalf("%s 칸 없음: %s", k, w.Body.String())
		}
	}
	var am struct {
		Installed *bool `json:"installed"`
		Models    []struct {
			ID, Name, Short, Source string
			Efforts                 []string
		} `json:"models"`
		Efforts []string            `json:"efforts"`
		Tiers   map[string]tierSpec `json:"tiers"`
	}
	_ = json.Unmarshal(out["claude"], &am)
	if am.Installed == nil || len(am.Models) == 0 || am.Models[0].Name == "" || len(am.Models[0].Efforts) == 0 || am.Tiers["thorough"].Model != "opus" {
		t.Fatalf("claude 모양: %s", out["claude"])
	}
}

// 세션 model 칸: by(user|tier)·name·short, 강도 거절 기억(effort-remembered).
func TestResolveModelByAndEffortMemory(t *testing.T) {
	cat := testCatalog(t)
	tiers := dispatchPrefs{}.tiers()
	now := time.Now()
	sel, _ := resolveModel("claude", "thorough", "auto", "", "", tiers, cat, now)
	if sel.By != "tier" || sel.Name != "Opus" || sel.Short != "opus" {
		t.Fatalf("tier: %+v", sel)
	}
	sel, _ = resolveModel("codex", "normal", "user", "gpt-6.2-sol", "ultra", tiers, cat, now)
	if sel.By != "user" || sel.Short != "6.2 sol" || sel.Effort != "ultra" {
		t.Fatalf("user: %+v", sel)
	}
	// 매핑 강도를 그 모델이 받지 않으면 강도를 뺀다(400 아님)
	tiers["codex"]["thorough"] = tierSpec{Model: "gpt-5.6-luna", Effort: "ultra"}
	if sel, err := resolveModel("codex", "thorough", "", "", "", tiers, cat, now); err != nil || sel.Effort != "" || sel.Model != "gpt-5.6-luna" {
		t.Fatalf("매핑 강도: %+v %v", sel, err)
	}
	resetRejected()
	t.Cleanup(resetRejected)
	noteRejected("codex", "gpt-6.2-sol", "ultra", now)
	sel, _ = resolveModel("codex", "", "", "gpt-6.2-sol", "ultra", tiers, cat, now)
	if sel.Effort != "" || sel.Model != "gpt-6.2-sol" || sel.FellBack == nil || sel.FellBack.Code != "effort-remembered" || sel.FellBack.From != "ultra" {
		t.Fatalf("강도 기억: %+v", sel)
	}
	if l := rejectedList(now); len(l) != 1 || l[0].Effort != "ultra" {
		t.Fatalf("rejected: %+v", l)
	}
}

func TestCodexEffortRejectCheck(t *testing.T) {
	now := time.Now()
	mk := func(model, effort string) *Session {
		return &Session{Agent: "codex", CreatedAt: now, Model: &ModelSel{Model: model, Effort: effort}}
	}
	effLine := []byte("\x1b[31m■ unexpected status 400 Bad Request: reasoning.effort 'ultra' is not supported with this model")
	if k := mk("gpt-6-luna", "ultra").codexRejectCheck(effLine, now); k != "effort" {
		t.Fatalf("강도 거절: %q", k)
	}
	real := []byte("    \"message\": \"[ReasoningEffortParam] [reasoning.effort] [invalid_enum_value] Invalid value: 'turbo'. Supported values are: 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', and 'max'.\",")
	if k := mk("gpt-6-luna", "turbo").codexRejectCheck(real, now); k != "effort" { // 12/8 실측 문구
		t.Fatalf("실측 강도 거절: %q", k)
	}
	real2 := []byte(`ERROR: {"type":"error","error":{"message":"Unsupported value: 'minimal' is not supported with the 'gpt-6.2-sol' model. Supported values are: 'low', 'medium', 'high', 'xhigh', and 'max'.","type":"invalid_request_error","param":"reasoning.effort","code":"unsupported_value"},"status":400}`)
	if k := mk("gpt-6.2-sol", "minimal").codexRejectCheck(real2, now); k != "effort" { // 12/8 실측 둘째 모양
		t.Fatalf("실측 강도 거절(모델별): %q", k)
	}
	if k := mk("", "turbo").codexRejectCheck(real, now); k != "effort" { // 모델 없이 강도만 골라도
		t.Fatalf("강도만: %q", k)
	}
	if k := mk("gpt-6-luna", "high").codexRejectCheck([]byte("reasoning effort를 high로 두면 더 오래 생각합니다"), now); k != "" {
		t.Fatalf("설명 글을 거절로 봄: %q", k)
	}
	if k := mk("gpt-6-luna", "").codexRejectCheck(effLine, now); k != "model" && k != "" {
		t.Fatalf("강도를 안 골랐는데: %q", k)
	}
	if k := mk("", "ultra").codexRejectCheck([]byte("error: model_not_found"), now); k != "" {
		t.Fatalf("모델을 안 골랐는데 모델 거절: %q", k)
	}
}

// Codex 강도 거절 → 세션 fellBack effort-rejected, (codex, 모델, 강도) 기억, 한 번만.
func TestCodexEffortRejected(t *testing.T) {
	resetRejected()
	defer resetRejected()
	sess := &Session{ID: "c1", Agent: "codex", CreatedAt: time.Now(), subs: map[chan struct{}]struct{}{}, term: &fakeTerm{},
		Model: &ModelSel{By: "user", Model: "gpt-6-luna", Effort: "ultra", Short: "6 luna"}}
	s := &Server{sessions: map[string]*Session{"c1": sess}, push: loadPush(t.TempDir()), pii: &PII{}}
	s.onReject(sess, "effort")
	m := sess.snapshot().Model
	if m.Effort != "" || m.Model != "gpt-6-luna" || m.FellBack == nil || m.FellBack.Code != "effort-rejected" || m.FellBack.From != "ultra" {
		t.Fatalf("강도 거절: %+v", m)
	}
	if !isRejected("codex", "gpt-6-luna", "ultra", time.Now()) || isRejected("codex", "gpt-6-luna", "", time.Now()) {
		t.Fatal("기억이 틀림")
	}
	s.onReject(sess, "model") // 이미 fellBack이 있으면 그대로
	if sess.snapshot().Model.FellBack.Code != "effort-rejected" {
		t.Fatal("두 번 바뀜")
	}
}

// 6.3 Astra(12/12): 목록 맨 앞, 새 강도 persistent는 이 모델에서만 받는다.
func TestBuiltinAstra63(t *testing.T) {
	l, _, err := parseModelList(builtinModels)
	if err != nil {
		t.Fatal(err)
	}
	ms := l.Agents["codex"].Models
	if len(ms) == 0 || ms[0].ID != "gpt-6.3-astra" || ms[0].DefaultEffort != "low" || !hasStr(ms[0].Efforts, "persistent") {
		t.Fatalf("codex 첫 모델: %+v", ms[0])
	}
	cat := modelCatalog{"codex": {Models: []modelInfo{{ID: ms[0].ID, Efforts: ms[0].Efforts}, {ID: "gpt-5.6-luna", Efforts: []string{"low", "max"}}}}}
	if err := checkModelEffort("codex", "gpt-6.3-astra", "persistent", cat); err != nil {
		t.Fatal(err)
	}
	if checkModelEffort("codex", "gpt-5.6-luna", "persistent", cat) == nil {
		t.Fatal("luna에 persistent가 통과")
	}
}

// 12/12 1.3.0 실기 c2: 받은 목록(옛 판, 6.2까지)이 내장본의 새 모델을 가리지 않는다. 받은 순서·강도·기본값·hidden은 그대로
func TestMergeBuiltinModels(t *testing.T) {
	remote := []byte(`{"version":2,"agents":{"codex":{"efforts":["low","high"],"models":[
		{"id":"gpt-6.2-sol","name":"받은 6.2 sol","defaultEffort":"high"},
		{"id":"gpt-6.2-astra","name":"받은 6.2 astra"},
		{"id":"gpt-6-luna","name":"숨김","hidden":true}]}}}`)
	builtin := []byte(`{"version":2,"agents":{"codex":{"efforts":["low"],"models":[
		{"id":"gpt-6.3-astra","name":"내장 6.3","verified":true},
		{"id":"gpt-6.2-astra","name":"내장 6.2 astra"},
		{"id":"gpt-6.2-sol","name":"내장 6.2 sol"},
		{"id":"gpt-6.1-x","name":"내장 6.1"},
		{"id":"gpt-6-luna","name":"내장 루나"},
		{"id":"gpt-5-old","name":"내장 옛것"}]},
		"claude":{"efforts":["low"],"models":[{"id":"opus","name":"Opus"}]}}}`)
	r, _, _ := parseModelList(remote)
	b, _, _ := parseModelList(builtin)
	mergeBuiltin(r, b)
	var got []string
	for _, m := range r.Agents["codex"].Models {
		got = append(got, fmt.Sprintf("%s/%s/%v", m.ID, m.Name, m.Hidden))
	}
	// 6.3은 내장본에서 바로 뒤인 6.2 astra 앞(받은 순서 6.2 sol → 6.2 astra는 그대로), 6.1-x는 루나 앞, 옛것은 끝
	want := "gpt-6.2-sol/받은 6.2 sol/false,gpt-6.3-astra/내장 6.3/false,gpt-6.2-astra/받은 6.2 astra/false,gpt-6.1-x/내장 6.1/false,gpt-6-luna/숨김/true,gpt-5-old/내장 옛것/false"
	if strings.Join(got, ",") != want {
		t.Fatalf("합친 목록\n%s\n바람\n%s", strings.Join(got, ","), want)
	}
	if c := r.Agents["codex"]; strings.Join(c.Efforts, ",") != "low,high" || c.Models[0].DefaultEffort != "high" || !c.Models[1].Verified {
		t.Fatalf("받은 강도·기본값·verified: %+v", c)
	}
	if len(r.Agents["claude"].Models) != 1 {
		t.Fatal("받은 목록에 없는 에이전트는 내장본으로")
	}

	// 서버 전체 길: 받은 캐시(6.2까지) + 계정 캐시(6.3 없음) → 6.3 astra가 맨 앞에 보이고, hidden은 숨김
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o700)
	_ = os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"models":[{"slug":"gpt-6.2-sol"},{"slug":"gpt-6.2-astra"},{"slug":"gpt-6-luna"}]}`), 0o600)
	st := t.TempDir()
	_ = os.WriteFile(filepath.Join(st, "models-remote.json"), []byte(`{"version":2,"agents":{"codex":{"efforts":["low"],"models":[{"id":"gpt-6.2-astra","name":"A"},{"id":"gpt-6.2-sol","name":"S"},{"id":"gpt-6-luna","name":"L","hidden":true}]}}}`), 0o600)
	s := &Server{state: st}
	cat, info := s.loadModelCatalogInfo()
	var ids []string
	for _, m := range cat["codex"].Models {
		ids = append(ids, m.ID)
	}
	if info.From != "remote" || len(ids) < 3 || ids[0] != "gpt-6.3-astra" || ids[1] != "gpt-6.2-astra" || ids[2] != "gpt-6.2-sol" || hasStr(ids, "gpt-6-luna") {
		t.Fatalf("codex 목록(%s): %v", info.From, ids)
	}
	// 계정 캐시에 없는 verified 아닌 내장 모델은 그대로 거른다
	if hasStr(ids, "gpt-6.1-sol") {
		t.Fatalf("verified 아닌 모델이 계정 캐시 없이 보임: %v", ids)
	}
}

// 감사 검토: verified로 계정 캐시 거르기를 건너뛴 모델이 그 계정에 없으면, ChatGPT 계정 거절 문구로 거절을 기억해야 한다(12/12 합성 화면)
func TestCodexChatGPTModelReject(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "codex-model-rejected.bin"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	mk := func() *Session {
		return &Session{ID: "C-01", Agent: "codex", CreatedAt: now, Model: &ModelSel{Model: "gpt-9-notreal"}}
	}
	for i, line := range strings.Split(string(b), "\n") {
		if k := mk().codexRejectCheck([]byte(line), now); k != "model" {
			t.Fatalf("%d번째 시험 문구를 거절로 못 봄: %q", i, k)
		}
	}
	for _, ok := range []string{"The model is thinking about whether this is not supported", "Codex model list"} {
		if k := mk().codexRejectCheck([]byte(ok), now); k != "" {
			t.Fatalf("거절 아닌 글을 거절로 봄: %q", ok)
		}
	}
}

// 감사 검토 권고: 내장본(= railpun.ch/models.json)에서 모델 id를 지우면 옛 앱의 내장본이 그 모델을 다시 살린다.
// 빼려면 지우지 말고 hidden:true로 남긴다. 한 번 실린 id가 사라지면 실패한다(새 모델을 더하면 이 목록에도 더한다).
func TestBuiltinModelIDsNeverRemoved(t *testing.T) {
	once := map[string][]string{
		"codex":  {"gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-luna"},
		"claude": {"default", "fable", "opus", "sonnet", "haiku", "opusplan"},
	}
	l, _, err := parseModelList(builtinModels)
	if err != nil {
		t.Fatal(err)
	}
	for ag, ids := range once {
		have := map[string]bool{}
		for _, m := range l.Agents[ag].Models {
			have[m.ID] = true
		}
		for _, id := range ids {
			if !have[id] {
				t.Fatalf("%s:%s가 내장 목록에서 사라짐 — 지우지 말고 hidden:true로 남기세요", ag, id)
			}
		}
	}
}
