package main

// 훅 명령(세션 안의 curl이 서버에 상태를 알린다)과 토큰을 명령줄 밖으로 빼기(12/12 diff T).
//   - 예전 꼴은 -H "Authorization: Bearer $HATCH_HOOK_TOKEN"이라 셸이 값을 풀어 curl 인자에 넣고, 그 세션 hook 토큰이 ps에 보였다.
//     statusLine(U2)은 자주 돌아 보이는 횟수가 늘었다.
//   - 새 꼴은 시스템 curl(/usr/bin/curl, macOS 8.7)을 절대 경로로 부르고 --variable %HATCH_HOOK_TOKEN(환경 변수에서 읽기, Ubuntu curl 8.5에서 끝에 =를 붙이면 값이 비어 인증 실패)
//     + --expand-header "Authorization: Bearer {{HATCH_HOOK_TOKEN}}"로 curl이 안에서 풀게 한다. ps에는 {{…}}만 보인다.
//     curl 8.3부터 되는 기능이라, 서버가 시작할 때 /usr/bin/curl --version을 한 번 보고 없거나 8.3보다 낮으면(Linux·Windows 등) 예전 꼴로 둔다.
//   - Claude 네 명령과 Codex notify만 바꾼다. Codex의 -c hooks 세 개(상태·권한·중대 결정 관문)는 예전 꼴 그대로다.
//     Codex는 훅 정의(글)의 해시로 신뢰를 기억해, 바꾸면 사용자가 /hooks에서 다시 믿어야 하기 때문이다(개발총괄 12/12 안 1).
//     Codex 훅 정의를 바꿀 다른 일이 생기면 그때 함께 바꾼다(codexHooksNewCurl). notify는 믿기 전에도 도는 설정이라 신뢰와 상관없다.

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

// codexHooksNewCurl: Codex -c hooks 세 개도 새 꼴로 할까. 켜면 1.3.0 사용자 모두 /hooks에서 한 번 다시 믿어야 한다.
const codexHooksNewCurl = false

const (
	sysCurl     = "/usr/bin/curl"
	curlOldHead = `curl`
	curlOldAuth = `-H "Authorization: Bearer $HATCH_HOOK_TOKEN"`
	curlNewHead = sysCurl
	curlNewAuth = `--variable %HATCH_HOOK_TOKEN --expand-header "Authorization: Bearer {{HATCH_HOOK_TOKEN}}"`
)

var (
	hookCmd        string // Claude 훅(상태). 실패해도 Claude를 막지 않는다
	permHookCmd    string // Claude 권한 요청 훅: 사람의 결정을 기다렸다가 결정 JSON을 그대로 돌려준다(10분, 없으면 아무것도 내지 않아 터미널 권한 창)
	preToolHookCmd string // Claude PreToolUse(중대 결정 관문, decide.go)
	statusCmd      string // Claude statusLine(usage.go U2): 화면 출력 0바이트, 실패해도 조용히
	codexNotify    string // Codex notify(턴 끝, 믿기 전에도 옴). /bin/sh -c 의 $1이 JSON

	// Codex -c hooks(신뢰 해시가 걸림). codexHooksNewCurl이 거짓이면 예전 꼴 그대로(글자 하나 바꾸지 않는다).
	// preToolHookCmd와 같은 몸통이었던 공용 문자열(검토 합의)은 Claude판·Codex판으로 나눴다(개발총괄 12/12).
	// Codex판은 바꾸면 사용자가 /hooks에서 다시 믿어야 하므로, 다른 Codex 훅 고침과 묶어 한 번에 바꾼다.
	codexHookCmd        string
	codexPermHookCmd    string
	codexPreToolHookCmd string
)

func init() { setHookCmds(sysCurlNew()) }

// hookCmdSet: newCurl이면 새 꼴, 아니면 예전 꼴(12/12 전과 바이트까지 같다).
type hookCmdSet struct{ hook, perm, preTool, status, notify string }

func buildHookCmds(newCurl bool) hookCmdSet {
	head, auth := curlOldHead, curlOldAuth
	if newCurl {
		head, auth = curlNewHead, curlNewAuth
	}
	post := head + ` -s -m %s -X POST ` + auth + ` -H "Content-Type: application/json" `
	p := func(sec string) string { return replaceOnce(post, "%s", sec) }
	return hookCmdSet{
		hook:    p("2") + `--data-binary @- "$HATCH_HOOK_URL" >/dev/null 2>&1 || true`,
		perm:    p("600") + `--data-binary @- "$HATCH_HOOK_URL?wait=1" 2>/dev/null || true`,
		status:  p("1") + `--data-binary @- "$HATCH_HOOK_URL?status=1" >/dev/null 2>&1; true`,
		notify:  p("2") + `--data-binary "$1" "$HATCH_HOOK_URL" >/dev/null 2>&1 || true`,
		preTool: `out=$(` + replaceOnce(head+` -sf -m %s -X POST `+auth+` -H "Content-Type: application/json" `, "%s", "330") + `--data-binary @- "$HATCH_HOOK_URL?decide=1") || { [ "$HATCH_GATE" = 1 ] || exit 0; echo "Railpunch 관문 서버에 닿지 않아 막았습니다" >&2; exit 2; }; printf %s "$out"`,
	}
}

func replaceOnce(s, old, nw string) string {
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			return s[:i] + nw + s[i+len(old):]
		}
	}
	return s
}

func setHookCmds(newCurl bool) {
	c := buildHookCmds(newCurl)
	hookCmd, permHookCmd, preToolHookCmd, statusCmd, codexNotify = c.hook, c.perm, c.preTool, c.status, c.notify
	x := buildHookCmds(newCurl && codexHooksNewCurl)
	codexHookCmd, codexPermHookCmd, codexPreToolHookCmd = x.hook, x.perm, x.preTool
}

var curlVerRe = regexp.MustCompile(`^curl (\d+)\.(\d+)`)

// curlVersionOK: `curl --version` 첫 줄이 8.3 이상인가(--variable·--expand-header).
func curlVersionOK(out string) bool {
	m := curlVerRe.FindStringSubmatch(out)
	if m == nil {
		return false
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	return maj > 8 || (maj == 8 && min >= 3)
}

// sysCurlNew: 서버가 시작할 때 한 번. /usr/bin/curl이 있고 8.3 이상이면 참.
func sysCurlNew() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, sysCurl, "--version").Output()
	return err == nil && curlVersionOK(string(out))
}
