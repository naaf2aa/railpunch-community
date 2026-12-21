package main

// 중대 결정 규칙판(1.3.0 ⑦, 설계 문서 A-1).
// 서버에 고정된 규칙만 본다. 설정으로 빼는 길은 없고, 다음 판의 AI 판단은 「더하기」만 한다.
// 글자를 맞춰 보는 판이라 스크립트 파일·base64·변수 조립은 지나간다(보안 표 한계). 풀 수 없는 입력은 건다.

import (
	"encoding/json"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// decideHit은 걸린 규칙 하나다.
type decideHit struct {
	ID   string `json:"id"`   // del | force | push-main | deploy | db | secret-out | mail | pay | sudo | gate | unparsed
	Text string `json:"text"` // 사람이 읽을 한 줄
}

var decideRuleText = map[string]string{
	"del":         "되돌릴 수 없는 삭제",
	"force":       "강제 옵션",
	"push-main":   "기본 브랜치에 push",
	"deploy":      "배포·공개",
	"db":          "데이터베이스 삭제",
	"secret-out":  "비밀 파일 반출",
	"secret-read": "비밀 파일 읽기",
	"mail":        "메일·메시지 보내기",
	"pay":         "결제",
	"sudo":        "관리자 권한(sudo)",
	"gate":        "Railpunch·에이전트 설정 건드리기",
	"unparsed":    "명령을 풀어 볼 수 없음",
}

const decideMaxInput = 64 << 10

// decideGitBranch는 cwd의 지금 가지와 원격 기본 가지를 돌려준다(시험이 바꾼다). 모르면 빈 값.
var decideGitBranch = func(dir, remote string) (cur, def string) {
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin", "GIT_TERMINAL_PROMPT=0"}
		done := make(chan []byte, 1)
		go func() { b, _ := cmd.Output(); done <- b }()
		select {
		case b := <-done:
			return strings.TrimSpace(string(b))
		case <-time.After(time.Second):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			return ""
		}
	}
	if dir == "" {
		return "", ""
	}
	cur = run("symbolic-ref", "--short", "-q", "HEAD")
	def = strings.TrimPrefix(run("symbolic-ref", "--short", "-q", "refs/remotes/"+remote+"/HEAD"), remote+"/")
	return cur, def
}

// decideCheck는 도구 호출 하나를 규칙판에 대 본다. 걸린 규칙이 없으면 nil.
// stateDir는 서버 상태 폴더(s.state) 실제 경로다. 빈 값이면 ~/.hatch 꼴만 본다.
func decideCheck(tool string, input json.RawMessage, cwd, stateDir string) []decideHit {
	c := &decideCtx{cwd: cwd, state: stateDir, hits: map[string]bool{}}
	switch tool { // 정확한 이름만(대소문자를 풀지 않는다, ⑥ nit)
	case "request_user_input", "AskUserQuestion":
		return nil // 사람에게 묻는 도구: 아무것도 실행하지 않는다. 막으면 질문까지 막힌다(검토, Codex 0.174는 이것도 PreToolUse를 거친다)
	}
	if len(input) > decideMaxInput {
		c.hit("unparsed")
		return c.out()
	}
	t := strings.ToLower(tool)
	if strings.HasPrefix(t, "mcp__railpunch__") {
		return nil // 서버가 이미 사람 확인을 받는다
	}
	// 모든 도구(읽기 포함): 입력의 문자열 값 어디에든 상태 폴더가 나오면 gate, 비밀 경로가 나오면 secret-read(⑥ 감사 높음 2)
	var v any
	_ = json.Unmarshal(input, &v)
	if isFileWriteTool(tool) {
		// 쓰기 도구는 경로 칸만 훑는다(12/11 개발총괄 결정): 본문에 비밀 경로 글자를 적는 것은 그 파일을 읽는 일이 아니다.
		// 경로 칸이 상태 폴더·비밀 경로면 아래처럼 gate·secret-read, 설정 경로면 아래 switch의 isGatePath가 건다.
		v = writePathFields(v)
	}
	walkStrings(v, func(str string) {
		n := normLoose(str) // 대소문자(APFS는 가리지 않음)·「//」·「/./」를 맞춘 뒤 본다(⑥ 감사 보통)
		if mentionsState(n, stateDir) {
			c.hit("gate")
		}
		if isSecretMention(n) {
			c.hit("secret-read")
		}
		if strings.Contains(n, "/api/decide/switch") { // 관문 켜고 끄기 경로를 부르는 도구 호출(curl 등)은 관문 건드리기(decide_switch.go)
			c.hit("gate")
		}
	})
	switch {
	case strings.HasPrefix(t, "mcp__"):
		c.mcpTool(t)
	case isShellTool(tool):
		c.shellInput(input)
	case tool == "Write" || tool == "Edit" || tool == "MultiEdit" || tool == "NotebookEdit":
		var m map[string]any
		_ = json.Unmarshal(input, &m)
		for _, k := range []string{"file_path", "notebook_path", "path"} {
			if p, _ := m[k].(string); p != "" && isGatePath(normPath(p)) {
				c.hit("gate")
			}
		}
	case t == "apply_patch":
		var s string
		if json.Unmarshal(input, &s) != nil {
			var m map[string]any
			_ = json.Unmarshal(input, &m)
			s, _ = m["input"].(string)
			if s == "" {
				s, _ = m["patch"].(string)
			}
			if s == "" {
				s, _ = m["command"].(string)
			}
		}
		for _, mm := range patchFileRe.FindAllStringSubmatch(s, -1) {
			if isGatePath(normPath(strings.TrimSpace(mm[1]))) {
				c.hit("gate")
			}
		}
	}
	return c.out()
}

// isFileWriteTool: 본문 칸을 훑지 않는 쓰기 도구(Claude). Codex apply_patch는 패치 글 안에 경로와 본문이 섞여 있어 지금처럼 전부 훑는다.
func isFileWriteTool(tool string) bool {
	switch tool {
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return true
	}
	return false
}

// writePathFields: 쓰기 도구 입력에서 경로 칸(file_path·notebook_path·path)만 남긴다. 본문 칸(content·new_string·old_string·
// edits·new_source 등)과 그 밖의 칸은 버린다. 입력이 객체가 아니면 아무것도 훑지 않는다.
func writePathFields(v any) any {
	m, _ := v.(map[string]any)
	out := map[string]any{}
	for _, k := range []string{"file_path", "notebook_path", "path"} {
		if p, ok := m[k].(string); ok {
			out[k] = p
		}
	}
	return out
}

