package main

// 산출물 파일 열기·확인·빼기(12/7 S50, 웹 W80).
//   POST /api/sessions/{id}/outputs/open   {path, how:"open"|"reveal"|"look"} → 200 {ok} / 403 {error} / 404 {error}
//     look: Mac Quick Look(qlmanage -p, 1.4.1 DESIGN-tone2). 실행하지 않는 미리 보기라 실행될 수 있는 파일도 되지만 폴더는 안 된다.
//   GET  /api/sessions/{id}/outputs/file?path= → 휴대폰 미리 보기(outputs_file.go)
//   POST /api/sessions/{id}/outputs/check  {}                          → 200 {missing:[path], blocked:[path]}
//   POST /api/sessions/{id}/outputs/remove {kind, path}|{kind, url}     → 200 {ok}
//   - id는 살아 있는 세션이거나 보관함 항목. 세션 hook 토큰은 s.auth를 못 지나간다(주 토큰·짝 맺은 기기만).
//     세 API 모두 이 Mac(주 토큰)과 짝 맺은 기기(휴대폰에서 「Mac에서 열기」, 결과는 Mac 화면에만). 그 밖의 행위자는 403.
//   - open 허용: path가 그 세션 Outputs(kind file)에 똑같이 있고, 세션 폴더 기준으로 EvalSymlinks한 실제 파일이 있고,
//     세션 폴더 밖(링크로 나감)이 아니며, 민감 폴더(~/.hatch·~/.ssh·~/.gnupg·~/.aws·~/Library/Keychains·~/.claude·
//     ~/.codex·~/.config/gh·Railpunch 상태 폴더)가 아님. 실행될 수 있는 것(디렉터리·.app·.command·.tool·.sh·.zsh·.bash·
//     .py·.workflow·.terminal·.pkg·.dmg·.scpt·.applescript·실행 권한 비트)은 open 403, reveal(`open -R`, 실행 없음)만.
//     인자는 exec.Command로 직접(셸 안 거침), 「--」 다음에 경로.
//   - 감사 기록은 세션 번호·how·확장자만(경로 전체는 남기지 않는다).
//   - check: kind file만, 50개까지, 3초 안에(늦은 stat은 결과에서 뺌), 같은 세션 10초 캐시. 주소(아티팩트·PR·배포)는
//     외부 요청을 하지 않는다.
//   - remove: 목록에서 빼기. 아티팩트면 같은 주소의 옛 Artifacts도 지워서 outputs가 비어도 되살아나지 않게. 보관 항목이면 shelf.json에도.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// 테스트가 바꿔 쓴다(실제로 Finder·앱을 띄우지 않게)
	runOpen = func(args ...string) error { return exec.Command("open", args...).Run() }
	// Quick Look 창은 닫을 때까지 qlmanage가 살아 있어 기다리지 않는다(뒤에서 거둠). 경로는 늘 절대 경로라 옵션으로 읽히지 않는다
	runLook = func(real string) error {
		c := exec.Command("qlmanage", "-p", real)
		if err := c.Start(); err != nil {
			return err
		}
		go func() { _ = c.Wait() }()
		return nil
	}

	checkCacheFor = 10 * time.Second
	checkTimeout  = 3 * time.Second
)

var execExts = map[string]bool{".app": true, ".command": true, ".tool": true, ".sh": true, ".zsh": true, ".bash": true, ".py": true,
	".workflow": true, ".terminal": true, ".pkg": true, ".dmg": true, ".scpt": true, ".applescript": true}

type outCheck struct {
	at  time.Time
	res map[string][]string
}

var (
	outCheckMu    sync.Mutex
	outCheckCache = map[string]outCheck{}
)

func jsonErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// outputsOf: 살아 있는 세션이나 보관 항목의 폴더와 산출물(복사본).
func (s *Server) outputsOf(id string) (dir string, outs []Output, ok bool) {
	if sess := s.get(id); sess != nil {
		sess.mu.Lock()
		defer sess.mu.Unlock()
		return sess.Dir, append([]Output(nil), sess.Outputs...), true
	}
	if s.shelf != nil {
		s.shelf.mu.Lock()
		defer s.shelf.mu.Unlock()
		for _, it := range s.shelf.items {
			if it.ID == id {
				return it.Dir, append([]Output(nil), it.Outputs...), true
			}
		}
	}
	return "", nil, false
}

