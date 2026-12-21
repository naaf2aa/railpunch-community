package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 12/18 검토: 자동 승인(자동 검토)·재생·일반 문장·곧 거둬지는 요청에 「확인 필요」 알림이 가던 문제의 회귀시험.
// 실제 사람이 답할 승인(살아 있는 화면 창, 시간 초과 뒤 터미널 창, 훅 단추)은 그대로 알려야 한다.

// 시험 전체에서 대기 내보내기 지연을 짧게 둔다(기존 시험은 1초 안에 대기를 확인한다).
func init() { permShowDelay = 20 * time.Millisecond }

const codexRealAsk = "Would you like to run the following command?\r\n $ go test\r\n› 1. Yes, proceed (y)\r\n  2. No, and tell Codex what to do differently (esc)"

func screenSess() (*Session, *atomic.Int32) {
	var n atomic.Int32
	x := &Session{ID: "C-01", Agent: "codex", State: "working", subs: map[chan struct{}]struct{}{}}
	x.notify = func(string, string) { n.Add(1) }
	return x, &n
}

func feedScreen(x *Session, chunk string, replay bool) {
	x.mu.Lock()
	x.scanArtifacts([]byte(chunk), replay)
	x.mu.Unlock()
}

// settle은 「일어나지 않음」(부정 결과)을 볼 때만 쓴다: 그 시간 동안 대기·알림이 없어야 한다.
func settle() { time.Sleep(permShowDelay*3 + 30*time.Millisecond) }

// 긍정 결과(대기·알림이 생김)는 고정 지연 대신 제한시간 안에서 조건이 맞을 때까지 본다.
// Windows 부하에서는 90ms 고정 지연으로 모자라 시험이 거짓으로 실패했다(12/18 검토).
const pollLimit = 5 * time.Second

