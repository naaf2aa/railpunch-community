package main

// 조작권(12/5 사용자 결정): 한 세션을 여러 기기(Mac 웹·모바일 웹·iPhone 앱)가 같이 볼 때 터미널 크기는 하나뿐이다.
// 예전에는 마지막으로 크기를 보낸 기기에 맞춰져, 다른 기기는 다른 폭으로 그린 출력을 받아 글자가 흩어졌다.
// 이제 세션마다 '조작하는 기기' 하나만 크기를 바꾸고 입력한다. 다른 기기는 화면을 흐리게 하고
// "현재 ○○에서 조작 중."과 "여기에서 조작하기"(take)를 보인다.
//
//   - 보는 기기(viewer) 열쇠: Mac 웹(웹소켓)은 탭마다 "ws:<탭 id>", 데이터 채널은 기기마다 "rtc:<기기 id>".
//   - 처음 붙은 기기, 또는 조작하던 기기가 모두 떠난 뒤 남은 기기 가운데 가장 최근에 붙은 기기가 조작권을 받는다.
//   - 조작권이 바뀌면 ctlVer를 올리고 구독 채널을 깨운다. 출력을 보내는 고리가 바뀐 것을 보고 각 기기에 알린다.
//   - 서버 자신(훅 답, MCP send, API 답 단추)이 쓰는 입력은 조작권과 상관없다.
//   - 같은 Mac 안(ws: 열쇠끼리)은 자동으로 넘긴다(12/5 S15). 탭·창마다 열쇠가 달라서, 뒤에 숨은 탭이나 다른 창(브라우저 탭과
//     Mac 앱 창)이 먼저 붙어 있으면 지금 보는 창이 "Mac에서 조작 중"으로 흐려졌다. 숨은 탭은 연결을 끊지 않아 계속 쥐었다.
//     이제 Mac 창이 새로 붙거나 그 창에서 글자를 치면, 조작자가 같은 Mac(ws:)일 때 바로 가져온다.
//     다른 기기(rtc:, 휴대폰)가 조작 중이면 예전처럼 "여기에서 조작하기"로만 가져온다.

import (
	"strings"
	"time"
)

// sameMac: 두 열쇠가 모두 이 Mac의 웹 화면(웹소켓)인가.
func sameMac(a, b string) bool { return strings.HasPrefix(a, "ws:") && strings.HasPrefix(b, "ws:") }

type viewerInfo struct {
	label string
	n     int // 같은 열쇠로 붙은 수(다시 붙을 때 잠깐 둘이 된다)
	at    time.Time
}

// wakeLocked: 잠금을 잡은 채 부른다. 출력 고리들을 깨운다.
func (s *Session) wakeLocked() {
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Session) setOwnerLocked(key string) {
	if s.ctlKey == key {
		return
	}
	s.ctlKey = key
	s.ctlVer++
	s.wakeLocked()
}

// attach: 기기가 이 세션을 보기 시작했다. 조작하는 기기가 없으면 이 기기가 맡는다.
func (s *Session) attach(key, label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewers == nil {
		s.viewers = map[string]*viewerInfo{}
	}
	v := s.viewers[key]
	if v == nil {
		v = &viewerInfo{}
		s.viewers[key] = v
	}
	v.n++
	v.label = label
	v.at = time.Now()
	if s.ctlKey == "" || s.viewers[s.ctlKey] == nil || sameMac(key, s.ctlKey) {
		s.setOwnerLocked(key) // 같은 Mac의 다른 탭·창이 쥐고 있으면 새로 연 창이 가져온다
	}
}

// takeSameMac: 조작하지 않는 Mac 창에서 글자를 쳤다. 조작자가 같은 Mac의 다른 탭·창이면 가져오고 true.
func (s *Session) takeSameMac(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewers[key] == nil || !sameMac(key, s.ctlKey) {
		return false
	}
	s.setOwnerLocked(key)
	return true
}

// detach: 기기가 떠났다. 조작하던 기기면 남은 기기 가운데 가장 최근에 붙은 기기에 넘긴다.
func (s *Session) detach(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.viewers[key]
	if v == nil {
		return
	}
	if v.n--; v.n > 0 {
		return
	}
	delete(s.viewers, key)
	if s.ctlKey != key {
		return
	}
	next, at := "", time.Time{}
	for k, o := range s.viewers {
		if o.at.After(at) {
			next, at = k, o.at
		}
	}
	s.setOwnerLocked(next)
}

// take: "여기에서 조작하기". 보고 있는 기기만 가져올 수 있다.
func (s *Session) take(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewers[key] == nil {
		return false
	}
	s.setOwnerLocked(key)
	return true
}

// owns: 이 기기가 크기를 바꾸고 입력할 수 있나.
func (s *Session) owns(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ctlKey == "" || s.ctlKey == key
}

// ctl: 지금 조작권 상태(바뀜 번호, 조작하는 기기 이름, 이 기기인가).
func (s *Session) ctl(key string) (int64, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	label := ""
	if v := s.viewers[s.ctlKey]; v != nil {
		label = v.label
	}
	return s.ctlVer, label, s.ctlKey == "" || s.ctlKey == key
}
