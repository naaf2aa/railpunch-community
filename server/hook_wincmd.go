package main

// Windows 훅 명령 꼴(R35 B6). Claude·Codex 훅을 sh 문법(curl·$VAR·exit 2) 대신 이 실행 파일의 하위 명령으로 부른다.
//   - 훅을 돌리는 셸이 무엇이든(cmd /d /s /c, PowerShell -Command, Git Bash) 같은 글로 돌아야 한다.
//     따옴표·&·괄호·공백은 셸마다 뜻이 달라, 인용 없이 쓸 수 있는 글자만 있는 경로를 고른다.
//   - 실제 경로가 그렇지 않으면 8.3 짧은 이름(C:/PROGRA~1/…)을 쓴다. 짧은 이름도 없으면(볼륨에서 8.3 꺼짐)
//     %LOCALAPPDATA%/Railpunch/hook/<해시>/ 디렉터리 연결로 같은 실행 파일을 가리킨다(hookAliasExe).
//     그것도 안 되면 예전처럼 "…"로 감싸고 로그에 남긴다. 이 꼴은 cmd·bash에서는 돌지만 PowerShell -Command에서는 돌지 않는다.
//   - 토큰은 명령줄에 넣지 않는다. 하위 명령이 HATCH_HOOK_TOKEN 환경 변수에서 읽는다(hook_native.go).
//   - 관문(decide=1)은 서버에 닿지 못하면 HATCH_GATE=1일 때 exit 2로 막는다(main.go codex-hook).
//   - Windows가 아니면 sh 꼴(hookcurl.go)을 바이트까지 그대로 쓴다.

import (
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"unicode"
)

var (
	hookExe         = os.Executable // 시험에서 바꾼다
	hookGOOS        = runtime.GOOS
	hookQuotedOnce  sync.Once
	hookNoExeLogged sync.Once
)

// nativeHookCommand: Windows면 `<exe> codex-hook <mode>`, 아니면 unix(sh 꼴) 그대로.
func nativeHookCommand(mode, unix string) string {
	if hookGOOS != "windows" {
		return unix
	}
	exe, err := hookExe()
	if err != nil || exe == "" {
		hookNoExeLogged.Do(func() {
			log.Printf("훅: 실행 파일 경로를 몰라 sh 꼴로 둠(Windows 훅이 돌지 않을 수 있음): %v", err)
		})
		return unix
	}
	return winHookCommand(exe, mode, shortPathName, hookAliasExe)
}

// winHookCommand: 시험용으로 파일 시스템 일을 밖에서 받는다. short는 8.3 짧은 경로, alias는 안전한 별칭 경로를 돌려주거나 "".
// 안전한 경로면 short·alias를 부르지 않는다(기존 훅 글과 Codex 신뢰 해시 유지).
func winHookCommand(exe, mode string, short, alias func(string) string) string {
	tail := " codex-hook " + mode
	p := winSlash(exe)
	if hookPathSafe(p) {
		return p + tail
	}
	if s := short(exe); s != "" {
		if sp := winSlash(s); hookPathSafe(sp) {
			return sp + tail
		}
	}
	if a := alias(exe); a != "" {
		if ap := winSlash(a); hookPathSafe(ap) {
			return ap + tail
		}
	}
	hookQuotedOnce.Do(func() {
		log.Printf("훅: 실행 파일 경로에 인용이 필요한 글자가 있고 8.3 짧은 이름과 LocalAppData 연결을 쓸 수 없어 \"…\"로 감쌈. PowerShell로 훅을 돌리면 실패하니 공백·기호 없는 폴더에 설치하세요")
	})
	return `"` + p + `"` + tail
}

// winSlash: bash는 인용 없는 \를 지우므로 /로 바꾼다(cmd·PowerShell·CreateProcess는 /도 받는다).
func winSlash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// hookPathSafe: cmd·PowerShell·bash 어디서도 인용 없이 한 낱말로 읽히는가.
// 글자·숫자(한글 사용자 이름 포함)와 _ - . / : ~ 만. ~·-로 시작하면 셸이 다르게 읽으니 뺀다.
func hookPathSafe(p string) bool {
	if p == "" || p[0] == '~' || p[0] == '-' {
		return false
	}
	for _, r := range p {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./:~", r) {
			continue
		}
		return false
	}
	return true
}
