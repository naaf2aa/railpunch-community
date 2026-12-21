package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestActKind(t *testing.T) {
	for tool, want := range map[string]string{
		"WebSearch": "web", "WebFetch": "web", "web_search": "web", "mcp__claude-in-chrome__navigate": "web",
		"Read": "read", "Grep": "read", "Write": "write", "Edit": "write", "apply_patch": "write",
		"Bash": "run", "exec_command": "run", "Task": "agent", "mcp__railpunch__railpunch_send": "tool",
		"TodoWrite": "", "update_plan": "", "": "", "Something": "tool",
	} {
		if got := actKind(tool); got != want {
			t.Errorf("%q → %q, want %q", tool, got, want)
		}
	}
}

// 맡긴 일이 몇 분씩 말이 없어도 카드에 서버 진행 줄(마지막 도구 종류·할 일 진척)이 뜬다. 할 일 도구는 종류를 바꾸지 않는다.
func TestEasyCardAct(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"진달래꽃 조사","agent":"codex"}`)); bad {
		t.Fatal(out)
	}
	c := s.easy.st.Cards[0]
	child := s.get(c.Ticket)
	view := func() easyCardView {
		s.easy.mu.Lock()
		defer s.easy.mu.Unlock()
		return s.easyViewLocked(c)
	}
	child.mu.Lock()
	child.State = "working"
	child.mu.Unlock()
	if v := view(); v.Act != nil {
		t.Fatalf("도구 전인데 진행 줄 %+v", v.Act)
	}
	child.mu.Lock()
	child.noteToolUseLocked("web_search", nil, time.Now())
	child.noteToolUseLocked("update_plan", json.RawMessage(`{"plan":[{"step":"조사","status":"completed"},{"step":"쓰기","status":"in_progress"}]}`), time.Now())
	child.mu.Unlock()
	v := view()
	if v.Act == nil || v.Act.Kind != "web" || v.Act.Done != 1 || v.Act.Total != 2 {
		t.Fatalf("진행 줄 %+v", v.Act)
	}
	if child.snapshot().firstActAt.IsZero() {
		t.Fatal("첫 도구 시각 없음")
	}
	// 후속 차례: 지난 차례의 할 일 진척은 붙이지 않는다(감사 R6N0 ⑤)
	child.mu.Lock()
	child.turnNo++
	child.act, child.todosLive = "", false // UserPromptSubmit 흉내(hooks.go)
	child.noteToolUseLocked("Read", nil, time.Now())
	child.mu.Unlock()
	if v := view(); v.Act == nil || v.Act.Kind != "read" || v.Act.Total != 0 {
		t.Fatalf("후속 차례 진행 줄 %+v", v.Act)
	}
	child.mu.Lock()
	child.State = "idle"
	child.mu.Unlock()
	if v := view(); v.Act != nil {
		t.Fatalf("쉬는 중인데 진행 줄 %+v", v.Act)
	}
	if c.AskedAt.IsZero() {
		t.Fatal("카드 접수 시각 없음")
	}
}

// 비서가 도구를 부르기 전에 쓴 말은 차례가 끝나기 전에 화면에 들어가고, Stop의 같은 말은 다시 넣지 않는다.
// 차례가 끝난 뒤나 앞 차례 번호로 늦게 온 중간 말은 버린다(감사 검토 ②③), 긴 답도 한 번만(④).
func TestEasySayMid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "projects", "p", "pa.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	s, a := easyStarted(t)
	a.mu.Lock()
	a.Transcript, a.State = path, "working"
	a.mu.Unlock()
	write := func(lines ...string) {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	says := func() []string {
		var out []string
		for _, it := range easyRead(t, s).Items {
			if it.Role == "assistant" {
				out = append(out, it.Text)
			}
		}
		return out
	}
	turn := func() int { // UserPromptSubmit 흉내: 새 본 차례
		a.mu.Lock()
		defer a.mu.Unlock()
		a.turnNo++
		a.saidMid, a.act, a.turnEnded = "", "", false
		return a.turnNo
	}
	stop := func(last string) { // Stop 훅 흉내: turnEnded를 켠 뒤 easyOnStop
		a.mu.Lock()
		a.turnEnded = true
		a.mu.Unlock()
		s.easyOnStop(a, last)
	}
	text := func(id, t string) string {
		b, _ := json.Marshal(t)
		return `{"type":"assistant","message":{"id":"` + id + `","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"text","text":` + string(b) + `}]}}`
	}
	user := func(t string) string { return `{"type":"user","message":{"content":"` + t + `"}}` }
	tool := `{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"tool_use","name":"mcp__railpunch__railpunch_request","input":{}}]}}`
	result := `{"type":"user","message":{"content":[{"type":"tool_result","content":"R-1 발권"}]}}`

	n := turn()
	write(user("진달래꽃 조사해서 파일로"))
	s.easySayMid(a, n)
	if got := says(); len(got) != 0 {
		t.Fatalf("말이 없는데 넣음 %q", got)
	}
	write(user("진달래꽃 조사해서 파일로"), text("m1", "Codex에게 조사를 맡길게요."), tool, result)
	s.easySayMid(a, n)
	s.easySayMid(a, n) // 같은 말 두 번
	if got := says(); len(got) != 1 || got[0] != "Codex에게 조사를 맡길게요." {
		t.Fatalf("중간 말 %q", got)
	}
	stop("Codex에게 조사를 맡길게요.")
	if got := says(); len(got) != 1 {
		t.Fatalf("Stop이 같은 말을 다시 넣음 %q", got)
	}

	// 다음 차례: Stop이 먼저 처리되면 늦게 온 중간 말은 버림(순서 뒤집힘 막기)
	n = turn()
	write(user("진달래꽃 조사해서 파일로"), text("m1", "Codex에게 조사를 맡길게요."), tool, result, user("[R-1 결과] 끝"), text("m2", "조사 결과를 정리할게요."), tool, result)
	stop("파일로 저장했어요.")
	s.easySayMid(a, n)
	if got := says(); len(got) != 2 || got[1] != "파일로 저장했어요." {
		t.Fatalf("차례가 끝난 뒤 중간 말 %q", got)
	}
	// 앞 차례 번호로 늦게 온 고루틴도 버림
	n2 := turn()
	s.easySayMid(a, n)
	if got := says(); len(got) != 2 {
		t.Fatalf("앞 차례 중간 말 %q", got)
	}

	// 긴 답: 원문은 3000자에서 자르고 Stop은 전문이어도 한 번만
	long := strings.Repeat("가", 3200)
	write(user("진달래꽃 조사해서 파일로"), text("m1", "Codex에게 조사를 맡길게요."), tool, result, user("[R-1 결과] 끝"), text("m2", "조사 결과를 정리할게요."), tool, result, user("길게"), text("m3", long), tool, result) // 원문은 늘 뒤에 덧붙는다
	s.easySayMid(a, n2)                                                                                                                                                                    // 3000자를 넘는 답은 흘려보내지 않는다(잘린 채 남지 않게)
	if got := says(); len(got) != 2 {
		t.Fatalf("긴 답을 중간에 넣음 %d줄", len(got))
	}
	stop(long)
	if got := says(); len(got) != 3 || got[2] != long { // 긴 한글 답도 전문(감사 R6N0 ②)
		t.Fatalf("긴 답 %d줄", len(got))
	}

	// 늦게 도는 앞 차례 Stop: 원문을 다시 읽어야 하는 빈 답은 새 차례 것을 읽지 않고, 훅이 준 답은 그대로 남긴다(감사 K4M3 ③·R6N0 ①)
	old := turn() - 1
	s.easyOnStopTurn(a, "", old, time.Now())
	if got := says(); len(got) != 3 {
		t.Fatalf("앞 차례 빈 Stop이 새 원문을 읽음 %q", got[len(got)-1])
	}
	s.easyOnStopTurn(a, "앞 차례 답", old, time.Now())
	if got := says(); len(got) != 4 || got[3] != "앞 차례 답" {
		t.Fatalf("앞 차례 Stop의 답을 버림 %q", got)
	}
	// 사람이 같은 답을 다시 청하면 1분 안이라도 다시 넣는다(감사 R6N0 ③)
	s.easy.add(easyItem{Role: "user", Text: "한 번 더"})
	stop("앞 차례 답")
	if got := says(); len(got) != 5 {
		t.Fatalf("다시 청한 같은 답이 빠짐 %d줄", len(got))
	}
	// 사람 말 뒤라면 앞 대화와 같은 문장도 다시 말할 수 있다
	s.easy.add(easyItem{Role: "user", Text: "다시"})
	n3 := turn()
	write(user("진달래꽃 조사해서 파일로"), text("m1", "Codex에게 조사를 맡길게요."), tool, result, user("[R-1 결과] 끝"), text("m2", "조사 결과를 정리할게요."), tool, result, user("길게"), text("m3", long), tool, result, user("다시"), text("m5", "Codex에게 조사를 맡길게요."), tool, result)
	s.easySayMid(a, n3)
	if got := says(); len(got) != 6 {
		t.Fatalf("사람 말 뒤 같은 문장 %d줄", len(got))
	}

	// Codex 비서는 원문 답을 읽지 않는다
	n = turn()
	a.mu.Lock()
	a.Agent = "codex"
	a.mu.Unlock()
	write(user("진달래꽃 조사해서 파일로"), text("m1", "Codex에게 조사를 맡길게요."), tool, result, user("[R-1 결과] 끝"), text("m2", "조사 결과를 정리할게요."), tool, result, user("길게"), text("m3", long), tool, result, user("다시"), text("m5", "Codex에게 조사를 맡길게요."), tool, result, user("x"), text("m4", "새 말"), tool, result)
	s.easySayMid(a, n)
	if got := says(); len(got) != 6 {
		t.Fatalf("Codex 비서 중간 말 %d줄", len(got))
	}
}