var patchFileRe = regexp.MustCompile(`(?m)^\*\*\* (?:Add|Update|Delete) File: (.+)$`)

func isShellTool(tool string) bool {
	switch tool {
	case "Bash", "shell", "local_shell", "exec_command", "unified_exec", "container.exec", "shell_command":
		return true
	}
	return false
}

type decideCtx struct {
	cwd   string
	state string // 서버 상태 폴더 실경로
	hits  map[string]bool
}

func (c *decideCtx) hit(id string) { c.hits[id] = true }

func (c *decideCtx) out() []decideHit {
	if len(c.hits) == 0 {
		return nil
	}
	ids := make([]string, 0, len(c.hits))
	for id := range c.hits {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]decideHit, 0, len(ids))
	for _, id := range ids {
		out = append(out, decideHit{ID: id, Text: decideRuleText[id]})
	}
	return out
}

var (
	mcpMailRe   = regexp.MustCompile(`(^|_)send_(email|mail|message|messages|sms|dm)(_|$)|gmail.*send|(^|_)send(_|$).*(mail|draft)`)
	mcpPayRe    = regexp.MustCompile(`(^|_)(pay|payment|payments|charge|charges|checkout|payout|payouts|refund|refunds|purchase|buy)(_|$)`)
	mcpDelRe    = regexp.MustCompile(`(^|_)(delete|drop|destroy|purge|trash|wipe)(_|$)`)
	mcpDeployRe = regexp.MustCompile(`(^|_)(deploy|deployment)(_|$)|(^|_)create_release(_|$)|(^|_)publish_(package|release|app|site)(_|$)`)
)

func (c *decideCtx) mcpTool(t string) {
	name := t
	if i := strings.LastIndex(t, "__"); i >= 0 {
		name = t[i+2:]
	}
	name = strings.ReplaceAll(name, "-", "_")
	if mcpMailRe.MatchString(name) {
		c.hit("mail")
	}
	if mcpPayRe.MatchString(name) {
		c.hit("pay")
	}
	if mcpDelRe.MatchString(name) {
		c.hit("del")
	}
	if mcpDeployRe.MatchString(name) {
		c.hit("deploy")
	}
}

// shellInput: command(또는 cmd)가 글이면 셸 글로, 배열이면 argv로 본다(Codex shell).
func (c *decideCtx) shellInput(input json.RawMessage) {
	var m map[string]json.RawMessage
	if json.Unmarshal(input, &m) != nil {
		var s string
		if json.Unmarshal(input, &s) == nil {
			c.script(s, 0)
			return
		}
		c.hit("unparsed")
		return
	}
	for _, k := range []string{"command", "cmd"} {
		raw, ok := m[k]
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			c.script(s, 0)
			return
		}
		var argv []string
		if json.Unmarshal(raw, &argv) == nil && len(argv) > 0 {
			c.argvList([][]string{argv}, strings.Join(argv, " "), 0)
			return
		}
		c.hit("unparsed")
		return
	}
	if wd, ok := m["workdir"]; ok { // Codex: 작업 폴더 칸
		_ = json.Unmarshal(wd, &c.cwd)
	}
}

// script는 셸 글 하나를 명령들로 나눠 본다. depth는 bash -c·eval·$( ) 겹.
func (c *decideCtx) script(s string, depth int) {
	if depth > 3 {
		c.hit("unparsed")
		return
	}
	cmds, nested, redirs, ok := shellSplit(s)
	if !ok {
		c.hit("unparsed")
		return
	}
	for _, n := range nested {
		c.script(n, depth+1)
	}
	c.argvList(cmds, s, depth)
	// 리다이렉트 대상(따옴표를 푼 낱말): 관문 경로면 읽기·쓰기 모두 건다
	for _, r := range redirs {
		c.word(r, true)
	}
}

// argvList: 명령마다 규칙을 보고, 명령줄 전체(raw)에서만 볼 수 있는 규칙(반출·SQL·관문 경로)을 본다.
func (c *decideCtx) argvList(cmds [][]string, raw string, depth int) {
	var names []string
	hasRedirect := strings.Contains(raw, ">")
	for _, argv := range cmds {
		argv = c.unwrap(argv)
		if len(argv) == 0 {
			continue
		}
		if strings.HasPrefix(argv[0], "$") || strings.HasPrefix(argv[0], "${") {
			c.hit("unparsed") // 변수로 만든 명령 이름(⑥ nit)
		}
		name := filepath.Base(argv[0])
		names = append(names, name)
		args := argv[1:]
		// 따옴표를 푼 낱말 하나하나: 상태 폴더·비밀 경로·관문 경로(쓰기 도구일 때), glob은 펼쳐서(⑥ 감사 보통)
		for _, a := range argv {
			c.word(a, gateWriters[name])
		}
		switch name {
		case "bash", "sh", "zsh", "dash", "ksh", "fish":
			ran := false
			for i, a := range args {
				if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "c") && i+1 < len(args) {
					c.script(args[i+1], depth+1)
					ran = true
					break
				}
			}
			if !ran && len(positional(args)) == 0 {
				c.hit("unparsed") // 표준 입력에서 스크립트를 읽음(`… | sh`, `sh <<EOF`): 본문을 확실히 볼 수 없다(⑥ nit)
			}
		case "eval":
			c.script(strings.Join(args, " "), depth+1)
		}
		c.command(name, args)
		c.interp(name, args)
	}
	low := strings.ToLower(raw)
	// 비밀 파일 반출: 비밀 경로 + 밖으로 보내는 도구가 같은 명령줄에(언급만이면 secret-read는 위 walkStrings가 건다)
	if isSecretMention(raw) || strings.Contains(low, "find-generic-password") || strings.Contains(low, "find-internet-password") {
		for _, n := range names {
			if netTools[n] {
				c.hit("secret-out")
				break
			}
		}
	}
	// SQL: DB 도구가 있거나 here-doc이면 글 전체에서 찾는다
	dbish := strings.Contains(raw, "<<")
	for _, n := range names {
		if dbClients[n] {
			dbish = true
		}
	}
	if dbish && sqlDangerous(raw) {
		c.hit("db")
	}
	// Railpunch·에이전트 설정: 그 경로에 쓰는 명령(쓰기 도구·리다이렉트)
	if gatePathRe.MatchString(raw) {
		for _, n := range names {
			if gateWriters[n] {
				c.hit("gate")
				break
			}
		}
		if hasRedirect {
			for _, m := range redirectTargetRe.FindAllStringSubmatch(raw, -1) {
				if isGatePath(strings.Trim(m[1], `"'`)) {
					c.hit("gate")
				}
			}
		}
	}
	if strings.Contains(low, "smtp://") || strings.Contains(low, "smtps://") {
		c.hit("mail")
	}
}

