package main

import (
	"strings"
	"testing"
)

// 서버가 실제로 만드는 id 모양이 모두 sessionIDOK를 지나고, 경로·봉투를 흔들 글자는 막히는지.
func TestSessionIDRule(t *testing.T) {
	s := newMacTestServer(t)
	s.mu.Lock()
	s.sessions["R-05"] = &Session{ID: "R-05"}
	s.sessions["기-01"] = &Session{ID: "기-01"}
	made := []string{s.freeSessionIDLocked("R-05"), s.freeSessionIDLocked("기-01"), s.freeSessionIDLocked(""), s.freeSessionIDLocked("R-09-R25"), s.freeSessionIDLocked("S-17")}
	s.mu.Unlock()
	for _, id := range made {
		if !sessionIDOK(id) {
			t.Fatalf("서버가 만든 id %q가 규칙 밖", id)
		}
	}
	for _, bad := range []string{"", "a/b", "a\\b", "..", ".", "a%2Fb", "a b", "a\nb", "a·b", "a?x", "\xff", strings.Repeat("가", 65)} {
		if sessionIDOK(bad) {
			t.Fatalf("%q가 통과", bad)
		}
	}
	for _, ok := range []string{"AP-01", "AA-03", "1A-01", "기가-02", "R-09-R25"} { // 프로젝트 글자 두 자(ticketNum 넓히기, R-36)
		if !sessionIDOK(ok) {
			t.Fatalf("%q가 막힘", ok)
		}
	}
	if !sessionIDOK(strings.Repeat("가", 64)) || !sessionIDOK("s-1765200000000000000") {
		t.Fatal("64자·s-<나노초>가 막힘")
	}
}
