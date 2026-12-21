package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// S34: 배포판 화면 내주기 — 파일·화면 안 경로·캐시 머리·막는 경로, API 경로는 그대로.
func TestWebFiles(t *testing.T) {
	dir := t.TempDir()
	must := func(p, body string) {
		full := filepath.Join(dir, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must("index.html", "<!doctype html>INDEX")
	must("sw.js", "SW")
	must("assets/app-abc.js", "JS")
	must("favicon.svg", "<svg/>")
	must("_headers", "SECRET-ISH")
	must(".env", "X")
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4318", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir(), Web: dir})
	if err != nil {
		t.Fatal(err)
	}
	get := func(p string) (int, string, string) {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w.Code, w.Body.String(), w.Header().Get("Cache-Control")
	}
	for _, c := range []struct{ p, body, cache string }{
		{"/", "INDEX", "no-cache"},
		{"/sessions/R-1", "INDEX", "no-cache"},
		{"/sw.js", "SW", "no-cache"},
		{"/assets/app-abc.js", "JS", "immutable"},
		{"/favicon.svg", "<svg/>", "no-cache"},
	} {
		code, body, cache := get(c.p)
		if code != 200 || !strings.Contains(body, c.body) || !strings.Contains(cache, c.cache) {
			t.Errorf("%s: %d %q %q", c.p, code, body, cache)
		}
	}
	for _, p := range []string{"/assets/none.js", "/nope.png", "/_headers", "/.env", "/api/nothing-here", "/assets/"} {
		if code, body, _ := get(p); code != 404 || strings.Contains(body, "INDEX") {
			t.Errorf("%s: %d %q", p, code, body)
		}
	}
	if code, _, _ := get("/api/health"); code != 200 {
		t.Errorf("API 경로가 가려짐: %d", code)
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Error("CSP 없음")
	}
	if !s.origins["http://127.0.0.1:4318"] || !s.origins["http://localhost:4318"] {
		t.Error("같은 출처를 허용하지 않음")
	}
	// -web이 없으면 화면을 내주지 않는다(개발판)
	s2, _ := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	w = httptest.NewRecorder()
	s2.mux.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 404 {
		t.Errorf("개발판이 화면을 내줌: %d", w.Code)
	}
}

func TestConfigEnv(t *testing.T) {
	t.Setenv("HATCH_ADDR", "127.0.0.1:1")
	if envOr("ADDR", "d") != "127.0.0.1:1" {
		t.Fatal("옛 이름을 안 읽음")
	}
	t.Setenv("RAILPUNCH_ADDR", "127.0.0.1:2")
	if envOr("ADDR", "d") != "127.0.0.1:2" {
		t.Fatal("새 이름이 이기지 않음")
	}
	t.Setenv("RAILPUNCH_STATE", "/x")
	for _, kv := range childEnv() {
		if strings.HasPrefix(kv, "RAILPUNCH_ADDR=") || strings.HasPrefix(kv, "HATCH_ADDR=") || strings.HasPrefix(kv, "RAILPUNCH_STATE=") {
			t.Fatalf("세션에 실행 설정이 물려짐: %s", kv)
		}
	}
	s := &Server{addr: "127.0.0.1:4318"}
	env := strings.Join(s.sessionEnv("R-1", "tok", false), "\n")
	for _, k := range []string{"HATCH_HOOK_URL=http://127.0.0.1:4318/", "RAILPUNCH_HOOK_URL=http://127.0.0.1:4318/", "RAILPUNCH_MCP_URL=", "RAILPUNCH_HOOK_TOKEN=tok"} {
		if !strings.Contains(env, k) {
			t.Errorf("세션 환경에 %s 없음", k)
		}
	}
	withStateRoot(t, "/st")
	// sealKeyFile은 다른 시험이 임시 폴더로 바꿔 두므로 shim·boundary만 본다(wiki_seal.go 기본값도 curStateDir)
	if shimRoot() != "/st/shim" || boundaryFile() != "/st/boundary.json" {
		t.Fatal("상태 폴더를 안 따름")
	}
}

// S35: 상대 -web은 실행 파일(링크를 푼 것) 폴더 기준, 절대·~/는 그대로. release 로그 기본 경로.
func TestResolveWebAndLog(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "Railpunch.app", "Contents")
	_ = os.MkdirAll(filepath.Join(app, "Helpers"), 0o755)
	exe := filepath.Join(app, "Helpers", "railpunch-server")
	_ = os.WriteFile(exe, []byte("x"), 0o755)
	link := filepath.Join(d, "server-link")
	_ = os.Symlink(exe, link)
	want := filepath.Join(app, "Resources", "web")
	if real, err := filepath.EvalSymlinks(app); err == nil { // macOS 임시 폴더는 /private 아래
		want = filepath.Join(real, "Resources", "web")
	}
	if got := resolveWeb("../Resources/web", "/home/u", link); got != want {
		t.Fatalf("상대 -web: %s, want %s", got, want)
	}
	if resolveWeb("/abs/web", "/home/u", exe) != "/abs/web" || resolveWeb("~/w", "/home/u", exe) != "/home/u/w" || resolveWeb("", "/home/u", exe) != "" {
		t.Fatal("절대·~/·빈 값")
	}
	if logPath("", "release", "/st") != "/st/logs/server.log" || logPath("", "dev", "/st") != "" || logPath("/x.log", "dev", "/st") != "/x.log" {
		t.Fatal("로그 경로")
	}
}
