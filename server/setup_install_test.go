package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fastInstallTimers(t *testing.T) {
	p, r, m, f, n := installPoll, installRecheck, installMaxWait, findToolFn, notifyReadyFn
	installPoll, installRecheck, installMaxWait = 2*time.Millisecond, 10*time.Millisecond, 150*time.Millisecond
	t.Cleanup(func() { installPoll, installRecheck, installMaxWait, findToolFn, notifyReadyFn = p, r, m, f, n })
}

func installSrv(id string) (*Server, *Session) {
	sess := &Session{ID: id}
	s := &Server{sessions: map[string]*Session{id: sess}}
	s.tools.installing = map[string]string{"codex": id}
	s.tools.at = time.Now() // 뒤에서 도는 전체 다시 찾기가 시험 숫자에 끼지 않게
	return s, sess
}

func waitDone(t *testing.T, done chan struct{}) {
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("watchInstall가 끝나지 않음")
	}
}

// 셸이 열린 채 찾으면 바로 준비됨(installing 풀림, 알림 한 번)
func TestWatchInstallReadyWhileOpen(t *testing.T) {
	fastInstallTimers(t)
	var calls, notes atomic.Int32
	findToolFn = func(string) toolState {
		if calls.Add(1) >= 2 {
			return toolState{Found: true, Path: "/x/codex"}
		}
		return toolState{}
	}
	notifyReadyFn = func(_ *Server, _ *Session, title, _ string) {
		if title == "Codex 준비됨" {
			notes.Add(1)
		}
	}
	s, sess := installSrv("기-02")
	if v := s.tools.view(s); v != nil { // 한 번도 찾지 않았으면 tools 칸 없음
		t.Fatalf("첫 찾기 전: %v", v)
	}
	s.tools.set("codex", toolState{})
	if v := s.tools.view(s); v["codex"].(toolState).Installing != "기-02" || v["codex"].(toolState).Cmd != installCmds["codex"].cmd || v["git"].(toolState).Cmd == "" {
		t.Fatalf("열린 동안 installing: %v", v)
	}
	done := make(chan struct{})
	go func() { s.watchInstall("codex", "Codex", "기-02"); close(done) }()
	waitDone(t, done)
	if sess.snapshot().Exited || notes.Load() != 1 || calls.Load() != 2 {
		t.Fatalf("열린 채 준비됨: exited=%v notes=%d calls=%d", sess.snapshot().Exited, notes.Load(), calls.Load())
	}
	if v := s.tools.view(s); v["codex"].(toolState).Installing != "" || !v["codex"].(toolState).Found {
		t.Fatalf("준비됨 뒤: %v", v)
	}
}

// 셸을 닫으면 마지막으로 한 번 더 찾는다
func TestWatchInstallRecheckOnClose(t *testing.T) {
	fastInstallTimers(t)
	installRecheck = time.Hour // 열린 동안 다시 찾기는 없게: 닫을 때 한 번만 보이게
	var calls atomic.Int32
	findToolFn = func(string) toolState { calls.Add(1); return toolState{} }
	notifyReadyFn = func(*Server, *Session, string, string) { t.Error("못 찾았는데 알림") }
	s, sess := installSrv("기-03")
	done := make(chan struct{})
	go func() { s.watchInstall("codex", "Codex", "기-03"); close(done) }()
	time.Sleep(20 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("닫기 전 찾기: %d", calls.Load())
	}
	sess.mu.Lock()
	sess.Exited = true
	sess.mu.Unlock()
	waitDone(t, done)
	if calls.Load() != 1 || s.tools.installing["codex"] != "" {
		t.Fatalf("닫을 때 한 번 더: calls=%d installing=%q", calls.Load(), s.tools.installing["codex"])
	}
}

// 10분(시험에선 짧게)이 지나면 installing 없음
func TestWatchInstallTimeout(t *testing.T) {
	fastInstallTimers(t)
	findToolFn = func(string) toolState { return toolState{} }
	notifyReadyFn = func(*Server, *Session, string, string) { t.Error("못 찾았는데 알림") }
	s, sess := installSrv("기-04")
	done := make(chan struct{})
	go func() { s.watchInstall("codex", "Codex", "기-04"); close(done) }()
	waitDone(t, done)
	if sess.snapshot().Exited {
		t.Fatal("셸은 그대로 열려 있어야 함")
	}
	if v := s.tools.view(s); v["codex"].(toolState).Installing != "" {
		t.Fatalf("시간 넘은 뒤 installing: %v", v)
	}
}