// sensitiveDirs: 열거나 확인하지 않는 폴더(실제 경로).
func (s *Server) sensitiveDirs() []string {
	home, _ := os.UserHomeDir()
	list := []string{s.state}
	for _, p := range []string{".hatch", ".ssh", ".gnupg", ".aws", "Library/Keychains", ".claude", ".codex", ".config/gh"} {
		list = append(list, filepath.Join(home, p))
	}
	out := list[:0]
	for _, p := range list {
		if p == "" {
			continue
		}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		out = append(out, p)
	}
	return out
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

var (
	errOutBlocked = errors.New("열 수 없는 위치입니다")
	errOutMissing = errors.New("파일이 없습니다")
)

// resolveOutput: 세션 폴더 기준 상대 경로 → 실제 경로. 폴더 밖·민감 폴더면 errOutBlocked, 없으면 errOutMissing.
func (s *Server) resolveOutput(dir, rel string) (string, os.FileInfo, error) {
	if dir == "" || rel == "" || filepath.IsAbs(rel) {
		return "", nil, errOutBlocked
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", nil, errOutMissing
	}
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if !within(full, dir) {
		return "", nil, errOutBlocked
	}
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", nil, errOutMissing
	}
	if !within(real, realDir) {
		return "", nil, errOutBlocked // 링크로 세션 폴더 밖
	}
	for _, sd := range s.sensitiveDirs() {
		if real == sd || within(real, sd) {
			return "", nil, errOutBlocked
		}
	}
	st, err := os.Stat(real)
	if err != nil {
		return "", nil, errOutMissing
	}
	return real, st, nil
}

func hasFileOutput(outs []Output, rel string) bool {
	for _, o := range outs {
		if o.Kind == "file" && o.Path == rel {
			return true
		}
	}
	return false
}

// runnable: open으로 열면 실행될 수 있는 것.
func runnable(real string, st os.FileInfo) bool {
	if st.IsDir() || !st.Mode().IsRegular() || st.Mode().Perm()&0o111 != 0 {
		return true
	}
	return execExts[strings.ToLower(filepath.Ext(real))]
}

