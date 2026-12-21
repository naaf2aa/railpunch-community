package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// 이지 알림 「일 하나에 하나」 서버 몫: 작업 세션 알림에만 카드 칸, 마지막 작업 세션 전 끝남은 cardQuiet, 번역
func TestEasyPushCard(t *testing.T) {
	s, a := easyStarted(t)
	req := func(args string) {
		if out, bad := s.mcpCall(a, "railpunch_request", json.RawMessage(args)); bad {
			t.Fatal(out)
		}
	}
	req(`{"prompt":"블로그 글 조사해서 정리","agent":"claude","role":"조사 담당"}`)
	c := s.easy.st.Cards[0]
	req(`{"prompt":"검토","agent":"codex","role":"검토 담당","card":"` + c.Ticket + `"}`)
	first, rev := s.get(c.Ticket), s.get(c.Workers[0].Ticket)
	msg := func(x *Session, title string) pushMsg {
		sn := x.snapshot()
		m := notifyMsg(&sn, title, "")
		s.easyPushCard(&sn, &m)
		return m
	}

	m := msg(rev, "확인 필요")
	if m.Card != c.Ticket || m.CardTitle != "블로그 글 조사해서 정리" || m.CardText != "차장 · 확인할 것이 있습니다" || m.CardQuiet {
		t.Fatalf("확인 필요 카드 칸 %+v", m)
	}
	// 검토 일꾼이 아직 일하는데 첫 일꾼이 끝남 → 소리 없이
	rev.mu.Lock()
	rev.State = "working"
	rev.mu.Unlock()
	doneQuiet(s, first, time.Minute, true)
	if m := msg(first, "답을 마쳤습니다"); m.CardText != "차장 · 맡긴 일을 마쳤습니다" || !m.CardQuiet {
		t.Fatalf("먼저 끝난 일꾼 %+v", m)
	}
	// 마지막 일꾼이 끝남 → 소리 있게
	rev.mu.Lock()
	rev.State = "idle"
	rev.mu.Unlock()
	s.easyOnStop(rev, "검토 끝.")
	m = msg(rev, "답을 마쳤습니다")
	if m.Card != c.Ticket || m.CardQuiet {
		t.Fatalf("마지막 일꾼 %+v", m)
	}
	// 감싼 내용: 언어대로, 일반 세션·비서·발권 알림에는 칸 없음
	in := apnsInner(m, "en")
	if in.Card != c.Ticket || in.CardText != "Porter · Finished the work you handed off" || in.CardTitle != "블로그 글 조사해서 정리" {
		t.Fatalf("감싼 내용 %+v", in)
	}
	if m := msg(rev, "새 티켓 발권"); m.Card != "" {
		t.Fatal("발권 알림에 카드 칸")
	}
	if m := msg(s.get(a.ID), "확인 필요"); m.Card != "" {
		t.Fatal("비서 자신 알림에 카드 칸")
	}
	plain := &Session{ID: "R-9", ReplyTo: "R-1", Project: DefaultID} // 사람이 다른 세션에 맡긴 일반 세션
	if m := msg(plain, "답을 마쳤습니다"); m.Card != "" {
		t.Fatal("일반 세션 알림에 카드 칸")
	}
	b, _ := json.Marshal(apnsInner(msg(plain, "답을 마쳤습니다"), "ko"))
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	if _, ok := raw["card"]; ok {
		t.Fatalf("일반 세션 감싼 내용에 card 칸: %s", b)
	}
}

// 서버 알림 문구는 메뉴바(mac Localizable.xcstrings, 5325553)의 「%@ · …」 값과 같아야 한다(같은 알림을 두 곳이 띄움)
func TestEasyPushTextMatchesMac(t *testing.T) {
	b, err := os.ReadFile("../mac/Resources/Localizable.xcstrings")
	if err != nil {
		t.Skip("mac 문자열 없음")
	}
	var x struct {
		Strings map[string]struct {
			Localizations map[string]struct {
				StringUnit struct{ Value string } `json:"stringUnit"`
			} `json:"localizations"`
		} `json:"strings"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"%@ · 확인할 것이 있습니다", "%@ · 맡긴 일을 마쳤습니다", "차장"} { // 키가 없으면 비교 0건으로 빈 통과가 된다(감사 검토 nit ①)
		if len(x.Strings[k].Localizations) < 6 {
			t.Fatalf("메뉴바 문자열에 %q 번역이 없음", k)
		}
	}
	for _, k := range []string{"확인할 것이 있습니다", "맡긴 일을 마쳤습니다"} {
		for l, v := range x.Strings["%@ · "+k].Localizations {
			if got := "%@ · " + tr(l, k); got != v.StringUnit.Value {
				t.Errorf("%s %s: 서버 %q, 메뉴바 %q", l, k, got, v.StringUnit.Value)
			}
		}
	}
	for l, v := range x.Strings["차장"].Localizations {
		if got := tr(l, "차장"); got != v.StringUnit.Value {
			t.Errorf("%s 차장: 서버 %q, 메뉴바 %q", l, got, v.StringUnit.Value)
		}
	}
}
