package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// 12/18 검토: 옛 서버에서 pre를 받은 긴 Bash가 교체 뒤(새 pre/post·UserPromptSubmit 다음) 끝나도 dead가 아니다.
// 같은 holder(같은 sock)로 다시 붙은 세션만 이어받고, 한 번만 소비한다. 원문 id는 저장하지 않는다.
func TestDecidePendSurvivesRestart(t *testing.T) {
	old := &Session{ID: "R-35", Agent: "claude", CreatedAt: time.Now().Add(-time.Hour), sock: "/tmp/hold-R-35.sock"}
	old.mu.Lock()
	old.decidePendAddLocked("toolu_long")
	old.decidePendAddLocked("toolu_done")
	old.decidePendTakeLocked("toolu_done")
	rec := sessRec{ID: old.ID, Sock: old.sock, DecidePend: old.decidePendRecLocked()}
	old.mu.Unlock()
	b, _ := json.Marshal(rec)
	if strings.Contains(string(b), "toolu_") || len(rec.DecidePend) != 1 || len(rec.DecidePend[0]) != decidePendDigLen {
		t.Fatalf("저장 모양: %s", b)
	}
	var back sessRec
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}

	// 새 서버: 같은 holder에 다시 붙은 세션(resumeSession 성공 경로와 같은 값)
	revived := func(sock string) *Session {
		return &Session{ID: back.ID, Agent: "claude", CreatedAt: decideBoot.Add(-time.Hour), sock: sock, GateState: "ok", decidePendPrev: decidePendLoad(back.DecidePend)}
	}
	sess := revived(back.Sock)
	sess.decideSaw("toolu_new") // 15:59:59 교체 뒤 새 pre
	sess.mu.Lock()
	if sess.decideCheckPostLocked("toolu_new") { // 부팅 직후 예외 구간(bootTurn 전)에도 정상 짝은 소비
		t.Fatal("새 짝이 dead")
	}
	if sess.decidePendN != 0 {
		t.Fatalf("예외 구간에서 짝을 소비하지 않음: %d", sess.decidePendN)
	}
	sess.bootTurn = true // 16:00:30 UserPromptSubmit
	if sess.decideCheckPostLocked("toolu_long") || sess.GateState != "ok" {
		t.Fatalf("옛 서버의 긴 Bash post가 dead: %q", sess.GateState)
	}
	if len(sess.decidePendPrev) != 0 {
		t.Fatal("이어받은 digest를 소비하지 않음")
	}
	if !sess.decideCheckPostLocked("toolu_long") || sess.GateState != "dead" { // 한 번만
		t.Fatalf("중복 post는 dead여야 함: %q", sess.GateState)
	}
	sess.mu.Unlock()

	// 미확인 id·이미 짝 맞은 id(toolu_done)는 dead
	for _, id := range []string{"toolu_never", "toolu_new", "toolu_done"} {
		x := revived(back.Sock)
		x.decideGot, x.bootTurn = true, true
		x.mu.Lock()
		got := x.decideCheckPostLocked(id)
		x.mu.Unlock()
		if !got {
			t.Fatalf("%s는 dead여야 함", id)
		}
	}
	// 다른 holder(새 프로세스·sock 다름)에서는 맞지 않는다
	x := revived("/tmp/hold-R-35-new.sock")
	x.decideGot, x.bootTurn = true, true
	x.mu.Lock()
	got := x.decideCheckPostLocked("toolu_long")
	x.mu.Unlock()
	if !got {
		t.Fatal("다른 holder로 digest가 넘어감")
	}
	// dead는 되돌리지 않고 digest도 쓰지 않는다
	d := revived(back.Sock)
	d.GateState, d.decideGot, d.bootTurn = "dead", true, true
	d.mu.Lock()
	d.decideCheckPostLocked("toolu_long")
	st, left := d.GateState, len(d.decidePendPrev)
	d.mu.Unlock()
	if st != "dead" || left != 1 {
		t.Fatalf("dead 세션: %q %d", st, left)
	}
}

