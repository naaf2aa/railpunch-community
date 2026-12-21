package main

// 열린 railpunch_ask가 있으면 「답을 마쳤습니다」를 보내지 않는다(12/13 실기 G1, 개발총괄).

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAskOpenSuppressesDone(t *testing.T) {
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{ID: "s1", Agent: "claude", hookToken: "tok", Meta: json.RawMessage(`{"id":"R-03"}`), subs: map[chan struct{}]struct{}{}}
	s.mu.Lock()
	s.sessions["s1"] = sess
	s.mu.Unlock()
	hook := func(body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/hook/s1", strings.NewReader(body))
		r.SetPathValue("id", "s1")
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		s.hook(w, r)
		if w.Code != 200 {
			t.Fatalf("훅 %d: %s", w.Code, w.Body)
		}
	}
	// 알림은 go로 나가 Push.last에 남는다(받을 기기가 없어도). 웹 푸시·APNs·Worker 중계가 모두 이 sendTo를 지난다.
	sent := func(title string) bool {
		time.Sleep(30 * time.Millisecond)
		s.push.mu.Lock()
		defer s.push.mu.Unlock()
		for k := range s.push.last {
			if strings.Contains(k, title) {
				return true
			}
		}
		return false
	}
	reset := func() {
		s.push.mu.Lock()
		s.push.last = map[string]time.Time{}
		s.push.mu.Unlock()
	}
	ask := &SessionAsk{ID: "ask-abc123", Question: "어느 쪽으로 할까요?", Options: []string{"가", "나"}, At: time.Now()}

	// 묻고 바로 턴을 마침: 질문 알림은 나가고 끝남 알림은 나가지 않는다
	hook(`{"hook_event_name":"UserPromptSubmit"}`)
	sess.mu.Lock()
	sess.Ask = ask
	sess.mu.Unlock()
	s.notifyAsk(sess, ask)
	hook(`{"hook_event_name":"Stop"}`)
	if sn := sess.snapshot(); sn.State != "idle" {
		t.Fatalf("Stop 뒤 상태 %q", sn.State)
	}
	if !sent("확인이 필요합니다") {
		t.Fatal("질문 알림이 나가지 않음")
	}
	if sent("답을 마쳤습니다") {
		t.Fatal("열린 질문이 있는데 끝남 알림이 나감")
	}
	// 다른 길(다른 Mac 대화 기록 감시 peers.go 등)도 s.notify를 지나므로 같다
	s.notify(sess, "답을 마쳤습니다", "")
	if sent("답을 마쳤습니다") {
		t.Fatal("s.notify 직접 호출에서 끝남 알림이 나감")
	}
	// 끝남이 아닌 알림(확인 필요)은 그대로
	s.notify(sess, "확인 필요", "권한")
	if !sent("확인 필요") {
		t.Fatal("열린 질문 때문에 확인 필요 알림까지 막힘")
	}

	// 답한 뒤(질문 닫힘) 다음 턴이 끝나면 평소대로 끝남 알림
	reset()
	sess.mu.Lock()
	sess.Ask = nil
	sess.mu.Unlock()
	hook(`{"hook_event_name":"UserPromptSubmit"}`)
	hook(`{"hook_event_name":"Stop"}`)
	if !sent("답을 마쳤습니다") {
		t.Fatal("질문이 닫힌 뒤 끝남 알림이 나가지 않음")
	}

	// 끝난 세션의 질문은 열린 것으로 보지 않는다(liveAskLocked)
	reset()
	sess.mu.Lock()
	sess.Ask, sess.Ended = ask, true
	sess.mu.Unlock()
	s.notify(sess, "답을 마쳤습니다", "")
	if !sent("답을 마쳤습니다") {
		t.Fatal("끝난 세션의 남은 질문이 끝남 알림을 막음")
	}
}
