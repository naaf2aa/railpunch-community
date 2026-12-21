package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 맡긴 일 세션(R-09-R7)과 맡긴 세션(R-02, 메시지를 받는 쪽)
func replyServer(t *testing.T) (*Server, *Session, *fakeTerm) {
	s, _, _, ft, dir := newMsgServer(t)
	s.audit, s.shelf = newAudit(dir), loadShelf(dir)
	child := &Session{ID: "R-09-R7", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-09-R7"}`), ReplyTo: "R-02", term: &fakeTerm{}}
	s.sessions[child.ID] = child
	return s, child, ft
}

func waitNotes(ft *fakeTerm, want int) int {
	for i := 0; i < 50; i++ {
		if strings.Count(ft.String(), "[맡긴 일 끝남]") >= want {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	return strings.Count(ft.String(), "[맡긴 일 끝남]")
}

// S48: 끝내기 → 한 줄, 그 뒤 정상 결과 돌려주기·감시는 다시 보내지 않음
func TestReplyEndOnEnd(t *testing.T) {
	s, child, ft := replyServer(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("id", child.ID)
	s.endSession(w, r)
	if n := waitNotes(ft, 1); n != 1 {
		t.Fatalf("알림 수 %d: %q", n, ft.String())
	}
	if !strings.Contains(ft.String(), "[맡긴 일 끝남]\nR-09-R7: 답 없이 끝났습니다 — 끝냄") {
		t.Fatalf("글: %q", ft.String())
	}
	s.replyBack(child)
	child.mu.Lock()
	child.Exited, child.ExitCode, child.exitAt = true, -1, time.Now().Add(-time.Minute)
	child.mu.Unlock()
	s.replyWatchOnce()
	if n := waitNotes(ft, 2); n != 1 || strings.Contains(ft.String(), "[맡긴 일의 결과]") {
		t.Fatalf("두 번 감: %q", ft.String())
	}
}

// S48: 지우기 → 「지움」
func TestReplyEndOnTrash(t *testing.T) {
	s, child, ft := replyServer(t)
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{}`))
	r.SetPathValue("id", child.ID)
	s.trashSession(httptest.NewRecorder(), r)
	if n := waitNotes(ft, 1); n != 1 || !strings.Contains(ft.String(), "지움") {
		t.Fatalf("지우기 알림: %d %q", n, ft.String())
	}
}

// S48: 보관(둘 다) → 보관 문서 경로가 생기면 알림, 못 기다리면 보관함 번호
func TestReplyEndAfterArchive(t *testing.T) {
	s, child, ft := replyServer(t)
	s.shelf.items = []ShelfItem{{ID: "R-09-R7", Status: "archived", Building: true}}
	if to := child.claimReply(); to != "R-02" {
		t.Fatalf("claim: %q", to)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		s.shelf.mu.Lock()
		s.shelf.items[0].Doc, s.shelf.items[0].Building = "/보관/railpunch/2026-12-07 R-09-R7.md", false
		s.shelf.mu.Unlock()
	}()
	s.noticeAfterArchive(child, "R-02", byWho("mac")+"보관", "R-09-R7", 5*time.Second)
	if n := waitNotes(ft, 1); n != 1 || !strings.Contains(ft.String(), "Mac에서 보관") || !strings.Contains(ft.String(), "보관 문서: /보관/railpunch/2026-12-07 R-09-R7.md") {
		t.Fatalf("보관 알림: %q", ft.String())
	}
	if child.claimReply() != "" {
		t.Fatal("두 번 claim")
	}
	// 요약이 늦으면 보관함 번호로
	s2, c2, ft2 := replyServer(t)
	s2.shelf.items = []ShelfItem{{ID: "R-09-R7", Building: true}}
	s2.noticeAfterArchive(c2, "R-02", "보관", "R-09-R7", 100*time.Millisecond)
	if !strings.Contains(ft2.String(), "보관함 R-09-R7(요약을 만드는 중)") {
		t.Fatalf("늦은 요약: %q", ft2.String())
	}
}

// S48: 비정상 종료·스스로 종료·재시작 중 끊김, 끝난 직후(유예 안)는 기다림, 지난 서버 때 끝난 것은 보내지 않음
func TestReplyWatch(t *testing.T) {
	for _, c := range []struct {
		code int
		lost bool
		want string
	}{{-1, false, "비정상 종료(코드 -1)"}, {0, false, "스스로 종료(코드 0)"}, {-1, true, "서버 재시작 중 끊김"}} {
		s, child, ft := replyServer(t)
		child.Exited, child.ExitCode, child.lost, child.exitAt = true, c.code, c.lost, time.Now()
		s.replyWatchOnce()
		if waitNotes(ft, 1) != 0 {
			t.Fatal("유예 안에 보냄(정상 끝의 결과 돌려주기와 겹칠 수 있음)")
		}
		child.exitAt = time.Now().Add(-replyGrace)
		s.replyWatchOnce()
		s.replyWatchOnce()
		if n := waitNotes(ft, 1); n != 1 || !strings.Contains(ft.String(), c.want) {
			t.Fatalf("%s: %d %q", c.want, n, ft.String())
		}
	}
	s, child, ft := replyServer(t)
	child.Exited, child.ExitCode = true, -1 // exitAt 비어 있음 = 지난 서버 때 끝남
	s.replyWatchOnce()
	if waitNotes(ft, 1) != 0 || child.Replied {
		t.Fatal("지난 서버 때 끝난 것을 보냄")
	}
}

// S48: 재시작 때 holder가 없으면 lost, 이미 끝난 기록은 lost 아님
func TestResumeLost(t *testing.T) {
	dir := t.TempDir()
	r := resumeSession(sessRec{ID: "x", Sock: filepath.Join(dir, "none.sock"), ReplyTo: "R-02"})
	if !r.lost || r.exitAt.IsZero() || r.ExitCode != -1 {
		t.Fatalf("끊김: %+v", r.lost)
	}
	r2 := resumeSession(sessRec{ID: "y", Exited: true, Sock: "s"})
	if r2.lost || !r2.exitAt.IsZero() {
		t.Fatal("이미 끝난 기록이 lost")
	}
}

// S48: 맡긴 세션이 없으면 조용히 버림(Replied는 true로)
func TestReplyEndNoParent(t *testing.T) {
	s, child, ft := replyServer(t)
	delete(s.sessions, "R-02")
	child.Exited, child.ExitCode, child.exitAt = true, 1, time.Now().Add(-time.Minute)
	s.replyWatchOnce()
	time.Sleep(100 * time.Millisecond)
	if ft.String() != "" || !child.snapshot().Replied {
		t.Fatalf("부모 없음: %q %v", ft.String(), child.Replied)
	}
}

func waitResult(ft *fakeTerm) int {
	for i := 0; i < 150; i++ {
		if strings.Contains(ft.String(), "[R-09-R7 결과]") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	return strings.Count(ft.String(), "[R-09-R7 결과]")
}

// S51b: 백그라운드 서브에이전트가 도는 중의 Stop은 결과를 미루고, 끝난 뒤의 Stop에서 한 번
func TestReplyHeldForSubagent(t *testing.T) {
	s, child, ft := replyServer(t)
	now := time.Now()
	subHook(child, "SubagentStart", "a1", "general-purpose", "", nil, nil, now)
	subHook(child, "PostToolUse", "", "", "Agent", map[string]string{"description": "조사"}, map[string]any{"agentId": "a1", "isAsync": true, "status": "async_launched"}, now)
	s.replyBack(child)
	if child.Replied || child.replyHeldAt.IsZero() || waitNotes(ft, 1) != 0 || strings.Contains(ft.String(), "결과]") {
		t.Fatalf("미루지 않음: %q", ft.String())
	}
	s.replyWatchOnce() // 30분 전에는 감시도 안 보냄
	subHook(child, "SubagentStop", "a1", "general-purpose", "", nil, nil, now)
	s.replyBack(child)
	if n := waitResult(ft); n != 1 || strings.Contains(ft.String(), "도는 중일 수") {
		t.Fatalf("끝난 뒤 결과: %d %q", n, ft.String())
	}
	s.replyBack(child)
	if waitResult(ft) != 1 {
		t.Fatal("두 번 감")
	}
	// 동기 서브에이전트(이미 끝남)는 영향 없음
	s2, c2, ft2 := replyServer(t)
	subHook(c2, "SubagentStart", "s1", "x", "", nil, nil, now)
	subHook(c2, "SubagentStop", "s1", "x", "", nil, nil, now)
	s2.replyBack(c2)
	if waitResult(ft2) != 1 {
		t.Fatal("동기인데 미룸")
	}
}

// S51b: 끝 신호를 놓쳐 30분이 지나면 그때의 마지막 말 + 안내로 한 번, 미루는 중 세션이 끝나면 「답 없이 끝남」
func TestReplyHeldTimeout(t *testing.T) {
	s, child, ft := replyServer(t)
	subHook(child, "SubagentStart", "a1", "x", "", nil, nil, time.Now())
	s.replyBack(child)
	child.mu.Lock()
	child.replyHeldAt = time.Now().Add(-replyHoldMax)
	child.mu.Unlock()
	s.replyWatchOnce()
	s.replyWatchOnce()
	if n := waitResult(ft); n != 1 || !strings.Contains(ft.String(), "(서브에이전트가 아직 도는 중일 수 있음)") {
		t.Fatalf("30분: %d %q", n, ft.String())
	}
	s.replyBack(child)
	if waitResult(ft) != 1 {
		t.Fatal("30분 뒤 또 감")
	}
	s2, c2, ft2 := replyServer(t)
	subHook(c2, "SubagentStart", "a1", "x", "", nil, nil, time.Now())
	s2.replyBack(c2)
	c2.mu.Lock()
	c2.Exited, c2.ExitCode, c2.exitAt = true, 0, time.Now().Add(-time.Minute)
	c2.mu.Unlock()
	s2.replyWatchOnce()
	if waitNotes(ft2, 1) != 1 || strings.Contains(ft2.String(), "결과]") {
		t.Fatalf("미루는 중 끝남: %q", ft2.String())
	}
}
