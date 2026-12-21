package main

// 프로젝트 색(tint)·티켓 강조(mark) 저장(1.2.0, 12/8 사용자 결정).
//   - 값은 hex가 아니라 이름 열쇠: 팔레트(색 값)는 화면이 정하고 나중에 바꿀 수 있다. 빈 값 = 없음(지우기).
//   - 바꾸는 길은 사람 화면만: 이 Mac 화면(주 토큰)과 짝 맺은 휴대폰. hook 토큰·MCP는 못 바꾼다(에이전트가 자기 티켓을 강조하지 못하게).
//     다른 Mac(주인)이 프록시로 부르는 일꾼 세션 강조는 1.2.x라 지금은 거절한다.
//   - 세션 mark는 끝나고 보관돼도 남는다(보관 항목에 복사, 다시 열면 이어받음).
//   - 노선 동그라미 색 color(hex, projects.go)와는 따로다.

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// 열쇠 목록은 여기 한 곳뿐(DESIGN.md 「프로젝트 종이 색과 티켓 강조」, 검토 12/8). 색 값(hex)은 화면이 정한다.
var (
	tintKeys = []string{"yellow", "sky", "pink", "mint", "lavender"} // 프로젝트 종이 색
	markKeys = []string{"orange", "teal", "blue", "navy", "ink"}     // 티켓 강조
)

func validMark(k string) bool { return slices.Contains(markKeys, k) }

// screenActor: 요청한 쪽 허용 목록(marks·git이 같이 쓴다). 이 Mac 화면(mac), 짝 맺은 기기 중 종류가 web(휴대폰 브라우저)·
// app(iPhone·iPad 앱)인 것. allowMaster면 승인된 kind mac 기기(= 이 Mac의 주인, 일꾼에는 하나뿐)의 프록시도.
// 종류 모름(옛 기록)·기기 표에 없음·승인 전·RTC 없음·hook·모르는 쪽은 403. 거절이면 까닭 문구를 준다.
func (s *Server) screenActor(r *http.Request, allowMaster bool) (bool, string) {
	a := actorOf(r)
	if a == "mac" {
		return true, ""
	}
	if id, ok := strings.CutPrefix(a, "device:"); ok && s.rtc != nil {
		s.rtc.mu.Lock()
		d := s.rtc.device(id)
		var kind string
		var pending bool
		if d != nil {
			kind, pending = d.Kind, d.Pending
		}
		s.rtc.mu.Unlock()
		switch {
		case kind == "web" || kind == "app":
			return true, ""
		case kind == "mac" && allowMaster && !pending: // 「kind mac = 주인」은 일꾼에 kind mac 기기가 하나뿐이라는 불변식(workerBlocked)에 기댄다. 여러 주인(1.2.x)이 되면 주인 id를 직접 비교할 것
			return true, ""
		case kind == "mac":
			return false, "다른 Mac에서는 아직 바꿀 수 없습니다"
		}
	}
	return false, "사람 화면(이 Mac·짝 맺은 휴대폰)에서만 할 수 있습니다"
}

// humanScreen: 세션 강조·프로젝트 종이 색. 다른 Mac(kind mac, 1.2.x)은 받지 않는다.
func (s *Server) humanScreen(w http.ResponseWriter, r *http.Request) bool {
	ok, why := s.screenActor(r, false)
	if !ok {
		http.Error(w, why, 403)
	}
	return ok
}

// readMark: {"<field>": "열쇠"} 본문을 읽고 검사한다. 빈 값은 지우기.
func readMark(w http.ResponseWriter, r *http.Request, field string, keys []string) (string, bool) {
	var in map[string]string
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return "", false
	}
	v, ok := in[field]
	if !ok {
		http.Error(w, field+" 칸이 없습니다", 400)
		return "", false
	}
	if v != "" && !slices.Contains(keys, v) {
		http.Error(w, field+"는 "+strings.Join(keys, ", ")+" 중 하나이거나 빈 값입니다", 400)
		return "", false
	}
	return v, true
}

// PATCH /api/sessions/{id}/mark {mark}
func (s *Server) setSessionMark(w http.ResponseWriter, r *http.Request) {
	if !s.humanScreen(w, r) {
		return
	}
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	v, ok := readMark(w, r, "mark", markKeys)
	if !ok {
		return
	}
	sess.mu.Lock()
	sess.Mark = v
	sess.mu.Unlock()
	s.audit.log(actorOf(r), "mark", sess.ID, v)
	writeJSON(w, map[string]any{"ok": true, "mark": v})
}

// PATCH /api/shelf/{id}/mark {mark}: 보관한 티켓의 강조
func (s *Server) setShelfMark(w http.ResponseWriter, r *http.Request) {
	if !s.humanScreen(w, r) {
		return
	}
	id := r.PathValue("id")
	if _, ok := s.shelf.get(id); !ok {
		http.Error(w, "보관함에 없는 항목입니다", 404)
		return
	}
	v, ok := readMark(w, r, "mark", markKeys)
	if !ok {
		return
	}
	s.shelf.update(id, func(x *ShelfItem) { x.Mark = v })
	s.audit.log(actorOf(r), "mark", id, v)
	writeJSON(w, map[string]any{"ok": true, "mark": v})
}

// PATCH /api/projects/{id}/tint {tint}
func (s *Server) setProjectTint(w http.ResponseWriter, r *http.Request) {
	if !s.humanScreen(w, r) {
		return
	}
	v, ok := readMark(w, r, "tint", tintKeys)
	if !ok {
		return
	}
	if err := s.projects.SetTint(r.PathValue("id"), v); err != nil {
		http.Error(w, err.Error(), 404)
		return
	}
	s.audit.log(actorOf(r), "project-tint", r.PathValue("id"), v)
	writeJSON(w, map[string]any{"ok": true, "tint": v})
}
