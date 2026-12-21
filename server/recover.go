package main

// 한도 중단 뒤 복구 범위와 미리 보기(stopped.go).
//   - 누가 고쳤나: 세션마다 도구가 고친 파일을 남긴다(Touched, 메모리 + sessions.json, 화면 목록에는 싣지 않음).
//       Claude: PreToolUse·PostToolUse의 Write·Edit·MultiEdit·NotebookEdit file_path/notebook_path.
//       Codex : 도구 입력 글의 apply_patch 머리줄(「*** Add/Update/Delete File:」·「*** Move to:」, codex_taint.go patchHeadRe).
//       셸 명령(sed -i·mv 등)으로 고친 파일은 알 수 없다 → 「누가 고쳤는지 모름(unknown)」.
//   - 바뀐 파일 나누기(classify): 시작점 이후 바뀐 파일마다
//       mine     이 세션(서브에이전트 포함)이 고침
//       others   같은 저장소의 다른 세션이 이 세션 시작 뒤에 고침
//       conflict 둘 다 고침(충돌)
//       unknown  아무 세션 기록에도 없음
//   - 되돌리기는 이 세션이 편집했고 이후 수정 흔적이 없는 파일에만 적용한다.
//   - 미리 보기는 파일 내용 없이 진행 상황·남은 일·변경 주체를 보여 준다.

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Touch struct {
	Path       string     `json:"path"` // 절대 경로(정리됨)
	At         time.Time  `json:"at"`
	Stamp      string     `json:"stamp"`
	Before     string     `json:"before,omitempty"` // 첫 편집 직전. 누락되거나 연속성이 끊기면 빈 값으로 유지한다.
	expected   string     // 예상 내용의 지문. 저장하지 않는다.
	pending    [32]byte   // 진행 중에는 Stamp 비움. 재시작 때도 미완료 기록은 보호한다.
	OverflowAt *time.Time `json:"overflowAt,omitempty"`
	Overflow   []byte     `json:"overflow,omitempty"` // 한도 밖 경로의 해시 비트. 다른 세션의 복원에서 보호한다.
}

type Todo struct {
	Text   string `json:"text"`
	Status string `json:"status"` // pending | in_progress | completed
}

const touchMax = 300

// sensitiveName: 시작점에 넣지 않는 파일(저장소 기준 상대 경로, / 구분).
func sensitiveName(rel string) bool {
	rel = strings.ToLower(filepath.ToSlash(rel))
	for _, dir := range []string{".config/gh", ".config/gcloud", "library/keychains", "library/cookies"} {
		if strings.Contains("/"+rel+"/", "/"+dir+"/") {
			return true
		}
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".railpunch-recovery-") {
			return true
		}
		switch part {
		case ".git-credentials", ".hatch", ".codex", ".claude.json", "application_default_credentials.json":
			return true
		}
	}
	for _, seg := range strings.Split(path.Dir(rel), "/") {
		switch seg {
		case ".ssh", ".aws", ".gnupg", ".gcloud", ".azure", ".docker", ".kube":
			return true
		}
	}
	b := path.Base(rel)
	if b == ".env" || strings.HasPrefix(b, ".env.") || strings.HasSuffix(b, ".env") {
		switch b {
		case ".env.example", ".env.sample", ".env.template", ".env.dist", ".env.defaults":
			return false
		}
		return true
	}
	if strings.HasPrefix(b, "id_rsa") || strings.HasPrefix(b, "id_dsa") || strings.HasPrefix(b, "id_ecdsa") || strings.HasPrefix(b, "id_ed25519") {
		return true
	}
	if strings.HasPrefix(b, "terraform.tfstate") || strings.HasPrefix(b, "service-account") || strings.HasPrefix(b, "secrets.") {
		return true
	}
	switch b {
	case ".netrc", ".npmrc", ".pypirc", ".pgpass", "credentials", "credentials.json", "token.json", ".htpasswd", "auth.json", "turn.json":
		return true
	}
	switch path.Ext(b) {
	case ".pem", ".key", ".p12", ".pfx", ".p8", ".jks", ".keystore", ".kdbx", ".tfvars", ".secret", ".secrets", ".mobileprovision", ".ovpn", ".asc", ".gpg":
		return true
	}
	return false
}

// ── 고친 파일 기록 ──

var claudeWriteTools = map[string]bool{"Write": true, "Edit": true, "MultiEdit": true, "NotebookEdit": true}

