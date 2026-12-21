package main

// 중대 결정 관문 켜고 끄기(12/11 사용자 요청 「설정에서 끄고 켤 수 있도록」, 개발총괄 기본값).
// - 스위치 하나: 관문 전체. 프로젝트별 휴대폰 입력 관문(phonegate.go)과는 따로다.
// - 값은 decide.json의 off(없으면 켜짐). decide.json을 못 읽으면(st.bad) 켜짐으로 본다 — 못 읽으면 막는 쪽.
// - 바꾸기는 이 Mac 화면(주 토큰·쿠키, actorOf=="mac")만. 휴대폰·위성 경유(device:)·hook 토큰(auth가 401)·MCP는 막는다.
//   끄기에 관문 통과를 요구하지 않는다(승인 길이 깨졌을 때 교착이 되므로). 끄기에도 관문을 걸지는 다음 판 후보(README).
// - 꺼진 동안 규칙에 걸린 호출은 막지 않고 「관문 꺼짐으로 통과」를 서버 로그·감사 기록에 남긴다.

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

type decideOff struct {
	At time.Time `json:"at"`
	By string    `json:"by"` // 끈 주체(늘 "mac")와 화면(Mac 앱 창·브라우저)
}

// decideGateOff: 지금 관문이 꺼져 있나. 꺼졌으면 그 기록.
func (s *Server) decideGateOff() *decideOff {
	st := s.decideSt()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.bad || st.f.Off == nil {
		return nil
	}
	o := *st.f.Off
	return &o
}

// macClient: 이 Mac 화면이 앱 창인지 브라우저인지(기록용, 화면이 알려 준 값을 두 낱말 가운데 하나로만. UA 원문은 남기지 않는다)
func macClient(client string) string {
	if client == "app" {
		return "Mac 앱 창"
	}
	return "Mac 브라우저"
}

// GET /api/decide/switch → {on, at?, by?}. 이 Mac·짝 기기(휴대폰은 상태 표시만).
func (s *Server) decideSwitchGet(w http.ResponseWriter, r *http.Request) {
	if a := actorOf(r); a != "mac" && !strings.HasPrefix(a, "device:") { // macKeyGet과 같은 판정(보기만)
		http.Error(w, "볼 수 없는 요청입니다", 403)
		return
	}
	out := map[string]any{"on": true}
	if o := s.decideGateOff(); o != nil {
		out["on"], out["at"], out["by"] = false, o.At, o.By
	}
	writeJSON(w, out)
}

// POST /api/decide/switch {on} — 이 Mac 화면만.
func (s *Server) decideSwitchPost(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "중대 결정 확인은 이 Mac 화면에서만 켜고 끌 수 있습니다", 403)
		return
	}
	var in struct {
		On     *bool  `json:"on"`
		Client string `json:"client"` // app | browser(기록용)
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.On == nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	by := "mac · " + macClient(in.Client)
	st := s.decideSt()
	st.mu.Lock()
	if st.bad {
		st.mu.Unlock()
		http.Error(w, "decide.json을 읽지 못해 바꿀 수 없습니다. 중대 결정 확인은 켜진 채입니다.", 503)
		return
	}
	prev := st.f.Off
	was := prev == nil
	if *in.On {
		st.f.Off = nil
	} else if st.f.Off == nil {
		st.f.Off = &decideOff{At: st.now(), By: by}
	}
	err := st.saveLocked()
	if err != nil { // 저장하지 못하면 바꾸기 전 값으로 되돌린다(켜기·끄기 모두, 재시작 뒤와 지금이 다르지 않게 — 검토)
		st.f.Off = prev
	}
	st.mu.Unlock()
	if err != nil {
		http.Error(w, "저장하지 못했습니다", 500)
		return
	}
	if was != *in.On {
		word := map[bool]string{true: "켬", false: "끔"}[*in.On]
		log.Printf("중대 결정 관문 %s (%s)", word, by)
		s.audit.log("mac", "decide.switch", map[bool]string{true: "on", false: "off"}[*in.On], by)
		if !*in.On {
			s.notifyOwner("중대 결정 확인 꺼짐", "되돌리기 어려운 일도 묻지 않고 실행됩니다. Mac 화면의 설정에서 다시 켤 수 있습니다.")
		}
	}
	s.decideSwitchGet(w, r)
}
