package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 불변식: 셸은 프로젝트 폴더에서 열고, 폴더가 지워진 프로젝트면 홈에서 연다. 모르는 프로젝트는 거절한다.
// Claude·Codex가 쓰는 Dir은 폴더가 없으면 그대로 실패한다(홈에 파일을 쓰지 않게).
func TestShellDir(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	proj := filepath.Join(root, "proj")
	_ = os.MkdirAll(home, 0o755)
	_ = os.MkdirAll(proj, 0o755)
	reg, err := loadRegistry(root, home, root, filepath.Join(root, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	reg.list = append(reg.list, Project{ID: "p1", Dir: proj}, Project{ID: "gone", Dir: filepath.Join(root, "gone")})

	if d, fb, err := reg.ShellDir("p1"); err != nil || fb || d != proj {
		t.Fatalf("프로젝트 폴더가 아님: %q %v %v", d, fb, err)
	}
	if d, fb, err := reg.ShellDir("gone"); err != nil || !fb || d != home {
		t.Fatalf("지워진 폴더면 홈이어야 함: %q %v %v", d, fb, err)
	}
	if _, err := reg.Dir("gone"); err == nil {
		t.Fatal("Claude·Codex용 Dir이 지워진 폴더를 받아들임")
	}
	if _, _, err := reg.ShellDir("nobody"); err == nil {
		t.Fatal("모르는 프로젝트를 받아들임")
	}
}
