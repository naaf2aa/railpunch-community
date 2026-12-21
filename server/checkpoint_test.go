package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// S39: 시작점 찍기(사용자 index·브랜치 그대로) → 바뀐 파일 세기 → 되돌리기 → 다시 되돌리기.
func TestCheckpoint(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	write := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(dir, p)); return string(b) }

	// git 아님 → 시작점 없음
	if c, _, err := saveCheckpoint(t.TempDir(), "start", "D-01"); c != "" || err != nil {
		t.Fatalf("git 아닌 폴더: %q %v", c, err)
	}
	git("init", "-q")
	write(".gitignore", "secret.env\n")
	write("a.txt", "A0")
	write("del.txt", "D0")
	git("add", ".")
	git("commit", "-qm", "init")
	write("a.txt", "A1")      // 커밋 안 한 변경
	write("staged.txt", "S0") // 추가하고 stage
	git("add", "staged.txt")
	write("untracked.txt", "U0")                              // 추적 안 됨
	write("secret.env", "X0")                                 // 무시됨
	write("big.bin", strings.Repeat("x", int(snapFileMax)+1)) // 상한 넘는 추적 안 된 파일은 뺀다
	headBefore, statusBefore := git("rev-parse", "HEAD"), git("status", "--porcelain")

	base, skipped, err := saveCheckpoint(dir, "start", "D-01")
	if err != nil || base == "" || skipped != 1 {
		t.Fatalf("시작점: %q %v", base, err)
	}
	if git("rev-parse", "HEAD") != headBefore || git("status", "--porcelain") != statusBefore || git("stash", "list") != "" {
		t.Fatal("시작점이 사용자 브랜치·index·stash를 건드림")
	}
	if git("rev-parse", "refs/railpunch/start/D-01") != base {
		t.Fatal("ref 없음")
	}

	// 에이전트가 일함
	write("a.txt", "A2")
	_ = os.Remove(filepath.Join(dir, "del.txt"))
	write("new/n.txt", "N0")
	write("untracked.txt", "U1")
	write("secret.env", "X1")
	list, now, err := changedSince(dir, base)
	if err != nil || len(list) != 4 || now == "" {
		t.Fatalf("바뀐 파일: %v %v", list, err)
	}
	for _, f := range list {
		if f.Path == "secret.env" || f.Path == "big.bin" {
			t.Fatalf("무시·상한 파일이 목록에 들어감: %v", list)
		}
	}

	// 되돌리기 → 시작점 그대로(커밋 안 한 변경·추적 안 된 파일 포함), 무시 파일과 index는 그대로
	before, n, err := revertWorktree(dir, base, "D-01")
	if err != nil || n != 4 || before == "" { // big.bin은 세지 않고 남긴다
		t.Fatalf("되돌리기: %v %d %v", before, n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "big.bin")); err != nil {
		t.Fatal("시작점에서 상한으로 뺀 파일을 되돌리며 지움")
	}
	if read("a.txt") != "A1" || read("del.txt") != "D0" || read("untracked.txt") != "U0" || read("staged.txt") != "S0" || read("secret.env") != "X1" {
		t.Fatalf("되돌린 내용: a=%s del=%s u=%s s=%s secret=%s", read("a.txt"), read("del.txt"), read("untracked.txt"), read("staged.txt"), read("secret.env"))
	}
	if _, err := os.Stat(filepath.Join(dir, "new/n.txt")); !os.IsNotExist(err) {
		t.Fatal("시작점 뒤에 생긴 파일이 남음")
	}
	if !strings.Contains(git("diff", "--cached", "--name-only"), "staged.txt") {
		t.Fatal("index가 바뀜")
	}
	// 다시 되돌리기(되돌리기 직전으로)
	if _, _, err := revertWorktree(dir, before, "D-01"); err != nil || read("a.txt") != "A2" || read("new/n.txt") != "N0" {
		t.Fatalf("다시 되돌리기: %v a=%s", err, read("a.txt"))
	}
	if _, _, err := saveCheckpoint(dir, "start", "../x"); err == nil {
		t.Fatal("이상한 티켓을 받음")
	}
	// 14일 지난 ref 지우기(살아 있는 티켓 것은 남김)
	if n := pruneCheckpoints(dir, map[string]bool{"D-01": true}, time.Now().Add(15*24*time.Hour)); n != 0 {
		t.Fatalf("살아 있는 티켓 ref를 지움: %d", n)
	}
	if n := pruneCheckpoints(dir, nil, time.Now().Add(15*24*time.Hour)); n != 2 || git("for-each-ref", "refs/railpunch/") != "" {
		t.Fatalf("오래된 ref: %d", n)
	}
}

// 합계 상한 때문에 시작점에서 빠졌다가 나중 상태에는 들어간 파일은 되돌릴 때 지우지 않는다(12/6 기획 감사).
func TestCheckpointSkippedKept(t *testing.T) {
	oldF, oldT := snapFileMax, snapTotalMax
	snapFileMax, snapTotalMax = 100, 150
	defer func() { snapFileMax, snapTotalMax = oldF, oldT }()
	dir := t.TempDir()
	cmd := exec.Command("git", "-C", dir, "init", "-q")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	_ = os.WriteFile(filepath.Join(dir, "a.dat"), []byte(strings.Repeat("a", 90)), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "b.dat"), []byte(strings.Repeat("b", 90)), 0o644) // a+b > 150 → 하나는 빠짐
	base, skipped, err := saveCheckpoint(dir, "start", "D-09")
	if err != nil || skipped != 1 {
		t.Fatalf("시작점: %v %d", err, skipped)
	}
	_ = os.Remove(filepath.Join(dir, "a.dat")) // 이제 b만 남아 나중 상태에는 들어간다
	_ = os.WriteFile(filepath.Join(dir, "new.txt"), []byte("n"), 0o644)
	if _, _, err := revertWorktree(dir, base, "D-09"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.dat")); err != nil {
		t.Fatal("시작점에서 상한으로 빠진 파일을 지움")
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); !os.IsNotExist(err) {
		t.Fatal("새로 생긴 파일이 남음")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.dat")); err != nil {
		t.Fatal("시작점에 있던 파일이 돌아오지 않음")
	}
}

func TestCheckpointNoImplicitWorkingDirectory(t *testing.T) {
	if _, err := gitRun(context.Background(), "", nil, nil, "version"); err == nil {
		t.Fatal("빈 경로에서 Git 실행")
	}
	if top := gitTop(""); top != "" {
		t.Fatal("빈 경로에서 현재 저장소 사용")
	}
	if _, _, err := changedSinceTop("", "HEAD"); err == nil {
		t.Fatal("저장소 없는 미리보기")
	}
}