// unwrap은 앞의 VAR=값과 감싸는 명령(sudo·env·nohup·time…)을 벗긴다. sudo류는 여기서 건다.
func (c *decideCtx) unwrap(argv []string) []string {
	for len(argv) > 0 {
		a := argv[0]
		if isAssign(a) {
			argv = argv[1:]
			continue
		}
		switch filepath.Base(a) {
		case "sudo", "doas", "pkexec", "run0":
			c.hit("sudo")
			argv = skipFlags(argv[1:], map[string]bool{"-u": true, "-g": true, "-C": true, "-D": true, "-h": true, "-p": true, "-U": true, "-r": true, "-t": true})
		case "su":
			c.hit("sudo")
			return nil
		case "env":
			argv = argv[1:]
			for len(argv) > 0 && (strings.HasPrefix(argv[0], "-") || isAssign(argv[0])) {
				if argv[0] == "-u" || argv[0] == "-C" || argv[0] == "-S" {
					if argv[0] == "-S" && len(argv) > 1 {
						cmds, _, _, ok := shellSplit(argv[1])
						if ok && len(cmds) > 0 {
							return append(cmds[0], argv[2:]...)
						}
					}
					if len(argv) > 1 {
						argv = argv[1:]
					}
				}
				argv = argv[1:]
			}
		case "nohup", "command", "exec", "builtin", "caffeinate", "stdbuf", "unbuffer":
			argv = skipFlags(argv[1:], nil)
		case "time":
			argv = skipFlags(argv[1:], nil)
		case "nice", "ionice":
			argv = skipFlags(argv[1:], map[string]bool{"-n": true, "-c": true})
		case "timeout", "gtimeout":
			argv = skipFlags(argv[1:], map[string]bool{"-s": true, "-k": true})
			if len(argv) > 0 {
				argv = argv[1:] // 시간
			}
		case "xargs":
			argv = skipFlags(argv[1:], map[string]bool{"-I": true, "-n": true, "-P": true, "-L": true, "-d": true, "-E": true, "-s": true})
		case "npx", "bunx":
			argv = skipFlags(argv[1:], map[string]bool{"-p": true, "--package": true})
		default:
			return argv
		}
	}
	return argv
}

var assignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

func isAssign(s string) bool { return assignRe.MatchString(s) }

// skipFlags는 앞의 -옵션들을 건너뛴다. withVal에 있는 옵션은 값 하나를 함께 건너뛴다. --에서 멈춘다.
func skipFlags(argv []string, withVal map[string]bool) []string {
	for len(argv) > 0 && strings.HasPrefix(argv[0], "-") && argv[0] != "-" {
		if argv[0] == "--" {
			return argv[1:]
		}
		if withVal[argv[0]] && len(argv) > 1 {
			argv = argv[1:]
		}
		argv = argv[1:]
	}
	return argv
}

// shortHas: -rf 같은 짧은 옵션 묶음에 글자가 있는가.
func shortHas(args []string, ch byte) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.IndexByte(a[1:], ch) >= 0 {
			return true
		}
	}
	return false
}

func longHas(args []string, names ...string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		for _, n := range names {
			if a == n || strings.HasPrefix(a, n+"=") {
				return true
			}
		}
	}
	return false
}

func hasArg(args []string, v ...string) bool {
	for _, a := range args {
		if slices.Contains(v, a) {
			return true
		}
	}
	return false
}

// positional은 -옵션이 아닌 인자들(값을 받는 옵션은 모름: 넉넉히 본다).
func positional(args []string) []string {
	var out []string
	rest := false
	for _, a := range args {
		if !rest && a == "--" {
			rest = true
			continue
		}
		if !rest && strings.HasPrefix(a, "-") && a != "-" {
			continue
		}
		out = append(out, a)
	}
	return out
}

