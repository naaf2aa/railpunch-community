package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// 휴지통·보관함에 있는 번호를 새 세션에 다시 주지 않는다(같은 번호면 휴지통 동작이 엉뚱한 항목에 간다).
func TestFreeSessionIDSkipsShelf(t *testing.T) {
	s := &Server{sessions: map[string]*Session{"R-02": {}}, shelf: &shelf{items: []ShelfItem{{ID: "R-03", Status: "trash"}, {ID: "R-04", Status: "archived"}}}}
	cases := map[string]string{"R-05": "R-05", "R-03": "R-05", "R-02": "R-05", "P-01": "P-01"}
	for want, got := range cases {
		if id := s.freeSessionIDLocked(want); id != got {
			t.Errorf("%s → %s, 기대 %s", want, id, got)
		}
	}
	if id := s.freeSessionIDLocked("R-01-R748"); id != "R-01-R748" {
		t.Errorf("겹치지 않는 번호는 그대로: %s", id)
	}
	// S14: 기본 프로젝트 글자(한글)도 번호를 올린다
	s.sessions["기-01"] = &Session{}
	if id := s.freeSessionIDLocked("기-01"); id != "기-02" {
		t.Errorf("한글 글자 번호: %s", id)
	}
	if id := s.freeSessionIDLocked(""); id[:2] != "s-" {
		t.Errorf("빈 번호는 s-시각: %s", id)
	}
}

// 번호를 바꾸면 화면 티켓 번호(meta.id·route.session)도 같이 바뀐다(서버 R-05, 화면 R-01로 갈리던 것).
func TestRenumberMeta(t *testing.T) {
	out := renumberMeta(json.RawMessage(`{"id":"R-01","text":"x","route":{"session":"R-01"},"projectId":"railpunch"}`), "R-01", "R-05")
	var m struct {
		ID    string `json:"id"`
		Text  string `json:"text"`
		Route struct {
			Session string `json:"session"`
		} `json:"route"`
		ProjectID string `json:"projectId"`
	}
	if err := json.Unmarshal(out, &m); err != nil || m.ID != "R-05" || m.Route.Session != "R-05" || m.Text != "x" || m.ProjectID != "railpunch" {
		t.Fatalf("바뀐 meta가 틀림: %s", out)
	}
	if got := string(renumberMeta(json.RawMessage("null"), "R-01", "R-05")); got != "null" {
		t.Fatal("null meta")
	}
	if got := renumberMeta(nil, "R-01", "R-05"); got != nil {
		t.Errorf("빈 meta는 그대로: %s", got)
	}
	if got := string(renumberMeta(json.RawMessage(`{"id":"P-02"}`), "R-01", "R-05")); got != `{"id":"P-02"}` {
		t.Errorf("다른 번호는 건드리지 않음: %s", got)
	}
}

// S14: 번호 없이 온 세션은 프로젝트 글자로 번호를 받는다(기본 프로젝트도). 모르는 프로젝트면 기본 프로젝트 글자.
func TestRegistryLetter(t *testing.T) {
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, dir+"/기본")
	if err != nil {
		t.Fatal(err)
	}
	def := reg.Letter(DefaultID)
	if def == "" || reg.Letter("없는 프로젝트") != def {
		t.Fatalf("기본 프로젝트 글자: %q", def)
	}
}

func TestRenameNullMeta(t *testing.T) {
	x := &Session{Meta: json.RawMessage("null"), Prompt: "요청"}
	if title, req := x.renameTitle("제목"); title != "제목" || req != "요청" {
		t.Fatal("제목 변경")
	}
	if title, _ := x.renameTitle(""); title != "요청" {
		t.Fatal("제목 복원")
	}
}

func TestRenameTitleList(t *testing.T) {
	for _, prompt := range []string{"원문", ""} {
		x := &Session{ID: "R-01", Prompt: prompt, Name: "세션 이름"}
		s := &Server{sessions: map[string]*Session{x.ID: x}}
		for _, title := range []string{"첫 제목", "새 제목", ""} {
			r := httptest.NewRequest("POST", "/api/sessions/R-01/title", strings.NewReader(`{"title":"`+title+`"}`))
			r.SetPathValue("id", x.ID)
			w := httptest.NewRecorder()
			s.setTitle(w, r)
			want := title
			if want == "" {
				want = prompt
			}
			var reply struct{ Title, Request string }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Title != want || reply.Request != prompt {
				t.Fatalf("이름 변경 응답 %s", w.Body)
			}
			x.Name = "나중에 받은 이름"
			b, err := encodeSessions([]Session{x.snapshot()}, true)
			var list []struct {
				Name string
				Meta map[string]string
			}
			if err != nil || json.Unmarshal(b, &list) != nil || len(list) != 1 || list[0].Name != x.Name {
				t.Fatalf("세션 목록 %s (%v)", b, err)
			}
			m := list[0].Meta
			if req, ok := m["request"]; !ok || req != prompt || m["text"] != want {
				t.Fatalf("세션 이름과 티켓 제목 분리 실패 %s", b)
			}
		}
	}
}

func TestMovePreservesTitleAndRequest(t *testing.T) {
	for _, prompt := range []string{"원문", ""} {
		x := &Session{ID: "R-01", Project: "old", Prompt: prompt, Meta: json.RawMessage(`{"projectId":"old","parentId":"R-02"}`)}
		s := &Server{sessions: map[string]*Session{x.ID: x}, projects: &Registry{list: []Project{{ID: "new"}}}}
		x.renameTitle("새 제목")
		for _, title := range []string{"새 제목", ""} {
			want, _ := x.renameTitle(title)
			r := httptest.NewRequest("POST", "/api/sessions/R-01/meta", strings.NewReader(`{"project":"new","meta":{"projectId":"old","text":"이전 제목","request":"이전 요청"}}`))
			r.SetPathValue("id", x.ID)
			w := httptest.NewRecorder()
			s.setMeta(w, r)
			var m map[string]string
			if w.Code != 200 || x.Project != "new" || json.Unmarshal(x.Meta, &m) != nil || m["projectId"] != "new" || m["parentId"] != "R-02" {
				t.Fatalf("프로젝트 이동 실패 %d %s", w.Code, x.Meta)
			}
			if req, ok := m["request"]; !ok || req != prompt || m["text"] != want || requestOf(x) != prompt {
				t.Fatalf("이동 후 제목·원문 불일치 %s", x.Meta)
			}
		}
	}
}

func TestRequestOfEmptyAndMissing(t *testing.T) {
	x := &Session{Prompt: "프롬프트", Meta: json.RawMessage(`{"text":"제목","request":""}`)}
	if got := requestOf(x); got != "" {
		t.Fatalf("빈 원문이 %q로 바뀜", got)
	}
	x.Meta = json.RawMessage(`{"text":"기존 요청"}`)
	if got := requestOf(x); got != "기존 요청" {
		t.Fatalf("request 없는 세션의 원문 %q", got)
	}
}
