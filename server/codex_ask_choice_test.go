package main

import (
	"strings"
	"testing"
	"time"
)

// 12/18 검토 D3NO 후속: 물음 문구만으로 숨은 승인 대기가 생겨 다른 세션 메시지를 막던 문제,
// 늦게 내보내는 권한 카드가 다른 대기를 덮던 문제, PostToolUse가 열린 권한 카드를 지우던 문제의 회귀시험.

// 선택지 없는 물음 문구(본문·옛 조각)는 숨은 대기도 대기도 알림도 아니다.
func TestCodexAskNeedsChoices(t *testing.T) {
	for _, screen := range []string{
		"Would you like to run the tests now?",
		"Would you like to run the following command?\r\n $ go test ./...",
		"Allow command?",
	} {
		x, n := screenSess()
		feedScreen(x, screen, false)
		x.mu.Lock()
		hidden := x.approvalHiddenLocked()
		x.mu.Unlock()
		if hidden {
			t.Errorf("선택지 없는 물음으로 입력을 막음: %q", screen)
		}
		settle()
		if n.Load() != 0 || x.snapshot().State == "waiting" {
			t.Errorf("선택지 없는 물음을 대기로 봄: %q", screen)
		}
	}
}

// 물음과 선택지가 다른 조각으로 오고 그 사이 명령이 길어 물음이 tail 밖으로 밀려도 같은 창으로 잇는다.
func TestCodexAskSplitChunks(t *testing.T) {
	x, n := screenSess()
	feedScreen(x, "Would you like to run the following command?\r\n", false)
	feedScreen(x, " $ "+strings.Repeat("go test ./... && ", 30)+"\r\n", false)
	x.mu.Lock()
	hidden := x.approvalHiddenLocked()
	x.mu.Unlock()
	if hidden {
		t.Fatal("선택지가 오기 전에 숨은 대기가 생김")
	}
	feedScreen(x, "› 1. Yes, proceed (y)\r\n  2. No, and tell Codex what to do differently (esc)", false)
	waitUntil(func() bool { wt := x.snapshot().Wait; return wt != nil && n.Load() >= 1 })
	settle() // 두 번째 알림이 없는지(부정)
	if wt := x.snapshot().Wait; wt == nil || wt.Kind != "permission" || n.Load() != 1 {
		t.Fatalf("나뉘어 온 실제 승인 창을 놓침: %+v 알림 %d", wt, n.Load())
	}
	// 선택지만 따로 와도 앞의 물음 없이는 대기가 아니다
	y, m := screenSess()
	feedScreen(y, "› 1. Yes, proceed (y)", false)
	settle()
	if m.Load() != 0 || y.snapshot().State == "waiting" {
		t.Fatal("물음 없는 선택지 조각을 대기로 봄")
	}
}

// 재생된 옛 화면: 실제 선택지가 없으면 끝난 턴·자동 검토 세션 모두 대기도 알림도 없다.
// 실제 선택지가 있으면 창이 살아 있을 수 있어 입력만 막는다(알림 없음).
func TestCodexAskReplayNeedsChoices(t *testing.T) {
	for _, c := range []struct {
		name     string
		ended    bool
		autoEdit bool
		screen   string
		wait     bool
	}{
		{"ended-only-question", true, false, "Would you like to run a command?", false},
		{"autoedit-only-question", false, true, "Would you like to make the following edits?", false},
		{"ended-real", true, false, codexRealAsk, true},
		{"autoedit-real", false, true, codexRealAsk, true},
	} {
		x, n := screenSess()
		x.State, x.turnEnded = "idle", c.ended
		if c.autoEdit {
			x.handoff.Permission = permAutoEdit
		}
		feedScreen(x, c.screen, true)
		settle()
		if c.wait {
			waitUntil(func() bool { return x.snapshot().State == "waiting" })
		}
		if n.Load() != 0 {
			t.Errorf("%s: 재생 화면으로 알림", c.name)
		}
		x.mu.Lock()
		got, hidden := x.State == "waiting", x.screenAsk != nil
		x.mu.Unlock()
		if got != c.wait || hidden {
			t.Errorf("%s: 대기 %v(숨은 %v), 기대 %v", c.name, got, hidden, c.wait)
		}
	}
}

