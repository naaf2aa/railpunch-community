package main

// 자료 경계 (2026-12-04 밤 「개인용 Only」로 바꿈: 기본 꺼짐, 프로젝트별 스위치 projects.go Boundary):
// 꺼져 있으면 다른 터미널(iTerm2·Ghostty·cmux)처럼 사용자의 Claude·Codex 설정을 그대로 쓰고 Railpunch MCP만 더한다.
// 켠 프로젝트(개인정보를 다루는 곳)의 세션에서는 만들거나 받은 자료를 Railpunch 위키와 그 프로젝트의 Git 저장소에만 남긴다.
//   - Claude: --strict-mcp-config로 Railpunch MCP(+boundary.json 허용 목록)만, ENABLE_CLAUDEAI_MCP_SERVERS=false로 claude.ai 커넥터도 끔,
//     시스템 프롬프트에 경계 규칙(사용자 전역 CLAUDE.md의 다른 기록 규칙보다 우선).
//   - Codex: 사용자 config.toml에 적힌 mcp_servers를 하나씩 enabled=false(boundary.json codexMCP 허용 목록은 남김), developer_instructions에 경계 규칙.
// 셸 세션은 사람이 직접 치는 것이라 막지 않는다(셸 안에서 띄운 claude·codex에는 같은 스위치로 붙는다, shellshim.go).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const boundaryRule = `자료 경계(Railpunch 규칙): 이 세션에서 만들거나 받은 정보·자료는 Railpunch 위키(railpunch_wiki_*)와 이 프로젝트의 Git 저장소에만 남긴다. 다른 기록 규칙(개인 위키, 노트 앱, 플래너 등)이 있어도 이 세션에서는 따르지 않는다. 바깥 서비스(메일, 메신저, 클라우드 문서, 웹 게시, 다른 저장소)로 내용을 보내거나 올리지 않는다. 필요하면 사용자에게 먼저 묻는다.`

// codexMCPNames: 이 Mac 사용자의 Codex config.toml에 [mcp_servers.X]로 적힌 서버 이름.
// 플러그인·런타임이 붙이는 서버(codex_app, cua_repl 등)에 enabled=false를 주면 Codex가 "invalid transport"로 아예 켜지지 않는다
// (2026-12-04 실제 시험). 그래서 설정 파일에 적힌 것만 끈다. 런타임이 붙이는 cua_repl(로컬 화면 조작)은 남는다.
func codexMCPNames() []string {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".codex")
	}
	b, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range mcpHeader.FindAllSubmatch(b, -1) {
		if n := string(m[1]); !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

var mcpHeader = regexp.MustCompile(`(?m)^\[mcp_servers\.([A-Za-z0-9_-]+)\]\s*$`)

// codexRemoteMCP: config.toml에서 원격(https url)으로만 붙는 서버 이름. 명령(command·args)·환경 변수(env·env_vars)·
// 헤더(http_headers·env_http_headers)·bearer 토큰 설정이 있는 서버는 뺀다. Claude 허용 목록(allowedExternalMCP)과 같은 기준이다:
// 바깥 기록 도구만 허용하고, 로컬 프로그램이나 비밀값을 따로 들고 가는 서버는 경계 안에 들이지 않는다.
// 인증은 Codex가 저장해 둔 OAuth(사용자가 `codex mcp login <이름>`)를 그대로 쓴다.
func codexRemoteMCP() map[string]bool {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".codex")
	}
	b, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		return nil
	}
	type info struct{ url, bad bool }
	servers := map[string]*info{}
	var cur *info
	for _, line := range strings.Split(string(b), "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "[") {
			cur = nil
			if m := mcpHeader.FindStringSubmatch(l); m != nil {
				if servers[m[1]] == nil {
					servers[m[1]] = &info{}
				}
				cur = servers[m[1]]
			} else if m := mcpSubHeader.FindStringSubmatch(l); m != nil && servers[m[1]] != nil {
				servers[m[1]].bad = true // [mcp_servers.X.env]·[mcp_servers.X.http_headers] 등
			}
			continue
		}
		if cur == nil || l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "url":
			cur.url = strings.HasPrefix(strings.Trim(v, `"'`), "https://")
			if !cur.url {
				cur.bad = true
			}
		case "enabled", "startup_timeout_sec", "tool_timeout_sec", "enabled_tools", "disabled_tools":
		default: // command, args, env, env_vars, cwd, http_headers, env_http_headers, bearer_token, bearer_token_env_var …
			cur.bad = true
		}
	}
	out := map[string]bool{}
	for n, i := range servers {
		if i.url && !i.bad {
			out[n] = true
		}
	}
	return out
}

