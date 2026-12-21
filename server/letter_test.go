package main

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// 프로젝트 글자가 다 찼을 때(1.2.0): A~Z 다음은 AA·AB, 겹침은 대소문자를 무시, 옛 숫자 글자는 그대로
func TestNewLetterFull(t *testing.T) {
	r := &Registry{}
	if l := r.newLetter("Apple"); l != "A" {
		t.Fatalf("Apple: %s", l)
	}
	r.list = append(r.list, Project{Letter: "A"})
	if l := r.newLetter("Airplane"); l != "I" {
		t.Fatalf("Airplane: %s", l)
	}
	r.list = []Project{{Letter: "a"}} // 대소문자 무시
	if l := r.newLetter("apple"); l != "P" {
		t.Fatalf("소문자 a가 있는데 apple: %s", l)
	}
	r.list = nil
	for c := 'A'; c <= 'Z'; c++ {
		r.list = append(r.list, Project{Letter: string(c)})
	}
	if l := r.newLetter("zzz"); l != "AA" {
		t.Fatalf("27번째: %s", l)
	}
	r.list = append(r.list, Project{Letter: "AA"})
	if l := r.newLetter("zzz"); l != "AB" {
		t.Fatalf("28번째: %s", l)
	}
	// 옛 데이터의 숫자 글자는 그대로 두고, 새 글자만 두 글자로
	r.list = append(r.list, Project{Letter: "27"})
	if l := r.newLetter("zzz"); l != "AB" || r.list[len(r.list)-1].Letter != "27" {
		t.Fatalf("옛 숫자 글자와 함께: %s", l)
	}
	if l := r.newLetter("ab"); l != "AB" {
		t.Fatalf("두 글자도 대소문자 무시: %s", l)
	}
	// 다 차면 겹치지 않는 숫자
	r.list = nil
	for a := 'A'; a <= 'Z'; a++ {
		r.list = append(r.list, Project{Letter: string(a)})
		for b := 'A'; b <= 'Z'; b++ {
			r.list = append(r.list, Project{Letter: string([]rune{a, b})})
		}
	}
	if l := r.newLetter("az"); l != "" {
		t.Fatalf("다 찬 뒤 빈 글자여야 함: %s", l)
	}
	// 만들기 자체가 400 글로 막힌다
	base := t.TempDir()
	reg, err := loadRegistry(base, base, base, filepath.Join(base, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	reg.list = append(reg.list, r.list...)
	dir := filepath.Join(base, "az")
	_ = os.MkdirAll(dir, 0o700)
	if _, err := reg.Create(newProject{Name: "az", Dir: dir}); !errors.Is(err, errLettersFull) {
		t.Fatalf("다 찬 뒤 만들기: %v", err)
	}
}

// 두 글자·숫자 앞자리 번호도 겹치면 다음 번호로(s-<나노초>로 떨어지지 않음)
func TestFreeSessionIDTwoLetters(t *testing.T) {
	s := &Server{sessions: map[string]*Session{}, shelf: loadShelf(t.TempDir())}
	for _, c := range []struct{ taken, want, got string }{
		{"AP-01", "AP-01", "AP-02"},
		{"AA-09", "AA-09", "AA-10"},
		{"1A-05", "1A-05", "1A-06"},
		{"27-01", "27-01", "27-02"}, // 옛 숫자 글자: 앞자리 27과 번호 01이 섞이지 않음
		{"기-01", "기-01", "기-02"},
		{"기가-03", "기가-03", "기가-04"},
	} {
		s.sessions = map[string]*Session{c.taken: {}}
		if got := s.freeSessionIDLocked(c.want); got != c.got {
			t.Errorf("%s 겹침: %s, 바람 %s", c.want, got, c.got)
		}
	}
	// 모양 밖(세 글자 앞자리, 하이픈 여럿)은 지금처럼 s-<나노초>
	for _, w := range []string{"ABC-01", "R-09-R25"} {
		s.sessions = map[string]*Session{w: {}}
		if got := s.freeSessionIDLocked(w); len(got) < 3 || got[:2] != "s-" {
			t.Errorf("%s: %s", w, got)
		}
	}
	if m := ticketNum.FindStringSubmatch("12-34"); m == nil || m[1] != "12" || m[2] != "34" {
		t.Fatalf("숫자 앞자리 나누기: %v", m)
	}
}

// 기본 프로젝트(12/13 검토): 영어 화면이면 이름만 Default, 글자는 저장된 「기」 그대로(같은 프로젝트에 머리 둘이 생기지 않게)
func TestListProjectsDefaultLetterKept(t *testing.T) {
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{projects: reg}
	for _, lang := range []string{"en", "ja", "ko", ""} {
		req := httptest.NewRequest("GET", "/api/projects", nil)
		if lang != "" {
			req.Header.Set("X-Lang", lang)
		}
		w := httptest.NewRecorder()
		s.listProjects(w, req)
		var list []Project
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		var def *Project
		for i := range list {
			if list[i].ID == DefaultID {
				def = &list[i]
			}
		}
		if def == nil {
			t.Fatalf("%s: 기본 프로젝트가 없다", lang)
		}
		want := map[string]string{"en": "Default", "ja": "デフォルト"}[lang]
		if want == "" {
			want = "기본"
		}
		if def.Letter != "기" || def.Name != want {
			t.Fatalf("%s: name=%q letter=%q", lang, def.Name, def.Letter)
		}
	}
	if reg.Letter(DefaultID) != "기" {
		t.Fatalf("저장된 글자: %q", reg.Letter(DefaultID))
	}
}