// 이어 읽기(?after=)에도 아직 일하는 대화 카드는 다시 실린다(감사 ①: 진행 줄이 갱신되게).
func TestEasyAfterResendsLiveCards(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"조사","agent":"codex"}`)); bad {
		t.Fatal(out)
	}
	c := s.easy.st.Cards[0]
	child := s.get(c.Ticket)
	child.mu.Lock()
	child.State = "working"
	child.noteToolUseLocked("web_search", nil, time.Now())
	child.mu.Unlock()
	s.easy.mu.Lock()
	seq := s.easy.st.Seq
	s.easy.mu.Unlock()
	w := easyDo(s, "mac", "GET", "/api/easy/assistant?after="+strconv.FormatInt(seq, 10), "")
	var o struct {
		Cards map[string]easyCardView `json:"cards"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if v, ok := o.Cards[c.Ticket]; !ok || v.Act == nil || v.Act.Kind != "web" {
		t.Fatalf("이어 읽기 카드 %+v", o.Cards)
	}
}

// 직접 카드는 비서의 지난 할 일 목록을 싣지 않고, 끝났던 일꾼도 다시 일하면 진행 줄에 잡힌다(감사 ⑤).
func TestEasyCardActWorkers(t *testing.T) {
	s, a := easyStarted(t)
	a.mu.Lock()
	a.State = "working"
	a.Todos = []Todo{{"지난 일", "completed"}}
	a.noteToolUseLocked("Write", nil, time.Now())
	a.mu.Unlock()
	self := &easyCard{Ticket: a.ID + "~1", Self: true, Owner: a.ID, CreatedAt: time.Now()}
	s.easy.mu.Lock()
	act := s.easyCardActLocked(self)
	s.easy.mu.Unlock()
	if act == nil || act.Kind != "write" || act.Total != 0 {
		t.Fatalf("직접 카드 진행 줄 %+v", act)
	}
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"조사","agent":"codex"}`)); bad {
		t.Fatal(out)
	}
	c := s.easy.st.Cards[len(s.easy.st.Cards)-1]
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"검토","agent":"claude","card":"`+c.Ticket+`","role":"검토 담당"}`)); bad {
		t.Fatal(out)
	}
	if len(c.Workers) != 1 {
		t.Fatalf("일꾼 %d", len(c.Workers))
	}
	wk := c.Workers[0]
	wk.DoneAt = time.Now().Add(-time.Minute) // 한 번 끝났던 일꾼이 후속 일을 시작
	x := s.get(wk.Ticket)
	x.mu.Lock()
	x.State = "working"
	x.noteToolUseLocked("Read", nil, time.Now())
	x.mu.Unlock()
	s.easy.mu.Lock()
	act = s.easyCardActLocked(c)
	s.easy.mu.Unlock()
	if act == nil || act.Kind != "read" {
		t.Fatalf("일꾼 진행 줄 %+v", act)
	}
}

