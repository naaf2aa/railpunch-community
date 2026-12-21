package main

// 1.4.1 DESIGN-tone2: 결과물 Quick Look(how:"look")과 휴대폰 미리 보기(GET outputs/file, as=json).

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func getFile(s *Server, actor, id, q string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/sessions/"+id+"/outputs/file?"+q, nil)
	r.SetPathValue("id", id)
	if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	s.outputFile(w, r)
	return w
}

func TestOutputLook(t *testing.T) {
	s, dir, _ := outAPIServer(t)
	var looked []string
	old := runLook
	runLook = func(real string) error { looked = append(looked, real); return nil }
	t.Cleanup(func() { runLook = old })
	body := func(p string) string { return `{"path":"` + p + `","how":"look"}` }
	if w := doOut(s.openOutput, "mac", "R-1", body("report.html")); w.Code != 200 {
		t.Fatalf("look %d %s", w.Code, w.Body)
	}
	real, _ := filepath.EvalSymlinks(filepath.Join(dir, "report.html"))
	if len(looked) != 1 || looked[0] != real {
		t.Fatalf("Quick Look 인자 %q", looked)
	}
	// 실행하지 않는 미리 보기라 실행 비트 파일도 되지만, 폴더·링크 탈출·민감 폴더·목록 밖은 안 된다
	if w := doOut(s.openOutput, "mac", "R-1", body("tool")); w.Code != 200 {
		t.Fatalf("실행 파일 look %d", w.Code)
	}
	for p, code := range map[string]int{"site.app": 403, "link.png": 403, "keys/id.png": 403, "notlisted.html": 404} {
		if w := doOut(s.openOutput, "mac", "R-1", body(p)); w.Code != code {
			t.Fatalf("%s look %d, 바람 %d", p, w.Code, code)
		}
	}
	if w := doOut(s.openOutput, "hook:R-1", "R-1", body("report.html")); w.Code != 403 {
		t.Fatalf("hook 행위자 look %d", w.Code)
	}
}

func TestOutputFilePreview(t *testing.T) {
	s, dir, _ := outAPIServer(t)
	png := []byte("\x89PNG\r\n\x1a\nfakepng")
	_ = os.WriteFile(filepath.Join(dir, "shot.png"), png, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "note.md"), []byte("# 제목\n본문"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "page.html"), []byte("<script>alert(1)</script>"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "bin.dat"), []byte{0, 1, 2, 0xff}, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "unlisted.md"), []byte("목록에 없음"), 0o644)
	big := make([]byte, outJSONMax+10)
	_ = os.WriteFile(filepath.Join(dir, "big.png"), big, 0o644)
	sess := s.sessions["R-1"]
	for _, p := range []string{"shot.png", "note.md", "page.html", "bin.dat", "big.png"} {
		sess.Outputs = append(sess.Outputs, Output{Kind: "file", Path: p})
	}

	// Mac 브라우저: 그림은 원본 바이트, 막는 머리
	w := getFile(s, "mac", "R-1", "path=shot.png")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != string(png) ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("그림 원본 %d %v", w.Code, w.Header())
	}
	// 휴대폰(as=json): 그림은 base64
	var o struct {
		Text, Mime, Data, Name string
		Binary                 bool
	}
	w = getFile(s, "device:abc", "R-1", "path=shot.png&as=json")
	_ = json.Unmarshal(w.Body.Bytes(), &o)
	if d, _ := base64.StdEncoding.DecodeString(o.Data); w.Code != 200 || o.Mime != "image/png" || string(d) != string(png) {
		t.Fatalf("그림 json %d %s", w.Code, w.Body)
	}
	// 글: md는 text/markdown, HTML은 원본으로 그리지 않고 글로만
	for p, mime := range map[string]string{"note.md": "text/markdown", "page.html": "text/html"} {
		o = struct {
			Text, Mime, Data, Name string
			Binary                 bool
		}{}
		w = getFile(s, "mac", "R-1", "path="+p)
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		if w.Code != 200 || o.Mime != mime || o.Text == "" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s 글 %d %s", p, w.Code, w.Body)
		}
	}
	// 그 밖·상한 넘음은 binary
	for _, q := range []string{"path=bin.dat", "path=big.png&as=json"} {
		o = struct {
			Text, Mime, Data, Name string
			Binary                 bool
		}{}
		w = getFile(s, "mac", "R-1", q)
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		if w.Code != 200 || !o.Binary || o.Data != "" || o.Text != "" {
			t.Fatalf("%s binary %d %s", q, w.Code, w.Body)
		}
	}
	// 막는 것: 목록 밖·링크 탈출·민감 폴더·폴더·없음·모르는 행위자
	cases := map[string]int{"notlisted.html": 404, "unlisted.md": 404, "link.png": 403, "keys/id.png": 403, "site.app": 403, "gone.png": 404, "../proj/report.html": 404, "": 404}
	for p, code := range cases {
		if w := getFile(s, "mac", "R-1", "path="+p); w.Code != code {
			t.Fatalf("%q: %d, 바람 %d", p, w.Code, code)
		}
	}
	for _, a := range []string{"", "unknown", "hook:R-1"} {
		if w := getFile(s, a, "R-1", "path=note.md"); w.Code != 403 {
			t.Fatalf("행위자 %q: %d", a, w.Code)
		}
	}
	b, _ := os.ReadFile(filepath.Join(s.state, "audit.log"))
	if !strings.Contains(string(b), "output-file") || strings.Contains(string(b), dir) {
		t.Fatalf("감사 기록(경로 전체 없이): %s", b)
	}
}

