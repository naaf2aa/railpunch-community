package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// 대리 파일이 진짜 claude·codex를 찾아 Railpunch 인자를 붙이고, 비대화형 명령·Railpunch 밖에서는 그대로 넘기는지
func TestShellShim(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	fake := filepath.Join(home, "realbin")
	_ = os.MkdirAll(fake, 0o700)
	if err := os.WriteFile(filepath.Join(fake, "claude"), []byte("#!/bin/sh\necho REAL-claude \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fake, "codex"), []byte(`#!/bin/sh
if [ "$1" = --help ]; then echo probe > "$HOME/probe"; exit 0; fi
echo REAL-codex "$@"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	args, env, err := shellShim("T-01", []string{"/bin/zsh", "-l"}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if args[0] != "/bin/zsh" {
		t.Fatalf("args %v", args)
	}
	bin := filepath.Join(home, ".hatch", "shim", "T-01", "bin")
	run := func(hook bool, prog string, a ...string) string {
		c := exec.Command(filepath.Join(bin, prog), a...)
		c.Env = []string{"PATH=" + bin + ":" + fake + ":/usr/bin:/bin", "HOME=" + home}
		if hook {
			c.Env = append(c.Env, "HATCH_HOOK_URL=http://x")
		}
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", prog, err, out)
		}
		return string(out)
	}
	for _, a := range [][]string{nil, {"resume", "--last"}, {"fork"}, {"exec"}, {"-m", "model", "exec"}} {
		if strings.Contains(run(true, "codex", a...), "--no-alt-screen") {
			t.Errorf("수동 실행 인자 변경: %v", a)
		}
	}
	if strings.Count(run(true, "codex", "resume", "--no-alt-screen"), "--no-alt-screen") != 1 {
		t.Fatal("사용자가 준 화면 옵션을 그대로 전달해야 함")
	}
	if _, err := os.Stat(filepath.Join(home, "probe")); !os.IsNotExist(err) {
		t.Fatal("수동 실행에서 도움말 검사")
	}
	// 자료 경계 꺼짐(기본): 사용자 MCP와 합쳐지도록 --strict-mcp-config 없이 Railpunch MCP만 더한다
	if out := run(true, "claude", "고쳐 줘"); !strings.HasPrefix(out, "REAL-claude --mcp-config") || strings.Contains(out, "--strict-mcp-config") || strings.Contains(out, "자료 경계") || !strings.HasSuffix(strings.TrimSpace(out), "고쳐 줘") {
		t.Fatalf("claude(경계 꺼짐): %s", out)
	}
	if out := run(true, "codex", "resume"); strings.Contains(out, codexBoundaryText()[:30]) {
		t.Fatalf("codex(경계 꺼짐)에 경계 규칙: %s", out)
	}
	// 자료 경계 켜짐: --strict-mcp-config와 경계 규칙
	if _, _, err := shellShim("T-01", []string{"/bin/zsh", "-l"}, true, ""); err != nil {
		t.Fatal(err)
	}
	if out := run(true, "claude", "고쳐 줘"); !strings.Contains(out, "--strict-mcp-config --settings") || !strings.Contains(out, "자료 경계") {
		t.Fatalf("claude(경계 켜짐): %s", out)
	}
	if out := run(true, "codex", "resume"); !strings.Contains(out, "developer_instructions") {
		t.Fatalf("codex(경계 켜짐)에 경계 규칙 없음: %s", out)
	}
	if out := run(true, "claude", "-p", "hi"); strings.TrimSpace(out) != "REAL-claude -p hi" {
		t.Fatalf("claude -p: %s", out)
	}
	if out := run(false, "claude", "x"); strings.TrimSpace(out) != "REAL-claude x" {
		t.Fatalf("Railpunch 밖: %s", out)
	}
	if out := run(true, "codex", "resume"); !strings.Contains(out, "notify=") || !strings.HasSuffix(strings.TrimSpace(out), "resume") {
		t.Fatalf("codex: %s", out)
	}
	if out := run(true, "codex", "login"); strings.TrimSpace(out) != "REAL-codex login" {
		t.Fatalf("codex login: %s", out)
	}
	st, _ := os.ReadFile(filepath.Join(home, ".hatch", "shim", "T-01", "claude-settings.json"))
	if !strings.Contains(string(st), "PermissionRequest") || strings.Contains(string(st), "\"sandbox\"") || strings.Contains(strings.ReplaceAll(string(st), "%HATCH_HOOK_TOKEN=", ""), "HATCH_HOOK_TOKEN=") { // curl --variable %HATCH_HOOK_TOKEN=(값 없는 이름, hookcurl.go)은 빼고 본다
		t.Fatal("설정에 훅이 없거나 샌드박스·토큰 값이 들어감")
	}
	var zd string
	for _, e := range env {
		if strings.HasPrefix(e, "ZDOTDIR=") {
			zd = strings.TrimPrefix(e, "ZDOTDIR=")
		}
	}
	if zd == "" {
		t.Fatal("zsh에 ZDOTDIR이 없음")
	}
	// 사용자 .zshrc가 PATH 앞에 다른 claude를 넣어도, 대리 파일 폴더가 맨 앞이어야 한다
	_ = os.WriteFile(filepath.Join(home, ".zshrc"), []byte("export PATH=\""+fake+":$PATH\"\n"), 0o600)
	if _, err := os.Stat("/bin/zsh"); err == nil {
		c := exec.Command("/bin/zsh", "-l", "-i", "-c", `print -r -- "$(command -v claude)|$ZDOTDIR"`)
		c.Env = append([]string{"HOME=" + home, "TERM=dumb"}, env...)
		out, err := c.Output()
		if err != nil {
			t.Fatalf("zsh: %v", err)
		}
		got := strings.TrimSpace(string(out))
		if got != filepath.Join(bin, "claude")+"|"+home {
			t.Fatalf("zsh 안 claude·ZDOTDIR: %q", got)
		}
	}
	dropShim("T-01")
	if _, err := os.Stat(bin); !os.IsNotExist(err) {
		t.Fatal("지우지 않음")
	}
}