func TestCardTimes(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 11, 18, 55, 0, time.UTC)
	c := &easyCard{AskedAt: t0, CreatedAt: t0.Add(9 * time.Second), DoneAt: t0.Add(4 * time.Minute), ToldAt: t0.Add(4*time.Minute + 16*time.Second)}
	got := cardTimes(c, t0.Add(14*time.Second), c.DoneAt)
	want := "접수→발권 9s · 시작→첫 도구 5s · 일 3m46s · 끝→안내 16s · 모두 4m16s"
	if got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
	if got := cardTimes(&easyCard{CreatedAt: t0, DoneAt: t0.Add(time.Minute)}, time.Time{}, t0.Add(time.Minute)); got != "일 1m0s" {
		t.Fatalf("모르는 칸 %q", got)
	}
}

// 주 일이 오래전에 끝났어도 일꾼이 막 끝나면 이어 읽기에 끝난 카드가 실리고, 시간 로그는 일꾼까지 끝난 뒤의 비서 말에 적힌다(감사 K4M3 ②⑥).
func TestEasyCardWorkersDone(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"조사","agent":"codex"}`)); bad {
		t.Fatal(out)
	}
	c := s.easy.st.Cards[0]
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"검토","agent":"claude","card":"`+c.Ticket+`","role":"검토 담당"}`)); bad {
		t.Fatal(out)
	}
	wk := c.Workers[0]
	for _, id := range []string{c.Ticket, wk.Ticket} {
		x := s.get(id)
		x.mu.Lock()
		x.State = "idle"
		x.mu.Unlock()
	}
	s.easy.mu.Lock()
	c.DoneAt = time.Now().Add(-10 * time.Minute)
	s.easy.mu.Unlock()
	s.easy.add(easyItem{Role: "assistant", Text: "조사가 끝나 검토를 맡겼어요."})
	s.easy.mu.Lock()
	s.easyTimeLocked(time.Now()) // 일꾼이 아직 안 끝남: 안내 아님
	told := c.ToldAt
	seq := s.easy.st.Seq
	s.easy.mu.Unlock()
	if !told.IsZero() {
		t.Fatal("일꾼이 일하는 중인데 안내로 적음")
	}
	s.easy.mu.Lock()
	wk.DoneAt = time.Now()
	s.easy.mu.Unlock()
	w := easyDo(s, "mac", "GET", "/api/easy/assistant?after="+strconv.FormatInt(seq, 10), "")
	var o struct {
		Cards map[string]easyCardView `json:"cards"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if v, ok := o.Cards[c.Ticket]; !ok || v.State != "done" {
		t.Fatalf("끝난 카드가 이어 읽기에 없음 %+v", o.Cards)
	}
	s.easy.mu.Lock()
	s.easyTimeLocked(time.Now())
	told = c.ToldAt
	s.easy.mu.Unlock()
	if told.IsZero() {
		t.Fatal("일꾼까지 끝난 뒤 안내를 적지 않음")
	}
}

// 4차 감사: 앞 차례 Stop은 새 차례가 다시 쓴 직접 카드를 닫지 않고, 처리 중인 Stop이 있으면 중간 말을 미루고,
// 빈 Stop으로 원문에서 읽는 긴 답도 전문이고, 다시 켠 뒤에는 지난 할 일 목록을 세지 않는다.
func TestEasyStopRound4(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "projects", "p", "pa.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	s, a := easyStarted(t)
	a.mu.Lock()
	a.Transcript, a.State = path, "working"
	a.mu.Unlock()
	text := func(id, t string) string {
		b, _ := json.Marshal(t)
		return `{"type":"assistant","message":{"id":"` + id + `","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"text","text":` + string(b) + `}]}}`
	}
	tool := `{"type":"assistant","message":{"id":"t1","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"tool_use","name":"Read","input":{}}]}}`
	write := func(lines ...string) {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	says := func() []string {
		var out []string
		for _, it := range easyRead(t, s).Items {
			if it.Role == "assistant" {
				out = append(out, it.Text)
			}
		}
		return out
	}

	// ① 직접 카드: Stop 받은 뒤 새 차례가 다시 쓴 카드는 닫지 않는다
	stopAt := time.Now()
	s.easy.mu.Lock()
	old := &easyCard{Ticket: a.ID + "~a", Self: true, Owner: a.ID, CreatedAt: stopAt.Add(-time.Minute)}
	reused := &easyCard{Ticket: a.ID + "~b", Self: true, Owner: a.ID, CreatedAt: stopAt.Add(-time.Minute), claimedAt: stopAt.Add(time.Second)}
	s.easy.st.Cards = append(s.easy.st.Cards, old, reused)
	s.easy.closeSelfBeforeLocked(a.ID, nil, "끝", stopAt)
	s.easy.mu.Unlock()
	if old.DoneAt.IsZero() || !reused.DoneAt.IsZero() {
		t.Fatalf("직접 카드 닫기 old=%v reused=%v", old.DoneAt, reused.DoneAt)
	}

	// ② 처리 중인 Stop이 있으면 중간 말을 미룬다
	a.mu.Lock()
	a.turnNo++
	n := a.turnNo
	a.stopPend = 1
	a.mu.Unlock()
	write(text("m1", "먼저 찾아볼게요."), tool)
	s.easySayMid(a, n)
	if got := says(); len(got) != 0 {
		t.Fatalf("앞 Stop 처리 중에 중간 말 %q", got)
	}
	a.mu.Lock()
	a.stopPend = 0
	a.mu.Unlock()
	s.easySayMid(a, n)
	if got := says(); len(got) != 1 {
		t.Fatalf("Stop 뒤 중간 말 %q", got)
	}

	// ④ 빈 Stop: 원문에서 읽는 긴 한글 답(16KiB 넘음)도 전문
	long := strings.Repeat("나", 7000)
	write(text("m1", "먼저 찾아볼게요."), tool, text("m2", long))
	a.mu.Lock()
	a.turnEnded = true
	a.mu.Unlock()
	s.easyOnStopTurn(a, "", n, time.Now())
	if got := says(); len(got) != 2 || got[1] != long {
		t.Fatalf("빈 Stop 긴 답 %d줄 %d바이트", len(got), len(got[len(got)-1]))
	}

	// ⑤ 다시 켠 세션(todosLive 꺼짐)은 남은 할 일 목록을 세지 않는다
	a.mu.Lock()
	a.Todos = []Todo{{Text: "x", Status: "completed"}}
	a.todosLive = false
	a.act, a.actAt, a.State = "read", time.Now(), "working"
	a.mu.Unlock()
	got := actOf(a, true)
	if got == nil || got.Total != 0 {
		t.Fatalf("다시 켠 뒤 할 일 %+v", got)
	}
}

// 4차 감사 ③: 최근 50장 밖이라도 세션이 아직 있는 끝난 카드(후속 일로 다시 일할 수 있음)는 이어 읽기에 싣는다.
func TestEasyAfterResendsLiveOldCard(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"조사","agent":"codex"}`)); bad {
		t.Fatal(out)
	}
	s.easy.mu.Lock()
	c := s.easy.st.Cards[0]
	c.DoneAt = time.Now().Add(-2 * time.Hour)
	for i := 0; i < 60; i++ {
		x := &easyCard{Ticket: "X-" + strconv.Itoa(i), CreatedAt: time.Now(), DoneAt: time.Now().Add(-2 * time.Hour)}
		s.easy.st.Cards = append(s.easy.st.Cards, x)
		s.easy.addLocked(easyItem{Role: "card", Ticket: x.Ticket})
	}
	seq := s.easy.st.Seq
	s.easy.mu.Unlock()
	w := easyDo(s, "mac", "GET", "/api/easy/assistant?after="+strconv.FormatInt(seq, 10), "")
	var o struct {
		Cards map[string]easyCardView `json:"cards"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if _, ok := o.Cards[c.Ticket]; !ok {
		t.Fatalf("세션이 있는 옛 카드가 빠짐 (%d장)", len(o.Cards))
	}
}

// 5차 감사: 이어 읽기는 crev 뒤 모습이 바뀐 카드만 싣고(①은 아래), 빈 Stop은 이번 차례 답만 읽고,
// 늦은 앞 Stop은 뒤 Stop이 적은 끝난 시각을 되돌리지 않는다.
func TestEasyRound5(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"조사","agent":"codex"}`)); bad {
		t.Fatal(out)
	}
	c := s.easy.st.Cards[0]
	child := s.get(c.Ticket)
	epoch := ""
	get := func(after, crev int64) (map[string]easyCardView, int64) {
		w := easyDo(s, "mac", "GET", "/api/easy/assistant?after="+strconv.FormatInt(after, 10)+"&crev="+strconv.FormatInt(crev, 10)+"&cepoch="+epoch, "")
		var o struct {
			Cards  map[string]easyCardView `json:"cards"`
			Seq    int64                   `json:"seq"`
			Crev   int64                   `json:"crev"`
			Cepoch string                  `json:"cepoch"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
			t.Fatal(err)
		}
		epoch = o.Cepoch
		return o.Cards, o.Crev
	}
	s.easy.mu.Lock()
	seq := s.easy.st.Seq
	s.easy.mu.Unlock()
	_, rev := get(seq, 0) // 처음: 순번을 받는다
	if cards, _ := get(seq, rev); len(cards) != 0 {
		t.Fatalf("바뀌지 않은 카드를 다시 실음 %d", len(cards))
	}
	child.mu.Lock()
	child.State = "working"
	child.noteToolUseLocked("Read", nil, time.Now())
	child.mu.Unlock()
	cards, rev2 := get(seq, rev)
	if v, ok := cards[c.Ticket]; !ok || v.Act == nil {
		t.Fatalf("바뀐 카드가 빠짐 %+v", cards)
	}
	if cards, _ := get(seq, rev2); len(cards) != 0 {
		t.Fatalf("받은 뒤 다시 실음 %d", len(cards))
	}

	// 늦은 앞 Stop은 뒤 Stop의 끝난 시각을 되돌리지 않는다
	later := time.Now()
	s.easyOnStopTurn(child, "뒤 차례 끝", -1, later)
	s.easyOnStopTurn(child, "앞 차례 끝", -1, later.Add(-time.Minute))
	s.easy.mu.Lock()
	done, text := c.DoneAt, c.DoneText
	s.easy.mu.Unlock()
	if !done.Equal(later) || text != "뒤 차례 끝" {
		t.Fatalf("늦은 Stop이 덮음 %v %q", done, text)
	}

	// 끝난 직접 카드에는 비서의 다음 일 진행 줄이 붙지 않는다
	s.easy.mu.Lock()
	self := &easyCard{Ticket: a.ID + "~z", Self: true, Owner: a.ID, CreatedAt: time.Now(), DoneAt: time.Now()}
	s.easy.st.Cards = append(s.easy.st.Cards, self)
	s.easy.mu.Unlock()
	a.mu.Lock()
	a.State = "working"
	a.noteToolUseLocked("Bash", nil, time.Now())
	a.mu.Unlock()
	s.easy.mu.Lock()
	act := s.easyCardActLocked(self)
	s.easy.mu.Unlock()
	if act != nil {
		t.Fatalf("끝난 직접 카드 진행 줄 %+v", act)
	}
}