// 명시 복구·holder 없음에는 넘기지 않고, 일시 오류 뒤 같은 holder 재접속만 이어받는다. 옛 파일·이상한 값은 무시.
func TestDecidePendHandover(t *testing.T) {
	digs := []string{decidePendDigest("/s", "R-1", "a")}
	// 명시 복구(revive, mutate 없음): 버린다
	s := &Session{ID: "R-1", Agent: "claude", Exited: true, sock: "/s", decidePendPrev: digs, decidePendHeld: digs, subs: map[chan struct{}]struct{}{}}
	s.decidePendAddLocked("mem") // 이 서버 메모리의 미완료도 새 sock으로 다시 digest되면 안 된다
	if !s.revive(&fakeTerm{}, "/s-new", "", nil) {
		t.Fatal("revive")
	}
	s.mu.Lock()
	if len(s.decidePendPrev)+len(s.decidePendHeld)+len(s.decidePend)+len(s.decideOrder)+s.decidePendN != 0 || s.decidePendRecLocked() != nil {
		t.Fatal("명시 복구에 미완료가 넘어감")
	}
	s.mu.Unlock()
	// 같은 holder 재접속(reconnectHeld의 mutate): held → prev
	s2 := &Session{ID: "R-1", Agent: "claude", Exited: true, sock: "/s", decidePendHeld: digs, subs: map[chan struct{}]struct{}{}}
	s2.decidePendAddLocked("mem")
	held, pend, order, pendN := s2.decidePendHeld, s2.decidePend, s2.decideOrder, s2.decidePendN
	if !s2.revive(&fakeTerm{}, "/s", "", func() {
		s2.decidePendPrev = held
		s2.decidePend, s2.decideOrder, s2.decidePendN = pend, order, pendN
	}) {
		t.Fatal("revive")
	}
	s2.mu.Lock()
	ok := len(s2.decidePendPrev) == 1 && s2.decidePendHeld == nil && s2.decidePendTakePrevLocked("a") && s2.decidePendTakeLocked("mem")
	s2.mu.Unlock()
	if !ok {
		t.Fatal("같은 holder 재접속이 이어받지 못함")
	}
	// holder 없음
	s3 := &Session{ID: "R-1", Agent: "claude", decidePendPrev: digs, decidePendHeld: digs}
	s3.markRecoverable()
	if len(s3.decidePendPrev)+len(s3.decidePendHeld) != 0 {
		t.Fatal("holder 없음에 digest가 남음")
	}
	// 보관 프로세스가 없는 기록(resumeSession 실패 경로)
	gone := resumeSession(sessRec{ID: "R-9", Agent: "claude", Sock: "/nonexistent/railpunch-hold.sock", CreatedAt: time.Now(), DecidePend: digs})
	if len(gone.decidePendPrev)+len(gone.decidePendHeld) != 0 {
		t.Fatal("못 붙은 세션에 digest가 남음")
	}
	// 옛 파일(필드 없음)·모양이 틀린 값·상한
	var r sessRec
	if err := json.Unmarshal([]byte(`{"id":"R-1","sock":"/s"}`), &r); err != nil || decidePendLoad(r.DecidePend) != nil {
		t.Fatal("옛 파일")
	}
	many := []string{"zz", strings.Repeat("g", decidePendDigLen), "toolu_raw"}
	for i := range decidePendSaveMax + 10 {
		many = append(many, decidePendDigest("/s", "R-1", string(rune('a'+i%26))+strings.Repeat("x", i)))
	}
	if got := decidePendLoad(many); len(got) != decidePendSaveMax {
		t.Fatalf("상한·모양 검사: %d", len(got))
	}
	// 저장 상한: 미완료가 많아도 decidePendSaveMax개(최근 것)
	s4 := &Session{ID: "R-1", sock: "/s"}
	s4.mu.Lock()
	for i := range 200 {
		s4.decidePendAddLocked(strings.Repeat("y", i+1))
	}
	out := s4.decidePendRecLocked()
	s4.mu.Unlock()
	if len(out) != decidePendSaveMax || out[len(out)-1] != decidePendDigest("/s", "R-1", strings.Repeat("y", 200)) {
		t.Fatalf("저장 상한: %d", len(out))
	}
	if (&Session{ID: "R-1"}).decidePendRecLocked() != nil {
		t.Fatal("sock 없는 세션은 저장하지 않음")
	}
}
