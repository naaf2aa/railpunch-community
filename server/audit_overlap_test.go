package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditMixedEdits(t *testing.T) {
	withStateRoot(t, t.TempDir())
	s, peer, x, _, _ := newMsgServer(t)
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	x.Dir, peer.Dir, x.Agent, x.State = dir, dir, "claude", "idle"
	write := func(name, text string) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	for _, p := range []string{"sample.txt", "between", "missing", "wrong", "after", "valid", "peer", "during", "uncertain"} {
		write(p, "initial\n")
	}
	gitT(t, dir, "add", ".")
	gitT(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init")
	x.Check = takeStart(dir, x.ID)
	if x.Check.Start == "" {
		t.Fatal("시작점 없음")
	}
	x.Check.Stopped = &Stopped{At: time.Now(), Until: time.Now().Add(time.Hour)}
	// 시작점 생성 후 세션 등록 전 다른 세션이 같은 내용을 다시 썼다.
	input := func(p, text string) hookIn {
		old, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]string{"file_path": p, "old_string": string(old), "new_string": text})
		return hookIn{ToolName: "Edit", ToolUseID: p, ToolInput: b, Cwd: dir}
	}
	peer.Dir = t.TempDir()
	s.trackEditLocked(peer, input("peer", "initial\n"), false, time.Now())
	x.CreatedAt = time.Now()
	edit := func(p, text string) {
		in := input(p, text)
		s.trackEditLocked(x, in, true, time.Now())
		write(p, text)
		s.trackEditLocked(x, in, false, time.Now())
	}
	write("sample.txt", "initial\nuser\n")
	edit("sample.txt", "initial\nuser\nagent\n")
	edit("between", "agent")
	write("between", "user!")
	edit("between", "user!+agent")
	edit("between", "user!+agent2")
	write("missing", "unknown")
	s.trackEditLocked(x, input("missing", "unknown"), false, time.Now())
	edit("missing", "unknown+agent")
	in := input("wrong", "unpaired")
	s.trackEditLocked(x, in, true, time.Now())
	write("wrong", "unpaired")
	in.ToolUseID = "other"
	s.trackEditLocked(x, in, false, time.Now())
	edit("after", "agent")
	fi, err := os.Stat(filepath.Join(dir, "after"))
	if err != nil {
		t.Fatal(err)
	}
	write("after", "human")
	if err := os.Chtimes(filepath.Join(dir, "after"), fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	edit("valid", "one")
	edit("valid", "two")
	edit("peer", "both")
	in = input("during", "agent")
	s.trackEditLocked(x, in, true, time.Now())
	write("during", "agent")
	write("during", "human")
	s.trackEditLocked(x, in, false, time.Now())
	in = hookIn{ToolName: "Edit", ToolUseID: "uncertain", ToolInput: json.RawMessage(`{"file_path":"uncertain"}`)}
	s.trackEditLocked(x, in, true, time.Now())
	write("uncertain", "unverified")
	s.trackEditLocked(x, in, false, time.Now())
	v, e := s.buildPreview(x)
	if e != nil {
		t.Fatal(e)
	}
	if v.Revert != 1 || v.Scope.Conflict != 8 {
		t.Fatalf("잘못된 복원 범위 %+v", v.Scope)
	}
	w := recoveryCall(s, x, "revert", "start", v.Revision)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for name, want := range map[string]string{"sample.txt": "initial\nuser\nagent\n", "between": "user!+agent2", "missing": "unknown+agent", "wrong": "unpaired", "after": "human", "valid": "initial\n", "peer": "both", "during": "human", "uncertain": "unverified"} {
		b, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil || string(b) != want {
			t.Errorf("%s 변경 손실 %q %v", name, b, e)
		}
	}
}

func TestAuditTouchLimitAndPaths(t *testing.T) {
	withStateRoot(t, t.TempDir())
	s, peer, x, _, _ := newMsgServer(t)
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	x.Dir, peer.Dir, x.Agent, peer.Agent = dir, dir, "codex", "codex"
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	x.Check = takeStart(dir, x.ID)
	if x.Check.Start == "" {
		t.Fatal("시작점 없음")
	}
	patch := func(paths string) hookIn {
		b, _ := json.Marshal(map[string]string{"input": "*** Begin Patch\n" + paths + "*** End Patch", "command": "*** Update File: wrong"})
		return hookIn{ToolName: "apply_patch", ToolUseID: "a", ToolInput: b, Cwd: filepath.Join(dir, "sub")}
	}
	in := patch("*** Add File: real\n+work\n")
	s.trackEditLocked(x, in, true, time.Now())
	for _, p := range []string{"real", "sub/real"} {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("work\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.trackEditLocked(x, in, false, time.Now())
	sc, err := s.classify(x)
	if err != nil || sc.Mine != 1 || sc.Unknown != 1 || len(x.Touched) != 1 {
		t.Fatalf("작업 폴더 귀속 오류 %+v %v", sc, err)
	}
	var headers strings.Builder
	for i := 0; i < touchMax; i++ {
		fmt.Fprintf(&headers, "*** Add File: f%d\n", i)
	}
	s.trackEditLocked(peer, patch(headers.String()), false, time.Now())
	s.trackEditLocked(peer, in, false, time.Now())
	if len(peer.Touched) != touchMax {
		t.Fatal("기록 한도 초과")
	}
	sc, err = s.classify(x)
	if err != nil || sc.Conflict != 1 || sc.Mine != 0 {
		t.Fatalf("한도 이후 타인 편집 보호 실패 %+v %v", sc, err)
	}
}

func TestAuditPredictedEdits(t *testing.T) {
	withStateRoot(t, t.TempDir())
	s, _, x, _, _ := newMsgServer(t)
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	x.Dir, x.Agent, x.State = dir, "codex", "idle"
	write := func(p, v string) {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"deleted", "changed", "during"} {
		write(p, "a\nb\nc\n")
	}
	x.Check = takeStart(dir, x.ID)
	if x.Check.Start == "" {
		t.Fatal("시작점 없음")
	}
	x.Check.Stopped = &Stopped{At: time.Now(), Until: time.Now().Add(time.Hour)}
	patch := `*** Begin Patch
*** Add File: created
+hello
*** Update File: changed
@@
-a
+A
@@
 b
-c
+C
*** Delete File: deleted
*** Update File: during
@@
-b
+B
*** End Patch`
	b, _ := json.Marshal(patch)
	in := hookIn{ToolName: "apply_patch", ToolUseID: "patch", ToolInput: b, Cwd: dir}
	s.trackEditLocked(x, in, true, time.Now())
	write("created", "hello\n")
	write("changed", "A\nb\nC\n")
	write("during", "a\nB\nc\n")
	write("during", "a\nuser\nc\n")
	if err := os.Remove(filepath.Join(dir, "deleted")); err != nil {
		t.Fatal(err)
	}
	s.trackEditLocked(x, in, false, time.Now())
	sc, err := s.classify(x)
	if err != nil || sc.Mine != 3 || sc.Conflict != 1 {
		t.Fatalf("패치 지문 검증 실패 %+v %v", sc, err)
	}
	data, _ := json.Marshal(x.Touched)
	if strings.Contains(string(data), "hello") || strings.Contains(string(data), "user\\n") {
		t.Fatal("원문이 기록에 남음")
	}
	text, ok := predictClaudeEdit("a a b", true, "MultiEdit", json.RawMessage(`{"edits":[{"old_string":"a","new_string":"x","replace_all":true},{"old_string":"b","new_string":"z"}]}`))
	if !ok || text != "x x z" {
		t.Fatalf("연속 편집 예측 실패 %q", text)
	}
}
