package main

// 배포판 화면 내주기(12/6 S34): -web <dist>면 같은 포트에서 웹 빌드를 내준다. 같은 출처라 Origin·쿠키가 따로 필요 없다.
//   - /api/…는 mux의 API 경로가 먼저 받는다. 여기 떨어진 /api/…(없는 API)는 HTML로 덮지 않고 404.
//   - 있는 파일은 그대로, 확장자 없는 경로는 index.html(화면 안 경로), 확장자 있는데 없는 파일은 404.
//   - 숨김 조각(.으로 시작)·_headers 같은 「_」 파일은 내주지 않는다. 폴더 목록도 안 보인다.
//   - 머리글은 web/dist/_headers(안내 서버 규칙)와 같게: CSP 등 보안 머리글, index.html·sw.js는 no-cache, /assets/는 1년 immutable.

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const webCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; worker-src 'self'; manifest-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

type webFiles struct{ dir string }

func newWebFiles(dir string) *webFiles { return &webFiles{dir: dir} }

func (wf *webFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "허용하지 않는 방법입니다", http.StatusMethodNotAllowed)
		return
	}
	p := path.Clean("/" + r.URL.Path)
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", webCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	for _, seg := range strings.Split(p, "/") {
		if strings.HasPrefix(seg, ".") || strings.HasPrefix(seg, "_") {
			http.NotFound(w, r)
			return
		}
	}
	file := p
	if p == "/" {
		file = "/index.html"
	}
	full := filepath.Join(wf.dir, filepath.FromSlash(file))
	if fi, err := os.Stat(full); err != nil || fi.IsDir() {
		if path.Ext(p) != "" || p == "/assets" || strings.HasPrefix(p, "/assets/") {
			http.NotFound(w, r)
			return
		}
		file, full = "/index.html", filepath.Join(wf.dir, "index.html") // 화면 안 경로
	}
	switch {
	case file == "/index.html" || file == "/sw.js":
		h.Set("Cache-Control", "no-cache")
	case strings.HasPrefix(file, "/assets/"):
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	default:
		h.Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, full)
}
