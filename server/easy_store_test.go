package main

// 이지 「저장소」 서버(1.4.1): 이전 대화 목록·읽기, 결과물, 이어서 하기, 비서의 chat 요약 칸.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// storeDo: 경로 값이 있는 저장소 경로를 Mac 화면 사용자로 부른다.
func storeDo(s *Server, method, path, id string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	if id != "" {
		r.SetPathValue("id", id)
	}
	w := httptest.NewRecorder()
	switch {
	case strings.HasSuffix(path, "/resume"):
		s.easyChatResume(w, r)
	case strings.HasPrefix(path, "/api/easy/chats/"):
		s.easyChatGet(w, r)
	case strings.HasPrefix(path, "/api/easy/chats"):
		s.easyChats(w, r)
	case strings.HasPrefix(path, "/api/easy/outputs"):
		s.easyOutputs(w, r)
	}
	return w
}

func storeList(t *testing.T, s *Server, q string) []easyChatView {
	t.Helper()
	w := storeDo(s, "GET", "/api/easy/chats"+q, "")
	if w.Code != 200 {
		t.Fatalf("chats %d %s", w.Code, w.Body)
	}
	var out []easyChatView
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func storeOuts(t *testing.T, s *Server, q string) []easyOutput {
	t.Helper()
	w := storeDo(s, "GET", "/api/easy/outputs"+q, "")
	if w.Code != 200 {
		t.Fatalf("outputs %d %s", w.Code, w.Body)
	}
	var out []easyOutput
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

// storeChat: 첫 말이 「블로그 RSS 고쳐줘」인 대화 하나를 만든다(맡긴 일 하나, PR 산출물, 비서 말 속 아티팩트).
func storeChat(t *testing.T) (*Server, *Session, *Session) {
	t.Helper()
	s, _ := easySrv(t)
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"블로그 RSS 고쳐줘"}`); w.Code != 200 {
		t.Fatalf("말하기 %d", w.Code)
	}
	a := s.easyAssistant()
	a.mu.Lock()
	a.initPending = false
	a.mu.Unlock()
	child := easyChild(t, s, a, "RSS 고치기")
	child.mu.Lock()
	child.Outputs = []Output{{Kind: "pr", URL: "https://github.com/me/blog/pull/3", Title: "#3"}}
	child.mu.Unlock()
	s.easy.add(easyItem{Role: "assistant", Text: "RSS를 고쳤습니다. 미리보기: https://claude.ai/artifact/abcDEF123"})
	return s, a, child
}

func TestEasyStoreChatsAndOutputs(t *testing.T) {
	s, a, child := storeChat(t)
	// 비서가 쓴 chat 요약(ticket 없이)
	if out, bad := s.mcpCall(a, "railpunch_status", json.RawMessage(`{"chat":"블로그 RSS 피드를 고쳤다"}`)); bad {
		t.Fatal(out)
	}
	if _, bad := s.mcpCall(a, "railpunch_status", json.RawMessage(`{}`)); !bad {
		t.Fatal("ticket·chat 둘 다 없는데 받아들임")
	}
	l := storeList(t, s, "")
	if len(l) != 1 || !l[0].Current || l[0].Title != "블로그 RSS 고쳐줘" || l[0].Summary != "블로그 RSS 피드를 고쳤다" || !l[0].ByAssistant || l[0].Tasks != 1 || l[0].Outputs != 2 {
		t.Fatalf("지금 대화 %+v", l)
	}

	if w := easyDo(s, "mac", "POST", "/api/easy/new", ""); w.Code != 200 {
		t.Fatalf("new %d", w.Code)
	}
	l = storeList(t, s, "")
	if len(l) != 1 || l[0].Current || l[0].ID != "c0" || l[0].EndedAt == nil || !l[0].ByAssistant {
		t.Fatalf("닫은 대화 %+v", l)
	}
	if s.easy.st.ChatSum != "" {
		t.Fatal("닫은 뒤 지금 대화 요약이 남음")
	}

	// 하나 읽기: 원문 줄·카드·결과물(세션 PR + 비서 말 아티팩트)
	w := storeDo(s, "GET", "/api/easy/chats/c0", "c0")
	var one struct {
		Items   []easyItem              `json:"items"`
		Cards   map[string]easyCardView `json:"cards"`
		Outputs []easyOutput            `json:"outputs"`
		Trimmed bool                    `json:"trimmed"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &one)
	if w.Code != 200 || len(one.Items) == 0 || one.Items[0].Text != "블로그 RSS 고쳐줘" || one.Cards[child.ID].Ticket != child.ID || one.Trimmed {
		t.Fatalf("대화 읽기 %d %s", w.Code, w.Body)
	}
	kinds := map[string]easyOutput{}
	for _, o := range one.Outputs {
		kinds[o.Kind] = o
	}
	if kinds["pr"].Ticket != child.ID || kinds["pr"].Project == "" || kinds["artifact"].URL != "https://claude.ai/artifact/abcDEF123" || kinds["artifact"].Ticket != "" {
		t.Fatalf("결과물 %+v", one.Outputs)
	}
	for _, it := range one.Items {
		if it.Code == "new-chat" {
			t.Fatal("다음 대화 경계가 닫은 대화에 섞임")
		}
	}

	// 결과물 목록·거르기
	if o := storeOuts(t, s, "?kind=pr"); len(o) != 1 || o[0].Chat != "c0" {
		t.Fatalf("kind=pr %+v", o)
	}
	if o := storeOuts(t, s, "?project=없는곳"); len(o) != 0 {
		t.Fatal("project 거르기")
	}
	if l := storeList(t, s, "?q=없는말"); len(l) != 0 {
		t.Fatal("q 거르기")
	}
	if l := storeList(t, s, "?kind=deploy"); len(l) != 0 {
		t.Fatal("kind 거르기")
	}
	if l := storeList(t, s, "?q=rss"); len(l) != 1 {
		t.Fatal("q는 대소문자 무시")
	}
	future := strconv.FormatInt(time.Now().Add(time.Hour).UnixMilli(), 10)
	if l := storeList(t, s, "?since="+future); len(l) != 0 {
		t.Fatal("since 거르기")
	}
	if l := storeList(t, s, "?before="+future); len(l) != 1 {
		t.Fatal("before 거르기")
	}

	// 보관된 세션의 산출물도 남는다
	s.archiveNow(child, "test", "transcript", "ko")
	if o := storeOuts(t, s, "?kind=pr"); len(o) != 1 {
		t.Fatal("보관된 세션의 PR이 결과물에서 빠짐")
	}

	if w := storeDo(s, "GET", "/api/easy/chats/c999", "c999"); w.Code != 404 {
		t.Fatalf("없는 대화 %d", w.Code)
	}
	s.easyOn = false
	if w := storeDo(s, "GET", "/api/easy/chats", ""); w.Code != 404 {
		t.Fatalf("스위치 꺼짐 %d", w.Code)
	}
}

