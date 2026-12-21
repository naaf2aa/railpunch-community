package main

// 첫 실행 설치 도우미(1.2.0, 서버 몫). 웹은 키(claude|codex|git)만 보내고, 서버는 고정 명령으로 보이는 zsh 셸 세션을 연다.
//   - 이 Mac 화면(actorOf=="mac")만. 휴대폰·세션 MCP·via는 403 mac-only(via_allow.go 목록에도 없음).
//   - 같은 키로 연 셸이 아직 열려 있으면 새로 열지 않고 그 id를 돌려준다(reused).
//   - 셸이 열려 있는 동안 5초마다 다시 찾아 찾으면 「… 준비됨」(watchInstall). 비밀번호·확인 질문은 사용자가 셸에서 답한다(대신 답하지 않음).
//   - 찾은 상태는 /api/system tools(사람 화면만)와 /api/setup cli에 싣는다. 캐시 10분.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// installCmds: 서버 고정 명령. 바꿀 때는 공식 문서를 다시 보고 출처를 고친다(2026-12-09 확인).
var installCmds = map[string]struct{ label, cmd string }{
	// Claude Code 네이티브 설치(Node 필요 없음). 실행 파일 ~/.local/bin/claude, 로그인은 `claude` 실행 뒤 브라우저 안내.
	// 출처: https://code.claude.com/docs/en/setup (Native Install, Authenticate)
	"claude": {"Claude Code", `curl -fsSL https://claude.ai/install.sh | bash && "$HOME/.local/bin/claude"`},
	// Codex CLI 독립 설치기(Node 필요 없음). npm 길(`npm install -g @openai/codex`)은 Node가 있어야 해서 쓰지 않는다.
	// 설치 뒤 이 셸의 PATH에 아직 없으면 ~/.local/bin을 붙여 `codex login`.
	// 출처: https://github.com/openai/codex (README Quickstart: install.sh·npm·brew, 로그인은 Sign in with ChatGPT)
	"codex": {"Codex", `curl -fsSL https://chatgpt.com/codex/install.sh | sh && { command -v codex >/dev/null || export PATH="$HOME/.local/bin:$PATH"; } && codex login`},
	// git: Command Line Tools 설치 창(xcode-select --install은 창만 열고 바로 끝난다). git을 직접 부르지 않는다(/usr/bin/git은 설치 창을 띄우는 껍데기).
	// 출처: man xcode-select(--install: "Opens a user interface dialog to request automatic installation of the command line developer tools"),
	//       https://developer.apple.com/documentation/xcode/installing-the-command-line-tools/
	"git": {"git", `xcode-select --install; echo; echo '설치 창에서 「설치」를 누르고, 다 끝나면 exit로 이 셸을 닫아 주세요.'`},
}

var toolNames = []string{"claude", "codex", "git"}

type toolState struct {
	Found      bool   `json:"found"`
	Path       string `json:"path"`
	From       string `json:"from,omitempty"`
	Installing string `json:"installing,omitempty"`
	Cmd        string `json:"cmd,omitempty"` // 그 줄이 셸에 넣는 고정 명령(웹은 보이기만, 보내지 않음)
}

type toolCache struct {
	mu         sync.Mutex
	at         time.Time
	m          map[string]toolState
	refreshing bool
	installing map[string]string // 키 → 열린 설치 셸 세션 id
	installMu  sync.Mutex        // 같은 키를 두 번 동시에 열지 않게
}

var (
	toolTTL         = 10 * time.Minute
	installPoll     = time.Second              // 셸 닫힘을 보는 간격
	installRecheck  = 5 * time.Second          // 열려 있는 동안 다시 찾는 간격
	installMaxWait  = 10 * time.Minute         // 넘으면 installing을 푼다
	xcodeSelectPath = func() (string, error) { // 시험에서 바꾼다
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/xcode-select", "-p").Output()
		return strings.TrimSpace(string(out)), err
	}
	findToolFn = findTool
)

// notifyReady: 「준비됨」 알림(시험에서 바꾼다).
var notifyReadyFn = func(s *Server, sess *Session, title, body string) {
	if s.push != nil {
		s.notify(sess, title, body)
	}
}

func (s *Server) notifyReady(sess *Session, title, body string) { notifyReadyFn(s, sess, title, body) }

// findTool: 한 도구의 찾음/없음. git은 xcode-select -p로 본다(git을 부르면 설치 창이 뜰 수 있어서).
func findTool(name string) toolState {
	if name != "git" || runtime.GOOS != "darwin" {
		p, from := findCLI(name)
		return toolState{Found: p != "", Path: p, From: from}
	}
	for _, p := range []string{"/opt/homebrew/bin/git", "/usr/local/bin/git"} { // /usr/bin/git은 껍데기라 보지 않는다
		if isExec(p) {
			return toolState{Found: true, Path: p, From: "자리"}
		}
	}
	if dir, err := xcodeSelectPath(); err == nil && dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return toolState{Found: true, Path: "/usr/bin/git", From: "xcode-select"}
		}
	}
	return toolState{}
}