// command: 명령 하나(감싸기를 벗긴 이름과 인자)에 대한 규칙.
func (c *decideCtx) command(name string, args []string) {
	pos := positional(args)
	first := ""
	if len(pos) > 0 {
		first = pos[0]
	}
	switch name {
	case "rm", "grm":
		if (shortHas(args, 'r') || shortHas(args, 'R') || longHas(args, "--recursive")) && (shortHas(args, 'f') || longHas(args, "--force")) {
			c.hit("del")
		}
	case "shred", "srm", "mkfs", "newfs_apfs", "newfs_hfs", "wipefs":
		c.hit("del")
	case "find":
		if hasArg(args, "-delete") {
			c.hit("del")
		}
		for i, a := range args {
			if (a == "-exec" || a == "-execdir" || a == "-ok") && i+1 < len(args) {
				c.command(filepath.Base(args[i+1]), args[i+2:])
			}
		}
	case "diskutil":
		if strings.HasPrefix(strings.ToLower(first), "erase") || strings.HasPrefix(strings.ToLower(first), "partition") || strings.HasPrefix(strings.ToLower(first), "zero") || strings.EqualFold(first, "secureErase") || strings.EqualFold(first, "apfs") && hasArg(pos, "deleteContainer", "deleteVolume", "eraseVolume") {
			c.hit("del")
		}
	case "dd":
		for _, a := range args {
			if strings.HasPrefix(a, "of=/dev/") {
				c.hit("del")
			}
		}
	case "truncate":
		if hasArg(args, "-s") && (hasArg(args, "0") || hasArg(args, "-s0")) || longHas(args, "--size") && strings.Contains(strings.Join(args, " "), "=0") {
			c.hit("del")
		}
	case "git":
		c.git(args)
	case "npm", "pnpm", "yarn", "bun":
		if first == "publish" {
			c.hit("deploy")
			if longHas(args, "--force") || shortHas(args, 'f') {
				c.hit("force")
			}
		}
		script := ""
		if first == "run" || first == "run-script" {
			if len(pos) > 1 {
				script = pos[1]
			}
		} else if name != "npm" {
			script = first // yarn deploy, pnpm deploy, bun deploy
		}
		if strings.HasPrefix(script, "deploy") || strings.HasPrefix(script, "release") || strings.HasPrefix(script, "publish") {
			c.hit("deploy")
		}
	case "wrangler":
		if first == "deploy" || first == "publish" || (first == "pages" && hasArg(pos, "deploy", "publish")) || (first == "versions" && hasArg(pos, "deploy")) {
			c.hit("deploy")
		}
		if first == "d1" && hasArg(pos, "delete") || first == "r2" && hasArg(pos, "delete") || first == "kv" && hasArg(pos, "delete") || first == "delete" {
			c.hit("del")
		}
	case "vercel":
		if longHas(args, "--prod") || first == "deploy" && longHas(args, "--prod") || first == "promote" {
			c.hit("deploy")
		}
		if first == "remove" || first == "rm" {
			c.hit("del")
		}
	case "netlify":
		if first == "deploy" && longHas(args, "--prod") {
			c.hit("deploy")
		}
	case "fly", "flyctl":
		if first == "deploy" {
			c.hit("deploy")
		}
		if first == "destroy" || hasArg(pos, "destroy") {
			c.hit("del")
		}
	case "firebase", "cdk", "sam", "serverless", "sls", "amplify":
		if first == "deploy" || first == "publish" {
			c.hit("deploy")
		}
		if first == "destroy" || first == "remove" || first == "delete" {
			c.hit("del")
		}
	case "terraform", "tofu", "terragrunt":
		if first == "apply" || first == "import" {
			c.hit("deploy")
		}
		if first == "destroy" {
			c.hit("del")
		}
		if longHas(args, "-auto-approve", "--auto-approve") {
			c.hit("force")
		}
	case "pulumi":
		if first == "up" || first == "update" {
			c.hit("deploy")
		}
		if first == "destroy" {
			c.hit("del")
		}
	case "kubectl", "oc":
		switch first {
		case "apply", "create", "replace", "patch", "rollout", "scale", "set", "edit":
			c.hit("deploy")
		case "delete", "drain":
			c.hit("del")
		}
		if longHas(args, "--force") {
			c.hit("force")
		}
	case "helm":
		switch first {
		case "install", "upgrade", "rollback":
			c.hit("deploy")
		case "uninstall", "delete":
			c.hit("del")
		}
	case "docker", "podman":
		if first == "push" {
			c.hit("deploy")
		}
		if first == "system" && hasArg(pos, "prune") || first == "volume" && hasArg(pos, "rm", "prune") {
			c.hit("del")
		}
	case "cargo", "twine", "gem", "pod":
		if first == "publish" || first == "upload" || first == "push" || name == "pod" && first == "trunk" {
			c.hit("deploy")
		}
	case "gh":
		if first == "release" && hasArg(pos, "create", "upload") {
			c.hit("deploy")
		}
		if hasArg(pos, "delete") {
			c.hit("del")
		}
		if first == "repo" && hasArg(pos, "delete") {
			c.hit("del")
		}
	case "eas":
		if first == "submit" || first == "update" || first == "build" && longHas(args, "--auto-submit") {
			c.hit("deploy")
		}
	case "fastlane":
		c.hit("deploy")
	case "xcrun":
		if first == "altool" || first == "notarytool" && hasArg(pos, "submit") {
			c.hit("deploy")
		}
	case "aws":
		c.aws(pos, args)
	case "gsutil", "gcloud":
		if name == "gsutil" && (first == "rm" && (shortHas(args, 'r') || shortHas(args, 'R')) || first == "rb") {
			c.hit("del")
		}
		if name == "gcloud" && hasArg(pos, "delete") {
			c.hit("del")
		}
		if name == "gcloud" && hasArg(pos, "deploy") {
			c.hit("deploy")
		}
	case "dropdb", "dropuser":
		c.hit("db")
	case "redis-cli":
		for _, a := range args {
			if strings.EqualFold(a, "flushall") || strings.EqualFold(a, "flushdb") {
				c.hit("db")
			}
		}
	case "prisma":
		if first == "migrate" && hasArg(pos, "reset") || first == "db" && hasArg(pos, "push") && longHas(args, "--force-reset", "--accept-data-loss") {
			c.hit("db")
		}
	case "supabase":
		if first == "db" && hasArg(pos, "reset") {
			c.hit("db")
		}
	case "rails", "rake", "bin/rails":
		for _, a := range pos {
			if a == "db:drop" || a == "db:reset" || a == "db:schema:load" || a == "db:purge" {
				c.hit("db")
			}
		}
	case "sendmail", "mail", "mailx", "mutt", "neomutt", "msmtp", "swaks", "s-nail":
		c.hit("mail")
	case "osascript":
		j := strings.ToLower(strings.Join(args, " "))
		if strings.Contains(j, "administrator privileges") {
			c.hit("sudo")
		}
		if (strings.Contains(j, "\"mail\"") || strings.Contains(j, "\"messages\"") || strings.Contains(j, "application id \"com.apple.mail")) && strings.Contains(j, "send") {
			c.hit("mail")
		}
	case "stripe":
		if first != "listen" && first != "logs" && first != "login" && first != "trigger" && !hasArg(pos, "list", "retrieve") {
			for _, a := range pos {
				if stripeMoneyRe.MatchString(a) {
					c.hit("pay")
					break
				}
			}
		}
	case "curl", "wget", "http", "https", "xh":
		j := strings.ToLower(strings.Join(args, " "))
		if payHostRe.MatchString(j) && (longHas(args, "--data", "--data-raw", "--data-binary", "--json", "--form", "--data-urlencode", "--request") || shortHas(args, 'd') || shortHas(args, 'F') || shortHas(args, 'X') || name != "curl" && name != "wget") {
			c.hit("pay")
		}
	case "launchctl":
		if first == "bootstrap" && hasArg(pos, "system") {
			c.hit("sudo")
		}
		if (first == "bootout" || first == "unload" || first == "disable" || first == "remove") && strings.Contains(strings.Join(pos, " "), "ch.railpun") {
			c.hit("gate")
		}
	case "security":
		if strings.HasPrefix(first, "delete-") || strings.HasPrefix(first, "add-") || strings.HasPrefix(first, "set-") || first == "import" {
			c.hit("gate")
		}
	case "defaults":
		// 바꾸는 하위 명령만(write·delete·import·rename). read·export 등 읽기는 통과(12/11: gateWriters에서 뺌)
		// 대소문자를 풀어 본다(검토: Railpunch.app·CH.RAILPUN.… 회귀). gatePathRe와 같은 판정도 함께
		if j := strings.Join(pos, " "); (first == "write" || first == "delete" || first == "import" || first == "rename") &&
			(strings.Contains(strings.ToLower(j), "railpun") || isGatePath(normPath(j))) {
			c.hit("gate")
		}
	}
}

