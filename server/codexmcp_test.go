package main

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 다른 시험이 이 Mac의 진짜 codex를 부르지 않게 기본은 「모름」. 이 파일의 시험만 바꿔 끼운다.
func init() { codexMCPOK = func() bool { return false } }

func withCodexMCP(t *testing.T, ok bool, toml string) {
	t.Helper()
	old := codexMCPOK
	codexMCPOK = func() bool { return ok }
	t.Cleanup(func() { codexMCPOK = old })
	d := t.TempDir()
	if toml != "" {
		_ = os.WriteFile(filepath.Join(d, "config.toml"), []byte(toml), 0o600)
	}
	t.Setenv("CODEX_HOME", d)
	bf := filepath.Join(d, "boundary.json")
	oldB := boundaryFile
	boundaryFile = func() string { return bf }
	t.Cleanup(func() { boundaryFile = oldB })
}

// 「-c 키=값」 쌍을 지도로
func cPairs(args []string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-c" {
			k, v, _ := strings.Cut(args[i+1], "=")
			m[k] = v
		}
	}
	return m
}

const fakeHook = "hooktok-SECRET-1234567890abcdef"

func sessEnv() []string {
	return []string{"HATCH_MCP_URL=http://127.0.0.1:4317/api/mcp/C-07", "HATCH_HOOK_TOKEN=" + fakeHook, "HATCH_HOOK_URL=http://127.0.0.1:4317/api/hook/C-07"}
}

// 경계 켬·끔 모두 railpunch가 붙고, 토큰은 환경 변수 이름만, 값은 어디에도 없다
func TestCodexMCPAttached(t *testing.T) {
	withCodexMCP(t, true, "[mcp_servers.planner]\nurl = \"https://plan.example/mcp\"\n")
	for _, b := range []bool{false, true} {
		args := fillCodexMCP(codexArgs(b), sessEnv())
		m := cPairs(args)
		if m["mcp_servers.railpunch.url"] != `"http://127.0.0.1:4317/api/mcp/C-07"` ||
			m["mcp_servers.railpunch.bearer_token_env_var"] != `"HATCH_HOOK_TOKEN"` ||
			m["mcp_servers.railpunch.enabled"] != "true" {
			t.Fatalf("경계 %v: railpunch MCP가 없음: %v", b, m)
		}
		// 우리 도구는 묻지 않고(Claude allow: mcp__railpunch와 같게), 우리 서버에만
		if m["mcp_servers.railpunch.default_tools_approval_mode"] != `"approve"` || m["mcp_servers.planner.default_tools_approval_mode"] != "" {
			t.Fatalf("경계 %v: 승인 방식: %v", b, m)
		}
		all := strings.Join(args, "\x00")
		if strings.Contains(all, fakeHook) || strings.Contains(all, codexMCPSlot) {
			t.Fatalf("경계 %v: 인자에 토큰 값·자리 글자", b)
		}
		if _, off := m["mcp_servers.railpunch.enabled"]; off && m["mcp_servers.railpunch.enabled"] == "false" {
			t.Fatalf("경계 %v: 우리 MCP를 껐음", b)
		}
		if b && m["mcp_servers.planner.enabled"] != "false" {
			t.Fatal("경계 켬: 사용자 MCP 끄는 규칙이 그대로여야 함")
		}
		if !b && m["mcp_servers.planner.enabled"] == "false" {
			t.Fatal("경계 꺼짐: 사용자 MCP를 건드림")
		}
		if !strings.Contains(m["developer_instructions"], "railpunch_wiki_list") {
			t.Fatalf("경계 %v: 위키 안내가 Codex에도 가야 함", b)
		}
	}
}

// 사용자 config에 같은 이름 railpunch가 있어도 우리 것이 이긴다
func TestCodexMCPUserSameName(t *testing.T) {
	// url 꼴: 같은 이름으로 덮는다(url·토큰 변수·enabled 모두 우리 값). 경계가 켜져도 끄지 않는다
	withCodexMCP(t, true, "[mcp_servers.railpunch]\nurl = \"http://old/api/mcp/x\"\nenabled = false\n")
	for _, b := range []bool{false, true} {
		m := cPairs(fillCodexMCP(codexArgs(b), sessEnv()))
		if m["mcp_servers.railpunch.url"] != `"http://127.0.0.1:4317/api/mcp/C-07"` || m["mcp_servers.railpunch.enabled"] != "true" {
			t.Fatalf("url 꼴 경계 %v: 우리 값이 이겨야 함: %v", b, m)
		}
	}
	// stdio 꼴(옛 다리 등): url로 덮으면 Codex가 시작하지 못하므로 사용자 것을 끄고 다른 이름으로 붙인다
	for _, toml := range []string{
		"[mcp_servers.railpunch]\ncommand = \"/usr/local/bin/old-bridge\"\nargs = [\"x\"]\n",
		"mcp_servers.railpunch = { command = \"old\" }\n",
	} {
		withCodexMCP(t, true, toml)
		for _, b := range []bool{false, true} {
			m := cPairs(fillCodexMCP(codexArgs(b), sessEnv()))
			if m["mcp_servers.railpunch.enabled"] != "false" || m["mcp_servers.railpunch.url"] != "" ||
				m["mcp_servers.railpunch_session.url"] != `"http://127.0.0.1:4317/api/mcp/C-07"` ||
				m["mcp_servers.railpunch_session.bearer_token_env_var"] != `"HATCH_HOOK_TOKEN"` ||
				m["mcp_servers.railpunch_session.default_tools_approval_mode"] != `"approve"` ||
				m["mcp_servers.railpunch.default_tools_approval_mode"] != "" {
				t.Fatalf("stdio 꼴 경계 %v: %v", b, m)
			}
		}
	}
}

