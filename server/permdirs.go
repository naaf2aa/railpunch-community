package main

// 폴더 권한 기억(12/12 UI 개편 ③, 「이 프로젝트에서 계속 허용」, 설계 문서 ③).
//
//   - 그 Mac 서버의 프로젝트 하나에 폴더(실제 경로)만 기억한다. 명령·도구 규칙(addRules)과 모드(setMode)는 기억하지 않는다.
//   - 저장은 상태 폴더의 projdirs.json(0600)이다. Project JSON(GET /api/projects 등)에는 싣지 않는다(허브를 거친 화면에 위성 기록이 나가지 않게).
//     프로젝트 폴더의 .claude/settings*.json에는 쓰지 않는다.
//   - 받지 않는 폴더(홈·시스템·비밀이 있는 자리·프로젝트 조상·작업 폴더 안)는 서버가 가린다. 링크·`..`는 EvalSymlinks로 풀고,
//     대소문자·유니코드 정규화가 다른 이름은 경로 글자가 아니라 같은 파일인지(os.SameFile, 장치·inode)로 비교한다.
//   - 프로젝트마다 20개. 폴더가 사라지면 기록은 남기고 missing만 준다. 세션을 열 때 다시 검사해 통과한 것만 --settings JSON의
//     permissions.additionalDirectories로 넘긴다(--add-dir는 믿지 않은 폴더면 Claude가 세션마다 신뢰 화면을 띄워 멈춘다, 12/12 실기).
//   - 기억은 Claude 권한 묻기만 건너뛴다. 중대 결정 관문(PreToolUse, decide.go)은 그대로 걸린다.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

const maxProjectDirs = 20

// RememberedDir: 프로젝트에 기억한 폴더 하나. 토큰·비밀값은 넣지 않는다.
type RememberedDir struct {
	Path        string    `json:"path"`                  // 실제 경로(링크를 풀고, 끝 / 없이, 대소문자는 디스크 그대로)
	AddedAt     time.Time `json:"addedAt"`               //
	AddedFrom   string    `json:"addedFrom"`             // mac | phone
	Device      string    `json:"device,omitempty"`      // phone일 때 짝 기기 이름(화면 둘째 줄)
	FromSession string    `json:"fromSession,omitempty"` // 누른 권한 요청의 세션 번호(로그용)
}

// 받지 않는 까닭(화면 토스트 하나). 화면 문구는 too-broad·secret·system만 정해져 있고 나머지는 단추를 숨기기만 한다.
const (
	dirTooBroad = "too-broad" // 프로젝트 폴더의 조상
	dirSecret   = "secret"    // 비밀이 있는 자리(또는 그 조상)
	dirSystem   = "system"    // /, 홈, /Users, 볼륨 뿌리, 시스템 폴더, ~/Library
	dirInside   = "inside"    // 이미 작업 폴더 안(물을 일이 없음)
	dirMissing  = "missing"   // 없는 폴더·폴더가 아님
	dirInvalid  = "invalid"   // 절대 경로가 아님·제어 문자·너무 긺
)

var (
	errDirsFull    = errors.New("허용한 폴더가 20개라 더 기억할 수 없습니다")
	errDirNotFound = errors.New("기억한 폴더가 아닙니다")
)

// 비밀이 있는 자리(홈 기준). 그 안과 그 조상 모두 받지 않는다. 상태 폴더(~/.hatch, 설정으로 바뀌면 그 자리)도 더한다.
var secretHomeDirs = []string{".ssh", ".hatch", ".claude", ".codex", ".config", ".aws", ".gnupg", ".kube", ".docker", ".azure", ".password-store", ".cloudflared", ".terraform.d", "Library/Keychains"}

// 시스템 자리: 그 안 전부 받지 않는다(/tmp·/var·/etc는 /private 안으로 풀린다).
var systemDirs = []string{"/System", "/usr", "/bin", "/sbin", "/etc", "/private", "/Library", "/dev", "/cores"}

// dirRoots: 검사에 쓰는 뿌리들. 시험은 sysRoots·exactRoots·volRoot를 바꾼다(실제 /private 아래 임시 폴더를 쓰므로).
type dirRoots struct {
	home    string
	secret  []string // 그 안·그 조상
	system  []string // 그 안
	exact   []string // 그 자리만(/, 홈, /Users)
	volRoot string   // 그 바로 아래(/Volumes/<디스크>)와 그 자리
}

