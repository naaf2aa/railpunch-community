package main

// 묶음 결정(easy_decide.go items, 설계 문서):
// 물을 때 항목 검사(남의 티켓·겹침·Queued·Failed·중대 결정 대기면 질문 전체를 만들지 않음), 닫힌 세션은 넣을 수 있고 closed로 보임,
// 답할 때 다시 검사(중대 결정 대기는 blocked gate), 부분 허용 결과가 응답 JSON·비서 답 글·저장 기록에서 같음, 휴대폰 답에도 본인 확인.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// easyBatchSetup: 비서와 맡긴 일 n개(티켓 순서대로).
func easyBatchSetup(t *testing.T, n int) (*Server, *Session, []string) {
	t.Helper()
	s, a := easyStarted(t)
	for i := 0; i < n; i++ {
		if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(fmt.Sprintf(`{"prompt":"일 %d","agent":"claude"}`, i))); bad {
			t.Fatalf("맡기기 %d: %s", i, out)
		}
	}
	var ts []string
	s.easy.mu.Lock()
	for _, c := range s.easy.st.Cards {
		ts = append(ts, c.Ticket)
	}
	s.easy.mu.Unlock()
	if len(ts) != n {
		t.Fatalf("카드 %d개", len(ts))
	}
	return s, a, ts
}

func batchArgs(ts ...string) string {
	items := make([]string, len(ts))
	for i, t := range ts {
		items[i] = `{"ticket":"` + t + `","files":["` + t + `.go"]}`
	}
	return `{"question":"끝난 일의 PR을 올릴까요?","actions":[{"id":"push","label":"올리기"},{"id":"later","label":"나중에"}],"items":[` + strings.Join(items, ",") + `]}`
}

func batchAnswer(s *Server, a *Session, r *http.Request) *httptest.ResponseRecorder {
	r.SetPathValue("id", a.ID)
	w := httptest.NewRecorder()
	s.askAnswer(w, r)
	return w
}

