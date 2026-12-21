package main

// 세션 태그(12/7 S46, 설계 문서).
//   - 세션: Session.Tags(최대 8개). 이름은 1~20자, 앞뒤 공백·앞의 #을 지움, 대소문자 구별 안 함(보일 때는 처음 쓴 모양).
//   - 보관: 보관할 때 ShelfItem.Tags로 복사하고, 보관 문서 맨 위에 머리말 `tags: [...]` 한 줄을 넣는다.
//     보관함에서 태그를 바꾸면 봉인되지 않은 문서의 머리말도 고친다.
//   - 목록: <상태 폴더>/tags.json = [{name, order, createdAt}]. 이름·순서만 여기서 다루고 50개까지.
//     세션·보관에 붙은 이름은 이름 바꾸기·지우기 때 서버가 한 번에 고친다.
//   - 조작권은 세션 고치기(제목 바꾸기)와 같다(s.auth).

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxTagsPerItem = 8
	maxTags        = 50
	maxTagLen      = 20
)

type TagDef struct {
	Name      string    `json:"name"`
	Order     int       `json:"order"`
	CreatedAt time.Time `json:"createdAt"`
}

type tagStore struct {
	mu   sync.Mutex
	path string
	list []TagDef // order 순
}

func loadTags(state string) *tagStore {
	t := &tagStore{path: filepath.Join(state, "tags.json")}
	if b, err := os.ReadFile(t.path); err == nil {
		_ = json.Unmarshal(b, &t.list)
	}
	sort.SliceStable(t.list, func(i, j int) bool { return t.list[i].Order < t.list[j].Order })
	return t
}

func (t *tagStore) saveLocked() error {
	for i := range t.list {
		t.list[i].Order = i
	}
	b, _ := json.MarshalIndent(t.list, "", "  ")
	return writeFileAtomic(t.path, b, 0o600)
}

func (t *tagStore) findLocked(name string) int {
	for i, d := range t.list {
		if strings.EqualFold(d.Name, name) {
			return i
		}
	}
	return -1
}

// canon: 이름들을 목록의 모양으로 바꾸고, 처음 보는 것은 목록에 더한다(50개 넘으면 오류).
func (t *tagStore) canon(names []string) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(names))
	added := false
	for _, n := range names {
		if i := t.findLocked(n); i >= 0 {
			out = append(out, t.list[i].Name)
			continue
		}
		if len(t.list) >= maxTags {
			return nil, errors.New("태그는 50개까지 만들 수 있습니다")
		}
		t.list = append(t.list, TagDef{Name: n, CreatedAt: time.Now()})
		out = append(out, n)
		added = true
	}
	if added {
		if err := t.saveLocked(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// normTag: 이름 하나를 다듬는다. 쓸 수 없으면 거짓.
func normTag(s string) (string, bool) {
	s = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), "#"))
	n := utf8.RuneCountInString(s)
	if n == 0 || n > maxTagLen || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

// normTags: 다듬고, 못 쓰는 것은 빼고, 대소문자 무시 중복을 지운다(앞의 것을 남김). 8개까지 자른다(저장된 값 읽기용).
func normTags(in []string) []string {
	out, _ := checkTags(in)
	if len(out) > maxTagsPerItem {
		out = out[:maxTagsPerItem]
	}
	return out
}

// checkTags: 요청으로 온 태그. 못 쓰는 이름이나 8개 넘으면 오류.
func checkTags(in []string) ([]string, error) {
	var out []string
	var bad error
	for _, s := range in {
		n, ok := normTag(s)
		if !ok {
			bad = errors.New("태그 이름은 1~20자이고 줄바꿈 같은 제어 문자를 쓸 수 없습니다")
			continue
		}
		dup := false
		for _, o := range out {
			if strings.EqualFold(o, n) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, n)
		}
	}
	if bad == nil && len(out) > maxTagsPerItem {
		bad = errors.New("태그는 세션 하나에 8개까지 붙일 수 있습니다")
	}
	return out, bad
}

// docTagHead: 보관 문서 맨 위 머리말(태그가 없으면 빈 값). 값은 JSON 배열이라 YAML로도 읽힌다.
func docTagHead(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	b, _ := json.Marshal(tags)
	return "---\ntags: " + string(b) + "\n---\n\n"
}