var mcpSubHeader = regexp.MustCompile(`^\[mcp_servers\.([A-Za-z0-9_-]+)\.`)

// allowedCodexMCP: boundary.json codexMCP에 있고 Codex 설정에 원격 서버로 등록된 이름(정렬). 경계를 켠 Codex 세션에서 끄지 않는다.
func allowedCodexMCP() []string {
	var cfg struct {
		CodexMCP []string `json:"codexMCP"`
	}
	if b, err := os.ReadFile(boundaryFile()); err != nil || json.Unmarshal(b, &cfg) != nil || len(cfg.CodexMCP) == 0 {
		return nil
	}
	remote := codexRemoteMCP()
	var out []string
	for _, n := range cfg.CodexMCP {
		if remote[n] && n != "railpunch" && mcpNameOK.MatchString(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// 바깥 기록 도구 예외(2026-12-04 사용자 결정): 주인이 고른 MCP 서버만 Railpunch Claude 세션에 붙인다.
// 켜는 법: ~/.hatch/boundary.json {"claudeMCP": ["planner"], "codexMCP": ["planner"]} (서버를 다시 켜지 않아도 새 세션부터 적용)
// Codex는 사용자가 먼저 `codex mcp add <이름> --url https://…`와 `codex mcp login <이름>`을 해 두어야 한다(allowedCodexMCP).
//   - 이름은 이 Mac 사용자의 ~/.claude.json mcpServers에 있는 것. 설정은 type·url만 옮긴다.
//     headers·env·command가 있는 서버(비밀값을 명령줄에 실을 수 있는 것, 로컬 프로그램)는 붙이지 않는다.
//     인증은 Claude Code가 저장해 둔 OAuth를 그대로 쓴다.
//   - 경계 규칙에 예외 한 줄을 붙인다: 허용한 도구에는 사용자의 기록 규칙에 따라 결정·상태를 남겨도 되지만, 비밀값·등급 자료는 보내지 않는다.
var boundaryFile = func() string { return filepath.Join(curStateDir(), "boundary.json") }
var claudeUserConfig = func() string { h, _ := os.UserHomeDir(); return filepath.Join(h, ".claude.json") }

var mcpNameOK = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// allowedExternalMCP: 허용 목록에 있고 옮겨도 안전한(http/sse, url만) 서버 설정.
func allowedExternalMCP() map[string]map[string]any {
	var cfg struct {
		ClaudeMCP []string `json:"claudeMCP"`
	}
	if b, err := os.ReadFile(boundaryFile()); err != nil || json.Unmarshal(b, &cfg) != nil || len(cfg.ClaudeMCP) == 0 {
		return nil
	}
	var user struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if b, err := os.ReadFile(claudeUserConfig()); err != nil || json.Unmarshal(b, &user) != nil {
		return nil
	}
	out := map[string]map[string]any{}
	for _, name := range cfg.ClaudeMCP {
		sv, ok := user.MCPServers[name]
		if !ok || name == "railpunch" || !mcpNameOK.MatchString(name) {
			continue
		}
		typ, _ := sv["type"].(string)
		url, _ := sv["url"].(string)
		_, hasHeaders := sv["headers"]
		_, hasEnv := sv["env"]
		_, hasCmd := sv["command"]
		if (typ != "http" && typ != "sse") || !strings.HasPrefix(url, "https://") || hasHeaders || hasEnv || hasCmd {
			continue
		}
		out[name] = map[string]any{"type": typ, "url": url}
	}
	return out
}

// boundaryText: Claude 세션에 넣는 경계 규칙. 허용한 바깥 기록 도구가 있으면 예외를 붙인다.
func boundaryText() string {
	ext := allowedExternalMCP()
	names := make([]string, 0, len(ext))
	for n := range ext {
		names = append(names, n)
	}
	sort.Strings(names)
	return boundaryRuleWith(names)
}

// codexBoundaryText: Codex 세션(developer_instructions)용. 예외는 Codex 허용 목록으로.
func codexBoundaryText() string { return boundaryRuleWith(allowedCodexMCP()) }

func boundaryRuleWith(names []string) string {
	if len(names) == 0 {
		return boundaryRule
	}
	return boundaryRule + "\n예외(사용자가 허용함): MCP 서버 " + strings.Join(names, ", ") + "에는 사용자의 기록 규칙에 따라 결정·상태 변화·해결한 문제를 짧게 남겨도 된다. 비밀값, 개인정보, 민감도 등급이 걸린 자료, 코드·대화 원문은 보내지 않는다."
}
