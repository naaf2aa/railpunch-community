package main

// 실행 설정(12/6 S34): 개발판과 Mac 배포판(앱 M4)이 같은 실행 파일을 다른 값으로 띄운다.
//   - 인자가 이기고, 없으면 환경 변수 RAILPUNCH_<이름>, 그다음 옛 이름 HATCH_<이름>, 그다음 기본값.
//     ADDR(127.0.0.1:4317) · STATE(~/.hatch) · WEB(비면 화면을 내주지 않음, 개발판은 Vite 5179. 상대 경로는 실행 파일 기준) · ORIGIN · EDITION(dev|release) · LOG
//   - 배포판: -addr 127.0.0.1:4318 -state "~/Library/Application Support/Railpunch" -web <앱 안 dist> -edition release
//   - 이 값들은 세션 환경으로 물려주지 않는다(세션 안에서 개발판 서버를 켜면 배포판 포트·폴더를 집어 오지 않게).
//   - 상태 폴더를 따르는 것: 토큰·기기·푸시·세션 목록·소켓, 셸 대리 실행 파일(shim), 위키 봉인 열쇠 파일, boundary.json.
//     홈 기준 그대로인 것(두 판이 함께 씀): ~/Railpunch/위키·보관·첨부.

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

var configNames = []string{"ADDR", "STATE", "WEB", "ORIGIN", "EDITION", "LOG", "PEER_DIRECT", "PEER_RELAY", "WIKI_HOME"}

// envOr: RAILPUNCH_<name> → HATCH_<name> → def.
func envOr(name, def string) string {
	if v := os.Getenv("RAILPUNCH_" + name); v != "" {
		return v
	}
	if v := os.Getenv("HATCH_" + name); v != "" {
		return v
	}
	return def
}

// childEnv: 세션에 물려줄 환경(실행 설정 변수는 뺀다).
func childEnv() []string {
	drop := map[string]bool{}
	for _, n := range configNames {
		drop["RAILPUNCH_"+n], drop["HATCH_"+n] = true, true
	}
	var out []string
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); !drop[k] {
			out = append(out, kv)
		}
	}
	return out
}

// stateRoot: 이 서버의 상태 폴더(main이 시작할 때 한 번 정한다). 비어 있으면 ~/.hatch.
// atomic인 까닭: 시험이 시험마다 바꾸는데, 앞 시험의 훅이 띄운 고루틴(replyBack·easyOnStop 등)이 시험이 끝난 뒤에도 읽는다(-race 보고, 12/12).
var stateRoot atomic.Value // string

func setStateRoot(d string) { stateRoot.Store(d) }

func getStateRoot() string { d, _ := stateRoot.Load().(string); return d }

func curStateDir() string {
	if d := getStateRoot(); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return stateDir(h)
}

// expandHome: 인자·환경 변수의 「~/」를 홈으로.
func expandHome(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// checkLicense: 켤 때 배포판 라이선스·체험 상태를 로그에 남긴다(막기는 license.go가 세션 만들기·원격 연결에서).
func checkLicense(s *Server) {
	if s.lic == nil || s.edition != "release" {
		return
	}
	st := s.lic.status()
	if s.lic.skew > 0 {
		log.Printf("라이선스 시각 +%.1f일(시험, RAILPUNCH_LICENSE_SKEW)", s.lic.skew.Hours()/24)
	}
	if len(licensePubKeys) == 0 {
		log.Printf("배포판: 라이선스 서명 공개 열쇠가 없습니다(체험만 됨)")
	}
	log.Printf("배포판 라이선스: %s%s", st.State, map[bool]string{true: " (새 세션·휴대폰 연결 막힘)", false: ""}[st.Blocked])
}

// resolveWeb(12/6 S35): -web이 상대 경로면 실행 파일(심볼릭 링크를 푼 것) 폴더 기준으로 푼다.
// 배포판 앱은 묶음 안 plist 인자에 절대 경로를 쓸 수 없어 `-web ../Resources/web`로 준다(Contents/Helpers/railpunch-server 기준).
func resolveWeb(p, home, exe string) string {
	if p == "" {
		return ""
	}
	p = expandHome(p, home)
	if filepath.IsAbs(p) || exe == "" {
		return p
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Join(filepath.Dir(exe), p)
}

// logPath(12/6 S35): 로그 파일. -log가 이기고, 비면 release는 <state>/logs/server.log, dev는 표준 출력(launchd가 받음).
func logPath(flagVal, edition, state string) string {
	if flagVal != "" || edition != "release" {
		return flagVal
	}
	return filepath.Join(state, "logs", "server.log")
}

// openLog: 로그를 파일로 돌린다(0600, 덧붙이기). 표준 출력·오류도 같은 파일로(패닉도 남게, platform_*.go redirectStd).
func openLog(p string) {
	if p == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		log.Printf("로그 폴더를 못 만듦: %v", err)
		return
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("로그 파일을 못 엶: %v", err)
		return
	}
	log.SetOutput(f)
	os.Stdout, os.Stderr = f, f
	redirectStd(f)
}