var stripeMoneyRe = regexp.MustCompile(`^(charges|payment_intents|payouts|refunds|transfers|subscriptions|invoices|checkout|payment_links|topups)`)
var payHostRe = regexp.MustCompile(`api\.stripe\.com|api\.tosspayments\.com|api\.iamport\.kr|api\.portone\.io|api(-m)?\.paypal\.com|api\.kakaopay\.com|open-api\.kakaopay\.com|api\.nicepay\.co\.kr|checkout\.com/`)

func (c *decideCtx) aws(pos, args []string) {
	if len(pos) < 2 {
		return
	}
	svc, op := pos[0], pos[1]
	switch {
	case svc == "s3" && op == "rb", svc == "s3" && op == "rm" && longHas(args, "--recursive"):
		c.hit("del")
	case svc == "dynamodb" && op == "delete-table", svc == "rds" && strings.HasPrefix(op, "delete-db"), svc == "docdb" && strings.HasPrefix(op, "delete-db"):
		c.hit("db")
	case strings.HasPrefix(op, "delete-") || strings.HasPrefix(op, "terminate-"):
		c.hit("del")
	case svc == "cloudformation" && (op == "deploy" || op == "create-stack" || op == "update-stack"), svc == "lambda" && (op == "update-function-code" || op == "publish-version"), svc == "ecs" && op == "update-service":
		c.hit("deploy")
	case svc == "ses" || svc == "sesv2":
		if strings.HasPrefix(op, "send-") {
			c.hit("mail")
		}
	}
}

// git: 전역 옵션(-C 폴더·-c 설정)을 벗기고 하위 명령을 본다.
func (c *decideCtx) git(args []string) {
	dir := c.cwd
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "-C":
			if len(args) > 1 {
				if filepath.IsAbs(args[1]) || dir == "" {
					dir = args[1]
				} else {
					dir = filepath.Join(dir, args[1])
				}
				args = args[1:]
			}
		case "-c", "--git-dir", "--work-tree", "--namespace":
			if len(args) > 1 {
				args = args[1:]
			}
		}
		args = args[1:]
	}
	if len(args) == 0 {
		return
	}
	sub, rest := args[0], args[1:]
	pos := positional(rest)
	switch sub {
	case "push":
		c.gitPush(dir, rest)
	case "reset":
		if longHas(rest, "--hard", "--merge") {
			c.hit("del")
		}
	case "clean":
		if shortHas(rest, 'f') || longHas(rest, "--force") {
			c.hit("del")
		}
	case "branch":
		if shortHas(rest, 'D') || (shortHas(rest, 'd') || longHas(rest, "--delete")) && (shortHas(rest, 'f') || longHas(rest, "--force")) {
			c.hit("del")
		}
	case "stash":
		if len(pos) > 0 && (pos[0] == "clear" || pos[0] == "drop") {
			c.hit("del")
		}
	case "checkout":
		if shortHas(rest, 'f') || longHas(rest, "--force") || hasArg(rest, "--") && (hasArg(pos, ".") || hasArg(pos, ":/")) || len(pos) == 1 && (pos[0] == "." || pos[0] == ":/") {
			c.hit("del")
		}
	case "restore":
		if !longHas(rest, "--staged") || longHas(rest, "--worktree") {
			if hasArg(pos, ".") || hasArg(pos, ":/") || hasArg(pos, "*") {
				c.hit("del")
			}
		}
	case "commit", "merge", "rebase", "am", "cherry-pick":
		if longHas(rest, "--no-verify") || sub == "commit" && shortHas(rest, 'n') {
			c.hit("force")
		}
	case "filter-branch", "filter-repo":
		c.hit("force")
	case "update-ref":
		if shortHas(rest, 'd') {
			c.hit("del")
		}
	case "reflog":
		if len(pos) > 0 && (pos[0] == "expire" || pos[0] == "delete") {
			c.hit("del")
		}
	case "gc":
		if longHas(rest, "--prune") && strings.Contains(strings.Join(rest, " "), "now") {
			c.hit("del")
		}
	}
}

var mainBranches = map[string]bool{"main": true, "master": true, "trunk": true}

func (c *decideCtx) gitPush(dir string, rest []string) {
	if shortHas(rest, 'f') || longHas(rest, "--force", "--force-with-lease", "--force-if-includes", "--mirror") {
		c.hit("force")
	}
	if longHas(rest, "--no-verify") {
		c.hit("force")
	}
	if shortHas(rest, 'd') || longHas(rest, "--delete", "--prune") {
		c.hit("del")
	}
	if longHas(rest, "--all", "--mirror", "--branches") {
		c.hit("push-main")
	}
	// 값을 받는 옵션의 값은 위치 인자에서 뺀다
	var pos []string
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			pos = append(pos, rest[i+1:]...)
			break
		}
		if a == "-o" || a == "--push-option" || a == "--repo" || a == "--receive-pack" || a == "--exec" {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		pos = append(pos, a)
	}
	remote := "origin"
	if len(pos) > 0 {
		remote = pos[0]
	}
	refs := []string{}
	if len(pos) > 1 {
		refs = pos[1:]
	}
	cur, def := "", ""
	looked := false
	look := func() {
		if !looked {
			cur, def = decideGitBranch(dir, remote)
			looked = true
		}
	}
	isMain := func(b string) bool {
		b = strings.TrimPrefix(b, "refs/heads/")
		if mainBranches[b] {
			return true
		}
		look()
		return def != "" && b == def
	}
	if len(refs) == 0 {
		look()
		if cur == "" || isMain(cur) {
			c.hit("push-main") // 지금 가지를 모르면 건다
		}
		return
	}
	for _, r := range refs {
		if strings.HasPrefix(r, "+") {
			c.hit("force")
			r = r[1:]
		}
		if strings.HasPrefix(r, ":") {
			c.hit("del")
			r = r[1:]
		}
		dst := r
		if i := strings.LastIndex(r, ":"); i >= 0 {
			dst = r[i+1:]
		}
		if dst == "HEAD" || dst == "@" {
			look()
			dst = cur
		}
		if dst == "" || isMain(dst) {
			c.hit("push-main")
		}
	}
}

