package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func askReset() {
	askRate.Lock()
	askRate.hist, askRate.push = map[string][]time.Time{}, map[string]time.Time{}
	askRate.Unlock()
}

func askPost(t *testing.T, s *Server, actor, sid, body string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/sessions/"+sid+"/ask/answer", strings.NewReader(body))
	r.SetPathValue("id", sid)
	if id, ok := strings.CutPrefix(actor, "device:"); ok {
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, id))
	} else if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	s.askAnswer(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func askOf(s *Session) *SessionAsk { sn := s.snapshot(); return sn.Ask }

// 칸 한도·바꿈·끝난 세션
func TestAskToolLimits(t *testing.T) {
	askReset()
	s, _, to, _, dir := newMsgServer(t)
	s.push = loadPush(dir)
	call := func(args string) (string, bool) { return s.mcpCall(to, "railpunch_ask", json.RawMessage(args)) }
	for _, bad := range []string{
		`{"question":""}`,
		`{"question":"` + strings.Repeat("가", askQMax+1) + `"}`,
		`{"question":"q","options":["하나"]}`,
		`{"question":"q","options":["a","b","c","d","e"]}`,
		`{"question":"q","options":["a","a"]}`,
		`{"question":"q","options":["a","` + strings.Repeat("나", askOptMax+1) + `"]}`,
		`{"question":"q","detail":"` + strings.Repeat("다", askDetailMax+1) + `"}`,
	} {
		if _, isErr := call(bad); !isErr {
			t.Fatalf("받으면 안 됨: %.60s", bad)
		}
	}
	out, isErr := call(`{"question":"배포할까요?\n지금","options":["예","아니오"],"detail":"근거"}`)
	a1 := askOf(to)
	if isErr || a1 == nil || a1.Question != "배포할까요? 지금" || len(a1.Options) != 2 || !strings.Contains(out, a1.ID) || to.snapshot().State != "idle" {
		t.Fatalf("묻기: %s %+v", out, a1)
	}
	// 새로 물으면 앞 것을 바꾼다. 셋째(분당 3번)까지 되고 넷째는 막힌다
	call(`{"question":"둘째"}`)
	if a := askOf(to); a.ID == a1.ID || a.Question != "둘째" {
		t.Fatal("바꾸지 않음")
	}
	call(`{"question":"셋째"}`)
	if _, isErr := call(`{"question":"넷째"}`); !isErr {
		t.Fatal("분당 한도가 안 걸림")
	}
	// 셸 세션은 못 묻는다
	sh := &Session{ID: "S-01", Agent: "shell"}
	if _, isErr := s.mcpCall(sh, "railpunch_ask", json.RawMessage(`{"question":"q"}`)); !isErr {
		t.Fatal("셸 세션이 물음")
	}
	// 끝난 세션에는 싣지 않는다
	to.mu.Lock()
	to.Ended = true
	to.mu.Unlock()
	if askOf(to) != nil {
		t.Fatal("끝난 세션에 질문이 실림")
	}
}

func TestAskAllowQuiet(t *testing.T) {
	askReset()
	now := time.Now()
	if ok, quiet := askAllow("x", now); !ok || quiet {
		t.Fatal("첫 질문은 알림")
	}
	if ok, quiet := askAllow("x", now.Add(30*time.Second)); !ok || !quiet {
		t.Fatal("2분 안 바꿈은 알림 없이")
	}
	if ok, quiet := askAllow("x", now.Add(3*time.Minute)); !ok || quiet {
		t.Fatal("2분 뒤는 다시 알림")
	}
	for i := 0; i < askPerHour; i++ {
		askAllow("y", now.Add(time.Duration(i)*2*time.Minute))
	}
	if ok, _ := askAllow("y", now.Add(59*time.Minute)); ok {
		t.Fatal("시간당 한도가 안 걸림")
	}
}

// 답하기: 바로 넣기, stale, 권한, 창이 떠 있으면 줄에 걸었다가 풀리면 들어감
func TestAskAnswer(t *testing.T) {
	askReset()
	old := humanSettle
	humanSettle = 30 * time.Millisecond
	defer func() { humanSettle = old }()
	s, _, to, ft, dir := newMsgServer(t)
	s.push = loadPush(dir)
	s.rtc = &RTC{devices: []rtcDevice{{ID: "phone1", Kind: "app"}, {ID: "boss", Kind: "mac"}, {ID: "boss2", Kind: "mac", Pending: true}, {ID: "old1", Kind: ""}}}
	termText := func() string { ft.mu.Lock(); defer ft.mu.Unlock(); return ft.buf.String() }
	ask := func(args string) string {
		s.mcpCall(to, "railpunch_ask", json.RawMessage(args))
		return askOf(to).ID
	}
	id := ask(`{"question":"배포할까요?","options":["예","아니오"]}`)

	// 권한: hook·kind 빈 기기·pending kind mac·모르는 쪽은 403
	for _, a := range []string{"hook:R-01", "device:old1", "device:boss2", ""} {
		if c, out := askPost(t, s, a, "R-02", `{"id":"`+id+`","choice":0}`); c != 403 {
			t.Fatalf("%s: %d %v", a, c, out)
		}
	}
	// 틀린 id → 409 stale(지금 질문을 돌려줌)
	if c, out := askPost(t, s, "mac", "R-02", `{"id":"ask-zzz","choice":0}`); c != 409 || out["code"] != "stale" || out["ask"] == nil {
		t.Fatalf("stale: %d %v", c, out)
	}
	// 범위 밖 번호·빈 답 → 400
	for _, b := range []string{`{"id":"` + id + `","choice":2}`, `{"id":"` + id + `"}`} {
		if c, _ := askPost(t, s, "mac", "R-02", b); c != 400 {
			t.Fatalf("나쁜 답: %s %d", b, c)
		}
	}
	// 짝 휴대폰이 고름 + 덧붙임 → 바로 들어감, 질문은 닫힘
	c, out := askPost(t, s, "device:phone1", "R-02", `{"id":"`+id+`","choice":1,"text":"내일 하자"}`)
	if c != 200 || out["delivered"] != true || askOf(to) != nil {
		t.Fatalf("휴대폰 답: %d %v", c, out)
	}
	if tt := termText(); !strings.Contains(tt, "[사람 → 답] "+id) || !strings.Contains(tt, "고름: 2. 아니오") || !strings.Contains(tt, "덧붙임: 내일 하자") {
		t.Fatalf("넣은 글: %q", tt)
	}
	// 답한 뒤 다시 → 404 no-ask
	if c, out := askPost(t, s, "mac", "R-02", `{"id":"`+id+`","choice":0}`); c != 404 || out["code"] != "no-ask" {
		t.Fatalf("no-ask: %d %v", c, out)
	}

	// 주인 Mac(일꾼에서 kind mac, 확인됨)이 프록시로 답함. 권한 창이 떠 있으면 줄에 걸림
	ft.mu.Lock()
	ft.buf.Reset()
	ft.mu.Unlock()
	askReset()
	id = ask(`{"question":"어느 쪽?"}`)
	to.mu.Lock()
	to.State, to.Wait, to.StateAt = "waiting", &Wait{Kind: "permission"}, time.Now()
	to.mu.Unlock()
	c, out = askPost(t, s, "device:boss", "R-02", `{"id":"`+id+`","text":"왼쪽"}`)
	if c != 200 || out["delivered"] != false || out["hold"] != "waiting" || termText() != "" {
		t.Fatalf("창 떠 있을 때: %d %v %q", c, out, termText())
	}
	// QA 3절: 권한 창과 질문 카드가 함께 떴을 때 — 답은 「줄에 섬」(사람 Pending)에 보이고 질문 카드는 내려간다
	held := func() (n int, text string) {
		for _, p := range to.snapshot().Pending {
			if p.Human {
				n, text = n+1, p.Text
			}
		}
		return
	}
	if n, txt := held(); n != 1 || !strings.Contains(txt, "왼쪽") || to.snapshot().Ask != nil {
		t.Fatalf("줄에 섬: n=%d %q, ask=%v", n, txt, to.snapshot().Ask)
	}
	s.flushPending(time.Now()) // 창이 아직 떠 있으면 넣지 않는다
	if n, _ := held(); n != 1 || termText() != "" {
		t.Fatalf("창 떠 있는데 넣음: n=%d %q", n, termText())
	}
	to.mu.Lock()
	to.State, to.Wait, to.StateAt = "idle", nil, time.Now()
	to.mu.Unlock()
	time.Sleep(60 * time.Millisecond)
	s.flushPending(time.Now())
	if !strings.Contains(termText(), "덧붙임: 왼쪽") {
		t.Fatalf("창이 풀린 뒤 안 들어감: %q", termText())
	}
	if n, _ := held(); n != 0 {
		t.Fatalf("들어간 뒤에도 줄에 남음: %d", n)
	}

	// 닫기 → 「답 없이 닫음」
	askReset()
	id = ask(`{"question":"닫을 것"}`)
	if c, _ := askPost(t, s, "mac", "R-02", `{"id":"`+id+`","dismiss":true}`); c != 200 || !strings.Contains(termText(), "답 없이 닫았습니다") {
		t.Fatalf("닫기: %d", c)
	}
	// 끝난 세션 → 404 ended
	to.mu.Lock()
	to.Ended = true
	to.mu.Unlock()
	if c, out := askPost(t, s, "mac", "R-02", `{"id":"x","choice":0}`); c != 404 || out["code"] != "ended" {
		t.Fatalf("ended: %d %v", c, out)
	}
}

// 알림 판 F1: 질문·선택지·askId는 감싼 안쪽에만, category는 열쇠·선택지 수로
func TestAskPushF1(t *testing.T) {
	m := pushMsg{Title: "R-02 · 확인이 필요합니다", Body: askPushBody(strings.Repeat("가", 150), []string{"예", "아니오"}), Tag: "ask-R-02", Ticket: "R-02", Kind: "ask", AskID: "ask-abc123", Opts: 2}
	if !strings.HasSuffix(strings.Split(m.Body, "\n")[0], "…") || !strings.HasSuffix(m.Body, "\n1 예 · 2 아니오") {
		t.Fatalf("본문: %q", m.Body)
	}
	key := &pushKey{K: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", ID: 1}
	for _, c := range []struct {
		k    *pushKey
		opts int
		cat  string
	}{{key, 2, "QASK2"}, {key, 4, "QASK4"}, {key, 0, "QASK"}, {nil, 3, "QASK"}} {
		m.Opts = c.opts
		raw := apnsPayload(m, "ko", c.k)
		var p struct {
			Aps map[string]any `json:"aps"`
		}
		_ = json.Unmarshal(raw, &p)
		if p.Aps["category"] != c.cat || p.Aps["thread-id"] != "R-02" {
			t.Fatalf("%v %d: %v", c.k != nil, c.opts, p.Aps)
		}
		for _, leak := range []string{"ask-abc123", "아니오", "가가가"} {
			if strings.Contains(string(raw), leak) {
				t.Fatalf("바깥 평문에 %q", leak)
			}
		}
		if wp := webPushBody(m, "ko", c.k); strings.Contains(string(wp), "ask-abc123") || strings.Contains(string(wp), "아니오") {
			t.Fatal("웹 푸시 바깥에 질문")
		}
	}
}

// 보조 표시: 물음표로 끝난 턴 + 3분 쉼 + 열린 질문 없음
func TestAskGuess(t *testing.T) {
	for msg, want := range map[string]bool{"배포할까요?": true, "괜찮을까요？**": true, "끝냈습니다.": false, "물을까요?」": true, "": false} {
		if endsWithQuestion(msg) != want {
			t.Fatalf("%q", msg)
		}
	}
	s := &Session{ID: "a", State: "idle", askQ: true, StateAt: time.Now().Add(-4 * time.Minute)}
	if !s.snapshot().AskGuess {
		t.Fatal("표시가 안 됨")
	}
	s.StateAt = time.Now().Add(-time.Minute)
	if s.snapshot().AskGuess {
		t.Fatal("3분 전에 표시")
	}
	s.StateAt, s.Ask = time.Now().Add(-4*time.Minute), &SessionAsk{ID: "ask-1"}
	if s.snapshot().AskGuess {
		t.Fatal("열린 질문이 있는데 표시")
	}
}

// 서버를 다시 켜도 열린 질문이 돌아온다(sessions.json → resumeSession)
func TestAskSurvivesRestart(t *testing.T) {
	askReset()
	s, _, to, _, dir := newMsgServer(t)
	s.push = loadPush(dir)
	s.mcpCall(to, "railpunch_ask", json.RawMessage(`{"question":"남을까요?","options":["예","아니오"]}`))
	want := askOf(to)
	var rec *sessRec
	for _, r := range s.records() {
		if r.ID == "R-02" {
			r := r
			rec = &r
		}
	}
	b, _ := json.Marshal(rec)
	var back sessRec
	if rec == nil || json.Unmarshal(b, &back) != nil {
		t.Fatal("기록 없음")
	}
	rs := resumeSession(back)
	rs.Exited = false // 시험에는 holder 소켓이 없어 끝난 것으로 되살아난다. 실제로는 holder에 다시 붙으면 풀린다
	got := rs.snapshot().Ask
	if got == nil || got.ID != want.ID || got.Question != want.Question || len(got.Options) != 2 {
		t.Fatalf("되살리기: %+v", got)
	}
}
