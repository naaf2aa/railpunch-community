package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func doOut(h http.HandlerFunc, actor, id, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.SetPathValue("id", id)
	if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

// 세션 폴더: report.html(보통), run.sh(실행), bin(실행 비트), link.png(밖으로 나가는 링크), gone.png(목록엔 있지만 없음)
func outAPIServer(t *testing.T) (*Server, string, *[][]string) {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "proj")
	outside := filepath.Join(home, "elsewhere")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.MkdirAll(outside, 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	w := func(p string, mode os.FileMode) { _ = os.WriteFile(filepath.Join(dir, p), []byte("x"), mode) }
	w("report.html", 0o644)
	w("run.sh", 0o644)
	w("tool", 0o755)
	_ = os.WriteFile(filepath.Join(outside, "secret.png"), []byte("x"), 0o644)
	_ = os.Symlink(filepath.Join(outside, "secret.png"), filepath.Join(dir, "link.png"))
	_ = os.WriteFile(filepath.Join(home, ".ssh", "id.png"), []byte("x"), 0o600)
	_ = os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(dir, "keys"))
	_ = os.MkdirAll(filepath.Join(dir, "site.app"), 0o755)
	state := t.TempDir()
	s := &Server{sessions: map[string]*Session{}, audit: newAudit(state), shelf: loadShelf(state), state: state}
	files := []string{"report.html", "run.sh", "tool", "link.png", "gone.png", "keys/id.png", "site.app"}
	var outs []Output
	for _, f := range files {
		outs = append(outs, Output{Kind: "file", Path: f})
	}
	outs = append(outs, Output{Kind: "artifact", URL: "https://claude.ai/artifact/AAAAbbbbccccddddeeeeffff"})
	s.sessions["R-1"] = &Session{ID: "R-1", Dir: dir, Outputs: outs, Artifacts: []string{"https://claude.ai/artifact/AAAAbbbbccccddddeeeeffff"}}
	var calls [][]string
	old := runOpen
	runOpen = func(args ...string) error { calls = append(calls, args); return nil }
	t.Cleanup(func() { runOpen = old })
	outCheckMu.Lock()
	outCheckCache = map[string]outCheck{}
	outCheckMu.Unlock()
	return s, dir, &calls
}

// S50: open·reveal 허용과 거절
func TestOpenOutput(t *testing.T) {
	s, dir, calls := outAPIServer(t)
	body := func(p, how string) string {
		b, _ := json.Marshal(map[string]string{"path": p, "how": how})
		return string(b)
	}
	if w := doOut(s.openOutput, "mac", "R-1", body("report.html", "open")); w.Code != 200 {
		t.Fatalf("보통 파일 open: %d %s", w.Code, w.Body)
	}
	real, _ := filepath.EvalSymlinks(filepath.Join(dir, "report.html"))
	if got := strings.Join((*calls)[0], " "); got != "-- "+real {
		t.Fatalf("open 인자: %q", got)
	}
	for _, p := range []string{"run.sh", "tool", "site.app"} {
		if w := doOut(s.openOutput, "mac", "R-1", body(p, "open")); w.Code != 403 || !strings.Contains(w.Body.String(), "error") {
			t.Fatalf("실행 파일 %s open: %d", p, w.Code)
		}
		if w := doOut(s.openOutput, "mac", "R-1", body(p, "reveal")); w.Code != 200 {
			t.Fatalf("실행 파일 %s reveal: %d", p, w.Code)
		}
	}
	if last := (*calls)[len(*calls)-1]; last[0] != "-R" || last[1] != "--" {
		t.Fatalf("reveal 인자: %q", last)
	}
	cases := map[string]int{"link.png": 403, "keys/id.png": 403, "gone.png": 404, "notlisted.html": 404, "../proj/report.html": 404}
	for p, code := range cases {
		if w := doOut(s.openOutput, "mac", "R-1", body(p, "reveal")); w.Code != code {
			t.Fatalf("%s: %d, 바람 %d", p, w.Code, code)
		}
	}
	for _, how := range []string{"open", "reveal"} {
		if w := doOut(s.openOutput, "device:abc", "R-1", body("report.html", how)); w.Code != 200 {
			t.Fatalf("휴대폰에서 %s: %d", how, w.Code)
		}
	}
	if w := doOut(s.openOutput, "device:abc", "R-1", body("run.sh", "open")); w.Code != 403 {
		t.Fatalf("휴대폰에서 실행 파일 open: %d", w.Code)
	}
	for _, a := range []string{"", "unknown", "hook:R-1"} {
		if w := doOut(s.openOutput, a, "R-1", body("report.html", "open")); w.Code != 403 {
			t.Fatalf("행위자 %q: %d", a, w.Code)
		}
	}
	if w := doOut(s.openOutput, "mac", "없음", body("report.html", "open")); w.Code != 404 {
		t.Fatalf("없는 세션: %d", w.Code)
	}
	if w := doOut(s.openOutput, "mac", "R-1", `{"path":"report.html","how":"run"}`); w.Code != 400 {
		t.Fatalf("모르는 how: %d", w.Code)
	}
	// 감사 기록은 확장자만
	b, _ := os.ReadFile(filepath.Join(s.state, "audit.log"))
	if !strings.Contains(string(b), `"detail":".html"`) || strings.Contains(string(b), dir) {
		t.Fatalf("감사 기록: %s", b)
	}
}

