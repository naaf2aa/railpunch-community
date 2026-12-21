package main

// 이지 객실 「휴대폰 연결」: pair 줄, 같은 카드 겹침 막기, 5대 상한, paired, 첫 입력 한 번 알림, 짝 번호가 기록·입력에 없음.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEasyPairCard(t *testing.T) {
	s, _ := easySrv(t)
	s.rtc = &RTC{devices: []rtcDevice{{ID: "newmac", Kind: "mac"}, {ID: "p0", Kind: "app", Pending: true}}} // Mac·승인 전 기기만: 짝 기기 없음
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"안녕"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	a := s.easyAssistant()
	a.mu.Lock()
	a.initPending = false
	a.mu.Unlock()
	if sn := a.snapshot(); !strings.Contains(sn.Prompt, easyPairHint) {
		t.Fatalf("짝 기기 없는데 첫 입력에 알림 없음: %q", sn.Prompt)
	}
	var m map[string]any
	_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/assistant", "").Body.Bytes(), &m)
	if m["paired"] != false {
		t.Fatalf("paired %v", m["paired"])
	}

	st := func(args string) (string, bool) { return s.mcpCall(a, "railpunch_status", json.RawMessage(args)) }
	if out, bad := st(`{"pair":true}`); bad {
		t.Fatal(out)
	}
	if out, _ := st(`{"pair":true}`); !strings.Contains(out, "이미 떠 있습니다") {
		t.Fatalf("같은 카드 겹침: %s", out)
	}
	n := 0
	s.easy.mu.Lock()
	for _, it := range s.easy.items {
		if it.Role == "system" && it.Code == "pair" {
			n++
		}
	}
	s.easy.mu.Unlock()
	if n != 1 {
		t.Fatalf("pair 줄 %d개", n)
	}

	// 짝을 끝내면 paired true(카드는 「연결됐습니다」)
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "p1", Kind: "app"})
	s.rtc.mu.Unlock()
	m = nil
	_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/today", "").Body.Bytes(), &m)
	if m["paired"] != true {
		t.Fatalf("today paired %v", m["paired"])
	}

	// 5대면 카드를 남기지 않는다
	s.easy.add(easyItem{Role: "user", Text: "하나 더 연결"})
	s.rtc.mu.Lock()
	for _, id := range []string{"p2", "p3", "p4", "p5"} {
		s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: id, Kind: "web"})
	}
	s.rtc.mu.Unlock()
	if out, bad := st(`{"pair":true}`); !bad || !strings.Contains(out, "5대") {
		t.Fatalf("상한에서 카드: %s", out)
	}

	// 대화 기록·비서 입력에 짝 번호가 없다: 이 길은 짝 번호를 만들지도 않는다(번호는 화면이 GET /api/rtc/pairing으로 직접 받음).
	// 만들어 둔 번호가 있어도 기록·비서 입력·도구 답에 실리지 않는다.
	s.rtc.mu.Lock()
	codes := len(s.rtc.codes)
	s.rtc.codes = map[string]time.Time{"482913": time.Now().Add(time.Minute)}
	s.rtc.pairNow = map[bool]pairIssue{false: {code: "482913", short: "482913"}}
	s.rtc.mu.Unlock()
	if codes != 0 {
		t.Fatal("pair 카드가 짝 번호를 만듦")
	}
	s.easy.add(easyItem{Role: "user", Text: "연결해 줘"})
	s.rtc.mu.Lock()
	s.rtc.devices = s.rtc.devices[:3]
	s.rtc.mu.Unlock()
	out, _ := st(`{"pair":true}`)
	b, _ := json.Marshal(s.easy.items)
	if strings.Contains(string(b), "482913") || strings.Contains(out, "482913") || strings.Contains(a.snapshot().Prompt, "482913") {
		t.Fatalf("짝 번호가 기록·도구 답·비서 입력에 실림: %s / %s", b, out)
	}
	s.easy.mu.Lock()
	for _, it := range s.easy.items {
		if it.Code == "pair" && (it.Text != "" || it.Ticket != "") {
			t.Fatalf("pair 줄에 글: %+v", it)
		}
	}
	s.easy.mu.Unlock()
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "p1", Kind: "app"})
	s.rtc.mu.Unlock()

	// 다음 새 비서에는 다시 알리지 않는다(이미 알림), 짝 기기가 있어도 알리지 않는다
	if w := easyDo(s, "mac", "POST", "/api/easy/new", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	s.easy.mu.Lock()
	s.easy.st.PairHint = false // 「아직 안 알림」이어도
	s.easy.mu.Unlock()
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"다시"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if sn := s.easyAssistant().snapshot(); strings.Contains(sn.Prompt, easyPairHint) {
		t.Fatal("짝 기기가 있는데 첫 입력에 알림")
	}
}

func TestEasyPairHintOnce(t *testing.T) {
	s, _ := easySrv(t)
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"첫 말"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if !strings.Contains(s.easyAssistant().snapshot().Prompt, easyPairHint) {
		t.Fatal("첫 비서에 알림 없음")
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/new", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"둘째 말"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if strings.Contains(s.easyAssistant().snapshot().Prompt, easyPairHint) {
		t.Fatal("두 번째 비서에도 알림")
	}
}