func TestEasyBatchAskChecks(t *testing.T) {
	s, a, ts := easyBatchSetup(t, 4)
	call := func(args string) (string, bool) { return s.mcpCall(a, "railpunch_decide", json.RawMessage(args)) }
	noAsk := func(what string) {
		t.Helper()
		if a.snapshot().Ask != nil {
			t.Fatalf("%s: 질문이 생김", what)
		}
		s.easy.mu.Lock()
		n := len(s.easy.st.Asks)
		s.easy.mu.Unlock()
		if n != 0 {
			t.Fatalf("%s: 결정 기록이 생김", what)
		}
	}
	// 꼴: 하나뿐·9개·ticket이나 files와 같이·빈 ticket
	one := `{"question":"q","actions":[{"id":"a","label":"b"}],"items":[{"ticket":"` + ts[0] + `"}]}`
	nine := make([]string, 9)
	for i := range nine {
		nine[i] = fmt.Sprintf("X-%02d", i)
	}
	withTicket := strings.Replace(batchArgs(ts[0], ts[1]), `"items"`, `"ticket":"`+ts[0]+`","items"`, 1)
	withFiles := strings.Replace(batchArgs(ts[0], ts[1]), `"items"`, `"files":["a"],"items"`, 1)
	for _, bad := range []string{one, batchArgs(nine...), withTicket, withFiles, batchArgs(ts[0], "")} {
		if out, isErr := call(bad); !isErr {
			t.Fatalf("받으면 안 됨 %s: %s", bad, out)
		}
	}
	noAsk("꼴")
	// items:[]는 빈 묶음 오류(ticket과 같이 와도 같은 오류, 검토 ②)
	for _, empty := range []string{
		`{"question":"q","actions":[{"id":"a","label":"b"}],"items":[]}`,
		`{"question":"q","actions":[{"id":"a","label":"b"}],"ticket":"` + ts[0] + `","items":[]}`,
	} {
		if out, isErr := call(empty); !isErr || !strings.Contains(out, "items가 비었습니다") {
			t.Fatalf("빈 items %s: %v %s", empty, isErr, out)
		}
	}
	noAsk("빈 items")
	// 겹침
	if out, bad := call(batchArgs(ts[0], ts[1], ts[0])); !bad || !strings.Contains(out, "두 번") {
		t.Fatalf("겹침: %s", out)
	}
	noAsk("겹침")
	// 남의 티켓: 카드가 아닌 세션(비서 자신)·없는 번호
	for _, other := range []string{a.ID, "Z-99"} {
		if out, bad := call(batchArgs(ts[0], other, ts[1])); !bad || !strings.Contains(out, "만들지 않았습니다") {
			t.Fatalf("남의 티켓 %s: %s", other, out)
		}
	}
	// 카드는 있지만 결과가 다른 세션에게 가게 된 세션
	c2 := s.get(ts[2])
	c2.mu.Lock()
	c2.ReplyTo = "R-77"
	c2.mu.Unlock()
	if out, bad := call(batchArgs(ts[0], ts[2])); !bad || !strings.Contains(out, ts[2]) {
		t.Fatalf("소속 다름: %s", out)
	}
	c2.mu.Lock()
	c2.ReplyTo = a.ID
	c2.mu.Unlock()
	noAsk("남의 티켓")
	// Queued·Failed 카드
	for _, set := range []func(c *easyCard){func(c *easyCard) { c.Queued = true }, func(c *easyCard) { c.Failed = "x" }} {
		s.easy.mu.Lock()
		set(s.easy.cardLocked(ts[3]))
		s.easy.mu.Unlock()
		if out, bad := call(batchArgs(ts[0], ts[1], ts[3])); !bad || !strings.Contains(out, ts[3]) {
			t.Fatalf("Queued·Failed: %s", out)
		}
		s.easy.mu.Lock()
		c := s.easy.cardLocked(ts[3])
		c.Queued, c.Failed = false, ""
		s.easy.mu.Unlock()
	}
	noAsk("Queued·Failed")
	// 중대 결정 대기 세션은 묻는 때 거부
	s.get(ts[1]).decideHold.Store(&decision{})
	if out, bad := call(batchArgs(ts[0], ts[1])); !bad || !strings.Contains(out, "중대 결정") {
		t.Fatalf("중대 결정 대기: %s", out)
	}
	s.get(ts[1]).decideHold.Store(nil)
	noAsk("중대 결정 대기")
	// 작업 세션은 묶음도 못 묻는다(maxDepth: 비서만)
	if _, bad := s.mcpCall(s.get(ts[0]), "railpunch_decide", json.RawMessage(batchArgs(ts[1], ts[2]))); !bad {
		t.Fatal("작업 세션이 묶음 결정을 씀")
	}
	// 닫힌 세션도 넣을 수 있고, 보일 때 closed
	c3 := s.get(ts[3])
	c3.mu.Lock()
	c3.Exited = true
	c3.mu.Unlock()
	if out, bad := call(batchArgs(ts...)); bad {
		t.Fatalf("묶음: %s", out)
	}
	ask := a.snapshot().Ask
	w := easyDo(s, "mac", "GET", "/api/easy/today", "")
	var today struct {
		Review []easyReviewItem `json:"review"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &today)
	var got *easyAsk
	for _, it := range today.Review {
		if it.Kind == "decide" && it.AskID == ask.ID {
			got = it.Decision
		}
	}
	if got == nil || len(got.Items) != 4 || got.Items[0].Title != "일 0" || got.Items[0].Files[0] != ts[0]+".go" || got.Items[0].Closed || !got.Items[3].Closed {
		t.Fatalf("확인할 것의 묶음: %s", w.Body)
	}
	if b := easyDo(s, "mac", "GET", "/api/easy/assistant", "").Body.String(); !strings.Contains(b, `"ticket":"`+ts[3]+`","title":"일 3","files":["`+ts[3]+`.go"],"closed":true`) {
		t.Fatalf("대화의 묶음: %s", b)
	}
	s.easy.mu.Lock()
	stored := *s.easy.askLocked(ask.ID)
	s.easy.mu.Unlock()
	if stored.Items[3].Closed {
		t.Fatal("closed가 저장 값에 들어감")
	}
}

func TestEasyBatchAnswer(t *testing.T) {
	s, a, ts := easyBatchSetup(t, 4)
	if out, bad := s.mcpCall(a, "railpunch_decide", json.RawMessage(batchArgs(ts...))); bad {
		t.Fatalf("묶음: %s", out)
	}
	ask := a.snapshot().Ask
	answer := func(body string) *httptest.ResponseRecorder {
		return batchAnswer(s, a, macReq("POST", "/", body))
	}
	// 잘못된 items: 빈 목록·없는 티켓·겹침·닫기와 같이 → 400 bad-items, 질문은 그대로
	for _, bad := range []string{
		`{"id":"` + ask.ID + `","choice":0,"items":[]}`,
		`{"id":"` + ask.ID + `","choice":0,"items":["Z-99"]}`,
		`{"id":"` + ask.ID + `","choice":0,"items":["` + ts[0] + `","` + ts[0] + `"]}`,
		`{"id":"` + ask.ID + `","dismiss":true,"items":["` + ts[0] + `"]}`,
	} {
		w := answer(bad)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"bad-items"`) {
			t.Fatalf("%s → %d %s", bad, w.Code, w.Body)
		}
	}
	if a.snapshot().Ask == nil {
		t.Fatal("잘못된 답이 질문을 닫음")
	}
	// 물은 뒤 ts[2]가 중대 결정 대기에 들어감 → 답할 때 blocked gate. ts[3]은 사람이 뺌 → skipped.
	s.get(ts[2]).decideHold.Store(&decision{})
	w := answer(`{"id":"` + ask.ID + `","choice":0,"items":["` + ts[0] + `","` + ts[1] + `","` + ts[2] + `"]}`)
	if w.Code != 200 {
		t.Fatalf("답 %d %s", w.Code, w.Body)
	}
	var resp struct {
		Items []map[string]string `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	want := []struct{ ticket, result, why, line string }{
		{ts[0], "chosen", "", "- " + ts[0] + " push"},
		{ts[1], "chosen", "", "- " + ts[1] + " push"},
		{ts[2], "blocked", "gate", "- " + ts[2] + " 막힘(중대 결정 대기 중, 따로 확인)"},
		{ts[3], "skipped", "", "- " + ts[3] + " 빠짐(사람이 뺌, 하지 않음)"},
	}
	if len(resp.Items) != 4 {
		t.Fatalf("응답 items: %s", w.Body)
	}
	text := a.term.(*fakeTerm).String()
	if !strings.Contains(text, "고름: push 「올리기」 — 4개 중 2개") || !strings.Contains(text, "중대 결정 확인을 대신하지 않습니다") {
		t.Fatalf("답 글: %q", text)
	}
	d := s.easyDecisionFor(a.ID, ask.ID)
	for i, x := range want {
		r := resp.Items[i]
		if r["ticket"] != x.ticket || r["result"] != x.result || r["why"] != x.why {
			t.Fatalf("응답 %d: %v, 기대 %+v", i, r, x)
		}
		if !strings.Contains(text, x.line) {
			t.Fatalf("답 글에 %q 없음: %q", x.line, text)
		}
		if it := d.Items[i]; it.Ticket != x.ticket || it.Result != x.result || it.Why != x.why {
			t.Fatalf("기록 %d: %+v", i, it)
		}
	}
	if d.State != "answered" || d.Choice != "push" {
		t.Fatalf("결정 기록: %+v", d)
	}
	if s.get(ts[2]).decideHold.Load() == nil || a.decideHold.Load() != nil {
		t.Fatal("묶음 답이 중대 결정 상태를 바꿈")
	}
}

// items를 빼면 전부, 닫기면 전부 skipped, 묶음이 아닌 결정에 items를 주면 400.
func TestEasyBatchAnswerAllAndDismiss(t *testing.T) {
	s, a, ts := easyBatchSetup(t, 2)
	answer := func(body string) *httptest.ResponseRecorder { return batchAnswer(s, a, macReq("POST", "/", body)) }
	s.mcpCall(a, "railpunch_decide", json.RawMessage(batchArgs(ts...)))
	ask := a.snapshot().Ask
	if w := answer(`{"id":"` + ask.ID + `","choice":1}`); w.Code != 200 || strings.Count(w.Body.String(), `"result":"chosen"`) != 2 {
		t.Fatalf("전부: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(a.term.(*fakeTerm).String(), "- "+ts[1]+" later") {
		t.Fatalf("답 글: %q", a.term.(*fakeTerm).String())
	}
	s.mcpCall(a, "railpunch_decide", json.RawMessage(batchArgs(ts...)))
	ask = a.snapshot().Ask
	if w := answer(`{"id":"` + ask.ID + `","dismiss":true}`); w.Code != 200 || strings.Count(w.Body.String(), `"result":"skipped"`) != 2 {
		t.Fatalf("닫기: %d %s", w.Code, w.Body)
	}
	s.mcpCall(a, "railpunch_decide", json.RawMessage(`{"question":"q","actions":[{"id":"go","label":"하기"}]}`))
	ask = a.snapshot().Ask
	if w := answer(`{"id":"` + ask.ID + `","choice":0,"items":["` + ts[0] + `"]}`); w.Code != 400 {
		t.Fatalf("묶음 아닌 결정에 items: %d", w.Code)
	}
	if w := answer(`{"id":"` + ask.ID + `","choice":0}`); w.Code != 200 || strings.Contains(w.Body.String(), `"items"`) {
		t.Fatalf("보통 결정 답: %d %s", w.Code, w.Body)
	}
}

// 휴대폰 답에도 본인 확인이 그대로(관문 켠 프로젝트가 있으면 403 gate-required ref easy, 질문은 열린 채).
func TestEasyBatchPhoneGate(t *testing.T) {
	s, a, ts := easyBatchSetup(t, 2)
	if s.rtc == nil {
		t.Fatal("rtc 없음")
	}
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "phone1", Kind: "app"})
	s.rtc.mu.Unlock()
	s.mcpCall(a, "railpunch_decide", json.RawMessage(batchArgs(ts...)))
	ask := a.snapshot().Ask
	s.projects.mu.Lock()
	s.projects.find(DefaultID).PhoneGate = true
	s.projects.mu.Unlock()
	w := batchAnswer(s, a, devReq("POST", "/", `{"id":"`+ask.ID+`","choice":0,"items":["`+ts[0]+`"]}`))
	var e map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	if w.Code != 403 || e["code"] != "gate-required" || e["ref"] != "easy" {
		t.Fatalf("휴대폰 묶음 답: %d %s", w.Code, w.Body)
	}
	if a.snapshot().Ask == nil || s.easyDecisionFor(a.ID, ask.ID).State != "open" {
		t.Fatal("막힌 답이 질문을 닫음")
	}
	s.projects.mu.Lock()
	s.projects.find(DefaultID).PhoneGate = false
	s.projects.mu.Unlock()
	if w := batchAnswer(s, a, devReq("POST", "/", `{"id":"`+ask.ID+`","choice":0,"items":["`+ts[0]+`"]}`)); w.Code != 200 {
		t.Fatalf("관문 끈 휴대폰 답: %d %s", w.Code, w.Body)
	}
}

// 묶음 알림 끝 낱말 「· 일 N개」(DESIGN ui21)는 기기 언어로 바뀐다(질문 글은 그대로).
func TestEasyBatchPushWord(t *testing.T) {
	want := map[string]string{"ko": "PR 올릴까요? · 일 4개", "en": "PR 올릴까요? · 4 tasks", "ja": "PR 올릴까요? · 仕事 4 件", "zh-Hans": "PR 올릴까요? · 4 项工作",
		"zh-Hant": "PR 올릴까요? · 4 項工作", "es": "PR 올릴까요? · 4 tareas", "fr": "PR 올릴까요? · 4 tâches"}
	for lang, w := range want {
		if got := trParts(lang, "PR 올릴까요? · 일 4개"); got != w {
			t.Errorf("%s: %q", lang, got)
		}
	}
}

// 답할 때 gone: 물은 뒤 카드가 사라지거나 ReplyTo가 바뀌면 그 항목은 blocked gone. 응답·답 글·기록이 같다.
func TestEasyBatchAnswerGone(t *testing.T) {
	s, a, ts := easyBatchSetup(t, 3)
	if out, bad := s.mcpCall(a, "railpunch_decide", json.RawMessage(batchArgs(ts...))); bad {
		t.Fatalf("묶음: %s", out)
	}
	ask := a.snapshot().Ask
	s.easy.mu.Lock()
	cards := s.easy.st.Cards[:0]
	for _, c := range s.easy.st.Cards {
		if c.Ticket != ts[0] {
			cards = append(cards, c)
		}
	}
	s.easy.st.Cards = cards
	s.easy.mu.Unlock()
	c1 := s.get(ts[1])
	c1.mu.Lock()
	c1.ReplyTo = "R-77"
	c1.mu.Unlock()
	w := batchAnswer(s, a, macReq("POST", "/", `{"id":"`+ask.ID+`","choice":0}`))
	if w.Code != 200 {
		t.Fatalf("답 %d %s", w.Code, w.Body)
	}
	var resp struct {
		Items []map[string]string `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	text := a.term.(*fakeTerm).String()
	d := s.easyDecisionFor(a.ID, ask.ID)
	want := []struct{ ticket, result, why, line string }{
		{ts[0], "blocked", "gone", "- " + ts[0] + " 막힘(이 비서의 일이 아니게 됨, 하지 않음)"},
		{ts[1], "blocked", "gone", "- " + ts[1] + " 막힘(이 비서의 일이 아니게 됨, 하지 않음)"},
		{ts[2], "chosen", "", "- " + ts[2] + " push"},
	}
	if len(resp.Items) != 3 || !strings.Contains(text, "3개 중 1개") {
		t.Fatalf("응답 %s / 글 %q", w.Body, text)
	}
	for i, x := range want {
		r := resp.Items[i]
		if r["ticket"] != x.ticket || r["result"] != x.result || r["why"] != x.why || !strings.Contains(text, x.line) {
			t.Fatalf("%d: 응답 %v 글 %q", i, r, text)
		}
		if it := d.Items[i]; it.Result != x.result || it.Why != x.why {
			t.Fatalf("기록 %d: %+v", i, it)
		}
	}
}
