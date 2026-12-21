package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func init() { codexScreenOK = func(bool) bool { return false } }

func TestCodexScreenArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("가짜 CLI는 셸 스크립트")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	withCodexMCP(t, false, "")
	old := codexScreenOK
	codexScreenOK = codexScreenSupported
	t.Cleanup(func() { codexScreenOK = old })
	fake := filepath.Join(home, "codex")
	for _, tc := range []struct {
		help string
		want bool
	}{
		{"echo old", false},
		{"echo --no-alt-screen; exit 1", false},
		{"echo --no-alt-screen", true},
	} {
		if err := os.WriteFile(fake, []byte("#!/bin/sh\n[ \"$*\" = --help ] || exit 2\n"+tc.help+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(fake, timeLater(), timeLater()); err != nil {
			t.Fatal(err)
		}
		for _, b := range []bool{false, true} {
			args, err := command("codex", "", permAutoEdit, b, home)
			if err != nil || slices.Contains(args, "--no-alt-screen") != tc.want || !slices.Contains(args, "--approve-for-me") {
				t.Fatalf("새 세션: %s, 경계 %v, 오류 %v", tc.help, b, err)
			}
			if slices.Contains(codexArgs(b), "--no-alt-screen") {
				t.Fatal("exec 공통 인자에 화면 옵션")
			}
		}
	}
}

func TestCodexScreenParallel(t *testing.T) {
	withCodexMCP(t, false, "")
	old := codexScreenOK
	t.Cleanup(func() { codexScreenOK = old })
	started := make(chan struct{})
	codexScreenOK = func(bool) bool { close(started); return true }
	codexMCPOK = func() bool {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Error("MCP 검사 중 화면 검사가 시작되지 않음")
		}
		return false
	}
	if !slices.Contains(codexTUIArgs(false), "--no-alt-screen") {
		t.Fatal("화면 옵션 누락")
	}
}

func TestCodexScreenRetry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("가짜 CLI는 셸 스크립트")
	}
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("PATH", d)
	if err := os.WriteFile(filepath.Join(d, "codex"), []byte(`#!/bin/sh
case "$*" in
  "resume --help") echo old; exit 0 ;;
  "--help") echo --no-alt-screen ;;
  "mcp add --help") echo --bearer-token-env-var ;;
  *) exit 2 ;;
esac
[ -f "$HOME/ready" ] || exit 1
`), 0700); err != nil {
		t.Fatal(err)
	}
	if codexScreenSupported(false) || codexMCPSupported() {
		t.Fatal("실패한 도움말을 신뢰함")
	}
	if err := os.WriteFile(filepath.Join(d, "ready"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if codexScreenSupported(false) || codexMCPSupported() {
		t.Fatal("실패 직후 중복 검사")
	}
	for _, c := range []*codexHelpCache{&codexScreenCache, &codexMCPCache} {
		c.Lock()
		c.retryAt = time.Now().Add(-time.Second)
		c.Unlock()
	}
	if !codexScreenSupported(false) || !codexMCPSupported() || codexScreenSupported(true) {
		t.Fatal("재시도 또는 resume 독립 검사 실패")
	}
}
