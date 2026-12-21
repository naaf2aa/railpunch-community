package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Railpunch는 폴더가 아니라 "프로젝트"로 시작한다. 프로젝트가 하나도 없으면 기본 프로젝트 하나를 둔다.
const DefaultID = "default"

type Project struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Letter    string    `json:"letter"`
	Color     string    `json:"color,omitempty"` // 노선 동그라미 색. 비어 있으면 화면이 정한다(기본 프로젝트는 회색)
	Dir       string    `json:"dir"`
	Keywords  []string  `json:"keywords"`
	Default   bool      `json:"default,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	AutoSend  bool      `json:"autoSend,omitempty"`  // 이 프로젝트의 에이전트 세션끼리 메시지를 확인 없이 바로 전달
	Boundary  bool      `json:"boundary,omitempty"`  // 자료 경계(boundary.go): 켜면 이 프로젝트 세션은 Railpunch 위키·Git에만 기록. 기본 꺼짐
	PhoneGate bool      `json:"phoneGate,omitempty"` // 휴대폰 입력에도 본인 확인(phonegate.go, 1.3.0). 자료 경계를 켜면 함께 켜진다. 끄기는 신청→효력(decide.go)
	Tier      string    `json:"tier,omitempty"`      // 기본 tier fast|normal|thorough(model.go, M1). 비면 「알아서」
	Git       *GitCfg   `json:"git,omitempty"`       // git 연동(gitsync.go, 1.2.0). multiMac일 때만 읽는다
	Tint      string    `json:"tint,omitempty"`      // 사람이 고른 프로젝트 색 이름 열쇠(marks.go, 1.2.0). 노선색 color(hex)와 따로. 비면 없음

	// 프로젝트 지우기(1.2.0, 사용자 결정): 지운 시각만 남긴다. 폴더·파일·위키 노트·보관함 기록은 그대로.
	// find·List가 빼므로 목록·choices·디스패처·위키 맞추기·git 연동·새 세션(Dir)에서 한 번에 빠진다. id·글자는 다시 주지 않는다(findAny·newLetter).
	DeletedAt *time.Time `json:"deletedAt,omitempty"`
}

type Registry struct {
	mu   sync.Mutex
	path string
	home string
	root string
	list []Project

	dirs      map[string][]RememberedDir // 폴더 권한 기억(permdirs.go, 12/12 ③). projdirs.json에 따로 둔다(Project JSON·API에 싣지 않음)
	testRoots *dirRoots                  // 시험만: 폴더 권한 기억이 받지 않는 뿌리(permdirs.go)
}

func loadRegistry(stateDir, home, root, defDir string) (*Registry, error) {
	r := &Registry{path: filepath.Join(stateDir, "projects.json"), home: home, root: root}
	if b, err := os.ReadFile(r.path); err == nil {
		if err := json.Unmarshal(b, &r.list); err != nil {
			return nil, fmt.Errorf("%s 파일을 읽지 못했습니다: %w", r.path, err)
		}
	}
	if err := r.loadDirs(); err != nil {
		return nil, err
	}
	if r.find(DefaultID) == nil {
		dir := defDir
		r.list = append([]Project{{ID: DefaultID, Name: "기본", Letter: "기", Dir: dir, Keywords: []string{}, Default: true, CreatedAt: time.Now()}}, r.list...)
	}
	if err := os.MkdirAll(r.find(DefaultID).Dir, 0o755); err != nil {
		return nil, err
	}
	// 색이 없는 프로젝트는 만든 순서대로 서로 다른 색을 준다(예전엔 이름 해시라 우연히 같은 색이 나왔다)
	for i := range r.list {
		if !r.list[i].Default && r.list[i].Color == "" {
			r.list[i].Color = r.newColor()
		}
	}
	return r, r.save()
}

// 노선 색: 흰 글자가 잘 읽히고(대비 4.5 이상) 서로 헷갈리지 않는 색들.
var projectColors = []string{"#2c5d9e", "#b4560b", "#0f7480", "#6b4b8f", "#ad2f52", "#2f7a35", "#7c4a2a", "#4646a8", "#6b6a12"}

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// newColor: 지금 가장 적게 쓰인 색(같으면 목록 앞쪽).
func (r *Registry) newColor() string {
	used := map[string]int{}
	for _, p := range r.list {
		used[strings.ToLower(p.Color)]++
	}
	best, n := projectColors[0], 1<<30
	for _, c := range projectColors {
		if used[c] < n {
			best, n = c, used[c]
		}
	}
	return best
}

// Edit: 프로젝트 이름·글자·색 바꾸기. 글자는 1~2자, 다른 프로젝트와 겹치지 않게(티켓 번호 앞 글자라서).
func (r *Registry) Edit(id string, name, letter, color *string) (Project, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return Project{}, fmt.Errorf("없는 프로젝트입니다: %s", id)
	}
	if name != nil {
		n := strings.TrimSpace(oneLine(*name))
		if n == "" || utf8.RuneCountInString(n) > 40 {
			return Project{}, fmt.Errorf("이름은 1~40자입니다")
		}
		p.Name = n
	}
	if letter != nil {
		l := strings.TrimSpace(*letter)
		if c := utf8.RuneCountInString(l); c < 1 || c > 2 || strings.ContainsAny(l, "-/\\ ._#") || strings.IndexFunc(l, unicode.IsControl) >= 0 {
			return Project{}, fmt.Errorf("글자는 1~2자입니다(-, /, 공백 같은 기호는 안 됩니다)")
		}
		l = strings.ToUpper(l)
		for _, q := range r.list {
			if q.ID != id && strings.EqualFold(q.Letter, l) {
				if q.DeletedAt != nil {
					return Project{}, fmt.Errorf("'%s' 글자는 지운 %s 프로젝트가 쓰던 글자입니다(보관함 기록과 헷갈리지 않게 다시 쓰지 않습니다)", l, q.Name)
				}
				return Project{}, fmt.Errorf("'%s' 글자는 %s 프로젝트가 쓰고 있습니다", l, q.Name)
			}
		}
		p.Letter = l
	}
	if color != nil {
		c := strings.ToLower(strings.TrimSpace(*color))
		if c != "" && !hexColorRe.MatchString(c) {
			return Project{}, fmt.Errorf("색은 #rrggbb 형식입니다")
		}
		p.Color = c
	}
	return *p, r.save()
}

// cleanKeywords: 프로젝트 낱말(디스패처가 요청 글에서 찾는 말). 앞뒤 공백·빈 값·겹침(대소문자 무시)을 빼고,
// 한 줄 30자, 30개까지. 제어 문자는 받지 않는다.
func cleanKeywords(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, k := range in {
		k = strings.TrimSpace(oneLine(k))
		if k == "" || seen[strings.ToLower(k)] {
			continue
		}
		if utf8.RuneCountInString(k) > 30 || strings.IndexFunc(k, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("낱말은 하나에 30자까지입니다")
		}
		seen[strings.ToLower(k)] = true
		out = append(out, k)
	}
	if len(out) > 30 {
		return nil, fmt.Errorf("낱말은 30개까지입니다")
	}
	return out, nil
}

// SetKeywords: 프로젝트 낱말을 통째로 바꾼다(12/5 S18, 앱 고치기 화면).
func (r *Registry) SetKeywords(id string, kw []string) (Project, error) {
	clean, err := cleanKeywords(kw)
	if err != nil {
		return Project{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return Project{}, fmt.Errorf("없는 프로젝트입니다: %s", id)
	}
	p.Keywords = clean
	return *p, r.save()
}

// PATCH /api/projects/{id} {"name"?, "letter"?, "color"?, "keywords"?: [...]} — keywords는 보낸 목록으로 통째로 바꾼다
func (s *Server) editProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Letter, Color *string
		Keywords            *[]string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if in.Keywords != nil { // 먼저 검사해서, 틀리면 이름·글자도 바꾸지 않는다
		if _, err := cleanKeywords(*in.Keywords); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	p, err := s.projects.Edit(r.PathValue("id"), in.Name, in.Letter, in.Color)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if in.Keywords != nil {
		if p, err = s.projects.SetKeywords(p.ID, *in.Keywords); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	s.audit.log(actorOf(r), "project-edit", p.ID, p.Letter+" "+p.Color)
	writeJSON(w, p)
}

func (r *Registry) find(id string) *Project {
	if p := r.findAny(id); p != nil && p.DeletedAt == nil {
		return p
	}
	return nil
}

// findAny: 지운 것까지(id를 다시 주지 않게).
func (r *Registry) findAny(id string) *Project {
	for i := range r.list {
		if r.list[i].ID == id {
			return &r.list[i]
		}
	}
	return nil
}

// SetAutoSend: 같은 프로젝트 세션끼리 메시지 자동 전달을 켜고 끈다.
func (r *Registry) SetAutoSend(id string, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return fmt.Errorf("없는 프로젝트입니다: %s", id)
	}
	p.AutoSend = on
	return r.save()
}

// SetBoundary: 프로젝트의 자료 경계를 켜고 끈다(새 세션부터 적용).
func (r *Registry) SetBoundary(id string, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return fmt.Errorf("없는 프로젝트입니다: %s", id)
	}
	p.Boundary = on
	if on {
		p.PhoneGate = true // 함께 켜기. 자료 경계를 꺼도 PhoneGate는 그대로(휴대폰이 경계를 꺼서 관문을 끄지 못하게)
	}
	return r.save()
}

// SetTier: 프로젝트 기본 tier(빈 값 = 알아서).
func (r *Registry) SetTier(id, tier string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return fmt.Errorf("없는 프로젝트입니다: %s", id)
	}
	p.Tier = tier
	return r.save()
}

// Tier: 프로젝트 기본 tier. 없는 프로젝트·알아서는 빈 값.
func (r *Registry) SetTint(id, tint string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return fmt.Errorf("없는 프로젝트입니다")
	}
	p.Tint = tint
	return r.save()
}

// GitCfg: 프로젝트 git 연동 설정(없으면 꺼짐).
func (r *Registry) GitCfg(id string) GitCfg {
	if r == nil {
		return GitCfg{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.find(id); p != nil && p.Git != nil {
		return *p.Git
	}
	return GitCfg{}
}

func (r *Registry) SetGit(id string, c GitCfg) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return fmt.Errorf("없는 프로젝트입니다")
	}
	if c.Mode == "off" && !c.PR && !c.AutoPush {
		p.Git = nil
	} else {
		p.Git = &c
	}
	return r.save()
}

func (r *Registry) Tier(id string) string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.find(id); p != nil {
		return p.Tier
	}
	return ""
}

// Boundary: 그 프로젝트에 자료 경계가 켜져 있는가. 없는 프로젝트·빈 id는 꺼짐.
func (r *Registry) Boundary(id string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	return p != nil && p.Boundary
}

// Letter: 프로젝트 글자(번호 앞자리). 없는 프로젝트면 기본 프로젝트 글자.
func (r *Registry) Letter(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.find(id); p != nil {
		return p.Letter
	}
	for _, p := range r.list {
		if p.Default {
			return p.Letter
		}
	}
	return ""
}

func (r *Registry) AutoSend(id string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	return p != nil && p.AutoSend
}

func (r *Registry) save() error {
	b, _ := json.MarshalIndent(r.list, "", "  ")
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.path)
}

func (r *Registry) Dir(id string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return "", fmt.Errorf("모르는 프로젝트입니다: %s", id)
	}
	if fi, err := os.Stat(p.Dir); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%s 폴더가 없습니다", p.Dir)
	}
	return p.Dir, nil
}

// ShellDir: 셸 세션을 열 폴더. 프로젝트 폴더가 있으면 그곳, 프로젝트는 있는데 폴더가 지워졌거나 없으면 홈(fallback=true).
// 셸은 사람이 직접 치는 곳이라 홈에서라도 열어 주는 게 낫다. Claude·Codex는 홈에 파일을 쓰지 않게 Dir처럼 실패시킨다.
func (r *Registry) ShellDir(id string) (dir string, fallback bool, err error) {
	if d, err := r.Dir(id); err == nil {
		return d, false, nil
	}
	r.mu.Lock()
	known := r.find(id) != nil
	r.mu.Unlock()
	if !known {
		return "", false, fmt.Errorf("모르는 프로젝트입니다: %s", id)
	}
	if fi, err := os.Stat(r.home); err != nil || !fi.IsDir() {
		return "", false, fmt.Errorf("프로젝트 폴더도 홈 폴더도 없습니다")
	}
	return r.home, true, nil
}

var slugBad = regexp.MustCompile(`[^a-z0-9]+`)

// 폴더 이름으로 그대로 쓴다. 한글도 된다.
func folderName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || len(n) > 120 {
		return "", errors.New("프로젝트 이름을 쓰세요")
	}
	if strings.ContainsAny(n, `/\:`) || strings.Contains(n, "..") || strings.HasPrefix(n, ".") || strings.IndexFunc(n, unicode.IsControl) >= 0 {
		return "", errors.New("이름에는 / \\ : 와 마침표로 시작하는 이름을 쓸 수 없습니다")
	}
	return n, nil
}

// 홈 폴더 안의 실제 폴더인지 확인한다(링크로 밖을 가리키는 것도 막는다).
func (r *Registry) checkDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%s 폴더가 없습니다", dir)
	}
	home, err := filepath.EvalSymlinks(r.home)
	if err != nil {
		return "", err
	}
	if _, err := localRel(home, real); err != nil {
		return "", errors.New("홈 폴더 안의 폴더만 프로젝트로 쓸 수 있습니다")
	}
	if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%s 은 폴더가 아닙니다", dir)
	}
	return real, nil
}

type newProject struct {
	Name     string   `json:"name"`
	Dir      string   `json:"dir"` // 비우면 root 아래에 이름으로 새 폴더
	Keywords []string `json:"keywords"`
}

func (r *Registry) Create(req newProject) (Project, error) {
	name, err := folderName(req.Name)
	if err != nil {
		return Project{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.list {
		if p.DeletedAt == nil && strings.EqualFold(p.Name, name) {
			return Project{}, fmt.Errorf("'%s' 프로젝트가 이미 있습니다", name)
		}
	}
	var real string
	if req.Dir == "" {
		real, err = r.createProjectDir(name)
	} else {
		real, err = r.checkDir(req.Dir)
	}
	if err != nil {
		return Project{}, err
	}
	for _, p := range r.list {
		if p.DeletedAt == nil && p.Dir == real { // 지운 프로젝트 폴더로 다시 만들면 새 id·새 글자(되살리지 않음)
			return Project{}, fmt.Errorf("이 폴더는 이미 '%s' 프로젝트입니다", p.Name)
		}
	}
	kw, err := cleanKeywords(req.Keywords)
	if err != nil {
		return Project{}, err
	}
	letter := r.newLetter(name)
	if letter == "" {
		return Project{}, errLettersFull
	}
	p := Project{ID: r.newID(name), Name: name, Letter: letter, Color: r.newColor(), Dir: real, Keywords: kw, CreatedAt: time.Now()}
	r.list = append(r.list, p)
	if err := r.save(); err != nil {
		return Project{}, err
	}
	return p, nil
}

func (r *Registry) newID(name string) string {
	base := strings.Trim(slugBad.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" || base == DefaultID {
		base = "p"
	}
	id := base
	for i := 2; r.findAny(id) != nil; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	return id
}

// 티켓 번호 앞 글자(D-03의 D). 프로젝트끼리 겹치지 않게 고른다(대소문자는 같은 글자로 본다).
// 이름 글자 → A~Z → 두 글자 AA, AB … ZZ 순서. 다 차면 ""(Create가 errLettersFull). 옛 데이터의 숫자 글자(「27」 등)는 그대로 두고 겹침 검사에만 쓴다.
func (r *Registry) newLetter(name string) string {
	taken := map[string]bool{}
	for _, p := range r.list {
		taken[strings.ToUpper(p.Letter)] = true
	}
	for _, c := range name {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			l := strings.ToUpper(string(c))
			if !taken[l] {
				return l
			}
		}
	}
	for c := 'A'; c <= 'Z'; c++ {
		if !taken[string(c)] {
			return string(c)
		}
	}
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'A'; b <= 'Z'; b++ {
			if l := string([]rune{a, b}); !taken[l] {
				return l
			}
		}
	}
	return "" // AA~ZZ까지 다 참: 조용히 이상한 글자를 주지 않는다(Create가 400으로 막음)
}

var errLettersFull = errors.New("프로젝트 글자를 직접 정해 주세요")

func (r *Registry) List() []Project {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Project{}
	for _, p := range r.list {
		if p.DeletedAt == nil {
			out = append(out, p)
		}
	}
	return out
}

// IsDeleted: 지운 프로젝트인지(보관함 다시 열기를 막는다).
func (r *Registry) IsDeleted(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.findAny(id)
	return p != nil && p.DeletedAt != nil
}

// Deleted: 지운 프로젝트(보관함이 이름·글자·색을 보이게). GET /api/projects?deleted=1.
func (r *Registry) Deleted() []Project {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Project{}
	for _, p := range r.list {
		if p.DeletedAt != nil {
			out = append(out, p)
		}
	}
	return out
}

var (
	errProjDefault  = errors.New("기본 프로젝트는 지울 수 없습니다")
	errProjNotFound = errors.New("없는 프로젝트입니다")
)

// Remove: 지운 시각만 남긴다(폴더·파일은 건드리지 않음).
func (r *Registry) Remove(id string) (Project, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return Project{}, errProjNotFound
	}
	if p.Default || id == DefaultID {
		return Project{}, errProjDefault
	}
	now := time.Now()
	p.DeletedAt = &now
	if err := r.save(); err != nil {
		p.DeletedAt = nil
		return Project{}, err
	}
	r.forgetAllDirsLocked(id) // 목록에서 빼면 허용한 폴더 기록도 지운다(permdirs.go)
	return *p, nil
}

// 아직 프로젝트로 만들지 않은 root(~/dev) 아래 폴더들. 새 프로젝트를 만들 때 고를 수 있게.
func (r *Registry) Folders() []map[string]string {
	r.mu.Lock()
	used := map[string]bool{}
	for _, p := range r.list {
		if p.DeletedAt == nil {
			used[p.Dir] = true
		}
	}
	r.mu.Unlock()
	out := []map[string]string{}
	entries, _ := os.ReadDir(r.root)
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(r.root, e.Name())
		if real, err := filepath.EvalSymlinks(dir); err == nil && used[real] {
			continue
		}
		out = append(out, map[string]string{"name": e.Name(), "dir": dir})
	}
	return out
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("deleted") == "1" { // 지운 것만(보관함 표시용)
		writeJSON(w, s.projects.Deleted())
		return
	}
	list := s.projects.List()
	// 이름을 바꾸지 않은 기본 프로젝트는 화면 언어로 보여 준다(저장된 이름은 그대로).
	// 글자(번호 앞자리)는 저장된 값 그대로: 화면 언어마다 바꾸면 웹 새 번호(model.ts nextId)가 「D-01」·「기-NN」처럼 같은 프로젝트에 머리 둘을 만든다(12/13 검토, 개발총괄 결정)
	if name, ok := defaultName[langOf(r)]; ok {
		for i := range list {
			if list[i].ID == DefaultID && list[i].Name == "기본" {
				list[i].Name = name
			}
		}
	}
	writeJSON(w, list)
}

var defaultName = map[string]string{"en": "Default", "ja": "デフォルト", "zh-Hans": "默认", "zh-Hant": "預設", "es": "Predeterminado", "fr": "Par défaut"}

func (s *Server) listFolders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"root": s.root, "folders": s.projects.Folders()})
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var req newProject
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if strings.TrimSpace(req.Dir) != "" && actorOf(r) != "mac" { // 이미 있는 폴더(홈 등)를 프로젝트로 쓰는 것은 이 Mac에서만(보안 점검 ②)
		http.Error(w, "이미 있는 폴더를 프로젝트로 쓰는 것은 이 Mac에서만 할 수 있습니다", http.StatusForbidden)
		return
	}
	p, err := s.projects.Create(req)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	writeJSON(w, p)
}

// 기본 프로젝트에 있던 티켓을 새 프로젝트로 올릴 때 세션의 표시 정보만 바꾼다.
// 이미 돌고 있는 세션은 원래 폴더에서 계속 일한다.
// POST /api/sessions/{id}/title {"title"}: 티켓 이름 바꾸기. 처음 요청문은 meta.request에 남긴다(비우면 요청문으로 되돌림).
func (s *Server) setTitle(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	var in struct{ Title string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	title := clip(oneLine(cleanPaste(in.Title)), 80)
	title, req := sess.renameTitle(title)
	s.audit.log(actorOf(r), "rename", sess.ID, title)
	writeJSON(w, map[string]any{"ok": true, "title": title, "request": req})
}

func (sess *Session) renameTitle(title string) (string, string) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	meta := map[string]any{}
	if len(sess.Meta) > 0 {
		_ = json.Unmarshal(sess.Meta, &meta)
	}
	if meta == nil {
		meta = map[string]any{}
	}
	// 원문 없는 터미널도 빈 문자열을 보관해야 두 번째 변경 때 첫 제목이 원문이 되지 않는다.
	req, saved := meta["request"].(string)
	if !saved {
		req, _ = meta["text"].(string)
		if req == "" {
			req = sess.Prompt
		}
		meta["request"] = req
	}
	if title == "" {
		title = req
	}
	if title == "" {
		delete(meta, "text")
	} else {
		meta["text"] = title
	}
	b, _ := json.Marshal(meta)
	sess.Meta = b
	return title, req
}

func (s *Server) setMeta(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	var req struct {
		Project string `json:"project"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	s.projects.mu.Lock()
	ok := s.projects.find(req.Project) != nil
	s.projects.mu.Unlock()
	if !ok {
		http.Error(w, "모르는 프로젝트입니다", 400)
		return
	}
	sess.mu.Lock()
	sess.Project = req.Project
	// 이전 창이 보낸 meta에는 변경 전 제목·원문이 남아 있을 수 있다.
	// 현재 세션에서 프로젝트만 바꾼다. meta가 없으면 화면은 sess.Project를 쓴다.
	var meta map[string]json.RawMessage
	if json.Unmarshal(sess.Meta, &meta) == nil && meta != nil {
		meta["projectId"], _ = json.Marshal(req.Project)
		sess.Meta, _ = json.Marshal(meta)
	}
	sess.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

