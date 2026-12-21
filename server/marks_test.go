package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 1.2.0 프로젝트 종이 색(tint)·티켓 강조(mark): 사람 화면만, 정해진 열쇠만, 끝나고 보관돼도 남음
func TestMarksAndTint(t *testing.T) {
	s, _, to, _, dir := newMsgServer(t)
	s.rtc = &RTC{devices: []rtcDevice{{ID: "phone1", Kind: "app"}, {ID: "web1", Kind: "web"}, {ID: "mac2", Kind: "mac"}, {ID: "old1", Kind: ""}}}
	call := func(h func(w *httptest.ResponseRecorder, actor, body string), actor, body string) int {
		rec := httptest.NewRecorder()
		h(rec, actor, body)
		return rec.Code
	}
	req := func(path, actor, body string, pv map[string]string) *http.Request {
		r := httptest.NewRequest("PATCH", path, strings.NewReader(body))
		if strings.HasPrefix(actor, "device:") {
			r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
		} else if actor != "" {
			r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		}
		for k, v := range pv {
			r.SetPathValue(k, v)
		}
		return r
	}
	mark := func(w *httptest.ResponseRecorder, actor, body string) {
		s.setSessionMark(w, req("/api/sessions/R-02/mark", actor, body, map[string]string{"id": "R-02"}))
	}
	tint := func(w *httptest.ResponseRecorder, actor, body string) {
		s.setProjectTint(w, req("/api/projects/x/tint", actor, body, map[string]string{"id": DefaultID}))
	}

	// 사람 화면: 이 Mac·짝 휴대폰은 됨. 다른 Mac(주인 프록시)·hook·모르는 쪽은 403
	if c := call(mark, "mac", `{"mark":"orange"}`); c != 200 || to.snapshot().Mark != "orange" {
		t.Fatalf("Mac 화면: %d", c)
	}
	if c := call(mark, "device:phone1", `{"mark":"teal"}`); c != 200 || to.snapshot().Mark != "teal" {
		t.Fatalf("휴대폰: %d", c)
	}
	if c := call(mark, "device:web1", `{"mark":"teal"}`); c != 200 {
		t.Fatalf("휴대폰 웹: %d", c)
	}
	// 허용 목록: 다른 Mac·종류 모름(옛 기록)·기기 표에 없음·hook·빈 actor는 403
	for _, a := range []string{"device:mac2", "device:old1", "device:nobody", "hook:R-02", ""} {
		if c := call(mark, a, `{"mark":"navy"}`); c != 403 {
			t.Fatalf("%q가 바꿈: %d", a, c)
		}
	}
	if to.snapshot().Mark != "teal" {
		t.Fatal("거절된 요청이 값을 바꿈")
	}
	// RTC가 없는 서버에서는 device:가 모두 403
	keep := s.rtc
	s.rtc = nil
	if c := call(mark, "device:phone1", `{"mark":"navy"}`); c != 403 {
		t.Fatalf("rtc nil인데 device: 허용: %d", c)
	}
	s.rtc = keep
	// 정해진 열쇠만(tint 열쇠를 mark에, hex, 대문자 모두 400). 빈 값은 지우기
	for _, b := range []string{`{"mark":"yellow"}`, `{"mark":"#ff0000"}`, `{"mark":"Orange"}`, `{}`, `nope`} {
		if c := call(mark, "mac", b); c != 400 {
			t.Fatalf("%s: %d", b, c)
		}
	}
	if c := call(mark, "mac", `{"mark":""}`); c != 200 || to.snapshot().Mark != "" {
		t.Fatal("지우기")
	}
	call(mark, "mac", `{"mark":"ink"}`)
	// 세션 목록 JSON에 실린다
	if b, _ := json.Marshal(to.snapshot()); !strings.Contains(string(b), `"mark":"ink"`) {
		t.Fatal("목록에 mark 없음")
	}
	// 저장 기록·보관 항목에 남고, 다시 열면 이어받는다
	found := false
	for _, rec := range s.records() {
		if rec.ID == "R-02" && rec.Mark == "ink" {
			found = true
		}
	}
	if !found {
		t.Fatal("저장 기록에 mark 없음")
	}
	it := itemFrom(to)
	if it.Mark != "ink" {
		t.Fatal("보관 항목에 mark 없음")
	}
	// 보관한 티켓의 강조 길
	s.shelf = loadShelf(dir)
	s.shelf.mu.Lock()
	s.shelf.items = append(s.shelf.items, it)
	s.shelf.mu.Unlock()
	shelfMark := func(w *httptest.ResponseRecorder, actor, body string) {
		s.setShelfMark(w, req("/api/shelf/R-02/mark", actor, body, map[string]string{"id": "R-02"}))
	}
	if c := call(shelfMark, "mac", `{"mark":"blue"}`); c != 200 {
		t.Fatalf("보관 mark: %d", c)
	}
	if x, _ := s.shelf.get("R-02"); x.Mark != "blue" {
		t.Fatalf("보관 mark 저장: %q", x.Mark)
	}
	if c := call(shelfMark, "hook:R-02", `{"mark":"navy"}`); c != 403 || call(shelfMark, "mac", `{"mark":"pink"}`) != 400 {
		t.Fatal("보관 mark 검사")
	}
	again := &Session{ID: "R-09"}
	inheritShelf(again, it)
	if again.Mark != "ink" {
		t.Fatal("다시 연 세션이 mark를 이어받지 않음")
	}

	// 프로젝트 종이 색
	if c := call(tint, "mac", `{"tint":"lavender"}`); c != 200 {
		t.Fatalf("tint: %d", c)
	}
	for _, b := range []string{`{"tint":"orange"}`, `{"tint":"red"}`} {
		if c := call(tint, "mac", b); c != 400 {
			t.Fatalf("%s: %d", b, c)
		}
	}
	if c := call(tint, "hook:R-02", `{"tint":"sky"}`); c != 403 {
		t.Fatalf("hook이 tint를 바꿈: %d", c)
	}
	reg, err := loadRegistry(dir, dir, dir, dir+"/기본")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range reg.List() {
		if p.ID == DefaultID && p.Tint != "lavender" {
			t.Fatalf("다시 읽은 tint: %q", p.Tint)
		}
	}
	if b, _ := json.Marshal(reg.List()); !strings.Contains(string(b), `"tint":"lavender"`) {
		t.Fatal("프로젝트 목록에 tint 없음")
	}
	if c := call(tint, "mac", `{"tint":""}`); c != 200 {
		t.Fatal("tint 지우기")
	}
}
