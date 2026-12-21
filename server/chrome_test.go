package main

// 「Chrome 켜기」(1.2.0): 이 Mac 화면만 켬, 휴대폰·주인 링크는 403, ⑦ 경유는 칸이 빠짐, 알아서는 버림, Codex·셸 무시,
// boundary(strict-mcp-config)에서도 인자가 붙음, 다시 열기에서도 켬, audit session-chrome.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type startCall struct {
	id, agent string
	args      []string
}

// chromeSrv: 진짜 서버에 가짜 시작(인자만 받아 두고 가짜 터미널).
func chromeSrv(t *testing.T) (*Server, string, *[]startCall) {
	t.Helper()
	st := t.TempDir()
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// 보관 문서 만들기(startBuild)는 뒤에서 상태 폴더에 쓴다. 서버가 꺼질 때처럼 끝을 기다린 뒤 TempDir을 지우게 한다
	// (Cleanup은 거꾸로 돌아 TempDir 지우기보다 먼저 돈다. 기다리지 않으면 「directory not empty」로 흔들림, 12/10)
	t.Cleanup(func() {
		if !s.shelf.waitBuilds(10 * time.Second) {
			t.Error("보관 문서 만들기가 10초 안에 끝나지 않음")
		}
	})
	var calls []startCall
	old := startSessionFn
	t.Cleanup(func() { startSessionFn = old })
	startSessionFn = func(state, id, project, dir, agent, prompt string, args []string, meta json.RawMessage, extraEnv []string, hookToken string) (*Session, error) {
		calls = append(calls, startCall{id, agent, append([]string(nil), args...)})
		return &Session{ID: id, Project: project, Agent: agent, Prompt: prompt, Meta: meta, hookToken: hookToken, CreatedAt: time.Now(),
			subs: map[chan struct{}]struct{}{}, cols: 100, rows: 30, term: &fakeTerm{}}, nil
	}
	return s, st, &calls
}

func chromeCreate(s *Server, actor, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/sessions", strings.NewReader(body))
	if strings.HasPrefix(actor, "device:") {
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
	} else if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	s.createSession(w, r)
	return w
}

func hasChrome(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return a == "--chrome" || strings.Contains(a, " --chrome") })
}

func TestChromeCreate(t *testing.T) {
	s, st, calls := chromeSrv(t)
	// 이 Mac 화면 + Claude: --chrome, 세션 표시, audit
	w := chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"claude","prompt":"","chrome":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"chrome":true`) {
		t.Fatalf("mac 켬: %d %s", w.Code, w.Body)
	}
	c := (*calls)[len(*calls)-1]
	if !hasChrome(c.args) || !s.get(c.id).snapshot().Chrome {
		t.Fatalf("인자·표시: %v", c.args)
	}
	b, _ := os.ReadFile(filepath.Join(st, "audit.log"))
	if !strings.Contains(string(b), "session-chrome") || !strings.Contains(string(b), c.id) {
		t.Fatalf("audit: %s", b)
	}
	// 끄면 없음
	chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"claude","prompt":""}`)
	if c := (*calls)[len(*calls)-1]; hasChrome(c.args) || s.get(c.id).snapshot().Chrome {
		t.Fatal("끈 채로 --chrome")
	}
	// Codex·셸은 무시(거절 아님)
	for _, ag := range []string{"codex", "zsh"} {
		w := chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"`+ag+`","prompt":"","chrome":true}`)
		if c := (*calls)[len(*calls)-1]; w.Code != 200 || hasChrome(c.args) || c.agent != ag || s.get(c.id).snapshot().Chrome {
			t.Fatalf("%s: %d %v", ag, w.Code, c.args)
		}
	}
	// 휴대폰·주인 Mac 링크(device)·알 수 없는 쪽: 403 chrome-mac-only, 시작하지 않음
	n := len(*calls)
	for _, a := range []string{"device:dev-phone", "device:dev-master", ""} {
		w := chromeCreate(s, a, `{"project":"`+DefaultID+`","agent":"claude","prompt":"","chrome":true}`)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "chrome-mac-only") || len(*calls) != n {
			t.Fatalf("%q: %d %s", a, w.Code, w.Body)
		}
	}
	// 휴대폰도 chrome 없이는 그대로 연다
	if w := chromeCreate(s, "device:dev-phone", `{"project":"`+DefaultID+`","agent":"claude","prompt":""}`); w.Code != 200 {
		t.Fatalf("휴대폰 보통 새 세션: %d", w.Code)
	}
	// 「알아서」(meta.dispatch)는 이 Mac 화면이어도 버린다
	w = chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"claude","prompt":"","chrome":true,"meta":{"id":"D-01","dispatch":{"agent":"claude","by":"auto"}}}`)
	if c := (*calls)[len(*calls)-1]; w.Code != 200 || hasChrome(c.args) {
		t.Fatalf("알아서: %d %v", w.Code, c.args)
	}
	// ⑦ 경유: 주인이 넘기는 아는 칸에 chrome이 없다(일꾼에서는 actor가 device라 위 403)
	if slices.Contains(phoneCreateKeys, "chrome") {
		t.Fatal("phoneCreateKeys에 chrome")
	}
}