// DELETE /api/projects/{id}: 프로젝트 지우기(이 Mac 화면만). 살아 있는 세션이 있으면 409 has-sessions.
func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		writeCode(w, 403, "mac-only", "프로젝트는 이 Mac 화면에서만 지울 수 있습니다", nil)
		return
	}
	id := r.PathValue("id")
	if id == DefaultID {
		writeCode(w, 400, "default", errProjDefault.Error(), nil)
		return
	}
	s.mu.Lock()
	live := []string{}
	for sid, sess := range s.sessions {
		if sn := sess.snapshot(); sn.Project == id && !sn.Exited {
			live = append(live, sid)
		}
	}
	s.mu.Unlock()
	if len(live) > 0 {
		sort.Strings(live)
		writeCode(w, 409, "has-sessions", "이 프로젝트에 살아 있는 세션이 있습니다. 끝낸 뒤 지워 주세요", map[string]any{"sessions": live})
		return
	}
	p, err := s.projects.Remove(id)
	switch {
	case errors.Is(err, errProjNotFound):
		writeCode(w, 404, "not-found", err.Error(), nil)
		return
	case errors.Is(err, errProjDefault):
		writeCode(w, 400, "default", err.Error(), nil)
		return
	case err != nil:
		http.Error(w, err.Error(), 500)
		return
	}
	s.audit.log("mac", "project-delete", id, p.Name+" "+p.Letter+" "+p.Dir)
	writeJSON(w, map[string]any{"id": id, "deletedAt": p.DeletedAt.Format(time.RFC3339)})
}
