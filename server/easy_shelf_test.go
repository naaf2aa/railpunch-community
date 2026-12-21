package main

// 이지 자동 보관(사용자 12/13 밤): 비서가 연 작업 세션은 쉬는 중 + 결과를 넘긴 뒤 30분이면 보관, 「새 대화」 때는 옛 비서가 맡긴 쉬는 세션을 바로.
// 사람이 연 세션은 그대로. 끝난 비서 세션은 세션 표에서 빼고 대화는 남긴다.

import (
	"encoding/json"
	"testing"
	"time"
)

// easyChild: 비서가 맡긴 작업 세션 하나(카드 포함).
func easyChild(t *testing.T, s *Server, a *Session, prompt string) *Session {
	t.Helper()
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"`+prompt+`","agent":"claude"}`)); bad {
		t.Fatal(out)
	}
	s.easy.mu.Lock()
	ticket := s.easy.st.Cards[len(s.easy.st.Cards)-1].Ticket
	s.easy.mu.Unlock()
	return s.get(ticket)
}

// doneQuiet: 일을 마치고(DoneAt) 결과를 넘긴 채 ago 전부터 쉬는 중으로.
func doneQuiet(s *Server, x *Session, ago time.Duration, replied bool) {
	x.mu.Lock()
	x.State, x.Wait, x.Ask, x.Pending, x.StateAt, x.Replied, x.initPending = "idle", nil, nil, nil, time.Now().Add(-ago), replied, false
	x.mu.Unlock()
	s.easy.mu.Lock()
	if c := s.easy.cardLocked(x.ID); c != nil {
		c.DoneAt = time.Now().Add(-ago)
	}
	s.easy.mu.Unlock()
}

func shelved(s *Server, id string) bool {
	it, ok := s.shelf.get(id)
	return ok && it.Status == "archived" && s.get(id) == nil
}

func TestEasyAutoShelf(t *testing.T) {
	s, a := easyStarted(t)
	done := easyChild(t, s, a, "끝난 일")
	fresh := easyChild(t, s, a, "막 끝난 일")
	unreplied := easyChild(t, s, a, "결과 안 넘긴 일")
	waiting := easyChild(t, s, a, "권한 기다림")
	human := easyChild(t, s, a, "사람이 연 세션 흉내")
	// human: 카드도 ReplyTo도 없는 보통 세션으로
	human.mu.Lock()
	human.ReplyTo = ""
	human.mu.Unlock()
	s.easy.mu.Lock()
	keep := s.easy.st.Cards[:0]
	for _, c := range s.easy.st.Cards {
		if c.Ticket != human.ID {
			keep = append(keep, c)
		}
	}
	s.easy.st.Cards = keep
	s.easy.mu.Unlock()

	doneQuiet(s, done, easyShelfIdle+time.Minute, true)
	doneQuiet(s, fresh, 10*time.Minute, true)
	doneQuiet(s, unreplied, time.Hour, false)
	doneQuiet(s, waiting, time.Hour, true)
	waiting.mu.Lock()
	waiting.State, waiting.Wait = "waiting", &Wait{Kind: "permission"}
	waiting.mu.Unlock()
	doneQuiet(s, human, 5*time.Hour, false)

	s.easyShelfOnce(time.Now())
	if !shelved(s, done.ID) {
		t.Fatal("30분 쉰 맡긴 세션이 보관되지 않음")
	}
	for _, x := range []*Session{fresh, unreplied, waiting, human} {
		if shelved(s, x.ID) || s.get(x.ID) == nil {
			t.Fatalf("보관하면 안 되는 세션 %s가 보관됨", x.ID)
		}
	}
	if it, _ := s.shelf.get(done.ID); it.Keep != "transcript" {
		t.Fatalf("자동 보관은 요약 없이(transcript): %q", it.Keep)
	}
	// 카드는 보관함 항목을 가리킨다
	s.easy.mu.Lock()
	v := s.easyViewLocked(s.easy.cardLocked(done.ID))
	s.easy.mu.Unlock()
	if !v.Shelved || v.State != "done" {
		t.Fatalf("보관된 카드 모양 %+v", v)
	}
}

func TestEasyNewChatShelvesOldAndDropsAssistant(t *testing.T) {
	s, a := easyStarted(t)
	idle := easyChild(t, s, a, "쉬는 일")
	busy := easyChild(t, s, a, "도는 일")
	doneQuiet(s, idle, time.Minute, false) // 새 대화 때는 30분·결과 넘김과 상관없이
	busy.mu.Lock()
	busy.State = "working"
	busy.mu.Unlock()
	s.easy.add(easyItem{Role: "assistant", Text: "두 일을 맡겼습니다."})

	if w := easyDo(s, "mac", "POST", "/api/easy/new", ""); w.Code != 200 {
		t.Fatalf("new %d", w.Code)
	}
	if !shelved(s, idle.ID) {
		t.Fatal("새 대화 때 옛 비서가 맡긴 쉬는 세션이 보관되지 않음")
	}
	if s.get(busy.ID) == nil {
		t.Fatal("도는 맡긴 세션이 보관·삭제됨")
	}
	if s.get(a.ID) != nil {
		t.Fatal("끝난 비서 세션이 세션 표에 남음")
	}
	// 대화 기록은 남는다(저장소 「이전 대화」가 쓴다)
	s.easy.mu.Lock()
	found := false
	for _, it := range s.easy.items {
		if it.Role == "assistant" && it.Text == "두 일을 맡겼습니다." {
			found = true
		}
	}
	s.easy.mu.Unlock()
	if !found {
		t.Fatal("옛 대화 줄이 지워짐")
	}
	// 도는 일은 끝난 뒤 30분 지나야(옛 비서 몫이라 결과 넘김은 따지지 않음)
	doneQuiet(s, busy, time.Minute, false)
	s.easyShelfOnce(time.Now())
	if shelved(s, busy.ID) {
		t.Fatal("끝난 지 1분인데 보관됨")
	}
	doneQuiet(s, busy, easyShelfIdle+time.Minute, false)
	s.easyShelfOnce(time.Now())
	if !shelved(s, busy.ID) {
		t.Fatal("옛 비서 일이 30분 뒤에도 보관되지 않음")
	}
}

func TestEasyDropEndedAssistantOnSwitch(t *testing.T) {
	s, a := easyStarted(t)
	// 비서가 죽은 뒤 다음 말에 새로 열면 옛 비서는 세션 표에서 빠진다
	a.mu.Lock()
	a.Exited = true
	a.mu.Unlock()
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"다시"}`); w.Code != 200 {
		t.Fatalf("다시 열기 %d", w.Code)
	}
	if b := s.easyAssistant(); b == nil || b.ID == a.ID {
		t.Fatal("새 비서가 열리지 않음")
	}
	if s.get(a.ID) != nil {
		t.Fatal("죽은 옛 비서 세션이 남음")
	}
}
