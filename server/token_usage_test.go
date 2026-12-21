package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const meterEvent = `{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":244800,"cached_input_tokens":140000,"output_tokens":9000},"total_token_usage":{"input_tokens":610000,"cached_input_tokens":220000,"output_tokens":10000}}}}`

func TestMeterConsumption(t *testing.T) {
	var m transcriptMeter
	m.consume("codex", []byte(meterEvent))
	if m.data.Tokens != 244800 || m.data.Total.Input != 390000 || m.data.Total.Read != 220000 {
		t.Fatal(m.data)
	}
	m.consume("codex", []byte(`{"type":"compacted"}`))
	if m.data.Tokens != 0 {
		t.Fatal("압축 후 옛 입력량")
	}
	var c transcriptMeter
	for _, output := range []string{"1", "20"} {
		c.consume("claude", []byte(`{"type":"assistant","message":{"id":"one","model":"claude-opus-5-5","usage":{"input_tokens":100,"cache_creation_input_tokens":1900,"cache_read_input_tokens":270000,"output_tokens":`+output+`}}}`))
	}
	if c.data.Tokens != 272000 || c.data.Total.contextSize() != 272000 || c.data.Total.Output != 20 {
		t.Fatal(c.data)
	}
	c.consume("claude", []byte(`{"type":"system","subtype":"compact_boundary"}`))
	if c.data.Tokens != 0 {
		t.Fatal("압축 후 옛 입력량")
	}
}