// touchedPaths: 도구 하나가 고친 파일(절대 경로). dir은 훅의 작업 폴더(없으면 세션 폴더).
func touchedPaths(agent, tool string, input json.RawMessage, dir string) []string {
	if !claudeWriteTools[tool] && tool != "apply_patch" {
		return nil
	}
	var m map[string]any
	var str string
	if json.Unmarshal(input, &m) != nil {
		if json.Unmarshal(input, &str) != nil || str == "" {
			return nil
		}
		m = map[string]any{"input": str}
	}
	abs := func(base, p string) string {
		if p == "" || p != strings.TrimSpace(p) || strings.ContainsRune(p, 0) || strings.Contains("/"+p+"/", "/../") {
			return ""
		}
		if !filepath.IsAbs(p) {
			if !filepath.IsAbs(base) {
				return ""
			}
			p = filepath.Join(base, p)
		}
		// 경로를 줄여 다른 파일로 귀속하지 않는다. 상위 폴더가 새로 생기는 경우도 고려한다.
		parent := filepath.Dir(p)
		for {
			real, err := filepath.EvalSymlinks(parent)
			if err == nil {
				rel, err := filepath.Rel(parent, p)
				if err != nil {
					return ""
				}
				return filepath.Join(real, rel)
			}
			if !os.IsNotExist(err) || filepath.Dir(parent) == parent {
				return ""
			}
			parent = filepath.Dir(parent)
		}
	}
	if agent == "claude" && claudeWriteTools[tool] {
		k := "file_path"
		if tool == "NotebookEdit" {
			k = "notebook_path"
		}
		v, _ := m[k].(string)
		if p := abs(dir, v); p != "" {
			return []string{p}
		}
		return nil
	}
	if agent != "codex" || tool != "apply_patch" {
		return nil
	}
	patch, _ := m["input"].(string)
	if other, _ := m["patch"].(string); other != "" {
		if patch != "" {
			return nil
		}
		patch = other
	}
	patch = strings.TrimSpace(strings.ReplaceAll(patch, "\r\n", "\n"))
	if !strings.HasPrefix(patch, "*** Begin Patch\n") || !strings.HasSuffix(patch, "\n*** End Patch") {
		return nil
	}
	base := dir
	wd, _ := m["workdir"].(string)
	if cwd, _ := m["cwd"].(string); cwd != "" {
		if wd != "" && wd != cwd {
			return nil
		}
		wd = cwd
	}
	if wd != "" {
		base = abs(dir, wd)
	}
	var out []string
	for _, mm := range patchHeadRe.FindAllStringSubmatch(patch, -1) {
		if p := abs(base, mm[1]); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// 원문 그대로의 Git blob 번호와 실행 비트. 필터가 내용을 변환하면 일치하지 않아 보호한다.
func editStamp(p string) string { return stampFile(p, os.Lstat, os.Open) }

func stampFile(p string, lstat func(string) (os.FileInfo, error), open func(string) (*os.File, error)) string {
	fi, err := lstat(p)
	if os.IsNotExist(err) {
		return "deleted"
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > snapFileMax {
		return ""
	}
	f, err := open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(fi, info) {
		return ""
	}
	h := sha1.New()
	fmt.Fprintf(h, "blob %d%c", fi.Size(), 0)
	n, err := io.Copy(h, io.LimitReader(f, fi.Size()+1))
	if err != nil || n != fi.Size() {
		return ""
	}
	after, err := lstat(p)
	if err != nil || !os.SameFile(fi, after) || fi.Mode() != after.Mode() || fi.ModTime() != after.ModTime() || fi.Size() != after.Size() {
		return ""
	}
	mode := "100644"
	if fi.Mode()&0100 != 0 {
		mode = "100755"
	}
	return fmt.Sprintf("%s %x", mode, h.Sum(nil))
}

func gitEditStamps(ctx context.Context, top, commit string, rels []string) (map[string]string, error) {
	stamps := make(map[string]string, len(rels))
	for _, rel := range rels {
		if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel || rel == "." {
			return nil, fmt.Errorf("파일 경로를 확인하지 못했습니다")
		}
		stamps[rel] = "deleted"
	}
	if len(rels) == 0 {
		return stamps, nil
	}
	args := append([]string{"--literal-pathspecs", "ls-tree", "-z", commit, "--"}, rels...)
	out, err := gitRun(ctx, top, nil, nil, args...)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(out, "\x00") {
		if line == "" {
			continue
		}
		header, p, ok := strings.Cut(line, "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("시작점 지문을 확인하지 못했습니다")
		}
		if fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
			stamps[p] = ""
		} else {
			stamps[p] = fields[0] + " " + fields[2]
		}
	}
	return stamps, nil
}

// 전체 기록을 밀어내면 이전 충돌이 사라진다. 초과 경로는 복원 허용에 쓰지 않고
// 다른 세션이 같은 경로를 되돌리지 않도록 해시 하위 16비트로만 기억한다.
func externalTouchKey(p string) string { return fmt.Sprintf("external:%x", sha256.Sum256([]byte(p))) }

func overflowBit(p string) (int, byte) {
	h := sha256.Sum256([]byte(p))
	n := int(h[0])<<8 | int(h[1])
	return n / 8, 1 << uint(n%8)
}

func (s *Server) trackEditLocked(sess *Session, in hookIn, pre bool, now time.Time) {
	dir := in.Cwd
	if dir == "" {
		dir = sess.Dir
	}
	paths := touchedPaths(sess.Agent, in.ToolName, in.ToolInput, dir)
	if len(paths) == 0 {
		return
	}
	exclude := s.recoveryFilter(sess.Dir, sess.Project)
	var sections map[string]string
	if pre && in.ToolName == "apply_patch" {
		sections = recoverySections(in.ToolInput, paths)
	}
	var key [32]byte
	if in.ToolUseID != "" {
		key = sha256.Sum256([]byte(in.AgentID + "\x00" + in.ToolUseID + "\x00" + in.ToolName))
	}
	next := append([]Touch(nil), sess.Touched...)
	index := map[string]int{}
	for i, t := range next {
		index[t.Path] = i
	}
	root, _ := filepath.EvalSymlinks(sess.Dir)
	canStamp := sess.Check != nil && sess.Check.Start != "" && root != ""
	var overflow []byte
	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p] || sensitiveName(p) || strings.Contains(strings.ToLower(p), "/.git/") {
			continue
		}
		seen[p] = true
		// 다른 프로젝트에서 이 경로에 쓴 경우도 충돌을 표시하되 경로나 내용은 남기지 않는다.
		external := root != "" && !inside(root, p)
		if external {
			p = externalTouchKey(p)
		} else if exclude(p) {
			continue
		}
		i, ok := index[p]
		if !ok && len(next) >= touchMax {
			// 첫 항목은 교체되지 않으므로 한도 정보도 함께 저장한다.
			t := &next[0]
			if overflow == nil {
				overflow = make([]byte, 8192)
				copy(overflow, t.Overflow)
				t.Overflow = overflow
				t.OverflowAt = &now
			}
			b, mask := overflowBit(p)
			t.Overflow[b] |= mask
			continue
		}
		if !ok {
			i = len(next)
			next = append(next, Touch{Path: p})
		}
		t := &next[i]
		t.At = now
		stamp := ""
		if canStamp && !external && in.ToolUseID != "" {
			stamp = editStamp(p)
		}
		if pre {
			if !ok {
				t.Before = stamp
			} else if t.Stamp == "" || t.Stamp != stamp {
				t.Before = ""
			}
			t.expected = ""
			if t.Before != "" {
				t.expected = predictEdit(p, stamp, in.ToolName, in.ToolInput, sections[p])
			}
			t.pending = key
			t.Stamp = ""
		} else {
			if t.pending != key || in.ToolUseID == "" || t.expected == "" || t.expected != stamp {
				t.Before = ""
			}
			t.pending = [32]byte{}
			t.expected = ""
			t.Stamp = stamp
		}
	}
	sess.Touched = next
}