// 이 Mac 화면만, 모르는 키 400, 열린 셸은 다시 씀
func TestSetupInstallGate(t *testing.T) {
	s, _ := installSrv("기-05")
	call := func(actor, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/setup/install", strings.NewReader(body))
		if actor != "" {
			r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		}
		w := httptest.NewRecorder()
		s.setupInstall(w, r)
		return w
	}
	for _, a := range []string{"", "session:R-1", "peer:x"} {
		if w := call(a, `{"install":"codex"}`); w.Code != 403 || !strings.Contains(w.Body.String(), "mac-only") {
			t.Fatalf("%q: %d %s", a, w.Code, w.Body)
		}
	}
	rr := httptest.NewRequest("POST", "/api/setup/install", strings.NewReader(`{"install":"codex"}`))
	rr = rr.WithContext(context.WithValue(rr.Context(), rtcAuthKey{}, "dev-1")) // 휴대폰(데이터 채널)
	w := httptest.NewRecorder()
	s.setupInstall(w, rr)
	if w.Code != 403 {
		t.Fatalf("휴대폰: %d", w.Code)
	}
	for _, b := range []string{`{"install":"brew"}`, `{"install":"rm -rf ~"}`, `{"cmd":"echo"}`, `nope`} {
		if w := call("mac", b); w.Code != 400 || !strings.Contains(w.Body.String(), "bad-install") {
			t.Fatalf("%s: %d %s", b, w.Code, w.Body)
		}
	}
	if w := call("mac", `{"install":"codex"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"reused":true`) || !strings.Contains(w.Body.String(), "기-05") {
		t.Fatalf("열린 셸 다시 씀: %d %s", w.Code, w.Body)
	}
	if _, ok := allowVia("POST", "/api/setup/install"); ok {
		t.Fatal("via 허용 목록에 있으면 안 됨")
	}
}

// git은 xcode-select -p로(git을 부르지 않음), claude·codex는 PATH 밖 자리도 본다
func TestFindToolGitAndDirs(t *testing.T) {
	old := xcodeSelectPath
	t.Cleanup(func() { xcodeSelectPath = old })
	dir := t.TempDir()
	xcodeSelectPath = func() (string, error) { return dir, nil }
	if st := findTool("git"); !st.Found && !isExec("/opt/homebrew/bin/git") && !isExec("/usr/local/bin/git") {
		t.Fatalf("xcode-select 있음: %+v", st)
	}
	xcodeSelectPath = func() (string, error) { return "", errors.New("exit 2") }
	if st := findTool("git"); st.Found && st.From == "xcode-select" {
		t.Fatalf("xcode-select 없음: %+v", st)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	ds := strings.Join(cliDirs(), "\n")
	for _, want := range []string{filepath.Join(home, ".local", "bin"), filepath.Join(home, ".claude", "local"), filepath.Join(home, ".npm-global", "bin"), "/opt/homebrew/bin", "/usr/local/bin"} {
		if !strings.Contains(ds, want) {
			t.Fatalf("자리 빠짐: %s", want)
		}
	}
	_ = os.MkdirAll(filepath.Join(home, ".nvm", "versions", "node", "v22.1.0", "bin"), 0o700)
	if !strings.Contains(strings.Join(cliDirs(), "\n"), "v22.1.0") {
		t.Fatal("nvm 자리 빠짐")
	}
}

// 설치 명령은 고정 목록 셋뿐, 웹 글은 들어가지 않는다
func TestInstallCmdsFixed(t *testing.T) {
	if len(installCmds) != 3 {
		t.Fatalf("항목 수: %d", len(installCmds))
	}
	if !strings.Contains(installCmds["git"].cmd, "xcode-select --install") || strings.Contains(installCmds["codex"].cmd, "npm") {
		t.Fatal("명령 모양")
	}
}
