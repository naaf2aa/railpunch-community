package main

import (
	"slices"
	"strings"
	"testing"
)

// 권한 방식 고르기(12/10): 「알아서 고치기」면 Codex에 --approve-for-me 하나만, 위험한 옵션은 절대 없음
func TestCodexApproveForMe(t *testing.T) {
	withCodexMCP(t, false, "")
	for _, b := range []bool{false, true} {
		auto, err := command("codex", "", "auto-edit", b, "")
		if err != nil {
			t.Fatal(err)
		}
		ask, _ := command("codex", "", "ask", b, "")
		if !slices.Contains(auto, "--approve-for-me") || slices.Contains(ask, "--approve-for-me") {
			t.Fatalf("경계 %v: auto-edit만 --approve-for-me여야 함", b)
		}
		for _, a := range append(auto, ask...) {
			if strings.Contains(a, "dangerously") || strings.Contains(a, "approval_policy") || a == "-a" || a == "--ask-for-approval" || strings.Contains(a, "sandbox_mode") {
				t.Fatalf("경계 %v: 쓰지 않기로 한 옵션 %q", b, a)
			}
		}
		cl, _ := command("claude", "", "auto-edit", b, "")
		if slices.Contains(cl, "--approve-for-me") {
			t.Fatal("Claude에 Codex 옵션이 붙음")
		}
	}
}