// setDocTags: 봉인되지 않은 보관 문서의 태그 머리말을 바꾼다(없으면 넣고, 비면 뺀다).
func (s *Server) setDocTags(path string, tags []string) error {
	if path == "" {
		return nil
	}
	tree := s.archiveTree()
	raw, err := tree.read(path)
	if err != nil {
		return err
	}
	doc := string(raw)
	if isSealed(doc) {
		return nil // 봉인 문서는 손대지 않는다(태그는 보관함 기록에 있다)
	}
	if strings.HasPrefix(doc, "---\ntags: ") {
		if i := strings.Index(doc[4:], "\n---\n"); i >= 0 {
			doc = strings.TrimLeft(doc[4+i+5:], "\n")
		}
	}
	return tree.write(path, []byte(docTagHead(tags)+doc))
}

// ---------- HTTP ----------

type tagInfo struct {
	Name  string `json:"name"`
	Order int    `json:"order"`
	Live  int    `json:"live"`  // 세션 목록에 있는 세션 수
	Shelf int    `json:"shelf"` // 보관함(휴지통 빼고) 수
}

// GET /api/tags
func (s *Server) listTags(w http.ResponseWriter, r *http.Request) {
	live, shelf := map[string]int{}, map[string]int{}
	var seen []string
	s.mu.Lock()
	for _, x := range s.sessions {
		x.mu.Lock()
		for _, t := range x.Tags {
			live[strings.ToLower(t)]++
			seen = append(seen, t)
		}
		x.mu.Unlock()
	}
	s.mu.Unlock()
	s.shelf.mu.Lock()
	for _, it := range s.shelf.items {
		if it.Status == "trash" {
			continue
		}
		for _, t := range it.Tags {
			shelf[strings.ToLower(t)]++
			seen = append(seen, t)
		}
	}
	s.shelf.mu.Unlock()
	_, _ = s.tags.canon(normTags(dedupeFold(seen))) // 목록에 없는 이름(옛 파일 등)은 목록에 더한다
	s.tags.mu.Lock()
	out := make([]tagInfo, 0, len(s.tags.list))
	for i, d := range s.tags.list {
		k := strings.ToLower(d.Name)
		out = append(out, tagInfo{Name: d.Name, Order: i, Live: live[k], Shelf: shelf[k]})
	}
	s.tags.mu.Unlock()
	writeJSON(w, out)
}

func dedupeFold(in []string) []string {
	var out []string
	for _, s := range in {
		dup := false
		for _, o := range out {
			if strings.EqualFold(o, s) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, s)
		}
	}
	return out
}

