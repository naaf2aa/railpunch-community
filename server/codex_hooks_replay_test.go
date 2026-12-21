package main

import "testing"

func TestCodexHookReviewReplay(t *testing.T) {
	const old = "8 hooks need review"
	c := &Session{Agent: "codex", State: "idle", turnEnded: true}
	c.scanArtifacts([]byte(old), true)
	if c.State != "idle" || c.Wait != nil {
		t.Fatal("끝난 턴의 화면 기록으로 훅 검토를 다시 요청함")
	}
	c.scanArtifacts([]byte(" redraw"), false)
	if c.State != "idle" || c.Wait != nil {
		t.Fatal("기록 끝에 남은 옛 문구로 훅 검토를 다시 요청함")
	}
	c.scanArtifacts([]byte("8 hooks need "), false)
	c.scanArtifacts([]byte("review"), false)
	if c.Wait == nil || c.Wait.Kind != "hooks" {
		t.Fatal("실시간 훅 검토를 놓침")
	}
	for _, tc := range []struct {
		ended, pending bool
		text, kind     string
	}{
		{false, false, old, "hooks"}, {true, true, old, "hooks"}, {true, false, old + " Would you like to run a command? › 1. Yes, proceed (y)  2. No, and tell Codex what to do differently (esc)", "permission"},
	} {
		s := &Session{Agent: "codex", State: "idle", turnEnded: tc.ended, initPending: tc.pending}
		s.scanArtifacts([]byte(tc.text), true)
		if s.Wait == nil || s.Wait.Kind != tc.kind {
			t.Errorf("실제 대기 누락: %s", tc.kind)
		}
	}
}