// 판이 옵션을 모르면 붙이지 않는다. 주소 값이 없으면 우리 쌍을 뺀다
func TestCodexMCPNotAttached(t *testing.T) {
	withCodexMCP(t, false, "")
	for _, b := range []bool{false, true} {
		a := strings.Join(codexArgs(b), "\x00")
		if strings.Contains(a, "mcp_servers.railpunch") || strings.Contains(a, codexMCPSlot) {
			t.Fatalf("경계 %v: 모르는 판인데 붙임", b)
		}
		if strings.Contains(a, "railpunch_wiki_list") {
			t.Fatal("도구가 없는데 위키 안내를 줌")
		}
	}
	withCodexMCP(t, true, "")
	args := fillCodexMCP(codexArgs(false), []string{"HATCH_HOOK_TOKEN=" + fakeHook})
	if a := strings.Join(args, "\x00"); strings.Contains(a, "mcp_servers.railpunch") || strings.Contains(a, codexMCPSlot) || !strings.Contains(a, "notify=") {
		t.Fatalf("주소가 없으면 MCP 쌍만 빼야 함: %q", a)
	}
	// 대체 이름(사용자 stdio railpunch)도 주소가 없으면 승인 키까지 모두 빠진다(url 없이 승인 키만 남으면 Codex 설정 오류)
	withCodexMCP(t, true, "[mcp_servers.railpunch]\ncommand = \"old\"\n")
	for _, b := range []bool{false, true} {
		pre := codexArgs(b)
		if !strings.Contains(strings.Join(pre, "\x00"), "mcp_servers.railpunch_session.default_tools_approval_mode=") {
			t.Fatalf("경계 %v: 대체 이름에 승인 쌍이 없음", b)
		}
		a := strings.Join(fillCodexMCP(pre, []string{"HATCH_HOOK_TOKEN=" + fakeHook}), "\x00")
		if strings.Contains(a, "railpunch_session") || strings.Contains(a, "default_tools_approval_mode") || strings.Contains(a, codexMCPSlot) {
			t.Fatalf("경계 %v: 대체 이름 쌍이 남음: %q", b, a)
		}
	}
	for _, a := range []string{"mcp_servers.railpunch.default_tools_approval_mode=\"approve\"", "mcp_servers.railpunch_session.default_tools_approval_mode=\"approve\""} {
		if !isOurCodexMCP(a) {
			t.Fatalf("우리 승인 쌍으로 알아봐야 함: %s", a)
		}
	}
	if isOurCodexMCP("mcp_servers.planner.default_tools_approval_mode=\"approve\"") {
		t.Fatal("다른 서버 승인 쌍을 우리 것으로 봄")
	}
}

// 옛 codex 로그는 한 번만(값 없이)
func TestCodexMCPSupportedLog(t *testing.T) {
	d := t.TempDir()
	fake := filepath.Join(d, "codex")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho 'Usage: codex mcp add <NAME> --url <URL>'\n"), 0o700)
	t.Setenv("PATH", d)
	t.Setenv("HOME", d)
	codexMCPCache.Lock()
	codexMCPCache.key, codexMCPCache.logged = "", ""
	codexMCPCache.Unlock()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	if p, _ := findCLI("codex"); p != fake {
		t.Skipf("시험 codex를 찾지 못함(%s) — env.json이 앞섬", p)
	}
	if codexMCPSupported() || codexMCPSupported() {
		t.Fatal("옵션을 모르는 판인데 지원으로 봄")
	}
	if n := strings.Count(buf.String(), "bearer_token_env_var"); n != 1 {
		t.Fatalf("로그 %d번", n)
	}
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho '      --bearer-token-env-var <ENV_VAR>'\n"), 0o700)
	_ = os.Chtimes(fake, timeLater(), timeLater())
	if !codexMCPSupported() {
		t.Fatal("새 판을 알아보지 못함")
	}
}

// 손으로 띄운 codex(셸 세션 대리 실행 파일)는 셸이 $HATCH_MCP_URL을 펼친다
func TestCodexMCPShim(t *testing.T) {
	withCodexMCP(t, true, "")
	var line string
	for _, a := range codexArgs(false) {
		line += strings.ReplaceAll(shq(a), codexMCPSlot, `'"$HATCH_MCP_URL"'`) + " "
	}
	if !strings.Contains(line, `'mcp_servers.railpunch.url="'"$HATCH_MCP_URL"'"'`) || strings.Contains(line, codexMCPSlot) {
		t.Fatalf("대리 실행 줄: %s", line)
	}
}

func timeLater() time.Time { return time.Now().Add(time.Hour) }