func (r *Registry) roots() dirRoots {
	if r.testRoots != nil {
		return *r.testRoots
	}
	d := dirRoots{home: r.home, system: append([]string{filepath.Join(r.home, "Library")}, systemDirs...), exact: []string{"/", r.home, "/Users"}, volRoot: "/Volumes"}
	for _, s := range secretHomeDirs {
		d.secret = append(d.secret, filepath.Join(r.home, s))
	}
	d.secret = append(d.secret, filepath.Dir(r.path)) // 상태 폴더
	return d
}

// underOrSame: t가 d이거나 d 안인가. t는 실제 경로(링크가 풀린 것)다. 글자가 아니라 같은 파일인지로 비교한다.
func underOrSame(t string, d os.FileInfo) bool {
	for p := t; ; {
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, d) {
			return true
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
}

func sameDir(a string, b os.FileInfo) bool {
	fi, err := os.Stat(a)
	return err == nil && os.SameFile(fi, b)
}

// resolveDir: 사람이 준(Claude가 제안한) 경로를 실제 경로로. ~는 홈으로, 링크와 ..는 차례로 풀고, 디스크의 대소문자로 맞춘다.
func resolveDir(raw, home string) (string, string) {
	if raw == "" || len(raw) > 4096 || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", dirInvalid
	}
	if raw == "~" {
		raw = home
	} else if strings.HasPrefix(raw, "~/") {
		raw = home + raw[1:] // Join은 링크 앞의 ..를 글자로 줄인다. ..는 EvalSymlinks가 푼다
	}
	if !filepath.IsAbs(raw) {
		return "", dirInvalid
	}
	real, err := filepath.EvalSymlinks(raw) // 링크를 푼 뒤의 ..(Clean을 먼저 하면 링크 앞의 ..로 잘못 줄인다)
	if err != nil {
		return "", dirMissing
	}
	if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
		return "", dirMissing
	}
	return diskCase(real), ""
}

// diskCase: 대소문자를 가리지 않는 디스크(APFS 기본)에서 받은 글자 대신 디스크에 적힌 이름으로. 못 찾으면 받은 이름 그대로.
func diskCase(p string) string {
	parts := strings.Split(strings.TrimPrefix(filepath.Clean(p), "/"), "/")
	cur := "/"
	for _, c := range parts {
		if c == "" {
			continue
		}
		name := c
		if want, err := os.Stat(filepath.Join(cur, c)); err == nil {
			if ents, err := os.ReadDir(cur); err == nil {
				found := false
				for _, e := range ents { // 같은 글자가 있으면 그대로
					if e.Name() == c {
						found = true
						break
					}
				}
				for i := 0; !found && i < len(ents) && i < 5000; i++ { // 대소문자·정규화만 다른 이름
					if sameDir(filepath.Join(cur, ents[i].Name()), want) {
						name, found = ents[i].Name(), true
					}
				}
			}
		}
		cur = filepath.Join(cur, name)
	}
	return cur
}

// checkDir: 이 프로젝트에 기억해도 되는 폴더인가. 실제 경로와 받지 않는 까닭(받으면 "")을 돌려준다.
func (r *Registry) checkRemember(projectDir, raw string) (string, string) {
	rt := r.roots()
	real, why := resolveDir(raw, rt.home)
	if why != "" {
		return "", why
	}
	for _, e := range rt.exact {
		if fi, err := os.Stat(e); err == nil && sameDir(real, fi) {
			return real, dirSystem
		}
	}
	if vfi, err := os.Stat(rt.volRoot); err == nil && (sameDir(real, vfi) || sameDir(filepath.Dir(real), vfi)) {
		return real, dirSystem
	}
	rfi, err := os.Stat(real)
	if err != nil {
		return "", dirMissing
	}
	for _, s := range rt.secret {
		sfi, err := os.Stat(s)
		if err != nil {
			continue
		}
		// 그 안: Stat이 링크 대상을 보므로 실제 경로로 거슬러 오르면 된다. 그 조상: 글자 경로와 링크를 푼 경로 둘 다
		// (~/.ssh → ~/dotfiles/ssh 같은 링크면 ~/dotfiles도 조상이다)
		if underOrSame(real, sfi) || underOrSameAny(s, rfi) {
			return real, dirSecret
		}
	}
	for _, s := range rt.system {
		if sfi, err := os.Stat(s); err == nil && underOrSame(real, sfi) {
			return real, dirSystem
		}
	}
	if pfi, err := os.Stat(projectDir); err == nil && underOrSame(real, pfi) {
		return real, dirInside
	}
	if projectDir != "" && underOrSameAny(projectDir, rfi) { // 프로젝트 폴더가 링크면 그 대상의 조상도
		return real, dirTooBroad
	}
	return real, ""
}

