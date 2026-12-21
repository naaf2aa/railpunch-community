package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 실제 CLI에 계정이나 네트워크를 연결하지 않고, 같은 시험 실행 파일을
// codex.exe로 실행해 보관 프로세스와 자식 사이의 표준 입력을 확인한다.
func TestWindowsPlanStdin(t *testing.T) {
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "codex.exe")
	if err = os.Link(self, exe); err != nil {
		b, e := os.ReadFile(self)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(exe, b, 0700); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	file := filepath.Join(dir, "한글 계획.txt")
	input := strings.Repeat("첫 지시문 한글\n", 8192)
	if err = os.WriteFile(file, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	args := runInShellStdin("codex", file, "-test.run=^TestPlanInputChild$", "-")
	term, _, err := openTerminal(dir, "plan", args, dir, append(os.Environ(), "RP_PLAN_TEST=1"), 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	defer term.Kill()
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("지시문 파일이 남아 있음")
	}
	out, err := io.ReadAll(term)
	if err != nil || term.Wait() != 0 || !bytes.Equal(out, []byte(input)) {
		t.Fatalf("표준 입력 불일치: %d bytes, %v", len(out), err)
	}
}

func TestPlanInputChild(t *testing.T) {
	if os.Getenv("RP_PLAN_TEST") != "1" || !strings.EqualFold(filepath.Base(os.Args[0]), "codex.exe") {
		t.Skip("계획 표준 입력 시험의 자식만 실행")
	}
	if _, err := io.Copy(os.Stdout, os.Stdin); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}