func (s *Server) readTagsBody(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	var in struct{ Tags []string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil || len(in.Tags) > 64 {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return nil, false
	}
	tags, err := checkTags(in.Tags)
	if err == nil {
		tags, err = s.tags.canon(tags)
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return nil, false
	}
	return tags, true
}

// PUT /api/sessions/{id}/tags {tags}
func (s *Server) setSessionTags(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	tags, ok := s.readTagsBody(w, r)
	if !ok {
		return
	}
	sess.mu.Lock()
	sess.Tags = tags
	sess.mu.Unlock()
	s.audit.log(actorOf(r), "tags", sess.ID, strings.Join(tags, ","))
	writeJSON(w, map[string]any{"ok": true, "tags": nonNil(tags)})
}

// PUT /api/shelf/{id}/tags {tags}
func (s *Server) setShelfTags(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.shelf.get(id); !ok {
		http.Error(w, "보관함에 없는 항목입니다", 404)
		return
	}
	tags, ok := s.readTagsBody(w, r)
	if !ok {
		return
	}
	var doc string
	s.shelf.update(id, func(x *ShelfItem) { x.Tags, doc = tags, x.Doc })
	_ = s.setDocTags(doc, tags)
	s.audit.log(actorOf(r), "tags", id, strings.Join(tags, ","))
	writeJSON(w, map[string]any{"ok": true, "tags": nonNil(tags)})
}

func nonNil(t []string) []string {
	if t == nil {
		return []string{}
	}
	return t
}

// retag: 모든 세션·보관 항목에서 이름 old를 to로 바꾼다(to가 빈 값이면 뗀다).
func (s *Server) retag(old, to string) {
	fix := func(tags []string) ([]string, bool) {
		changed := false
		out := make([]string, 0, len(tags))
		for _, t := range tags {
			if strings.EqualFold(t, old) {
				changed = true
				if to == "" {
					continue
				}
				t = to
			}
			out = append(out, t)
		}
		if !changed {
			return tags, false
		}
		out = dedupeFold(out)
		if len(out) == 0 {
			out = nil
		}
		return out, true
	}
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	for _, x := range list {
		x.mu.Lock()
		if t, ok := fix(x.Tags); ok {
			x.Tags = t
		}
		x.mu.Unlock()
	}
	type docFix struct {
		path string
		tags []string
	}
	var docs []docFix
	s.shelf.mu.Lock()
	changed := false
	for i := range s.shelf.items {
		if t, ok := fix(s.shelf.items[i].Tags); ok {
			s.shelf.items[i].Tags = t
			changed = true
			docs = append(docs, docFix{s.shelf.items[i].Doc, t})
		}
	}
	if changed {
		s.shelf.saveLocked()
	}
	s.shelf.mu.Unlock()
	for _, d := range docs {
		_ = s.setDocTags(d.path, d.tags)
	}
}

// PATCH /api/tags/{name} {to}: 이름 바꾸기. 다른 태그와 같은 이름이면 409(대소문자만 바꾸는 것은 된다).
func (s *Server) renameTag(w http.ResponseWriter, r *http.Request) {
	old := r.PathValue("name")
	var in struct{ To string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	to, ok := normTag(in.To)
	if !ok {
		http.Error(w, "태그 이름은 1~20자이고 줄바꿈 같은 제어 문자를 쓸 수 없습니다", 400)
		return
	}
	s.tags.mu.Lock()
	i := s.tags.findLocked(old)
	if i < 0 {
		s.tags.mu.Unlock()
		http.Error(w, "없는 태그입니다", 404)
		return
	}
	if j := s.tags.findLocked(to); j >= 0 && j != i {
		s.tags.mu.Unlock()
		http.Error(w, "같은 이름의 태그가 이미 있습니다", 409)
		return
	}
	old = s.tags.list[i].Name
	s.tags.list[i].Name = to
	err := s.tags.saveLocked()
	s.tags.mu.Unlock()
	if err != nil {
		http.Error(w, "태그 목록을 저장하지 못했습니다", 500)
		return
	}
	s.retag(old, to)
	s.audit.log(actorOf(r), "tag-rename", old, to)
	writeJSON(w, map[string]any{"ok": true, "name": to})
}

// DELETE /api/tags/{name}: 목록에서 지우고 모든 세션·보관 항목에서 뗀다.
func (s *Server) deleteTag(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.tags.mu.Lock()
	i := s.tags.findLocked(name)
	if i < 0 {
		s.tags.mu.Unlock()
		http.Error(w, "없는 태그입니다", 404)
		return
	}
	name = s.tags.list[i].Name
	s.tags.list = append(s.tags.list[:i], s.tags.list[i+1:]...)
	err := s.tags.saveLocked()
	s.tags.mu.Unlock()
	if err != nil {
		http.Error(w, "태그 목록을 저장하지 못했습니다", 500)
		return
	}
	s.retag(name, "")
	s.audit.log(actorOf(r), "tag-delete", name, "")
	writeJSON(w, map[string]any{"ok": true})
}

// PUT /api/tags/order {names}: 준 이름을 그 순서로 앞에, 나머지는 원래 순서로 뒤에.
func (s *Server) orderTags(w http.ResponseWriter, r *http.Request) {
	var in struct{ Names []string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<13)).Decode(&in); err != nil || len(in.Names) > maxTags*2 {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	s.tags.mu.Lock()
	used := make([]bool, len(s.tags.list))
	next := make([]TagDef, 0, len(s.tags.list))
	for _, n := range in.Names {
		if i := s.tags.findLocked(n); i >= 0 && !used[i] {
			used[i] = true
			next = append(next, s.tags.list[i])
		}
	}
	for i, d := range s.tags.list {
		if !used[i] {
			next = append(next, d)
		}
	}
	s.tags.list = next
	err := s.tags.saveLocked()
	s.tags.mu.Unlock()
	if err != nil {
		http.Error(w, "태그 목록을 저장하지 못했습니다", 500)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