func (sess *Session) noteToolUseLocked(tool string, input json.RawMessage, now time.Time) {
	if !isAgentKind(sess.Agent) {
		return
	}
	if k := actKind(tool); k != "" {
		sess.act, sess.actAt = k, now
		if sess.firstActAt.IsZero() {
			sess.firstActAt = now
		}
	}
	if todos := parseTodos(tool, input); todos != nil {
		sess.Todos = todos
		sess.todosLive = true // 객실 진행 줄은 이번 차례의 목록만 센다(easy_progress.go)
	}
}

// parseTodos: Claude TodoWrite {todos:[{content,status}]}, Codex update_plan {plan:[{step,status}]}.
func parseTodos(tool string, input json.RawMessage) []Todo {
	if tool != "TodoWrite" && tool != "update_plan" {
		return nil
	}
	var in struct {
		Todos []struct{ Content, Status string } `json:"todos"`
		Plan  []struct{ Step, Status string }    `json:"plan"`
	}
	if json.Unmarshal(input, &in) != nil {
		return nil
	}
	out := []Todo{}
	for _, t := range in.Todos {
		out = append(out, Todo{clip(t.Content, 160), t.Status})
	}
	for _, t := range in.Plan {
		out = append(out, Todo{clip(t.Step, 160), t.Status})
	}
	if len(out) > 30 {
		out = out[:30]
	}
	return out
}

