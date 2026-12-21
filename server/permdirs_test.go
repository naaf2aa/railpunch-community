package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type dirFix struct {
	base, home, shop string
	reg              *Registry
	proj             Project
	s                *Server
}

// 실제 /private 아래 임시 폴더를 쓰므로 받지 않는 뿌리는 시험용으로 바꾼다(모양은 roots()와 같음).
func newDirFix(t *testing.T) *dirFix {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	for _, d := range []string{".ssh/sub", ".hatch", "Library/Keychains", "dev/shop/sub", "other/data", "other/a", "other/b", "dotfiles/gnupg", "X/deep/proj"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"sys/x", "Volumes/Disk/proj"} {
		_ = os.MkdirAll(filepath.Join(base, d), 0o700)
	}
	_ = os.Symlink(filepath.Join(home, "dotfiles", "gnupg"), filepath.Join(home, ".gnupg")) // stow 같은 도구: 비밀 자리가 링크
	_ = os.Symlink(filepath.Join(home, "X", "deep", "proj"), filepath.Join(home, "dev", "lnk"))
	reg, err := loadRegistry(filepath.Join(home, ".hatch"), home, filepath.Join(home, "dev"), filepath.Join(home, "dev", "기본"))
	if err != nil {
		t.Fatal(err)
	}
	reg.testRoots = &dirRoots{
		home:    home,
		secret:  []string{filepath.Join(home, ".ssh"), filepath.Join(home, ".hatch"), filepath.Join(home, "Library/Keychains"), filepath.Join(home, ".gnupg")},
		system:  []string{filepath.Join(home, "Library"), filepath.Join(base, "sys")},
		exact:   []string{"/", home},
		volRoot: filepath.Join(base, "Volumes"),
	}
	shop := filepath.Join(home, "dev", "shop")
	p, err := reg.Create(newProject{Name: "shop", Dir: shop})
	if err != nil {
		t.Fatal(err)
	}
	return &dirFix{base: base, home: home, shop: shop, reg: reg, proj: p, s: &Server{sessions: map[string]*Session{}, projects: reg}}
}

func caseInsensitiveFS(t *testing.T, dir string) bool {
	up := filepath.Join(filepath.Dir(dir), strings.ToUpper(filepath.Base(dir)))
	_, err := os.Stat(up)
	return err == nil && up != dir
}

