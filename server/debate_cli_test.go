package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestDebateArgs(t *testing.T) {
	for agent, flags := range map[string][]string{
		"claude": {"--tools||--strict-mcp-config", "--no-session-persistence", "--setting-sources||"},
		"codex":  {"--sandbox|read-only", "--ignore-user-config", "--ephemeral", "mcp_servers={}", `web_search="disabled"`, "--disable|shell_tool", "--disable|unified_exec", "--disable|plugins", "--disable|apps", "--disable|computer_use", "--disable|browser_use", "--disable|multi_agent"},
	} {
		args := strings.Join(debateArgs(agent, "test", t.TempDir(), "system", []byte(debateSchema)), "|")
		for _, flag := range flags {
			if !strings.Contains(args, flag) {
				t.Errorf("%s: %s", agent, flag)
			}
		}
	}
	if debateArgs("other", "", "", "", nil) != nil {
		t.Fatal("알 수 없는 실행기")
	}
}

func TestDebateOutputLimit(t *testing.T) {
	var dst debateOutput
	if _, err := io.Copy(&dst, io.LimitReader(bytes.NewReader(make([]byte, 300<<10)), 300<<10)); err == nil || dst.data.Len() > 256<<10 {
		t.Fatal("출력 상한 초과")
	}
}
