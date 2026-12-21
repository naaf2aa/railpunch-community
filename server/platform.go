package main

import (
	"io"
	"os"
	"path/filepath"
)

// 운영체제마다 달라지는 것은 platform_*.go에 모은다.
// Mac·Linux는 platform_unix.go, Windows는 platform_windows.go.
//   - openTerminal: 가상 터미널(PTY)을 열고 프로그램을 띄운다. Mac·Linux는 보관 프로세스(hold_unix.go)를 거쳐 서버를 다시 켜도 남는다.
//   - attachHeld: 다시 켠 서버가 남아 있는 세션에 다시 붙는다.
//   - shellArgs: 셸 하나를 연다(zsh, bash, 또는 사용자의 기본 셸).
//   - runInShell: claude·codex를 평소 터미널과 같은 PATH로 실행한다.
//   - stateDir: 토큰과 프로젝트 목록을 두는 곳.

// Terminal은 열린 가상 터미널이다.
type Terminal interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
	Wait() int // 프로그램이 끝날 때까지 기다려 종료 코드를 돌려준다
	Kill()
}

// 셸 종류. 화면의 에이전트 선택과 같은 이름을 쓴다.
var shellKinds = map[string]bool{"shell": true, "zsh": true, "bash": true}

func defaultProjectDir(home string) string { return filepath.Join(home, "Railpunch") }
func defaultRoot(home string) string       { return filepath.Join(home, "dev") }

// createProjectDir는 실제 홈 안의 프로젝트 루트를 연 뒤 그 안에 폴더를 만든다.
func (r *Registry) createProjectDir(name string) (string, error) {
	home, err := filepath.EvalSymlinks(r.home)
	if err != nil {
		return "", err
	}
	configured, err := filepath.Abs(r.root)
	if err != nil {
		return "", err
	}
	root, err := r.checkDir(configured)
	if err != nil {
		if _, statErr := os.Lstat(configured); !os.IsNotExist(statErr) {
			return "", err
		}
		rel, relErr := localRel(r.home, configured)
		if relErr != nil {
			return "", err
		}
		root = filepath.Join(home, rel)
	}
	rel, err := localRel(home, root)
	if err != nil {
		return "", err
	}
	dir, err := openLocalDir(home, rel, true, 0o755)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	child, err := localChildDir(dir, name, true, 0o755)
	if err != nil {
		return "", err
	}
	child.Close()
	return filepath.Join(root, name), nil
}
