package main

// git 연동(1.2.0, 설계 문서 3/4·감사 반영). 프로젝트마다 켜는 스위치.
//
//   - 켜기: POST /api/projects/{id}/git {mode: off|sync, pr, autoPush, confirm}. 사용자 저장소 설정은 읽기만 한다.
//   - 시작 전 받기: sync 프로젝트에 Claude·Codex 세션을 만들 때(화면 길 createSession) 차례로 본다.
//     upstream 없음·떠 있는 HEAD(git-no-upstream) → 추적 파일 변경(git-dirty) → fetch 실패(git-fetch-failed) →
//     양쪽 갈라짐(git-diverged). 뒤짐만 있으면 merge --ff-only. 멈추면 세션을 만들지 않고 409, gitSkip:true면 받지 않고 시작.
//   - 올리기: HEAD:refs/heads/railpunch/<Mac 슬러그>-<세션 번호> 한 줄만. force·mirror·tags·no-verify 없음, mirror 저장소는 거절.
//     autoPush(기본 꺼짐)면 끝내기·보관 때, 아니면 POST /api/sessions/{id}/git/push로만.
//   - PR: pr이고 gh가 있고 로그인돼 있을 때만 draft. 머지는 하지 않는다.
//   - 자격 증명은 그 Mac 것 그대로(credential helper·키체인·ssh-agent·gh). Railpunch는 읽거나 저장하지 않는다.
//     GIT_TERMINAL_PROMPT=0, GIT_SSH_COMMAND가 없으면 ssh -o BatchMode=yes(묻는 대신 실패).
//   - 기록: <state>/gitsync.json(0600)에 세션 id별 {start, pushed, pr, code}. 원격 주소는 자격 증명을 뺀 꼴로만,
//     git·gh 출력 원문은 적지 않는다(오류 stderr는 응답에만, 가린 뒤 300자). 지운 세션·보관함에서 사라진 세션 항목은 정리한다.
//   - 감춤: multiMac이 아니면(배포판 1.2.0 전) 경로를 등록하지 않고, 받기·자동 올리기도 돌지 않는다.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type GitCfg struct {
	Mode     string `json:"mode"` // off | sync
	PR       bool   `json:"pr,omitempty"`
	AutoPush bool   `json:"autoPush,omitempty"`
}

// 시험이 바꿔 끼운다
var (
	gitStepTimeout = 30 * time.Second
	ghBin          = "gh"
	ghTimeout      = 10 * time.Second
)

type gitPushed struct {
	Branch  string    `json:"branch"`
	Remote  string    `json:"remote"` // 자격 증명을 뺀 주소
	At      time.Time `json:"at"`
	Commits int       `json:"commits"`
	Head    string    `json:"head"`            // 올린 커밋
	Dirty   int       `json:"dirty,omitempty"` // 올리지 않은 커밋 안 된 변경 수
}

type gitRec struct {
	Project string     `json:"project"`
	Start   string     `json:"start,omitempty"` // 세션 시작 때 HEAD
	Remote  string     `json:"remote,omitempty"`
	Base    string     `json:"base,omitempty"` // upstream 브랜치 이름(PR base)
	Skipped bool       `json:"skipped,omitempty"`
	Pushed  *gitPushed `json:"pushed,omitempty"`
	PR      string     `json:"pr,omitempty"`   // PR 주소만
	Code    string     `json:"code,omitempty"` // 마지막 올리기 결과 코드(no-commits·git-push-rejected·pr-skipped …)
	At      time.Time  `json:"at"`
}

type gitStore struct {
	mu   sync.Mutex
	path string
	Mine string             `json:"short,omitempty"` // 「이 Mac 짧은 이름」(기본 M1)
	Recs map[string]*gitRec `json:"sessions"`
	busy map[string]bool
	bg   sync.WaitGroup // 뒤에서 도는 자동 올리기(시험이 끝나기 전에 기다린다)

	wmu     sync.Mutex
	workers map[string]map[string]gitDone // 주인 쪽: 일꾼이 보낸 g.done(메모리만)
}

func loadGitStore(state string) *gitStore {
	g := &gitStore{path: filepath.Join(state, "gitsync.json"), Recs: map[string]*gitRec{}, busy: map[string]bool{}}
	if b, err := os.ReadFile(g.path); err == nil {
		_ = json.Unmarshal(b, g)
		if g.Recs == nil {
			g.Recs = map[string]*gitRec{}
		}
	}
	return g
}