func TestEasyStoreExcludeDoneBeforeLimit(t *testing.T) {
	s, _ := easySrv(t)
	rec := &easyChatRec{ID: "c1"}
	now := time.Now()
	s.easy.mu.Lock()
	for i := 0; i < easyOutListMax; i++ {
		ticket := "self-" + strconv.Itoa(i)
		card := &easyCard{Ticket: ticket, Self: true, DoneAt: now}
		if i == 0 {
			card.Outputs = []Output{{Kind: "file", Path: "report.txt", At: now.Add(-time.Hour)}}
		}
		s.easy.st.Cards = append(s.easy.st.Cards, card)
		rec.Tickets = append(rec.Tickets, ticket)
	}
	s.easy.st.Chats = append(s.easy.st.Chats, rec)
	s.easy.mu.Unlock()

	for _, q := range []string{"", "?kind=done"} {
		rows := storeOuts(t, s, q)
		if len(rows) != easyOutListMax || rows[len(rows)-1].Kind != "done" {
			t.Fatalf("기존 조회 %q: %d건, 최신 끝난 일 목록 기대", q, len(rows))
		}
	}
	rows := storeOuts(t, s, "?excludeDone=1")
	if len(rows) != 1 || rows[0].Path != "report.txt" {
		t.Fatalf("끝난 일 %d건보다 오래된 파일 누락: %d건", easyOutListMax, len(rows))
	}
}

