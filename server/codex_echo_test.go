package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type codexDrawTerm struct {
	fakeTerm
	s    *Session
	draw string
}

func (t *codexDrawTerm) Write(p []byte) (int, error) {
	n, err := t.fakeTerm.Write(p)
	if t.draw != "" {
		t.s.mu.Lock()
		t.s.noteBurst([]byte(t.draw), time.Now())
		t.s.mu.Unlock()
		t.draw = ""
	}
	return n, err
}

func TestCodexDrawnConfirmationWords(t *testing.T) {
	const prompt = "테스트 문구 trust approve allow log in press enter 확인"
	// Codex 0.178.0은 글자와 낱말 사이를 커서 이동으로 그린다.
	const echo = "\x1b[34;3H\x1b[22m테\x1b[34;5H스\x1b[34;7H트\x1b[34;10H문\x1b[34;12H구\x1b[34;15Htrust\x1b[34;21Happrove\x1b[34;29Hallow\x1b[34;35Hlog\x1b[34;39Hin\x1b[34;42Hpress\x1b[34;48Henter"
	for _, popup := range []string{"", "\r\nDo you trust this folder?", "\r\nAllow access?", "\r\nLog in", "\r\nPress enter", "\r\n› 1. Update now", "\x1b]7501;state=blocked:app=codex:kind=question\x07"} {
		c, _ := readySess("codex")
		term := &codexDrawTerm{s: c, draw: echo + popup}
		c.term = term
		c.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
		ok, err := c.typeInitPrompt(prompt, time.Now())
		if popup == "" {
			if !ok || err != nil || term.String() != prompt+"\r" {
				t.Errorf("본인 입력을 확인 화면으로 오인: %v", err)
			}
		} else if ok || !errors.Is(err, errEnterHeld) || strings.Contains(term.String(), "\r") {
			t.Errorf("선택 창 위에서 전송: %q", popup)
		}
	}
}

func TestCodexChoiceOutranksPromptText(t *testing.T) {
	for _, screen := range []string{"Do you trust this folder?", "Would you like to run this command?", "선택창입니다 Allow access?", "Update available", "› 1. Continue", "\x1b]7501;state=blocked:app=codex:kind=question\x07"} {
		c, _ := readySess("codex")
		c.noteBurst([]byte("Ask Codex to do anything"), time.Now())
		c.codexTyping = compactDraw(screen + " Ask Codex to do anything")
		c.codexMarks([]byte("\r\n" + screen + " Ask Codex to do anything"))
		if !c.codexBlocked() {
			t.Fatal("실제 선택 창이 본문이나 자리 글자에 가려짐", screen)
		}
	}
}

func TestCodexChoiceAfterCursorMove(t *testing.T) {
	const draw = "\x1b[34;3H일반 문구를 여기서 approve"
	for _, popup := range []string{"\x1b[20;2HAllow\x1b[20;8Haccess?", "\x1b[6;3HLog\x1b[6;7Hin", "\x1b[6;3H› 1. Update now"} {
		c, _ := readySess("codex")
		c.codexMarks([]byte("Ask Codex to do anything"))
		c.codexTyping = compactDraw("일반 문구를 여기서 approve 후 전송")
		c.codexMarks([]byte(draw))
		if c.codexBlocked() {
			t.Fatal("입력 칸 문맥을 선택 창으로 봄")
		}
		c.codexMarks([]byte(popup))
		if !c.codexBlocked() {
			t.Fatal("커서 이동 뒤의 선택 창을 놓침", popup)
		}
	}
}

func TestCodexEchoCannotCrossRows(t *testing.T) {
	for _, move := range []string{"\x1b[10;3H", "\x1b[10;3f", "\x1b[1A", "\x1b[B", "\x1b[10d", "\x1b[E", "\x1b[F", "\n"} {
		c, _ := readySess("codex")
		c.codexMarks([]byte("Ask Codex to do anything"))
		c.codexTyping = compactDraw("동일한 문구입니다 approve")
		c.codexMarks([]byte("\x1b[34;3H동일한 문구입니다"))
		c.codexMarks([]byte(move + "approve"))
		if !c.codexBlocked() {
			t.Errorf("행 이동 %q 뒤의 확인 문구를 입력으로 오인", move)
		}
	}
}

