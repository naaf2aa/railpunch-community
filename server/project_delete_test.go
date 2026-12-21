package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func delReq(s *Server, actor, id string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("DELETE", "/api/projects/"+id, nil)
	r.SetPathValue("id", id)
	if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	s.deleteProject(w, r)
	return w
}

// 프로젝트 지우기(1.2.0): 이 Mac 화면만, 기본 400, 살아 있는 세션 409, deletedAt만 남기고 목록·새 세션에서 빠짐, 글자·id 다시 안 줌
func TestProjectDelete(t *testing.T) {
	base := t.TempDir()
	reg, err := loadRegistry(base, base, base, filepath.Join(base, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "app")
	_ = os.MkdirAll(dir, 0o700)
	p, err := reg.Create(newProject{Name: "app", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	live := &Session{ID: p.Letter + "-01", Project: p.ID}
	s := &Server{sessions: map[string]*Session{live.ID: live}, projects: reg}

	for _, a := range []string{"", "device:d1", "session:R-1"} {
		if w := delReq(s, a, p.ID); w.Code != 403 || !strings.Contains(w.Body.String(), "mac-only") {
			t.Fatalf("%q: %d %s", a, w.Code, w.Body)
		}
	}
	if w := delReq(s, "mac", DefaultID); w.Code != 400 || !strings.Contains(w.Body.String(), `"default"`) {
		t.Fatalf("기본: %d %s", w.Code, w.Body)
	}
	if w := delReq(s, "mac", p.ID); w.Code != 409 || !strings.Contains(w.Body.String(), "has-sessions") || !strings.Contains(w.Body.String(), live.ID) {
		t.Fatalf("살아 있는 세션: %d %s", w.Code, w.Body)
	}
	live.mu.Lock()
	live.Exited = true
	live.mu.Unlock()
	w := delReq(s, "mac", p.ID)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "deletedAt") {
		t.Fatalf("지우기: %d %s", w.Code, w.Body)
	}
	if w := delReq(s, "mac", p.ID); w.Code != 404 || !strings.Contains(w.Body.String(), "not-found") {
		t.Fatalf("두 번째: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("폴더는 그대로여야 함")
	}
	for _, q := range reg.List() {
		if q.ID == p.ID {
			t.Fatal("목록에 남음")
		}
	}
	if d := reg.Deleted(); len(d) != 1 || d[0].ID != p.ID || d[0].Name != "app" || d[0].Letter != p.Letter || d[0].DeletedAt == nil {
		t.Fatalf("지운 목록(보관함 표시용): %+v", d)
	}
	if !reg.IsDeleted(p.ID) || reg.IsDeleted(DefaultID) {
		t.Fatal("IsDeleted")
	}
	// 지운 프로젝트 id로 새 세션: 400
	r := httptest.NewRequest("POST", "/api/sessions", strings.NewReader(`{"project":"`+p.ID+`","agent":"claude","prompt":"x"}`))
	rec := httptest.NewRecorder()
	s.createSession(rec, r)
	if rec.Code != 400 {
		t.Fatalf("지운 프로젝트 새 세션: %d %s", rec.Code, rec.Body)
	}
	// 다시 읽어도 지운 표시는 남는다
	reg2, _ := loadRegistry(base, base, base, filepath.Join(base, "기본"))
	if !reg2.IsDeleted(p.ID) || len(reg2.List()) != len(reg.List()) {
		t.Fatal("다시 읽은 뒤")
	}
	// 같은 폴더로 다시 만들면 새 id·새 글자(되살리지 않음)
	p2, err := reg.Create(newProject{Name: "app", Dir: dir})
	if err != nil {
		t.Fatalf("같은 폴더로 다시: %v", err)
	}
	if p2.ID == p.ID || strings.EqualFold(p2.Letter, p.Letter) || p2.DeletedAt != nil || !reg.IsDeleted(p.ID) {
		t.Fatalf("새 것: %+v, 옛 것 %s/%s", p2, p.ID, p.Letter)
	}
	// 지운 글자로 바꾸기도 막음
	old := p.Letter
	if _, err := reg.Edit(p2.ID, nil, &old, nil); err == nil || !strings.Contains(err.Error(), "지운") {
		t.Fatalf("지운 글자로 바꾸기: %v", err)
	}
	// 지운 것의 설정 바꾸기는 모르는 프로젝트
	if err := reg.SetTier(p.ID, "fast"); err == nil {
		t.Fatal("지운 프로젝트 설정 바꾸기")
	}
	// 휴대폰 경유 허용 목록에 없음
	if _, ok := allowVia("DELETE", "/api/projects/"+p2.ID); ok {
		t.Fatal("via 허용 목록에 있으면 안 됨")
	}
}