func (g *gitStore) saveLocked() {
	b, _ := json.MarshalIndent(g, "", "  ")
	tmp := g.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, g.path)
	}
}

func (g *gitStore) get(id string) (gitRec, bool) {
	if g == nil {
		return gitRec{}, false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.Recs[id]
	if !ok {
		return gitRec{}, false
	}
	return *r, true
}

func (g *gitStore) put(id string, r gitRec) {
	if g == nil {
		return
	}
	g.mu.Lock()
	r.At = time.Now()
	g.Recs[id] = &r
	g.saveLocked()
	g.mu.Unlock()
}

func (g *gitStore) forget(id string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	if _, ok := g.Recs[id]; ok {
		delete(g.Recs, id)
		g.saveLocked()
	}
	g.mu.Unlock()
}

// prune: 살아 있는 세션도 보관함 항목도 아닌 기록을 지운다.
func (g *gitStore) prune(alive map[string]bool) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for id := range g.Recs {
		if !alive[id] {
			delete(g.Recs, id)
			n++
		}
	}
	if n > 0 {
		g.saveLocked()
	}
	return n
}

func (s *Server) gitPrune() {
	if s.gits == nil {
		return
	}
	alive := map[string]bool{}
	s.mu.Lock()
	for id := range s.sessions {
		alive[id] = true
	}
	s.mu.Unlock()
	if s.shelf != nil {
		s.shelf.mu.Lock()
		for _, it := range s.shelf.items {
			alive[it.ID] = true
		}
		s.shelf.mu.Unlock()
	}
	if n := s.gits.prune(alive); n > 0 {
		log.Printf("git 기록 정리: %d개", n)
	}
}

// ---------- git 돌리기 ----------

