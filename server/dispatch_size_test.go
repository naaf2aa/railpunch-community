package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// 감사 검토 ②·③: 맡긴 글로는 once도 꼼꼼하게도 되지 않는다. 단계는 role·railpunch_review·명시 lifetime으로만
var auditTexts = []string{
	// 재감사 반례
	"서버를 재시작해 줄 수 있어?", "왜 실패했는지 보고 이전 버전으로 되돌려 줘", "Where is the branch? MERGE it into main.",
	"PR 검토 좀 해 줄 수 있어?", "검토해 둔 파일이 어디 있어?",
	// 첫 감사 반례
	"이 버그 패치해 줄래?", "로그 파일 생성해 줄래?", "오류 재현돼? 되면 패치해 주세요", "Can you update the database schema?",
	"preview.ts 어디 있어?", "PR 검토 부탁드립니다",
}

func TestRequestTierIgnoresText(t *testing.T) {
	for _, c := range []struct {
		role string
		once bool
		want string
	}{
		{"검토 담당", false, "thorough"}, {"리뷰 담당", false, "thorough"}, {"감사자", false, "thorough"}, {"reviewer", false, "thorough"}, {"Auditor", false, "thorough"},
		{"검토 담당", true, "thorough"},                                   // 검토 역할이 once보다 앞선다
		{"reviewers", false, "normal"}, {"auditors", false, "normal"}, // 정한 목록 전체 일치만(감사 검토 ④)
		{"조사 담당", false, "normal"}, {"코드 검토와 수정 담당", false, "normal"}, {"", true, "fast"}, {"", false, "normal"},
	} {
		if got := requestTier(c.role, c.once); got != c.want {
			t.Errorf("requestTier(%q, %v) = %s", c.role, c.once, got)
		}
	}
}

func TestRequestNoTextJudgement(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	s, _, calls := chromeSrv(t)
	parent := &Session{ID: "p", Project: DefaultID, Agent: "claude", CreatedBy: "mac"}
	req := func(body string) (string, *Session, []string) {
		t.Helper()
		n := len(*calls)
		msg, isErr := s.mcpAgents(parent, "railpunch_request", []byte(body))
		if isErr || len(*calls) != n+1 {
			t.Fatalf("발권 실패: %v %q", isErr, msg)
		}
		c := (*calls)[n]
		x := s.get(c.id)
		sn := x.snapshot()
		x.mu.Lock()
		x.Exited = true // 맡긴 세션 6개 한도에 걸리지 않게(상태는 위 sn으로 본다)
		x.mu.Unlock()
		return msg, &sn, c.args
	}
	for _, text := range auditTexts {
		b, _ := json.Marshal(map[string]string{"prompt": text})
		msg, x, args := req(string(b))
		if x.snapshot().requestLife.Once || strings.Contains(msg, "일회용") || slices.Contains(args, "--model") || slices.Contains(args, "--effort") || x.snapshot().Model != nil {
			t.Errorf("글로 단계·once가 정해짐 %q: %q %v", text, msg, args)
		}
	}
	// 명시 lifetime once → 빠르게(sonnet low)
	_, x, args := req(`{"prompt":"서버를 재시작해 줄 수 있어?","lifetime":"once"}`)
	if i := slices.Index(args, "--model"); !x.snapshot().requestLife.Once || i < 0 || args[i+1] != "sonnet" || !slices.Contains(args, "low") {
		t.Fatalf("once는 빠르게: %v", args)
	}
	_, x, _ = req(`{"prompt":"x","lifetime":"keep"}`)
	if x.snapshot().requestLife.Once {
		t.Fatal("keep인데 일회용")
	}
	// 명시한 모델이 once보다 이긴다
	_, _, args = req(`{"prompt":"x","lifetime":"once","model":"haiku"}`)
	if i := slices.Index(args, "--model"); i < 0 || args[i+1] != "haiku" || slices.Contains(args, "--effort") {
		t.Fatalf("명시 모델: %v", args)
	}
	if _, isErr := s.mcpAgents(parent, "railpunch_request", []byte(`{"prompt":"x","lifetime":"forever"}`)); !isErr {
		t.Fatal("모르는 lifetime을 받음")
	}
}

// 객실 차장(이지 비서)의 role 「검토 담당」은 꼼꼼하게, 다른 역할은 글에 「검토」가 있어도 기본
func TestEasyReviewRoleTier(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	s, _, calls := chromeSrv(t)
	if s.easy == nil || !s.easyOn {
		t.Skip("이 판에서 이지 모드가 꺼짐")
	}
	a := &Session{ID: "A-1", Project: DefaultID, Agent: "claude", Kind: easyKind, CreatedBy: "mac"}
	req := func(body string) []string {
		t.Helper()
		n := len(*calls)
		if msg, isErr := s.mcpAgents(a, "railpunch_request", []byte(body)); isErr || len(*calls) != n+1 {
			t.Fatalf("발권 실패: %v %q", isErr, msg)
		}
		return (*calls)[n].args
	}
	args := req(`{"prompt":"이 문서를 읽기만 하고 고칠 점을 알려 주세요","role":"검토 담당"}`)
	if i := slices.Index(args, "--model"); i < 0 || args[i+1] != "opus" || !slices.Contains(args, "high") {
		t.Fatalf("검토 담당은 opus high: %v", args)
	}
	args = req(`{"prompt":"PR 검토 좀 해 줄 수 있어?","role":"조사 담당"}`)
	if slices.Contains(args, "--model") || slices.Contains(args, "--effort") {
		t.Fatalf("글의 「검토」로 단계가 붙음: %v", args)
	}
}

