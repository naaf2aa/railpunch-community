package main

// 1.4.1 이지 「새 대화」와 「끝난 것 같음」(사용자 12/13 밤): POST /api/easy/new는 지금 비서를 끝내고 대화에 new-chat 경계를 남긴다.
// 맡긴 작업 세션은 끊지 않고, 그 일이 새 대화 뒤에 끝나면 카드 줄이 새 대화에 한 번 다시 올라온다(새 비서 입력으로는 넣지 않음).
// settled는 비서가 답을 마치고 쉬며 열린 것·도는 맡긴 일이 없을 때 그 마지막 비서 말의 seq다.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type easyGetOut struct {
	Items   []easyItem `json:"items"`
	Settled int64      `json:"settled"`
}

func easyRead(t *testing.T, s *Server) easyGetOut {
	t.Helper()
	w := easyDo(s, "mac", "GET", "/api/easy/assistant", "")
	if w.Code != 200 {
		t.Fatalf("assistant %d %s", w.Code, w.Body)
	}
	var o easyGetOut
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	return o
}

// idleFor: 비서를 쉬는 중으로, 쉬기 시작한 때를 d 전으로.
func idleFor(a *Session, d time.Duration) {
	a.mu.Lock()
	a.State, a.Wait, a.Ask, a.StateAt = "idle", nil, nil, time.Now().Add(-d)
	a.mu.Unlock()
}