// ── 바뀐 파일 나누기 ──

type ScopedFile struct {
	Path   string   `json:"path"`   // 저장소 기준 상대 경로
	Status string   `json:"status"` // A·M·D
	Owner  string   `json:"owner"`  // mine | others | conflict | unknown
	By     []string `json:"by,omitempty"`
}

type Scope struct {
	Files    []ScopedFile `json:"files"`
	Mine     int          `json:"mine"`
	Others   int          `json:"others"`
	Conflict int          `json:"conflict"`
	Unknown  int          `json:"unknown"`
	Live     []string     `json:"live,omitempty"` // 같은 저장소에서 아직 살아 있는 다른 세션(티켓 번호)
	Base     string       `json:"-"`
	Top      string       `json:"-"`
	now      string
}

type peerTouch struct {
	overflow []byte
	ticket   string
	live     bool
	at       map[string]time.Time
}

// repoPeers: 같은 저장소의 다른 세션들이 고친 파일(since 뒤의 것만)과 살아 있는지.
func (s *Server) repoPeers(self *Session, top string, since time.Time) []peerTouch {
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		if x != self {
			list = append(list, x)
		}
	}
	s.mu.Unlock()
	var out []peerTouch
	for _, x := range list {
		x.mu.Lock()
		dir, exited, touched := x.Dir, x.Exited, x.Touched
		sn := Session{ID: x.ID, Meta: x.Meta}
		x.mu.Unlock()

		// 편집한 절대 경로를 우선한다. 다른 프로젝트에서 이 저장소 파일을 바꾼 경우도 보호한다.
		sameDir := false
		if dir != "" && !exited {
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				sameDir = real == top || inside(top, real)
			}
		}

		ticket, _ := ticketOf(&sn)
		p := peerTouch{ticket: ticket, live: sameDir, at: map[string]time.Time{}}
		for _, t := range touched {
			if t.OverflowAt != nil && !t.OverflowAt.Before(since) {
				p.overflow = t.Overflow
			}
			if !t.At.Before(since) && (inside(top, t.Path) || strings.HasPrefix(t.Path, "external:")) {
				p.at[t.Path] = t.At
			}
		}
		if len(p.at) > 0 || p.live || len(p.overflow) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// classify: 시작점 이후 바뀐 파일을 누가 고쳤는지로 나눈다.
