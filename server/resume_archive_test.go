package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 서버가 요약 중에 꺼져 shelf.json에 "요약 중"만 남은 항목을 켜질 때 마무리하는지.
func TestResumeArchives(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	state := t.TempDir()
	sh := loadShelf(state)
	sh.items = []ShelfItem{
		{ID: "s1", Ticket: "R-09", Project: "Railpunch", Agent: "zsh", Title: "멈춘 셸", Status: "archived", Keep: "both", Building: true, EndedAt: time.Now()},
		{ID: "s2", Ticket: "R-10", Project: "Railpunch", Agent: "zsh", Title: "끝난 것", Status: "archived", Keep: "both", Summary: "이미 있음", EndedAt: time.Now()},
	}
	s := &Server{shelf: sh, state: state}
	s.resumeArchives()

	a, _ := s.shelf.get("s1")
	if a.Building {
		t.Fatal("멈춘 항목이 여전히 요약 중")
	}
	if a.Error == "" || a.Doc == "" {
		t.Fatalf("셸은 기록이 없으니 오류 문구와 문서가 남아야 함: %+v", a)
	}
	if _, err := os.Stat(a.Doc); err != nil || filepath.Dir(filepath.Dir(a.Doc)) != filepath.Join(home, "Railpunch", "보관") {
		t.Fatalf("보관 문서 위치가 이상함: %s %v", a.Doc, err)
	}
	b, _ := s.shelf.get("s2")
	if b.Summary != "이미 있음" || b.Doc != "" {
		t.Fatalf("끝난 항목을 건드림: %+v", b)
	}
}

// 같은 ID가 둘이면 켜질 때 뒤의 것에 -2를 붙여, 멈춘 쪽이 제대로 마무리되는지(12/4 R-01 두 장).
func TestShelfDedupeThenResume(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	state := t.TempDir()
	first := time.Date(2026, 12, 4, 19, 44, 0, 0, time.Local)
	second := time.Date(2026, 12, 4, 20, 19, 0, 0, time.Local)
	items := []ShelfItem{
		{ID: "R-01", Ticket: "R-01", Project: "Railpunch", Agent: "zsh", Title: "같은 제목", Status: "archived", Keep: "both", Summary: "앞 요약", EndedAt: first},
		{ID: "R-01", Ticket: "R-01", Project: "Railpunch", Agent: "zsh", Title: "같은 제목", Status: "archived", Keep: "both", Building: true, EndedAt: second},
	}
	b, _ := json.Marshal(items)
	_ = os.WriteFile(filepath.Join(state, "shelf.json"), b, 0o600)

	s := &Server{shelf: loadShelf(state), state: state}
	s.resumeArchives()
	a, _ := s.shelf.get("R-01")
	c, ok := s.shelf.get("R-01-2")
	if !ok || c.Building || c.Doc == "" {
		t.Fatalf("뒤의 항목이 나뉘어 마무리되지 않음: %+v", c)
	}
	if a.Summary != "앞 요약" || a.Doc != "" {
		t.Fatalf("앞 항목을 덮어씀: %+v", a)
	}
	if filepath.Base(c.Doc) != "2026-12-04 2019 R-01 같은 제목.md" {
		t.Fatalf("문서 이름에 시각이 없음: %s", c.Doc)
	}
}

// 방지책(12/4 R-02): 셸 화면 기록을 보관 순간 파일로 남겨, 서버가 다시 켜진 뒤에도 그 기록으로 문서를 만들고 파일은 지운다.
func TestResumeUsesPendingOutput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	state := t.TempDir()
	s := &Server{shelf: loadShelf(state), state: state}
	p := s.savePendingOutput("s1", "echo 남겨 둔 화면 기록")
	if p == "" {
		t.Fatal("화면 기록을 남기지 않음")
	}
	s.shelf.items = []ShelfItem{{ID: "s1", Ticket: "R-09", Project: "Railpunch", Agent: "zsh", Title: "셸", Status: "archived", Keep: "transcript", Building: true, OutPath: p, EndedAt: time.Now()}}
	s.resumeArchives()
	a, _ := s.shelf.get("s1")
	b, err := os.ReadFile(a.Doc)
	if err != nil || !strings.Contains(string(b), "남겨 둔 화면 기록") {
		t.Fatalf("다시 켜진 뒤 문서에 화면 기록이 없음: %v %s", err, b)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) || a.OutPath != "" {
		t.Fatal("문서를 쓴 뒤 임시 화면 기록을 지우지 않음")
	}
	if a.public().OutPath != "" {
		t.Fatal("화면 기록 경로가 밖으로 나감")
	}
}

// 방지책: 멈춘 것은 '다시 만들기'로, 실제로 만드는 중이면 거절(409). 꺼질 때는 진행 중인 요약을 기다린다.
func TestRebuildAndWait(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	state := t.TempDir()
	s := &Server{shelf: loadShelf(state), state: state}
	s.shelf.items = []ShelfItem{
		{ID: "s1", Ticket: "R-09", Project: "Railpunch", Agent: "zsh", Title: "멈춤", Status: "archived", Keep: "both", Building: true, EndedAt: time.Now()},
		{ID: "s2", Ticket: "R-10", Project: "Railpunch", Agent: "zsh", Title: "끝남", Status: "archived", Keep: "both", Summary: "있음", EndedAt: time.Now()},
	}
	post := func(id string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/shelf/"+id+"/rebuild", nil)
		r.SetPathValue("id", id)
		r.SetPathValue("act", "rebuild")
		s.shelfAction(w, asActor(r, "mac"))
		return w.Code
	}
	if c := post("s2"); c != 400 {
		t.Fatalf("끝난 것을 다시 만듦: %d", c)
	}
	s.shelf.claim("s1")
	if c := post("s1"); c != 409 {
		t.Fatalf("만드는 중인데 또 만듦: %d", c)
	}
	s.shelf.release("s1")
	if c := post("s1"); c != 200 {
		t.Fatalf("멈춘 것을 다시 만들지 못함: %d", c)
	}
	if !s.shelf.waitBuilds(10 * time.Second) {
		t.Fatal("요약이 끝나기를 기다리지 못함")
	}
	if a, _ := s.shelf.get("s1"); a.Building || a.Doc == "" {
		t.Fatalf("다시 만든 뒤에도 요약 중: %+v", a)
	}
}
func asActor(r *http.Request, actor string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
}