// underOrSameAny: 글자 경로 p와 링크를 푼 p 중 하나라도 d이거나 d 안인가(p의 조상 검사용).
func underOrSameAny(p string, d os.FileInfo) bool {
	if underOrSame(p, d) {
		return true
	}
	real, err := filepath.EvalSymlinks(p)
	return err == nil && real != p && underOrSame(real, d)
}

// projectDirOf: 기억 검사에 쓸 프로젝트 폴더(지운 프로젝트는 없음).
func (r *Registry) projectDirOf(id string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return "", errProjNotFound
	}
	return p.Dir, nil
}

// RememberDirs: 폴더들을 모두 검사하고, 하나라도 받지 않으면(why) 아무것도 기억하지 않는다. 이미 같은 폴더(같은 파일)가 있으면
// 새로 더하지 않는다(한도에 세지 않음). 새로 더할 것까지 20개를 넘으면 errDirsFull로 하나도 더하지 않는다.
func (r *Registry) RememberDirs(id string, raws []string, d RememberedDir) (added []RememberedDir, why string, err error) {
	added, _, why, err = r.rememberDirsReal(id, raws, d)
	return added, why, err
}

// rememberDirsReal: RememberDirs와 같고, 검사를 지난 실제 경로 전부(이미 기억된 것 포함)를 받은 차례대로 함께 돌려준다.
// 권한 답은 이 실제 경로를 훅 updatedPermissions에 넘긴다. Claude가 보낸 글자 경로(링크)를 넘기면 그 링크가 나중에
// 비밀 자리로 바뀌어도 지금 세션이 끝날 때까지 그 자리가 열린다(P2 감사 검토).
func (r *Registry) rememberDirsReal(id string, raws []string, d RememberedDir) (added []RememberedDir, reals []string, why string, err error) {
	pdir, err := r.projectDirOf(id)
	if err != nil {
		return nil, nil, "", err
	}
	for _, raw := range raws {
		real, why := r.checkRemember(pdir, raw)
		if why != "" {
			return nil, nil, why, nil
		}
		reals = append(reals, real)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return nil, nil, "", errProjNotFound
	}
	have := append([]RememberedDir(nil), r.dirs[id]...)
	now := time.Now().UTC().Truncate(time.Second)
next:
	for _, real := range reals {
		rfi, err := os.Stat(real)
		if err != nil {
			return nil, nil, dirMissing, nil
		}
		for _, e := range have {
			if e.Path == real || sameDir(e.Path, rfi) {
				continue next
			}
		}
		n := d
		n.Path, n.AddedAt = real, now
		have = append(have, n)
		added = append(added, n)
	}
	if len(added) == 0 {
		return nil, reals, "", nil
	}
	if len(have) > maxProjectDirs {
		return nil, nil, "", errDirsFull
	}
	old := r.dirs[id]
	r.dirs[id] = have
	if err := r.saveDirs(); err != nil {
		r.dirs[id] = old
		return nil, nil, "", err
	}
	return added, reals, "", nil
}

// ForgetDir: 기록에서 뺀다(글자가 같은 기록만, 목록에서 받은 그대로 보낸다).
func (r *Registry) ForgetDir(id, path string) (RememberedDir, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return RememberedDir{}, errProjNotFound
	}
	for i, e := range r.dirs[id] {
		if e.Path == path {
			old := r.dirs[id]
			r.dirs[id] = append(append([]RememberedDir(nil), old[:i]...), old[i+1:]...)
			if len(r.dirs[id]) == 0 {
				delete(r.dirs, id)
			}
			if err := r.saveDirs(); err != nil {
				r.dirs[id] = old
				return RememberedDir{}, err
			}
			return e, nil
		}
	}
	return RememberedDir{}, errDirNotFound
}

func (r *Registry) dirsPath() string { return filepath.Join(filepath.Dir(r.path), "projdirs.json") }

