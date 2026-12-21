package main

import (
	"testing"
	"time"
)

// 1.1.5 사용자 버그: 입력 줄이 비었는데 [보내기]가 「치던 글이 있다」로 막혔다.
// 마지막 키만 보던 판정을 글자 수 어림으로 바꾸고, 셀 수 없는 키는 셸 60초·에이전트 2분 뒤 풀린다.
func TestTypingLineCases(t *testing.T) {
	type step struct {
		keys string
		want bool
	}
	cases := []struct {
		name  string
		agent string
		steps []step
	}{
		{"빈 zsh 프롬프트(응답·포커스만)", "zsh", []step{{"\x1b[I\x1b[12;40R", false}}},
		{"친 뒤 Ctrl-C", "zsh", []step{{"ls -al", true}, {"\x03", false}}},
		{"친 뒤 Ctrl-U", "zsh", []step{{"rm 파일", true}, {"\x15", false}}},
		{"쳤다가 Backspace로 다 지움", "claude", []step{{"abc", true}, {"\x7f\x7f", true}, {"\x7f", false}}},
		{"Backspace가 0 아래로 안 내려감", "claude", []step{{"\x7f\x7f\x7f", false}, {"a", true}, {"\x7f", false}}},
		{"Tab만 누름", "zsh", []step{{"\t", false}, {"\t\t", false}}},
		{"방향키·Shift+Tab만", "codex", []step{{"\x1b[B\x1b[C\x1b[D\x1b[Z", false}}},
		{"↑로 불러온 글", "claude", []step{{"\x1b[A", true}}},
		{"↑ 뒤 Enter", "zsh", []step{{"\x1b[A", true}, {"\r", false}}},
		{"단어 지우기는 모름", "claude", []step{{"한 단어", true}, {"\x17", true}, {"\x1b\x7f", true}}},
		{"진짜 글 있음", "claude", []step{{"고쳐 줘", true}}},
		{"붙여넣기 뒤 Backspace 하나", "codex", []step{{"\x1b[200~긴 글\x1b[201~", true}, {"\x7f", true}}},
		{"Claude 빈 입력 칸에 Esc", "claude", []step{{"\x1b", false}}},
		{"보낸 뒤 비었음", "codex", []step{{"일 해 줘\r", false}}},
	}
	for _, c := range cases {
		s := &Session{ID: "T", Agent: c.agent, term: &fakeTerm{}}
		for i, st := range c.steps {
			_ = s.humanWrite([]byte(st.keys))
			if got := s.typingNow(time.Now()); got != st.want {
				t.Errorf("%s: %d번째(%q) 뒤 치는 중=%v, 기대 %v", c.name, i+1, st.keys, got, st.want)
			}
		}
	}
}

// 셀 수 없는 키로 남은 「치는 중」은 셸 60초·에이전트 2분 뒤 풀린다. 세션 목록 Typing과 보내기 막기가 같은 판정
func TestTypingStale(t *testing.T) {
	s, _, to, _, _ := newMsgServer(t)
	shell := &Session{ID: "Z", Agent: "zsh", term: &fakeTerm{}}
	_ = shell.humanWrite([]byte("q")) // less·top에서 누른 q(Enter 없음)
	if !shell.typingNow(time.Now()) {
		t.Fatal("방금 누른 q")
	}
	if shell.typingNow(time.Now().Add(61*time.Second)) || shell.typingNow(time.Now().Add(59*time.Second)) == false {
		t.Fatal("셸 60초 만료가 틀림")
	}
	shell.mu.Lock()
	shell.humanAt = time.Now().Add(-61 * time.Second)
	shell.mu.Unlock()
	if shell.snapshot().Typing {
		t.Fatal("60초 지난 셸이 목록에서 치는 중")
	}
	// 에이전트: ↑로 불러온 글은 2분 동안 보내기를 막고, 2분 뒤 풀린다
	_ = to.humanWrite([]byte("\x1b[A"))
	to.Pending = append(to.Pending, PendingMsg{ID: "m1", From: "R-01", Text: "메시지", At: time.Now()})
	if err := s.deliverNow(to, to.Pending[0], false); err != errTyping {
		t.Fatalf("↑ 뒤 보내기: %v", err)
	}
	if to.typingNow(time.Now().Add(119*time.Second)) == false || to.typingNow(time.Now().Add(121*time.Second)) {
		t.Fatal("에이전트 2분 만료가 틀림")
	}
	to.mu.Lock()
	to.humanAt = time.Now().Add(-121 * time.Second)
	to.mu.Unlock()
	if err := s.deliverNow(to, to.Pending[0], false); err != nil {
		t.Fatalf("2분 뒤에도 막힘: %v", err)
	}
	// 쳤다가 Backspace로 다 지우면 바로 보내기 됨
	to.Pending = append(to.Pending, PendingMsg{ID: "m2", From: "R-01", Text: "둘째", At: time.Now()})
	_ = to.humanWrite([]byte("ab"))
	_ = to.humanWrite([]byte("\x7f\x7f"))
	if err := s.deliverNow(to, to.Pending[0], false); err != nil {
		t.Fatalf("다 지운 뒤 막힘: %v", err)
	}
}
