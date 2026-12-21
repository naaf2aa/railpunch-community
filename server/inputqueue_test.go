package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 1.2.0: 권한·질문 창(waiting)이 뜬 세션에 사람 입력(/input)이 오면 키를 넣지 않고 줄에 둔다.
// 창이 풀리고 humanSettle만큼 그대로면 순서대로 넣는다. 끝난 세션의 줄은 버리고 출력에 남긴다.
func TestInputQueueWhileWaiting(t *testing.T) {
	old := humanSettle
	humanSettle = 50 * time.Millisecond
	defer func() { humanSettle = old }()
	s, _, to, ft, _ := newMsgServer(t)
	termText := func() string { ft.mu.Lock(); defer ft.mu.Unlock(); return ft.buf.String() }
	post := func(body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", "/api/sessions/R-02/input", strings.NewReader(body))
		r.SetPathValue("id", "R-02")
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		rec := httptest.NewRecorder()
		s.input(rec, r)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	setState := func(st string, w *Wait) {
		to.mu.Lock()
		to.State, to.Wait, to.StateAt = st, w, time.Now()
		to.mu.Unlock()
	}
	humans := func() []PendingMsg {
		to.mu.Lock()
		defer to.mu.Unlock()
		var out []PendingMsg
		for _, m := range to.Pending {
			if m.Human {
				out = append(out, m)
			}
		}
		return out
	}

	// 쉬는 세션: 바로 넣는다(지금과 같음)
	if c, v := post(`{"text":"바로"}`); c != 200 || v["ok"] != true || !strings.Contains(termText(), "바로") {
		t.Fatalf("쉬는 세션: %d %v", c, v)
	}
	ft.mu.Lock()
	ft.buf.Reset()
	ft.mu.Unlock()

	// 권한 창: 202 queued, 터미널에는 아무것도(Enter도) 안 들어감
	setState("waiting", &Wait{Kind: "permission"})
	c, v := post(`{"text":"첫째 일"}`)
	if c != 202 || v["queued"] != true || v["id"] == "" {
		t.Fatalf("권한 창: %d %v", c, v)
	}
	if termText() != "" {
		t.Fatalf("권한 창에 키가 들어감: %q", termText())
	}
	// 줄은 세션 목록 pending에 human으로 보인다
	if b, _ := json.Marshal(to.snapshot()); !strings.Contains(string(b), `"human":true`) {
		t.Fatal("줄이 목록에 안 보임")
	}
	// railpunch_send 자동 대기 메시지가 사이에 오고, 사람 입력이 하나 더 온다(먼저 온 것 먼저)
	to.mu.Lock()
	to.Pending = append(to.Pending, PendingMsg{ID: "m1", From: "R-01", Text: "세션 메시지", At: time.Now(), Auto: true, Reason: "waiting"})
	to.mu.Unlock()
	if c, _ := post(`{"text":"둘째 일"}`); c != 202 {
		t.Fatalf("둘째: %d", c)
	}
	// 풀리기 전에는 넣지 않는다
	s.flushPending(time.Now())
	if termText() != "" {
		t.Fatal("창이 떠 있는데 넣음")
	}
	// 창이 풀렸다가 humanSettle 안에 다음 창이 다시 뜨면(연달아 묻기) 넣지 않는다
	setState("idle", nil)
	s.flushPending(time.Now())
	if termText() != "" {
		t.Fatal("풀린 직후 바로 넣음(연달아 묻는 창에 Enter가 들어갈 수 있음)")
	}
	setState("waiting", &Wait{Kind: "permission"})
	time.Sleep(80 * time.Millisecond)
	s.flushPending(time.Now())
	if termText() != "" {
		t.Fatal("다시 뜬 창에 넣음")
	}
	// 정말 풀리고 그대로면 첫째 일만 넣는다(표식 없이 사람 글 그대로)
	setState("idle", nil)
	time.Sleep(80 * time.Millisecond)
	s.flushPending(time.Now())
	if got := termText(); !strings.Contains(got, "첫째 일") || strings.Contains(got, "둘째 일") || strings.Contains(got, "세션 메시지") || strings.Contains(got, "→") {
		t.Fatalf("첫 차례: %q", got)
	}
	if len(humans()) != 1 {
		t.Fatalf("남은 사람 줄 %d", len(humans()))
	}
	// 세션이 받아 일하는 중이 되면 다음 차례(세션 메시지 → 둘째 일 순서). 세션 메시지는 일하는 중에는 기다린다(기존 규칙)
	setState("working", nil)
	time.Sleep(80 * time.Millisecond)
	s.flushPending(time.Now())
	if strings.Contains(termText(), "세션 메시지") || strings.Contains(termText(), "둘째 일") {
		t.Fatal("순서를 건너뜀")
	}
	to.mu.Lock()
	to.humanAt = time.Now().Add(-time.Hour) // 세션 메시지(자동 전달)는 최근 사람 입력 뒤 잠깐 기다리는 기존 규칙(typingQuiet)
	to.mu.Unlock()
	setState("idle", nil)
	time.Sleep(80 * time.Millisecond)
	s.flushPending(time.Now())
	setState("working", nil)
	time.Sleep(80 * time.Millisecond)
	s.flushPending(time.Now())
	got := termText()
	if i, j := strings.Index(got, "세션 메시지"), strings.Index(got, "둘째 일"); i < 0 || j < 0 || i > j {
		t.Fatalf("순서: %q", got)
	}
	if len(humans()) != 0 {
		t.Fatal("줄이 남음")
	}
}

func TestInputQueueClearLimitAndExit(t *testing.T) {
	s, _, to, ft, _ := newMsgServer(t)
	to.mu.Lock()
	to.State, to.Wait, to.StateAt = "waiting", &Wait{Kind: "question"}, time.Now()
	to.mu.Unlock()
	post := func(path, body string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.SetPathValue("id", "R-02")
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		rec := httptest.NewRecorder()
		if strings.HasSuffix(path, "/input") {
			s.input(rec, r)
		} else {
			s.deliver(rec, r)
		}
		return rec.Code
	}
	// 상한: 한 세션 줄 10개(세션 메시지와 함께 셈)
	for i := 0; i < 10; i++ {
		if c := post("/api/sessions/R-02/input", `{"text":"일"}`); c != 202 {
			t.Fatalf("%d번째: %d", i, c)
		}
	}
	if c := post("/api/sessions/R-02/input", `{"text":"넘침"}`); c != 429 {
		t.Fatalf("상한: %d", c)
	}
	// 사람이 지울 수 있다(send:false). 보내기(send:true)는 받지 않는다
	id := to.snapshot().Pending[0].ID
	if c := post("/api/sessions/R-02/deliver", `{"id":"`+id+`","send":true}`); c != 400 {
		t.Fatalf("사람 줄 보내기: %d", c)
	}
	if c := post("/api/sessions/R-02/deliver", `{"id":"`+id+`","send":false}`); c != 200 || len(to.snapshot().Pending) != 9 {
		t.Fatalf("지우기: %d %d", c, len(to.snapshot().Pending))
	}
	// 세션이 끝나면 줄을 버리고 출력 끝에 남긴다. 터미널에는 아무것도 안 들어감
	to.mu.Lock()
	to.Exited = true
	to.mu.Unlock()
	s.flushPending(time.Now())
	data, _, _ := to.readFrom(0)
	if len(to.snapshot().Pending) != 0 || !strings.Contains(string(data), "입력 9개를 보내지 않고 버렸습니다") {
		t.Fatalf("끝난 세션 줄: %d %q", len(to.snapshot().Pending), data)
	}
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if ft.buf.Len() != 0 {
		t.Fatalf("터미널에 들어감: %q", ft.buf.String())
	}
}
