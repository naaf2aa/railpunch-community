package main

// ProxyJump × ② 열기: 점프 홉이 se이고 사용자 이름이 Touch ID 문구 검사에 걸리면, 관문(③)보다 먼저 400 remote-target.

import (
	"net/http"
	"strings"
	"testing"
)

func TestSSHJumpSEUserBeforeGate(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	key, _ := s.remotes.signKey()
	jid := remotesAdd(t, h, s, `{"name":"bastion","host":"bastion","user":"b","auth":"se"}`).ID
	tid := remotesAdd(t, h, s, `{"name":"inner","host":"10.0.0.5","user":"u","jump":"`+jid+`"}`).ID
	for _, id := range []string{jid, tid} {
		_ = s.remotes.setHostKey(id, "SHA256:x")
	}
	// 서명은 맞지만 se 점프의 사용자 이름에 양방향 문자(②가 다른 길로 놓친 경우를 흉내)
	e := s.remotes.find(jid)
	e.User = "b‮evil"
	e.Mac = remoteSig(key, e)
	called := 0
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { called++; return nil }
	opened := 0
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { opened++; return "R-x", nil }
	for _, a := range []string{"mac", "device:p"} {
		if w := remotesDo(h, s, a, "POST", "/api/remotes/"+tid+"/open", ""); w.Code != 400 || !strings.Contains(w.Body.String(), "remote-target") {
			t.Fatalf("%s 열기 %d %s", a, w.Code, w.Body)
		}
	}
	if called != 0 || opened != 0 {
		t.Fatalf("관문 %d번·열기 %d번", called, opened)
	}
}
