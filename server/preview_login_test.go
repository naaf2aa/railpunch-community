package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPreviewLogin(t *testing.T) {
	dir := t.TempDir()
	const origin = "http://127.0.0.1:14317"
	s := Server{webs: loadWebSessions(dir), origins: map[string]bool{origin: true}}
	login := s.previewLogin(dir)
	proof := newToken()
	check := func(o, body string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", origin+"/api/preview-login", strings.NewReader(body))
		req.Header.Set("Origin", o)
		req.Header.Set("Content-Type", "text/plain")
		w := httptest.NewRecorder()
		login(w, req)
		if w.Code != want {
			t.Fatalf("status %d, want %d", w.Code, want)
		}
	}
	approve := func() {
		if err := approvePreview(dir, strings.NewReader(webHash(proof))); err != nil {
			t.Fatal(err)
		}
	}
	check(origin, proof, http.StatusUnauthorized)
	approve()
	check("https://example.com", proof, 403)
	check(origin, newToken(), 401)
	check(origin, proof, 200)
	check(origin, proof, 401)
	approve()
	old := time.Now().Add(-3 * time.Minute)
	if err := os.Chtimes(filepath.Join(dir, "browser-approval"), old, old); err != nil {
		t.Fatal(err)
	}
	check(origin, proof, 401)
}

func TestPreviewDefaultDir(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state")
	old := customDefaultDir(state, false)
	fresh := customDefaultDir(state+string(filepath.Separator), true)
	if old != filepath.Join(state, "기본") || fresh != filepath.Join(home, "workspace-state", "기본") {
		t.Fatal(old, fresh)
	}
	for _, dir := range []string{old, fresh} {
		input, _ := json.Marshal(map[string]string{"file_path": filepath.Join(dir, "ok.txt")})
		if got := decideCheck("Write", input, dir, state); (len(got) > 0) != (dir == old) {
			t.Fatalf("%s %v", dir, got)
		}
		reg, err := loadRegistry(state, home, home, dir)
		if err != nil {
			t.Fatal(err)
		}
		if reg.find(DefaultID).Dir != old {
			t.Fatal("기존 경로 변경")
		}
	}
}

// Windows PowerShell 파이프(콘솔 입력 65001)가 붙이는 맨 앞 UTF-8 BOM 하나만 받아 주고,
// 그 밖의 형식 검사(64자리 hex, BOM 둘·중간 BOM, 다른 인코딩)는 그대로 막는다.
func TestApprovePreviewInputEncoding(t *testing.T) {
	const hash = "0123456789abcdef0123456789ABCDEF0123456789abcdef0123456789abcdef"
	want := strings.ToLower(hash)
	bom := "\ufeff"
	ok := map[string]string{
		"plain":    hash,
		"crlf":     hash + "\r\n",
		"bom":      bom + hash,
		"bom crlf": bom + hash + "\r\n",
		"spaces":   "  " + hash + " \r\n",
	}
	for name, in := range ok {
		dir := t.TempDir()
		if err := approvePreview(dir, strings.NewReader(in)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, err := os.ReadFile(filepath.Join(dir, "browser-approval"))
		if err != nil || string(b) != want {
			t.Fatalf("%s: 승인 파일 %q, %v", name, b, err)
		}
	}
	var utf16 strings.Builder
	utf16.WriteString("\xff\xfe")
	for _, c := range hash {
		utf16.WriteByte(byte(c))
		utf16.WriteByte(0)
	}
	bad := map[string]string{
		"bom twice":  bom + bom + hash,
		"bom middle": hash[:32] + bom + hash[32:],
		"bom end":    hash + bom,
		"space bom":  " " + bom + "x" + hash[1:],
		"short":      bom + hash[:63],
		"long":       bom + hash + "0",
		"not hex":    bom + "g" + hash[1:],
		"utf16le":    utf16.String(),
		"bom only":   bom,
	}
	for name, in := range bad {
		dir := t.TempDir()
		if err := approvePreview(dir, strings.NewReader(in)); err == nil {
			t.Fatalf("%s: 형식이 틀린 입력을 받음", name)
		}
		if _, err := os.Stat(filepath.Join(dir, "browser-approval")); !os.IsNotExist(err) {
			t.Fatalf("%s: 승인 파일이 생김", name)
		}
	}
}

func TestHostApprovalLang(t *testing.T) {
	for _, tc := range []struct{ override, all, messages, lang, want string }{
		{"ko", "en", "ja", "es", "ko"},
		{"", "ja_JP.UTF-8", "fr", "es", "ja"},
		{"", "", "es_MX.UTF-8", "ja", "es"},
		{"", "", "", "fr_CA@euro", "fr"},
		{"", "C.UTF-8", "ko", "ja", "en"},
		{"", "", "", "", "en"},
		{"de_DE", "", "", "fr", "en"},
		{"zh-Hans", "", "", "", "zh-Hans"},
		{"zh-Hant", "", "", "", "zh-Hant"},
		{"", "", "", "zh_HK.UTF-8", "zh-Hant"},
		{"", "", "", "zh_TW", "zh-Hant"},
		{"", "", "", "zh_CN", "zh-Hans"},
	} {
		t.Setenv("RAILPUNCH_LANG", tc.override)
		t.Setenv("LC_ALL", tc.all)
		t.Setenv("LC_MESSAGES", tc.messages)
		t.Setenv("LANG", tc.lang)
		if got := hostApprovalLang(); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

func TestHostApprovalText(t *testing.T) {
	for lang, button := range map[string]string{"en": "Connect", "ko": "연결", "ja": "接続", "es": "Conectar", "fr": "Se connecter", "zh-Hans": "连接", "zh-Hant": "連線"} {
		t.Setenv("RAILPUNCH_LANG", lang)
		prompt := tr(hostApprovalLang(), "직접 연 Railpunch 브라우저의 지문만 붙여 넣으세요. 다른 사람이 보낸 값은 승인하지 마세요.")
		next := tr(hostApprovalLang(), "2분 안에 브라우저에서 연결을 누르세요.")
		err := approvePreview(t.TempDir(), strings.NewReader("invalid"))
		if err == nil || !strings.Contains(err.Error(), "64") || !strings.Contains(next, button) || !strings.Contains(next, "2") || !strings.Contains(prompt, "Railpunch") {
			t.Errorf("%s: %s / %s / %v", lang, prompt, next, err)
		} else if lang != "ko" && strings.Contains(prompt+next+err.Error(), "세요") {
			t.Errorf("%s: untranslated", lang)
		}
	}
}