// loadDirs: projdirs.json(프로젝트 id → 기록). 없으면 빈 것.
func (r *Registry) loadDirs() error {
	r.dirs = map[string][]RememberedDir{}
	b, err := os.ReadFile(r.dirsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &r.dirs); err != nil {
		// 부가 기능 파일이라 깨져도 서버는 켠다: 빈 기록으로 시작하고 깨진 파일은 옆으로 옮긴다(개발총괄 P3, 감사 권고)
		broken := r.dirsPath() + ".broken-" + time.Now().Format("20060102-150405")
		if rerr := os.Rename(r.dirsPath(), broken); rerr != nil {
			log.Printf("허용한 폴더 기록 파일이 깨져 빈 기록으로 켭니다. 옮기지 못함: %v (%v)", rerr, err)
		} else {
			log.Printf("허용한 폴더 기록 파일이 깨져 빈 기록으로 켭니다. 깨진 파일은 %s (%v)", filepath.Base(broken), err)
		}
		r.dirs = map[string][]RememberedDir{}
		return nil
	}
	if r.dirs == nil {
		r.dirs = map[string][]RememberedDir{}
	}
	return nil
}

// saveDirs: r.mu를 잡은 채 부른다. 0600 임시 파일 뒤 rename.
func (r *Registry) saveDirs() error {
	b, _ := json.MarshalIndent(r.dirs, "", "  ")
	tmp := r.dirsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.dirsPath())
}

// forgetAllDirsLocked: 프로젝트를 목록에서 뺄 때(r.mu를 잡은 채). 저장이 실패해도 지운 프로젝트라 세션을 열지 않는다(로그만).
func (r *Registry) forgetAllDirsLocked(id string) {
	if _, ok := r.dirs[id]; !ok {
		return
	}
	delete(r.dirs, id)
	if err := r.saveDirs(); err != nil {
		log.Printf("지운 프로젝트 %s의 허용한 폴더 기록을 저장하지 못했습니다: %v", id, err)
	}
}

// DirView: 목록에 보일 기록 하나. missing은 디스크에 없음, blocked는 다시 검사해 받지 않게 된 까닭(그 뒤 링크로 바뀐 경우 등).
type DirView struct {
	RememberedDir
	Missing bool   `json:"missing,omitempty"`
	Blocked string `json:"blocked,omitempty"`
}

// DirViews: 기록마다 지금 상태를 다시 본다. 세션을 열 때는 Missing·Blocked가 없는 것만 넘긴다.
func (r *Registry) DirViews(id string) ([]DirView, error) {
	r.mu.Lock()
	p := r.find(id)
	if p == nil {
		r.mu.Unlock()
		return nil, errProjNotFound
	}
	pdir, list := p.Dir, append([]RememberedDir(nil), r.dirs[id]...)
	r.mu.Unlock()
	out := make([]DirView, 0, len(list))
	for _, e := range list {
		v := DirView{RememberedDir: e}
		real, why := r.checkRemember(pdir, e.Path)
		switch {
		case why == dirMissing || why == dirInvalid:
			v.Missing = true
		case why != "":
			v.Blocked = why
		case real != e.Path: // 기록한 자리가 링크로 바뀌어 다른 곳을 가리킨다: 넘기지 않는다
			v.Blocked = "moved"
		}
		out = append(out, v)
	}
	return out, nil
}

// actorFrom: 기록의 addedFrom·device. 허브를 거친 휴대폰(via)·짝 기기는 phone, 이 Mac 화면은 mac.
func (s *Server) actorFrom(r *http.Request) (from, device string) {
	if v, ok := r.Context().Value(viaCtxKey{}).(*viaTag); ok && v != nil {
		return "phone", v.Name
	}
	a := actorOf(r)
	if dev, ok := strings.CutPrefix(a, "device:"); ok {
		if s.rtc != nil {
			s.rtc.mu.Lock()
			device = clip(deviceLabel(s.rtc.device(dev)), 60)
			s.rtc.mu.Unlock()
		}
		return "phone", device
	}
	if a == "mac" {
		return "mac", ""
	}
	return "other", ""
}

// GET /api/projects/{id}/dirs: 기억한 폴더 목록.
func (s *Server) listProjectDirs(w http.ResponseWriter, r *http.Request) {
	views, err := s.projects.DirViews(r.PathValue("id"))
	if err != nil {
		writeCode(w, 404, "not-found", err.Error(), nil)
		return
	}
	writeJSON(w, map[string]any{"dirs": views, "limit": maxProjectDirs})
}