func TestEasySayOutputs(t *testing.T) {
	s, a := easyStarted(t)
	child := easyChild(t, s, a, "레포트")
	dir := t.TempDir()
	child.mu.Lock()
	child.Dir, child.Outputs = dir, []Output{{Kind: "file", Path: "out/report.pdf"}}
	child.mu.Unlock()
	text := "레포트를 저장했습니다: " + filepath.Join(dir, "out/report.pdf") + " 그리고 /tmp/whatever/other.png 도 있습니다.\n" +
		"아티팩트: https://claude.ai/artifact/sayArt001 PR: https://github.com/me/blog/pull/7 끝."
	s.easy.mu.Lock()
	outs := s.easySayOutputsLocked(text, a)
	s.easy.mu.Unlock()
	got := map[string]easySayOut{}
	for _, o := range outs {
		got[o.Kind] = o
	}
	if f := got["file"]; f.Session != child.ID || f.Path != "out/report.pdf" || f.Title != "report.pdf" {
		t.Fatalf("파일 결과물 %+v", outs)
	}
	if got["artifact"].URL != "https://claude.ai/artifact/sayArt001" || got["pr"].Title != "#7" {
		t.Fatalf("주소 결과물 %+v", outs)
	}
	for _, o := range outs {
		if o.Kind == "file" && strings.Contains(o.Path, "other.png") {
			t.Fatal("산출물에 없는 경로가 실림")
		}
	}
	// Stop으로 남는 비서 말 줄에 실린다
	a.mu.Lock()
	a.State = "idle"
	a.mu.Unlock()
	s.easyOnStop(a, text)
	items := easyRead(t, s).Items
	last := items[len(items)-1]
	if last.Role != "assistant" || len(last.Outputs) != 3 {
		t.Fatalf("비서 말 줄 outputs %+v", last)
	}
}

// 감사 검토 nit ③: Stop 훅이 빠져 직접 카드가 닫히지 않았어도 비서가 1분 넘게 쉬면 끝남(대화 끝 두 단추를 막지 않게)
func TestEasySelfCardIdleSafety(t *testing.T) {
	s, a := easyStarted(t)
	if out, bad := s.mcpCall(a, "railpunch_status", json.RawMessage(`{"ticket":"self","title":"캔버스"}`)); bad {
		t.Fatal(out)
	}
	var c *easyCard
	s.easy.mu.Lock()
	for _, x := range s.easy.st.Cards {
		if x.Self {
			c = x
		}
	}
	s.easy.mu.Unlock()
	view := func() string {
		s.easy.mu.Lock()
		defer s.easy.mu.Unlock()
		return s.easyViewLocked(c).State
	}
	idleFor(a, 10*time.Second)
	if st := view(); st != "working" {
		t.Fatalf("쉰 지 10초 %s(아직 working)", st)
	}
	idleFor(a, easySelfIdle+time.Second)
	if st := view(); st != "done" {
		t.Fatalf("쉰 지 1분 넘음 %s(done이어야)", st)
	}
}
