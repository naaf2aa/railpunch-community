//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func stateDir(home string) string {
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "Railpunch") // %APPDATA%\Railpunch
	}
	return filepath.Join(home, ".hatch")
}

const psUTF8 = "[Console]::InputEncoding=[Console]::OutputEncoding=$OutputEncoding=[Text.UTF8Encoding]::new($false);"

func shellArgs(kind string) ([]string, error) {
	switch kind {
	case "shell":
		p, err := exec.LookPath("pwsh.exe")
		if err != nil {
			p = "powershell.exe"
		}
		return []string{p, "-NoLogo", "-NoExit", "-Command", psUTF8}, nil
	case "bash", "zsh":
		return nil, errors.New("Windows 시험판에서는 PowerShell을 선택해 주세요")
	}
	return nil, fmt.Errorf("모르는 셸입니다: %s", kind)
}

func runInShell(prog string, args ...string) []string {
	return append([]string{prog}, args...)
}

// 비대화형 계획 비교에서만 사용한다. 입력 파일은 자식 프로세스의 stdin으로 연다.
func runInShellStdin(prog, file string, args ...string) []string {
	return append([]string{"", file, prog}, args...)
}

// redirectStd: Windows는 아직 log 출력만 돌린다(배포판은 Mac 먼저).
func redirectStd(f *os.File) {}

// loginShell: Windows는 로그인 셸로 찾지 않는다(findCLI가 부르지 않음).
func loginShell() string { return "" }
