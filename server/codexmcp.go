package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Codex 세션의 Railpunch MCP(1.2.0, 12/10 사용자 필수 요구). Claude의 --mcp-config와 같은 /api/mcp/<id>를
// Codex streamable HTTP MCP로 붙여 Codex↔Codex·Codex↔Claude가 railpunch_sessions·send·ask·wiki_* 등을 같이 쓴다.
//   - 토큰은 값이 아니라 환경 변수 이름만 싣는다(bearer_token_env_var="HATCH_HOOK_TOKEN", 그 세션 전용 hook 토큰).
//     명령줄(ps)·설정 파일 어디에도 토큰 값이 없다. 주 토큰은 세션 환경에 없다(sessionEnv).
//   - URL은 세션 id가 들어가 codexArgs를 만들 때는 모른다. 자리 글자(codexMCPSlot)로 두고 startSession이
//     HATCH_MCP_URL 값으로 채운다(fillCodexMCP). 채울 값이 없으면 그 -c 쌍을 뺀다. 손으로 띄운 codex(shellshim)는 셸이 펼친다.
//   - 사용자 ~/.codex/config.toml은 고치지 않는다(-c는 그 실행에만 걸린다).
//   - 사용자 config에 같은 이름이 stdio(command)로 있으면 url로 덮을 수 없다(Codex가 「url is not supported for stdio」로
//     시작하지 못한다, 12/10 0.174 확인). 그때는 사용자 것을 끄고(enabled=false) codexMCPAlt 이름으로 붙인다.
//     url 꼴이면 같은 이름으로 덮어 우리 값이 이긴다(url·bearer_token_env_var·enabled를 모두 우리 값으로).
//   - Codex가 bearer_token_env_var를 모르면(옛 판) 붙이지 않고 로그 한 줄(codexMCPOK).
//   - 우리 도구는 묻지 않고 쓴다(default_tools_approval_mode="approve", 우리 서버에만). Claude 세션의
//     allow: mcp__railpunch(hooks.go)와 맞춘다. 없으면 Codex 0.177이 railpunch_wiki_read 등 부를 때마다 승인을 묻는다(12/12).
const (
	codexMCPName = "railpunch"
	codexMCPAlt  = "railpunch_session"
	codexMCPSlot = "@@HATCH_MCP_URL@@"
	codexMCPEnv  = "HATCH_HOOK_TOKEN"
)

// codexMCPOK: 이 Mac의 codex가 HTTP MCP + bearer_token_env_var를 아는지. 시험이 바꿔 끼운다.
var codexMCPOK = codexMCPSupported

var codexMCPCache, codexScreenCache, codexResumeCache codexHelpCache
var codexScreenOK = codexScreenSupported

type codexHelpCache struct {
	sync.Mutex
	key     string
	ok      bool
	logged  string
	retryAt time.Time
}

func codexMCPSupported() bool {
	return codexMCPCache.supports("--bearer-token-env-var", "mcp", "add", "--help")
}

func codexScreenSupported(resume bool) bool {
	if resume {
		return codexResumeCache.supports("--no-alt-screen", "resume", "--help")
	}
	return codexScreenCache.supports("--no-alt-screen", "--help")
}

func codexTUIArgs(boundary bool) []string {
	return codexInteractiveArgs(boundary, false)
}

// 첫 실행에서도 화면 검사와 codexArgs의 MCP 검사를 병렬로 한다. exec는 codexArgs만 쓴다.
func codexInteractiveArgs(boundary, resume bool) []string {
	screen := make(chan bool, 1)
	go func() { screen <- codexScreenOK(resume) }()
	args := codexArgs(boundary)
	if <-screen {
		args = append(args, "--no-alt-screen")
	}
	return args
}

func (c *codexHelpCache) supports(flag string, args ...string) bool {
	p, _ := findCLI("codex")
	if p == "" {
		return false
	}
	key := p
	if fi, err := os.Stat(p); err == nil {
		key += "|" + fi.ModTime().String()
	}
	c.Lock()
	defer c.Unlock()
	if c.key == key && time.Now().Before(c.retryAt) {
		return false
	}
	if c.key == key && c.retryAt.IsZero() {
		return c.ok
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, args...)
	cmd.Env = childEnv()
	cmd.WaitDelay = 250 * time.Millisecond // 하위 프로세스가 출력 파이프를 계속 잡아도 종료
	out, err := cmd.Output()
	c.key = key
	if err != nil || ctx.Err() != nil || len(strings.TrimSpace(string(out))) == 0 {
		// 연속 실행 때 재시도 폭주를 막되 일시 실패를 구판으로 확정하지 않는다.
		c.retryAt = time.Now().Add(5 * time.Second)
		return false
	}
	c.retryAt = time.Time{}
	c.ok = slices.Contains(strings.Fields(string(out)), flag)
	if c == &codexMCPCache && !c.ok && c.logged != key {
		c.logged = key
		log.Printf("이 Mac의 codex(%s)가 HTTP MCP 토큰 설정(bearer_token_env_var)을 몰라 Codex 세션에 Railpunch 도구를 붙이지 않습니다. codex를 새 판으로 올리면 다음 세션부터 붙습니다", filepath.Base(p))
	}
	return c.ok
}

