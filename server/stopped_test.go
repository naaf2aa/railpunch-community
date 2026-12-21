package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// S39: 시작점 → 한도로 멈춤(바뀐 파일 수·이름만) → 이어서 하기 예약 → 되돌리기·다시 되돌리기, 넘기기 글.
func TestStoppedFlow(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
	}
	run("init", "-q")
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("v1"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=abc"), 0o644)
	run("add", "a.go")
	run("commit", "-qm", "i")

	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{ID: "R-07", Project: DefaultID, Agent: "claude", State: "idle", Dir: dir, CreatedAt: time.Now(), Prompt: "a.go를 v3으로", Meta: json.RawMessage(`{"id":"R-07","text":"a.go를 v3으로"}`)}
	sess.handoff.Permission = permAsk
	sess.Check = takeStart(dir, "R-07")
	if sess.Check.Start == "" || sess.Check.None {
		t.Fatalf("시작점: %+v", sess.Check)
	}
	if c := takeStart(t.TempDir(), "R-08"); !c.None {
		t.Fatal("git 아닌 폴더에 시작점")
	}
	s.mu.Lock()
	s.sessions["R-07"] = sess
	s.mu.Unlock()

	in := hookIn{ToolName: "Edit", ToolUseID: "a", ToolInput: json.RawMessage(`{"file_path":"a.go","old_string":"v1","new_string":"v2"}`)}
	sess.mu.Lock()
	s.trackEditLocked(sess, in, true, time.Now())
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("v2"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=changed"), 0o644)
	s.trackEditLocked(sess, in, false, time.Now())
	sess.mu.Unlock()
	until := time.Now().Add(time.Hour)
	s.markStopped(sess, until, "You've hit your limit · resets 3am")
	st := sess.snapshot().Check.Stopped
	if st == nil || st.Changed != 1 || !st.Until.Equal(until) || strings.Join(st.Files, ",") != "a.go" {
		t.Fatalf("멈춤 기록: %+v", st)
	}
	b, _ := json.Marshal(sess.snapshot())
	if strings.Contains(string(b), "SECRET") {
		t.Fatal("파일 내용이 세션 정보에 들어감")
	}

	call := func(action, body string) (int, string) {
		pv, err := s.buildPreview(sess)
		if err != nil {
			t.Fatal(err)
		}
		var in map[string]any
		if err := json.Unmarshal([]byte(body), &in); err != nil {
			t.Fatal(err)
		}
		in["revision"] = pv.Revision
		raw, _ := json.Marshal(in)
		body = string(raw)
		r := httptest.NewRequest("POST", "/api/sessions/R-07/stopped/"+action, bytes.NewReader([]byte(body)))
		r.SetPathValue("id", "R-07")
		r.SetPathValue("action", action)
		w := httptest.NewRecorder()
		s.stoppedAction(w, r)
		return w.Code, w.Body.String()
	}
	if c, _ := call("resume", `{}`); c != 200 || !sess.snapshot().Check.ResumeAt.Equal(until) {
		t.Fatalf("이어서 하기 예약: %d", c)
	}
	if s.resumeIfDue(sess, time.Now()) {
		t.Fatal("풀리기 전에 이어서 함")
	}
	if c, _ := call("resume", `{"cancel":true}`); c != 200 || !sess.snapshot().Check.ResumeAt.IsZero() {
		t.Fatalf("예약 취소: %d", c)
	}

	// 넘기기 글: 원래 요청·파일 이름·git diff 길·멈춘 지점, 파일 내용은 없음
	sn := sess.snapshot()
	p := handoffPrompt(&sn)
	for _, want := range []string{"먼저 빌드·상태 점검 후 이어 가기", "a.go를 v3으로", "바뀐 파일(1개): a.go", "git diff refs/railpunch/start/R-07", "resets 3am"} {
		if !strings.Contains(p, want) {
			t.Fatalf("넘기기 글에 %q 없음:\n%s", want, p)
		}
	}
	if strings.Contains(p, "SECRET") || strings.Contains(p, "v2") {
		t.Fatal("넘기기 글에 파일 내용")
	}

	// 일하는 중에는 되돌리지 않음
	sess.setState("working")
	if c, _ := call("revert", `{"to":"start"}`); c != 409 {
		t.Fatalf("일하는 중 되돌림: %d", c)
	}
	sess.setState("idle")
	if c, body := call("revert", `{"to":"start"}`); c != 200 || !strings.Contains(body, `"files":1`) {
		t.Fatalf("되돌리기: %d %s", c, body)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(b) != "v1" {
		t.Fatalf("a.go: %s", b)
	}
	if c, _ := call("revert", `{"to":"undo"}`); c != 200 {
		t.Fatalf("다시 되돌리기: %d", c)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(b) != "v2" {
		t.Fatalf("다시 되돌린 a.go: %s", b)
	}
	if c, _ := call("revert", `{"to":"x"}`); c != 400 {
		t.Fatalf("잘못된 to: %d", c)
	}
	// 넘기기: 다른 쪽이 없으면 거절
	oldHas := hasCLI
	defer func() { hasCLI = oldHas }()
	hasCLI = func(string) bool { return false }
	if c, body := call("handoff", `{}`); c != 400 || !strings.Contains(body, "설치") {
		t.Fatalf("Codex 없을 때 넘기기: %d %s", c, body)
	}
}
