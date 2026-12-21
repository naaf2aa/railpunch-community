package main

// 이지 모드 E1(easy.go): 비서 세션 하나·다시 열기·대화 기록·목록에서 빠짐·맡긴 일 카드·차례를 기다림·끝난 일 한 문장·문지기.

import (
	"context"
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

func easySrv(t *testing.T) (*Server, *[]startCall) {
	t.Helper()
	s, _, calls := chromeSrv(t)
	old := hasCLI
	t.Cleanup(func() { hasCLI = old })
	hasCLI = func(p string) bool { return p == "claude" || p == "codex" }
	withStateRoot(t, t.TempDir()) // 한도 기록(limits.json)을 실제 상태 폴더에서 읽거나 쓰지 않게
	// 묻기 한도(askAllow)는 세션 id로 세고 전역이라, 반복(-count)마다 같은 PA-01이 앞 반복의 횟수를 물려받지 않게 비운다
	askRate.Lock()
	askRate.hist, askRate.push = map[string][]time.Time{}, map[string]time.Time{}
	askRate.Unlock()
	// 가짜 터미널은 첫 지시문 준비가 끝나지 않는다: 끝에 넣기 대기를 풀고 고리가 끝날 때까지 기다린다(feedTick을 바꾸는 시험과 겹치지 않게)
	t.Cleanup(func() {
		s.mu.Lock()
		for _, x := range s.sessions {
			x.mu.Lock()
			x.initPending = false
			x.mu.Unlock()
		}
		s.mu.Unlock()
		time.Sleep(feedTick() + 100*time.Millisecond)
	})
	return s, calls
}

func easyDo(s *Server, actor, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if strings.HasPrefix(actor, "device:") {
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
	} else if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	switch {
	case path == "/api/easy/message":
		s.easyMessage(w, r)
	case path == "/api/easy/new":
		s.easyNew(w, r)
	case path == "/api/easy/review":
		s.easyReviewAsk(w, r)
	case strings.HasPrefix(path, "/api/easy/assistant"):
		s.easyGet(w, r)
	case strings.HasPrefix(path, "/api/easy/today"):
		s.easyToday(w, r)
	case strings.HasPrefix(path, "/api/easy/prefs"):
		s.easyPrefs(w, r)
	case strings.HasPrefix(path, "/api/sessions"):
		s.listSessions(w, r)
	}
	return w
}

func easyHook(t *testing.T, s *Server, id, body string) {
	t.Helper()
	sess := s.get(id)
	r := httptest.NewRequest("POST", "/api/hook/"+id, strings.NewReader(body))
	r.SetPathValue("id", id)
	r.Header.Set("Authorization", "Bearer "+sess.hookToken)
	w := httptest.NewRecorder()
	s.hook(w, r)
	if w.Code != 200 {
		t.Fatalf("훅 %d %s", w.Code, w.Body)
	}
}

func easyWait(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if f() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("기다림 끝: %s", what)
}

func TestEasyAssistantOneAndRestart(t *testing.T) {
	s, calls := easySrv(t)
	w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"블로그 RSS 날짜 고쳐 줘"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"started":true`) {
		t.Fatalf("첫 말: %d %s", w.Code, w.Body)
	}
	a := s.easyAssistant()
	if a == nil {
		t.Fatal("비서 세션 없음")
	}
	sn := a.snapshot()
	if sn.Kind != easyKind || sn.Dir != s.easyDir() || sn.Agent != "claude" || sn.Prompt != "블로그 RSS 날짜 고쳐 줘\n\n"+easyPairHint { // 짝 기기가 없어 첫 입력 끝에 한 번 알림(easy_pair.go)
		t.Fatalf("비서 세션 모양: %s %s %s %q", sn.Kind, sn.Dir, sn.Agent, sn.Prompt)
	}
	c := (*calls)[len(*calls)-1]
	if !strings.Contains(strings.Join(c.args, " "), "이지 모드 비서 지시문") {
		t.Fatal("Claude 시스템 프롬프트에 비서 지시문이 없음")
	}
	if b, err := os.ReadFile(filepath.Join(s.easyDir(), "AGENTS.md")); err != nil || !strings.Contains(string(b), "railpunch_request") {
		t.Fatalf("AGENTS.md: %v", err)
	}
	if inside(s.state, s.easyDir()) || inside(filepath.Join(s.home, "Railpunch"), s.easyDir()) {
		t.Fatal("비서 폴더가 상태 폴더나 기본 프로젝트 폴더 안")
	}
	if _, err := os.Stat(filepath.Join(s.easyDir(), easyMarker)); err != nil {
		t.Fatal("비서 폴더 표식 없음")
	}
	// 두 번째 말은 같은 세션에 넣는다(새로 열지 않음)
	n := len(*calls)
	w = easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"그리고 테스트도"}`)
	if w.Code != 200 || len(*calls) != n || !strings.Contains(w.Body.String(), `"started":false`) {
		t.Fatalf("둘째 말: %d %s calls %d→%d", w.Code, w.Body, n, len(*calls))
	}
	// 보통 목록·MCP 목록에서 빠짐, ?assistant=1이면 보임
	if strings.Contains(easyDo(s, "mac", "GET", "/api/sessions", "").Body.String(), sn.ID) {
		t.Fatal("보통 목록에 비서가 보임")
	}
	r := httptest.NewRequest("GET", "/api/sessions?assistant=1", nil)
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	lw := httptest.NewRecorder()
	s.listSessions(lw, r)
	if !strings.Contains(lw.Body.String(), `"kind":"assistant"`) {
		t.Fatal("?assistant=1에 비서가 없음")
	}
	// 비서 답(Stop 훅 마지막 답) → 대화 줄
	easyHook(t, s, sn.ID, `{"hook_event_name":"UserPromptSubmit"}`)
	easyHook(t, s, sn.ID, `{"hook_event_name":"Stop","last_assistant_message":"**blog**에서 Claude에게 맡겼습니다."}`)
	easyWait(t, "비서 말", func() bool {
		return strings.Contains(easyDo(s, "mac", "GET", "/api/easy/assistant", "").Body.String(), "맡겼습니다")
	})
	// 죽으면 다음 말에 새로 열고 시스템 줄 restarted, 첫 입력에 지난 대화
	a.mu.Lock()
	a.Exited = true
	a.mu.Unlock()
	w = easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"이어서 해 줘"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"started":true`) {
		t.Fatalf("다시 열기: %d %s", w.Code, w.Body)
	}
	b := s.easyAssistant()
	if b == nil || b.ID == sn.ID {
		t.Fatal("새 비서 세션이 아님")
	}
	bs := b.snapshot()
	if p := bs.Prompt; !strings.Contains(p, "다시 시작했습니다") || !strings.Contains(p, "블로그 RSS") || strings.Contains(p, "이어서 해 줘") {
		t.Fatalf("다시 연 첫 입력(새 말은 표식 밖에 따로): %q", p)
	}
	if len(bs.Pending) != 1 || !bs.Pending[0].Human || bs.Pending[0].Text != "이어서 해 줘" || bs.Pending[0].Reason != "init" {
		t.Fatalf("새 말 줄: %+v", bs.Pending)
	}
	body := easyDo(s, "mac", "GET", "/api/easy/assistant", "").Body.String()
	if !strings.Contains(body, `"code":"restarted"`) {
		t.Fatalf("restarted 줄 없음: %s", body)
	}
	// 파일에서 다시 읽어도 같은 대화
	e2 := loadEasy(s.state)
	if len(e2.items) != len(s.easy.items) || e2.st.Assistant != b.ID {
		t.Fatalf("다시 읽기: %d/%d %s", len(e2.items), len(s.easy.items), e2.st.Assistant)
	}
}

func TestEasyActorAndInput(t *testing.T) {
	s, _ := easySrv(t)
	for _, c := range []struct {
		actor string
		code  int
	}{{"hook", 403}, {"", 403}} {
		if w := easyDo(s, c.actor, "POST", "/api/easy/message", `{"text":"x"}`); w.Code != c.code {
			t.Fatalf("%s: %d", c.actor, w.Code)
		}
		if w := easyDo(s, c.actor, "GET", "/api/easy/today", ""); w.Code != c.code {
			t.Fatalf("%s today: %d", c.actor, w.Code)
		}
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"   "}`); w.Code != 400 {
		t.Fatalf("빈 글 %d", w.Code)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"`+strings.Repeat("가", easyTextMax+1)+`"}`); w.Code != 400 {
		t.Fatalf("긴 글 %d", w.Code)
	}
	hasCLI = func(string) bool { return false }
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"x"}`); w.Code != 503 || !strings.Contains(w.Body.String(), "no-agent") {
		t.Fatalf("에이전트 없음 %d %s", w.Code, w.Body)
	}
	hasCLI = func(p string) bool { return p == "codex" }
	if w := easyDo(s, "mac", "PATCH", "/api/easy/prefs", `{"agent":"gpt"}`); w.Code != 400 {
		t.Fatalf("나쁜 agent %d", w.Code)
	}
	if w := easyDo(s, "mac", "GET", "/api/easy/prefs", ""); !strings.Contains(w.Body.String(), `"effective":"codex"`) {
		t.Fatalf("설치된 쪽으로: %s", w.Body)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"x"}`); w.Code != 200 || s.easyAssistant().snapshot().Agent != "codex" {
		t.Fatalf("Codex 비서 %d %s", w.Code, w.Body)
	}
}

func TestEasyFileReplyBothAgents(t *testing.T) {
	s, calls := easySrv(t)
	easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"레포트 작성"}`)
	a := s.easyAssistant()
	for _, agent := range []string{"codex", "claude"} {
		for _, task := range []string{"진달래꽃 레포트를 파일로 저장해 줘", "사용자가 채팅에도 전문을 요청함", "파일 없이 본문으로 답해 줘"} {
			args, err := json.Marshal(map[string]string{"agent": agent, "prompt": task})
			if err != nil {
				t.Fatal(err)
			}
			if out, bad := s.mcpCall(a, "railpunch_request", args); bad {
				t.Fatal(out)
			}
			child := s.get((*calls)[len(*calls)-1].id).snapshot()
			want := fmt.Sprintf("[%s 세션이 맡긴 일] %s\n\n%s", a.ID, task, easyFileReplyHint)
			var meta struct{ Text string }
			if err := json.Unmarshal(child.Meta, &meta); err != nil {
				t.Fatal(err)
			}
			if child.Agent != agent || child.Prompt != want || meta.Text != task {
				t.Fatalf("%s 요청이나 표시 문구 변경: %q %v", agent, child.Prompt, meta.Text)
			}
		}
	}
}

