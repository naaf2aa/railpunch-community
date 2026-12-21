package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func recoveryRepo(t *testing.T) (string, func(string, string)) {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("one", "first")
	write("two", "second")
	gitT(t, dir, "add", "one", "two")
	gitT(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "base")
	return dir, write
}

func TestRecoveryConcurrentWriteAndUndoRef(t *testing.T) {
	dir, write := recoveryRepo(t)
	base, _, e := saveCheckpoint(dir, "start", "A-1")
	if e != nil {
		t.Fatal(e)
	}
	write("one", "new1")
	write("two", "new2")
	_, preview, e := changedSince(dir, base)
	if e != nil {
		t.Fatal(e)
	}
	before, done, e := revertPaths(dir, base, "A-1", preview, func(rel string) bool {
		if rel == "one" {
			write("one", "concurrent")
		}
		return true
	})
	if e == nil || len(done) != 1 || done[0] != "two" {
		t.Fatalf("부분 복원 결과 %v %v", done, e)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "one")); string(b) != "concurrent" {
		t.Fatal("동시 변경 손실")
	}
	_, preview, e = changedSince(dir, base)
	if e != nil {
		t.Fatal(e)
	}
	_, done, e = restoreSelection(dir, before, "A-1", preview, func(p string) bool { return p == "two" }, "before-undo")
	if e != nil || len(done) != 1 || gitT(t, dir, "rev-parse", railRef("before-revert", "A-1")) != before {
		t.Fatalf("취소 원본 손실 %v %v", done, e)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "two")); string(b) != "new2" {
		t.Fatal("취소 실패")
	}
}

func TestRecoveryMarkedPaths(t *testing.T) {
	dir, write := recoveryRepo(t)
	s := &Server{pii: &PII{Marks: []PIIMark{{Kind: "path", Project: "demo", Target: "two"}, {Kind: "path", Project: "demo", Target: "personal"}}}}
	write("personal/sample", "synthetic")
	write("two", "updated")
	filter := s.recoveryFilter(dir, "demo")
	start, _, err := saveCheckpoint(dir, "start", "기-01", filter)
	if err != nil {
		t.Fatal(err)
	}
	if files := strings.TrimSpace(gitT(t, dir, "ls-tree", "-r", "--name-only", start)); files != "one" {
		t.Fatal("표시된 경로가 시작점에 포함됨")
	}
	for _, name := range []string{".git-credentials", ".config/gcloud/application_default_credentials.json", "Library/Keychains/synthetic", ".codex/data"} {
		if !sensitiveName(name) {
			t.Fatal("공통 보호 규칙 누락")
		}
	}
}