// S50: hook 토큰은 s.auth에서 막힌다(주 토큰·짝 맺은 기기만)
func TestOutputsNeedMainToken(t *testing.T) {
	s, _, _ := outAPIServer(t)
	s.token = strings.Repeat("a", 48)
	s.origins = map[string]bool{}
	s.sessions["R-1"].hookToken = strings.Repeat("b", 48)
	for _, h := range []http.HandlerFunc{s.openOutput, s.checkOutputs, s.removeOutputs} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{}`))
		r.SetPathValue("id", "R-1")
		r.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 48))
		w := httptest.NewRecorder()
		s.auth(h)(w, r)
		if w.Code != 401 {
			t.Fatalf("hook 토큰이 통과: %d", w.Code)
		}
	}
}

// S50: check는 kind file만, missing·blocked, 10초 캐시
func TestCheckOutputs(t *testing.T) {
	s, dir, _ := outAPIServer(t)
	w := doOut(s.checkOutputs, "device:abc", "R-1", `{}`)
	var got map[string][]string
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	sort.Strings(got["missing"])
	if w.Code != 200 || strings.Join(got["missing"], ",") != "gone.png,site.app" {
		t.Fatalf("missing: %d %v", w.Code, got)
	}
	if len(got["blocked"]) != 2 {
		t.Fatalf("blocked: %v", got["blocked"])
	}
	_ = os.Remove(filepath.Join(dir, "report.html"))
	_ = json.Unmarshal(doOut(s.checkOutputs, "mac", "R-1", `{}`).Body.Bytes(), &got)
	if len(got["missing"]) != 2 {
		t.Fatal("10초 캐시가 안 됨")
	}
	old := checkCacheFor
	checkCacheFor = 0
	defer func() { checkCacheFor = old }()
	time.Sleep(time.Millisecond)
	_ = json.Unmarshal(doOut(s.checkOutputs, "mac", "R-1", `{}`).Body.Bytes(), &got)
	if len(got["missing"]) != 3 {
		t.Fatalf("다시 확인: %v", got["missing"])
	}
	if w := doOut(s.checkOutputs, "mac", "없음", `{}`); w.Code != 404 {
		t.Fatalf("없는 세션: %d", w.Code)
	}
}

// S50: remove(파일·아티팩트+옛 Artifacts), 보관 항목은 shelf.json에도
func TestRemoveOutputs(t *testing.T) {
	s, _, _ := outAPIServer(t)
	if w := doOut(s.removeOutputs, "mac", "R-1", `{"kind":"file","path":"run.sh"}`); w.Code != 200 {
		t.Fatalf("파일 빼기: %d", w.Code)
	}
	if w := doOut(s.removeOutputs, "mac", "R-1", `{"kind":"artifact","url":"https://claude.ai/artifact/AAAAbbbbccccddddeeeeffff"}`); w.Code != 200 {
		t.Fatalf("아티팩트 빼기: %d", w.Code)
	}
	sess := s.sessions["R-1"]
	for _, o := range sess.Outputs {
		if o.Path == "run.sh" || o.Kind == "artifact" {
			t.Fatalf("남음: %+v", o)
		}
	}
	if len(sess.Artifacts) != 0 {
		t.Fatalf("옛 Artifacts가 남음: %v", sess.Artifacts)
	}
	s.shelf.items = []ShelfItem{{ID: "A-1", Status: "archived", Outputs: []Output{{Kind: "pr", URL: "https://github.com/a/b/pull/1"}, {Kind: "file", Path: "x.png"}}}}
	if w := doOut(s.removeOutputs, "device:abc", "A-1", `{"kind":"pr","url":"https://github.com/a/b/pull/1"}`); w.Code != 200 {
		t.Fatalf("보관 빼기: %d", w.Code)
	}
	b, _ := os.ReadFile(filepath.Join(s.state, "shelf.json"))
	if strings.Contains(string(b), "pull/1") || !strings.Contains(string(b), "x.png") {
		t.Fatalf("shelf.json: %s", b)
	}
	for body, code := range map[string]int{`{"kind":"file"}`: 400, `{"kind":"pr"}`: 400, `{"kind":"x","url":"u"}`: 400} {
		if w := doOut(s.removeOutputs, "mac", "R-1", body); w.Code != code {
			t.Fatalf("%s: %d", body, w.Code)
		}
	}
	if w := doOut(s.removeOutputs, "mac", "없음", `{"kind":"file","path":"a"}`); w.Code != 404 {
		t.Fatalf("없는 세션: %d", w.Code)
	}
}