// 받지 않는 폴더: 홈·시스템·볼륨 뿌리·비밀 자리와 그 조상·프로젝트 조상·작업 폴더 안·없음·상대 경로. 링크·..·대소문자로 돌아가도 같다.
func TestRememberDirRules(t *testing.T) {
	f := newDirFix(t)
	h := f.home
	_ = os.Symlink(filepath.Join(h, ".ssh"), filepath.Join(h, "other", "to-ssh"))
	_ = os.Symlink(filepath.Join(h, "other", "data"), filepath.Join(h, "other", "to-data"))
	_ = os.WriteFile(filepath.Join(h, "other", "file.txt"), []byte("x"), 0o600)
	cases := []struct{ raw, why string }{
		{"/", dirSystem},
		{h, dirSystem},
		{"~", dirSystem},
		{h + "/", dirSystem},
		{filepath.Join(h, ".ssh"), dirSecret},
		{filepath.Join(h, ".ssh", "sub"), dirSecret},
		{filepath.Join(h, ".hatch"), dirSecret},
		{filepath.Join(h, "Library", "Keychains"), dirSecret},
		{"~/.ssh", dirSecret},
		{filepath.Join(h, "other", "to-ssh"), dirSecret},                      // 링크
		{filepath.Join(h, "other", "to-ssh", "sub"), dirSecret},               // 링크 아래
		{filepath.Join(h, "other", "data", "..", "..", ".ssh"), dirSecret},    // ..
		{filepath.Join(h, "other", "to-data", "..", "..", ".ssh"), dirSecret}, // 링크 뒤 ..(실제 경로 기준으로 풀림)
		{filepath.Join(h, "Library"), dirSecret},                              // Keychains의 조상
		{filepath.Join(f.base, "sys", "x"), dirSystem},
		{filepath.Join(f.base, "Volumes"), dirSystem},
		{filepath.Join(f.base, "Volumes", "Disk"), dirSystem},
		{filepath.Join(h, "dev"), dirTooBroad},
		{f.shop, dirInside},
		{filepath.Join(f.shop, "sub"), dirInside},
		{filepath.Join(h, "nope"), dirMissing},
		{filepath.Join(h, "other", "file.txt"), dirMissing},
		{"other/data", dirInvalid},
		{"/tmp/a\nb", dirInvalid},
		{"", dirInvalid},
		{filepath.Join(h, "other", "data"), ""},
		{filepath.Join(h, "other", "to-data"), ""},
		{filepath.Join(f.base, "Volumes", "Disk", "proj"), ""},
	}
	if caseInsensitiveFS(t, filepath.Join(h, ".ssh")) {
		cases = append(cases,
			struct{ raw, why string }{filepath.Join(h, ".SSH"), dirSecret},
			struct{ raw, why string }{filepath.Join(strings.ToUpper(h[:2])+h[2:], ".ssh", "SUB"), dirSecret},
			struct{ raw, why string }{filepath.Join(h, "DEV"), dirTooBroad},
			struct{ raw, why string }{filepath.Join(h, "Dev", "Shop", "Sub"), dirInside},
		)
	}
	for _, c := range cases {
		real, why := f.reg.checkRemember(f.shop, c.raw)
		if why != c.why {
			t.Errorf("%q: 까닭 %q, 기대 %q (실제 %q)", c.raw, why, c.why, real)
		}
	}
	// 비밀 자리·프로젝트 폴더가 링크일 때 그 대상의 조상(감사 검토 1·2)
	for raw, want := range map[string]string{
		filepath.Join(h, "dotfiles"):          dirSecret,
		filepath.Join(h, "dotfiles", "gnupg"): dirSecret,
		filepath.Join(h, ".gnupg"):            dirSecret,
	} {
		if _, why := f.reg.checkRemember(f.shop, raw); why != want {
			t.Errorf("링크 비밀 %s: %q, 기대 %q", raw, why, want)
		}
	}
	lnk := filepath.Join(h, "dev", "lnk")
	for raw, want := range map[string]string{
		filepath.Join(h, "X"):                 dirTooBroad,
		filepath.Join(h, "X", "deep"):         dirTooBroad,
		filepath.Join(h, "X", "deep", "proj"): dirInside,
		filepath.Join(h, "other", "data"):     "",
	} {
		if _, why := f.reg.checkRemember(lnk, raw); why != want {
			t.Errorf("링크 프로젝트 %s: %q, 기대 %q", raw, why, want)
		}
	}
	// 이름 끝 공백은 다른 폴더(그 이름 그대로 본다)
	_ = os.MkdirAll(filepath.Join(h, "sp "), 0o700)
	if real, why := f.reg.checkRemember(f.shop, filepath.Join(h, "sp ")); why != "" || real != filepath.Join(h, "sp ") {
		t.Errorf("끝 공백: %q %q", real, why)
	}
	if _, why := f.reg.checkRemember(f.shop, filepath.Join(h, "sp")); why != dirMissing {
		t.Errorf("공백 뺀 이름: %q", why)
	}
	// 링크로 준 폴더는 실제 경로로, 대소문자는 디스크 그대로 기억한다
	data := filepath.Join(h, "other", "data")
	if real, _ := f.reg.checkRemember(f.shop, filepath.Join(h, "other", "to-data")); real != data {
		t.Fatalf("링크 풀기: %q", real)
	}
	if caseInsensitiveFS(t, data) {
		if real, why := f.reg.checkRemember(f.shop, filepath.Join(h, "OTHER", "Data")); why != "" || real != data {
			t.Fatalf("대소문자: %q %q", real, why)
		}
	}
}

