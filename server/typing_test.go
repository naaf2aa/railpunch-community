package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeTerm struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (f *fakeTerm) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.buf.Write(p)
}
func (f *fakeTerm) Read(p []byte) (int, error)     { select {} }
func (f *fakeTerm) Close() error                   { return nil }
func (f *fakeTerm) Resize(cols, rows uint16) error { return nil }
func (f *fakeTerm) Wait() int                      { return 0 }
func (f *fakeTerm) Kill()                          {}
func (f *fakeTerm) String() string                 { f.mu.Lock(); defer f.mu.Unlock(); return f.buf.String() }

func TestTypedAfter(t *testing.T) {
	cases := []struct {
		in        string
		typed, ok bool
	}{
		{"a", true, true},
		{"안녕", true, true},
		{"고쳐 줘\r", false, true},
		{"\r", false, true},
		{"\x03", false, true},
		{"\x15", false, true},
		{"\x1b[A", true, true},                 // 방향키(히스토리 불러오기): 치는 중 쪽으로
		{"\x1b[200~붙인 글\x1b[201~", true, true}, // 붙여넣기
		{"줄\x1b\r", true, true},                // Shift+Enter
		{"줄\\\r", true, true},                  // \ + Enter
		{"\x1b", false, false},                 // 단독 Esc(멈추기): 입력 줄을 바꾸지 않음(S29)
		{"\x1b[I", false, false},               // 포커스 알림은 사람 입력이 아님
		{"\x1b[O", false, false},
		{"\x1b[<0;10;5M", false, false}, // 마우스
		{"\x1b[Ia", true, true},
		// S29: 터미널 자동 응답은 사람 입력이 아니다
		{"\x1b[?1;2c", false, false},                       // 장치 속성(DA1)
		{"\x1b[>0;276;0c", false, false},                   // DA2
		{"\x1b[12;40R", false, false},                      // 커서 위치
		{"\x1b]11;rgb:1e1e/1e1e/1e1e\x1b\\", false, false}, // 색 질문 답(ESC\\)
		{"\x1b]10;rgb:ffff/ffff/ffff\x07", false, false},   // 색 질문 답(BEL)
		{"\x1b[?2004;1$y", false, false},                   // 모드 보고
		{"\x1bP>|xterm.js(5.5)\x1b\\", false, false},       // DCS
		{"\x1b[?1;2c\x1b[12;40R\x1b]11;rgb:0/0/0\x07", false, false},
		{"\x1b[Z", false, false},       // Shift+Tab(모드 바꾸기)
		{"\x1b[B", false, false},       // ↓
		{"\x1b[C\x1b[D", false, false}, // →←
		{"abc\x1b[D", true, true},      // 친 뒤 커서만 옮김: 남음
		{"abc\r\x1b", false, true},     // 보내고 Esc: 비었음
		{"\x1b[12;40Rx", true, true},   // 응답 뒤 사람 글자
	}
	for _, c := range cases {
		if typed, ok, _ := typedAfter([]byte(c.in), false); typed != c.typed || ok != c.ok {
			t.Errorf("%q → typed=%v ok=%v, 기대 %v %v", c.in, typed, ok, c.typed, c.ok)
		}
	}
	// 권한·질문 창(menu)의 숫자 한 글자는 메뉴 고르기: 바꾸지 않음. 메뉴가 아니면 글자
	if _, ok, k := typedAfter([]byte("2"), true); ok || k != "메뉴 숫자" {
		t.Errorf("메뉴 숫자: ok=%v %s", ok, k)
	}
	if typed, ok, _ := typedAfter([]byte("2"), false); !typed || !ok {
		t.Error("메뉴 밖 숫자는 글자")
	}
}

