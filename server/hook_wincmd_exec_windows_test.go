package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// 시험 실행 파일 사본을 훅 실행 파일로 쓴다. RP_HOOK_PROBE가 있으면 받은 인자와 stdin을 적고 exit 2로 끝낸다(TestMain보다 먼저).
func init() {
	if f := os.Getenv("RP_HOOK_PROBE"); f != "" && len(os.Args) > 1 && os.Args[1] == "codex-hook" {
		in, _ := io.ReadAll(os.Stdin)
		_ = os.WriteFile(f, []byte(strings.Join(os.Args[1:], " ")+"|"+string(in)), 0o600)
		os.Exit(2)
	}
}

// R35 B6: 공백·괄호·&·한글이 든 폴더의 실행 파일을 winHookCommand 글 그대로 cmd·PowerShell·Git Bash로 돌려 본다.
// Claude Code(Node)는 cmd.exe /d /s /c "…"로, Git Bash 설정이면 bash -c로 훅을 돈다. Codex는 실기에서 확인.
// 8.3 짧은 이름 꼴과, 8.3이 없을 때의 LocalAppData 연결 꼴을 둘 다 돈다(8.3이 켜진 볼륨에서도 연결 꼴을 시험).
func TestWinHookCommandRunsInShells(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "R & D (테스트) x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "railpunch.exe")
	copyFile(t, self, exe)
	t.Cleanup(func() { removeHookAlias(exe) })
	noShort := func(string) string { return "" }
	for name, short := range map[string]func(string) string{"8.3": shortPathName, "연결": noShort} {
		t.Run(name, func(t *testing.T) {
			line := winHookCommand(exe, "decide=1", short, hookAliasExe)
			if strings.HasPrefix(line, `"`) {
				if name == "8.3" {
					t.Skipf("이 볼륨은 8.3 짧은 이름이 없음(연결 꼴에서 시험): %s", line)
				}
				t.Fatalf("LocalAppData 연결을 만들지 못해 인용 꼴: %s", line)
			}
			runHookLineInShells(t, line)
		})
	}
}

func runHookLineInShells(t *testing.T, line string) {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "probe.txt")
	env := append(os.Environ(), "RP_HOOK_PROBE="+marker)
	shells := map[string]*exec.Cmd{}
	c := exec.Command(os.Getenv("ComSpec"))
	if c.Path == "" {
		c = exec.Command("cmd.exe")
	}
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + line + `"`}
	shells["cmd"] = c
	shells["powershell"] = exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", line)
	for _, b := range []string{os.Getenv("CLAUDE_CODE_GIT_BASH_PATH"), `C:\Program Files\Git\bin\bash.exe`} {
		if b != "" {
			if _, err := os.Stat(b); err == nil {
				shells["git-bash"] = exec.Command(b, "-c", line)
				break
			}
		}
	}
	const stdin = `{"hook":"입력 & (x)"}`
	for name, cmd := range shells {
		_ = os.Remove(marker)
		cmd.Env = env
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		got, _ := os.ReadFile(marker)
		if string(got) != "codex-hook decide=1|"+stdin {
			t.Errorf("%s: %q err=%v out=%s", name, got, err, out)
			continue
		}
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Errorf("%s: exit 2가 사라짐 err=%v", name, err)
			continue
		}
		// PowerShell -Command는 마지막 외부 명령이 실패하면 프로세스 종료 코드를 1로 바꾼다(셸 규칙). 막힘(0 아님)만 본다.
		if code := ee.ExitCode(); (name == "powershell" && code == 0) || (name != "powershell" && code != 2) {
			t.Errorf("%s: 종료 코드 %d", name, code)
		}
	}
}

// 시험이 만든 LocalAppData 연결만 지운다(연결만 지워지고 대상 폴더는 남는다).
func removeHookAlias(exe string) {
	if a := hookAliasExe(exe); a != "" {
		_ = os.Remove(filepath.Dir(a))
	}
}

// 연결은 같은 실행 파일을 가리키고, 다시 불러도 같은 경로이며, 다른 곳을 가리키도록 바뀌었으면 고쳐 만든다.
func TestHookAliasExeJunction(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "공백 & (괄호) %PATH% x")
	other := filepath.Join(t.TempDir(), "다른 곳")
	for _, d := range []string{dir, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(dir, "railpunch.exe")
	copyFile(t, self, exe)
	copyFile(t, self, filepath.Join(other, "railpunch.exe"))
	t.Cleanup(func() { removeHookAlias(exe) })
	a := hookAliasExe(exe)
	if a == "" || !hookPathSafe(winSlash(a)) {
		t.Fatalf("별칭 없음/안전하지 않음: %q", a)
	}
	same := func() bool {
		x, err1 := os.Stat(a)
		y, err2 := os.Stat(exe)
		return err1 == nil && err2 == nil && os.SameFile(x, y)
	}
	if !same() {
		t.Fatal("별칭이 같은 파일이 아님")
	}
	if b := hookAliasExe(exe); b != a {
		t.Fatalf("다시 부르면 경로가 바뀜: %s != %s", b, a)
	}
	link := filepath.Dir(a)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := createJunction(link, other); err != nil {
		t.Fatal(err)
	}
	if same() {
		t.Fatal("시험 준비: 다른 곳을 가리키게 하지 못함")
	}
	if b := hookAliasExe(exe); b != a || !same() {
		t.Fatalf("어긋난 연결을 고치지 못함: %q", b)
	}
	if _, err := os.Stat(filepath.Join(other, "railpunch.exe")); err != nil {
		t.Fatal("연결을 고치다 대상 폴더 내용을 지움")
	}
}

// 연결 자리에 보통 파일·폴더·다른 종류 링크가 있으면 지우지 않고 "".
func TestHookAliasExeKeepsNonJunction(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "자리 시험")
	other := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "railpunch.exe")
	copyFile(t, self, exe)
	t.Cleanup(func() { removeHookAlias(exe) })
	a := hookAliasExe(exe)
	if a == "" {
		t.Fatal("별칭 없음")
	}
	link := filepath.Dir(a)
	cases := map[string]func() error{
		"파일":   func() error { return os.WriteFile(link, []byte("x"), 0o600) },
		"빈 폴더": func() error { return os.Mkdir(link, 0o700) },
		"폴더": func() error {
			if err := os.Mkdir(link, 0o700); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(link, "keep.txt"), []byte("x"), 0o600)
		},
		"심볼릭 링크": func() error { return os.Symlink(other, link) },
	}
	for name, put := range cases {
		t.Run(name, func(t *testing.T) {
			if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if err := put(); err != nil {
				if name == "심볼릭 링크" {
					t.Skipf("심볼릭 링크를 만들 권한 없음: %v", err)
				}
				t.Fatal(err)
			}
			before, err := os.Lstat(link)
			if err != nil {
				t.Fatal(err)
			}
			if b := hookAliasExe(exe); b != "" {
				t.Fatalf("연결이 아닌 자리를 썼음: %q", b)
			}
			after, err := os.Lstat(link)
			if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
				t.Fatalf("자리를 바꿈: err=%v", err)
			}
			if name == "폴더" {
				if _, err := os.Stat(filepath.Join(link, "keep.txt")); err != nil {
					t.Fatal("폴더 내용이 사라짐")
				}
				_ = os.Remove(filepath.Join(link, "keep.txt"))
			}
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
		})
	}
	if b := hookAliasExe(exe); b != a {
		t.Fatalf("자리를 비운 뒤 다시 만들지 못함: %q", b)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}