func TestReviewTier(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	s, st, calls := chromeSrv(t)
	parent := &Session{ID: "p", Project: DefaultID, Agent: "codex", CreatedBy: "mac", Dir: t.TempDir()}
	review := func(body string) []string {
		t.Helper()
		n := len(*calls)
		if msg, isErr := s.mcpAgents(parent, "railpunch_review", []byte(body)); isErr || len(*calls) != n+1 {
			t.Fatalf("검토 실패: %v %q", isErr, msg)
		}
		return (*calls)[n].args
	}
	args := review(`{"mode":"work"}`) // codex 세션 → claude 검토자
	if i := slices.Index(args, "--model"); i < 0 || args[i+1] != "opus" || !slices.Contains(args, "high") {
		t.Fatalf("검토는 opus high: %v", args)
	}
	args = review(`{"mode":"work","agent":"codex"}`)
	if slices.Contains(args, "-m") || !strings.Contains(strings.Join(args, " "), `model_reasoning_effort="high"`) {
		t.Fatalf("Codex 검토는 high(모델 기본): %v", args)
	}
	args = review(`{"mode":"work","effort":"low"}`)
	if slices.Contains(args, "--model") || !slices.Contains(args, "low") || slices.Contains(args, "high") {
		t.Fatalf("명시 강도가 이김: %v", args)
	}
	// 설정의 꼼꼼하게 모델이 목록에 없으면 모델 없이(강도는 그대로)
	if err := os.WriteFile(filepath.Join(st, "dispatch.json"), []byte(`{"tiers":{"claude":{"thorough":{"model":"no-such-model","effort":"high"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	args = review(`{"mode":"work"}`)
	if slices.Contains(args, "--model") || slices.Contains(args, "no-such-model") || !slices.Contains(args, "high") {
		t.Fatalf("목록에 없는 모델은 에이전트 기본: %v", args)
	}
}

// 디스패처: 같은 과제를 이어갈 쉬는 세션이 여럿이면 대화가 짧은 쪽, 작은 새 일은 once
func TestDispatchPrefersShortSession(t *testing.T) {
	st := t.TempDir()
	withStateRoot(t, st)
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	add := func(id, ticket string, turns int, out time.Time) {
		x := &Session{ID: id, Project: DefaultID, Agent: "claude", State: "idle", GateState: "ok", CreatedAt: now, LastOut: out,
			Meta: json.RawMessage(`{"id":"` + ticket + `","text":"결제 화면 고치기"}`), TaskLife: TaskLifeView{Turns: turns}}
		s.mu.Lock()
		s.sessions[id] = x
		s.mu.Unlock()
	}
	add("R-1", "D-01", 60, now)                     // 긴 대화(최근)
	add("R-2", "D-02", 9, now.Add(-time.Minute))    // 같은 계보(R-1에서 넘겨받음), 짧은 대화
	add("R-3", "D-03", 1, now.Add(-time.Hour))      // 다른 과제
	add("R-4", "D-04", 1, now.Add(-2*time.Minute))  // 처음 요청 글만 같음(계보 아님): 더 짧아도 바꾸지 않는다(감사 ①)
	add("R-5", "D-05", 2, now.Add(-3*time.Minute))  // 같은 계보지만 만든 사람이 다름: 바꾸지 않는다
	add("R-6", "D-01", 30, now.Add(-4*time.Minute)) // 같은 번호의 다른 세대
	add("R-8", "D-08", 1, now.Add(-5*time.Minute))  // 지워진 옛 R-1에서 넘겨받은 세션: 처음 생성 시각이 달라 같은 계보가 아님(감사 검토 ①)
	s.mu.Lock()
	s.sessions["R-3"].Meta = json.RawMessage(`{"id":"D-03","text":"다른 일"}`)
	s.sessions["R-2"].TaskLife.ContinuedFrom = "R-1"
	s.sessions["R-2"].handoff.Sent = true // 인계 첫 지시를 받음
	s.sessions["R-2"].TaskLife.Origin = taskOrigin(s.sessions["R-1"])
	s.sessions["R-8"].TaskLife.ContinuedFrom = "R-1"
	s.sessions["R-8"].handoff.Sent = true // 인계는 끝남: 생성 시각(Origin)만으로 걸러지는지 본다
	s.sessions["R-8"].TaskLife.Origin = now.Add(-48 * time.Hour).UTC().Format(time.RFC3339Nano)
	s.sessions["R-5"].TaskLife.History = []string{"R-1"}
	for _, id := range []string{"R-1", "R-2", "R-3", "R-4", "R-6", "R-8"} {
		s.sessions[id].CreatedBy = "mac"
	}
	s.sessions["R-5"].CreatedBy = "phone-2"
	s.mu.Unlock()

	oldHas, oldRun := hasCLI, dispatchRun
	defer func() { hasCLI, dispatchRun = oldHas, oldRun }()
	hasCLI = func(p string) bool { return p == "claude" }
	var reuse, size, input, txt, extra string
	var during func() // 모델이 판단하는 동안 일어나는 일(시험용)
	sameTask := "true"
	dispatchRun = func(_ context.Context, _, _, _, _ string, _, in []byte) (json.RawMessage, error) {
		input = string(in)
		if during != nil {
			during()
		}
		sz := ""
		if size != "" {
			sz = `,"size":"` + size + `"`
		}
		same := `,"sameTask":` + sameTask
		if sameTask == "omit" {
			same = ""
		}
		return json.RawMessage(`{"tasks":[{"project":"` + DefaultID + `","text":"` + txt + `","reuse":"` + reuse + `"` + same + `,"clear":false,"why":"w","agent":"claude","agentWhy":"선호 에이전트"` + sz + extra + `}],"ask":""}`), nil
	}
	reuse, size, txt = "D-01", "work", "이어서"
	out, err := s.decide(context.Background(), "결제 화면 이어서 고쳐 줘", "claude", "")
	if err != nil {
		t.Fatal(err)
	}
	if tk := out.Tasks[0]; tk.Reuse != "D-02" || tk.Size != "work" || tk.Lifetime != "" {
		t.Fatalf("같은 계보의 짧은 세션 우선: %+v", tk)
	}
	// 짧은 계보 세션이 없으면(R-2가 쉬지 않음) 같은 글의 더 짧은 R-4, 만든 사람이 다른 R-5, 다시 발급된 번호를 이은 R-8로 가지 않는다
	s.mu.Lock()
	s.sessions["R-2"].State = "working"
	s.mu.Unlock()
	out, _ = s.decide(context.Background(), "결제 화면 이어서 고쳐 줘", "claude", "")
	if tk := out.Tasks[0]; tk.Reuse != "D-01" {
		t.Fatalf("계보 밖이나 다른 사람 세션으로 바꿈: %+v", tk)
	}
	s.mu.Lock()
	s.sessions["R-2"].State = "idle"
	s.mu.Unlock()
	if !strings.Contains(input, `"conv"`) || !strings.Contains(input, `"turns": 60`) {
		t.Fatalf("대화 크기를 판단 재료에 싣지 않음: %s", input)
	}
	// 다른 과제는 짧아도 끼어들지 않는다
	reuse = "D-03"
	out, _ = s.decide(context.Background(), "다른 일 이어서", "claude", "")
	if out.Tasks[0].Reuse != "D-03" {
		t.Fatalf("다른 과제 세션이 바뀜: %+v", out.Tasks[0])
	}
	// 디스패처가 small이라 하면 새 일에 once, 판단이 비면 글이 짧은 질문이어도 work(서버는 글로 정하지 않음)
	reuse, sameTask, size, txt = "", "false", "small", "이 함수 어디서 불리나요?"
	out, _ = s.decide(context.Background(), "이 함수 어디서 불리나요?", "claude", "")
	if tk := out.Tasks[0]; tk.Size != "small" || tk.Lifetime != "once" {
		t.Fatalf("작은 새 일: %+v", tk)
	}
	size = ""
	out, _ = s.decide(context.Background(), "이 함수 어디서 불리나요?", "claude", "")
	if tk := out.Tasks[0]; tk.Size != "work" || tk.Lifetime != "" {
		t.Fatalf("판단이 없으면 work: %+v", tk)
	}
	size = "work"
	out, _ = s.decide(context.Background(), "결제 모듈 새로 구현", "claude", "")
	if tk := out.Tasks[0]; tk.Size != "work" || tk.Lifetime != "" {
		t.Fatalf("큰 일은 once 아님: %+v", tk)
	}
	// 감사 검토 ①: 모델이 준 lifetime은 버린다(work에 once, 다시 쓰는 세션에 once)
	extra = `,"lifetime":"once"`
	out, _ = s.decide(context.Background(), "결제 모듈 새로 구현", "claude", "")
	if tk := out.Tasks[0]; tk.Lifetime != "" {
		t.Fatalf("work인데 모델의 once를 통과시킴: %+v", tk)
	}
	reuse, sameTask, size, txt = "D-03", "true", "small", "다른 일 이어서"
	out, _ = s.decide(context.Background(), "다른 일 이어서", "claude", "")
	if tk := out.Tasks[0]; tk.Reuse != "D-03" || tk.Lifetime != "" {
		t.Fatalf("다시 쓰는 세션에 once: %+v", tk)
	}
	extra = ""
	// 감사 검토 ②: 맡긴 자식이 일하는 부모는 짧은 세션 교체 후보에서도, 원래 reuse 후보에서도 빠진다
	s.mu.Lock()
	s.sessions["C-1"] = &Session{ID: "C-1", Project: DefaultID, Agent: "claude", State: "working", ReplyTo: "R-2", Depth: 1, CreatedAt: now, LastOut: now,
		Meta: json.RawMessage(`{"id":"C-1","text":"자식 일"}`)}
	s.mu.Unlock()
	reuse, size, txt = "D-01", "work", "이어서"
	out, _ = s.decide(context.Background(), "결제 화면 이어서 고쳐 줘", "claude", "")
	if tk := out.Tasks[0]; tk.Reuse != "D-01" {
		t.Fatalf("자식이 일하는 R-2로 바꿈: %+v", tk)
	}
	reuse = "D-02"
	out, _ = s.decide(context.Background(), "결제 화면 이어서 고쳐 줘", "claude", "")
	if tk := out.Tasks[0]; tk.Reuse != "" {
		t.Fatalf("자식이 일하는 R-2를 다시 씀: %+v", tk)
	}
	// 자식이 사람 답을 기다려도 일하는 중으로 본다
	s.mu.Lock()
	s.sessions["C-1"].State = "waiting"
	s.mu.Unlock()
	reuse = "D-01"
	out, _ = s.decide(context.Background(), "결제 화면 이어서 고쳐 줘", "claude", "")
	if tk := out.Tasks[0]; tk.Reuse != "D-01" {
		t.Fatalf("답 기다리는 자식의 부모 R-2로 바꿈: %+v", tk)
	}
	// 자식이 쉬면 다시 후보(결과가 아직 안 돌아왔어도, dispatch_reuse_test R-14와 같은 기준)
	s.mu.Lock()
	s.sessions["C-1"].State = "idle"
	s.mu.Unlock()
	reuse = "D-01"
	out, _ = s.decide(context.Background(), "결제 화면 이어서 고쳐 줘", "claude", "")
	if tk := out.Tasks[0]; tk.Reuse != "D-02" {
		t.Fatalf("자식이 끝난 뒤 R-2가 후보로 돌아오지 않음: %+v", tk)
	}
	setChild := func(f func(c *Session)) {
		s.mu.Lock()
		c := s.sessions["C-1"]
		s.mu.Unlock()
		c.mu.Lock()
		f(c)
		c.mu.Unlock()
	}
	// 감사 검토 ②: 자식이 쉬어도 열린 질문(railpunch_ask)이나 대기(Wait)가 있으면 바쁘다
	for name, f := range map[string]func(c *Session){
		"열린 질문": func(c *Session) { c.Ask = &SessionAsk{ID: "q1", Question: "어느 쪽?", At: now} },
		"대기":    func(c *Session) { c.Wait = &Wait{Kind: "permission"} },
	} {
		setChild(f)
		reuse = "D-01"
		if tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]; tk.Reuse != "D-01" {
			t.Fatalf("%s 자식의 부모 R-2로 바꿈: %+v", name, tk)
		}
		reuse = "D-02"
		if tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]; tk.Reuse != "" {
			t.Fatalf("%s 자식의 부모 R-2를 다시 씀: %+v", name, tk)
		}
		setChild(func(c *Session) { c.Ask, c.Wait = nil, nil })
	}
	// 감사 검토 ③: 판단하는 동안 자식이 일을 시작하면 교체 후보에서도, 원래 후보에서도 빠진다(새 세션으로)
	during = func() { setChild(func(c *Session) { c.State = "working" }) }
	reuse = "D-01"
	if tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]; tk.Reuse != "D-01" {
		t.Fatalf("판단 중 자식이 일을 시작한 R-2로 바꿈: %+v", tk)
	}
	setChild(func(c *Session) { c.State = "idle" })
	reuse, size = "D-02", "small"
	if tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]; tk.Reuse != "" || tk.Lifetime != "" {
		t.Fatalf("판단 중 자식이 일을 시작한 R-2를 다시 씀(또는 후속에 once): %+v", tk)
	}
	during = nil
	setChild(func(c *Session) { c.State = "idle" })
	// 감사 검토 ①: 판단하는 동안 후보 자신이 바뀌면(사람이 침·걸린 메시지·열린 질문·일 시작) 같은 재사용 검사로 다시 거른다
	setSess := func(id string, f func(x *Session)) {
		s.mu.Lock()
		x := s.sessions[id]
		s.mu.Unlock()
		x.mu.Lock()
		f(x)
		x.mu.Unlock()
	}
	for name, f := range map[string]func(x *Session){
		"사람이 침":    func(x *Session) { x.humanAny = time.Now() },
		"걸린 메시지":   func(x *Session) { x.Pending = []PendingMsg{{ID: "m1", Text: "x"}} },
		"열린 질문":    func(x *Session) { x.Ask = &SessionAsk{ID: "q", Question: "?", At: now} },
		"일 시작":     func(x *Session) { x.State = "working" },
		"관문 확인 풀림": func(x *Session) { x.GateState = "" },
	} {
		clean := func(x *Session) {
			x.humanAny, x.Pending, x.Ask, x.State, x.GateState = time.Time{}, nil, nil, "idle", "ok"
		}
		// 원래 후보 R-1이 바뀜 → 새 세션
		during = func() { setSess("R-1", f) }
		reuse, size = "D-01", "work"
		if tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]; tk.Reuse != "" {
			t.Fatalf("%s: 판단 중 바뀐 원래 후보를 다시 씀: %+v", name, tk)
		}
		setSess("R-1", clean)
		// 교체 후보 R-2가 바뀜 → 교체하지 않음
		during = func() { setSess("R-2", f) }
		if tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]; tk.Reuse != "D-01" {
			t.Fatalf("%s: 판단 중 바뀐 교체 후보로 바꿈: %+v", name, tk)
		}
		setSess("R-2", clean)
	}
	// 감사 검토 ③: 판단하는 동안 세션이 지워지고 같은 번호로 새 세션이 열리면(생성 시각까지 같아도) 다른 세션으로 본다
	reopen := func(id string) func() {
		return func() {
			s.mu.Lock()
			old := s.sessions[id]
			cp := &Session{ID: old.ID, Project: old.Project, Agent: old.Agent, State: "idle", GateState: "ok", CreatedAt: old.CreatedAt, LastOut: old.LastOut,
				Meta: old.Meta, CreatedBy: old.CreatedBy, TaskLife: old.TaskLife}
			s.sessions[id] = cp
			s.mu.Unlock()
		}
	}
	for _, id := range []string{"R-1", "R-2"} {
		s.mu.Lock()
		orig := s.sessions[id]
		s.mu.Unlock()
		during = reopen(id)
		reuse, size = "D-01", "work"
		tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]
		if id == "R-1" && tk.Reuse != "" {
			t.Fatalf("다시 열린 원래 후보 R-1을 씀: %+v", tk)
		}
		if id == "R-2" && tk.Reuse != "D-01" {
			t.Fatalf("다시 열린 교체 후보 R-2로 바꿈: %+v", tk)
		}
		s.mu.Lock()
		s.sessions[id] = orig
		s.mu.Unlock()
	}
	during = nil
	// 감사 검토 ①: 인계 첫 지시를 받지 못했거나 실패한 세션은 같은 계보여도 후보가 아니다(교체·직접 재사용 모두)
	for name, f := range map[string]func(x *Session){
		"첫 지시 실패":   func(x *Session) { x.handoff.Failed = true },
		"첫 지시 전":    func(x *Session) { x.handoff.Sent = false },
		"첫 지시 넣는 중": func(x *Session) { x.initPending = true },
		"인계 보내는 중":  func(x *Session) { x.handoffPending = true }, // 감사 검토 ①
	} {
		setSess("R-2", f)
		reuse, size = "D-01", "work"
		if tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]; tk.Reuse != "D-01" {
			t.Fatalf("%s: 인계가 끝나지 않은 R-2로 바꿈: %+v", name, tk)
		}
		// 감사 검토: 판단 재료에도 쉬는 중(idle)이 아니라 인계 중(handoff)으로 싣는다
		var mat struct {
			Sessions []struct{ Ticket, State string }
		}
		_ = json.Unmarshal([]byte(input), &mat)
		found := false
		for _, m := range mat.Sessions {
			if m.Ticket == "D-02" {
				found = true
				if m.State != "handoff" {
					t.Fatalf("%s: 판단 재료의 R-2 상태 %q", name, m.State)
				}
			}
		}
		if !found {
			t.Fatalf("%s: 판단 재료에서 R-2를 찾지 못함: %s", name, input)
		}
		reuse = "D-02"
		if tk := mustDecide(t, s, "결제 화면 이어서 고쳐 줘").Tasks[0]; tk.Reuse != "" {
			t.Fatalf("%s: 인계가 끝나지 않은 R-2를 다시 씀: %+v", name, tk)
		}
		setSess("R-2", func(x *Session) {
			x.handoff.Failed, x.handoff.Sent, x.initPending, x.handoffPending = false, true, false, false
		})
	}
	// 감사 검토 ②: once는 sameTask:false를 밝힌 새 과제에만. 빠짐·null·clear로 꺼진 후속은 아니다
	reuse, size = "", "small"
	for _, c := range []struct{ same, extra, want string }{
		{"false", "", "once"}, {"omit", "", ""}, {"null", "", ""}, {"true", `,"clear":true`, ""},
	} {
		sameTask, extra = c.same, c.extra
		if tk := mustDecide(t, s, "이 함수 어디서 불리나요?").Tasks[0]; tk.Lifetime != c.want {
			t.Fatalf("sameTask %s%s: lifetime %q", c.same, c.extra, tk.Lifetime)
		}
	}
	sameTask, extra = "true", ""
	// 감사 검토 ④: 후속 과제(sameTask)가 단계가 맞지 않아 재사용을 거절당해도 once를 붙이지 않는다
	reuse, size = "D-01", "small"
	out, err = s.decide(context.Background(), "결제 화면 이어서 고쳐 줘", "claude", "fast")
	if err != nil {
		t.Fatal(err)
	}
	if tk := out.Tasks[0]; tk.Reuse != "" || tk.Lifetime != "" {
		t.Fatalf("거절된 후속 과제에 once: %+v", tk)
	}
}

func mustDecide(t *testing.T, s *Server, text string) *dispatchOut {
	t.Helper()
	out, err := s.decide(context.Background(), text, "claude", "")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// 감사 검토 ①: 상태를 잰 뒤 권한 창(waiting)이 뜨면 본문도 넣지 않는다(첫 쓰기 직전 재검사)
func TestPasteRechecksBeforeFirstWrite(t *testing.T) {
	term := &fakeTerm{}
	x := &Session{ID: "R-1", Project: DefaultID, Agent: "claude", State: "idle", GateState: "ok", StateAt: time.Now(),
		subs: map[chan struct{}]struct{}{}, cols: 100, rows: 30, term: term}
	stamp, err := x.pasteState(false)
	if err != nil {
		t.Fatal(err)
	}
	x.mu.Lock()
	x.State, x.StateAt = "waiting", time.Now() // 훅이 권한 창을 띄움
	x.mu.Unlock()
	if err := x.pasteAndSubmit("본문", stamp, false); !errors.Is(err, errWaiting) || errors.Is(err, errStaged) {
		t.Fatalf("오류 %v", err)
	}
	if got := term.String(); got != "" {
		t.Fatalf("권한 창 위에 본문이 들어감: %q", got)
	}
	// 차례가 바뀌기만 해도(같은 상태, 다른 시각) 넣지 않는다
	x.mu.Lock()
	x.State = "idle"
	x.mu.Unlock()
	stamp, _ = x.pasteState(false)
	x.mu.Lock()
	x.StateAt = time.Now().Add(time.Second)
	x.mu.Unlock()
	if err := x.pasteAndSubmit("본문", stamp, false); !errors.Is(err, errWaiting) || term.String() != "" {
		t.Fatalf("새 차례에 본문이 들어감: %v %q", err, term.String())
	}
}

// 넘기기 권고: 대화 길이 단계마다 한 번만
func TestHandoffAdviceOncePerStage(t *testing.T) {
	s, _, _ := chromeSrv(t)
	x := &Session{ID: "R-1", Project: DefaultID, Agent: "claude", TaskLife: TaskLifeView{Turns: 10}}
	if out := s.withAdvice(x, "ok", false); out != "ok" {
		t.Fatalf("짧은 대화에 권고: %q", out)
	}
	x.TaskLife.Turns = 45
	if out := s.withAdvice(x, "ok", true); out != "ok" {
		t.Fatal("오류 결과에 권고를 붙임")
	}
	out := s.withAdvice(x, "ok", false)
	if !strings.Contains(out, "railpunch_handoff") || !strings.Contains(out, "대화가 길어졌습니다") {
		t.Fatalf("1단계 권고 없음: %q", out)
	}
	if out := s.withAdvice(x, "ok", false); out != "ok" {
		t.Fatalf("같은 단계를 다시 권함: %q", out)
	}
	x.TaskLife.Turns = 90
	if out := s.withAdvice(x, "ok", false); !strings.Contains(out, "많이 길어졌습니다") {
		t.Fatalf("2단계 권고 없음: %q", out)
	}
	if out := s.withAdvice(x, "ok", false); out != "ok" {
		t.Fatalf("2단계를 다시 권함: %q", out)
	}
	// 일회용·이지 비서·맡긴 세션의 자식(깊이 2)에는 권하지 않는다
	for _, y := range []*Session{
		{ID: "R-2", Agent: "claude", TaskLife: TaskLifeView{Turns: 90}, requestLife: requestLife{Request: true, Once: true}, ReplyTo: "p", Depth: 1},
		{ID: "R-3", Agent: "claude", TaskLife: TaskLifeView{Turns: 90}, Kind: easyKind},
		{ID: "R-4", Agent: "claude", TaskLife: TaskLifeView{Turns: 90}, requestLife: requestLife{Request: true}, ReplyTo: "p", Depth: 2},
	} {
		if out := s.withAdvice(y, "ok", false); out != "ok" {
			t.Fatalf("%s에 권고: %q", y.ID, out)
		}
	}
	if (convInfo{Compactions: 1}).adviceStage() != 1 || (convInfo{Tokens: contextTarget}).adviceStage() != 2 || (convInfo{OutBytes: 7 << 20}).adviceStage() != 1 {
		t.Fatal("단계 기준")
	}
}

// 감사 검토 ③: 같은 세션에 동시에 결과·메시지가 와도 권고는 단계마다 한 번만, 붙이지 못하면 예약을 푼다
func TestHandoffAdviceParallel(t *testing.T) {
	s, _, _ := chromeSrv(t)
	x := &Session{ID: "R-1", Project: DefaultID, Agent: "claude", TaskLife: TaskLifeView{Turns: 45}}
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := 0
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if out := s.withAdvice(x, "ok", false); out != "ok" {
				mu.Lock()
				got++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if got != 1 {
		t.Fatalf("권고가 %d번 붙음", got)
	}
	// 붙이지 못한 예약(메시지 넣기 실패)은 풀려서 다음에 다시 권한다
	y := &Session{ID: "R-2", Project: DefaultID, Agent: "claude", TaskLife: TaskLifeView{Turns: 45}}
	line, done := s.handoffAdvice(y)
	if line == "" {
		t.Fatal("권고 없음")
	}
	if again, _ := s.handoffAdvice(y); again != "" {
		t.Fatal("예약 중인 단계를 또 권함")
	}
	done(false)
	if out := s.withAdvice(y, "ok", false); out == "ok" {
		t.Fatal("푼 예약이 다시 권해지지 않음")
	}
	if out := s.withAdvice(y, "ok", false); out != "ok" {
		t.Fatal("같은 단계를 다시 권함")
	}
}

// 감사 검토 ①: 넘겨준 세션 번호(ContinuedFrom)는 그 세션이 지워진 뒤에도 새 번호로 다시 내주지 않는다
func TestContinuedFromIDNotReissued(t *testing.T) {
	s, _, _ := chromeSrv(t)
	s.mu.Lock()
	s.sessions["R-08"] = &Session{ID: "R-08", Project: DefaultID, Agent: "claude", TaskLife: TaskLifeView{ContinuedFrom: "R-07"}}
	s.sessions["R-09"] = &Session{ID: "R-09", Project: DefaultID, Agent: "claude"}
	s.sessions["R-09"].handoff.Source = "R-05"
	s.mu.Unlock()
	if id := s.reserveSessionID("R-07"); id == "R-07" {
		t.Fatal("넘겨준 세션 번호를 다시 내줌")
	}
	if id := s.reserveSessionID("R-05"); id == "R-05" {
		t.Fatal("handoff.source 번호를 다시 내줌")
	}
	if id := s.reserveSessionID("R-20"); id != "R-20" {
		t.Fatalf("빈 번호를 못 받음: %s", id)
	}
}

// 감사 검토 ④: 붙여넣기(첫 쓰기)부터 실패하면 권고 예약을 풀고, 입력 줄에 올라간 뒤 Enter만 실패하면 둔다
func TestAdviceUndoOnPasteWriteFail(t *testing.T) {
	if !errors.Is(errPasteWrite, errStaged) || !errors.Is(errPasteWrite, errWaiting) || errors.Is(errStaged, errPasteWrite) || errPasteWrite.Error() != errStaged.Error() {
		t.Fatal("errPasteWrite 모양")
	}
	s, _, _ := chromeSrv(t)
	for _, c := range []struct {
		name     string
		term     *failTerm
		advised  int
		wantErr  error
		notWrite bool
	}{
		{"첫 쓰기 실패", &failTerm{failAt: 1}, 0, errPasteWrite, true},
		{"Enter 실패", &failTerm{failAt: 2}, 1, errStaged, false},
	} {
		x := &Session{ID: "R-1", Project: DefaultID, Agent: "claude", State: "idle", GateState: "ok", TaskLife: TaskLifeView{Turns: 45},
			subs: map[chan struct{}]struct{}{}, cols: 100, rows: 30, term: c.term}
		s.mu.Lock()
		s.sessions[x.ID] = x
		s.mu.Unlock()
		err := s.deliverNow(x, PendingMsg{ID: "m-" + c.name, From: "R-2", Text: "안녕", At: time.Now()}, false)
		if !errors.Is(err, c.wantErr) || errors.Is(err, errPasteWrite) != c.notWrite {
			t.Fatalf("%s: 오류 %v", c.name, err)
		}
		x.mu.Lock()
		got := x.handoff.Advised
		x.mu.Unlock()
		if got != c.advised {
			t.Fatalf("%s: 권고 단계 %d(바람 %d)", c.name, got, c.advised)
		}
	}
}

// failTerm: failAt번째 쓰기를 실패시킨다(1부터).
type failTerm struct {
	fakeTerm
	n, failAt int
}

func (f *failTerm) Write(p []byte) (int, error) {
	f.mu.Lock()
	f.n++
	n := f.n
	f.mu.Unlock()
	if n == f.failAt {
		return 0, errors.New("쓰기 실패(시험)")
	}
	return f.fakeTerm.Write(p)
}

// 감사 검토 ③: 이전 판에서 줄에 선 요청(tier 없음)은 열 때 카드 역할로 단계를 다시 고른다
func TestQueuedTier(t *testing.T) {
	if got := queuedTier(easyReq{Project: DefaultID, Prompt: "x", Agent: "claude"}, "검토 담당"); got != "thorough" {
		t.Fatalf("옛 줄의 검토 담당: %q", got)
	}
	if got := queuedTier(easyReq{Prompt: "x", Agent: "claude"}, "조사 담당"); got != "normal" {
		t.Fatalf("옛 줄의 다른 역할: %q", got)
	}
	if got := queuedTier(easyReq{Prompt: "x", Agent: "claude", Tier: "fast"}, "검토 담당"); got != "fast" {
		t.Fatalf("저장된 단계를 덮음: %q", got)
	}
	// 옛 줄 파일 모양(tier 칸 없음)을 읽어도 같다
	var req easyReq
	if err := json.Unmarshal([]byte(`{"project":"default","prompt":"x","agent":"codex"}`), &req); err != nil || queuedTier(req, "reviewer") != "thorough" {
		t.Fatalf("옛 줄 파일: %+v %v", req, err)
	}
}

// 감사 검토 ④·검토 ④: 예약 두 개가 어떤 순서로 실패해도 처음 값으로, 저장 칸(Advised)에는 전달이 끝난 단계만
func TestAdviceReserveCommit(t *testing.T) {
	s, _, _ := chromeSrv(t)
	reserve2 := func() (*Session, func(bool), func(bool)) {
		x := &Session{ID: "R-1", Project: DefaultID, Agent: "claude", TaskLife: TaskLifeView{Turns: 45}}
		l1, d1 := s.handoffAdvice(x)
		x.TaskLife.Turns = 90
		l2, d2 := s.handoffAdvice(x)
		if l1 == "" || l2 == "" || x.handoff.Advised != 0 || len(x.adviceHeld) != 2 {
			t.Fatalf("예약: %q %q advised=%d held=%v", l1, l2, x.handoff.Advised, x.adviceHeld)
		}
		return x, d1, d2
	}
	x, d1, d2 := reserve2()
	d1(false)
	d2(false)
	if x.handoff.Advised != 0 || len(x.adviceHeld) != 0 {
		t.Fatalf("1→2 순서 실패: %d %v", x.handoff.Advised, x.adviceHeld)
	}
	x, d1, d2 = reserve2()
	d2(false)
	d1(false)
	if x.handoff.Advised != 0 || len(x.adviceHeld) != 0 {
		t.Fatalf("2→1 순서 실패: %d", x.handoff.Advised)
	}
	x, d1, d2 = reserve2()
	d2(false)
	d1(true)
	if x.handoff.Advised != 1 {
		t.Fatalf("1만 전달: %d", x.handoff.Advised)
	}
	x, d1, d2 = reserve2()
	d1(false)
	d2(true)
	d2(false) // 두 번 불러도 한 번만
	if x.handoff.Advised != 2 || len(x.adviceHeld) != 0 {
		t.Fatalf("2만 전달: %d %v", x.handoff.Advised, x.adviceHeld)
	}
	// 예약 중에 서버가 다시 켜짐: 저장하는 handoff에는 예약이 없어 다음 기회에 다시 권한다
	x = &Session{ID: "R-1", Project: DefaultID, Agent: "claude", TaskLife: TaskLifeView{Turns: 45}}
	if l, _ := s.handoffAdvice(x); l == "" {
		t.Fatal("권고 없음")
	}
	b, _ := json.Marshal(x.handoff)
	var saved taskHandoff
	_ = json.Unmarshal(b, &saved)
	if saved.Advised != 0 {
		t.Fatalf("진행 중인 예약이 저장됨: %s", b)
	}
	restarted := &Session{ID: "R-1", Project: DefaultID, Agent: "claude", TaskLife: TaskLifeView{Turns: 45}, handoff: saved}
	if out := s.withAdvice(restarted, "ok", false); out == "ok" {
		t.Fatal("재시작 뒤 다시 권하지 않음")
	}
	if restarted.handoff.Advised != 1 {
		t.Fatalf("전달 뒤 저장 칸: %d", restarted.handoff.Advised)
	}
}

// withAdvice: 시험용. MCP 결과처럼 권고를 붙이고 곧바로 전달 끝으로 기록한다(오류 결과에는 붙이지 않음).
func (s *Server) withAdvice(me *Session, text string, isErr bool) string {
	if isErr {
		return text
	}
	line, done := s.handoffAdvice(me)
	done(line != "")
	return text + line
}

// 감사 검토 ②: MCP 결과의 권고는 응답을 쓰고 내보낸 뒤에만 전달 끝으로 기록한다. 쓰기에 실패하면 예약만 풀린다
func TestMCPAdviceCommitAfterWrite(t *testing.T) {
	s, _, _ := chromeSrv(t)
	x := &Session{ID: "R-1", Project: DefaultID, Agent: "claude", TaskLife: TaskLifeView{Turns: 45}, hookToken: "tok"}
	s.mu.Lock()
	s.sessions[x.ID] = x
	s.mu.Unlock()
	lang := ""
	call := func(w http.ResponseWriter) {
		r := httptest.NewRequest("POST", "/mcp/R-1", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"railpunch_sessions","arguments":{}}}`))
		r.SetPathValue("id", "R-1")
		r.Header.Set("Authorization", "Bearer tok")
		if lang != "" {
			r.Header.Set("X-Lang", lang)
		}
		i18nErrors(http.HandlerFunc(s.mcp)).ServeHTTP(w, r) // 운영과 같이 오류 번역 미들웨어를 거친다
	}
	call(&brokenWriter{h: http.Header{}})
	x.mu.Lock()
	advised, held := x.handoff.Advised, len(x.adviceHeld)
	x.mu.Unlock()
	if advised != 0 || held != 0 {
		t.Fatalf("쓰기 실패인데 전달로 기록: advised=%d held=%d", advised, held)
	}
	rec := httptest.NewRecorder()
	call(rec)
	x.mu.Lock()
	advised, held = x.handoff.Advised, len(x.adviceHeld)
	x.mu.Unlock()
	if !strings.Contains(rec.Body.String(), "railpunch_handoff") || advised != 1 || held != 0 {
		t.Fatalf("응답 뒤 기록: advised=%d held=%d %s", advised, held, rec.Body)
	}
	// 감사 검토 ②: X-Lang en(errWriter로 감싼 경로)에서도 안쪽 내보내기 오류가 넘어와 기록하지 않는다
	lang = "en"
	x.mu.Lock()
	x.handoff.Advised, x.TaskLife.Turns = 0, 45
	x.mu.Unlock()
	call(&flushFailWriter{ResponseRecorder: httptest.NewRecorder()})
	x.mu.Lock()
	advised, held = x.handoff.Advised, len(x.adviceHeld)
	x.mu.Unlock()
	if advised != 0 || held != 0 {
		t.Fatalf("en: 내보내기 실패인데 전달로 기록: advised=%d held=%d", advised, held)
	}
	rec = httptest.NewRecorder()
	call(rec)
	x.mu.Lock()
	advised = x.handoff.Advised
	x.mu.Unlock()
	if advised != 1 || !strings.Contains(rec.Body.String(), "railpunch_handoff") {
		t.Fatalf("en: 응답 뒤 기록: advised=%d %s", advised, rec.Body)
	}
}

// flushFailWriter: 쓰기는 되지만 내보내기(FlushError)가 실패한다(연결 끊김 흉내).
type flushFailWriter struct{ *httptest.ResponseRecorder }

func (f *flushFailWriter) FlushError() error { return errors.New("내보내기 실패(시험)") }

type brokenWriter struct{ h http.Header }

func (b *brokenWriter) Header() http.Header       { return b.h }
func (b *brokenWriter) Write([]byte) (int, error) { return 0, errors.New("끊김(시험)") }
func (b *brokenWriter) WriteHeader(int)           {}
