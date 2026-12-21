package main

// 12/13 첫 이지 시험(설계 문서)에서 걸린 것:
// ① 같은 말이 두 번 들어감(첫 지시문 대기 중 다시 보냄) ② 비서가 직접 한 일에 카드가 없음 ③ 맡긴 세션이 일회성 일을 위키 결정으로 남김 ④ 화면 확인.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEasyNoDoubleDelivery(t *testing.T) {
	s, _ := easySrv(t)
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"레포트 써줘"}`); w.Code != 200 {
		t.Fatalf("첫 말 %d", w.Code)
	}
	a := s.easyAssistant() // 가짜 터미널: 첫 지시문이 아직 대기 중(initPending)
	send := func(text string) string {
		w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"`+text+`"}`)
		if w.Code != 200 {
			t.Fatalf("말 %d %s", w.Code, w.Body)
		}
		var o struct{ Hold string }
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		return o.Hold
	}
	if h := send("레포트 써줘"); h != "dup" {
		t.Fatalf("첫 지시문과 같은 말 hold=%q", h)
	}
	if n := len(a.snapshot().Pending); n != 0 {
		t.Fatalf("같은 말이 줄에 섬 %d", n)
	}
	if h := send("검토도 맡겨줘"); h != "init" {
		t.Fatalf("다른 말 hold=%q", h)
	}
	if h := send("검토도 맡겨줘"); h != "dup" {
		t.Fatalf("줄에 선 말과 같은 말 hold=%q", h)
	}
	if n := len(a.snapshot().Pending); n != 1 {
		t.Fatalf("줄 %d개(1개여야)", n)
	}
	users := 0
	for _, it := range easyRead(t, s).Items {
		if it.Role == "user" {
			users++
		}
	}
	if users != 2 {
		t.Fatalf("대화의 사람 말 %d줄(2줄이어야)", users)
	}
}

func TestEasySelfCard(t *testing.T) {
	s, a := easyStarted(t)
	call := func(args string) string {
		out, bad := s.mcpCall(a, "railpunch_status", json.RawMessage(args))
		if bad {
			t.Fatal(out)
		}
		return out
	}
	call(`{"ticket":"self","title":"웹디자인 캔버스","steps":["그리기","확인"],"step":0}`)
	call(`{"ticket":"self","step":1}`)
	var self []*easyCard
	s.easy.mu.Lock()
	for _, c := range s.easy.st.Cards {
		if c.Self {
			self = append(self, c)
		}
	}
	s.easy.mu.Unlock()
	if len(self) != 1 || self[0].Owner != a.ID || self[0].Title != "웹디자인 캔버스" || self[0].Status.Step != 1 {
		t.Fatalf("직접 카드 %+v", self)
	}
	ticket := self[0].Ticket
	a.mu.Lock()
	a.State = "working"
	a.Outputs = []Output{{Kind: "artifact", URL: "https://claude.ai/artifact/selfMade01", At: time.Now()}}
	a.mu.Unlock()
	s.easy.mu.Lock()
	v := s.easyViewLocked(self[0])
	inChat := s.easy.cardInChatLocked(ticket)
	s.easy.mu.Unlock()
	if !v.Self || v.Session != a.ID || v.State != "working" || !inChat {
		t.Fatalf("하는 중 카드 %+v (대화에 있음 %v)", v, inChat)
	}
	if s.easyBusyCardsLocked() == 0 {
		t.Fatal("하는 중 직접 카드가 「끝난 것 같음」을 막지 않음")
	}

	// 차례가 끝나면 서버가 닫고, 그동안 생긴 산출물을 카드에 옮긴다
	a.mu.Lock()
	a.State = "idle"
	a.mu.Unlock()
	s.easyOnStop(a, "캔버스를 만들었습니다. 비공개입니다.")
	s.easy.mu.Lock()
	v = s.easyViewLocked(self[0])
	outs := len(self[0].Outputs)
	s.easy.mu.Unlock()
	if v.State != "done" || !strings.HasPrefix(v.Summary, "캔버스를 만들었습니다") || outs != 1 {
		t.Fatalf("끝난 직접 카드 %+v outs=%d", v, outs)
	}
	if o := storeOuts(t, s, "?kind=artifact"); len(o) != 1 || o[0].Ticket != ticket {
		t.Fatalf("직접 만든 아티팩트가 결과물에 없음 %+v", o)
	}
	// 다음 직접 일은 새 카드
	call(`{"ticket":"self","title":"두 번째"}`)
	n := 0
	s.easy.mu.Lock()
	for _, c := range s.easy.st.Cards {
		if c.Self {
			n++
		}
	}
	s.easy.mu.Unlock()
	if n != 2 {
		t.Fatalf("직접 카드 %d개(2개여야)", n)
	}
}

func TestEasyWorkWikiOnlyNotes(t *testing.T) {
	s, a := easyStarted(t)
	child := easyChild(t, s, a, "레포트")
	for _, x := range []*Session{child, a} {
		out, bad := s.wikiCall(x, "railpunch_wiki_write", json.RawMessage(`{"title":"결정/별 헤는 밤 레포트 작성 기준","body":"x"}`))
		if !bad || !strings.Contains(out, "노트/") {
			t.Fatalf("%s 위키 결정 쓰기가 막히지 않음: %q", x.ID, out)
		}
		if out, _ := s.wikiCall(x, "railpunch_wiki_write", json.RawMessage(`{"title":"노트/레포트 메모","body":"x"}`)); strings.Contains(out, "이지 모드 일은") {
			t.Fatalf("노트/ 쓰기까지 막힘: %q", out)
		}
	}
	for _, line := range []string{`ticket "self"`, "화면 캡처로 확인", "위키에 쓰지 말 것", "내부 사정"} {
		if !strings.Contains(easyAssistantPrompt, line) {
			t.Fatalf("비서 지시문에 %q 없음", line)
		}
	}
}
