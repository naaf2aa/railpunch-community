//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func stateDir(home string) string { return filepath.Join(home, ".hatch") }

// 사용자가 평소 쓰는 셸. Mac은 보통 zsh.
func userShell() string {
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	for _, p := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "/bin/sh"
}

func findShell(name string) (string, error) {
	for _, p := range []string{"/bin/" + name, "/usr/bin/" + name, "/opt/homebrew/bin/" + name, "/usr/local/bin/" + name} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("이 컴퓨터에 %s 명령이 없습니다", name)
}

// 로그인 셸(-l)로 열어서 ~/.zprofile·~/.zshrc 같은 평소 설정을 읽는다.
func shellArgs(kind string) ([]string, error) {
	switch kind {
	case "shell":
		return []string{userShell(), "-l"}, nil
	case "zsh", "bash":
		p, err := findShell(kind)
		if err != nil {
			return nil, err
		}
		return []string{p, "-l"}, nil
	}
	return nil, fmt.Errorf("모르는 셸입니다: %s", kind)
}

func runInShell(prog string, args ...string) []string {
	if p := cliFromEnv(prog); p != "" { // 배포판: 앱이 찾아 둔 절대 경로(envfile.go). 로그인 셸 설정은 그대로 읽는다
		return append([]string{userShell(), "-l", "-c", `exec "$0" "$@"`, p}, args...)
	}
	return append([]string{userShell(), "-l", "-c", `exec ` + prog + ` "$@"`, prog}, args...)
}

// runInShellStdin: runInShell과 같되, file을 표준 입력으로 연 뒤 바로 지우고 실행한다(지시문을 명령줄에 싣지 않는다, initprompt.go).
// $1이 파일 경로, 나머지가 프로그램 인자.
func runInShellStdin(prog, file string, args ...string) []string {
	const tail = `F=$1; shift; exec 3<"$F" || exit 1; rm -f "$F"; exec `
	if p := cliFromEnv(prog); p != "" {
		return append([]string{userShell(), "-l", "-c", tail + `"$0" "$@" <&3 3<&-`, p, file}, args...)
	}
	return append([]string{userShell(), "-l", "-c", tail + prog + ` "$@" <&3 3<&-`, prog, file}, args...)
}

// redirectStd: 표준 출력·오류(fd 1·2)를 f로(런타임 패닉은 fd 2에 바로 쓴다). S35 배포판 로그.
func redirectStd(f *os.File) {
	_ = unix.Dup2(int(f.Fd()), 1)
	_ = unix.Dup2(int(f.Fd()), 2)
}

// loginShell: findCLI가 「command -v」를 물을 셸(envfile.go).
func loginShell() string { return userShell() }