// 맡긴 일: 카드·대화 줄, 6개를 넘으면 차례를 기다림(번호 예약), 자리가 나면 같은 번호로 열림, 끝난 일 한 문장, 결과는 비서에 바로.
func TestEasyCardsQueueDone(t *testing.T) {
	s, _ := easySrv(t)
	easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"일 여러 개"}`)
	a := s.easyAssistant()
	req := func(i int) (string, bool) {
		return s.mcpCall(a, "railpunch_request", json.RawMessage(fmt.Sprintf(`{"project":"%s","prompt":"일 %d 해 줘","agent":"claude"}`, DefaultID, i)))
	}
	for i := 0; i < maxChildren; i++ {
		if out, bad := req(i); bad {
			t.Fatalf("맡기기 %d: %s", i, out)
		}
	}
	out, bad := req(99)
	if bad || !strings.Contains(out, "차례를 기다림") {
		t.Fatalf("일곱째: %v %s", bad, out)
	}
	w := easyDo(s, "mac", "GET", "/api/easy/today", "")
	var today struct {
		Working []easyCardView
		Queued  []easyCardView
		Counts  map[string]int
	}
	_ = json.Unmarshal(w.Body.Bytes(), &today)
	if len(today.Working) != maxChildren || len(today.Queued) != 1 || today.Queued[0].Code != "queued" {
		t.Fatalf("today: %s", w.Body)
	}
	qTicket := today.Queued[0].Ticket
	if s.get(qTicket) != nil {
		t.Fatal("줄 선 일이 벌써 열림")
	}
	if !s.reserved[qTicket] {
		t.Fatal("줄 선 일 번호가 예약되지 않음")
	}
	first := today.Working[0]
	if first.Line == nil || first.Line.Text != first.Code || first.Line.Agent != "claude" || (first.Code != "working" && first.Code != "waiting") {
		t.Fatalf("서버 꼴 줄: %+v", first)
	}
	// 첫 일이 끝남: Stop 마지막 답 첫 문장 → 끝난 일, 결과는 비서 세션에 바로(기본 프로젝트 자동 전달 꺼짐이어도)
	child := s.get(first.Ticket)
	child.mu.Lock()
	child.GateState = "ok"
	child.mu.Unlock()
	a.mu.Lock()
	a.GateState = "ok"
	a.mu.Unlock()
	easyHook(t, s, first.Ticket, `{"hook_event_name":"UserPromptSubmit"}`)
	easyHook(t, s, first.Ticket, `{"hook_event_name":"Stop","last_assistant_message":"## 결과\nRSS 피드 날짜 형식을 고쳤습니다. 테스트 14개 통과."}`)
	easyWait(t, "끝난 일", func() bool {
		var d struct{ Done []easyCardView }
		_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/today", "").Body.Bytes(), &d)
		return len(d.Done) == 1 && d.Done[0].Summary == "RSS 피드 날짜 형식을 고쳤습니다."
	})
	easyWait(t, "결과 전달", func() bool { return child.snapshot().Replied })
	if p := a.snapshot().Pending; len(p) != 0 && !p[0].Auto {
		t.Fatalf("비서에 결과가 사람 확인 대기로 걸림: %+v", p)
	}
	// since가 끝난 뒤면 끝난 일 없음
	since := time.Now().Add(time.Second).UTC().Format(time.RFC3339)
	var d struct{ Done []easyCardView }
	_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/today?since="+since, "").Body.Bytes(), &d)
	if len(d.Done) != 0 {
		t.Fatalf("since 뒤 끝난 일: %+v", d.Done)
	}
	// 자리가 났으니 줄 선 일이 같은 번호로 열림
	s.easyPump()
	if s.get(qTicket) == nil {
		t.Fatal("줄 선 일이 열리지 않음")
	}
	if got := s.get(qTicket).snapshot().Prompt; strings.Count(got, easyFileReplyHint) != 1 {
		t.Fatalf("대기 후 객실 응답 안내 누락 또는 중복: %q", got)
	}
	if s.easyQueued() != 0 {
		t.Fatal("줄이 비지 않음")
	}
	// 열린 일의 세션은 깊이 1(다시 맡기지 못함)
	if out, bad := s.mcpCall(s.get(qTicket), "railpunch_request", json.RawMessage(`{"prompt":"x"}`)); !bad || !strings.Contains(out, "다시 만들 수 없습니다") {
		t.Fatalf("깊이: %s", out)
	}
	// 대화 기록에 카드 줄 7개
	body := easyDo(s, "mac", "GET", "/api/easy/assistant", "").Body.String()
	if strings.Count(body, `"role":"card"`) != maxChildren+1 || !strings.Contains(body, qTicket) {
		t.Fatalf("카드 줄: %s", body)
	}
	// railpunch_sessions: 비서에게는 프로젝트 목록, 비서 자신은 다른 세션 목록에 없음
	out, _ = s.mcpCall(a, "railpunch_sessions", nil)
	if !strings.Contains(out, "프로젝트(railpunch_request") {
		t.Fatalf("프로젝트 목록 없음: %s", out)
	}
	out, _ = s.mcpCall(child, "railpunch_sessions", nil)
	if strings.Contains(out, "- "+a.ID+" ·") {
		t.Fatal("다른 세션 목록에 비서가 보임")
	}
}

func TestEasyReview(t *testing.T) {
	s, _ := easySrv(t)
	easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"x"}`)
	a := s.easyAssistant()
	a.mu.Lock()
	a.State, a.Wait = "waiting", &Wait{Kind: "permission", Text: "명령을 실행할까요? go test", ReqID: "r1"}
	a.mu.Unlock()
	if w := easyDo(s, "device:nope", "GET", "/api/easy/today", ""); w.Code != 403 {
		t.Fatalf("모르는 기기 %d", w.Code)
	}
	w := easyDo(s, "mac", "GET", "/api/easy/today", "")
	if !strings.Contains(w.Body.String(), `"kind":"permission"`) || !strings.Contains(w.Body.String(), `"reqId":"r1"`) || !strings.Contains(w.Body.String(), `"easy":true`) {
		t.Fatalf("review: %s", w.Body)
	}
}

