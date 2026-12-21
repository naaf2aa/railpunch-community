package main

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 검토: 자동 보류된 결과는 사람 확인 알림을 내지 않고, 자동 전달이 아닌 결과(진짜 사람 확인)는 알림을 낸다.
func TestResultAutoHoldNoHumanNotify(t *testing.T) {
	s, _, to, ft, _ := newMsgServer(t)
	var n atomic.Int32
	to.notify = func(title, body string) {
		if title == "메시지 확인 필요" {
			n.Add(1)
		}
	}
	child := &Session{ID: "R-03", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-03"}`), State: "idle", GateState: "ok"}
	s.sessions[child.ID] = child

	to.mu.Lock()
	to.State = "waiting" // 권한 창: 자동 전달이 막혀 보류
	to.mu.Unlock()
	if !s.deliverResult(child, to.ID, "[R-03 결과]", "결과 하나") {
		t.Fatal("결과 전달 실패")
	}
	to.mu.Lock()
	if len(to.Pending) != 1 || !to.Pending[0].Auto || to.Pending[0].Reason != "waiting" {
		to.mu.Unlock()
		t.Fatalf("자동 보류가 아님: %+v", to.Pending)
	}
	to.Pending = nil
	to.State = "idle"
	to.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	if n.Load() != 0 || ft.String() != "" {
		t.Fatalf("자동 보류인데 알림 %d번, 입력 %q", n.Load(), ft.String())
	}

	_ = s.projects.SetAutoSend(DefaultID, false) // 자동 전달이 아님: 사람이 '보내기'를 눌러야 들어간다
	if !s.deliverResult(child, to.ID, "[R-03 결과]", "결과 둘") {
		t.Fatal("결과 전달 실패")
	}
	to.mu.Lock()
	manual := len(to.Pending) == 1 && !to.Pending[0].Auto
	to.mu.Unlock()
	if !manual {
		t.Fatalf("사람 확인 대기가 아님: %+v", to.Pending)
	}
	deadline := time.Now().Add(time.Second)
	for n.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n.Load() != 1 {
		t.Fatalf("사람 확인 알림 %d번", n.Load())
	}
}

// 검토: send가 errWaiting으로 보류될 때 권한 창이 실제로 떠 있을 때만 「권한 창」이라 안내한다.
func TestSendHoldWhyMatchesState(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	to.decideHold.Store(&decision{}) // 권한 창은 없지만 붙여넣기가 막힌 경우(errWaiting)
	out := sendTo(t, s, me, `{"to":"R-02","message":"하나"}`)
	if strings.Contains(out, "권한 창") || !strings.Contains(out, "지금은 입력을 받을 수 없는 상태라 대기에 두었습니다") {
		t.Fatalf("권한 창이 없는데: %s", out)
	}
	to.decideHold.Store(nil)
	to.mu.Lock()
	if len(to.Pending) != 1 || !to.Pending[0].Auto || to.Pending[0].Reason != "waiting" { // 보류 판정·reason은 그대로
		to.mu.Unlock()
		t.Fatalf("보류 기록: %+v", to.Pending)
	}
	to.Pending = nil
	to.State = "waiting"
	to.mu.Unlock()
	if out := sendTo(t, s, me, `{"to":"R-02","message":"둘"}`); !strings.Contains(out, "권한 창이 떠 있어 대기에 두었습니다") {
		t.Fatalf("권한 창 안내가 없음: %s", out)
	}
	if ft.String() != "" {
		t.Fatalf("보류인데 입력됨: %q", ft.String())
	}
}

// 검토: 공통 errWaiting은 권한 창이라 단정하지 않고, 번역 사전에 같은 원문이 있다(409 error 문구).
func TestErrWaitingNeutralTranslated(t *testing.T) {
	if strings.Contains(errWaiting.Error(), "권한") {
		t.Fatalf("errWaiting이 권한 창이라 단정: %s", errWaiting)
	}
	if !errors.Is(errStaged, errWaiting) || holdReason(errWaiting) != "waiting" {
		t.Fatal("errWaiting 판정이 바뀜")
	}
	for _, lang := range []string{"en", "ja", "zh-Hans", "zh-Hant", "fr", "es"} {
		if got := tr(lang, errWaiting.Error()); got == errWaiting.Error() || got == "" {
			t.Fatalf("%s 번역 없음: %q", lang, got)
		}
	}
}
