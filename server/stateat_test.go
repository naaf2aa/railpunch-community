package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 불변식(S12 ③): stateAt은 '지금 상태가 된 시각'이다. 상태가 그대로면 훅이 와도 바뀌지 않고,
// 상태가 바뀌거나 기다리는 중에 다른 확인 창으로 바뀌면 새로 적는다.
func TestHookStateAt(t *testing.T) {
	dir := t.TempDir()
	sess := &Session{ID: "s1", Agent: "claude", hookToken: "tok", Meta: json.RawMessage(`{"id":"R-03"}`), subs: map[chan struct{}]struct{}{}}
	s := &Server{sessions: map[string]*Session{"s1": sess}, push: loadPush(dir), pii: &PII{}}
	hook := func(body string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/hook/s1", strings.NewReader(body))
		r.SetPathValue("id", "s1")
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		s.hook(w, r)
		if w.Code != 200 {
			t.Fatalf("훅 실패 %d: %s", w.Code, w.Body.String())
		}
	}
	at := func() (string, time.Time) {
		sess.mu.Lock()
		defer sess.mu.Unlock()
		return sess.State, sess.StateAt
	}
	pause := func() { time.Sleep(5 * time.Millisecond) }
	q := func(text string) string {
		return `{"hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"` + text + `","options":[{"label":"가"},{"label":"나"}]}]}}`
	}

	hook(`{"hook_event_name":"UserPromptSubmit"}`)
	st, t1 := at()
	if st != "working" || t1.IsZero() {
		t.Fatalf("working이 아님: %s", st)
	}
	pause()
	hook(`{"hook_event_name":"PostToolUse","tool_name":"Read","tool_input":{}}`)
	if st, t2 := at(); st != "working" || !t2.Equal(t1) {
		t.Fatal("상태가 그대로인데 stateAt이 바뀜(예전 '마지막 훅 시각' 버그)")
	}
	pause()
	hook(q("첫 질문"))
	st, t3 := at()
	if st != "waiting" || !t3.After(t1) {
		t.Fatalf("waiting이 되며 stateAt이 오르지 않음: %s", st)
	}
	pause()
	hook(q("다른 질문")) // waiting → waiting, 다른 확인 창
	if st, t4 := at(); st != "waiting" || !t4.After(t3) {
		t.Fatal("다른 확인 창으로 바뀌었는데 stateAt이 앞 창 기준으로 남음")
	}
	_, t4 := at()
	pause()
	hook(`{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"x"}`) // Wait가 있으면 그대로
	if _, t5 := at(); !t5.Equal(t4) {
		t.Fatal("같은 창에서 알림만 왔는데 stateAt이 바뀜")
	}
	pause()
	hook(`{"hook_event_name":"PostToolUse","tool_name":"AskUserQuestion","tool_input":{}}`)
	if st, t6 := at(); st != "working" || !t6.After(t4) {
		t.Fatalf("답한 뒤 working으로 바뀌며 stateAt이 오르지 않음: %s", st)
	}
}

// S30: 상태 시각이 없는 세션(셸, 훅이 아직 안 온 세션)은 0001년이 아니라 만든 시각으로 내보낸다. 저장값은 비운 채 둔다.
func TestSnapshotStateAtFallback(t *testing.T) {
	made := time.Date(2026, 12, 5, 15, 40, 15, 0, time.Local)
	sh := &Session{ID: "기-02", Agent: "zsh", CreatedAt: made}
	sn := sh.snapshot()
	if !sn.StateAt.Equal(made) {
		t.Fatalf("셸 세션 stateAt %v, createdAt %v", sn.StateAt, made)
	}
	if !sh.StateAt.IsZero() {
		t.Fatal("저장값이 바뀜")
	}
	b, _ := json.Marshal(&sn)
	if strings.Contains(string(b), "0001-01-01") || !sn.LastOut.Equal(made) { // stateAt·lastOutput 둘 다
		t.Fatalf("0 시각이 나감: %s", b)
	}
	later := made.Add(time.Hour)
	sh.StateAt = later
	if !sh.snapshot().StateAt.Equal(later) {
		t.Fatal("상태 시각이 있으면 그대로여야 함")
	}
}