var (
	credURLRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/@\s]+@`)
	ghTokRe   = regexp.MustCompile(`\b(gh[pousr]_|github_pat_)[A-Za-z0-9_]{10,}`)
)

// redactGit: 주소 안의 사용자:비밀@과 GitHub 토큰 모양을 가린다.
func redactGit(s string) string {
	s = credURLRe.ReplaceAllString(s, "${1}***@")
	return ghTokRe.ReplaceAllString(s, "***")
}

func gitEnvExtra() []string {
	env := []string{"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GCM_INTERACTIVE=never"}
	if os.Getenv("GIT_SSH_COMMAND") == "" {
		env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	return env
}

// gx: git 한 번. 실패하면 가린 stderr(300자)를 함께 준다.
func gx(dir string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitStepTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), gitEnvExtra()...)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	if ctx.Err() != nil {
		err = fmt.Errorf("%d초 안에 끝나지 않음", int(gitStepTimeout.Seconds()))
	}
	return strings.TrimSpace(so.String()), clip(redactGit(strings.TrimSpace(se.String())), 300), err
}

type gitRepo struct {
	Top      string `json:"top"`
	Branch   string `json:"branch"`   // "" = 떠 있는 HEAD
	Upstream string `json:"upstream"` // origin/main
	Remote   string `json:"remote"`   // origin
	Base     string `json:"base"`     // main
	URL      string `json:"url"`      // 자격 증명을 뺀 원격 주소
}

func gitRepoOf(dir string) (*gitRepo, error) {
	top := gitTop(dir)
	if top == "" {
		return nil, errors.New("git 저장소가 아닙니다")
	}
	rp := &gitRepo{Top: top}
	if b, _, err := gx(top, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		rp.Branch = b
	}
	if rp.Branch != "" {
		if u, _, err := gx(top, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err == nil {
			rp.Upstream = u
		}
		rp.Remote, _, _ = gx(top, "config", "--get", "branch."+rp.Branch+".remote")
		m, _, _ := gx(top, "config", "--get", "branch."+rp.Branch+".merge")
		rp.Base = strings.TrimPrefix(m, "refs/heads/")
	}
	if rp.Remote == "" || rp.Remote == "." {
		if rs, _, _ := gx(top, "remote"); rs != "" {
			rp.Remote = strings.Fields(rs)[0]
		}
	}
	if rp.Remote != "" {
		u, _, _ := gx(top, "config", "--get", "remote."+rp.Remote+".url") // get-url은 insteadOf를 풀어 버린다(적힌 주소 그대로 보인다)
		rp.URL = redactGit(u)
	}
	return rp, nil
}

// okRemote: 원격 이름이 git 인자로 안전한가. 저장소 설정(branch.X.remote)에서 오므로 「-」로 시작하면 옵션으로 읽힐 수 있다.
func okRemote(r string) bool {
	return r != "" && !strings.HasPrefix(r, "-") && !strings.ContainsAny(r, " \t\n\x00")
}

// ---------- 시작 전 받기 ----------

type gitStop struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Detail  gitStopDetail `json:"detail"`
}

type gitStopDetail struct {
	Branch   string `json:"branch,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Remote   string `json:"remote,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Behind   int    `json:"behind,omitempty"`
	Files    int    `json:"files,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
}

func (e *gitStop) Error() string { return e.Code + ": " + e.Message }

// gitPrecheck: 받기 검사·ff. 멈추면 *gitStop. 통과하면 받은 뒤 HEAD와 저장소 정보.
func gitPrecheck(dir string) (string, *gitRepo, error) {
	rp, err := gitRepoOf(dir)
	if err != nil {
		return "", nil, &gitStop{Code: "git-no-upstream", Message: "이 프로젝트 폴더가 git 저장소가 아닙니다"}
	}
	d := gitStopDetail{Branch: rp.Branch, Upstream: rp.Upstream, Remote: rp.Remote}
	if rp.Branch == "" || rp.Upstream == "" {
		return "", rp, &gitStop{Code: "git-no-upstream", Message: "연결된 원격 브랜치(upstream)가 없거나 브랜치가 아닌 커밋에 있습니다", Detail: d}
	}
	st, se, err := gx(rp.Top, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		d.Stderr = se
		return "", rp, &gitStop{Code: "git-dirty", Message: "작업 폴더 상태를 읽지 못했습니다", Detail: d}
	}
	if st != "" {
		d.Files = len(strings.Split(st, "\n"))
		return "", rp, &gitStop{Code: "git-dirty", Message: fmt.Sprintf("커밋하지 않은 변경이 %d개 있어 최신 코드를 받지 않았습니다", d.Files), Detail: d}
	}
	remote, _, _ := gx(rp.Top, "config", "--get", "branch."+rp.Branch+".remote")
	if remote != "" && remote != "." && !okRemote(remote) {
		return "", rp, &gitStop{Code: "git-fetch-failed", Message: "원격 이름이 올바르지 않습니다(「-」로 시작)", Detail: d}
	}
	if strings.HasPrefix(rp.Base, "-") {
		return "", rp, &gitStop{Code: "git-no-upstream", Message: "upstream 브랜치 이름이 올바르지 않습니다", Detail: d}
	}
	if remote != "" && remote != "." { // 로컬 브랜치를 upstream으로 둔 경우는 받을 것이 없다
		if _, se, err := gx(rp.Top, "fetch", "--no-tags", remote, rp.Base); err != nil {
			d.Stderr = se
			return "", rp, &gitStop{Code: "git-fetch-failed", Message: remote + "에서 받지 못했습니다(로그인·네트워크)", Detail: d}
		}
	}
	cnt, se, err := gx(rp.Top, "rev-list", "--left-right", "--count", "HEAD...@{u}")
	if err != nil {
		d.Stderr = se
		return "", rp, &gitStop{Code: "git-fetch-failed", Message: "원격과 비교하지 못했습니다", Detail: d}
	}
	if f := strings.Fields(cnt); len(f) == 2 {
		d.Ahead, _ = strconv.Atoi(f[0])
		d.Behind, _ = strconv.Atoi(f[1])
	}
	if d.Ahead > 0 && d.Behind > 0 {
		return "", rp, &gitStop{Code: "git-diverged", Message: fmt.Sprintf("%s 브랜치가 %s보다 %d개 앞서고 %d개 뒤처져 자동으로 받을 수 없습니다", rp.Branch, rp.Upstream, d.Ahead, d.Behind), Detail: d}
	}
	if d.Behind > 0 {
		if _, se, err := gx(rp.Top, "merge", "--ff-only", "@{u}"); err != nil {
			d.Stderr = se
			return "", rp, &gitStop{Code: "git-diverged", Message: "최신 코드로 앞당기지 못했습니다(fast-forward)", Detail: d}
		}
	}
	head, _, _ := gx(rp.Top, "rev-parse", "HEAD")
	return head, rp, nil
}

// gitBeforeStart: createSession에서 부른다. 멈추면 409를 쓰고 false. 통과·해당 없음이면 true와 남길 기록(없으면 nil).
func (s *Server) gitBeforeStart(w http.ResponseWriter, project, dir, agent string, skip bool) (bool, *gitRec) {
	if s.gits == nil || !s.multiMac() || (agent != "claude" && agent != "codex") {
		return true, nil
	}
	if s.projects.GitCfg(project).Mode != "sync" {
		return true, nil
	}
	if skip {
		rec := &gitRec{Project: project, Skipped: true}
		if rp, err := gitRepoOf(dir); err == nil {
			rec.Start, _, _ = gx(rp.Top, "rev-parse", "HEAD")
			rec.Remote, rec.Base = rp.Remote, rp.Base
		}
		return true, rec
	}
	head, rp, err := gitPrecheck(dir)
	if err != nil {
		var st *gitStop
		if errors.As(err, &st) {
			log.Printf("git 받기 멈춤 %s: %s", project, st.Code)
			writeJSONStatus(w, http.StatusConflict, st)
			return false, nil
		}
		http.Error(w, err.Error(), 500)
		return false, nil
	}
	return true, &gitRec{Project: project, Start: head, Remote: rp.Remote, Base: rp.Base}
}

func writeJSONStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// ---------- 브랜치 이름 ----------

var slugBadRe = regexp.MustCompile(`[^a-z0-9-]+`)
var dashesRe = regexp.MustCompile(`-{2,}`)

// macSlug: 짧은 이름 → 소문자·영숫자·-만, 이어진 -는 하나, 앞뒤 - 뗌, 24자까지. 비면 fallback(Mac id 앞 6자).
func macSlug(short, fallback string) string {
	x := slugBadRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(short)), "-")
	x = strings.Trim(dashesRe.ReplaceAllString(x, "-"), "-")
	if len(x) > 24 {
		x = strings.Trim(x[:24], "-")
	}
	if x == "" {
		x = strings.ToLower(fallback)
		if len(x) > 6 {
			x = x[:6]
		}
	}
	return x
}

// gitShort: 브랜치에 쓸 짧은 이름. 일꾼이면 주인이 정한 머리글자, 아니면 「이 Mac 짧은 이름」(기본 M1).
func (s *Server) gitShort() string {
	if ws := s.wsync; ws != nil {
		ws.mu.Lock()
		short := ws.wcfg.Master.Short
		ws.mu.Unlock()
		if short != "" {
			return short
		}
	}
	if s.gits == nil {
		return "M1"
	}
	s.gits.mu.Lock()
	defer s.gits.mu.Unlock()
	if s.gits.Mine != "" {
		return s.gits.Mine
	}
	return "M1"
}

func (s *Server) gitBranch(ticket, suffix string) (string, error) {
	fb := ""
	if s.rtc != nil {
		fb = macID(s.rtc.pubB64)
	}
	b := "railpunch/" + macSlug(s.gitShort(), fb) + "-" + ticket + suffix
	if !refNameRe.MatchString(ticket) {
		return "", fmt.Errorf("브랜치에 쓸 수 없는 세션 번호입니다")
	}
	if _, _, err := gx(os.TempDir(), "check-ref-format", "refs/heads/"+b); err != nil {
		return "", fmt.Errorf("브랜치 이름이 올바르지 않습니다: %s", b)
	}
	return b, nil
}

// ---------- 올리기 ----------

type gitPushResult struct {
	OK      bool       `json:"ok"`
	Code    string     `json:"code,omitempty"` // no-commits | git-mirror | git-push-rejected | git-hook | git-auth | git-push-failed | git-start-moved
	Message string     `json:"message,omitempty"`
	Branch  string     `json:"branch,omitempty"`
	Alt     string     `json:"alt,omitempty"` // 갈라졌을 때 제안하는 다른 이름
	Pushed  *gitPushed `json:"pushed,omitempty"`
	PR      string     `json:"pr,omitempty"`
	PRNote  string     `json:"prNote,omitempty"`
	Stderr  string     `json:"stderr,omitempty"` // 가린 뒤 300자, 응답에만(기록에 남기지 않음)
}

var errGitBusy = errors.New("이 세션 브랜치를 이미 올리는 중입니다")

// gitPush: 세션의 새 커밋을 railpunch/… 브랜치 하나로 올린다.
func (s *Server) gitPush(id, ticket, dir, title string, alt bool) (gitPushResult, error) {
	rec, ok := s.gits.get(id)
	if !ok || rec.Start == "" {
		return gitPushResult{Code: "no-commits", Message: "이 세션에는 git 시작점이 없어 올릴 것이 없습니다"}, nil
	}
	s.gits.mu.Lock()
	if s.gits.busy[id] {
		s.gits.mu.Unlock()
		return gitPushResult{}, errGitBusy
	}
	s.gits.busy[id] = true
	s.gits.mu.Unlock()
	defer func() { s.gits.mu.Lock(); delete(s.gits.busy, id); s.gits.mu.Unlock() }()

	res := s.gitPushRun(rec, ticket, dir, title, alt)
	rec.Code = res.Code
	if res.Pushed != nil {
		rec.Pushed = res.Pushed
	}
	if res.PR != "" {
		rec.PR = res.PR
	}
	if _, still := s.gits.get(id); still { // 그새 지워졌으면 되살리지 않는다
		s.gits.put(id, rec)
	}
	s.audit.log("server", "git-push", id, res.Code+" "+res.Branch)
	s.gitTellMaster(id, res)
	return res, nil
}

// ---------- 여러 Mac: 일꾼 → 주인 g.done (보드에만 보임, 알림은 일꾼 구독으로만) ----------

type gitDone struct {
	Session string     `json:"session"`
	Branch  string     `json:"branch,omitempty"`
	Pushed  *gitPushed `json:"pushed,omitempty"`
	PR      string     `json:"pr,omitempty"`
	Code    string     `json:"code,omitempty"`
	At      time.Time  `json:"at"`
}

// gitTellMaster: 이 Mac이 일꾼이면 연결된 주인 Mac(기기 kind mac)에 결과만 보낸다(코드·브랜치·PR 주소, 출력 원문 없음).
func (s *Server) gitTellMaster(id string, res gitPushResult) {
	if s.rtc == nil || !s.multiMac() {
		return
	}
	msg := map[string]any{"t": "g.done", "session": id, "branch": res.Branch, "pushed": res.Pushed, "pr": res.PR, "code": res.Code}
	s.rtc.mu.Lock()
	var to []*rtcConn
	for dev, c := range s.rtc.conns {
		if d := s.rtc.device(dev); d != nil && d.Kind == "mac" {
			to = append(to, c)
		}
	}
	s.rtc.mu.Unlock()
	for _, c := range to {
		_ = wsRTCConn{c}.sendJSON(msg)
	}
}

// gitFromWorker: 주인 쪽. 일꾼마다 세션별 마지막 결과(최근 200개)만 메모리에 둔다.
func (s *Server) gitFromWorker(worker string, raw []byte) {
	if len(raw) > 16<<10 {
		return
	}
	var d gitDone
	if json.Unmarshal(raw, &d) != nil || !refNameRe.MatchString(d.Session) {
		return
	}
	d.At = time.Now()
	d.Branch, d.PR, d.Code = clip(d.Branch, 200), clip(redactGit(d.PR), 300), clip(d.Code, 40)
	if d.Pushed != nil {
		d.Pushed.Remote = clip(redactGit(d.Pushed.Remote), 300)
	}
	if s.gits == nil {
		return
	}
	g := s.gits
	g.wmu.Lock()
	defer g.wmu.Unlock()
	if g.workers == nil {
		g.workers = map[string]map[string]gitDone{}
	}
	m := g.workers[worker]
	if m == nil {
		m = map[string]gitDone{}
		g.workers[worker] = m
	}
	if _, ok := m[d.Session]; !ok && len(m) >= 200 {
		for k := range m { // 아무 하나를 버린다(메모리 상한)
			delete(m, k)
			break
		}
	}
	m[d.Session] = d
}

// GET /api/macs/{id}/git: 그 일꾼이 보낸 세션별 마지막 올리기 결과.
func (s *Server) macGit(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac 화면에서만 볼 수 있습니다", 403)
		return
	}
	out := map[string]gitDone{}
	if g := s.gits; g != nil {
		g.wmu.Lock()
		for k, v := range g.workers[r.PathValue("id")] {
			out[k] = v
		}
		g.wmu.Unlock()
	}
	writeJSON(w, map[string]any{"sessions": out})
}

func (s *Server) gitPushRun(rec gitRec, ticket, dir, title string, alt bool) gitPushResult {
	rp, err := gitRepoOf(dir)
	if err != nil {
		return gitPushResult{Code: "git-push-failed", Message: err.Error()}
	}
	remote := rec.Remote
	if remote == "" || remote == "." {
		remote = rp.Remote
	}
	if remote == "" {
		return gitPushResult{Code: "git-push-failed", Message: "원격이 없습니다"}
	}
	if !okRemote(remote) {
		return gitPushResult{Code: "git-push-failed", Message: "원격 이름이 올바르지 않습니다(「-」로 시작)"}
	}
	if m, _, _ := gx(rp.Top, "config", "--bool", "--get", "remote."+remote+".mirror"); m == "true" {
		return gitPushResult{Code: "git-mirror", Message: "이 저장소는 원격이 mirror로 설정돼 있어 브랜치 하나만 올릴 수 없습니다. Railpunch는 올리지 않습니다"}
	}
	head, _, _ := gx(rp.Top, "rev-parse", "HEAD")
	if head == "" || head == rec.Start {
		return gitPushResult{Code: "no-commits", Message: "올릴 커밋 없음"}
	}
	if rec.Pushed != nil && rec.Pushed.Head == head && !alt {
		return gitPushResult{Code: "no-commits", Message: "새 커밋 없음(이미 " + rec.Pushed.Branch + "에 올림)", Branch: rec.Pushed.Branch}
	}
	if _, _, err := gx(rp.Top, "merge-base", "--is-ancestor", rec.Start, "HEAD"); err != nil {
		return gitPushResult{Code: "git-start-moved", Message: "세션 시작점이 지금 HEAD의 조상이 아니라(되감기·브랜치 바꿈) 올리지 않았습니다"}
	}
	n, _, _ := gx(rp.Top, "rev-list", "--count", rec.Start+"..HEAD")
	commits, _ := strconv.Atoi(n)
	dirty := 0
	if st, _, _ := gx(rp.Top, "status", "--porcelain", "--untracked-files=no"); st != "" {
		dirty = len(strings.Split(st, "\n"))
	}
	suffix := ""
	if alt {
		suffix = "-2"
	}
	branch, err := s.gitBranch(ticket, suffix)
	if err != nil {
		return gitPushResult{Code: "git-push-failed", Message: err.Error()}
	}
	if rec.Pushed != nil && !alt && strings.HasPrefix(rec.Pushed.Branch, branch) {
		branch = rec.Pushed.Branch // 한 번 -2로 올렸으면 그 브랜치에 이어 올린다
	}
	so, se, err := gx(rp.Top, "-c", "push.followTags=false", "push", "--porcelain", "--no-follow-tags", remote, "HEAD:refs/heads/"+branch)
	res := gitPushResult{Branch: branch, Stderr: se}
	if err != nil {
		res.Code, res.Message = classifyPush(rp.Top, redactGit(so)+"\n"+se) // --porcelain은 [rejected]를 stdout에 쓴다
		if res.Code == "git-push-rejected" && !alt {
			res.Alt = branch + "-2"
		}
		return res
	}
	url, _, _ := gx(rp.Top, "config", "--get", "remote."+remote+".url")
	res.OK, res.Stderr = true, ""
	res.Pushed = &gitPushed{Branch: branch, Remote: redactGit(url), At: time.Now(), Commits: commits, Dirty: dirty, Head: head}
	if dirty > 0 {
		res.Message = fmt.Sprintf("커밋하지 않은 변경 %d개는 올리지 않았습니다", dirty)
	}
	if s.projects.GitCfg(rec.Project).PR {
		res.PR, res.PRNote = ghDraftPR(rp.Top, branch, rec.Base, title, ticket)
	}
	return res
}

func classifyPush(top, se string) (string, string) {
	low := strings.ToLower(se)
	switch {
	case strings.Contains(low, "[rejected]") || strings.Contains(low, "non-fast-forward") || strings.Contains(low, "fetch first"):
		return "git-push-rejected", "원격에 같은 이름 브랜치가 이미 있고 이 작업과 갈라졌습니다"
	case strings.Contains(low, "authentication") || strings.Contains(low, "could not read username") || strings.Contains(low, "permission denied") ||
		strings.Contains(low, "terminal prompts disabled") || strings.Contains(low, "returned error: 403") || strings.Contains(low, "403 forbidden") ||
		strings.Contains(low, "could not read from remote") || (strings.Contains(low, "permission to ") && strings.Contains(low, " denied")): // 「403」만 보면 경로·주소 속 숫자(…1234036…)를 인증 실패로 잘못 본다. 대소문자는 low로 무시
		return "git-auth", "이 Mac의 git 로그인으로 올리지 못했습니다. 터미널에서 git push가 되는지 확인하세요"
	}
	if hookPath(top, "pre-push") != "" {
		return "git-hook", "올리기 전 훅(pre-push)이 막았습니다"
	}
	return "git-push-failed", "올리지 못했습니다"
}

func hookPath(top, name string) string {
	p, _, err := gx(top, "rev-parse", "--git-path", "hooks/"+name)
	if err != nil || p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(top, p)
	}
	if fi, err := os.Stat(p); err == nil && fi.Mode()&0o111 != 0 {
		return p
	}
	return ""
}

// ghDraftPR: gh가 있고 로그인돼 있을 때만 draft PR. 주소만 돌려준다(gh 출력 원문은 남기지 않음).
func ghDraftPR(top, branch, base, title, ticket string) (string, string) {
	if _, err := exec.LookPath(ghBin); err != nil {
		return "", "gh가 없어 PR은 만들지 않았습니다"
	}
	if _, err := ghRun(top, "auth", "status"); err != nil {
		return "", "gh가 로그인되지 않아 PR은 만들지 않았습니다"
	}
	if strings.TrimSpace(title) == "" {
		title = "Railpunch " + ticket
	}
	args := []string{"pr", "create", "--draft", "--head", branch, "--title", clip(title, 200), "--body", "Railpunch 세션 " + ticket + "에서 올림"}
	if base != "" {
		args = append(args, "--base", base)
	}
	out, err := ghRun(top, args...)
	if err != nil {
		return "", "PR을 만들지 못했습니다"
	}
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "https://") {
			return redactGit(l), ""
		}
	}
	return "", "PR 주소를 받지 못했습니다"
}

func ghRun(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ghBin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// ghVisibility: public | private | unknown. gh가 없거나 GitHub 원격이 아니거나 10초 안에 답이 없으면 unknown.
func ghVisibility(top, url string) string {
	if !strings.Contains(url, "github.com") {
		return "unknown"
	}
	if _, err := exec.LookPath(ghBin); err != nil {
		return "unknown"
	}
	out, err := ghRun(top, "repo", "view", url, "--json", "visibility", "-q", ".visibility")
	if err != nil {
		return "unknown"
	}
	switch strings.ToUpper(strings.TrimSpace(out)) {
	case "PUBLIC":
		return "public"
	case "PRIVATE":
		return "private"
	}
	return "unknown" // INTERNAL 등은 확인을 받는다
}

// gitAutoPush: 끝내기·보관 때. autoPush가 켜진 sync 프로젝트만, 뒤에서.
func (s *Server) gitAutoPush(sess *Session) {
	if s.gits == nil || !s.multiMac() || sess == nil {
		return
	}
	sn := sess.snapshot()
	c := s.projects.GitCfg(sn.Project)
	if c.Mode != "sync" || !c.AutoPush {
		return
	}
	if _, ok := s.gits.get(sn.ID); !ok {
		return
	}
	ticket, title := ticketOf(&sn)
	s.gits.bg.Add(1)
	go func() {
		defer s.gits.bg.Done()
		res, err := s.gitPush(sn.ID, ticket, sn.Dir, title, false)
		if err != nil {
			return
		}
		log.Printf("git 자동 올리기 %s: %s %s", sn.ID, map[bool]string{true: "ok", false: res.Code}[res.OK], res.Branch)
	}()
}

// ---------- HTTP ----------

// gitActor: 사람 화면(marks.go screenActor 허용 목록)과 이 Mac의 주인 Mac 프록시(일꾼 git 켜기). hook 토큰은 auth를 지나지 못한다.
func (s *Server) gitActor(w http.ResponseWriter, r *http.Request) bool {
	ok, why := s.screenActor(r, true)
	if !ok {
		http.Error(w, why, 403)
	}
	return ok
}

// GET·POST /api/projects/{id}/git
func (s *Server) projectGit(w http.ResponseWriter, r *http.Request) {
	if !s.gitActor(w, r) {
		return
	}
	id := r.PathValue("id")
	dir, err := s.projects.Dir(id)
	if err != nil {
		http.Error(w, err.Error(), 404)
		return
	}
	cur := s.projects.GitCfg(id)
	if cur.Mode == "" {
		cur.Mode = "off"
	}
	rp, rerr := gitRepoOf(dir)
	vis := "unknown"
	if r.Method == http.MethodGet {
		if rp != nil {
			vis = ghVisibility(rp.Top, rp.URL)
		}
		writeJSON(w, map[string]any{"mode": cur.Mode, "pr": cur.PR, "autoPush": cur.AutoPush, "repo": rp, "visibility": vis, "short": s.gitShort()})
		return
	}
	var in struct {
		Mode     string `json:"mode"`
		PR       *bool  `json:"pr"`
		AutoPush *bool  `json:"autoPush"`
		Confirm  bool   `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	next := cur
	if in.Mode != "" {
		if in.Mode != "off" && in.Mode != "sync" {
			http.Error(w, "mode는 off 또는 sync입니다", 400)
			return
		}
		next.Mode = in.Mode
	}
	if in.PR != nil {
		next.PR = *in.PR
	}
	if in.AutoPush != nil {
		next.AutoPush = *in.AutoPush
	}
	if next.Mode == "sync" && (rerr != nil || rp.Remote == "") {
		http.Error(w, "이 프로젝트에는 git 원격이 없습니다", 400)
		return
	}
	if rp != nil {
		vis = ghVisibility(rp.Top, rp.URL)
	}
	if next.AutoPush && !cur.AutoPush && vis != "private" && !in.Confirm {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"code": "confirm-public", "visibility": vis})
		return
	}
	if err := s.projects.SetGit(id, next); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	s.audit.log(actorOf(r), "project-git", id, fmt.Sprintf("%s pr=%v autoPush=%v vis=%s", next.Mode, next.PR, next.AutoPush, vis))
	writeJSON(w, map[string]any{"mode": next.Mode, "pr": next.PR, "autoPush": next.AutoPush, "repo": rp, "visibility": vis, "short": s.gitShort()})
}