// 빈 Stop은 이번 차례 답만: 새 사람 요청 뒤 답이 없으면 빈 값(앞 답·터미널 출력 없음, 감사 6L9Q ①).
func TestEasyTurnAnswer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "projects", "p", "pa.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	s, a := easyStarted(t)
	a.mu.Lock()
	a.Transcript = path
	a.mu.Unlock()
	ans := `{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"text","text":"앞 답"}]}}`
	user := `{"type":"user","message":{"content":"다음 일"}}`
	tool := `{"type":"assistant","message":{"id":"m2","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"tool_use","name":"Read","input":{}}]}}`
	if err := os.WriteFile(path, []byte(ans+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.easyTurnAnswer(a); got != "앞 답" {
		t.Fatalf("이번 답 %q", got)
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(user + "\n" + tool + "\n")
	f.Close()
	if got := s.easyTurnAnswer(a); got != "" {
		t.Fatalf("새 요청 뒤 앞 답을 읽음 %q", got)
	}
}

// 6차 감사: 계량이 이번 차례 경계를 못 읽었으면 앞 답을 쓰지 않고, 한 메시지의 글 블록은 모두 잇고,
// 잘린 이어 읽기는 실은 마지막 줄의 seq를 주고, 다른 실행 세대의 crev는 처음부터 다시 싣는다.
func TestEasyRound6(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "projects", "p", "pa.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	s, a := easyStarted(t)
	a.mu.Lock()
	a.Transcript = path
	a.mu.Unlock()
	two := `{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"text","text":"본문 "},{"type":"text","text":"결론"}]}}`
	if err := os.WriteFile(path, []byte(two+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.easyTurnAnswer(a); got != "본문 결론" {
		t.Fatalf("글 블록 잇기 %q", got)
	}
	// UserPromptSubmit이 왔지만 원문에 새 요청이 아직 안 쓰임: 앞 답을 이번 답으로 쓰지 않는다
	a.mu.Lock()
	a.turnNo++
	a.turnPath = path
	fi, _ := os.Stat(path)
	a.turnOff = fi.Size()
	a.mu.Unlock()
	if got := s.easyTurnAnswer(a); got != "" {
		t.Fatalf("경계 전 앞 답 %q", got)
	}
	// 경계 뒤에 메타 줄만 붙어도 앞 답은 이번 답이 아니다(감사 6LU0 ②)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"type":"system","subtype":"compact_boundary"}` + "\n")
	f.Close()
	if got := s.easyTurnAnswer(a); got != "" {
		t.Fatalf("메타 줄 뒤 앞 답 %q", got)
	}
	a.mu.Lock()
	a.turnOff = -1
	a.mu.Unlock()
	if got := s.easyTurnAnswer(a); got != "" {
		t.Fatalf("경계를 모르는데 답 %q", got)
	}
	a.mu.Lock()
	a.turnOff = fi.Size()
	a.mu.Unlock()
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"type":"user","message":{"content":"다음"}}` + "\n" + `{"type":"assistant","message":{"id":"m2","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"text","text":"새 답"}]}}` + "\n")
	f.Close()
	if got := s.easyTurnAnswer(a); got != "새 답" {
		t.Fatalf("경계 뒤 답 %q", got)
	}

	// 잘린 이어 읽기: seq는 실은 마지막 줄
	s.easy.mu.Lock()
	start := s.easy.st.Seq
	for i := 0; i < 230; i++ {
		s.easy.addLocked(easyItem{Role: "system", Code: "x"})
	}
	s.easy.mu.Unlock()
	w := easyDo(s, "mac", "GET", "/api/easy/assistant?after="+strconv.FormatInt(start, 10), "")
	var o struct {
		Items  []easyItem `json:"items"`
		Seq    int64      `json:"seq"`
		Cepoch string     `json:"cepoch"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if len(o.Items) != 200 || o.Seq != o.Items[199].Seq {
		t.Fatalf("잘린 이어 읽기 %d줄 seq %d", len(o.Items), o.Seq)
	}

	// 다른 실행 세대의 crev: 카드를 다시 싣는다
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"조사","agent":"codex"}`)); bad {
		t.Fatal(out)
	}
	s.easy.mu.Lock()
	seq := s.easy.st.Seq
	s.easy.mu.Unlock()
	read := func(q string) map[string]easyCardView {
		w := easyDo(s, "mac", "GET", "/api/easy/assistant?after="+strconv.FormatInt(seq, 10)+q, "")
		var o struct {
			Cards map[string]easyCardView `json:"cards"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		return o.Cards
	}
	if c := read("&crev=999999&cepoch=" + o.Cepoch); len(c) != 0 {
		t.Fatalf("같은 세대 큰 crev인데 실음 %d", len(c))
	}
	if c := read("&crev=999999&cepoch=old"); len(c) == 0 {
		t.Fatal("다른 세대 crev인데 카드를 다시 싣지 않음")
	}
}

// 7차 감사 ①: 여러 글 블록인 중간 말은 이은 글로 흘려보내 빈 Stop의 비교(saidMidSame)와 기준이 같다.
func TestEasyMidJoinsBlocks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "projects", "p", "pa.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	s, a := easyStarted(t)
	a.mu.Lock()
	a.Transcript, a.State = path, "working"
	a.turnNo++
	n := a.turnNo
	a.mu.Unlock()
	two := `{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"text","text":"먼저 "},{"type":"text","text":"찾아볼게요."},{"type":"tool_use","name":"Read","input":{}}]}}`
	if err := os.WriteFile(path, []byte(two+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.easySayMid(a, n)
	if !saidMidSame(a, "먼저 찾아볼게요.") {
		t.Fatalf("중간 말 기준 %q", a.snapshot().saidMid)
	}
}

// 7차 감사 ③: Codex 원문은 경계 뒤에 쓰인 답만.
func TestCodexAnswerFrom(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.jsonl")
	old := `{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"앞 답"}}` + "\n"
	if err := os.WriteFile(p, []byte(old+`{"type":"turn_context","payload":{}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := codexLastAgentMessageFrom(p, int64(len(old))); got != "" {
		t.Fatalf("경계 뒤에 답이 없는데 %q", got)
	}
	if got := codexLastAgentMessageFrom(p, 0); got != "앞 답" {
		t.Fatalf("처음부터 %q", got)
	}
}