// S29 사용자 버그: 아무것도 안 쳤는데 「보내기」가 치던 글 때문에 거절됐다(웹 xterm 자동 응답이 사람 입력으로 잡힘).
// 자동 응답만 온 뒤 보내기 → 전달(409 아님). 사람이 글자를 친 뒤 보내기 → 409 typing. Enter 뒤에는 다시 보낼 수 있다.
func TestSendAfterTerminalReplies(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	_ = s.projects.SetAutoSend(DefaultID, false) // 사람 확인 대기로 걸리게
	send := func() int {
		if _, isErr := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"확인 부탁"}`)); isErr {
			t.Fatal("걸기 실패")
		}
		id := to.Pending[len(to.Pending)-1].ID
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/messages/"+id+"/send", nil)
		r.SetPathValue("id", id)
		r.SetPathValue("act", "send")
		s.actMessage(w, r)
		return w.Code
	}
	_ = to.humanWrite([]byte("\x1b[?1;2c\x1b[>0;276;0c\x1b[12;40R\x1b]11;rgb:1e1e/1e1e/1e1e\x1b\\\x1b[I"))
	if c := send(); c != 200 || !strings.Contains(ft.String(), "확인 부탁") {
		t.Fatalf("자동 응답만 왔는데 거절: %d", c)
	}
	_ = to.humanWrite([]byte("쓰던 글"))
	if c := send(); c != 409 {
		t.Fatalf("사람이 친 뒤인데 %d", c)
	}
	if !strings.Contains(to.holdNote(time.Now()), "마지막 사람 키 글자") || strings.Contains(to.holdNote(time.Now()), "쓰던 글") {
		t.Fatalf("로그 말: %s", to.holdNote(time.Now()))
	}
	_ = to.humanWrite([]byte("\r"))
	if c := send(); c != 200 {
		t.Fatalf("Enter 뒤에도 거절: %d", c)
	}
}

// 불변식(S16): 사람이 치던 글은 다른 세션 메시지와 함께 보내지 않는다. 치는 중 자동 전달은 대기(auto)로 남고,
// Enter 뒤 조용하고 쉬는 중이면 서버가 넣는다. 치다가 자리를 뜨면(글이 남음) 자동으로 넣지 않는다. 서버 자신의 입력은 영향 없음.
func TestAutoSendWaitsForTyping(t *testing.T) {
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, filepath.Join(dir, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	_ = reg.SetAutoSend(DefaultID, true)
	s := &Server{sessions: map[string]*Session{}, projects: reg}
	me := &Session{ID: "R-01", Agent: "claude", Project: DefaultID, GateState: "ok", Meta: json.RawMessage(`{"id":"R-01"}`)}
	ft := &fakeTerm{}
	to := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", term: ft}
	s.sessions = map[string]*Session{"R-01": me, "R-02": to}

	// 사람이 치는 중
	_ = to.humanWrite([]byte("치다 만 글"))
	out, isErr := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"자동 메시지"}`))
	if isErr || !strings.Contains(out, "대기") {
		t.Fatalf("치는 중인데 대기 안내가 아님: %s", out)
	}
	if strings.Contains(ft.String(), "자동 메시지") || len(to.Pending) != 1 || !to.Pending[0].Auto {
		t.Fatalf("치는 중에 넣었거나 대기 표시가 없음: %q %+v", ft.String(), to.Pending)
	}
	// 글이 남은 채 오래 지나도(자리를 뜸) 넣지 않는다
	s.flushPending(time.Now().Add(time.Minute))
	if strings.Contains(ft.String(), "자동 메시지") {
		t.Fatal("치던 글이 남았는데 자동으로 넣음")
	}
	// 사람이 직접 누른 '보내기'도 글이 남았으면 막는다
	if err := s.deliverNow(to, to.Pending[0], false); err != errTyping {
		t.Fatalf("글이 남았는데 수동 보내기가 막히지 않음: %v", err)
	}
	// Enter로 보냈다. 조용한 시간 안에는 아직 넣지 않는다
	_ = to.humanWrite([]byte("\r"))
	s.flushPending(time.Now())
	if strings.Contains(ft.String(), "자동 메시지") {
		t.Fatal("방금 Enter를 쳤는데 바로 넣음")
	}
	// 일하는 중이면 넣지 않는다
	to.mu.Lock()
	to.State = "working"
	to.mu.Unlock()
	s.flushPending(time.Now().Add(10 * time.Second))
	if strings.Contains(ft.String(), "자동 메시지") {
		t.Fatal("일하는 중에 넣음")
	}
	// 쉬는 중이 되고 조용하면 넣는다
	to.mu.Lock()
	to.State, to.StateAt = "idle", time.Now()
	to.humanAt = time.Now().Add(-10 * time.Second) // 마지막 사람 키에서 조용한 시간이 지남
	to.mu.Unlock()
	s.flushPending(time.Now())
	if got := ft.String(); !strings.Contains(got, "자동 메시지") || !strings.HasSuffix(got, "\r") || len(to.Pending) != 0 {
		t.Fatalf("조건이 맞았는데 넣지 않음: %q %+v", got, to.Pending)
	}
	if strings.Count(ft.String(), "치다 만 글") != 1 {
		t.Fatal("치던 글이 다시 들어감")
	}

	// 서버 자신의 입력(write)은 치는 중 표시를 바꾸지 않는다
	to.humanSubmitted()
	_ = to.write([]byte("\x1b[B"))
	if to.typingHold(false, time.Now()) {
		t.Fatal("서버 입력이 치는 중으로 잡힘")
	}
	// 바로 넣을 수 있으면 예전처럼 바로 간다(사람 키가 오래전)
	to.mu.Lock()
	to.humanAt = time.Now().Add(-time.Minute)
	to.mu.Unlock()
	if out, _ := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"두 번째"}`)); !strings.Contains(out, "바로 전달") {
		t.Fatalf("조용할 때 바로 전달되지 않음: %s", out)
	}
}

// S24: 세션 목록·상세의 "typing"은 입력창에 글이 남았는지 참·거짓만 싣는다(글 내용은 싣지 않음).
func TestSessionTypingFlag(t *testing.T) {
	ft := &fakeTerm{}
	sess := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, State: "idle", GateState: "ok", term: ft, subs: map[chan struct{}]struct{}{}}
	s := &Server{sessions: map[string]*Session{"R-02": sess}, msgs: &msgStore{byID: map[string]*Msg{}, order: map[string][]*Msg{}, readAt: map[string]time.Time{}}}
	list := func() string {
		w := httptest.NewRecorder()
		s.listSessions(w, httptest.NewRequest("GET", "/api/sessions", nil))
		return w.Body.String()
	}
	if b := list(); !strings.Contains(b, `"typing":false`) {
		t.Fatalf("글 없음인데: %s", b)
	}
	_ = sess.humanWrite([]byte("비밀스러운 초안"))
	if b := list(); !strings.Contains(b, `"typing":true`) || strings.Contains(b, "비밀스러운 초안") {
		t.Fatalf("치던 글 있음 표시가 틀리거나 글이 실림: %s", b)
	}
	_ = sess.humanWrite([]byte("\r"))
	if sess.snapshot().Typing {
		t.Fatal("보낸 뒤에도 typing")
	}
}