func TestCodexEchoCursorChunks(t *testing.T) {
	for _, end := range []string{"\x1b[34;31H", "\x1b[12;31H"} {
		c, _ := readySess("codex")
		c.codexMarks([]byte("Ask Codex to do anything"))
		c.codexTyping = compactDraw("같은 문맥을 그리는 log in")
		c.codexMarks([]byte("\x1b[34;3H같은 문맥을 그리는"))
		c.codexMarks([]byte("\x1b[34;27Hlog"))
		c.codexMarks([]byte(end + "in"))
		if c.codexBlocked() != strings.Contains(end, "12;") {
			t.Errorf("두 낱말 사이 행 판정 오류: %q", end)
		}
	}
}

func TestCodexEchoRowAfterLineBreak(t *testing.T) {
	for _, move := range []string{"\n", "\r\n", "\v", "\f", "\x1bD", "\x1bE", "\x1bM", "\x1b8"} {
		for _, split := range []bool{false, true} {
			c, _ := readySess("codex")
			c.codexMarks([]byte("Ask Codex to do anything"))
			c.codexTyping = compactDraw("이어서 그린 문구입니다 approve")
			line := "\x1b[34;3H첫째 줄" + move + "이어서 그린 문구입니다"
			back := "\x1b[34;3Happrove"
			if split {
				c.codexMarks([]byte(line))
				c.codexMarks([]byte(back))
			} else {
				c.codexMarks([]byte(line + back))
			}
			if !c.codexBlocked() {
				t.Errorf("%q 이후 이전 행으로 돌아온 문맥을 연결함 split=%v", move, split)
			}
		}
	}
}

func TestCodexSplitBlockedSignalDuringTyping(t *testing.T) {
	const osc = "\x1b]7501;state=blocked:app=codex:kind=question\x07"
	for i := 0; i <= len(osc); i++ {
		c, _ := readySess("codex")
		c.codexMarks([]byte("Ask Codex to do anything"))
		c.codexTyping = "typing"
		c.codexMarks([]byte(osc[:i]))
		c.codexMarks([]byte(osc[i:]))
		if !c.codexBlocked() {
			t.Fatalf("상태 신호가 조각 경계 %d에서 사라짐", i)
		}
	}
}

// 긴 인계문에서 앞 조각을 뒤늦게 다시 그려도 확인 창과 구별한다.
type delayedHandoffTerm struct {
	fakeTerm
	s     *Session
	popup string
}

func (t *delayedHandoffTerm) Write(p []byte) (int, error) {
	n, err := t.fakeTerm.Write(p)
	if len(t.String()) == 3582 {
		t.s.mu.Lock()
		t.s.noteBurst([]byte("\x1b[34;3H당시 Mac에서 aws login"+t.popup), time.Now())
		t.s.mu.Unlock()
	}
	return n, err
}

func TestCodexDelayedHandoffEcho(t *testing.T) {
	const prefix = "당시 Mac에서 aws "
	prompt := strings.Repeat("a", 4*512+6-len(prefix)) + prefix + "login" + strings.Repeat("b", 2000)
	for _, popup := range []string{"", "\r\nLog in", "\x1b[20;2HAllow access?"} {
		c, _ := readySess("codex")
		term := &delayedHandoffTerm{s: c, popup: popup}
		c.term = term
		c.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
		ok, err := c.typeInitPrompt(prompt, time.Now())
		if popup == "" {
			if !ok || err != nil || term.String() != prompt+"\r" {
				t.Errorf("인계문 전송 중단: bytes=%d err=%v", len(term.String()), err)
			}
		} else if ok || !errors.Is(err, errEnterHeld) || len(term.String()) != 3582 {
			t.Errorf("확인 창에서 입력을 멈추지 않음: %q", popup)
		}
	}
}
