package main

// 배포판 실행 환경(12/6 S37): Mac 앱이 첫 실행 때 <state>/env.json(0600)을 남긴다.
//   {"path": "/opt/homebrew/bin:/Users/u/.local/bin:…", "claude": "/Users/u/.local/bin/claude", "codex": "/opt/homebrew/bin/codex"}
//   - path: 사용자 로그인 셸의 PATH. 세션 환경 PATH 앞에 붙인다(launchd로 뜬 서버는 PATH가 짧다).
//   - claude·codex: 절대 경로. 있으면 그 경로로 실행하고, 없거나 쓸 수 없으면 지금처럼 로그인 셸 PATH에서 찾는다.
//   - 파일이 남이 쓸 수 있으면(그룹·기타 쓰기 권한) 통째로 무시한다(실행 파일을 바꿔치기할 수 있으니). 절대 경로가 아닌 값도 버린다.
//   - 없으면(개발판) 지금 그대로. 파일을 바꾸면 다음 실행부터 반영한다(수정 시각으로 다시 읽음).
// GET /api/setup: 첫 실행 안내(웹 W49)용 상태 — 판, 화면 직접 내주기, env.json 상태, CLI(claude·codex·git) 찾음/없음과 경로.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type envFile struct {
	Path   string `json:"path"`
	Claude string `json:"claude"`
	Codex  string `json:"codex"`
}

var envCache struct {
	sync.Mutex
	mod    time.Time
	size   int64
	val    envFile
	status string // missing | ok | unsafe | bad
}

// loadEnvFile: <state>/env.json을 읽어 검사한 값과 상태를 준다.
func loadEnvFile() (envFile, string) {
	p := filepath.Join(curStateDir(), "env.json")
	envCache.Lock()
	defer envCache.Unlock()
	fi, err := os.Stat(p)
	if err != nil {
		envCache.val, envCache.status, envCache.mod = envFile{}, "missing", time.Time{}
		return envCache.val, envCache.status
	}
	if fi.ModTime().Equal(envCache.mod) && fi.Size() == envCache.size && envCache.status != "" {
		return envCache.val, envCache.status
	}
	envCache.mod, envCache.size = fi.ModTime(), fi.Size()
	envCache.val = envFile{}
	if fi.Mode().Perm()&0o022 != 0 || !fi.Mode().IsRegular() {
		envCache.status = "unsafe"
		return envCache.val, envCache.status
	}
	b, err := os.ReadFile(p)
	var v envFile
	if err != nil || len(b) > 64<<10 || json.Unmarshal(b, &v) != nil {
		envCache.status = "bad"
		return envCache.val, envCache.status
	}
	var parts []string
	for _, d := range filepath.SplitList(v.Path) {
		if filepath.IsAbs(d) && !strings.ContainsAny(d, "\n\x00") {
			parts = append(parts, d)
		}
	}
	v.Path = strings.Join(parts, string(os.PathListSeparator))
	for _, x := range []*string{&v.Claude, &v.Codex} {
		if !filepath.IsAbs(*x) || strings.ContainsAny(*x, "\n\x00") {
			*x = ""
		}
	}
	envCache.val, envCache.status = v, "ok"
	return v, "ok"
}

// isExec: 실행할 수 있는 보통 파일인지(링크는 따라간다).
func isExec(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// cliFromEnv: env.json에 적힌 claude·codex 절대 경로(쓸 수 있을 때만). 없으면 "".
func cliFromEnv(prog string) string {
	v, st := loadEnvFile()
	if st != "ok" {
		return ""
	}
	p := map[string]string{"claude": v.Claude, "codex": v.Codex}[prog]
	if p != "" && isExec(p) {
		return p
	}
	return ""
}

// withEnvPath: 세션 환경의 PATH 앞에 env.json path를 붙인다(없으면 그대로).
func withEnvPath(env []string) []string {
	v, st := loadEnvFile()
	if st != "ok" || v.Path == "" {
		return env
	}
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + v.Path + string(os.PathListSeparator) + kv[5:]
			return env
		}
	}
	return append(env, "PATH="+v.Path)
}

// findCLI: 화면에 보일 「찾음/없음」. env.json → env.json path + 서버 PATH → 로그인 셸(command -v, 3초).
func findCLI(prog string) (path, from string) {
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath(prog + ".exe"); err == nil && filepath.IsAbs(p) {
			return p, "PATH"
		}
		return "", ""
	}
	if p := cliFromEnv(prog); p != "" {
		return p, "env.json"
	}
	v, _ := loadEnvFile()
	for _, d := range filepath.SplitList(v.Path + string(os.PathListSeparator) + os.Getenv("PATH")) {
		if d != "" && isExec(filepath.Join(d, prog)) {
			return filepath.Join(d, prog), "PATH"
		}
	}
	for _, d := range cliDirs() { // PATH 밖 흔한 설치 자리(설치 도우미, setup_install.go)
		if isExec(filepath.Join(d, prog)) {
			return filepath.Join(d, prog), "자리"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, loginShell(), "-l", "-c", "command -v "+prog).Output()
	if p := strings.TrimSpace(string(out)); err == nil && filepath.IsAbs(p) {
		return p, "로그인 셸"
	}
	return "", ""
}

func (s *Server) setupInfo(w http.ResponseWriter, r *http.Request) {
	_, st := loadEnvFile()
	cli := map[string]any{}
	for n, t := range s.tools.refresh() { // 캐시를 우회해 바로 다시 찾는다(웹 「다시 찾기」도 이 길, setup_install.go)
		cli[n] = map[string]any{"found": t.Found, "path": t.Path, "from": t.From}
	}
	writeJSON(w, map[string]any{"edition": s.edition, "web": s.web, "envFile": st, "cli": cli, "state": s.state})
}