// cliDirs: PATH 밖에서도 흔히 설치되는 자리(findCLI가 로그인 셸 전에 본다).
func cliDirs() []string {
	home, _ := os.UserHomeDir()
	out := []string{}
	if home != "" {
		out = append(out, filepath.Join(home, ".local", "bin"), filepath.Join(home, ".claude", "local"),
			filepath.Join(home, ".npm-global", "bin"), filepath.Join(home, ".bun", "bin"), filepath.Join(home, ".volta", "bin"))
		if m, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin")); len(m) > 0 {
			out = append(out, m...)
		}
	}
	return append(out, "/opt/homebrew/bin", "/usr/local/bin")
}

// refresh: 셋을 함께 다시 찾는다(로그인 셸 찾기가 몇 초 걸릴 수 있어 동시에).
func (c *toolCache) refresh() map[string]toolState {
	m := map[string]toolState{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, n := range toolNames {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := findToolFn(n)
			mu.Lock()
			m[n] = st
			mu.Unlock()
		}()
	}
	wg.Wait()
	c.mu.Lock()
	c.m, c.at, c.refreshing = m, time.Now(), false
	c.mu.Unlock()
	return m
}

// view: /api/system용. 캐시가 낡았으면 뒤에서 다시 찾고 지금 것을 준다. 한 번도 못 찾았으면 nil(웹은 카드를 띄우지 않음).
func (c *toolCache) view(s *Server) map[string]any {
	c.mu.Lock()
	if time.Since(c.at) > toolTTL && !c.refreshing {
		c.refreshing = true
		go c.refresh()
	}
	if c.m == nil {
		c.mu.Unlock()
		return nil
	}
	out := map[string]any{"checkedAt": c.at.Format(time.RFC3339)}
	for _, n := range toolNames {
		st := c.m[n]
		st.Cmd = installCmds[n].cmd
		if id := c.installing[n]; id != "" {
			if sess := s.get(id); sess != nil && !sess.snapshot().Exited {
				st.Installing = id
			}
		}
		out[n] = st
	}
	c.mu.Unlock()
	return out
}

// POST /api/setup/install {"install":"claude"|"codex"|"git"} → {"id","reused"}
func (s *Server) setupInstall(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		writeCode(w, 403, "mac-only", "설치는 이 Mac 화면에서만 할 수 있습니다", nil)
		return
	}
	var req struct {
		Install string `json:"install"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeCode(w, 400, "bad-install", "요청 형식이 올바르지 않습니다", nil)
		return
	}
	ic, ok := installCmds[req.Install]
	if !ok {
		writeCode(w, 400, "bad-install", "모르는 설치 항목입니다", nil)
		return
	}
	c := &s.tools
	c.installMu.Lock()
	defer c.installMu.Unlock()
	c.mu.Lock()
	id := c.installing[req.Install]
	c.mu.Unlock()
	if id != "" {
		if sess := s.get(id); sess != nil && !sess.snapshot().Exited {
			writeJSON(w, map[string]any{"id": id, "reused": true})
			return
		}
	}
	// 보통 새 세션 길(createSession)을 그대로 탄다: 기본 프로젝트의 zsh, 첫 명령은 고정 명령.
	meta, _ := json.Marshal(map[string]string{"text": ic.label + " 설치"})
	body, _ := json.Marshal(createReq{Project: DefaultID, Agent: "zsh", Prompt: ic.cmd, Meta: meta})
	inner := httptest.NewRequest("POST", "/api/sessions", bytes.NewReader(body)).WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	rec := httptest.NewRecorder()
	s.createSession(rec, inner)
	if rec.Code != 200 {
		writeCode(w, rec.Code, "start-failed", strings.TrimSpace(rec.Body.String()), nil)
		return
	}
	var snap struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil || snap.ID == "" {
		writeCode(w, 500, "start-failed", "설치 셸을 열지 못했습니다", nil)
		return
	}
	c.mu.Lock()
	if c.installing == nil {
		c.installing = map[string]string{}
	}
	c.installing[req.Install] = snap.ID
	c.mu.Unlock()
	s.audit.log("mac", "setup-install", snap.ID, req.Install)
	go s.watchInstall(req.Install, ic.label, snap.ID)
	writeJSON(w, map[string]any{"id": snap.ID, "reused": false})
}

// watchInstall(개발총괄 결정, DESIGN 76ec11b): 설치 셸이 열려 있는 동안 5초마다 그 도구만 다시 찾고, 찾으면 바로 「준비됨」.
// 셸을 닫으면 마지막으로 한 번 더 찾는다. 10분이 넘으면 installing을 풀고(웹은 「다시 찾기」 = GET /api/setup) 그만 본다.
func (s *Server) watchInstall(key, label, id string) {
	start := time.Now()
	next := start.Add(installRecheck)
	for {
		sess := s.get(id)
		closed := sess == nil || sess.snapshot().Exited
		over := time.Since(start) >= installMaxWait
		if closed || over || !time.Now().Before(next) {
			st := s.tools.set(key, findToolFn(key))
			if st.Found || closed || over {
				s.tools.mu.Lock()
				if s.tools.installing[key] == id {
					delete(s.tools.installing, key)
				}
				s.tools.mu.Unlock()
				if st.Found && sess != nil {
					s.notifyReady(sess, label+" 준비됨", label+"을(를) 찾았습니다: "+st.Path)
				}
				return
			}
			next = time.Now().Add(installRecheck)
		}
		time.Sleep(installPoll)
	}
}

// set: 한 도구만 캐시에 넣는다.
func (c *toolCache) set(name string, st toolState) toolState {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m, c.at = map[string]toolState{}, time.Now()
	}
	c.m[name] = st
	return st
}
