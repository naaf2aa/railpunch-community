package main

import (
	"strings"
	"testing"
	"time"
)

// 1.1.1 Q3: 폴더 믿기 띠는 사람이 답하면 풀리고, 옛 tail로 다시 잡히지 않는다(서버는 대신 답하지 않음).
func trustScreen() []byte {
	return []byte("\x1b[2J\x1b[1;1HAccessing workspace:\x1b[2;1H /Users/x/proj \x1b[3;1HQuick safety check: Is this a project you created or one you trust?\x1b[5;1H❯ 1. Yes, I trust this folder\x1b[6;1H  2. No, exit")
}

func TestTrustBannerReleasedByInput(t *testing.T) {
	ft := &fakeTerm{}
	s := &Session{ID: "T1", Agent: "claude", term: ft}
	s.mu.Lock()
	s.findArtifacts(trustScreen())
	if s.Wait == nil || s.Wait.Kind != "trust" || s.State != "waiting" {
		s.mu.Unlock()
		t.Fatalf("믿기 창을 못 잡음: %q %+v", s.State, s.Wait)
	}
	if len(s.tail) != 0 {
		s.mu.Unlock()
		t.Fatalf("잡은 뒤 tail을 비우지 않음: %q", s.tail)
	}
	s.mu.Unlock()
	// 터미널이 저절로 보낸 응답(포커스 보고)은 사람 키가 아니다
	time.Sleep(2 * time.Millisecond)
	_ = s.humanWrite([]byte("\x1b[I"))
	s.mu.Lock()
	s.findArtifacts([]byte("\x1b[5;3H"))
	stillWaiting := s.Wait != nil
	s.mu.Unlock()
	if !stillWaiting {
		t.Fatal("포커스 보고만으로 풀림")
	}
	// 사람이 메뉴 숫자 1로 답함 → 다음 출력에서 풀림. 서버가 키를 보내지는 않는다(fakeTerm에 사람 키만)
	_ = s.humanWrite([]byte("1"))
	s.mu.Lock()
	s.findArtifacts([]byte("\x1b[2J\x1b[1;1H"))
	if s.Wait != nil || s.State != "" {
		s.mu.Unlock()
		t.Fatalf("답한 뒤에도 띠가 남음: %q %+v", s.State, s.Wait)
	}
	// 같은 믿기 글이 다시 나와도(옛 화면 다시 그리기) 세션당 한 번만
	s.findArtifacts(trustScreen())
	if s.Wait != nil {
		s.mu.Unlock()
		t.Fatal("다시 잡힘")
	}
	s.mu.Unlock()
	ft.mu.Lock()
	got := ft.buf.String()
	ft.mu.Unlock()
	if got != "\x1b[I1" {
		t.Fatalf("세션에 들어간 키가 사람 키뿐이 아님: %q", got)
	}
}

func TestTrustBannerNotReArmedByOldTail(t *testing.T) {
	s := &Session{ID: "T2", Agent: "claude", term: &fakeTerm{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.findArtifacts(trustScreen())
	// 훅이 와서 상태가 바뀌었다가(setState는 잠금을 잡으므로 여기서는 직접) 다시 ""로 돌아가도
	s.State, s.Wait, s.StateAt = "", nil, time.Now()
	s.findArtifacts([]byte(" more"))
	if s.Wait != nil {
		t.Fatal("옛 tail의 믿기 글로 다시 잡힘")
	}
	if strings.Contains(string(s.tail), "trust") {
		t.Fatalf("tail에 옛 믿기 글: %q", s.tail)
	}
}

func TestTrustBannerReleasedByHook(t *testing.T) {
	s := &Session{ID: "T3", Agent: "claude", term: &fakeTerm{}}
	s.mu.Lock()
	s.findArtifacts(trustScreen())
	s.mu.Unlock()
	s.setState("idle") // 첫 훅(SessionStart·UserPromptSubmit 등)이 상태를 바꾼다
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Wait != nil || s.State != "idle" {
		t.Fatalf("훅으로 풀리지 않음: %q %+v", s.State, s.Wait)
	}
	s.findArtifacts(trustScreen())
	if s.Wait != nil {
		t.Fatal("훅 뒤 다시 잡힘")
	}
}

func TestTrustBannerReleasedWhenScreenGone(t *testing.T) {
	s := &Session{ID: "T4", Agent: "claude", term: &fakeTerm{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.findArtifacts(trustScreen())
	s.StateAt = time.Now().Add(-2 * time.Second) // 1초가 지났다고 친다
	// 창 조각(folder 낱말)이 섞인 큰 화면은 사라진 것이 아니다
	s.findArtifacts([]byte(strings.Repeat("x", 600) + " folder"))
	if s.Wait == nil {
		t.Fatal("창 조각이 섞인 화면에 풀림")
	}
	// 테두리만 많은 큰 조각(바이트로는 크지만 글자는 적음)도 아니다
	s.findArtifacts([]byte("╭" + strings.Repeat("─", 300) + "╮ /Users/x/proj"))
	if s.Wait == nil {
		t.Fatal("테두리 조각에 풀림")
	}
	// 작은 출력(커서 깜빡임)도 아니다
	s.findArtifacts([]byte("\x1b[?25h ok"))
	if s.Wait == nil {
		t.Fatal("작은 출력에 풀림")
	}
	// 믿기 글 없는 큰 새 화면(Claude 시작 화면)이면 풀린다
	s.findArtifacts([]byte("\x1b[2J" + strings.Repeat("Welcome to Claude Code ", 30)))
	if s.Wait != nil {
		t.Fatal("창이 사라진 화면에도 띠가 남음")
	}
}