// POST /api/sessions/{id}/outputs/open {path, how}
func (s *Server) openOutput(w http.ResponseWriter, r *http.Request) {
	if a := actorOf(r); a != "mac" && !strings.HasPrefix(a, "device:") { // 휴대폰 「Mac에서 열기」 허용(12/7 기획), 모르는 행위자는 거절
		jsonErr(w, 403, "열 수 없는 요청입니다")
		return
	}
	var in struct {
		Path string `json:"path"`
		How  string `json:"how"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil || (in.How != "open" && in.How != "reveal" && in.How != "look") {
		jsonErr(w, 400, "요청 형식이 올바르지 않습니다")
		return
	}
	id := r.PathValue("id")
	dir, outs, ok := s.outputsOf(id)
	if !ok {
		jsonErr(w, 404, "없는 세션입니다")
		return
	}
	if !hasFileOutput(outs, in.Path) {
		jsonErr(w, 404, "이 세션의 산출물 파일이 아닙니다")
		return
	}
	real, st, err := s.resolveOutput(dir, in.Path)
	switch {
	case errors.Is(err, errOutMissing):
		jsonErr(w, 404, err.Error())
		return
	case err != nil:
		jsonErr(w, 403, err.Error())
		return
	}
	args := []string{"-R", "--", real}
	if in.How == "look" {
		if !st.Mode().IsRegular() {
			jsonErr(w, 403, "파일만 미리 볼 수 있습니다")
			return
		}
		if err := runLook(real); err != nil {
			jsonErr(w, 500, "열지 못했습니다")
			return
		}
		s.audit.log(actorOf(r), "output-look", id, strings.ToLower(filepath.Ext(real)))
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	if in.How == "open" {
		if runnable(real, st) {
			jsonErr(w, 403, "실행될 수 있는 파일이라 Finder에서 보기만 됩니다")
			return
		}
		args = []string{"--", real}
	}
	if err := runOpen(args...); err != nil {
		jsonErr(w, 500, "열지 못했습니다")
		return
	}
	ext := strings.ToLower(filepath.Ext(real))
	if st.IsDir() {
		ext = "(폴더)"
	}
	s.audit.log(actorOf(r), "output-"+in.How, id, ext) // 경로 전체는 남기지 않는다
	writeJSON(w, map[string]bool{"ok": true})
}

// POST /api/sessions/{id}/outputs/check {}
func (s *Server) checkOutputs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	outCheckMu.Lock()
	if c, ok := outCheckCache[id]; ok && time.Since(c.at) < checkCacheFor {
		outCheckMu.Unlock()
		writeJSON(w, c.res)
		return
	}
	outCheckMu.Unlock()
	dir, outs, ok := s.outputsOf(id)
	if !ok {
		jsonErr(w, 404, "없는 세션입니다")
		return
	}
	var paths []string
	for _, o := range outs {
		if o.Kind == "file" && len(paths) < outTotal {
			paths = append(paths, o.Path)
		}
	}
	type res struct {
		path string
		err  error
	}
	ch := make(chan res, len(paths))
	for _, p := range paths {
		go func(p string) {
			_, st, err := s.resolveOutput(dir, p)
			if err == nil && !st.Mode().IsRegular() {
				err = errOutMissing
			}
			ch <- res{p, err}
		}(p)
	}
	ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
	defer cancel()
	out := map[string][]string{"missing": {}, "blocked": {}}
	for range paths {
		select {
		case x := <-ch:
			switch {
			case errors.Is(x.err, errOutBlocked):
				out["blocked"] = append(out["blocked"], x.path)
			case x.err != nil:
				out["missing"] = append(out["missing"], x.path)
			}
		case <-ctx.Done(): // 늦은 stat(잠든 외장 디스크 등)은 빼고 돌려준다
			writeJSON(w, out)
			return
		}
	}
	outCheckMu.Lock()
	outCheckCache[id] = outCheck{time.Now(), out}
	for k, c := range outCheckCache { // 오래된 캐시 정리
		if time.Since(c.at) > time.Minute {
			delete(outCheckCache, k)
		}
	}
	outCheckMu.Unlock()
	writeJSON(w, out)
}

// removeOutput: 목록에서 빼기(아티팩트면 같은 주소의 옛 Artifacts도). 바뀐 목록들.
func removeOutput(outs []Output, arts []string, kind, path, u string) ([]Output, []string, bool) {
	changed := false
	keep := outs[:0:0]
	for _, o := range outs {
		if o.Kind == kind && ((kind == "file" && o.Path == path) || (kind != "file" && o.URL == u)) {
			changed = true
			continue
		}
		keep = append(keep, o)
	}
	if kind == "artifact" {
		ka := arts[:0:0]
		for _, a := range arts {
			if a == u || sameArtifact(a, u) {
				changed = true
				continue
			}
			ka = append(ka, a)
		}
		arts = ka
	}
	return keep, arts, changed
}

// POST /api/sessions/{id}/outputs/remove {kind, path|url}
func (s *Server) removeOutputs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
		Path string `json:"path"`
		URL  string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		jsonErr(w, 400, "요청 형식이 올바르지 않습니다")
		return
	}
	switch in.Kind {
	case "file":
		if in.Path == "" {
			jsonErr(w, 400, "path가 필요합니다")
			return
		}
	case "artifact", "pr", "deploy":
		if in.URL == "" {
			jsonErr(w, 400, "url이 필요합니다")
			return
		}
	default:
		jsonErr(w, 400, "모르는 종류입니다")
		return
	}
	id := r.PathValue("id")
	found := false
	if sess := s.get(id); sess != nil {
		found = true
		sess.mu.Lock()
		sess.Outputs, sess.Artifacts, _ = removeOutput(sess.Outputs, sess.Artifacts, in.Kind, in.Path, in.URL)
		sess.mu.Unlock()
	}
	if s.shelf != nil {
		s.shelf.mu.Lock()
		for i := range s.shelf.items {
			it := &s.shelf.items[i]
			if it.ID != id {
				continue
			}
			found = true
			var ch bool
			if it.Outputs, it.Artifacts, ch = removeOutput(it.Outputs, it.Artifacts, in.Kind, in.Path, in.URL); ch {
				s.shelf.saveLocked()
			}
		}
		s.shelf.mu.Unlock()
	}
	if !found {
		jsonErr(w, 404, "없는 세션입니다")
		return
	}
	outCheckMu.Lock()
	delete(outCheckCache, id)
	outCheckMu.Unlock()
	s.audit.log(actorOf(r), "output-remove", id, in.Kind)
	writeJSON(w, map[string]bool{"ok": true})
}
