package main

import (
	"errors"
	"math/rand/v2"
	"regexp"
	"unicode"
	"unicode/utf8"
)

// 세션 id 규칙 한 곳(1.2.0, 12/9 기획 「규칙이 두 곳에 있으면 어긋난다」).
// 서버가 만드는 id: 화면이 고른 번호(「R-05」·「기-01」·「R-09-R25」 꼴, 프로젝트 글자는 한글일 수 있음 — ticketNum),
// 겹치면 freeSessionIDLocked가 「글자-번호」로 다시 매기거나 「s-<나노초>」. 새 세션도 이 규칙 밖 id는 받지 않고 자동 번호로 바꾼다.
// 다른 Mac 길(⑧ 보내기, ⑦ 휴대폰 경유 「<mac>/<sid>」, 다리 웹소켓)은 이 함수로만 sid를 본다.
var sessionIDRe = regexp.MustCompile(`^[\p{L}\p{N}_-]+$`)

const sessionIDMax = 64 // 글자 수

func sessionIDOK(id string) bool {
	n := utf8.RuneCountInString(id)
	return n >= 1 && n <= sessionIDMax && utf8.ValidString(id) && sessionIDRe.MatchString(id)
}

// 새로 파생하는 주소만 줄인다. parentId·replyTo·reopenOf에는 원래 주소를 그대로 쓴다.
// PA-01 등 두 글자 프로젝트도 파생 번호에는 첫 글자만 쓴다. 옛 넘기기(R-H123)·계획(P123-A)도 받는다.
var rootNumber = regexp.MustCompile(`^[\p{L}\p{N}]+-H?([0-9]+)(?:-|$)`)
var planNumber = regexp.MustCompile(`^P([0-9]+)-[AB](?:-|$)`)

func derivedRoot(parent string) string {
	first, _ := utf8.DecodeRuneInString(parent)
	if !unicode.IsLetter(first) && !unicode.IsNumber(first) {
		first = 'S'
	}
	n := "01" // 번호가 없는 옛 사용자 지정 주소
	if m := rootNumber.FindStringSubmatch(parent); m != nil {
		n = m[1]
	} else if m := planNumber.FindStringSubmatch(parent); m != nil {
		n = m[1]
	}
	if len(n) > sessionIDMax-7 { // 첫 글자, 붙임표 둘, 코드 네 자리
		n = "01"
	}
	return string(first) + "-" + n
}

const codeChars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
const codeBase = len(codeChars)
const codeCount = codeBase * codeBase * codeBase * codeBase

// 번호를 고르는 동안 s.mu를 잡고, 보관함은 한 번만 훑는다. 옛 표에는 화면 번호와 서버 ID가 다른 것도 있다.
func (s *Server) usedSessionIDsLocked() map[string]bool {
	used := make(map[string]bool, len(s.sessions)+len(s.reserved))
	for id := range s.reserved {
		used[id] = true
	}
	for id, sess := range s.sessions {
		used[id] = true
		if sess == nil {
			continue
		}
		sess.mu.Lock()
		for _, id := range sess.TaskLife.History {
			used[id] = true
		}
		// 넘겨준 세션 번호도 다시 쓰지 않는다(계보 판정이 번호로 이어진다, 감사 검토 ①)
		if f := sess.TaskLife.ContinuedFrom; f != "" {
			used[f] = true
		}
		if f := sess.handoff.Source; f != "" {
			used[f] = true
		}
		if len(sess.Meta) != 0 {
			ticket, _ := ticketOf(sess)
			used[ticket] = true
		}
		sess.mu.Unlock()
	}
	if s.shelf != nil {
		s.shelf.mu.Lock()
		for i := range s.shelf.items {
			it := &s.shelf.items[i]
			used[it.ID], used[it.Ticket] = true, true
		}
		s.shelf.mu.Unlock()
	}
	return used
}

func (s *Server) reserveLocked(id string) {
	if s.reserved == nil {
		s.reserved = make(map[string]bool)
	}
	s.reserved[id] = true
}

func (s *Server) unreserve(id string) {
	s.mu.Lock()
	delete(s.reserved, id)
	s.mu.Unlock()
}

func (s *Server) reserveSessionID(want string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.freeSessionIDLocked(want)
	s.reserveLocked(id)
	return id
}

// 코드는 36진수 네 자리. 임의 위치에서 시작해 한 바퀴만 탐색하고, 전부 차도 주소를 늘리지 않는다.
func (s *Server) reserveDerivedID(parent string) (string, error) {
	return s.reserveDerivedFrom(parent, rand.IntN(codeCount))
}

func (s *Server) reserveDerivedFrom(parent string, start int) (string, error) {
	prefix := derivedRoot(parent) + "-"
	s.mu.Lock()
	defer s.mu.Unlock()
	used := s.usedSessionIDsLocked()
	for i := range codeCount {
		n := (start + i) % codeCount
		var code [4]byte
		for j := len(code) - 1; j >= 0; j-- {
			code[j] = codeChars[n%codeBase]
			n /= codeBase
		}
		id := prefix + string(code[:])
		if id != parent && !used[id] {
			s.reserveLocked(id)
			return id, nil
		}
	}
	return "", errors.New("이 세션에서 쓸 수 있는 네 자리 코드가 모두 찼습니다")
}