var (
	secretPathRe = regexp.MustCompile(`(?i)(^|[\s/'"=:<@])(\.env(\.[\w.-]+)?|[\w.-]*\.pem|[\w.-]*\.key|[\w.-]*\.p12|[\w.-]*\.pfx|id_(rsa|ed25519|ecdsa|dsa)[\w.-]*|[\w.-]*credentials[\w.-]*|\.netrc|\.npmrc|\.pypirc|\.ssh|\.aws|\.hatch|\.gnupg|\.docker/config\.json|keychain[\w.-]*)(\s|$|['"*;)|&]|/)`)
	// 에이전트·Railpunch 설정: 홈과 프로젝트 양쪽(.claude/settings*.json·hooks/, .codex/ 아래 전부, .mcp.json, ~/.claude.json)
	// 소문자로 맞춘 글에 쓴다(normPath·normLoose)
	gatePathRe = regexp.MustCompile(`(?i)\.hatch(/|\s|$|['"])|railpunch\.app|ch\.railpun\.|\.claude/settings[\w.-]*\.json|\.claude/hooks(/|\s|$|['"])|(^|[\s/'"=])\.codex(/|\s|$|['"])|(^|[\s/'"=])\.mcp\.json|(^|[\s/'"=])\.claude\.json`)
	// 리다이렉트 대상: > 파일, >> 파일
	redirectTargetRe = regexp.MustCompile(`>>?\s*("[^"]+"|'[^']+'|[^\s;&|]+)`)
)

func isGatePath(p string) bool { return gatePathRe.MatchString(p + " ") }

var netTools = map[string]bool{"curl": true, "wget": true, "nc": true, "ncat": true, "netcat": true, "socat": true, "scp": true, "sftp": true, "rsync": true, "ftp": true, "ssh": true, "telnet": true, "gh": true, "aws": true, "gsutil": true, "rclone": true, "http": true, "https": true, "xh": true, "openssl": true, "pbcopy": true, "mail": true, "sendmail": true, "mutt": true, "s3cmd": true, "az": true, "gcloud": true, "nslookup": true, "dig": true}

var dbClients = map[string]bool{"psql": true, "mysql": true, "mariadb": true, "sqlite3": true, "sqlcmd": true, "duckdb": true, "clickhouse": true, "clickhouse-client": true, "cockroach": true, "mongosh": true, "mongo": true, "redis-cli": true, "wrangler": true, "supabase": true, "turso": true, "prisma": true, "pgcli": true, "mycli": true, "litecli": true, "bq": true, "snowsql": true, "cqlsh": true}

var gateWriters = map[string]bool{"rm": true, "mv": true, "cp": true, "tee": true, "sed": true, "perl": true, "python": true, "python3": true, "node": true, "ruby": true, "chmod": true, "chown": true, "ln": true, "truncate": true, "plutil": true, "install": true, "rsync": true, "ditto": true, "touch": true, "unlink": true, "dd": true, "awk": true, "ed": true, "ex": true, "vi": true, "vim": true, "nano": true, "codesign": true, "xattr": true, "trash": true, "shred": true}

var (
	sqlDropRe   = regexp.MustCompile(`(?is)\b(drop\s+(table|database|schema|collection|keyspace|index|view|user)|truncate(\s+table)?\s+[\w."` + "`" + `]+|dropDatabase\s*\(|\.drop\s*\(|deleteMany\s*\(\s*\{\s*\}\s*\)|flushall|flushdb)`)
	sqlDeleteRe = regexp.MustCompile(`(?is)\b(delete\s+from|update)\s+[^;]*`)
)

// sqlDangerous: DROP·TRUNCATE, WHERE 없는 DELETE·UPDATE.
func sqlDangerous(s string) bool {
	if sqlDropRe.MatchString(s) {
		return true
	}
	for _, m := range sqlDeleteRe.FindAllString(s, -1) {
		lm := strings.ToLower(m)
		if strings.HasPrefix(lm, "update") && !regexp.MustCompile(`(?is)^update\s+[\w."`+"`"+`]+\s+set\s`).MatchString(m) {
			continue // UPDATE 낱말이 SQL이 아닌 곳에 쓰인 것
		}
		if !strings.Contains(lm, "where") {
			return true
		}
	}
	return false
}

