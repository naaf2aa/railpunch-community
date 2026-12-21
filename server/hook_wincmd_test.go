package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWinHookCommandQuoting(t *testing.T) {
	none := func(string) string { return "" }
	ret := func(s string) func(string) string { return func(string) string { return s } }
	aliasExe := `C:\Users\qa\AppData\Local\Railpunch\hook\0123456789ab\railpunch.exe`
	cases := []struct {
		exe          string
		short, alias func(string) string
		want         string
	}{
		{`C:\Users\qa\AppData\Local\RailpunchPreview\railpunch.exe`, none, none, `C:/Users/qa/AppData/Local/RailpunchPreview/railpunch.exe codex-hook event`},
		{`C:\Users\홍길동\Railpunch\railpunch.exe`, none, none, `C:/Users/홍길동/Railpunch/railpunch.exe codex-hook event`},
		{`C:\Program Files (x86)\R & D\railpunch.exe`, ret(`C:\PROGRA~2\R_D~1\railpunch.exe`), ret(aliasExe), `C:/PROGRA~2/R_D~1/railpunch.exe codex-hook event`}, // 8.3이 있으면 별칭보다 먼저
		{`C:\Users\Kim Lee\railpunch.exe`, ret(`C:\Users\KIMLEE~1\railpunch.exe`), none, `C:/Users/KIMLEE~1/railpunch.exe codex-hook event`},
		// 8.3 없음: LocalAppData 연결
		{`D:\R & D (테스트) x\railpunch.exe`, none, ret(aliasExe), `C:/Users/qa/AppData/Local/Railpunch/hook/0123456789ab/railpunch.exe codex-hook event`},
		{`C:\Users\Kim Lee\railpunch.exe`, ret(`C:\Users\Kim Lee\railpunch.exe`), ret(aliasExe), `C:/Users/qa/AppData/Local/Railpunch/hook/0123456789ab/railpunch.exe codex-hook event`}, // 8.3 꺼짐: 긴 이름이 그대로 옴
		// 별칭도 없거나 안전하지 않으면 예전처럼 인용
		{`C:\Users\Kim Lee\railpunch.exe`, none, none, `"C:/Users/Kim Lee/railpunch.exe" codex-hook event`},
		{`C:\Users\Kim Lee\railpunch.exe`, none, ret(`C:\Users\Kim Lee\AppData\Local\Railpunch\hook\0123456789ab\railpunch.exe`), `"C:/Users/Kim Lee/railpunch.exe" codex-hook event`},
	}
	for _, c := range cases {
		if got := winHookCommand(c.exe, "event", c.short, c.alias); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.exe, got, c.want)
		}
	}
	// 예전 꼴이 인용하지 않던 셸 특수 글자도 이제 안전하지 않다고 본다
	for _, bad := range []string{`C:\a'b\x.exe`, `C:\a%PATH%\x.exe`, `C:\a^b\x.exe`, `C:\a!b\x.exe`, `C:\a,b\x.exe`, `C:\a;b\x.exe`, "C:\\a`b\\x.exe", `C:\a$b\x.exe`, `C:\a@b\x.exe`, `C:\a+b\x.exe`, `~\x.exe`, `-x.exe`} {
		if hookPathSafe(winSlash(bad)) {
			t.Errorf("안전하다고 봄: %s", bad)
		}
	}
}