// tail에 남은 옛 창(선택지)으로 다음 조각에서 다시 잡지 않는다.
func TestCodexAskOldTailNotReused(t *testing.T) {
	x, n := screenSess()
	feedScreen(x, codexRealAsk, false)
	x.setState("working") // 답이 끝나 새 차례
	feedScreen(x, " redraw", false)
	settle()
	if n.Load() != 0 || x.snapshot().State == "waiting" {
		t.Fatal("옛 창 조각으로 다시 대기를 만듦")
	}
}

// 늦게 내보내는 권한 카드는 질문·중대 결정을 덮지 않고, 그것이 풀린 뒤에 보인다.
func TestPermLaterDoesNotCoverOtherWait(t *testing.T) {
	for _, kind := range []string{"question", "decide"} {
		t.Run(kind, func(t *testing.T) {
			_, sess, hook := codexPermServer(t)
			// 실제 done 채널: 닫아야 waitDecideClear가 풀린다(nil이면 영원히 막혀 고루틴이 남는다).
			d := &decision{wait: &Wait{Kind: "decide", ReqID: "d1"}, done: make(chan struct{})}
			doneClosed := false
			sess.mu.Lock()
			sess.handoff.Permission = permAsk
			if kind == "question" {
				sess.State, sess.Wait = "waiting", &Wait{Kind: "question", ReqID: "q1"}
			}
			sess.mu.Unlock()
			ch := hook(permShell)
			// 실패해도 훅 고루틴을 정리한다: 결정을 풀고, 열린 권한 요청에 답하고, 훅이 끝나길 기다린다.
			t.Cleanup(func() {
				sess.decideHold.CompareAndSwap(d, nil)
				if !doneClosed {
					close(d.done)
				}
				sess.mu.Lock()
				p := sess.perm
				sess.mu.Unlock()
				if p != nil {
					select {
					case p.ch <- nil:
					default:
					}
				}
				select {
				case <-ch:
				case <-time.After(3 * time.Second):
					t.Error("훅 고루틴이 끝나지 않음")
				}
			})
			// 실제로 열린 권한 요청을 먼저 붙잡는다. decide는 그 같은 잠금 안에서 결정을 세운다:
			// 권한 요청은 permShowDelay 뒤에야 내보내므로 showPermLater가 결정을 보고 다시 기다리게 된다.
			var pr *permReq
			for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(time.Millisecond) {
				sess.mu.Lock()
				pr = sess.perm
				if pr != nil && kind == "decide" {
					sess.decideHold.Store(d)
					sess.State, sess.Wait = "waiting", &Wait{Kind: "decide", ReqID: "d1"}
				}
				sess.mu.Unlock()
				if pr != nil || time.Now().After(deadline) {
					break
				}
			}
			if pr == nil {
				t.Fatalf("%s: 권한 요청이 열리지 않음", kind)
			}
			settle()
			if wt := sess.snapshot().Wait; wt == nil || wt.Kind != kind {
				t.Fatalf("%s: 늦은 권한 카드가 덮음: %+v", kind, wt)
			}
			sess.mu.Lock()
			if kind == "decide" {
				sess.decideHold.Store(nil)
				close(d.done)
				doneClosed = true
			}
			sess.State, sess.Wait = "working", nil
			sess.mu.Unlock()
			// showPermLater 재시도가 권한 카드를 내보낼 때까지(지연마다 다시 본다)
			var wt *Wait
			for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				wt = sess.snapshot().Wait
				if (wt != nil && wt.ReqID == pr.id) || time.Now().After(deadline) {
					break
				}
			}
			if wt == nil || wt.ReqID != pr.id {
				t.Fatalf("%s: 앞 대기가 풀린 뒤 권한 카드가 보이지 않음: %+v", kind, wt)
			}
		})
	}
}

