package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Mac 화면 [Touch ID로 허용](12/11): 단추는 Touch ID 창 요청만 남기고, 허용은 메뉴바 SE 서명뿐인지 본다.

// touchReady: Mac 키를 효력 있게(10분 기다림 길) 하고 메뉴바가 온 것으로 둔다 → paths.mac ok.
func touchReady(t *testing.T, s *Server) {
	t.Helper()
	setEnrolled(t, false)
	_, pub := newMacKey(t)
	if c, _ := postJSON(t, s.macKeyPost, macReq("POST", "/api/decide/mackey", `{"pub":"`+pub+`"}`)); c != 200 {
		t.Fatal("키 신청")
	}
	st := s.decideSt()
	st.mu.Lock()
	st.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	st.barAt = st.now()
	st.mu.Unlock()
	if p := s.decidePaths(); p.Mac != "ok" {
		t.Fatalf("준비: %+v", p)
	}
}

func touchPost(t *testing.T, s *Server, r *http.Request, id string) (int, map[string]any) {
	t.Helper()
	return postJSON(t, s.decideTouchPost, r, "id", id)
}

func waitTouch(t *testing.T, sess *Session, ok func(*DecideTouch) bool) *DecideTouch {
	t.Helper()
	for i := 0; i < 200; i++ {
		if w := sess.snapshot().Wait; w != nil && ok(w.Touch) {
			return w.Touch
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("Wait.touch가 바라는 상태가 아님: %+v", sess.snapshot().Wait)
	return nil
}

// 이 Mac 화면만. 휴대폰(device:)·위성 경유(access:)·알 수 없는 쪽은 403, hook 토큰은 auth에서 401.
func TestDecideTouchMacOnly(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	touchReady(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp := hookPost(s, sess, ctx, rmHook)
	d := waitDecision(t, sess)
	if c, out := touchPost(t, s, devReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID); c != 403 || out["code"] != "touch-mac-only" {
		t.Fatalf("휴대폰: %d %v", c, out)
	}
	if c, _ := touchPost(t, s, secReq("POST", "/api/decide/"+d.ID+"/touch", "", "access:x", nil), d.ID); c != 403 {
		t.Fatalf("경유: %d", c)
	}
	if c, _ := touchPost(t, s, httptest.NewRequest("POST", "/api/decide/"+d.ID+"/touch", nil), d.ID); c != 403 {
		t.Fatalf("알 수 없음: %d", c)
	}
	s.token = strings.Repeat("a", 48)
	mux := http.NewServeMux()
	s.decideRoutes(mux)
	for _, p := range []string{"/api/decide/" + d.ID + "/touch", "/api/decide/" + d.ID + "/touch/end"} {
		r := httptest.NewRequest("POST", p, strings.NewReader(`{"seq":1,"why":"cancel"}`))
		r.Header.Set("Authorization", "Bearer "+sess.hookToken)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatalf("hook 토큰 %s: %d", p, w.Code)
		}
	}
	if w := sess.snapshot().Wait; w.Touch != nil {
		t.Fatalf("거절된 요청이 상태를 남김: %+v", w.Touch)
	}
	cancel()
	<-resp
}

// 단추 요청 → 메뉴바 긴 대기가 바로 깨어남 → 결정은 그대로 대기(허용 아님) → 서명으로만 허용 → 요청도 함께 사라짐.
func TestDecideTouchFlow(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	k, pub := newMacKey(t)
	setEnrolled(t, false)
	if c, _ := postJSON(t, s.macKeyPost, macReq("POST", "/api/decide/mackey", `{"pub":"`+pub+`"}`)); c != 200 {
		t.Fatal("키 신청")
	}
	st := s.decideSt()
	st.mu.Lock()
	st.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	st.barAt = st.now()
	st.mu.Unlock()
	resp := hookPost(s, sess, context.Background(), rmHook)
	d := waitDecision(t, sess)

	// 메뉴바 긴 대기를 먼저 걸어 둔다
	type got struct {
		at    time.Time
		items []struct {
			ID  string `json:"id"`
			Seq int64  `json:"seq"`
		}
	}
	waitc := make(chan got, 1)
	go func() {
		w := httptest.NewRecorder()
		s.decideTouchWait(w, macReq("GET", "/api/decide/touch/wait?after=0", ""))
		var out struct {
			Items []struct {
				ID  string `json:"id"`
				Seq int64  `json:"seq"`
			} `json:"items"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		waitc <- got{time.Now(), out.Items}
	}()
	time.Sleep(30 * time.Millisecond)
	start := time.Now()
	c, out := touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID)
	if c != 200 || out["ok"] != true {
		t.Fatalf("요청: %d %v", c, out)
	}
	g := <-waitc
	if len(g.items) != 1 || g.items[0].ID != d.ID || g.items[0].Seq < 1 || g.at.Sub(start) > time.Second {
		t.Fatalf("긴 대기가 1초 안에 그 결정을 받아야 함: %+v (%v)", g.items, g.at.Sub(start))
	}
	tw := waitTouch(t, sess, func(x *DecideTouch) bool { return x != nil && x.Why == "" })
	// 같은 결정에 열린 요청은 하나만
	if c, out := touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID); c != 200 || out["again"] != true {
		t.Fatalf("두 번째 누름은 같은 요청: %d %v", c, out)
	}
	st.mu.Lock()
	n := st.touchSeq
	st.mu.Unlock()
	if n != tw.Seq {
		t.Fatalf("요청이 둘 생김: seq %d, 화면 %d", n, tw.Seq)
	}
	// 단추 요청만으로는 허용되지 않는다
	select {
	case w := <-resp:
		t.Fatalf("요청만으로 결정이 끝남: %s", w.Body.String())
	case <-time.After(50 * time.Millisecond):
	}
	// 2초 pending에도 같은 요청이 실린다(긴 대기를 못 쓰는 대체 길)
	pw := httptest.NewRecorder()
	s.decidePending(pw, macReq("GET", "/api/decide/pending", ""))
	var list []map[string]any
	_ = json.Unmarshal(pw.Body.Bytes(), &list)
	if len(list) != 1 || list[0]["touch"] != float64(tw.Seq) {
		t.Fatalf("pending touch 칸: %s", pw.Body.String())
	}
	// 서명 길(메뉴바)로 허용
	nonce := list[0]["nonce"].(string)
	sig := macSign(t, k, d.ID, nonce, hex.EncodeToString(d.hash[:]))
	if c, _ := postJSON(t, s.decideMac, macReq("POST", "/api/decide/"+d.ID+"/mac", `{"nonce":"`+nonce+`","sig":"`+sig+`"}`), "id", d.ID); c != 200 {
		t.Fatalf("서명 허용: %d", c)
	}
	if w := <-resp; w.Code != 200 || w.Body.Len() != 0 {
		t.Fatalf("허용은 빈 200: %d %s", w.Code, w.Body.String())
	}
	if c, _ := touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID); c != 404 {
		t.Fatalf("끝난 결정에 요청: %d", c)
	}
	st.mu.Lock()
	left := st.touchOpenLocked(0)
	st.mu.Unlock()
	if len(left) != 0 {
		t.Fatalf("결정이 끝났는데 요청이 남음: %v", left)
	}
}

// 취소·실패 보고 → 다시 누를 수 있음, 옛 요청 보고는 버림, 시간 초과도 다시 누를 수 있음.
func TestDecideTouchEndAndExpire(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	touchReady(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp := hookPost(s, sess, ctx, rmHook)
	d := waitDecision(t, sess)
	end := func(seq int64, why string) (int, map[string]any) {
		b, _ := json.Marshal(map[string]any{"seq": seq, "why": why})
		return postJSON(t, s.decideTouchEnd, macReq("POST", "/api/decide/"+d.ID+"/touch/end", string(b)), "id", d.ID)
	}
	touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID)
	t1 := waitTouch(t, sess, func(x *DecideTouch) bool { return x != nil && x.Why == "" })
	if c, _ := end(t1.Seq, "allow"); c != 400 {
		t.Fatalf("허용은 이 경로로 알릴 수 없음: %d", c)
	}
	if c, _ := postJSON(t, s.decideTouchEnd, devReq("POST", "/x", `{"seq":1,"why":"cancel"}`), "id", d.ID); c != 403 {
		t.Fatalf("휴대폰이 닫기: %d", c)
	}
	if c, _ := end(t1.Seq, "cancel"); c != 200 {
		t.Fatal("취소 보고")
	}
	waitTouch(t, sess, func(x *DecideTouch) bool { return x != nil && x.Why == "cancel" })
	// 다시 누름: 새 요청
	touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID)
	t2 := waitTouch(t, sess, func(x *DecideTouch) bool { return x != nil && x.Why == "" })
	if t2.Seq <= t1.Seq {
		t.Fatalf("새 요청 번호: %d → %d", t1.Seq, t2.Seq)
	}
	if _, out := end(t1.Seq, "fail"); out["stale"] != true {
		t.Fatalf("옛 요청 보고는 버림: %v", out)
	}
	if w := sess.snapshot().Wait; w.Touch.Why != "" {
		t.Fatal("옛 보고가 새 요청을 닫음")
	}
	// 메뉴바가 가져가지 않으면 10초 뒤 시간 초과
	st := s.decideSt()
	st.mu.Lock()
	base := st.now()
	st.now = func() time.Time { return base.Add(decideTouchPick + time.Second) }
	st.mu.Unlock()
	s.decideTouchExpire(d)
	waitTouch(t, sess, func(x *DecideTouch) bool { return x != nil && x.Why == "timeout" })
	// 가져간 요청은 90초까지 기다린다
	touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID)
	waitTouch(t, sess, func(x *DecideTouch) bool { return x != nil && x.Why == "" })
	st.mu.Lock()
	st.touchOpenLocked(0) // 가져감
	base = st.now()
	st.now = func() time.Time { return base.Add(decideTouchPick + time.Second) }
	st.mu.Unlock()
	s.decideTouchExpire(d)
	if w := sess.snapshot().Wait; w.Touch.Why != "" {
		t.Fatal("가져간 요청이 10초에 닫힘")
	}
	st.mu.Lock()
	st.now = func() time.Time { return base.Add(decideTouchTTL + time.Second) }
	st.mu.Unlock()
	s.decideTouchExpire(d)
	waitTouch(t, sess, func(x *DecideTouch) bool { return x != nil && x.Why == "timeout" })
	cancel()
	<-resp
}

// 허용 길이 없으면(paths.mac != ok) 요청을 받지 않는다. 너무 긴 명령도.
func TestDecideTouchNoPath(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp := hookPost(s, sess, ctx, rmHook)
	d := waitDecision(t, sess)
	if c, out := touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID); c != 409 || out["code"] != "touch-no-path" || out["mac"] != "nobar" {
		t.Fatalf("메뉴바 없음: %d %v", c, out)
	}
	barPoll(s)
	if c, out := touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID); c != 409 || out["mac"] != "none" {
		t.Fatalf("키 없음: %d %v", c, out)
	}
	if c, _ := touchPost(t, s, macReq("POST", "/api/decide/nope/touch", ""), "nope"); c != 404 {
		t.Fatalf("없는 결정: %d", c)
	}
	cancel()
	<-resp

	long := `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"rm -rf build && echo ` + strings.Repeat("x", decideMaxCmd) + `"},"tool_use_id":"tu9"}`
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	resp2 := hookPost(s, sess, ctx2, long)
	d2 := waitDecision(t, sess)
	if c, out := touchPost(t, s, macReq("POST", "/api/decide/"+d2.ID+"/touch", ""), d2.ID); c != 409 || out["code"] != "too-long" {
		t.Fatalf("너무 긴 명령: %d %v", c, out)
	}
	cancel2()
	<-resp2
}

// 긴 대기는 이 Mac만, 요청이 없으면 기다리다 빈 목록(시험은 ctx로 끊음).
func TestDecideTouchWaitMacOnly(t *testing.T) {
	s, _, _ := newDecideServer(t)
	w := httptest.NewRecorder()
	s.decideTouchWait(w, devReq("GET", "/api/decide/touch/wait", ""))
	if w.Code != 403 {
		t.Fatalf("휴대폰: %d", w.Code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	r := macReq("GET", "/api/decide/touch/wait", "").WithContext(context.WithValue(ctx, actorKey{}, "mac"))
	done := make(chan struct{})
	go func() { s.decideTouchWait(httptest.NewRecorder(), r); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ctx가 끝나도 긴 대기가 안 끝남")
	}
	if p := s.decidePaths(); p.Mac == "nobar" {
		t.Fatal("긴 대기도 메뉴바가 살아 있다는 표시")
	}
}

// 서버를 다시 켠 뒤 첫 요청을 메뉴바가 받는다(12/11 검토): 요청 번호가 메모리에서 0부터 다시 세어지면
// 메뉴바가 들고 있는 after(앞 서버의 마지막 번호)에 걸려 긴 대기·pending 모두 그 요청을 「이미 본 것」으로 여겼다.
func TestDecideTouchSeqAfterRestart(t *testing.T) {
	ask := func(s *Server, sess *Session) (int64, func()) {
		t.Helper()
		touchReady(t, s)
		ctx, cancel := context.WithCancel(context.Background())
		resp := hookPost(s, sess, ctx, rmHook)
		d := waitDecision(t, sess)
		if c, out := touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID); c != 200 {
			t.Fatalf("요청: %d %v", c, out)
		}
		tw := waitTouch(t, sess, func(x *DecideTouch) bool { return x != nil && x.Why == "" })
		return tw.Seq, func() { cancel(); <-resp }
	}
	// 앞 서버: 메뉴바가 이 번호까지 봤다
	s1, sess1, _ := newDecideServer(t)
	seen, stop1 := ask(s1, sess1)
	stop1()
	// 다시 켠 서버(새 decideState, 메모리 번호 없음)
	s2, sess2, _ := newDecideServer(t)
	seq, stop2 := ask(s2, sess2)
	defer stop2()
	if seq <= seen {
		t.Fatalf("재시작 뒤 첫 요청 번호 %d가 앞 서버 번호 %d보다 크지 않음 — 메뉴바가 무시함", seq, seen)
	}
	w := httptest.NewRecorder()
	s2.decideTouchWait(w, macReq("GET", "/api/decide/touch/wait?after="+strconv.FormatInt(seen, 10), ""))
	var out struct {
		Items []struct {
			Seq int64 `json:"seq"`
		} `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Items) != 1 || out.Items[0].Seq != seq {
		t.Fatalf("긴 대기(after=앞 번호)가 새 요청을 받아야 함: %s", w.Body.String())
	}
	// 시계가 멈춰 있어도(같은 µs) 번호는 늘 늘어난다
	st := s2.decideSt()
	st.mu.Lock()
	fixed := st.now()
	st.now = func() time.Time { return fixed }
	a, b := st.nextTouchSeqLocked(), st.nextTouchSeqLocked()
	st.mu.Unlock()
	if b <= a || a <= seq {
		t.Fatalf("번호가 늘어나지 않음: %d %d %d", seq, a, b)
	}
}

// 화면 쓰기(sess.mu)는 상태 결정(st.mu) 뒤에 잠금 밖에서 일어나 순서가 뒤바뀔 수 있다: 늦게 온 옛 「기다림」 쓰기는 버린다.
func TestDecideTouchStaleWrite(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	touchReady(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp := hookPost(s, sess, ctx, rmHook)
	d := waitDecision(t, sess)
	st := s.decideSt()
	// 직접 뒤바꾼 순서: 판 2(취소)가 먼저, 판 1(열림)이 나중에 와도 취소가 남는다
	s.decideSetTouch(d, &DecideTouch{Seq: 7, Why: "cancel"}, 1<<40+2)
	s.decideSetTouch(d, &DecideTouch{Seq: 7}, 1<<40+1)
	if w := sess.snapshot().Wait; w.Touch == nil || w.Touch.Why != "cancel" {
		t.Fatalf("옛 쓰기가 덮음: %+v", w.Touch)
	}
	st.mu.Lock()
	st.touchVer = 1<<40 + 2
	st.mu.Unlock()
	// 요청·취소를 동시에 퍼부은 뒤 화면 상태는 서버 상태와 같아야 한다(-race로 돌린다)
	end := func(seq int64) {
		b, _ := json.Marshal(map[string]any{"seq": seq, "why": "cancel"})
		postJSON(t, s.decideTouchEnd, macReq("POST", "/api/decide/"+d.ID+"/touch/end", string(b)), "id", d.ID)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, out := touchPost(t, s, macReq("POST", "/api/decide/"+d.ID+"/touch", ""), d.ID)
				if tt, ok := out["touch"].(map[string]any); ok {
					end(int64(tt["seq"].(float64)))
				}
			}
		}()
	}
	wg.Wait()
	st.mu.Lock()
	want := d.touch.show()
	st.mu.Unlock()
	if got := sess.snapshot().Wait.Touch; got == nil || *got != *want {
		t.Fatalf("화면 %+v ≠ 서버 %+v", got, want)
	}
	cancel()
	<-resp
}
