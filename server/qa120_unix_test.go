//go:build !windows

package main

// c. 설치 도우미 새 셸 길(1.2.0 QA, 기획 12/10): 진짜 zsh 세션을 기본 프로젝트에 연다.
// 진짜 설치를 돌리지 않게 installCmds를 해 없는 명령으로 바꾼다. 전역을 바꾸므로 t.Parallel을 쓰지 않고 defer로 되돌린다.
// 띄운 셸과 보관 프로세스는 셸이 알려 준 PID로만 끈다(패턴으로 끄지 않음).

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain: 세션 보관 프로세스는 서버 실행 파일을 「hold」로 다시 띄운다(hold_unix.go openTerminal).
// 시험 중에는 그 실행 파일이 시험 바이너리라 여기서 main.go와 같은 갈래를 탄다. 그 밖은 보통 시험 그대로.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "hold" {
		runHolder(os.Args[2:])
		return
	}
	os.Exit(m.Run())
}

func TestQA120SetupInstallOpensShell(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home) // 사용자 ~/.zshrc를 읽지 않게
	st := t.TempDir()
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: home, State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	oldCmds, oldFind, oldNotify, oldPoll, oldRe := installCmds, findToolFn, notifyReadyFn, installPoll, installRecheck
	defer func() {
		installCmds, findToolFn, notifyReadyFn, installPoll, installRecheck = oldCmds, oldFind, oldNotify, oldPoll, oldRe
	}()
	installCmds = map[string]struct{ label, cmd string }{
		"codex": {"Codex", `echo "qa120-pid:$$:$PPID"`},
	}
	installPoll, installRecheck = 20*time.Millisecond, 50*time.Millisecond
	found := make(chan struct{})
	findToolFn = func(name string) toolState {
		select {
		case <-found:
			return toolState{Found: true, Path: "/qa/" + name, From: "path"}
		default:
			return toolState{}
		}
	}
	ready := make(chan string, 1)
	notifyReadyFn = func(_ *Server, sess *Session, title, _ string) { ready <- sess.ID + " " + title }

	call := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/setup/install", strings.NewReader(`{"install":"codex"}`))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		w := httptest.NewRecorder()
		s.setupInstall(w, r)
		return w
	}
	w := call()
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"reused":false`) {
		t.Fatalf("설치 셸: %d %s", w.Code, w.Body)
	}
	id := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(w.Body.String())[1]
	sess := s.get(id)
	if sess == nil {
		t.Fatal("세션이 없음")
	}

	// 셸이 고정 명령을 그대로 돌려 PID를 알려 줄 때까지(끄기용)
	pidRe := regexp.MustCompile(`qa120-pid:(\d+):(\d+)`)
	var shellPID, holdPID int
	deadline := time.Now().Add(15 * time.Second)
	for shellPID == 0 && time.Now().Before(deadline) {
		sess.mu.Lock()
		out := string(sess.buf)
		sess.mu.Unlock()
		if m := pidRe.FindStringSubmatch(out); m != nil {
			shellPID, _ = strconv.Atoi(m[1])
			holdPID, _ = strconv.Atoi(m[2])
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer func() { // 그 PID로만 끈다
		sess.kill()
		for _, pid := range []int{shellPID, holdPID} {
			if pid > 1 && pid != os.Getpid() {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	}()
	if shellPID == 0 {
		t.Fatal("셸이 고정 명령을 돌리지 않음(15초)")
	}

	snap := sess.snapshot()
	if snap.Agent != "zsh" || snap.Project != DefaultID || snap.Prompt != installCmds["codex"].cmd || snap.CreatedBy != "mac" {
		t.Fatalf("세션 칸: agent %q project %q prompt %q by %q", snap.Agent, snap.Project, snap.Prompt, snap.CreatedBy)
	}
	if !strings.Contains(string(snap.Meta), "Codex 설치") {
		t.Fatalf("티켓 제목: %s", snap.Meta)
	}
	// 같은 단추 다시: 새 셸 없이 같은 id
	if w := call(); w.Code != 200 || !strings.Contains(w.Body.String(), `"reused":true`) || !strings.Contains(w.Body.String(), id) {
		t.Fatalf("다시 누름: %d %s", w.Code, w.Body)
	}
	s.mu.Lock()
	n := len(s.sessions)
	s.mu.Unlock()
	if n != 1 {
		t.Fatalf("세션 수 %d", n)
	}
	// audit setup-install 한 줄(세션 id·키)
	b, _ := os.ReadFile(filepath.Join(st, "audit.log"))
	if !strings.Contains(string(b), "setup-install") || !strings.Contains(string(b), id) || !strings.Contains(string(b), "codex") {
		t.Fatalf("audit: %s", b)
	}
	// 셸이 열린 채 찾으면 준비됨(installing 풀림)
	close(found)
	select {
	case got := <-ready:
		if got != id+" Codex 준비됨" {
			t.Fatalf("알림: %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("준비됨이 오지 않음")
	}
	s.tools.mu.Lock()
	left := s.tools.installing["codex"]
	s.tools.mu.Unlock()
	if left != "" {
		t.Fatalf("installing이 남음: %q", left)
	}
}