func (s *Server) classify(sess *Session) (*Scope, error) {
	sn := sess.snapshot()
	if sn.Check == nil || sn.Check.Start == "" {
		return nil, errNoStart
	}
	top := gitTop(sn.Dir)
	list, now, err := changedSinceTop(top, sn.Check.Start, s.recoveryFilter(sn.Dir, sn.Project))
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	mine := map[string]Touch{}
	for _, t := range sess.Touched {
		mine[t.Path] = t
	}
	sess.mu.Unlock()
	since := sn.Check.StartedAt
	if since.IsZero() {
		since = sn.CreatedAt
	}
	peers := s.repoPeers(sess, top, since)
	var rels []string
	for _, f := range list {
		if _, ok := mine[filepath.Join(top, f.Path)]; ok {
			rels = append(rels, f.Path)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start, err := gitEditStamps(ctx, top, sn.Check.Start, rels)
	if err != nil {
		return nil, err
	}
	current, err := gitEditStamps(ctx, top, now, rels)
	if err != nil {
		return nil, err
	}
	sc := &Scope{Files: []ScopedFile{}, Base: sn.Check.Start, Top: top, now: now}
	for _, p := range peers {
		if p.live {
			sc.Live = append(sc.Live, p.ticket)
		}
	}
	sort.Strings(sc.Live)
	for _, f := range list {
		full := filepath.Join(top, filepath.FromSlash(f.Path))
		var by []string
		external := externalTouchKey(full)
		b, mask := overflowBit(full)
		eb, em := overflowBit(external)
		for _, p := range peers {
			_, ext := p.at[external]
			if _, ok := p.at[full]; ok || ext || (b < len(p.overflow) && p.overflow[b]&mask != 0) || (eb < len(p.overflow) && p.overflow[eb]&em != 0) {
				by = append(by, p.ticket)
			}
		}
		sort.Strings(by)
		t, ours := mine[full]
		owner := "unknown"
		switch {
		case ours && (len(by) > 0 || t.At.Before(since) || t.Before == "" || t.Before != start[f.Path] || t.Stamp == "" || t.Stamp != current[f.Path] || editStamp(full) != t.Stamp):
			owner = "conflict"
			sc.Conflict++
		case ours:
			owner = "mine"
			sc.Mine++
		case len(by) > 0:
			owner = "others"
			sc.Others++
		default:
			sc.Unknown++
		}
		sc.Files = append(sc.Files, ScopedFile{Path: f.Path, Status: f.Status, Owner: owner, By: by})
	}
	return sc, nil
}

// ── 미리 보기 ──

type Preview struct {
	Revision   string     `json:"revision"`
	Undo       []string   `json:"undo,omitempty"`
	Agent      string     `json:"agent"`
	Request    string     `json:"request"`
	Progress   string     `json:"progress,omitempty"` // 멈춘 지점(마지막 말)
	Todos      []Todo     `json:"todos,omitempty"`
	Left       int        `json:"left"` // 남은 할 일 수(완료 아닌 것)
	Scope      *Scope     `json:"scope,omitempty"`
	NoStart    bool       `json:"noStart,omitempty"`
	Secret     int        `json:"secret,omitempty"` // 민감해서 시작점에서 뺀 파일 수(이름은 싣지 않음)
	Revert     int        `json:"revert"`           // 지금 되돌리기를 누르면 되돌릴 파일 수(unknown 고르지 않았을 때)
	Kept       int        `json:"kept"`             // 되돌리지 않고 남길 파일 수
	CanHandoff bool       `json:"canHandoff"`
	HandoffWhy string     `json:"handoffWhy,omitempty"` // 못 넘기는 이유: no-cli | limited | not-agent
	Other      string     `json:"other,omitempty"`
	Until      *time.Time `json:"until,omitempty"`
}

func (s *Server) buildPreview(sess *Session) (*Preview, error) {
	sn := sess.snapshot()
	if sn.Check == nil || sn.Check.Stopped == nil {
		return nil, errNoStart
	}
	sess.mu.Lock()
	todos := append([]Todo(nil), sess.Todos...)
	sess.mu.Unlock()
	pv := &Preview{Agent: sn.Agent, Request: clip(requestOf(&sn), 400), Todos: todos}
	for _, t := range todos {
		if t.Status != "completed" {
			pv.Left++
		}
	}
	if c := sn.Check; c != nil {
		pv.Secret = c.Secret
		if c.Stopped != nil {
			pv.Progress = c.Stopped.LastMsg
			u := c.Stopped.Until
			pv.Until = &u
		}
	}
	if pv.Progress == "" {
		pv.Progress = clip(lastReplyOf(sess), 600)
	}
	if sn.Check.Start == "" {
		pv.NoStart = true
	} else {
		sc, err := s.classify(sess)
		if err != nil {
			return nil, err
		}
		pv.Scope = sc
		for _, f := range sc.Files {
			if f.Owner == "mine" {
				pv.Revert++
			} else {
				pv.Kept++
			}
		}
	}
	tree := ""
	if pv.Scope != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		tree, err = gitRun(ctx, pv.Scope.Top, nil, nil, "rev-parse", pv.Scope.now+"^{tree}")
		if err != nil {
			return nil, err
		}
		changed := map[string]bool{}
		for _, f := range pv.Scope.Files {
			changed[f.Path] = true
		}
		exclude := []recoveryExclude{s.recoveryFilter(sn.Dir, sn.Project)}
		for _, p := range sn.Check.RevertedFiles {
			if !changed[p] && !recoveryExcluded(pv.Scope.Top, p, exclude) {
				pv.Undo = append(pv.Undo, p)
			}
		}
	}
	// 관련 없는 세션의 시작·종료만으로 예약을 취소하지 않는다.
	var files []ScopedFile
	if pv.Scope != nil {
		files = pv.Scope.Files
	}
	b, err := json.Marshal([]any{sn.ID, sn.Check.Stopped.At, sn.Check.Reverted, tree, files, pv.Undo, pv.Todos, requestOf(&sn), pv.Progress})
	if err != nil {
		return nil, err
	}
	pv.Revision = fmt.Sprintf("%x", sha256.Sum256(b))
	pv.Other = map[string]string{"claude": "codex", "codex": "claude"}[sn.Agent]
	switch {
	case pv.Other == "" || !s.canRecoverHandoff(sess):
		pv.HandoffWhy = "not-agent"
	case !hasCLI(pv.Other):
		pv.HandoffWhy = "no-cli"
	case isLimited(pv.Other):
		pv.HandoffWhy = "limited"
	default:
		pv.CanHandoff = true
	}
	return pv, nil
}

func lastReplyOf(sess *Session) string {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.lastReply
}

func (s *Server) stoppedPreview(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	pv, err := s.buildPreview(sess)
	if err != nil {
		http.Error(w, "변경 범위를 확인하지 못했습니다", 409)
		return
	}
	writeJSON(w, pv)
}