// DELETE /api/projects/{id}/dirs?path=…: 기록에서 뺀다. 권한을 줄이는 쪽이라 휴대폰 본인 확인을 받지 않는다.
// 이미 열린 세션은 Claude가 그 세션 동안 가진 권한을 거둘 수 없어 그대로 둔다(화면이 토스트로 알림).
func (s *Server) deleteProjectDir(w http.ResponseWriter, r *http.Request) {
	id, path := r.PathValue("id"), r.URL.Query().Get("path")
	e, err := s.projects.ForgetDir(id, path)
	switch {
	case errors.Is(err, errProjNotFound):
		writeCode(w, 404, "not-found", err.Error(), nil)
		return
	case errors.Is(err, errDirNotFound):
		writeCode(w, 404, "dir-not-found", err.Error(), nil)
		return
	case err != nil:
		log.Printf("허용한 폴더 저장 실패: 프로젝트 %s: %v", id, err)
		writeCode(w, 500, "save", "허용한 폴더를 저장하지 못했습니다", nil)
		return
	}
	from, _ := s.actorFrom(r)
	log.Printf("허용한 폴더 지움: 프로젝트 %s, %s, %s에서", id, e.Path, from)
	s.audit.log(actorWithVia(r), "project-dir-forget", id, e.Path)
	views, _ := s.projects.DirViews(id)
	writeJSON(w, map[string]any{"ok": true, "dirs": views})
}

// rememberDirFor: 권한 답 remember-dir이 부른다(hooks.go). 받지 않으면 400 dir-<까닭>(reason), 한도면 400 dirs-full을 쓰고 false.
// 되면 검사를 지난 실제 경로들을 돌려준다(훅에 넘길 값).
func (s *Server) rememberDirFor(w http.ResponseWriter, r *http.Request, project, sessID string, dirs []string) ([]string, bool) {
	if len(dirs) == 0 {
		writeCode(w, 400, "not-dirs", "폴더 추가 제안이 아닙니다", nil)
		return nil, false
	}
	from, device := s.actorFrom(r)
	added, reals, why, err := s.projects.rememberDirsReal(project, dirs, RememberedDir{AddedFrom: from, Device: device, FromSession: sessID})
	switch {
	case errors.Is(err, errProjNotFound):
		writeCode(w, 404, "not-found", err.Error(), nil)
		return nil, false
	case errors.Is(err, errDirsFull):
		writeCode(w, 400, "dirs-full", err.Error(), map[string]any{"limit": maxProjectDirs})
		return nil, false
	case err != nil:
		log.Printf("허용한 폴더 저장 실패: 프로젝트 %s: %v", project, err)
		writeCode(w, 500, "save", "허용한 폴더를 저장하지 못했습니다", nil)
		return nil, false
	case why != "":
		writeCode(w, 400, "dir-"+why, fmt.Sprintf("이 폴더는 기억할 수 없습니다(%s)", why), map[string]any{"reason": why})
		return nil, false
	}
	for _, e := range added {
		log.Printf("허용한 폴더 더함: 프로젝트 %s, %s, %s에서, 세션 %s", project, e.Path, from, sessID)
		s.audit.log(actorWithVia(r), "project-dir-remember", project, e.Path+" "+sessID)
	}
	return reals, true
}

// projectDirPaths: 이 프로젝트의 새로 열거나 다시 여는 Claude 세션에 넘길 폴더들. 목록을 줄 때처럼 다시 검사해
// 없는 폴더(missing)·받지 않게 된 폴더(blocked)는 넘기지 않는다.
func (s *Server) projectDirPaths(project string) []string {
	if s.projects == nil {
		return nil
	}
	views, err := s.projects.DirViews(project)
	if err != nil {
		return nil
	}
	var out []string
	for _, v := range views {
		if v.Missing || v.Blocked != "" {
			log.Printf("허용한 폴더 넘기지 않음: 프로젝트 %s, %s (missing=%v blocked=%s)", project, v.Path, v.Missing, v.Blocked)
			continue
		}
		out = append(out, v.Path)
	}
	return out
}

