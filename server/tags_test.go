package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tagCall(fn http.HandlerFunc, method, path, body string, vals ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i+1 < len(vals); i += 2 {
		r.SetPathValue(vals[i], vals[i+1])
	}
	w := httptest.NewRecorder()
	fn(w, r)
	return w
}

// S46: 이름 다듬기·중복 지우기·한도
func TestCheckTags(t *testing.T) {
	got, err := checkTags([]string{" #Bug ", "bug", "결제", "BUG", "디자인 "})
	if err != nil || strings.Join(got, ",") != "Bug,결제,디자인" {
		t.Fatalf("다듬기가 틀림: %v %v", got, err)
	}
	if _, err := checkTags([]string{strings.Repeat("가", 21)}); err == nil {
		t.Fatal("21자가 통과")
	}
	if _, err := checkTags([]string{"a\nb"}); err == nil {
		t.Fatal("줄바꿈이 통과")
	}
	if _, err := checkTags([]string{"#"}); err == nil {
		t.Fatal("빈 이름이 통과")
	}
	if _, err := checkTags([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}); err == nil {
		t.Fatal("9개가 통과")
	}
	if n := normTags([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}); len(n) != 8 {
		t.Fatalf("저장값 읽기는 8개로 잘라야 함: %d", len(n))
	}
}

func tagServer(t *testing.T) (*Server, string) {
	dir := t.TempDir()
	s := &Server{sessions: map[string]*Session{}, audit: newAudit(dir), shelf: loadShelf(dir), tags: loadTags(dir), state: dir}
	return s, dir
}

// S46: 세션·보관 태그 붙이기, 목록 수, 이름 바꾸기(문서 머리말까지), 지우기, 순서, tags.json
func TestTagsAPI(t *testing.T) {
	s, dir := tagServer(t)
	s.home = dir
	s.sessions["s1"] = &Session{ID: "s1"}
	s.sessions["s2"] = &Session{ID: "s2"}
	doc := filepath.Join(s.archiveTree().root, "doc.md")
	if err := s.archiveTree().write(doc, []byte(docTagHead([]string{"결제"})+"# R-01 · 시험\n")); err != nil {
		t.Fatal(err)
	}
	s.shelf.items = []ShelfItem{{ID: "a1", Status: "archived", Doc: doc}, {ID: "a2", Status: "trash", Tags: []string{"결제"}}}

	if w := tagCall(s.setSessionTags, "PUT", "/", `{"tags":["결제","Bug"]}`, "id", "s1"); w.Code != 200 {
		t.Fatalf("세션 태그: %d %s", w.Code, w.Body)
	}
	// 대소문자가 다른 이름은 처음 쓴 모양으로 붙는다
	w := tagCall(s.setSessionTags, "PUT", "/", `{"tags":["bug"]}`, "id", "s2")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Bug"`) {
		t.Fatalf("처음 모양 보존이 안 됨: %d %s", w.Code, w.Body)
	}
	if w := tagCall(s.setShelfTags, "PUT", "/", `{"tags":["결제"]}`, "id", "a1"); w.Code != 200 {
		t.Fatalf("보관 태그: %d %s", w.Code, w.Body)
	}
	if w := tagCall(s.setSessionTags, "PUT", "/", `{"tags":["`+strings.Repeat("x", 21)+`"]}`, "id", "s1"); w.Code != 400 {
		t.Fatalf("긴 이름이 통과: %d", w.Code)
	}
	if w := tagCall(s.setSessionTags, "PUT", "/", `{"tags":[]}`, "id", "zz"); w.Code != 404 {
		t.Fatalf("없는 세션: %d", w.Code)
	}

	var list []tagInfo
	_ = json.Unmarshal(tagCall(s.listTags, "GET", "/", "").Body.Bytes(), &list)
	if len(list) != 2 || list[0].Name != "결제" || list[0].Live != 1 || list[0].Shelf != 1 || list[1].Name != "Bug" || list[1].Live != 2 {
		t.Fatalf("목록이 틀림(휴지통은 세지 않음): %+v", list)
	}

	// 이름 바꾸기: 세션·보관(휴지통 포함)·문서 머리말까지
	if w := tagCall(s.renameTag, "PATCH", "/", `{"to":"bug"}`, "name", "결제"); w.Code != 409 {
		t.Fatalf("다른 태그와 같은 이름: %d", w.Code)
	}
	if w := tagCall(s.renameTag, "PATCH", "/", `{"to":"Payment"}`, "name", "결제"); w.Code != 200 {
		t.Fatalf("이름 바꾸기: %d %s", w.Code, w.Body)
	}
	if got := s.sessions["s1"].Tags; strings.Join(got, ",") != "Payment,Bug" {
		t.Fatalf("세션 이름이 안 바뀜: %v", got)
	}
	if s.shelf.items[0].Tags[0] != "Payment" || s.shelf.items[1].Tags[0] != "Payment" {
		t.Fatalf("보관 이름이 안 바뀜: %+v", s.shelf.items)
	}
	b, _ := os.ReadFile(doc)
	if !strings.HasPrefix(string(b), "---\ntags: [\"Payment\"]\n---\n\n# R-01") {
		t.Fatalf("문서 머리말이 안 바뀜: %q", b)
	}
	if w := tagCall(s.renameTag, "PATCH", "/", `{"to":"BUG"}`, "name", "bug"); w.Code != 200 {
		t.Fatalf("대소문자만 바꾸기: %d", w.Code)
	}

	// 순서
	if w := tagCall(s.orderTags, "PUT", "/", `{"names":["bug"]}`); w.Code != 200 {
		t.Fatalf("순서: %d", w.Code)
	}
	var saved []TagDef
	raw, _ := os.ReadFile(filepath.Join(dir, "tags.json"))
	_ = json.Unmarshal(raw, &saved)
	if len(saved) != 2 || saved[0].Name != "BUG" || saved[0].Order != 0 || saved[1].Name != "Payment" {
		t.Fatalf("tags.json이 틀림: %s", raw)
	}
	if st, _ := os.Stat(filepath.Join(dir, "tags.json")); st.Mode().Perm() != 0o600 {
		t.Fatalf("권한: %v", st.Mode())
	}

	// 지우기: 모든 곳에서 떼고, 머리말도 뺀다
	if w := tagCall(s.deleteTag, "DELETE", "/", "", "name", "payment"); w.Code != 200 {
		t.Fatalf("지우기: %d", w.Code)
	}
	if got := s.sessions["s1"].Tags; strings.Join(got, ",") != "BUG" || s.shelf.items[0].Tags != nil {
		t.Fatalf("지우기 뒤 남음: %v %+v", got, s.shelf.items[0])
	}
	b, _ = os.ReadFile(doc)
	if string(b) != "# R-01 · 시험\n" {
		t.Fatalf("머리말이 안 빠짐: %q", b)
	}
	if w := tagCall(s.deleteTag, "DELETE", "/", "", "name", "없음"); w.Code != 404 {
		t.Fatalf("없는 태그 지우기: %d", w.Code)
	}
}