func TestRecoveryLimitBoundary(t *testing.T) {
	withStateRoot(t, t.TempDir())
	x := &Session{Agent: "codex", State: "working"}
	got := make(chan uint64, 4)
	x.onLimit = func(_ time.Time, turn uint64) { got <- turn }
	msg := []byte("You've hit your usage limit. Try again at 11:58 PM.")
	x.mu.Lock()
	x.scanArtifacts(msg, true)
	x.scanArtifacts(msg[:24], false)
	x.beginLimitTurnLocked()
	x.scanArtifacts(msg[24:], false)
	if !x.limitSeen.IsZero() {
		t.Fatal("이전 출력 오인")
	}
	x.scanArtifacts(msg, false)
	x.beginLimitTurnLocked()
	x.scanArtifacts([]byte("You've hit your usage limit. Try again at 11:59 PM."), false)
	x.mu.Unlock()
	select {
	case n := <-got:
		if n != 2 {
			t.Fatal("이전 차례 신호 처리")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("재개 직후 실제 한도 누락")
	}
	if cur := limitedNow()["codex"]; cur.Until.Minute() != 59 {
		t.Fatal("한도 상태 누락")
	}
}

func TestRecoveryUndoRequiresSameSelection(t *testing.T) {
	dir, write := recoveryRepo(t)
	s, _, x, _, _ := newMsgServer(t)
	s.pii = &PII{}
	x.Dir = dir
	x.State = "idle"
	x.Check = takeStart(dir, x.ID)
	x.Check.Stopped = &Stopped{At: time.Now()}
	write("added", "synthetic")
	before, _, err := saveCheckpoint(dir, "before-revert", x.ID)
	if err != nil {
		t.Fatal(err)
	}
	x.Check.Reverted = before
	x.Check.RevertedFiles = []string{"added"}
	if err := os.Remove(filepath.Join(dir, "added")); err != nil {
		t.Fatal(err)
	}
	s.pii.Marks = []PIIMark{{Project: x.Project, Kind: "path", Target: "added"}}
	v, err := s.buildPreview(x)
	if err != nil || len(v.Undo) != 0 {
		t.Fatal("제외 경로를 취소 대상으로 표시", err)
	}
	s.pii.Marks = nil
	next, err := s.buildPreview(x)
	if err != nil || len(next.Undo) != 1 || v.Revision == next.Revision {
		t.Fatal("취소할 경로가 바뀌었는데 승인 유지", err)
	}
	if w := recoveryCall(s, x, "revert", "undo", v.Revision); w.Code != 409 {
		t.Fatal("이전 승인으로 취소됨")
	}
}

func TestRecoveryNestedAndLinkedDirs(t *testing.T) {
	dir, write := recoveryRepo(t)
	write("child/item", "work")
	s := &Server{home: dir}
	filter := s.recoveryFilter(filepath.Join(dir, "child"), "demo")
	start, _, err := saveCheckpoint(dir, "start", "기-01", filter)
	if err != nil || gitT(t, dir, "ls-tree", "-r", "--name-only", start) != "child/item" {
		t.Fatal("하위 프로젝트 시작점", err)
	}
	other := t.TempDir()
	if err = os.Symlink(other, filepath.Join(dir, "link")); err != nil {
		// Windows 일반 권한은 심볼릭 링크를 만들 수 없다. 이 부분만 건너뛴다.
		if runtime.GOOS != "windows" || !errors.Is(err, syscall.Errno(1314)) {
			t.Fatal(err)
		}
		t.Logf("심볼릭 링크 권한 없음, 링크 복원 검사 생략: %v", err)
	} else if changed, e := restoreVerified(t.Context(), dir, "link/item", "deleted", editStamp(filepath.Join(dir, "child/item")), nil); changed || e == nil {
		t.Fatal("다른 폴더로 복원됨")
	}
	protected := filepath.Join(dir, ".config", "gh", "project")
	if !s.recoveryFilter(protected, "demo")(filepath.Join(protected, "sample")) {
		t.Fatal("보호 폴더 하위 프로젝트 누락")
	}
}

func TestRecoveryOriginalCanStopAgain(t *testing.T) {
	s, _, x, _, _ := newMsgServer(t)
	s.push = loadPush(t.TempDir())
	x.Agent = "codex"
	x.State = "idle"
	old := &Checkpoint{HandedTo: "R-77", Stopped: &Stopped{At: time.Now()}}
	x.Check = old
	x.humanSubmitted()
	if x.Check.HandedTo != "" || old.HandedTo == "" {
		t.Fatal("새 차례에 이전 인계가 남거나 기존 스냅샷이 바뀜")
	}
	s.markStopped(x, time.Now().Add(time.Hour), "")
	sn := x.snapshot()
	if !sn.interruptedWork() {
		t.Fatal("다음 중단 복구 누락")
	}
}

func TestRecoveryCodexResumeWithoutSubmitHook(t *testing.T) {
	s, _, x, _, _ := newMsgServer(t)
	x.Agent = "codex"
	x.State = "idle"
	x.turnEnded = true
	x.requestLife.Unfinished = true
	now := time.Now()
	x.Check = &Checkpoint{Stopped: &Stopped{At: now, Until: now}, ResumeAt: now}
	pv, e := s.buildPreview(x)
	if e != nil {
		t.Fatal(e)
	}
	x.Check.ResumeRevision = pv.Revision
	if !s.resumeIfDue(x, now) || x.State != "working" || x.turnEnded || x.requestLife.Unfinished {
		t.Fatal("재개 뒤 종료 알림을 받을 수 없음")
	}
}

func TestRecoveryEasyDirectStillStopped(t *testing.T) {
	s, _, x, _, _ := newMsgServer(t)
	x.Kind = easyKind
	x.State = "idle"
	x.StateAt = time.Now().Add(-time.Hour)
	x.Check = &Checkpoint{Stopped: &Stopped{At: x.StateAt}}
	if view := s.easyViewLocked(&easyCard{Owner: x.ID, Self: true}); view.State != "stopped" {
		t.Fatal(view.State)
	}
}

func TestRecoveryLateSavePreserved(t *testing.T) {
	dir, write := recoveryRepo(t)
	base, _, err := saveCheckpoint(dir, "start", "A-1")
	if err != nil {
		t.Fatal(err)
	}
	write("one", "pending")
	write("two", "other")
	f, err := os.OpenFile(filepath.Join(dir, "one"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, n, rerr := revertWorktree(dir, base, "A-1")
	windowsLocked := false
	if runtime.GOOS == "windows" && rerr != nil && errors.Is(rerr, syscall.Errno(32)) {
		// 공유 위반(32)일 때만: 열린 파일은 바꿔치기할 수 없다. 오류를 돌려주고 기존 내용을 지켜야 한다.
		windowsLocked = true
		if n != 1 {
			t.Fatalf("열린 파일 복원 실패인데 n=%d (기대 1)", n)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "two")); string(b) != "second" {
			t.Fatalf("다른 파일 two 복원 안 됨: %q", b)
		}
	} else if rerr != nil || n != 2 {
		t.Fatalf("복원 실패 %v %d", rerr, n)
	}
	if _, err := f.WriteString(" late"); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if windowsLocked {
		if b, _ := os.ReadFile(filepath.Join(dir, "one")); string(b) != "pending late" {
			t.Fatalf("열린 파일의 기존 내용·늦은 저장 손실: %q", b)
		}
		return
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "one")); string(b) != "first" {
		t.Fatal("복원본 변경")
	}
	pruneRecoveryOriginals(t.Context(), dir, time.Now().Add(2*checkpointKeep))
	saved, err := filepath.Glob(filepath.Join(dir, ".git", "railpunch-originals", "*"))
	if err != nil || len(saved) != 1 {
		t.Fatalf("늦은 저장 보존 오류 %d %v", len(saved), err)
	}
	if b, _ := os.ReadFile(saved[0]); string(b) != "pending late" {
		t.Fatal("편집기의 늦은 변경 손실")
	}
}

func TestRecoveryPlanWaits(t *testing.T) {
	s, a, b, _, _ := newMsgServer(t)
	a.State = "idle"
	a.Check = &Checkpoint{Stopped: &Stopped{At: time.Now()}}
	b.Exited = true
	plan := &Plan{ID: "P-1", A: a.ID, B: b.ID, Status: "planning"}
	s.plans = &Plans{List: []*Plan{plan}}
	s.planCheck(a)
	if plan.Status != "planning" {
		t.Fatal("중단한 안을 비교함")
	}
}