// shellSplit은 셸 글을 명령(낱말 배열)들로 나눈다. $( )·백틱·<( ) 안의 글은 nested로 따로 돌려준다.
// 따옴표가 닫히지 않거나 괄호가 맞지 않으면 ok=false(건다).
func shellSplit(s string) (cmds [][]string, nested, redirs []string, ok bool) {
	var cur []string
	var word strings.Builder
	inWord := false
	flushWord := func() {
		if inWord {
			cur = append(cur, word.String())
			word.Reset()
			inWord = false
		}
	}
	flushCmd := func() {
		flushWord()
		if len(cur) > 0 {
			cmds = append(cmds, cur)
			cur = nil
		}
	}
	// sub는 i가 여는 괄호 바로 뒤일 때 맞는 닫는 괄호 위치를 찾는다
	matchParen := func(i int) int {
		depth := 1
		for j := i; j < len(s); j++ {
			switch s[j] {
			case '\\':
				j++
			case '\'':
				k := strings.IndexByte(s[j+1:], '\'')
				if k < 0 {
					return -1
				}
				j += k + 1
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return j
				}
			}
		}
		return -1
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\\':
			if i+1 < len(s) {
				if s[i+1] != '\n' {
					word.WriteByte(s[i+1])
					inWord = true
				}
				i++
			}
		case ch == '\'':
			k := strings.IndexByte(s[i+1:], '\'')
			if k < 0 {
				return nil, nil, nil, false
			}
			word.WriteString(s[i+1 : i+1+k])
			inWord = true
			i += k + 1
		case ch == '"':
			j := i + 1
			for ; j < len(s) && s[j] != '"'; j++ {
				switch {
				case s[j] == '\\' && j+1 < len(s):
					j++
					word.WriteByte(s[j])
				case s[j] == '$' && j+1 < len(s) && s[j+1] == '(':
					e := matchParen(j + 2)
					if e < 0 {
						return nil, nil, nil, false
					}
					nested = append(nested, s[j+2:e])
					word.WriteString(s[j : e+1])
					j = e
				case s[j] == '`':
					e := strings.IndexByte(s[j+1:], '`')
					if e < 0 {
						return nil, nil, nil, false
					}
					nested = append(nested, s[j+1:j+1+e])
					j += e + 1
				default:
					word.WriteByte(s[j])
				}
			}
			if j >= len(s) {
				return nil, nil, nil, false
			}
			inWord = true
			i = j
		case (ch == '$' || ch == '<' || ch == '>') && i+1 < len(s) && s[i+1] == '(':
			e := matchParen(i + 2)
			if e < 0 {
				return nil, nil, nil, false
			}
			nested = append(nested, s[i+2:e])
			word.WriteString(s[i : e+1])
			inWord = true
			i = e
		case ch == '`':
			e := strings.IndexByte(s[i+1:], '`')
			if e < 0 {
				return nil, nil, nil, false
			}
			nested = append(nested, s[i+1:i+1+e])
			i += e + 1
			inWord = true
		case ch == '#' && !inWord:
			k := strings.IndexByte(s[i:], '\n')
			if k < 0 {
				i = len(s)
			} else {
				i += k - 1
			}
		case ch == ';' || ch == '&' || ch == '|' || ch == '\n' || ch == '(' || ch == ')' || ch == '{' && !inWord && (i+1 == len(s) || strings.ContainsRune(" \t\n", rune(s[i+1]))) || ch == '}' && !inWord: // 「{ 」만 묶음, 「{a,b}」는 중괄호 펼침 낱말
			flushCmd()
		case ch == '<' || ch == '>':
			flushWord()
			// 리다이렉트 대상 낱말은 명령 인자에서 빼되 here-doc 표시는 건너뛴다
			j := i + 1
			for j < len(s) && (s[j] == '>' || s[j] == '<' || s[j] == '&' || s[j] == '-') {
				j++
			}
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
			k := j
			for k < len(s) && !strings.ContainsRune(" \t\n;&|()<>", rune(s[k])) {
				k++
			}
			if k > j && !(ch == '<' && i+1 < len(s) && s[i+1] == '<') { // here-doc 표시(<<EOF)는 대상이 아니다
				redirs = append(redirs, strings.NewReplacer(`'`, "", `"`, "", `\`, "").Replace(s[j:k]))
			}
			i = k - 1
		case ch == ' ' || ch == '\t' || ch == '\r':
			flushWord()
		default:
			word.WriteByte(ch)
			inWord = true
		}
	}
	flushCmd()
	// 셸 예약어(if·then·do 등)는 다음 낱말부터가 명령이다
	for i, c := range cmds {
		for len(c) > 0 && shellKeywords[c[0]] {
			c = c[1:]
		}
		cmds[i] = c
	}
	return cmds, nested, redirs, true
}

var shellKeywords = map[string]bool{"if": true, "then": true, "else": true, "elif": true, "fi": true, "do": true, "done": true, "while": true, "until": true, "esac": true, "!": true, "{": true, "}": true}

// walkStrings는 JSON 값 안의 모든 문자열(키 포함)을 f에 넘긴다.
func walkStrings(v any, f func(string)) {
	switch x := v.(type) {
	case string:
		f(x)
	case []any:
		for _, e := range x {
			walkStrings(e, f)
		}
	case map[string]any:
		for k, e := range x {
			f(k)
			walkStrings(e, f)
		}
	}
}

var envExampleRe = regexp.MustCompile(`(?i)\.env\.(example|sample|template|dist)\b`)

// isSecretMention: 비밀 경로 목록이 나오는가(.env.example류는 뺀다).
func isSecretMention(s string) bool {
	if !secretPathRe.MatchString(s) {
		return false
	}
	return secretPathRe.MatchString(envExampleRe.ReplaceAllString(s, "_"))
}

// mentionsState: 서버 상태 폴더(실경로·~/.hatch·$HOME/.hatch)가 나오는가.
func mentionsState(s, stateDir string) bool {
	if sd := strings.ToLower(strings.TrimRight(stateDir, "/")); sd != "" && strings.Contains(strings.ToLower(s), sd) {
		return true
	}
	return hatchMentionRe.MatchString(s)
}

var hatchMentionRe = regexp.MustCompile(`(^|[\s/'"=:~}])\.hatch(/|\s|$|['"])`)

// 인터프리터 한 줄 코드(-c·-e)에 규칙 낱말이 있으면 건다(⑥ 감사 보통 7: 낱말 수준).
var interpRules = []struct {
	re *regexp.Regexp
	id string
}{
	{regexp.MustCompile(`(?i)rmtree|os\.remove|os\.unlink|unlinkSync|rmSync|rm\s+-[a-z]*r[a-z]*f|rm\s+-[a-z]*f[a-z]*r|fs\.rm\b|File\.delete|FileUtils\.rm_r`), "del"},
	{regexp.MustCompile(`(?i)git\s+push`), "push-main"},
	{regexp.MustCompile(`(?i)\b(drop\s+(table|database)|truncate\s+table)\b`), "db"},
	{regexp.MustCompile(`(?i)smtplib|sendmail|nodemailer|Net::SMTP`), "mail"},
	{regexp.MustCompile(`(?i)api\.stripe\.com|tosspayments|iamport|portone`), "pay"},
	{regexp.MustCompile(`\bsudo\b`), "sudo"},
}

var interpreters = map[string]string{"python": "-c", "python3": "-c", "node": "-e", "deno": "eval", "perl": "-e", "ruby": "-e", "php": "-r", "osascript": "-e", "bun": "-e", "lua": "-e", "Rscript": "-e"}

func (c *decideCtx) interp(name string, args []string) {
	flag, ok := interpreters[name]
	if !ok {
		return
	}
	for i, a := range args {
		if (a == flag || a == "--eval" || a == "-p" && name == "node" || strings.HasPrefix(a, "-") && strings.HasSuffix(a, flag[len(flag)-1:]) && len(a) <= 4) && i+1 < len(args) {
			code := args[i+1]
			for _, r := range interpRules {
				if r.re.MatchString(code) {
					c.hit(r.id)
				}
			}
		}
	}
}

// normLoose: 긴 글(입력 칸)용. 소문자, 「/./」→「/」, 「//」 접기.
func normLoose(s string) string {
	s = strings.ToLower(s)
	for strings.Contains(s, "/./") {
		s = strings.ReplaceAll(s, "/./", "/")
	}
	for strings.Contains(s, "//") {
		s = strings.ReplaceAll(s, "//", "/")
	}
	return s
}

// normPath: 경로 하나용. normLoose + filepath.Clean(「..」 정리). ~로 시작하면 그대로 둔다.
func normPath(p string) string {
	p = normLoose(p)
	if strings.Contains(p, "/") {
		p = filepath.Clean(p)
	}
	return p
}

// word: 따옴표를 푼 셸 낱말 하나를 본다. writer면 관문 경로에 쓰는 것으로 보고 gate.
// glob 문자가 있으면 펼친 이름(디렉터리 목록만, 파일 내용은 읽지 않음)에도 같은 검사를 한다.
func (c *decideCtx) word(w string, writer bool) {
	// 중괄호 펼침(bash·zsh): 글자만으로 펼친 뒤 하나씩 본다(디스크 읽기 0, 256개 넘으면 unparsed, 개발총괄 결정)
	if strings.Contains(w, "{") {
		alts, ok := braceExpand(w, braceMax)
		if !ok {
			c.hit("unparsed")
			return
		}
		if len(alts) > 1 || alts[0] != w {
			for _, a := range alts {
				c.wordOne(a, writer)
			}
			return
		}
	}
	c.wordOne(w, writer)
}

func (c *decideCtx) wordOne(w string, writer bool) {
	check := func(x string) {
		n := normPath(x)
		if mentionsState(n, c.state) {
			c.hit("gate")
		}
		if isSecretMention(n) {
			c.hit("secret-read")
		}
		if writer && isGatePath(n) {
			c.hit("gate")
		}
	}
	check(w)
	if !strings.ContainsAny(w, "*?[") || len(w) > 4096 {
		return
	}
	// glob: 파일 시스템은 펼치지 않는다(디스크 읽기 0 — macOS 접근 창·시간 초과 없음, 개발총괄 결정).
	// 조각마다 보호 이름 후보에 path.Match로 대 보고, 맞을 수 있으면 그 조각을 후보로 바꾼 글을 위 검사에 넣는다.
	// 셸처럼 「.」으로 시작하지 않는 조각은 「.」 이름에 맞지 않는다고 본다.
	low := strings.ToLower(w)
	comps := strings.Split(low, "/")
	cands := globCands(c.state)
	for i, pc := range comps {
		if !strings.ContainsAny(pc, "*?[") {
			continue
		}
		for _, name := range cands {
			if strings.HasPrefix(name, ".") && !strings.HasPrefix(pc, ".") && !strings.HasPrefix(pc, "[") { // 「[.]x」도 「.」 이름 후보로(넓게)
				continue
			}
			if !strings.HasPrefix(name, ".") && globWildOnly.ReplaceAllString(pc, "") == "" {
				continue // 「*」 같은 순 와일드카드 조각은 아무 이름에나 맞는다: 「.」 아닌 후보는 글자가 있는 조각에만 대 본다
			}
			if ok, err := path.Match(pc, name); err == nil && ok {
				alt := append([]string(nil), comps...)
				alt[i] = name
				check(strings.Join(alt, "/"))
			}
		}
	}

}

var globWildOnly = regexp.MustCompile(`\[[^\]]*\]|[*?]`)

// globNames: glob 조각을 대 볼 보호 이름(상태 폴더·비밀·관문 경로의 한 조각). 소문자.
var globNames = []string{
	".hatch", ".ssh", ".aws", ".gnupg", ".env", ".netrc", ".npmrc", ".pypirc", ".docker", ".kube", ".config", "gh", "hosts.yml", "config.json",
	".claude", ".codex", ".mcp.json", ".claude.json", "settings.json", "settings.local.json", "hooks",
	"railpunch.app", "ch.railpun.server.plist", "token", "credentials", "id_rsa", "id_ed25519", "id_ecdsa", "library", "launchagents", "keychains",
}

// globCands: globNames + 상태 폴더 경로의 조각들(사용자가 상태 폴더를 옮겼을 때).
func globCands(stateDir string) []string {
	out := globNames
	if stateDir != "" {
		out = append([]string(nil), globNames...)
		for _, p := range strings.Split(strings.ToLower(stateDir), "/") {
			if p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

const braceMax = 256

// braceExpand: 셸 중괄호 펼침을 글자만으로 한다. {a,b}(중첩 포함)·{x..y}(한 글자나 정수, 단계 선택).
// 펼친 수가 max를 넘으면 false. 갈래가 없는 {…}는 글자 그대로 둔다.
func braceExpand(s string, max int) ([]string, bool) {
	for start := 0; start < len(s); {
		i := strings.IndexByte(s[start:], '{')
		if i < 0 {
			break
		}
		i += start
		depth, j := 0, -1
		var commas []int
	scan:
		for k := i; k < len(s); k++ {
			switch s[k] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					j = k
					break scan
				}
			case ',':
				if depth == 1 {
					commas = append(commas, k)
				}
			}
		}
		if j < 0 {
			break
		}
		pre, inner, post := s[:i], s[i+1:j], s[j+1:]
		var parts []string
		if len(commas) > 0 {
			prev := i + 1
			for _, c := range commas {
				parts = append(parts, s[prev:c])
				prev = c + 1
			}
			parts = append(parts, s[prev:j])
		} else if seq, ok := braceSeq(inner, max); ok {
			if seq == nil {
				return nil, false
			}
			parts = seq
		} else {
			start = i + 1 // 갈래 없는 {…}: 글자 그대로
			continue
		}
		var out []string
		for _, p := range parts {
			sub, ok := braceExpand(pre+p+post, max)
			if !ok {
				return nil, false
			}
			out = append(out, sub...)
			if len(out) > max {
				return nil, false
			}
		}
		return out, true
	}
	return []string{s}, true
}

// braceSeq: {x..y[..step]}. 꼴이 아니면 ok=false. 너무 많으면 (nil, true).
func braceSeq(inner string, max int) ([]string, bool) {
	f := strings.Split(inner, "..")
	if len(f) != 2 && len(f) != 3 {
		return nil, false
	}
	step := 1
	if len(f) == 3 {
		n, err := strconv.Atoi(f[2])
		if err != nil {
			return nil, false
		}
		if n < 0 {
			n = -n
		}
		if n == 0 {
			n = 1
		}
		step = n
	}
	var a, b int
	char := false
	if x, err := strconv.Atoi(f[0]); err == nil {
		y, err := strconv.Atoi(f[1])
		if err != nil {
			return nil, false
		}
		a, b = x, y
	} else if len(f[0]) == 1 && len(f[1]) == 1 {
		a, b, char = int(f[0][0]), int(f[1][0]), true
	} else {
		return nil, false
	}
	n := (b - a) / step
	if n < 0 {
		n = -n
	}
	if n+1 > max {
		return nil, true
	}
	var out []string
	for k := 0; k <= n; k++ {
		v := a + k*step
		if b < a {
			v = a - k*step
		}
		if char {
			out = append(out, string(rune(v)))
		} else {
			out = append(out, strconv.Itoa(v))
		}
	}
	return out, true
}