func TestEasyStoreResume(t *testing.T) {
	s, a, _ := storeChat(t)
	if w := easyDo(s, "mac", "POST", "/api/easy/new", ""); w.Code != 200 {
		t.Fatalf("new %d", w.Code)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"다른 질문"}`); w.Code != 200 {
		t.Fatalf("둘째 대화 %d", w.Code)
	}
	b := s.easyAssistant()
	cur := storeList(t, s, "")[0]
	if !cur.Current {
		t.Fatal("지금 대화가 맨 위가 아님")
	}
	if w := storeDo(s, "POST", "/api/easy/chats/"+cur.ID+"/resume", cur.ID); w.Code != 400 {
		t.Fatalf("지금 대화 이어서 하기 %d", w.Code)
	}
	if w := storeDo(s, "POST", "/api/easy/chats/c999/resume", "c999"); w.Code != 404 {
		t.Fatalf("없는 대화 %d", w.Code)
	}
	if w := storeDo(s, "POST", "/api/easy/chats/c0/resume", "c0"); w.Code != 200 {
		t.Fatalf("resume %d %s", w.Code, w.Body)
	}
	if s.easyAssistant() != nil || !b.snapshot().Ended {
		t.Fatal("이어서 하기가 지금 비서를 닫지 않음")
	}
	o := easyRead(t, s)
	if len(o.Items) != 1 || o.Items[0].Code != "resume" || o.Items[0].Chat != "c0" {
		t.Fatalf("resume 경계 %+v", o.Items)
	}
	if l := storeList(t, s, ""); len(l) != 2 {
		t.Fatalf("닫은 대화 둘이어야: %+v", l)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"이어서 해줘"}`); w.Code != 200 {
		t.Fatalf("이어서 말하기 %d", w.Code)
	}
	n := s.easyAssistant()
	if n == nil || n.ID == a.ID || n.ID == b.ID {
		t.Fatal("새 비서가 열리지 않음")
	}
	p := n.snapshot().Prompt
	if !strings.Contains(p, "이어서 합니다") || !strings.Contains(p, "사용자: 블로그 RSS 고쳐줘") || strings.Contains(p, "다른 질문") || strings.Contains(p, "이어서 해줘") {
		t.Fatalf("이어서 하기 첫 입력 %q", p)
	}
	if s.easy.st.Resume != "" {
		t.Fatal("이어서 하기 참고 자료가 남음(다음 비서에 또 붙음)")
	}
}

func TestEasyStoreSelfFileOwner(t *testing.T) {
	s, _ := easySrv(t)
	now := time.Now()
	file := Output{Kind: "file", Path: "report.md", At: now}
	const owner = "PA-01"
	const ticket = "PA-01~task"
	sess := &Session{ID: owner, Kind: easyKind, Outputs: []Output{file}}
	s.mu.Lock()
	s.sessions[owner] = sess
	s.mu.Unlock()
	s.easy.mu.Lock()
	s.easy.st.Cards = append(s.easy.st.Cards, &easyCard{Ticket: ticket, Owner: owner, Self: true, DoneAt: now, Outputs: []Output{file}})
	s.easy.st.Chats = append(s.easy.st.Chats, &easyChatRec{ID: "c1", Tickets: []string{ticket}})
	s.easy.mu.Unlock()
	check := func(want string) {
		t.Helper()
		rows := storeOuts(t, s, "?excludeDone=1")
		if len(rows) != 1 || rows[0].Ticket != ticket || rows[0].Session != want {
			t.Fatalf("session=%q 기대: %+v", want, rows)
		}
	}
	check(owner)
	sess.mu.Lock()
	sess.Outputs = nil
	sess.mu.Unlock()
	check("")
	s.mu.Lock()
	delete(s.sessions, owner)
	s.mu.Unlock()
	check("")
}