func waitUntil(cond func() bool) bool {
	for deadline := time.Now().Add(pollLimit); ; time.Sleep(5 * time.Millisecond) {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// 훅 고루틴의 끝을 받는 함수를 돌려준다. 시험이 중간에 실패해 받지 못하면
// 정리 때 열린 권한 요청에 답하고 훅이 끝나길 기다려 고루틴을 남기지 않는다.
func hookDone(t *testing.T, sess *Session, ch chan []byte) func() []byte {
	t.Helper()
	var out []byte
	done := false
	t.Cleanup(func() {
		if done {
			return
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
	return func() []byte {
		if !done {
			out, done = <-ch, true
		}
		return out
	}
}

// 자동 검토 표시·일반 문장은 대기도 알림도 아니다. 재생 화면은 상태만 두고 알리지 않는다.
func TestScreenAskNoise(t *testing.T) {
	for _, c := range []struct {
		name, screen string
		replay, wait bool
	}{
		{"review", "Would you like to run the following command?\r\n $ go test\r\nReviewing approval request automatically…", false, false},
		{"prose", "The tool will approve this automatically. We allow command execution here.", false, false},
		{"replay", codexRealAsk, true, true},
	} {
		x, n := screenSess()
		x.handoff.Permission = permAutoEdit
		feedScreen(x, c.screen, c.replay)
		settle()
		if n.Load() != 0 {
			t.Errorf("%s: 사람이 답할 창이 아닌데 알림", c.name)
		}
		if c.wait {
			waitUntil(func() bool { return x.snapshot().State == "waiting" })
		}
		if got := x.snapshot().State == "waiting"; got != c.wait {
			t.Errorf("%s: 대기 %v, 기대 %v", c.name, got, c.wait)
		}
	}
}

// 실제 직접 승인 창은 지연 뒤 수동 대기 + 알림 한 번. 지연 동안은 입력을 막는다.
func TestScreenAskRealStillNotifies(t *testing.T) {
	x, n := screenSess()
	feedScreen(x, codexRealAsk, false)
	x.mu.Lock()
	hidden, paste := x.approvalHiddenLocked(), x.pasteAllowedLocked(true)
	x.mu.Unlock()
	if !hidden || paste {
		t.Fatal("내보내기 전 승인 대기 동안 입력이 열려 있음")
	}
	feedScreen(x, " (y)", false) // 같은 창을 다시 그려도 두 번 알리지 않는다
	waitUntil(func() bool {
		sn := x.snapshot()
		return sn.State == "waiting" && sn.Wait != nil && n.Load() >= 1
	})
	settle() // 두 번째 알림이 없는지(부정)
	sn := x.snapshot()
	if sn.State != "waiting" || sn.Wait == nil || !sn.Wait.Manual || sn.Wait.Kind != "permission" {
		t.Fatalf("살아 있는 직접 승인 창을 놓침: %q %+v", sn.State, sn.Wait)
	}
	if n.Load() != 1 {
		t.Fatalf("알림 %d번", n.Load())
	}
}

// 창 뒤에 자동 검토 표시가 오면(지연 안) 알리지 않고, 이미 대기였으면 푼다.
func TestScreenAskThenAutoReview(t *testing.T) {
	x, n := screenSess()
	feedScreen(x, codexRealAsk, false)
	feedScreen(x, "\r\nReviewing approval request automatically…", false)
	settle()
	if n.Load() != 0 || x.snapshot().State == "waiting" {
		t.Fatal("자동 검토로 넘어간 요청을 알림")
	}
	// 재생으로 대기가 된 뒤 실시간 자동 검토 표시 → 대기를 푼다
	y, _ := screenSess()
	feedScreen(y, codexRealAsk, true)
	feedScreen(y, "Auto-reviewer approved", false)
	if y.snapshot().State == "waiting" {
		t.Fatal("자동 검토가 승인했는데 대기가 남음")
	}
}

// 훅 권한 요청이 열려 있으면 화면 짐작은 알리지 않는다(훅 단추가 대신). 턴이 바뀌면 화면 짐작은 버린다.
func TestScreenAskYieldsToHookAndTurn(t *testing.T) {
	x, n := screenSess()
	x.perm = &permReq{id: "abc"}
	feedScreen(x, codexRealAsk, false)
	settle()
	if n.Load() != 0 {
		t.Fatal("훅 요청과 화면 짐작이 겹쳐 두 번 알림")
	}
	y, m := screenSess()
	feedScreen(y, codexRealAsk, false)
	y.setState("working")
	settle()
	if m.Load() != 0 || y.snapshot().State == "waiting" {
		t.Fatal("새 차례 뒤 낡은 화면 짐작을 알림")
	}
}

func hookCtx(s *Server, ctx context.Context, body string) chan []byte {
	out := make(chan []byte, 1)
	go func() {
		r := httptest.NewRequest("POST", "/api/hook/C-01?wait=1", strings.NewReader(body)).WithContext(ctx)
		r.SetPathValue("id", "C-01")
		r.Header.Set("Authorization", "Bearer tok")
		w := httptest.NewRecorder()
		s.hook(w, r)
		out <- w.Body.Bytes()
	}()
	return out
}

const permShell = `{"hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":["go","test"]}}`

// --approve-for-me 세션: 훅은 결정 없이(빈 답) 바로 돌아가 Codex 자동 검토로 넘긴다. 허용을 만들지 않고 대기·알림도 없다.
func TestCodexAutoEditPermPassesToReviewer(t *testing.T) {
	_, sess, hook := codexPermServer(t)
	sess.mu.Lock() // 서버가 세션을 뒤에서 돈다(경쟁 검사)
	sess.handoff.Permission = permAutoEdit
	sess.mu.Unlock()
	select {
	case out := <-hook(permShell):
		if len(out) != 0 {
			t.Fatalf("자동 검토 세션에 결정을 냄: %s", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("자동 검토 세션의 권한 훅이 사람 답을 기다림(자동 검토를 가로챔)")
	}
	settle()
	sn := sess.snapshot()
	if sn.State == "waiting" || sn.Wait != nil {
		t.Fatalf("자동 검토 세션에 대기가 생김: %+v", sn.Wait)
	}
	sess.mu.Lock()
	p := sess.perm
	sess.mu.Unlock()
	if p != nil {
		t.Fatal("자동 검토 세션에 열린 권한 요청이 남음")
	}
	// 「묻기」 세션은 그대로 단추 달린 대기
	_, ask, hook2 := codexPermServer(t)
	ask.mu.Lock()
	ask.handoff.Permission = permAsk
	ask.mu.Unlock()
	done := hookDone(t, ask, hook2(permShell))
	waitUntil(func() bool { wt := ask.snapshot().Wait; return wt != nil && wt.ReqID != "" })
	if wt := ask.snapshot().Wait; wt == nil || wt.ReqID == "" || wt.Manual {
		t.Fatalf("「묻기」 세션의 권한 단추가 없음: %+v", wt)
	}
	ask.mu.Lock()
	pr := ask.perm
	ask.mu.Unlock()
	pr.ch <- nil
	done()
}

// 지연 안에 거둬진 훅 요청: 대기로 보인 적도 없고, 낡은 수동 대기도 남지 않는다.
func TestHookPermWithdrawnBeforeShown(t *testing.T) {
	old := permShowDelay
	permShowDelay = 300 * time.Millisecond
	defer func() { permShowDelay = old }()
	s, sess, _ := codexPermServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	ch := hookCtx(s, ctx, permShell)
	time.Sleep(50 * time.Millisecond)
	if sess.snapshot().State == "waiting" {
		t.Fatal("지연 전에 대기가 보임(목록을 읽는 메뉴바가 바로 알림)")
	}
	sess.mu.Lock()
	hidden := sess.approvalHiddenLocked()
	sess.mu.Unlock()
	if !hidden {
		t.Fatal("내보내기 전 훅 요청 동안 입력이 막히지 않음")
	}
	cancel()
	<-ch
	time.Sleep(permShowDelay + 100*time.Millisecond)
	if sn := sess.snapshot(); sn.State == "waiting" || sn.Wait != nil {
		t.Fatalf("거둬진 요청이 대기로 남음: %+v", sn.Wait)
	}
}

// 보인 뒤 거둬진 훅 요청: 낡은 「터미널에서 직접」 대기로 바꾸지 않고 푼다.
func TestHookPermWithdrawnAfterShownClears(t *testing.T) {
	s, sess, _ := codexPermServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // 실패해도 훅 고루틴이 요청을 거두고 끝나게
	done := hookDone(t, sess, hookCtx(s, ctx, permShell))
	waitUntil(func() bool { wt := sess.snapshot().Wait; return wt != nil && wt.ReqID != "" })
	if wt := sess.snapshot().Wait; wt == nil || wt.ReqID == "" {
		t.Fatal("열린 요청이 대기로 보이지 않음")
	}
	cancel()
	done()
	if sn := sess.snapshot(); sn.State == "waiting" || sn.Wait != nil {
		t.Fatalf("거둬진 요청이 수동 대기로 남음: %+v", sn.Wait)
	}
}

// 지연보다 먼저 시간 초과: 터미널 창이 살아 있으니 수동 대기로 내보낸다.
func TestHookPermTimeoutBeforeShown(t *testing.T) {
	oldShow, oldMax := permShowDelay, permWaitMax
	permShowDelay, permWaitMax = time.Second, 30*time.Millisecond
	defer func() { permShowDelay, permWaitMax = oldShow, oldMax }()
	_, sess, hook := codexPermServer(t)
	if out := <-hook(permShell); len(out) != 0 {
		t.Fatalf("시간 초과인데 결정을 냄: %s", out)
	}
	if wt := sess.snapshot().Wait; wt == nil || !wt.Manual || !strings.Contains(wt.Text, "터미널에서 직접") {
		t.Fatalf("시간 초과 뒤 살아 있는 터미널 창을 놓침: %+v", wt)
	}
}