func TestEasySettled(t *testing.T) {
	s, a := easyStarted(t)
	if o := easyRead(t, s); o.Settled != 0 {
		t.Fatalf("사람 말이 마지막인데 settled %d", o.Settled)
	}
	last := s.easy.add(easyItem{Role: "assistant", Text: "다 했습니다."})
	idleFor(a, time.Second)
	if o := easyRead(t, s); o.Settled != 0 {
		t.Fatalf("쉰 지 1초인데 settled %d(깜빡임 막기 easySettleQuiet)", o.Settled)
	}
	idleFor(a, easySettleQuiet+time.Second)
	if o := easyRead(t, s); o.Settled != last.Seq {
		t.Fatalf("끝난 것 같음 settled %d, 바람 %d", o.Settled, last.Seq)
	}

	// 일하는 중·대기 창·열린 결정·도는 맡긴 일이면 0
	a.mu.Lock()
	a.State = "working"
	a.mu.Unlock()
	if o := easyRead(t, s); o.Settled != 0 {
		t.Fatal("일하는 중인데 settled")
	}
	idleFor(a, time.Minute)
	a.mu.Lock()
	a.Wait = &Wait{Kind: "permission"}
	a.mu.Unlock()
	if o := easyRead(t, s); o.Settled != 0 {
		t.Fatal("대기 창이 있는데 settled")
	}
	idleFor(a, time.Minute)
	s.easy.mu.Lock()
	s.easy.st.Asks = append(s.easy.st.Asks, &easyAsk{ID: "ask-t", State: "open", At: time.Now()})
	s.easy.mu.Unlock()
	if o := easyRead(t, s); o.Settled != 0 {
		t.Fatal("열린 비서 결정이 있는데 settled")
	}
	s.easy.mu.Lock()
	s.easy.st.Asks[len(s.easy.st.Asks)-1].State = "answered"
	s.easy.mu.Unlock()
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"RSS 고치기","agent":"claude"}`)); bad {
		t.Fatal(out)
	}
	idleFor(a, time.Minute)
	if o := easyRead(t, s); o.Settled != 0 {
		t.Fatal("맡긴 일이 도는 중인데 settled")
	}
}

func TestEasyNewChat(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(`{"prompt":"RSS 고치기","agent":"claude"}`)); bad {
		t.Fatal(out)
	}
	ticket := s.easy.st.Cards[0].Ticket
	child := s.get(ticket)
	s.easy.add(easyItem{Role: "assistant", Text: "RSS를 맡겼습니다."})
	s.easy.mu.Lock()
	s.easy.st.Asks = append(s.easy.st.Asks, &easyAsk{ID: "ask-old", State: "open", At: time.Now()})
	s.easy.mu.Unlock()

	// 휴대폰은 본인 확인 관문을 거친다(말하기와 같은 판정): 짝 없는 기기는 막힘
	if w := easyDo(s, "", "POST", "/api/easy/new", ""); w.Code == 200 {
		t.Fatal("누구인지 모르는 요청이 새 대화를 엶")
	}
	w := easyDo(s, "mac", "POST", "/api/easy/new", "")
	if w.Code != 200 {
		t.Fatalf("new %d %s", w.Code, w.Body)
	}
	var res struct {
		OK      bool  `json:"ok"`
		Seq     int64 `json:"seq"`
		Running int   `json:"running"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if !res.OK || res.Running != 1 || res.Seq == 0 {
		t.Fatalf("응답 %s", w.Body)
	}
	if sn := a.snapshot(); !sn.Ended {
		t.Fatal("옛 비서가 끝나지 않음")
	}
	if s.easyAssistant() != nil || s.easy.st.Assistant != "" {
		t.Fatal("비서 자리가 비지 않음")
	}
	if sn := child.snapshot(); sn.Ended || sn.Exited {
		t.Fatal("맡긴 작업 세션이 끊김")
	}
	if d := s.easy.askLocked("ask-old"); d == nil || d.State != "replaced" {
		t.Fatalf("열린 결정이 닫히지 않음: %+v", d)
	}

	// 대화는 경계부터: 옛 말은 안 보이고 new-chat 줄이 첫 줄
	o := easyRead(t, s)
	if len(o.Items) != 1 || o.Items[0].Code != "new-chat" || o.Settled != 0 {
		t.Fatalf("새 대화 items %+v settled %d", o.Items, o.Settled)
	}

	// 다음 말: 새 비서는 「다시 시작함」이 아니고 지난 대화를 넘기지 않는다
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"새 질문"}`); w.Code != 200 {
		t.Fatalf("새 비서 %d", w.Code)
	}
	b := s.easyAssistant()
	if b == nil || b.ID == a.ID {
		t.Fatal("새 비서가 열리지 않음")
	}
	if p := b.snapshot().Prompt; strings.Contains(p, "RSS를 맡겼습니다") || strings.Contains(p, "다시 시작") {
		t.Fatalf("새 비서 첫 입력에 지난 대화: %q", p)
	}
	for _, it := range easyRead(t, s).Items {
		if it.Code == "restarted" {
			t.Fatal("새 대화 뒤 restarted 줄")
		}
	}

	// 옛 비서가 맡긴 일이 끝나면: 카드 끝남이 적히고, 카드 줄이 새 대화에 한 번 올라온다. 새 비서 입력·대화 말로는 넣지 않는다
	before := len(b.snapshot().Pending)
	s.easyOnStop(child, "RSS 피드를 고쳤습니다. 시험도 통과.")
	s.easyOnStop(child, "RSS 피드를 고쳤습니다. 시험도 통과.")
	cards := 0
	for _, it := range easyRead(t, s).Items {
		if it.Role == "card" && it.Ticket == ticket {
			cards++
		}
		if it.Role == "assistant" {
			t.Fatal("맡긴 일 결과가 비서 말로 들어감")
		}
	}
	if cards != 1 {
		t.Fatalf("새 대화의 카드 줄 %d개(1개여야)", cards)
	}
	if c := s.easy.cardLocked(ticket); c == nil || c.DoneAt.IsZero() || !strings.HasPrefix(c.DoneText, "RSS 피드를 고쳤습니다") {
		t.Fatalf("카드 끝남 %+v", c)
	}
	if len(b.snapshot().Pending) != before {
		t.Fatal("맡긴 일 결과가 새 비서 입력 줄에 들어감")
	}
}