// boundary 세션(--strict-mcp-config)에서도 --chrome이 같이 붙는다
func TestChromeBoundary(t *testing.T) {
	s, _, calls := chromeSrv(t)
	if err := s.projects.SetBoundary(DefaultID, true); err != nil {
		t.Fatal(err)
	}
	if w := chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"claude","prompt":"","chrome":true}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	args := strings.Join((*calls)[len(*calls)-1].args, " ")
	if !strings.Contains(args, "--strict-mcp-config") || !strings.Contains(args, "--chrome") {
		t.Fatalf("boundary 인자: %s", args)
	}
}

// 다시 열기: {chrome:true}면 --resume과 함께 --chrome, 이 Mac 화면만, 본문 없으면 끔
func TestChromeReopen(t *testing.T) {
	s, st, calls := chromeSrv(t)
	s.shelf.mu.Lock()
	s.shelf.items = append(s.shelf.items, ShelfItem{ID: "old", Ticket: "D-01", Project: DefaultID, Agent: "claude", ClaudeSID: "c-sid", Status: "archived", Dir: t.TempDir()})
	s.shelf.mu.Unlock()
	reopen := func(actor, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/shelf/old/reopen", strings.NewReader(body))
		r.SetPathValue("id", "old")
		r.SetPathValue("act", "reopen")
		if strings.HasPrefix(actor, "device:") {
			r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
		} else {
			r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		}
		w := httptest.NewRecorder()
		s.shelfAction(w, r)
		return w
	}
	w := reopen("mac", `{"chrome":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"chrome":true`) {
		t.Fatalf("mac 다시 열기: %d %s", w.Code, w.Body)
	}
	c := (*calls)[len(*calls)-1]
	args := strings.Join(c.args, " ")
	if !strings.Contains(args, "--resume") || !strings.Contains(args, "c-sid") || !hasChrome(c.args) {
		t.Fatalf("인자: %s", args)
	}
	b, _ := os.ReadFile(filepath.Join(st, "audit.log"))
	if !strings.Contains(string(b), "session-chrome") || !strings.Contains(string(b), "reopen") {
		t.Fatalf("audit: %s", b)
	}
	if w := reopen("mac", ``); w.Code != 200 || hasChrome((*calls)[len(*calls)-1].args) {
		t.Fatalf("본문 없음: %d", w.Code)
	}
	n := len(*calls)
	if w := reopen("device:dev-phone", `{"chrome":true}`); w.Code != 403 || !strings.Contains(w.Body.String(), "chrome-mac-only") || len(*calls) != n {
		t.Fatalf("휴대폰 다시 열기: %d %s", w.Code, w.Body)
	}
}

// 서버를 다시 켜도 chrome 표시가 남는다(세션 기록)
func TestChromeStored(t *testing.T) {
	b, _ := json.Marshal(sessRec{ID: "R-1", Chrome: true})
	var r sessRec
	if json.Unmarshal(b, &r) != nil || !r.Chrome || !strings.Contains(string(b), `"chrome":true`) {
		t.Fatalf("기록: %s", b)
	}
}

