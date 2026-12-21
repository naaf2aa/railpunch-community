package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newMsgServer(t *testing.T) (*Server, *Session, *Session, *fakeTerm, string) {
	t.Helper()
	useKeychain, sealKey = false, nil
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, filepath.Join(dir, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	_ = reg.SetAutoSend(DefaultID, true)
	s := &Server{sessions: map[string]*Session{}, projects: reg, pii: &PII{}, msgs: loadMsgStore(dir)}
	me := &Session{ID: "R-01", Agent: "claude", Project: DefaultID, GateState: "ok", Meta: json.RawMessage(`{"id":"R-01"}`)}
	ft := &fakeTerm{}
	to := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", term: ft}
	s.sessions = map[string]*Session{"R-01": me, "R-02": to}
	return s, me, to, ft, dir
}

// 불변식(S12 ①): 세션 메시지는 원문·상태로 남고(대기 까닭 포함), 서버를 다시 켜도 기록과 대기열이 돌아온다.
func TestMessageStoreFlow(t *testing.T) {
	s, me, to, ft, dir := newMsgServer(t)
	_ = to.humanWrite([]byte("치는 중"))
	if out, _ := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"첫 줄\n둘째 줄"}`)); !strings.Contains(out, "대기") {
		t.Fatalf("대기가 아님: %s", out)
	}
	if to.Pending[0].Reason != "typing" {
		t.Fatalf("Pending reason: %+v", to.Pending)
	}
	id := to.Pending[0].ID
	m := s.msgs.byID[id]
	if m == nil || m.Status != "auto" || m.Reason != "typing" || m.From != "R-01" || m.To != "R-02" || m.Text != "첫 줄\n둘째 줄" {
		t.Fatalf("기록이 틀림: %+v", m)
	}
	// 수동 보내기: 치던 글이 있으면 409 {"reason":"typing"}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/messages/"+id+"/send", nil)
	r.SetPathValue("id", id)
	r.SetPathValue("act", "send")
	s.actMessage(w, r)
	var e struct{ Error, Reason string }
	if w.Code != 409 || json.Unmarshal(w.Body.Bytes(), &e) != nil || e.Reason != "typing" || e.Error == "" {
		t.Fatalf("409 reason이 틀림: %d %s", w.Code, w.Body.String())
	}
	// 다시 켜기: 기록과 대기열이 돌아온다
	s2 := &Server{sessions: map[string]*Session{"R-01": me, "R-02": {ID: "R-02", Agent: "claude", Project: DefaultID, Meta: to.Meta, State: "idle", GateState: "ok", term: ft}}, projects: s.projects, pii: &PII{}, msgs: loadMsgStore(dir)}
	s2.restorePending()
	np := s2.sessions["R-02"].Pending
	if len(np) != 1 || np[0].ID != id || !np[0].Auto || np[0].Reason != "typing" || np[0].Text != "첫 줄\n둘째 줄" {
		t.Fatalf("다시 켠 뒤 대기열: %+v", np)
	}
	// 입력창을 비우면 수동 보내기 → delivered·manual
	_ = s2.sessions["R-02"].humanWrite([]byte("\x03"))
	w = httptest.NewRecorder()
	s2.actMessage(w, r)
	if w.Code != 200 {
		t.Fatalf("보내기 실패: %d %s", w.Code, w.Body.String())
	}
	if m := s2.msgs.byID[id]; m.Status != "delivered" || m.Via != "manual" || m.DeliveredAt == nil {
		t.Fatalf("전달 기록: %+v", m)
	}
	// 목록: 줄 수·글자 수, peers: 대기 수·읽음
	lw := httptest.NewRecorder()
	s2.listMessages(lw, httptest.NewRequest("GET", "/api/messages?session=R-02", nil))
	var list struct {
		Items []msgItem `json:"items"`
	}
	_ = json.Unmarshal(lw.Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].Lines != 2 || list.Items[0].TextLen != 8 || list.Items[0].Seen != nil {
		t.Fatalf("목록이 틀림: %s", lw.Body.String())
	}
	pw := httptest.NewRecorder()
	s2.messagePeers(pw, httptest.NewRequest("GET", "/api/messages/peers?session=R-02", nil))
	if !strings.Contains(pw.Body.String(), `"peer":"R-01"`) || !strings.Contains(pw.Body.String(), `"unread":1`) {
		t.Fatalf("peers가 틀림: %s", pw.Body.String())
	}
	rw := httptest.NewRecorder()
	s2.readMessages(rw, httptest.NewRequest("POST", "/api/messages/read", strings.NewReader(`{"session":"R-02","peer":"R-01"}`)))
	pw = httptest.NewRecorder()
	s2.messagePeers(pw, httptest.NewRequest("GET", "/api/messages/peers?session=R-02", nil))
	if !strings.Contains(pw.Body.String(), `"unread":0`) || !strings.Contains(pw.Body.String(), `"readAt"`) {
		t.Fatalf("읽음 뒤 peers: %s", pw.Body.String())
	}
	// 버리기
	_ = s2.sessions["R-02"].humanWrite([]byte("\r"))
	s2.sessions["R-02"].Pending = append(s2.sessions["R-02"].Pending, PendingMsg{ID: "x1", From: "R-01", Text: "버릴 것"})
	s2.msgs.add(Msg{ID: "x1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "버릴 것", At: time.Now()})
	r = httptest.NewRequest("POST", "/api/messages/x1/drop", nil)
	r.SetPathValue("id", "x1")
	r.SetPathValue("act", "drop")
	s2.actMessage(httptest.NewRecorder(), r)
	if s2.msgs.byID["x1"].Status != "dropped" || len(s2.sessions["R-02"].Pending) != 0 {
		t.Fatal("버리기가 기록되지 않음")
	}
}

// 불변식: 등급 원문은 디스크에 봉인되어 남고, 목록·v0 채널에는 원문이 없으며, 이 Mac이나 v1 채널의 「원문 요청」에만 준다.
func TestMessageLevelText(t *testing.T) {
	s, _, _, _, dir := newMsgServer(t)
	secret := "고객 전화 010-1234-5678"
	s.msgs.add(Msg{ID: "g1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: secret, At: time.Now(), Level: "pii"})
	raw, _ := os.ReadFile(projFile(filepath.Join(dir, "messages"), DefaultID))
	if strings.Contains(string(raw), "010-1234") {
		t.Fatal("등급 원문이 디스크에 평문으로 남음")
	}
	if loadMsgStore(dir).byID["g1"].Text != secret {
		t.Fatal("봉인한 원문을 다시 읽지 못함")
	}
	dev := func(pq bool) context.Context {
		c := context.WithValue(context.Background(), rtcAuthKey{}, "dev-1")
		return context.WithValue(c, rtcPQKey{}, pq)
	}
	lw := httptest.NewRecorder()
	s.listMessages(lw, httptest.NewRequest("GET", "/api/messages", nil).WithContext(dev(true)))
	if strings.Contains(lw.Body.String(), "010-1234") || !strings.Contains(lw.Body.String(), `"locked":true`) {
		t.Fatalf("휴대폰 목록에 등급 원문: %s", lw.Body.String())
	}
	get := func(ctx context.Context) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/messages/g1", nil).WithContext(ctx)
		r.SetPathValue("id", "g1")
		s.getMessage(w, r)
		return w
	}
	if w := get(dev(false)); w.Code != 403 || strings.Contains(w.Body.String(), "010-1234") {
		t.Fatalf("v0 채널에 등급 원문을 줌: %d", w.Code)
	}
	if w := get(dev(true)); w.Code != 200 || !strings.Contains(w.Body.String(), "010-1234") {
		t.Fatalf("v1 원문 요청이 안 됨: %d", w.Code)
	}
	// 완전 삭제: 원문이 지워진다
	s.msgs.forgetSession("R-01")
	if s.msgs.byID["g1"].Text != "" || loadMsgStore(dir).byID["g1"].Text != "" {
		t.Fatal("완전 삭제 뒤 원문이 남음")
	}
}

// 불변식: 30일·쌍 200건 한도는 끝난 메시지에만, 대기 메시지는 남는다.
func TestMessageGC(t *testing.T) {
	st := &msgStore{byID: map[string]*Msg{}, order: map[string][]*Msg{}, readAt: map[string]time.Time{}}
	now := time.Now()
	for i := 0; i < 250; i++ {
		m := &Msg{ID: "m" + string(rune('A'+i%26)) + time.Duration(i).String(), Project: "p", From: "A", To: "B", At: now.Add(time.Duration(i) * time.Second), Status: msgStSent}
		st.byID[m.ID], st.order["p"] = m, append(st.order["p"], m)
	}
	old := &Msg{ID: "old", Project: "p", From: "C", To: "B", At: now.Add(-40 * 24 * time.Hour), Status: msgStSent}
	oldWait := &Msg{ID: "oldWait", Project: "p", From: "C", To: "B", At: now.Add(-40 * 24 * time.Hour), Status: msgStAuto}
	st.order["p"] = append([]*Msg{old, oldWait}, st.order["p"]...)
	st.byID["old"], st.byID["oldWait"] = old, oldWait
	st.gcLocked(now)
	if len(st.order["p"]) != 201 || st.byID["old"] != nil || st.byID["oldWait"] == nil {
		t.Fatalf("한도 처리가 틀림: %d", len(st.order["p"]))
	}
}

// 불변식(S12 ②): 고정은 목록에 pinned로 보이고, 옮기면 따라가고, 지우면 빠진다.
func TestWikiPins(t *testing.T) {
	dir := t.TempDir()
	s := &Server{wiki: &Wiki{root: filepath.Join(dir, "w")}, pins: loadWikiPins(dir), pii: &PII{}}
	if _, err := s.wiki.write("p", "결정/가", "본문", "나"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.wiki.write("p", "나", "본문", "나"); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/wiki/p/결정%2F가/pin", strings.NewReader(`{"on":true}`))
	r.SetPathValue("project", "p")
	r.SetPathValue("title", "결정/가")
	w := httptest.NewRecorder()
	s.wikiPin(w, r)
	if w.Code != 200 {
		t.Fatalf("고정 실패: %d %s", w.Code, w.Body.String())
	}
	list := s.pins.mark(s.wiki.search("p", ""))
	pinned := map[string]bool{}
	for _, n := range list {
		pinned[n.Title] = n.Pinned
	}
	if !pinned["결정/가"] || pinned["나"] {
		t.Fatalf("pinned가 틀림: %v", pinned)
	}
	if loadWikiPins(dir).M["p"]["결정/가"].IsZero() {
		t.Fatal("고정이 저장되지 않음")
	}
	s.pins.rename("p", "결정/가", "결정/다")
	if _, ok := s.pins.pinnedAt("p", "결정/다"); !ok {
		t.Fatal("옮긴 노트를 고정이 따라가지 않음")
	}
	s.pins.set("p", "결정/다", false)
	if _, ok := s.pins.pinnedAt("p", "결정/다"); ok {
		t.Fatal("해제가 안 됨")
	}
}

// S20: 세션 목록의 msgUnread(상대마다 읽은 때 뒤에 받은 것)와 msgWaiting(pending+auto).
func TestSessionListMsgCounts(t *testing.T) {
	now := time.Now()
	st := &msgStore{byID: map[string]*Msg{}, order: map[string][]*Msg{}, readAt: map[string]time.Time{}}
	for _, m := range []Msg{
		{ID: "a", Project: DefaultID, From: "R-01", To: "R-02", At: now.Add(-3 * time.Minute), Status: msgStSent},
		{ID: "b", Project: DefaultID, From: "R-01", To: "R-02", At: now.Add(-time.Minute), Status: msgStPend},
		{ID: "c", Project: DefaultID, From: "R-03", To: "R-02", At: now, Status: msgStAuto},
		{ID: "d", Project: DefaultID, From: "R-02", To: "R-01", At: now, Status: msgStSent},
	} {
		st.add(m)
	}
	st.readAt["R-02\x00R-01"] = now.Add(-2 * time.Minute) // a는 읽음, b는 안 읽음
	s := &Server{msgs: st, sessions: map[string]*Session{
		"R-01": {ID: "R-01", Project: DefaultID, subs: map[chan struct{}]struct{}{}},
		"R-02": {ID: "R-02", Project: DefaultID, subs: map[chan struct{}]struct{}{}},
		"R-09": {ID: "R-09", Project: DefaultID, subs: map[chan struct{}]struct{}{}},
	}}
	w := httptest.NewRecorder()
	s.listSessions(w, httptest.NewRequest("GET", "/api/sessions", nil))
	var out []struct {
		ID         string
		MsgUnread  *int `json:"msgUnread"`
		MsgWaiting *int `json:"msgWaiting"`
		MsgPending *int `json:"msgPending"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	want := map[string][3]int{"R-01": {1, 0, 0}, "R-02": {2, 2, 1}, "R-09": {0, 0, 0}} // R-02: b는 pending, c는 auto
	for _, o := range out {
		if o.MsgUnread == nil || o.MsgWaiting == nil || o.MsgPending == nil {
			t.Fatalf("%s: 숫자가 빠짐(0이어도 실어야 함)", o.ID)
		}
		if g := [3]int{*o.MsgUnread, *o.MsgWaiting, *o.MsgPending}; g != want[o.ID] {
			t.Fatalf("%s: %v, 바란 것 %v", o.ID, g, want[o.ID])
		}
	}
	if len(out) != 3 {
		t.Fatalf("세션 수 %d", len(out))
	}
}

