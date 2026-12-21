package main

// 셸 세션 안에서 사람이 손으로 띄운 claude·codex에도 Railpunch를 붙인다.
//
// Railpunch가 직접 띄운 claude에는 --settings(상태 훅·거부 규칙)·--mcp-config(railpunch_* 도구)·자료 경계 안내가 붙지만,
// 셸 세션에서 `claude`를 치면 아무것도 없이 떠서 상태가 틀리게 보이고 휴대폰 답·세션 메시지도 안 됐다.
// 그래서 셸 세션마다 ~/.hatch/shim/<세션>/bin 에 같은 이름의 대리 실행 파일을 두고 PATH 맨 앞에 넣는다.
//   - 대리 파일은 자기 폴더를 뺀 PATH에서 진짜 claude·codex를 찾아, Railpunch 세션과 같은 인자를 앞에 붙여 부른다.
//   - 설정 파일에는 비밀값이 없다(훅·MCP 토큰은 세션 환경 변수 HATCH_HOOK_TOKEN에서 읽는다).
//   - -p·mcp·login 같은 비대화형 명령은 그대로 넘긴다.
//   - zsh는 로그인 때 /etc/zprofile(path_helper)과 사용자 .zshrc가 PATH를 다시 짜므로, ZDOTDIR로 사용자 파일을 다 읽은 뒤
//     맨 끝에 PATH를 앞에 다시 넣는다. bash는 --rcfile로 같은 일을 한다. 그 밖의 셸은 환경 변수 PATH만 바꾼다.

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func shimRoot() string { return filepath.Join(curStateDir(), "shim") } // 상태 폴더를 따른다(S34)

// shq: 셸 작은따옴표 인용
func shq(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }

// shellShim: 셸 세션용 대리 파일을 만들고, 셸 실행 인자(바꿀 때만)와 더할 환경 변수를 돌려준다.
func shellShim(id string, args []string, boundary bool, cwd string) ([]string, []string, error) {
	if runtime.GOOS == "windows" || len(args) == 0 {
		return args, nil, nil
	}
	dir := filepath.Join(shimRoot(), safeName(id))
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return args, nil, err
	}
	write := func(name, body string, mode os.FileMode) error {
		return os.WriteFile(filepath.Join(dir, name), []byte(body), mode)
	}
	if err := write("claude-settings.json", claudeSettings(cwd), 0o600); err != nil {
		return args, nil, err
	}
	if err := write("claude-mcp.json", claudeMCP(boundary), 0o600); err != nil {
		return args, nil, err
	}
	prompt, strict := sessionPrompt(), ""
	if boundary { // 자료 경계가 켜진 프로젝트만(boundary.go)
		prompt, strict = sessionPrompt()+"\n\n"+boundaryText(), " --strict-mcp-config"
	}
	if err := write("claude-prompt.txt", prompt, 0o600); err != nil {
		return args, nil, err
	}
	find := func(prog string) string {
		return `shim=` + shq(bin) + `
real=$(PATH=$(printf '%s' "$PATH" | tr ':' '\n' | grep -vxF "$shim" | paste -sd: -) command -v ` + prog + `)
[ -n "$real" ] || { echo "Railpunch: ` + prog + `를 찾지 못했습니다" >&2; exit 127; }
[ -n "$HATCH_HOOK_URL" ] || exec "$real" "$@"
`
	}
	// --mcp-config는 값을 여러 개 받으므로 맨 앞에 두고, 값 하나짜리 옵션으로 끝내 사용자가 친 요청 글을 설정으로 읽지 않게 한다.
	claude := "#!/bin/sh\n# Railpunch 대리 실행 파일(server/shellshim.go): 손으로 띄운 claude에 상태 훅·railpunch 도구(자료 경계가 켜진 프로젝트면 경계도)를 붙인다.\n" + find("claude") + `case "${1:-}" in
  -p|--print|-v|--version|-h|--help|mcp|config|doctor|update|upgrade|install|setup-token|migrate-installer|plugin|plugins|auth|login|logout) exec "$real" "$@" ;;
esac
exec "$real" --mcp-config ` + shq(filepath.Join(dir, "claude-mcp.json")) + strict + ` --settings ` + shq(filepath.Join(dir, "claude-settings.json")) + ` --append-system-prompt "$(cat ` + shq(filepath.Join(dir, "claude-prompt.txt")) + `)" "$@"
`
	var cq []string
	for _, a := range codexArgs(boundary) { // MCP 주소 자리는 실행할 때 셸이 그 셸 세션의 $HATCH_MCP_URL로 펼친다(codexmcp.go)
		cq = append(cq, strings.ReplaceAll(shq(a), codexMCPSlot, `'"$HATCH_MCP_URL"'`))
	}
	codex := "#!/bin/sh\n# Railpunch 대리 실행 파일(server/shellshim.go): 손으로 띄운 codex에 상태 알림·훅(자료 경계가 켜진 프로젝트면 경계도)을 붙인다.\n" + find("codex") + `case "${1:-}" in
  exec|e|login|logout|mcp|mcp-server|app-server|completion|apply|a|sandbox|debug|-V|--version|-h|--help|help) exec "$real" "$@" ;;
esac
exec "$real" ` + strings.Join(cq, " ") + ` "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(claude), 0o700); err != nil {
		return args, nil, err
	}
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(codex), 0o700); err != nil {
		return args, nil, err
	}
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "RAILPUNCH_SHIM=" + bin}
	prepend := `case ":$PATH:" in *":$RAILPUNCH_SHIM:"*) PATH=$(printf '%s' "$PATH" | tr ':' '\n' | grep -vxF "$RAILPUNCH_SHIM" | paste -sd: -) ;; esac; export PATH="$RAILPUNCH_SHIM:$PATH"`
	switch filepath.Base(args[0]) {
	case "zsh":
		zd := filepath.Join(dir, "zdot")
		if err := os.MkdirAll(zd, 0o700); err != nil {
			return args, nil, err
		}
		user := os.Getenv("ZDOTDIR")
		if user == "" {
			user, _ = os.UserHomeDir()
		}
		// 각 파일: 사용자 파일을 사용자 ZDOTDIR로 읽고, 다음 파일도 이 폴더에서 읽히게 되돌린다. 마지막(.zlogin·.zshrc)에 PATH를 앞에 넣는다.
		for _, f := range []string{".zshenv", ".zprofile", ".zshrc", ".zlogin"} {
			body := "# Railpunch(server/shellshim.go)\nZDOTDIR=" + shq(user) + "\n[ -f \"$ZDOTDIR/" + f + "\" ] && . \"$ZDOTDIR/" + f + "\"\nZDOTDIR=" + shq(zd) + "\n"
			if f == ".zshrc" || f == ".zlogin" {
				body += prepend + "\n"
			}
			// 마지막 파일을 읽은 뒤에는 ZDOTDIR을 사용자 것으로 돌려, 이 셸 안에서 띄우는 다른 zsh가 사용자 설정을 그대로 쓰게 한다.
			if f == ".zshrc" {
				body += "[[ -o login ]] || export ZDOTDIR=" + shq(user) + "\n"
			}
			if f == ".zlogin" {
				body += "export ZDOTDIR=" + shq(user) + "\n"
			}
			if err := os.WriteFile(filepath.Join(zd, f), []byte(body), 0o600); err != nil {
				return args, nil, err
			}
		}
		env = append(env, "ZDOTDIR="+zd)
	case "bash":
		rc := filepath.Join(dir, "bashrc")
		body := "# Railpunch(server/shellshim.go): 로그인 셸처럼 사용자 파일을 읽은 뒤 PATH 맨 앞에 대리 파일 폴더를 넣는다\n[ -f /etc/profile ] && . /etc/profile\nfor f in ~/.bash_profile ~/.bash_login ~/.profile; do [ -f \"$f\" ] && { . \"$f\"; break; }; done\n" + prepend + "\n"
		if err := os.WriteFile(rc, []byte(body), 0o600); err != nil {
			return args, nil, err
		}
		args = []string{args[0], "--rcfile", rc, "-i"}
	}
	return args, env, nil
}

// dropShim: 세션을 지울 때 대리 파일도 지운다.
func dropShim(id string) {
	if id == "" || strings.ContainsAny(id, "/\\") {
		return
	}
	_ = os.RemoveAll(filepath.Join(shimRoot(), safeName(id)))
}

// shimLiveShells: 서버가 켜질 때, 이미 살아 있는 주인의 셸 세션에도 대리 파일을 만들어 둔다.
// (그 셸은 PATH가 이미 정해져 있어 저절로 쓰지는 않는다. 그 셸에서 `export PATH="$HOME/.hatch/shim/<세션>/bin:$PATH"` 하면 쓴다.)
func (s *Server) shimLiveShells() {
	s.mu.Lock()
	var list []*Session
	for _, sess := range s.sessions {
		list = append(list, sess)
	}
	s.mu.Unlock()
	for _, sess := range list {
		sn := sess.snapshot()
		if !shellKinds[sn.Agent] || sn.Exited {
			continue
		}
		id := sn.ID
		if _, _, err := shellShim(id, []string{"sh"}, s.projects.Boundary(sn.Project), sn.Dir); err != nil {
			log.Printf("셸 대리 실행 파일을 만들지 못함(%s): %v", id, err)
		}
	}
}