// GET /api/sessions/{id}/git: 세션 git 기록(시작점·올린 브랜치·PR·마지막 코드).
func (s *Server) sessionGit(w http.ResponseWriter, r *http.Request) {
	if !s.gitActor(w, r) {
		return
	}
	rec, ok := s.gits.get(r.PathValue("id"))
	if !ok {
		http.Error(w, "이 세션에는 git 기록이 없습니다", 404)
		return
	}
	writeJSON(w, rec)
}

// POST /api/sessions/{id}/git/push {alt}: [브랜치 올리기]. alt면 railpunch/…-2로.
func (s *Server) sessionGitPush(w http.ResponseWriter, r *http.Request) {
	if !s.gitActor(w, r) {
		return
	}
	id := r.PathValue("id")
	var in struct {
		Alt bool `json:"alt"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in)
	rec, ok := s.gits.get(id)
	if !ok {
		http.Error(w, "이 세션에는 git 기록이 없습니다", 404)
		return
	}
	var ticket, title, dir string
	if sess := s.get(id); sess != nil {
		sn := sess.snapshot()
		ticket, title = ticketOf(&sn)
		dir = sn.Dir
	} else if it, ok := s.shelf.get(id); ok {
		ticket, title, dir = it.Ticket, it.Title, it.Dir
	} else {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	if dir == "" {
		dir, _ = s.projects.Dir(rec.Project)
	}
	res, err := s.gitPush(id, ticket, dir, title, in.Alt)
	if err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	s.audit.log(actorOf(r), "git-push-request", id, res.Code)
	if !res.OK && res.Code != "no-commits" {
		writeJSONStatus(w, http.StatusConflict, res)
		return
	}
	writeJSON(w, res)
}

// GET·PUT /api/git/settings {short}: 「이 Mac 짧은 이름」(1~3자 영숫자).
var gitShortRe = regexp.MustCompile(`^[A-Za-z0-9]{1,3}$`)

func (s *Server) gitSettings(w http.ResponseWriter, r *http.Request) {
	if !s.gitActor(w, r) {
		return
	}
	if r.Method == http.MethodPut {
		var in struct {
			Short string `json:"short"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || !gitShortRe.MatchString(in.Short) {
			http.Error(w, "짧은 이름은 영문·숫자 1~3자입니다", 400)
			return
		}
		s.gits.mu.Lock()
		s.gits.Mine = in.Short
		s.gits.saveLocked()
		s.gits.mu.Unlock()
		s.audit.log(actorOf(r), "git-short", in.Short, "")
	}
	writeJSON(w, map[string]string{"short": s.gitShort()})
}
