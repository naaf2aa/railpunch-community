package main

// 새 요청 「묻기」는 늘 묻기(12/13 사용자 결정, 1.4.1): ask → Claude --permission-mode default,
// agent-default(빈 값 포함) → 권한 인자 없음(1.4.0까지의 「묻기」), auto-edit → acceptEdits 그대로.

import (
	"slices"
	"strings"
	"testing"
)

// permModeOf: 실행 인자에서 --permission-mode 값(없으면 "").
func permModeOf(args []string) string {
	for i, a := range args {
		if a == "--permission-mode" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func TestPermissionModeArgs(t *testing.T) {
	withCodexMCP(t, false, "")
	for _, b := range []bool{false, true} {
		for perm, want := range map[string]string{permAsk: "default", permAutoEdit: "acceptEdits", permAgentDefault: "", "": ""} {
			args, err := command("claude", "", perm, b, "")
			if err != nil {
				t.Fatal(err)
			}
			if got := permModeOf(args); got != want {
				t.Fatalf("경계 %v Claude %q: --permission-mode %q, 바라는 값 %q", b, perm, got, want)
			}
			if n := strings.Count(strings.Join(args, " "), "--permission-mode"); n > 1 {
				t.Fatalf("경계 %v Claude %q: --permission-mode가 %d번", b, perm, n)
			}
		}
		// Codex: 「묻기」·「설정 따르기」는 인자를 더하지 않는다(사용자 config.toml 승인 정책 그대로), auto-edit만 --approve-for-me
		for _, perm := range []string{permAsk, permAgentDefault, ""} {
			args, _ := command("codex", "", perm, b, "")
			if slices.Contains(args, "--approve-for-me") || slices.Contains(args, "--permission-mode") || slices.Contains(args, "-a") {
				t.Fatalf("경계 %v Codex %q: %v", b, perm, args)
			}
		}
	}
}

func TestValidPermission(t *testing.T) {
	for _, p := range []string{"", "ask", "auto-edit", "agent-default"} {
		if !validPermission(p) {
			t.Fatalf("%q가 거절됨", p)
		}
	}
	for _, p := range []string{"auto", "bypassPermissions", "default", "ASK", "ask "} {
		if validPermission(p) {
			t.Fatalf("%q가 받아들여짐", p)
		}
	}
}

// createSession: 고른 칸이 실제 실행 인자로, 모르는 값은 세션을 열지 않고 400.
func TestCreateSessionPermission(t *testing.T) {
	s, _, calls := chromeSrv(t)
	for perm, want := range map[string]string{"ask": "default", "auto-edit": "acceptEdits", "agent-default": ""} {
		w := chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"claude","prompt":"","permission":"`+perm+`"}`)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", perm, w.Code, w.Body)
		}
		if got := permModeOf((*calls)[len(*calls)-1].args); got != want {
			t.Fatalf("%s: --permission-mode %q", perm, got)
		}
	}
	// 칸 없이 온 요청(옛 클라이언트 일부·앱의 셸 열기)은 설정 따르기
	chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"claude","prompt":""}`)
	if got := permModeOf((*calls)[len(*calls)-1].args); got != "" {
		t.Fatalf("빈 값: %q", got)
	}
	n := len(*calls)
	if w := chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"claude","prompt":"","permission":"bypassPermissions"}`); w.Code != 400 || len(*calls) != n {
		t.Fatalf("모르는 값: %d, 연 세션 %d", w.Code, len(*calls)-n)
	}
	// 셸은 칸을 쓰지 않는다(앱은 "ask"를 보냄)
	if w := chromeCreate(s, "mac", `{"project":"`+DefaultID+`","agent":"zsh","prompt":"","permission":"ask"}`); w.Code != 200 {
		t.Fatalf("셸: %d", w.Code)
	}
}