// S27: 메시지함 상대 고정은 서버에 저장되어 peers 목록에 pinned로 실리고, 다시 켜도 남고, 세션을 지우면 같이 지워진다.
func TestMessagePeerPin(t *testing.T) {
	s, me, _, _, dir := newMsgServer(t)
	if _, isErr := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"안녕"}`)); isErr {
		t.Fatal("보내기 실패")
	}
	pin := func(body string) int {
		w := httptest.NewRecorder()
		s.pinPeer(w, httptest.NewRequest("POST", "/api/messages/peers/pin", strings.NewReader(body)))
		return w.Code
	}
	peers := func(st *msgStore) bool {
		s.msgs = st
		w := httptest.NewRecorder()
		s.messagePeers(w, httptest.NewRequest("GET", "/api/messages/peers?session=R-02", nil))
		var rows []struct {
			Peer   string
			Pinned *bool `json:"pinned"`
		}
		if json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].Pinned == nil {
			t.Fatalf("peers 응답: %s", w.Body.String())
		}
		return *rows[0].Pinned
	}
	if peers(s.msgs) {
		t.Fatal("처음부터 고정")
	}
	if c := pin(`{"session":"R-02","peer":"R-01","on":true}`); c != 200 || !peers(s.msgs) {
		t.Fatalf("고정 안 됨 %d", c)
	}
	if !peers(loadMsgStore(dir)) {
		t.Fatal("다시 켜면 고정이 사라짐")
	}
	if c := pin(`{"session":"","peer":"R-01","on":true}`); c != 400 {
		t.Fatalf("빈 세션을 받음 %d", c)
	}
	s.msgs.forgetSession("R-01")
	if s.msgs.pins["R-02\x00R-01"] || loadMsgStore(dir).pins["R-02\x00R-01"] {
		t.Fatal("세션을 지웠는데 고정이 남음")
	}
}
