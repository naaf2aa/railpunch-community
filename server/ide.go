package main

// 간이 IDE: 프로젝트 폴더의 파일 트리, 파일 보기·고치기, 변경 내용(git). 고른 코드를 세션에 묻는 건 화면이 /input으로 보낸다.
//
//   - 경로는 언제나 프로젝트 폴더 안이어야 한다(심볼릭 링크로 밖을 가리키는 것도 거절).
//   - .git·node_modules 같은 큰 폴더는 트리에서 뺀다.
//   - 비밀값이 들어 있을 만한 파일(.env, 키, 인증서)은 트리에 표시(secret)하고, 변경 보기에서 내용을 뺀다.
//   - 저장할 때 화면이 연 뒤 파일이 바뀌었으면(에이전트가 고침 등) 409로 알려 덮어쓰지 않는다.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var skipDirs = map[string]bool{".git": true, "node_modules": true, ".DS_Store": true, "dist": true, "build": true, ".next": true, ".venv": true, "venv": true, "__pycache__": true, ".build": true, ".wrangler": true, ".turbo": true, ".cache": true}

var secretFileRe = regexp.MustCompile(`(?i)(^\.env($|\.)|\.pem$|\.key$|\.p12$|\.pfx$|^id_(rsa|ed25519|ecdsa)|credentials|secret|\.keystore$|\.npmrc$|\.netrc$)`)

const ideMaxFile = 1 << 20

// projectPath: 프로젝트 폴더 안의 실제 경로. 밖이면 오류.
func (s *Server) projectPath(project, rel string) (root, full string, err error) {
	root, err = s.projects.Dir(project)
	if err != nil {
		return "", "", err
	}
	if s.projects.home == "" {
		root, err = filepath.EvalSymlinks(root)
	} else {
		root, err = s.projects.checkDir(root)
	}
	if err != nil {
		return "", "", err
	}
	rel = filepath.Clean("/" + strings.TrimPrefix(rel, "/"))
	full = filepath.Join(root, rel)
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", "", errors.New("파일이 없습니다")
	}
	if real != root && !strings.HasPrefix(real, root+string(os.PathSeparator)) {
		return "", "", errors.New("프로젝트 폴더 밖입니다")
	}
	if s.sensitivePath(real) {
		return "", "", errors.New("열 수 없는 폴더입니다(열쇠·설정이 든 곳)")
	}
	return root, real, nil
}

// sensitivePath: 간이 IDE로 열지 않는 곳(보안 점검 ②). 홈 같은 넓은 폴더가 프로젝트여도 열쇠·인증·설정이 든 곳은 읽고 쓰지 않는다.
func (s *Server) sensitiveRoots() []string {
	home := s.home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if h, err := filepath.EvalSymlinks(home); err == nil {
		home = h
	}
	bad := []string{".ssh", ".hatch", ".gnupg", ".aws", ".codex", ".claude.json", ".netrc", ".config/gh", "Library/Keychains", "Library/Cookies",
		".git-credentials", ".npmrc", ".docker", ".kube", ".config/gcloud", ".azure"}
	list := make([]string, 0, len(bad)+1)
	for _, b := range bad {
		list = append(list, filepath.Join(home, b))
	}
	if s.state != "" {
		st := s.state
		if r, err := filepath.EvalSymlinks(st); err == nil {
			st = r
		}
		list = append(list, st)
	}
	return list
}