// S46: 50개 한도, 보관할 때 복사
func TestTagsLimitAndArchiveCopy(t *testing.T) {
	s, _ := tagServer(t)
	for i := 0; i < maxTags; i++ {
		if _, err := s.tags.canon([]string{"t" + string(rune('A'+i/26)) + string(rune('a'+i%26))}); err != nil {
			t.Fatal(err)
		}
	}
	s.sessions["s1"] = &Session{ID: "s1"}
	if w := tagCall(s.setSessionTags, "PUT", "/", `{"tags":["하나 더"]}`, "id", "s1"); w.Code != 400 {
		t.Fatalf("51번째 태그가 통과: %d", w.Code)
	}
	if w := tagCall(s.setSessionTags, "PUT", "/", `{"tags":["tAa"]}`, "id", "s1"); w.Code != 200 {
		t.Fatalf("있는 태그도 막힘: %d", w.Code)
	}
	it := itemFrom(s.sessions["s1"])
	if strings.Join(it.Tags, ",") != "tAa" {
		t.Fatalf("보관 항목에 복사 안 됨: %v", it.Tags)
	}
}

// S46: 보관함에서 다시 연 세션은 보관 항목의 태그를 이어받는다
func TestReopenKeepsTags(t *testing.T) {
	sess := &Session{ID: "R-01-r1"}
	inheritShelf(sess, ShelfItem{ID: "R-01", Tags: []string{"결제", "Bug"}, Seen: []string{"L2-1"}})
	if strings.Join(sess.snapshot().Tags, ",") != "결제,Bug" || len(sess.Seen) != 1 {
		t.Fatalf("이어받지 못함: %v %v", sess.Tags, sess.Seen)
	}
}