func TestFirstSentence(t *testing.T) {
	for in, want := range map[string]string{
		"## 요약\n\n**고쳤습니다.** 다음은":        "고쳤습니다.",
		"Fixed the RSS date. Tests pass": "Fixed the RSS date.",
		"v1.2.3 판을 올렸습니다! 끝":             "v1.2.3 판을 올렸습니다!",
		"修好了。测试通过":                       "修好了。",
		"```\ncode\n```\n끝났습니다":          "code", // 코드 울타리 줄만 건너뜀
	} {
		if got := firstSentence(in, 120); got != want {
			t.Errorf("%q → %q (원함 %q)", in, got, want)
		}
	}
	if got := firstSentence(strings.Repeat("가", 200), 120); len([]rune(got)) != 120 || !strings.HasSuffix(got, "…") {
		t.Errorf("자르기 %d", len([]rune(got)))
	}
}

// 감사 검토 ①: 비서 폴더 자리에 링크·남의 폴더·프로젝트와 겹침이면 쓰지 않는다(AGENTS.md를 덮지 않음).
func TestEasyDirGuard(t *testing.T) {
	s, _ := easySrv(t)
	dir := s.easyDir()
	_ = os.MkdirAll(filepath.Dir(dir), 0o700)
	other := t.TempDir()
	_ = os.WriteFile(filepath.Join(other, "AGENTS.md"), []byte("남의 것"), 0o600)
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"x"}`); w.Code != 503 {
		t.Fatalf("링크 자리: %d %s", w.Code, w.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(other, "AGENTS.md")); string(b) != "남의 것" {
		t.Fatal("링크 대상의 AGENTS.md를 덮음")
	}
	_ = os.Remove(dir)
	_ = os.Mkdir(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("내 메모"), 0o600)
	if err := s.easyPrepareDir(dir); err == nil {
		t.Fatal("표식 없는 남의 폴더를 씀")
	}
	_ = os.Remove(filepath.Join(dir, "notes.txt"))
	if err := s.easyPrepareDir(dir); err != nil { // 빈 폴더는 표식을 남기고 씀
		t.Fatal(err)
	}
	if err := s.easyPrepareDir(filepath.Join(s.state, "assistant")); err == nil {
		t.Fatal("상태 폴더 안을 씀")
	}
	pd, _ := s.projects.Dir(DefaultID)
	if err := s.easyPrepareDir(filepath.Join(pd, "assistant")); err == nil {
		t.Fatal("기본 프로젝트 폴더 안을 씀")
	}
}

// 감사 검토 ②: 관문을 켠 프로젝트가 하나라도 있으면 이지 말하기는 그 관문으로 판정한다.
func TestEasyGateAnyProject(t *testing.T) {
	s, _ := easySrv(t)
	if g := s.easyGateSess(); g.Project != DefaultID || g.ID != "easy" {
		t.Fatalf("관문 없음: %+v", g.Project)
	}
	dir := filepath.Join(s.home, "secure")
	_ = os.MkdirAll(dir, 0o700)
	r := httptest.NewRequest("POST", "/api/projects", strings.NewReader(`{"name":"보안","dir":"`+dir+`"}`))
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	w := httptest.NewRecorder()
	s.createProject(w, r)
	var p struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if p.ID == "" {
		t.Fatalf("프로젝트 만들기: %d %s", w.Code, w.Body)
	}
	s.projects.mu.Lock()
	s.projects.find(p.ID).PhoneGate = true
	s.projects.mu.Unlock()
	if g := s.easyGateSess(); g.Project != p.ID {
		t.Fatalf("관문 켠 프로젝트로 판정해야 함: %s", g.Project)
	}
}

// 감사 검토 ③ + 비서 결과 대기: 줄에 선 요청 글은 8000자에서 자르고, 비서가 바빠 대기로 걸린 결과는 자동 전달이 꺼져도 들어간다.
func TestEasyQueueClipAndHeldResult(t *testing.T) {
	s, _ := easySrv(t)
	easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"x"}`)
	a := s.easyAssistant()
	for i := 0; i < maxChildren; i++ {
		s.mcpCall(a, "railpunch_request", json.RawMessage(fmt.Sprintf(`{"prompt":"일 %d","agent":"claude"}`, i)))
	}
	long := strings.Repeat("가", 9000)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"`+long+`","agent":"claude"}`)); bad {
		t.Fatal(out)
	}
	s.easy.mu.Lock()
	var got int
	for _, c := range s.easy.st.Cards {
		if c.Queued {
			got = len([]rune(c.Req.Prompt))
		}
	}
	s.easy.mu.Unlock()
	if got == 0 || got > 8001 { // clip은 8000자 + 「…」
		t.Fatalf("줄 요청 글 %d자", got)
	}
	// 대기로 걸린 결과(Auto): 기본 프로젝트 자동 전달이 꺼져 있어도 비서 세션이면 넣는다
	a.mu.Lock()
	a.GateState, a.State = "ok", "idle"
	a.Pending = append(a.Pending, PendingMsg{ID: "m1", From: "PA-01-R1", Head: "[PA-01-R1 결과]", Text: "끝", At: time.Now(), Auto: true, Reason: "typing"})
	a.initPending = false
	a.mu.Unlock()
	if s.projects.AutoSend(DefaultID) {
		t.Skip("기본 프로젝트 자동 전달이 켜진 환경")
	}
	s.flushPending(time.Now().Add(time.Minute))
	if p := a.snapshot().Pending; len(p) != 0 {
		t.Fatalf("대기 결과가 남음: %+v", p)
	}
}

// 이지 비서는 보관함·휴지통·다시 열기로 가지 않는다(검토 질문, 12/12). 보관함에 남은 옛 비서 항목은 폴더로 가려 다시 열지 않는다.
func TestEasyNotShelf(t *testing.T) {
	s, _ := easySrv(t)
	easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"x"}`)
	a := s.easyAssistant()
	for _, c := range []struct {
		path string
		h    func(http.ResponseWriter, *http.Request)
	}{
		{"/api/sessions/" + a.ID + "/archive", s.archiveSession},
		{"/api/sessions/" + a.ID + "/trash", s.trashSession},
		{"/api/sessions/" + a.ID + "/relaunch", s.relaunchSession},
		{"/api/sessions/" + a.ID + "/stopped/handoff", s.stoppedAction},
		{"/api/sessions/" + a.ID + "/stopped/revert", s.stoppedAction},
	} {
		r := httptest.NewRequest("POST", c.path, strings.NewReader(`{}`))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		r.SetPathValue("id", a.ID)
		r.SetPathValue("action", c.path[strings.LastIndex(c.path, "/")+1:])
		w := httptest.NewRecorder()
		c.h(w, r)
		if w.Code != 409 || !strings.Contains(w.Body.String(), `"code":"assistant"`) {
			t.Fatalf("%s: %d %s", c.path, w.Code, w.Body)
		}
	}
	if s.get(a.ID) == nil || len(s.shelf.items) != 0 {
		t.Fatal("비서가 보관함으로 감")
	}
	// 끝내기는 됨
	r := httptest.NewRequest("POST", "/", nil)
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	r.SetPathValue("id", a.ID)
	w := httptest.NewRecorder()
	s.endSession(w, r)
	if w.Code != 200 {
		t.Fatalf("끝내기 %d", w.Code)
	}
	// 막기 전에 들어간 옛 비서 항목(같은 폴더): 다시 열기 409
	s.shelf.mu.Lock()
	s.shelf.items = append(s.shelf.items, ShelfItem{ID: "PA-09", Ticket: "PA-09", Project: DefaultID, Agent: "claude", Dir: s.easyDir(), Status: "archived",
		ClaudeSID: "11111111-2222-3333-4444-555555555555", CreatedAt: time.Now(), EndedAt: time.Now()})
	s.shelf.mu.Unlock()
	r = httptest.NewRequest("POST", "/api/shelf/PA-09/reopen", strings.NewReader(`{}`))
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	r.SetPathValue("id", "PA-09")
	r.SetPathValue("act", "reopen")
	w = httptest.NewRecorder()
	s.shelfAction(w, r)
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"code":"assistant"`) {
		t.Fatalf("옛 비서 다시 열기: %d %s", w.Code, w.Body)
	}
	// 보관함 목록은 kind를 싣는다(옛 항목은 폴더로 채움, Kind가 있는 항목은 그대로, 보통 항목은 칸 없음)
	s.shelf.mu.Lock()
	s.shelf.items = append(s.shelf.items,
		ShelfItem{ID: "PA-10", Kind: easyKind, Status: "archived", EndedAt: time.Now()},
		ShelfItem{ID: "R-77", Dir: s.home, Status: "archived", EndedAt: time.Now()})
	s.shelf.mu.Unlock()
	w = httptest.NewRecorder()
	s.listShelf(w, httptest.NewRequest("GET", "/api/shelf", nil))
	var list []ShelfItem
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	kinds := map[string]string{}
	for _, it := range list {
		kinds[it.ID] = it.Kind
	}
	if kinds["PA-09"] != easyKind || kinds["PA-10"] != easyKind || kinds["R-77"] != "" || len(kinds) != 3 {
		t.Fatalf("목록 kind: %v", kinds)
	}
	if strings.Contains(w.Body.String(), `"id":"R-77","ticket":"","project":"","agent":"","kind"`) {
		t.Fatal("보통 항목에 kind 칸")
	}
	// 보관할 때 Session.Kind를 옮김(itemFrom)
	if it := itemFrom(&Session{ID: "X-1", Kind: easyKind, subs: map[chan struct{}]struct{}{}, term: &fakeTerm{}}); it.Kind != easyKind {
		t.Fatalf("itemFrom Kind: %+v", it.Kind)
	}
}

// E4: 비서 에이전트 바꿈(설정·한도·돌아옴)은 쉬는 중일 때 다음 말에서 새로 열고 system 줄을 남김. 일하는 중이면 그대로.
func TestEasyAgentSwitch(t *testing.T) {
	s, _ := easySrv(t)
	idle := func() *Session {
		a := s.easyAssistant()
		a.mu.Lock()
		a.initPending = false
		a.Pending = nil // 가짜 터미널이라 다시 열 때 줄에 둔 새 말이 들어가지 않는다(실제로는 flushPending이 넣음)
		a.mu.Unlock()
		a.setState("idle")
		return a
	}
	say := func(text string) {
		t.Helper()
		if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"`+text+`"}`); w.Code != 200 {
			t.Fatalf("%s: %d %s", text, w.Code, w.Body)
		}
	}
	lastSwitch := func() (easyItem, int) {
		s.easy.mu.Lock()
		defer s.easy.mu.Unlock()
		var it easyItem
		n, restarted := 0, 0
		for _, x := range s.easy.items {
			if x.Code == "agent-switch" {
				it, n = x, n+1
			}
			if x.Code == "restarted" {
				restarted++
			}
		}
		if restarted != 0 {
			t.Fatalf("바꿈에 restarted 줄도 남음")
		}
		return it, n
	}
	say("처음")
	a1 := idle()
	if a1.snapshot().Agent != "claude" {
		t.Fatal("기본 claude")
	}
	// 설정을 Codex로 → 다음 말에서 Codex로 다시 엶(prefs)
	easyDo(s, "mac", "PATCH", "/api/easy/prefs", `{"agent":"codex"}`)
	say("둘째")
	a2 := s.easyAssistant()
	if a2 == nil || a2 == a1 || a2.snapshot().Agent != "codex" || !a1.snapshot().Ended {
		t.Fatalf("설정 바꿈: %+v", a2)
	}
	if it, n := lastSwitch(); n != 1 || it.From != "claude" || it.To != "codex" || it.Why != "prefs" {
		t.Fatalf("prefs 줄: %d %+v", n, it)
	}
	// 맡긴 일이 아직 돌면(ReplyTo가 이 비서, 결과를 넘기기 전) 한도여도 바꾸지 않음(감사 검토 E4)
	idle()
	markLimited("codex", time.Now().Add(time.Hour), "시험")
	kid := &Session{ID: "PA-02-R1", Project: DefaultID, Agent: "claude", ReplyTo: a2.ID, State: "working", subs: map[chan struct{}]struct{}{}, term: &fakeTerm{}}
	s.mu.Lock()
	s.sessions[kid.ID] = kid
	s.mu.Unlock()
	say("맡긴 일 도는 중")
	if s.easyAssistant() != a2 {
		t.Fatal("맡긴 일이 도는데 비서를 바꿈")
	}
	if _, n := lastSwitch(); n != 1 {
		t.Fatal("바꿈 줄이 생김")
	}
	// 결과를 넘기고 나면(Replied) 다음 말에 바꿈
	kid.mu.Lock()
	kid.Replied, kid.State = true, "idle"
	kid.mu.Unlock()
	// Codex 한도 → Claude(limit)
	idle()
	say("셋째")
	if it, n := lastSwitch(); n != 2 || it.From != "codex" || it.To != "claude" || it.Why != "limit" || s.easyAssistant().snapshot().Agent != "claude" {
		t.Fatalf("limit 줄: %d %+v", n, it)
	}
	// 일하는 중이면 한도가 풀려도 바꾸지 않음
	clearLimit("codex")
	s.easyAssistant().setState("working")
	cur := s.easyAssistant()
	say("넷째")
	if s.easyAssistant() != cur {
		t.Fatal("일하는 중에 바꿈")
	}
	// 쉬면 설정한 쪽으로 돌아옴(back)
	idle()
	say("다섯째")
	if it, n := lastSwitch(); n != 3 || it.From != "claude" || it.To != "codex" || it.Why != "back" {
		t.Fatalf("back 줄: %d %+v", n, it)
	}
	// 화면이 받는 줄 꼴
	body := easyDo(s, "mac", "GET", "/api/easy/assistant", "").Body.String()
	if !strings.Contains(body, `"code":"agent-switch","from":"claude","to":"codex","why":"back"`) {
		t.Fatalf("줄 꼴: %s", body)
	}
}