// 쉬는 중·끝난 살아 있는 세션 → 새 번호·chrome·같은 대화(--resume), 옛 세션은 보관함. 일하는 중·확인 필요·줄 선 글 409, 휴대폰 403.
func TestChromeRelaunch(t *testing.T) {
	s, st, calls := chromeSrv(t)
	dir := t.TempDir()
	add := func(id, state string, mut func(*Session)) *Session {
		x := &Session{ID: id, Project: DefaultID, Agent: "claude", State: state, ClaudeSID: "sid-" + id, Dir: dir, CreatedAt: time.Now(),
			Meta: json.RawMessage(`{"id":"` + id + `","text":"이전 일"}`), subs: map[chan struct{}]struct{}{}, term: &fakeTerm{}}
		if mut != nil {
			mut(x)
		}
		s.mu.Lock()
		s.sessions[id] = x
		s.mu.Unlock()
		return x
	}
	relaunch := func(actor, id, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/sessions/"+id+"/relaunch", strings.NewReader(body))
		r.SetPathValue("id", id)
		if strings.HasPrefix(actor, "device:") {
			r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
		} else {
			r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		}
		w := httptest.NewRecorder()
		s.relaunchSession(w, r)
		return w
	}
	claimed := add("D-99", "idle", nil)
	if !claimed.claimShelf() || relaunch("mac", "D-99", "{}").Code != 409 || len(*calls) != 0 {
		t.Fatal("중복 다시 열기")
	}
	add("D-01", "idle", nil)
	w := relaunch("mac", "D-01", `{"chrome":true}`)
	if w.Code != 200 {
		t.Fatalf("쉬는 중: %d %s", w.Code, w.Body)
	}
	var out struct{ ID, From string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	c := (*calls)[len(*calls)-1]
	args := strings.Join(c.args, " ")
	if out.ID == "" || out.ID == "D-01" || out.From != "D-01" || c.id != out.ID || !strings.Contains(args, "--resume") || !strings.Contains(args, "sid-D-01") || !hasChrome(c.args) {
		t.Fatalf("새 번호·대화·chrome: %+v %s", out, args)
	}
	if s.get("D-01") != nil || s.get(out.ID) == nil || !s.get(out.ID).snapshot().Chrome {
		t.Fatal("옛 세션이 남았거나 새 세션이 없음")
	}
	if it, ok := s.shelf.get("D-01"); !ok || it.Status != "archived" || it.Keep != "transcript" {
		t.Fatalf("보관함: %+v", it)
	}
	b, _ := os.ReadFile(filepath.Join(st, "audit.log"))
	if strings.Count(string(b), "session-chrome") != 1 || !strings.Contains(string(b), "relaunch D-01") {
		t.Fatalf("audit: %s", b)
	}
	// 끝난 세션도 되고, chrome 없이도 된다
	add("D-02", "idle", func(x *Session) { x.Ended = true })
	if w := relaunch("mac", "D-02", `{}`); w.Code != 200 || hasChrome((*calls)[len(*calls)-1].args) {
		t.Fatalf("끝난 세션: %d %s", w.Code, w.Body)
	}
	// 일하는 중·확인 필요·줄 선 글: 409, 옛 세션 그대로
	add("D-03", "working", nil)
	add("D-04", "waiting", func(x *Session) { x.Wait = &Wait{Kind: "permission"} })
	add("D-05", "idle", func(x *Session) { x.Pending = []PendingMsg{{ID: "p", Text: "줄 선 글"}} })
	n := len(*calls)
	for _, id := range []string{"D-03", "D-04", "D-05"} {
		if w := relaunch("mac", id, `{"chrome":true}`); w.Code != 409 || !strings.Contains(w.Body.String(), "busy") || s.get(id) == nil || len(*calls) != n {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body)
		}
	}
	// 휴대폰·주인 링크: 403, 옛 세션 그대로
	add("D-06", "idle", nil)
	for _, a := range []string{"device:dev-phone", "device:dev-master"} {
		if w := relaunch(a, "D-06", `{"chrome":true}`); w.Code != 403 || !strings.Contains(w.Body.String(), "chrome-mac-only") || s.get("D-06") == nil || len(*calls) != n {
			t.Fatalf("%s: %d %s", a, w.Code, w.Body)
		}
	}
	// 끝내기 전에 열 수 있는지 먼저: 폴더가 없거나 대화 번호가 없으면 옛 세션 그대로
	add("D-07", "idle", func(x *Session) { x.Dir = filepath.Join(dir, "없음") })
	add("D-08", "idle", func(x *Session) { x.ClaudeSID = "" })
	add("C-01", "idle", func(x *Session) { x.Agent = "codex" })
	for _, id := range []string{"D-07", "D-08", "C-01"} {
		if w := relaunch("mac", id, `{"chrome":true}`); w.Code != 400 || s.get(id) == nil || len(*calls) != n {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body)
		}
	}
	// 휴대폰 경유 허용 목록에 없다
	if _, ok := allowVia("POST", "/api/sessions/s1/relaunch"); ok {
		t.Fatal("relaunch가 경유 허용 목록에 있음")
	}
}

// snapshot에 chrome과 subOnly가 함께 나온다(Chrome으로 연 세션이 서브에이전트만 일하는 중)
func TestChromeWithSubOnly(t *testing.T) {
	x := &Session{ID: "R-1", Agent: "claude", State: "idle", Chrome: true,
		Subagents: &Subagents{Running: 1, Items: []SubItem{{ID: "a1", State: "running", StartAt: time.Now()}}}}
	sn := x.snapshot()
	b, _ := json.Marshal(&sn)
	if !sn.Chrome || !sn.SubOnly || sn.State != "working" || !strings.Contains(string(b), `"chrome":true`) || !strings.Contains(string(b), `"subOnly":true`) {
		t.Fatalf("snapshot: %s", b)
	}
}