func (s *Server) sensitivePath(p string) bool {
	list := s.sensitiveRoots()
	p = strings.ToLower(p) // macOS 기본 디스크는 대소문자를 가리지 않고, EvalSymlinks는 대소문자를 실제 꼴로 바꾸지 않는다(감사 검토)
	for _, b := range list {
		b = strings.ToLower(b)
		if p == b || strings.HasPrefix(p, b+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

type fsEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"` // 프로젝트 폴더 기준
	Dir    bool   `json:"dir"`
	Size   int64  `json:"size,omitempty"`
	Secret bool   `json:"secret,omitempty"`
}

// GET /api/projects/{id}/fs/tree?path=
func (s *Server) fsTree(w http.ResponseWriter, r *http.Request) {
	root, full, err := s.projectPath(r.PathValue("id"), r.URL.Query().Get("path"))
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	dir, err := s.ideTree(root).dir(full, false)
	if err != nil {
		http.Error(w, "폴더를 읽지 못했습니다", 400)
		return
	}
	defer dir.Close()
	ents, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		http.Error(w, "폴더를 읽지 못했습니다", 400)
		return
	}
	out := []fsEntry{}
	for _, e := range ents {
		if e.Type()&os.ModeSymlink != 0 || skipDirs[e.Name()] || s.sensitivePath(filepath.Join(full, e.Name())) {
			continue
		}
		p, _ := filepath.Rel(root, filepath.Join(full, e.Name()))
		fe := fsEntry{Name: e.Name(), Path: p, Dir: e.IsDir(), Secret: !e.IsDir() && secretFileRe.MatchString(e.Name())}
		if info, err := e.Info(); err == nil && !e.IsDir() {
			fe.Size = info.Size()
		}
		out = append(out, fe)
		if len(out) >= 2000 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	writeJSON(w, out)
}

// GET·PUT /api/projects/{id}/fs/file?path=
func (s *Server) fsFile(w http.ResponseWriter, r *http.Request) {
	project := r.PathValue("id")
	rel := r.URL.Query().Get("path")
	root, full, err := s.projectPath(project, rel)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if r.Method == http.MethodPut {
		s.ideSave.Lock()
		defer s.ideSave.Unlock()
	}
	dir, err := s.ideTree(root).parent(full, false)
	if err != nil {
		http.Error(w, "파일이 아닙니다", 400)
		return
	}
	defer dir.Close()
	name := filepath.Base(full)
	f, info, err := localRegular(dir, name)
	if err != nil {
		http.Error(w, "파일이 아닙니다", 400)
		return
	}
	defer f.Close()
	relOut, _ := filepath.Rel(root, full)
	switch r.Method {
	case http.MethodGet:
		if info.Size() > ideMaxFile {
			writeJSON(w, map[string]any{"path": relOut, "size": info.Size(), "mtime": info.ModTime().UnixMilli(), "tooBig": true})
			return
		}
		b, err := io.ReadAll(io.LimitReader(f, ideMaxFile+1))
		if err != nil {
			http.Error(w, "파일을 읽지 못했습니다", 500)
			return
		}
		if len(b) > ideMaxFile {
			writeJSON(w, map[string]any{"path": relOut, "size": len(b), "mtime": info.ModTime().UnixMilli(), "tooBig": true})
			return
		}
		text, ok := previewText(b)
		if !ok {
			writeJSON(w, map[string]any{"path": relOut, "size": info.Size(), "mtime": info.ModTime().UnixMilli(), "binary": true})
			return
		}
		writeJSON(w, map[string]any{"path": relOut, "size": info.Size(), "mtime": info.ModTime().UnixMilli(), "text": text})
	case http.MethodPut:
		var in struct {
			Text  string `json:"text"`
			Mtime int64  `json:"mtime"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, ideMaxFile+4096)).Decode(&in); err != nil {
			http.Error(w, "요청 형식이 올바르지 않습니다", 400)
			return
		}
		if in.Mtime != info.ModTime().UnixMilli() {
			http.Error(w, "연 뒤에 파일이 바뀌었습니다(에이전트가 고쳤을 수 있습니다). 다시 열어 확인하세요", 409)
			return
		}
		var bom [2]byte
		n, err := f.ReadAt(bom[:], 0)
		if err != nil && err != io.EOF {
			http.Error(w, "파일을 읽지 못했습니다", 500)
			return
		}
		data := encodeText(in.Text, textOrder(bom[:n]))
		if len(data) > ideMaxFile {
			http.Error(w, "저장할 파일이 너무 큽니다", 413)
			return
		}
		if err := f.Close(); err != nil {
			http.Error(w, "저장하지 못했습니다", 500)
			return
		}
		ni, err := localReplace(dir, name, data, info.Mode().Perm(), info)
		if errors.Is(err, errLocalChanged) {
			http.Error(w, "연 뒤에 파일이 바뀌었습니다(에이전트가 고쳤을 수 있습니다). 다시 열어 확인하세요", 409)
			return
		}
		if err != nil {
			http.Error(w, "저장하지 못했습니다", 500)
			return
		}
		s.audit.log(actorOf(r), "file-save", project+"/"+relOut, s.ownerName())
		writeJSON(w, map[string]any{"ok": true, "mtime": ni.ModTime().UnixMilli()})
	default:
		http.Error(w, "모르는 요청입니다", 405)
	}
}

func (s *Server) ideTree(root string) localTree {
	base := root
	if home, err := filepath.EvalSymlinks(s.projects.home); s.projects.home != "" && err == nil {
		base = home
	}
	return localTree{base: base, root: root}
}

// GET /api/projects/{id}/fs/diff: git 상태와 변경 내용(커밋 전).
func (s *Server) fsDiff(w http.ResponseWriter, r *http.Request) {
	root, _, err := s.projectPath(r.PathValue("id"), "")
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	run := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, "git", append([]string{"-C", root, "--no-pager"}, args...)...)
		c.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
		var o bytes.Buffer
		c.Stdout = &o
		err := c.Run()
		return o.String(), err
	}
	if _, err := run("rev-parse", "--is-inside-work-tree"); err != nil {
		writeJSON(w, map[string]any{"git": false})
		return
	}
	status, _ := run("status", "--porcelain=v1", "-uall")
	diff, _ := run("diff", "HEAD", "--no-color", "--no-ext-diff", "-U3")
	if diff == "" {
		diff, _ = run("diff", "--no-color", "--no-ext-diff", "-U3") // 커밋이 하나도 없는 저장소
	}
	truncated := false
	if len(diff) > 400_000 {
		diff, truncated = diff[:400_000], true
	}
	writeJSON(w, map[string]any{"git": true, "status": status, "diff": diff, "truncated": truncated})
}

func hideSecretDiffs(diff string) string {
	var out strings.Builder
	skip := false
	for _, l := range strings.SplitAfter(diff, "\n") {
		if strings.HasPrefix(l, "diff --git ") {
			f := l[strings.LastIndex(l, "/")+1:]
			skip = secretFileRe.MatchString(strings.TrimSpace(f))
			if skip {
				out.WriteString(l + "(비밀값 파일이라 내용을 숨겼습니다)\n")
			}
		}
		if !skip {
			out.WriteString(l)
		}
	}
	return out.String()
}