// 기본 뿌리(시험용이 아닌 실제 값)도 홈·~/.ssh·/private·/를 받지 않는다.
func TestRememberDirDefaultRoots(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	reg := &Registry{home: home, path: filepath.Join(home, ".hatch", "projects.json")}
	for raw, want := range map[string]string{"/": dirSystem, home: dirSystem, "/private/tmp": dirSystem, "/tmp": dirSystem, "/usr/bin": dirSystem, "/etc": dirSystem} {
		if _, why := reg.checkRemember(filepath.Join(home, "dev", "x"), raw); why != want {
			t.Errorf("%s: %q, 기대 %q", raw, why, want)
		}
	}
	if fi, err := os.Stat(filepath.Join(home, ".ssh")); err == nil && fi.IsDir() {
		if _, why := reg.checkRemember(filepath.Join(home, "dev", "x"), "~/.ssh"); why != dirSecret {
			t.Errorf("~/.ssh: %q", why)
		}
	}
	if fi, err := os.Stat("/Users"); err == nil && fi.IsDir() {
		if _, why := reg.checkRemember(filepath.Join(home, "dev", "x"), "/Users"); why != dirSystem {
			t.Errorf("/Users: %q", why)
		}
	}
}

// 한도 20, 같은 폴더(링크·대소문자 포함)는 한 번만, 여럿 중 하나라도 받지 않으면 하나도 기억하지 않음, 지우기, 폴더 없음, 링크로 바꿔치기.
func TestRememberDirStore(t *testing.T) {
	f := newDirFix(t)
	id, h := f.proj.ID, f.home
	data := filepath.Join(h, "other", "data")
	added, why, err := f.reg.RememberDirs(id, []string{data}, RememberedDir{AddedFrom: "mac", FromSession: "S-01"})
	if err != nil || why != "" || len(added) != 1 || added[0].Path != data || added[0].AddedFrom != "mac" || added[0].AddedAt.IsZero() {
		t.Fatalf("더함: %+v %q %v", added, why, err)
	}
	_ = os.Symlink(data, filepath.Join(h, "other", "to-data"))
	for _, again := range []string{data, data + "/", filepath.Join(h, "other", "to-data")} {
		if added, why, err := f.reg.RememberDirs(id, []string{again}, RememberedDir{}); err != nil || why != "" || len(added) != 0 {
			t.Fatalf("다시 %q: %+v %q %v", again, added, why, err)
		}
	}
	// 하나라도 받지 않으면 아무것도 기억하지 않는다
	if added, why, _ := f.reg.RememberDirs(id, []string{filepath.Join(h, "other", "a"), filepath.Join(h, ".ssh")}, RememberedDir{}); why != dirSecret || len(added) != 0 {
		t.Fatalf("섞임: %+v %q", added, why)
	}
	if v, _ := f.reg.DirViews(id); len(v) != 1 {
		t.Fatalf("섞임 뒤 %d개", len(v))
	}
	// 한도: 19개 더 → 20개, 21번째와 두 개 묶음은 dirs-full로 하나도 더하지 않음
	for i := 0; i < 19; i++ {
		d := filepath.Join(h, "many", fmt.Sprint(i))
		_ = os.MkdirAll(d, 0o700)
		if _, why, err := f.reg.RememberDirs(id, []string{d}, RememberedDir{}); err != nil || why != "" {
			t.Fatalf("%d: %q %v", i, why, err)
		}
	}
	_ = os.MkdirAll(filepath.Join(h, "many", "x"), 0o700)
	if _, _, err := f.reg.RememberDirs(id, []string{filepath.Join(h, "many", "x")}, RememberedDir{}); !errors.Is(err, errDirsFull) {
		t.Fatalf("21번째: %v", err)
	}
	if _, _, err := f.reg.RememberDirs(id, []string{data}, RememberedDir{}); err != nil { // 이미 있는 것은 한도와 상관없이 통과
		t.Fatalf("한도에서 이미 있는 것: %v", err)
	}
	if _, err := f.reg.ForgetDir(id, filepath.Join(h, "many", "0")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.reg.ForgetDir(id, filepath.Join(h, "many", "0")); !errors.Is(err, errDirNotFound) {
		t.Fatalf("두 번 지우기: %v", err)
	}
	if _, _, err := f.reg.RememberDirs(id, []string{filepath.Join(h, "many", "x"), filepath.Join(h, "other", "b")}, RememberedDir{}); !errors.Is(err, errDirsFull) {
		t.Fatalf("한 자리에 둘: %v", err)
	}
	if _, _, err := f.reg.RememberDirs(id, []string{filepath.Join(h, "many", "x")}, RememberedDir{}); err != nil {
		t.Fatalf("지운 자리에: %v", err)
	}
	// Project JSON(GET /api/projects·PATCH 응답)에 기록이 실리지 않는다(감사 검토 3)
	for _, p := range f.reg.List() {
		if b, _ := json.Marshal(p); strings.Contains(string(b), "many") || strings.Contains(string(b), `"dirs"`) {
			t.Fatalf("Project JSON에 기록: %s", b)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(h, ".hatch", "projects.json")); strings.Contains(string(b), "many") {
		t.Fatal("projects.json에 기록")
	}
	if fi, err := os.Stat(f.reg.dirsPath()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("projdirs.json: %v %v", fi, err)
	}
	// 다시 읽어도 남아 있다(projdirs.json)
	reg2, err := loadRegistry(filepath.Join(h, ".hatch"), h, filepath.Join(h, "dev"), filepath.Join(h, "dev", "기본"))
	if err != nil {
		t.Fatal(err)
	}
	reg2.testRoots = f.reg.testRoots
	if v, _ := reg2.DirViews(id); len(v) != maxProjectDirs {
		t.Fatalf("다시 읽기: %d", len(v))
	}
	// 폴더 없음: 기록은 남고 missing. 링크로 바꿔치기(기록한 자리가 비밀 자리를 가리킴): blocked
	_ = os.RemoveAll(filepath.Join(h, "many", "1"))
	_ = os.RemoveAll(filepath.Join(h, "many", "2"))
	_ = os.Symlink(filepath.Join(h, ".ssh"), filepath.Join(h, "many", "2"))
	_ = os.RemoveAll(filepath.Join(h, "many", "3"))
	_ = os.Symlink(filepath.Join(h, "other", "b"), filepath.Join(h, "many", "3"))
	v, _ := f.reg.DirViews(id)
	got := map[string]DirView{}
	for _, e := range v {
		got[e.Path] = e
	}
	if e := got[filepath.Join(h, "many", "1")]; !e.Missing || e.Blocked != "" {
		t.Fatalf("없음: %+v", e)
	}
	if e := got[filepath.Join(h, "many", "2")]; e.Missing || e.Blocked != dirSecret {
		t.Fatalf("비밀로 바꿔치기: %+v", e)
	}
	if e := got[filepath.Join(h, "many", "3")]; e.Blocked != "moved" {
		t.Fatalf("다른 곳으로 바꿔치기: %+v", e)
	}
	if e := got[data]; e.Missing || e.Blocked != "" {
		t.Fatalf("멀쩡한 것: %+v", e)
	}
	// 프로젝트를 목록에서 빼면 기록도 지운다
	if _, err := f.reg.Remove(id); err != nil {
		t.Fatal(err)
	}
	if len(f.reg.dirs[id]) != 0 {
		t.Fatalf("지운 프로젝트 기록: %+v", f.reg.dirs[id])
	}
	if b, _ := os.ReadFile(f.reg.dirsPath()); strings.Contains(string(b), data) {
		t.Fatalf("지운 프로젝트 기록이 파일에 남음: %s", b)
	}
	if _, err := f.reg.DirViews(id); !errors.Is(err, errProjNotFound) {
		t.Fatalf("지운 프로젝트 목록: %v", err)
	}
}

// API: GET 목록(missing·limit), DELETE ?path=(휴대폰도 본인 확인 없이), 권한 답이 부르는 rememberDirFor의 4xx 코드
func TestRememberDirAPI(t *testing.T) {
	f := newDirFix(t)
	id, h := f.proj.ID, f.home
	data := filepath.Join(h, "other", "data")
	call := func(method, path, actor string, fn func(w *httptest.ResponseRecorder, r *http.Request)) *httptest.ResponseRecorder {
		u := "/api/projects/" + id + "/dirs"
		if path != "" {
			u += "?path=" + url.QueryEscape(path)
		}
		r := httptest.NewRequest(method, u, nil)
		r.SetPathValue("id", id)
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		w := httptest.NewRecorder()
		fn(w, r)
		return w
	}
	remember := func(actor string, dirs ...string) *httptest.ResponseRecorder {
		return call("POST", "", actor, func(w *httptest.ResponseRecorder, r *http.Request) { f.s.rememberDirFor(w, r, id, "S-07", dirs) })
	}
	list := func() []DirView {
		w := call("GET", "", "mac", func(w *httptest.ResponseRecorder, r *http.Request) { f.s.listProjectDirs(w, r) })
		var out struct {
			Dirs  []DirView `json:"dirs"`
			Limit int       `json:"limit"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Limit != maxProjectDirs {
			t.Fatalf("목록: %d %s", w.Code, w.Body)
		}
		return out.Dirs
	}
	for raw, code := range map[string]string{filepath.Join(h, ".ssh"): "dir-secret", h: "dir-system", filepath.Join(h, "dev"): "dir-too-broad", f.shop: "dir-inside", filepath.Join(h, "nope"): "dir-missing"} {
		if w := remember("mac", raw); w.Code != 400 || !strings.Contains(w.Body.String(), `"`+code+`"`) || !strings.Contains(w.Body.String(), `"reason"`) {
			t.Fatalf("%s: %d %s", raw, w.Code, w.Body)
		}
	}
	if w := remember("mac"); w.Code != 400 || !strings.Contains(w.Body.String(), "not-dirs") {
		t.Fatalf("빈 제안: %d %s", w.Code, w.Body)
	}
	if w := remember("device:d1", data); w.Code != 200 {
		t.Fatalf("휴대폰에서 더함: %d %s", w.Code, w.Body)
	}
	l := list()
	if len(l) != 1 || l[0].Path != data || l[0].AddedFrom != "phone" || l[0].FromSession != "S-07" || l[0].Missing {
		t.Fatalf("목록: %+v", l)
	}
	for i := 0; i < maxProjectDirs-1; i++ {
		d := filepath.Join(h, "many", fmt.Sprint(i))
		_ = os.MkdirAll(d, 0o700)
		if w := remember("mac", d); w.Code != 200 {
			t.Fatalf("%d: %d %s", i, w.Code, w.Body)
		}
	}
	if w := remember("mac", filepath.Join(h, "other", "a")); w.Code != 400 || !strings.Contains(w.Body.String(), "dirs-full") || !strings.Contains(w.Body.String(), `"limit":20`) {
		t.Fatalf("한도: %d %s", w.Code, w.Body)
	}
	_ = os.RemoveAll(data)
	if l := list(); !l[0].Missing {
		t.Fatalf("폴더 없음: %+v", l[0])
	}
	del := func(path, actor string) *httptest.ResponseRecorder {
		return call("DELETE", path, actor, func(w *httptest.ResponseRecorder, r *http.Request) { f.s.deleteProjectDir(w, r) })
	}
	if w := del(data, "device:d1"); w.Code != 200 || strings.Contains(w.Body.String(), `"path":"`+data+`"`) {
		t.Fatalf("휴대폰에서 지우기: %d %s", w.Code, w.Body)
	}
	if w := del(data, "mac"); w.Code != 404 || !strings.Contains(w.Body.String(), "dir-not-found") {
		t.Fatalf("두 번 지우기: %d %s", w.Code, w.Body)
	}
	if len(list()) != maxProjectDirs-1 {
		t.Fatal("지운 뒤 개수")
	}
	r := httptest.NewRequest("GET", "/api/projects/zz/dirs", nil)
	r.SetPathValue("id", "zz")
	w := httptest.NewRecorder()
	f.s.listProjectDirs(w, r)
	if w.Code != 404 {
		t.Fatalf("모르는 프로젝트: %d", w.Code)
	}
}