// 병렬 호출의 PostToolUse가 아직 열린 권한 요청의 단추 카드를 지우지 않는다.
func TestPostToolUseKeepsOpenPerm(t *testing.T) {
	_, sess, hook := codexPermServer(t)
	sess.mu.Lock()
	sess.handoff.Permission = permAsk
	sess.mu.Unlock()
	done := hookDone(t, sess, hook(permShell))
	// 권한 카드가 먼저 보인 뒤 PostToolUse를 보낸다
	if !waitUntil(func() bool { wt := sess.snapshot().Wait; return wt != nil && wt.ReqID != "" }) {
		t.Fatalf("권한 카드가 보이지 않음: %+v", sess.snapshot().Wait)
	}
	<-hook(`{"hook_event_name":"PostToolUse","tool_name":"shell","tool_input":{"command":["ls"]}}`)
	sess.mu.Lock()
	pr := sess.perm
	sess.mu.Unlock()
	sn := sess.snapshot()
	if pr == nil || sn.State != "waiting" || sn.Wait == nil || sn.Wait.ReqID != pr.id {
		t.Fatalf("PostToolUse가 열린 권한 카드를 지움: %q %+v", sn.State, sn.Wait)
	}
	pr.ch <- nil
	done()
}

// 지연 값은 고루틴 시작 때 잡는다: 시작 뒤 전역 값을 바꿔도 그 값으로 기다리지 않는다.
func TestPermShowDelayCaptured(t *testing.T) {
	old := permShowDelay
	permShowDelay = 20 * time.Millisecond
	defer func() { permShowDelay = old }()
	x, n := screenSess()
	feedScreen(x, codexRealAsk, false)
	permShowDelay = time.Hour // 이미 시작한 고루틴에 영향 없음(경쟁 검사에도 걸리지 않음)
	waitUntil(func() bool { return n.Load() >= 1 })
	permShowDelay = 20 * time.Millisecond
	if n.Load() != 1 {
		t.Fatalf("잡아 둔 지연으로 내보내지 않음: 알림 %d", n.Load())
	}
}

// 자동 검토와 사람이 답할 새 창이 같은 출력 꼬리 안에 공존할 수 있다.
func TestCodexReviewBoundary(t *testing.T) {
	for _, parts := range [][]string{
		{"Auto-reviewer denied\r\n", codexRealAsk},
		{"Auto-reviewer denied\r\n" + codexRealAsk},
		{"Auto-reviewer denied\r\nWould you like to run a command?\r\n", "Yes, proceed (y)"},
	} {
		x, _ := screenSess()
		x.GateState = "ok"
		for _, p := range parts {
			feedScreen(x, p, false)
		}
		x.mu.Lock()
		allowed := x.pasteAllowedLocked(true)
		x.mu.Unlock()
		if allowed {
			t.Errorf("새 수동 승인 창에 입력이 열림: %q", parts)
		}
	}
	x, _ := screenSess()
	feedScreen(x, codexRealAsk, true)
	feedScreen(x, "Auto-reviewer app", false)
	feedScreen(x, "roved", false)
	if x.snapshot().State == "waiting" {
		t.Error("두 조각으로 온 자동 검토 뒤에 대기가 남음")
	}
}

func TestCodexReviewKeepsOtherWaits(t *testing.T) {
	for _, w := range []*Wait{
		{Kind: "permission", ReqID: "open"},
		{Kind: "question", Manual: true},
		{Kind: "hooks", Manual: true},
		{Kind: "decide"},
	} {
		x, n := screenSess()
		x.State, x.Wait = "waiting", w
		feedScreen(x, "Auto-reviewer app", false)
		feedScreen(x, "roved\r\n"+codexRealAsk, false)
		if x.Wait != w || x.State != "waiting" || n.Load() != 0 {
			t.Errorf("다른 대기를 바꿈: %s", w.Kind)
		}
	}
}

func TestCodexReviewEverySplit(t *testing.T) {
	const review = "Reviewing approval request automatically"
	for i := 1; i < len(review); i++ {
		x, _ := screenSess()
		feedScreen(x, codexRealAsk, true)
		feedScreen(x, review[:i], false)
		feedScreen(x, review[i:], false)
		if x.snapshot().State == "waiting" {
			t.Fatalf("%d번째 바이트에서 나뉜 자동 검토로 대기가 남음", i)
		}
	}
}