// withProjectDirs: Claude 실행 인자의 --settings JSON에 permissions.additionalDirectories로 기억한 폴더를 넣는다.
// --add-dir로 넘기면 Claude Code가 믿지 않은 폴더마다 세션을 열 때 「Adding a new directory… 믿나요?」 화면을 띄우고
// 멈춘다(답은 그 세션 동안만, 12/12 실기). 설정의 additionalDirectories는 이 화면 없이 작업 공간에 든다.
// 같은 --settings라 중대 결정 관문(PreToolUse 훅)은 그대로 걸린다. 넣을 폴더가 없거나 --settings가 없으면 그대로 돌려준다.
func (s *Server) withProjectDirs(project string, args []string) []string {
	return withSettingsDirs(args, s.projectDirPaths(project))
}

func withSettingsDirs(args, dirs []string) []string {
	if len(dirs) == 0 {
		return args
	}
	i := slices.Index(args, "--settings")
	if i < 0 || i+1 >= len(args) {
		return args
	}
	var m map[string]any
	if json.Unmarshal([]byte(args[i+1]), &m) != nil || m == nil {
		return args
	}
	perm, _ := m["permissions"].(map[string]any)
	if perm == nil {
		perm = map[string]any{}
	}
	perm["additionalDirectories"] = dirs
	m["permissions"] = perm
	b, err := json.Marshal(m)
	if err != nil {
		return args
	}
	out := append([]string(nil), args...)
	out[i+1] = string(b)
	return out
}

// settingsDirCount: 실행 인자의 --settings에 든 additionalDirectories 수(세션 정보 rememberedDirs, (i) 패널 한 줄).
// 이 칸은 서버만 넣는다(claudeSettings는 넣지 않음).
func settingsDirCount(args []string) int {
	i := slices.Index(args, "--settings")
	if i < 0 || i+1 >= len(args) {
		return 0
	}
	var m struct {
		Permissions struct {
			Dirs []string `json:"additionalDirectories"`
		} `json:"permissions"`
	}
	if json.Unmarshal([]byte(args[i+1]), &m) != nil {
		return 0
	}
	return len(m.Permissions.Dirs)
}

// permDirs: 권한 요청 제안 속 폴더마다 기억해도 되는지. 보통 Claude 세션만 받는다(Codex는 제안을 지우고, 원격·셸은 훅이 없고,
// 이지 비서(kind assistant)는 프로젝트 세션이 아니다).
func (s *Server) permDirs(sess *Session, suggestions []json.RawMessage) []PermDir {
	var out []PermDir
	pdir, perr := "", error(nil)
	if s.projects != nil {
		pdir, perr = s.projects.projectDirOf(sess.Project)
	}
	for _, sg := range suggestions {
		for _, d := range suggestionDirs(sg) {
			pd := PermDir{Path: cleanShown(d)}
			switch {
			case sess.Agent != "claude" || sess.Kind == easyKind: // 이지 비서는 기본 프로젝트에 기록되어 그 프로젝트 세션으로 번지므로 받지 않는다(P2 감사)
				pd.Reason = "agent"
			case s.projects == nil || perr != nil:
				pd.Reason = dirMissing
			default:
				_, pd.Reason = s.projects.checkRemember(pdir, d)
			}
			pd.Rememberable = pd.Reason == ""
			out = append(out, pd)
		}
	}
	return out
}

// fillSuggest: 권한 wait의 제안(suggest)과 폴더(dirs)를 채운다. suggest[i].rememberable은 그 제안의 폴더가 모두 기억 가능할 때만 true,
// dirs는 폴더마다 이유(화면 문구용). 화면은 단추를 suggest[i].rememberable 하나로 정하고, 답은 remember-dir + index(제안 번호).
func (s *Server) fillSuggest(sess *Session, wt *Wait, suggestions []json.RawMessage) {
	for _, sg := range suggestions {
		o, pds := describeSuggestion(sg), s.permDirs(sess, []json.RawMessage{sg})
		o.Rememberable = len(pds) > 0
		for _, pd := range pds {
			o.Rememberable = o.Rememberable && pd.Rememberable
		}
		wt.Suggest, wt.Dirs = append(wt.Suggest, o), append(wt.Dirs, pds...)
	}
}

// afterRememberDir: 권한 답 remember-dir이 기억한 뒤, 세션 잠금을 다시 잡기 전. 시험이 다른 답을 끼워 넣는 자리(운영은 빈 함수).
var afterRememberDir = func() {}
