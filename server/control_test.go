package main

import "testing"

func TestControl(t *testing.T) {
	s := &Session{subs: map[chan struct{}]struct{}{}}
	s.attach("ws:a", "Mac")
	if !s.owns("ws:a") {
		t.Fatal("처음 붙은 기기가 조작권을 받지 않음")
	}
	s.attach("rtc:p", "iPhone")
	if s.owns("rtc:p") {
		t.Fatal("나중에 붙은 기기가 조작권을 가짐")
	}
	if _, owner, you := s.ctl("rtc:p"); owner != "Mac" || you {
		t.Fatalf("ctl이 틀림: %q %v", owner, you)
	}
	v0, _, _ := s.ctl("ws:a")
	if !s.take("rtc:p") || !s.owns("rtc:p") || s.owns("ws:a") {
		t.Fatal("take가 조작권을 옮기지 않음")
	}
	if v1, owner, _ := s.ctl("ws:a"); v1 == v0 || owner != "iPhone" {
		t.Fatal("take 뒤 바뀜 번호·이름이 틀림")
	}
	if s.take("rtc:x") {
		t.Fatal("보지 않는 기기가 take함")
	}
	// 다시 붙기: 같은 열쇠가 잠깐 둘이었다가 하나가 떠나도 조작권은 그대로
	s.attach("rtc:p", "iPhone")
	s.detach("rtc:p")
	if !s.owns("rtc:p") {
		t.Fatal("다시 붙는 사이 조작권을 잃음")
	}
	// 조작하던 기기가 떠나면 남은 기기가 받는다
	s.detach("rtc:p")
	if !s.owns("ws:a") {
		t.Fatal("남은 기기가 조작권을 받지 않음")
	}
}

// S15(12/5): 같은 Mac의 다른 탭·창(ws: 열쇠끼리)은 새로 연 창이나 글자를 친 창이 바로 가져온다. 휴대폰(rtc:)에서는 가져오지 않는다.
func TestControlSameMac(t *testing.T) {
	s := &Session{subs: map[chan struct{}]struct{}{}}
	s.attach("ws:hidden", "Mac") // 뒤에 숨은 탭이 먼저 열려 있음
	s.attach("ws:front", "Mac")  // 지금 보는 창
	if !s.owns("ws:front") {
		t.Fatal("새로 연 Mac 창이 같은 Mac의 숨은 탭에 막힘(사용자가 본 버그)")
	}
	if _, _, you := s.ctl("ws:front"); !you {
		t.Fatal("지금 보는 창이 흐려짐")
	}
	// 숨은 탭으로 돌아가 글자를 치면 그 탭이 가져온다
	if !s.takeSameMac("ws:hidden") || !s.owns("ws:hidden") {
		t.Fatal("같은 Mac 창에서 친 글자가 조작권을 가져오지 않음")
	}
	// 휴대폰이 조작 중이면 Mac 창은 저절로 가져오지 않는다(새로 열어도, 쳐도)
	s.attach("rtc:phone", "iPhone")
	s.take("rtc:phone")
	s.attach("ws:third", "Mac")
	if s.owns("ws:third") || s.takeSameMac("ws:front") {
		t.Fatal("휴대폰 조작을 Mac 창이 저절로 빼앗음")
	}
	// 휴대폰은 Mac 창을 저절로 빼앗지 않는다
	s2 := &Session{subs: map[chan struct{}]struct{}{}}
	s2.attach("ws:a", "Mac")
	s2.attach("rtc:p", "iPhone")
	if s2.owns("rtc:p") || s2.takeSameMac("rtc:p") {
		t.Fatal("휴대폰이 Mac 조작을 저절로 가져감")
	}
}