func TestMeterAppend(t *testing.T) {
	h := t.TempDir()
	t.Setenv("CODEX_HOME", h)
	path := filepath.Join(h, "sessions", "a.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	sn := &Session{Agent: "codex", Transcript: path}
	f.WriteString(strings.Repeat("x", 80000) + "\n" + meterEvent)
	if d := sn.meter.read(sn); d.Tokens != 0 {
		t.Fatal("미완성 줄")
	}
	f.WriteString("\n")
	if d := sn.meter.read(sn); d.Tokens != 244800 {
		t.Fatal(d)
	}
	f.WriteString(strings.Replace(meterEvent, "244800", "100", 1) + "\n")
	if d := sn.meter.read(sn); d.Tokens != 100 {
		t.Fatal(d)
	}
	sn.Transcript = filepath.Join(h, "outside.jsonl")
	if d := sn.meter.read(sn); d.Tokens != 0 {
		t.Fatal("원문 범위 밖")
	}
}
func TestAutomationMeter(t *testing.T) {
	state := t.TempDir()
	for i := 0; i < 2; i++ {
		recordAuto(state, "summary", "claude", "sonnet", bytes.NewBufferString(`{"result":"PRIVATE","usage":{"input_tokens":32,"cache_read_input_tokens":7,"output_tokens":15},"total_cost_usd":0.15}`), &bytes.Buffer{}, nil)
	}
	rows := autoLog(state)
	if len(rows) != 1 || rows[0].Calls != 2 || rows[0].Tokens.Input != 64 || rows[0].USD != 0.3 {
		t.Fatal(rows)
	}
	b, _ := os.ReadFile(filepath.Join(state, "automation-usage.json"))
	if bytes.Contains(b, []byte("PRIVATE")) {
		t.Fatal("본문 저장")
	}
	u, _, ok, bad := parseAuto("codex", []byte(`{"type":"turn.completed","usage":{"input_tokens":200,"cached_input_tokens":120,"output_tokens":9}}`))
	if !ok || bad || u.Input != 80 || u.Read != 120 {
		t.Fatal(u)
	}
}

func TestUsageQuota(t *testing.T) {
	x := &Session{Agent: "claude"}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"rate_limits":{"five_hour":{"used_percentage":92,"resets_at":2200000000}},"cost":{"total_cost_usd":0.5}}`))
	hookStatus(httptest.NewRecorder(), r, x)
	if quotaPercent(x.meter.snapshot().Quota, time.Unix(2000000000, 0)) != 92 || quotaPercent(x.meter.snapshot().Quota, time.Unix(2200000001, 0)) != 0 {
		t.Fatal("만료된 시간대")
	}
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if !strings.Contains(claudeSettings(dir), "statusLine") {
		t.Fatal("statusLine")
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{\"statusLine\":{}}"), 0600)
	if strings.Contains(claudeSettings(dir), "statusLine") {
		t.Fatal("개인 설정 덮음")
	}
}
func TestDispatchAutoModel(t *testing.T) {
	cat := modelCatalog{"codex": {Models: []modelInfo{{ID: "gpt-6.3-astra"}, {ID: "gpt-6.2-sol"}}}, "claude": {Models: []modelInfo{{ID: "sonnet"}, {ID: "opus"}}}}
	if autoModel(cat, "codex", "normal") != "gpt-6.2-sol" || autoModel(cat, "codex", "thorough") != "gpt-6.3-astra" || autoModel(cat, "claude", "normal") != "sonnet" || autoModel(cat, "claude", "thorough") != "opus" {
		t.Fatal("알아서 모델 배정")
	}
}

func TestContextTransfer(t *testing.T) {
	withStateRoot(t, t.TempDir())
	s, x, child, _ := handoffPair(t)
	child.Ended = true
	x.Agent = "codex"
	x.handoff.Permission = permAsk
	x.Dir, _ = s.projects.Dir(DefaultID)
	x.State = "idle"
	x.StateAt = time.Now()
	x.Transcript = filepath.Join(codexHome(), "sessions", "x.jsonl")
	os.MkdirAll(filepath.Dir(x.Transcript), 0700)
	os.WriteFile(x.Transcript, []byte(meterEvent+"\n"), 0600)
	req := httptest.NewRequest("GET", "/?draft=1", nil)
	req.SetPathValue("id", x.ID)
	w := httptest.NewRecorder()
	s.contextMeter(w, req)
	var data struct{ Revision, Note string }
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Note != "" || data.Revision == "" {
		t.Fatal(w.Body.String())
	}
	post := func(rev string, confirmed bool) int {
		b, _ := json.Marshal(map[string]any{"revision": rev, "confirmed": confirmed})
		r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
		r.SetPathValue("id", x.ID)
		rec := httptest.NewRecorder()
		s.contextTransfer(rec, r)
		return rec.Code
	}
	ft := x.term.(*fakeTerm)
	if post(data.Revision, false) != 400 || post("stale", true) != 409 {
		t.Fatal("확인·상태 검사")
	}
	for _, flag := range []*bool{&x.initPending, &x.shelving, &x.requestLife.Request} {
		*flag = true
		if post(data.Revision, true) != 409 {
			t.Fatal("준비 전 인계")
		}
		*flag = false
	}
	if ft.String() != "" {
		t.Fatal("확인 전 입력")
	}
	if post(data.Revision, true) != 200 || post(data.Revision, true) != 409 || strings.Count(ft.String(), "railpunch_handoff") != 1 || x.handoffPending || s.get(x.ID) == nil {
		t.Fatal("중복 요청 또는 조기 보관")
	}
	if reason, bad := s.mcpHandoff(x, json.RawMessage(`{"note":"결정과 검증 결과, 다음 작업"}`)); bad {
		t.Fatal(reason)
	}
	next := s.get(x.handoff.Next)
	if next == nil || next.Agent != x.Agent || next.handoff.Permission != permAsk || !strings.Contains(next.Prompt, "결정과 검증 결과") {
		t.Fatal("인계 정보")
	}
	x.State = "idle"
	x.TaskLife.Turns++
	x.humanAt = time.Time{}
	s.finishHandoff(x)
	if s.get(x.ID) == nil {
		t.Fatal("새 세션 수신 전 보관")
	}
	if ok, err := next.typeInitPrompt(next.Prompt, time.Now()); !ok || err != nil {
		t.Fatalf("전달 실패 %v", err)
	}
	s.finishHandoff(x)
	if it, ok := s.shelf.get(x.ID); !ok || it.Summary != "결정과 검증 결과, 다음 작업" || s.get(x.ID) != nil {
		t.Fatalf("인계노트 보관 %q", it.Summary)
	}
}
func TestProjectUsage(t *testing.T) {
	rows := []liveUse{{Project: "a", Meter: meterData{Total: tokenCounts{Input: 10, Read: 4}}}, {Project: "a", Meter: meterData{Total: tokenCounts{Output: 3, Write: 2}}}, {Project: "a"}, {Project: "b", Meter: meterData{Total: tokenCounts{Input: 1}}}, {Project: "gone"}}
	a := projectUsage(rows, []Project{{ID: "a", Name: "same"}, {ID: "b", Name: "same"}})
	if len(a) != 3 || a[0].Sessions != 3 || a[0].Measured != 2 || a[0].Total != (tokenCounts{Input: 10, Read: 4, Output: 3, Write: 2}) || a[1].ID != "b" || a[2].Name != "gone" {
		t.Fatal(a)
	}
}

func TestAutoContextLimit(t *testing.T) {
	withStateRoot(t, t.TempDir())
	s, x, child, _ := handoffPair(t)
	x.Dir, _ = s.projects.Dir(DefaultID)
	x.State = "idle"
	x.handoff.Permission = permAsk
	x.GateState = "ok"
	ft := x.term.(*fakeTerm)
	set := func(enable, confirmed bool) int {
		b, _ := json.Marshal(map[string]any{"auto": enable, "limit": 5, "confirmed": confirmed, "instance": x.CreatedAt.UTC().Format(time.RFC3339Nano)})
		r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
		r.SetPathValue("id", x.ID)
		w := httptest.NewRecorder()
		s.contextTransfer(w, r)
		return w.Code
	}
	run := func(n int) { sn := x.snapshot(); s.tryAutoContext(x, &sn, meterData{Compactions: n, Tokens: 1000}) }
	x.State = "working"
	if !x.autoConfigurableLocked() {
		t.Fatal("작업 중에도 설정 가능해야 함")
	}
	if set(true, false) != 400 || set(true, true) != 200 {
		t.Fatal("설정 확인")
	}
	x.State = "idle"
	child.requestLife.Request = false // 검토 세션은 이동 불가
	run(5)
	child.Ended = true
	run(4)
	x.State = "working"
	run(6)
	x.State = "idle"
	x.Wait = &Wait{}
	run(6)
	x.Wait = nil
	x.humanAt = time.Now()
	run(6)
	x.humanAt = time.Time{}
	if set(false, false) != 200 {
		t.Fatal("해제")
	}
	run(6)
	if ft.String() != "" || set(true, true) != 200 {
		t.Fatal("조기 자동 인계")
	}
	run(5)
	if !x.contextRequested || !x.handoff.AutoTried {
		t.Fatal("압축 5회 미작동")
	}
	if _, bad := s.mcpHandoff(x, json.RawMessage(handoffInput)); bad {
		t.Fatal("자동 인계 실패")
	}
	next := s.get(x.handoff.Next)
	if next.handoff.Limit != 5 || !next.handoff.AutoContext || next.handoff.AutoTried {
		t.Fatal("설정 승계 실패")
	}
	x.State = "idle"
	x.handoffPending = false
	x.contextRequested = false
	x.humanAt = time.Time{}
	run(6)
	if strings.Count(ft.String(), "railpunch_handoff") != 1 {
		t.Fatal("중복 전송")
	}
}

func TestSessionLifetimeMarkers(t *testing.T) {
	var m transcriptMeter
	for _, record := range []string{`{"type":"compacted"}`, `{"type":"event_msg","payload":{"type":"context_compacted"}}`, meterEvent, `{"type":"event_msg","payload":{"type":"context_compacted"}}`, `{"type":"compacted"}`} {
		m.consume("codex", []byte(record))
	}
	if m.data.Compactions != 2 || m.data.Total.Input != 390000 {
		t.Fatal(m.data)
	}
	var c transcriptMeter
	for range 3 {
		c.consume("claude", []byte(`{"type":"system","subtype":"compact_boundary"}`))
	}
	if c.data.Compactions != 3 || (taskHandoff{}).lifeLimit() != 3 || validLifeLimit(4) {
		t.Fatal(c.data)
	}
}