// E4: 이지 응답의 사용량은 GET /api/usage의 agents와 같은 꼴(없으면 []).
func TestEasyUsage(t *testing.T) {
	s, _ := easySrv(t)
	usageStore.Lock()
	old := usageStore.m
	usageStore.m = nil
	usageStore.Unlock()
	t.Cleanup(func() { usageStore.Lock(); usageStore.m = old; usageStore.Unlock() })
	for _, p := range []string{"/api/easy/assistant", "/api/easy/today"} {
		if b := easyDo(s, "mac", "GET", p, "").Body.String(); !strings.Contains(b, `"usage":[]`) {
			t.Fatalf("%s 빈 사용량: %s", p, b)
		}
	}
	setUsage(agentUsage{Agent: "claude", Source: "statusline", At: time.Now().UnixMilli(), Windows: []usageWindow{{Kind: "5h", UsedPct: 62, ResetsAt: time.Now().Add(time.Hour).UnixMilli()}}})
	for _, p := range []string{"/api/easy/assistant", "/api/easy/today"} {
		var out struct{ Usage []agentUsage }
		_ = json.Unmarshal(easyDo(s, "mac", "GET", p, "").Body.Bytes(), &out)
		if len(out.Usage) != 1 || out.Usage[0].Agent != "claude" || out.Usage[0].Windows[0].UsedPct != 62 {
			t.Fatalf("%s 사용량: %+v", p, out.Usage)
		}
	}
}