var (
	codexInlineStdio = regexp.MustCompile(`(?m)^\s*(?:mcp_servers\.)?railpunch\s*=\s*\{[^\n]*\bcommand\s*=`)
	tomlHeader       = regexp.MustCompile(`^\s*\[`)
	tomlCommand      = regexp.MustCompile(`^\s*command\s*=`)
)

// userCodexRailpunchStdio: 사용자 config.toml의 mcp_servers.railpunch가 stdio(command)인지. 값은 읽지 않고 키 이름만 본다.
func userCodexRailpunchStdio() bool {
	b, err := os.ReadFile(filepath.Join(codexHome(), "config.toml"))
	if err != nil {
		return false
	}
	if codexInlineStdio.Match(b) {
		return true
	}
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if tomlHeader.MatchString(line) {
			in = t == "[mcp_servers."+codexMCPName+"]"
			continue
		}
		if in && tomlCommand.MatchString(line) {
			return true
		}
	}
	return false
}

// codexMCPArgs: 붙일 -c 쌍과 우리 MCP 이름(붙이지 않으면 nil, "").
func codexMCPArgs() ([]string, string) {
	if !codexMCPOK() {
		return nil, ""
	}
	q := func(v string) string { return `"` + v + `"` } // 값에 따옴표·역슬래시가 없다(이름·자리 글자 고정)
	name := codexMCPName
	var args []string
	if userCodexRailpunchStdio() {
		name = codexMCPAlt
		args = append(args, "-c", "mcp_servers."+codexMCPName+".enabled=false")
	}
	p := "mcp_servers." + name + "."
	args = append(args,
		"-c", p+"url="+q(codexMCPSlot),
		"-c", p+"bearer_token_env_var="+q(codexMCPEnv),
		"-c", p+"enabled=true",
		"-c", p+"default_tools_approval_mode="+q("approve"),
	)
	return args, name
}

// fillCodexMCP: 자리 글자를 그 세션의 HATCH_MCP_URL로 채운다. 값이 없으면 우리 MCP -c 쌍을 모두 뺀다(Codex가 빈 url로 실패하지 않게,
// url 없이 승인 키만 남아 서버 설정 오류가 나지 않게).
func fillCodexMCP(args, env []string) []string {
	if !slicesContainsSub(args, codexMCPSlot) {
		return args
	}
	u := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "HATCH_MCP_URL="); ok {
			u = v
		}
	}
	out := make([]string, 0, len(args))
	if u != "" && !strings.ContainsAny(u, "\"\\\n") {
		for _, a := range args {
			out = append(out, strings.ReplaceAll(a, codexMCPSlot, u))
		}
		return out
	}
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" && i+1 < len(args) && isOurCodexMCP(args[i+1]) {
			i++
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func isOurCodexMCP(a string) bool {
	for _, n := range []string{codexMCPName, codexMCPAlt} {
		p := "mcp_servers." + n + "."
		if strings.HasPrefix(a, p+"url=") || strings.HasPrefix(a, p+"bearer_token_env_var=") || strings.HasPrefix(a, p+"enabled=true") ||
			strings.HasPrefix(a, p+"default_tools_approval_mode=") {
			return true
		}
	}
	return false
}

func slicesContainsSub(xs []string, sub string) bool {
	for _, x := range xs {
		if strings.Contains(x, sub) {
			return true
		}
	}
	return false
}

// validCodexTranscript: Codex 대화 원문 경로로 받을 수 있는지. $CODEX_HOME/sessions(없으면 ~/.codex/sessions) 아래 .jsonl만,
// 링크로 다른 파일을 가리키지 못하게(validTranscript와 같은 기준). 훅 토큰을 쥔 에이전트가 아무 파일이나 가리키지 못하게 한다.
// 저장할 때와 읽을 때 모두 부른다.
func validCodexTranscript(p string) bool {
	if p == "" || !strings.HasSuffix(p, ".jsonl") {
		return false
	}
	root := filepath.Clean(filepath.Join(codexHome(), "sessions"))
	realRoot := root // ~/.codex나 CODEX_HOME 자체가 링크여도(dotfiles, /var → /private/var) 받는다
	if r, err := filepath.EvalSymlinks(root); err == nil {
		realRoot = r
	}
	under := func(x, dir string) bool { return strings.HasPrefix(x, dir+string(os.PathSeparator)) }
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) || !(under(clean, root) || under(clean, realRoot)) {
		return false
	}
	// 링크를 푼 원문도 링크를 푼 sessions 안이어야 한다(sessions 안 링크가 밖을 가리키면 거절)
	if real, err := filepath.EvalSymlinks(clean); err == nil && !under(real, realRoot) {
		return false
	}
	return true
}

// isRailpunchTool: 훅의 tool_name이 우리 MCP의 그 도구인지. Claude·Codex 모두 `mcp__<서버>__<도구>` 꼴이고(Codex 0.174 확인),
// Codex는 사용자 config와 이름이 부딪히면 서버 이름이 codexMCPAlt다.
func isRailpunchTool(name, tool string) bool {
	return name == "mcp__"+codexMCPName+"__"+tool || name == "mcp__"+codexMCPAlt+"__"+tool
}