// 안전한 경로에서는 예전 codexHookCommand와 바이트까지 같다(Codex /hooks 신뢰 해시 유지).
func TestWinHookCommandKeepsCodexTrust(t *testing.T) {
	old := func(exe, mode string) string {
		path := strings.ReplaceAll(exe, `\`, "/")
		if strings.ContainsAny(path, " &()") {
			path = `"` + path + `"`
		}
		return path + " codex-hook " + mode
	}
	for _, exe := range []string{`C:\Users\qa\AppData\Local\RailpunchPreview\railpunch.exe`, `D:\tools\railpunch-1.4.1\railpunch.exe`, `C:\Users\홍길동\rp\railpunch.exe`} {
		for _, mode := range []string{"event", "wait=1", "decide=1"} {
			touch := func(string) string {
				t.Fatalf("안전한 경로에서 파일 시스템을 건드림: %s", exe)
				return ""
			}
			if got, want := winHookCommand(exe, mode, touch, touch), old(exe, mode); got != want {
				t.Fatalf("%s %s: %s != %s", exe, mode, got, want)
			}
		}
	}
}

func withHookOS(t *testing.T, goos, exe string) {
	t.Helper()
	oldOS, oldExe := hookGOOS, hookExe
	hookGOOS, hookExe = goos, func() (string, error) { return exe, nil }
	t.Cleanup(func() { hookGOOS, hookExe = oldOS, oldExe })
}

// Windows: Claude 네 훅(상태·권한·관문·statusLine)과 Codex -c hooks가 모두 하위 명령이고 sh·curl·토큰 변수가 없다.
func TestClaudeSettingsWindowsNative(t *testing.T) {
	withHookOS(t, "windows", `C:\Program Files\Railpunch\railpunch.exe`)
	var m struct {
		Hooks      map[string][]struct{ Hooks []struct{ Command string } }
		StatusLine *struct{ Command string }
	}
	st := claudeSettings(t.TempDir())
	if err := json.Unmarshal([]byte(st), &m); err != nil {
		t.Fatal(err)
	}
	modes := map[string]bool{}
	for ev, groups := range m.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				if !strings.HasPrefix(h.Command, `"C:/Program Files/Railpunch/railpunch.exe" codex-hook `) {
					t.Fatalf("%s: %s", ev, h.Command)
				}
				modes[strings.TrimPrefix(h.Command, `"C:/Program Files/Railpunch/railpunch.exe" codex-hook `)] = true
			}
		}
	}
	if m.StatusLine != nil {
		modes[strings.TrimPrefix(m.StatusLine.Command, `"C:/Program Files/Railpunch/railpunch.exe" codex-hook `)] = true
	}
	for _, want := range []string{"event", "wait=1", "decide=1"} {
		if !modes[want] {
			t.Fatalf("%s 없음: %v", want, modes)
		}
	}
	if m.StatusLine != nil && !modes["status=1"] {
		t.Fatalf("statusLine: %s", m.StatusLine.Command)
	}
	args := strings.Join(codexArgs(false), "\n")
	for _, s := range []string{st, args[strings.Index(args, "hooks."):]} {
		for _, bad := range []string{"curl", "HATCH_HOOK_TOKEN", "$HATCH", "/dev/null", "exit 2"} {
			if strings.Contains(s, bad) {
				t.Fatalf("Windows 훅에 sh 꼴이 남음(%s)", bad)
			}
		}
	}
}

// Windows가 아니면 sh 꼴 그대로(macOS 회귀 없음).
func TestClaudeSettingsUnixUnchanged(t *testing.T) {
	withHookOS(t, "darwin", `/Applications/Railpunch.app/Contents/MacOS/railpunch`)
	st := claudeSettings("")
	for _, c := range []string{hookCmd, permHookCmd, preToolHookCmd} {
		b, _ := json.Marshal(c)
		if !strings.Contains(st, string(b)) {
			t.Fatalf("sh 꼴이 빠짐: %s", c)
		}
	}
	if strings.Contains(st, "codex-hook") || strings.Contains(strings.Join(codexArgs(false), " "), "codex-hook") {
		t.Fatal("macOS에 하위 명령이 섞임")
	}
}

// statusLine 하위 명령: ?status=1로 보내고 화면에는 아무것도 내지 않는다.
func TestNativeHookStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.RawQuery != "status=1" || r.Header.Get("Authorization") != "Bearer tok" || string(b) != "{}" {
			t.Errorf("bad request %s", r.URL.RawQuery)
		}
		io.WriteString(w, "보이면 안 됨")
	}))
	defer srv.Close()
	t.Setenv("HATCH_HOOK_TOKEN", "tok")
	t.Setenv("HATCH_HOOK_URL", srv.URL+"/api/hook/R-1")
	var out strings.Builder
	if err := nativeHook("status=1", strings.NewReader("{}"), &out); err != nil || out.Len() != 0 {
		t.Fatal(err, out.String())
	}
}
