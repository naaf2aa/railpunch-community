package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 12/11 운영 실기: 메뉴바 앱만 1.2.0이라 Mac에서 허용할 길이 없었는데, 카드는 [거부]만, 훅 답은 「사람이 거부」뿐이라
// 원인을 알 수 없었다. 결정 카드(Wait.paths)·서버 로그·훅 거부 문구가 「지금 허용할 수 있는 길」을 말하는지 본다.

func barPoll(s *Server) {
	s.decidePending(httptest.NewRecorder(), macReq("GET", "/api/decide/pending", ""))
}

func TestDecidePathsNoBar(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	old := decideWaitMax
	decideWaitMax = 120 * time.Millisecond
	t.Cleanup(func() { decideWaitMax = old })
	resp := hookPost(s, sess, context.Background(), rmHook)
	waitDecision(t, sess)
	w := sess.snapshot().Wait
	if w == nil || w.Paths == nil || w.Paths.Mac != "nobar" || w.Paths.Phone {
		t.Fatalf("메뉴바 앱이 안 오면 mac=nobar: %+v", w)
	}
	out := (<-resp).Body.String()
	if !strings.Contains(out, `"deny"`) || !strings.Contains(out, "사람이 허용할 방법이 없었습니다") || !strings.Contains(out, "메뉴바 앱 응답 없음") || !strings.Contains(out, "사용자에게 그대로 알려 주세요") {
		t.Fatalf("길이 없을 때 거부 문구에 까닭: %s", out)
	}
}

func TestDecidePathsStates(t *testing.T) {
	s, _, _ := newDecideServer(t)
	if p := s.decidePaths(); p.Mac != "nobar" || p.any() {
		t.Fatalf("처음: %+v", p)
	}
	barPoll(s)
	if p := s.decidePaths(); p.Mac != "none" {
		t.Fatalf("메뉴바는 오는데 키 없음: %+v", p)
	}
	_, pub := newMacKey(t)
	if c, _ := postJSON(t, s.macKeyPost, macReq("POST", "/api/decide/mackey", `{"pub":"`+pub+`"}`)); c != 200 {
		t.Fatal("신청")
	}
	if p := s.decidePaths(); p.Mac != "pending" || p.any() {
		t.Fatalf("신청 중: %+v", p)
	}
	st := s.decideSt()
	st.mu.Lock()
	st.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	st.barAt = st.now()
	st.mu.Unlock()
	if p := s.decidePaths(); p.Mac != "ok" || !p.any() {
		t.Fatalf("10분 뒤 효력: %+v", p)
	}
	// 메뉴바가 15초 넘게 안 오면 키가 있어도 nobar(꺼졌거나 옛 판으로 바뀜)
	st.mu.Lock()
	st.now = func() time.Time { return time.Now().Add(11*time.Minute + decideBarFresh + time.Second) }
	st.mu.Unlock()
	if p := s.decidePaths(); p.Mac != "nobar" {
		t.Fatalf("메뉴바 끊김: %+v", p)
	}
	setEnrolled(t, true)
	if p := s.decidePaths(); !p.Phone || !p.any() {
		t.Fatalf("휴대폰 등록 있음: %+v", p)
	}
	// mac이 아닌 요청은 barAt을 바꾸지 못한다(decidePending은 mac만)
	st.mu.Lock()
	st.barAt = time.Time{}
	st.now = time.Now
	st.mu.Unlock()
	s.decidePending(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/decide/pending", nil))
	if p := s.decidePaths(); p.Mac != "nobar" {
		t.Fatalf("mac 아닌 요청이 barAt을 바꿈: %+v", p)
	}
}

// 붙잡은 동안 메뉴바 앱이 켜지면 카드가 따라 바뀐다. 길이 있을 때는 거부 문구에 덧붙이지 않는다.
func TestDecidePathsRefresh(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	oldE := decidePathsEvery
	decidePathsEvery = 10 * time.Millisecond
	t.Cleanup(func() { decidePathsEvery = oldE })
	setEnrolled(t, true) // 훅 전에(붙잡은 동안 전역 함수 변수를 바꾸면 경합)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp := hookPost(s, sess, ctx, rmHook)
	d := waitDecision(t, sess)
	if w := sess.snapshot().Wait; w == nil || w.Paths == nil || w.Paths.Mac != "nobar" {
		t.Fatalf("처음은 nobar: %+v", w)
	}
	barPoll(s) // 붙잡은 동안 메뉴바 앱이 켜짐
	ok := false
	for i := 0; i < 200 && !ok; i++ {
		if w := sess.snapshot().Wait; w != nil && w.Paths != nil && w.Paths.Mac == "none" && w.Paths.Phone {
			ok = true
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !ok {
		t.Fatalf("붙잡은 동안 paths가 다시 재지지 않음: %+v", sess.snapshot().Wait)
	}
	s.decideSt().resolve(d.ID, decideResult{why: "deny", via: "mac"})
	out := (<-resp).Body.String()
	if !strings.Contains(out, "사람이 이 도구 호출을 거부했습니다") || strings.Contains(out, "사람이 허용할 방법이 없었습니다") {
		t.Fatalf("길이 있었으면 그냥 거부 문구: %s", out)
	}
}
