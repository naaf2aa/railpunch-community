package main

// 세션에 붙이는 파일(3단계 앱·웹 이미지 → 12/5 S31 모든 파일·폴더 끌어놓기). 휴대폰은 데이터 채널로 오므로 조각으로 받는다.
//   POST /api/uploads {"name":"a.png","data":"<base64 조각>","last":false[, "group":"g-…", "rel":"src/a.go"]} → {"id":"up-…"}
//   POST /api/uploads {"id":"up-…","data":"…","last":true}                                                → {"id","path","name","size"[, "group","groupPath"]}
// 저장: ~/Railpunch/첨부/<YYYY-MM>/<id>-<이름>, 묶음(group)이면 ~/Railpunch/첨부/<YYYY-MM>/<group>/<rel>.
// 에이전트가 읽을 수 있는 곳이어야 해서 ~/.hatch가 아니다(보관·위키처럼 막지 않음).
// 요청 글·터미널 입력 줄에 이 경로를 넣으면 Claude Code·Codex가 파일을 열어 본다. 30일 지난 첨부는 지운다.
//   - 종류는 가리지 않는다(텍스트·PDF·코드 등). 0600으로 저장해 실행 권한이 없다.
//   - 한 파일 15MB, 한 묶음 합계 100MB·200개. rel은 「..」·절대 경로·숨김 조각(.으로 시작)·8단 넘는 깊이를 막는다.
//   - 묶음은 보낸 쪽(actor)마다 따로 센다. 1시간 동안 새 파일이 없으면 묶음 기록을 버린다(파일은 30일 규칙대로).

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	uploadMax      = 15 << 20  // 한 파일
	uploadChunkMax = 256 << 10 // 한 조각(풀어낸 크기)
	uploadKeep     = 30 * 24 * time.Hour
	groupMaxBytes  = 100 << 20 // 한 묶음 합계
	groupMaxFiles  = 200
	relMaxDepth    = 8
	groupIdle      = time.Hour
)

// upGroup: 한 번에 끌어놓은 파일 묶음(폴더 하나 또는 여러 파일).
type upGroup struct {
	dir   string // ~/Railpunch/첨부/<YYYY-MM>/<group>
	bytes int
	files int
	at    time.Time
}

type upload struct {
	group string // groups 열쇠(actor + 묶음 id), 없으면 빈 값
	path  string
	name  string
	actor string
	size  int
	at    time.Time
	f     *os.File
}

type uploads struct {
	base   string
	mu     sync.Mutex
	root   string
	open   map[string]*upload
	groups map[string]*upGroup
	done   map[string]upDone // 끝난 업로드 id → 누가·어디(1.3.0 ③ 원격 첨부는 이 id로만, 같은 actor만). 1시간
}

// upDone: 다 받은 첨부 하나. 원격 첨부(rattach_unix.go)가 경로가 아니라 이 기록으로 고른다.
type upDone struct {
	actor, path, name string
	group, gdir       string // 묶음이면 보낸 쪽 묶음 id와 묶음 폴더
	size              int
	at                time.Time
}

const upDoneKeep = time.Hour

func newUploads(home string) *uploads {
	return &uploads{base: home, root: filepath.Join(home, "Railpunch", "첨부"), open: map[string]*upload{}, groups: map[string]*upGroup{}, done: map[string]upDone{}}
}

func (u *uploads) tree() localTree {
	base := u.base
	if base == "" {
		base = filepath.Dir(u.root)
	}
	return localTree{base: base, root: u.root}
}

var (
	groupIDRe      = regexp.MustCompile(`^[A-Za-z0-9-]{1,40}$`)
	errGroupFull   = errors.New("한 번에 올릴 수 있는 것은 200개, 합계 100MB까지입니다")
	errBadRel      = errors.New("폴더 안 경로가 올바르지 않습니다")
	errBadGroup    = errors.New("묶음 id가 올바르지 않습니다")
	errUploadExist = errors.New("같은 이름의 파일이 이미 있습니다")
)

// safeRel: 폴더 안 상대 경로를 조각마다 검사한다. 「..」·「.」·빈 조각·절대 경로·숨김 조각(.으로 시작)·깊이 초과는 거절.
// 디렉터리 조각은 safeUploadName처럼 바꾸고(이름 글자 정리), 마지막 조각은 파일 이름.
func safeRel(rel string) (dirs []string, name string, err error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if rel == "" || strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) || utf8.RuneCountInString(rel) > 300 {
		return nil, "", errBadRel
	}
	parts := strings.Split(rel, "/")
	if len(parts) > relMaxDepth+1 {
		return nil, "", errBadRel
	}
	for i, p := range parts {
		if p == "" || p == "." || p == ".." || strings.HasPrefix(p, ".") || strings.ContainsRune(p, 0) {
			return nil, "", errBadRel
		}
		clean := safeUploadName(p)
		if i == len(parts)-1 {
			name = clean
		} else {
			dirs = append(dirs, clean)
		}
	}
	return dirs, name, nil
}

// inside: p가 root 안인지(정리한 뒤).
func inside(root, p string) bool {
	root, p = filepath.Clean(root), filepath.Clean(p)
	return strings.HasPrefix(p, root+string(filepath.Separator))
}

var uploadUnsafe = regexp.MustCompile(`[^\p{L}\p{N}._-]+`)

// safeUploadName: 경로 조각·숨김 파일·너무 긴 이름을 막는다.
func safeUploadName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Trim(uploadUnsafe.ReplaceAllString(n, "_"), "._")
	if r := []rune(n); len(r) > 60 {
		n = string(r[len(r)-60:])
	}
	if n == "" {
		n = "file"
	}
	return n
}

func (u *uploads) sweep(now time.Time) {
	for id, x := range u.open { // 10분 넘게 다음 조각이 없으면 버린다
		if now.Sub(x.at) > 10*time.Minute {
			u.abort(id, x)
		}
	}
	for k, g := range u.groups {
		if now.Sub(g.at) > groupIdle {
			delete(u.groups, k)
		}
	}
	for id, d := range u.done {
		if now.Sub(d.at) > upDoneKeep {
			delete(u.done, id)
		}
	}
}

// prune: 30일 지난 첨부 지우기(하루 한 번쯤이면 충분하므로 새 첨부를 받을 때만). 비게 된 묶음 폴더도 지운다.
func (u *uploads) prune(now time.Time) {
	tree := u.tree()
	root, err := tree.dir(u.root, false)
	if err != nil {
		return
	}
	defer root.Close()
	var dirs []string
	_ = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		path := filepath.Join(u.root, filepath.FromSlash(rel))
		if d.IsDir() {
			if rel != "." {
				dirs = append(dirs, path)
			}
			return nil
		}
		if d.Type().IsRegular() {
			if fi, e := d.Info(); e == nil && now.Sub(fi.ModTime()) > uploadKeep {
				_ = tree.remove(path)
			}
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		if fi, e := tree.stat(dirs[i]); e == nil && now.Sub(fi.ModTime()) > uploadKeep {
			_ = tree.remove(dirs[i])
		}
	}
}

func (s *Server) uploadHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Name, Type, Data string
		Group, Rel           string
		Last                 bool
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, uploadChunkMax*2)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	chunk, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil || len(chunk) > uploadChunkMax {
		http.Error(w, "조각이 올바르지 않습니다", 400)
		return
	}
	u := s.uploads
	actor := actorOf(r)
	now := time.Now()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.sweep(now)

	var x *upload
	if in.ID == "" {
		if len(u.open) >= 20 {
			http.Error(w, "받는 중인 첨부가 너무 많습니다. 잠시 뒤 다시 보내 주세요", 429)
			return
		}
		x, err = u.start(actor, in.Name, in.Group, in.Rel, now)
		if err != nil {
			code := 400
			if errors.Is(err, errUploadExist) {
				code = 409
			} else if !errors.Is(err, errGroupFull) && !errors.Is(err, errBadRel) && !errors.Is(err, errBadGroup) {
				code = 500
			}
			http.Error(w, err.Error(), code)
			return
		}
		go u.prune(now)
		in.ID = "up-" + randHex(6)
		for u.open[in.ID] != nil {
			in.ID = "up-" + randHex(6)
		}
		x.actor = actor
		u.open[in.ID] = x
	} else {
		x = u.open[in.ID]
		if x == nil || x.actor != actor {
			http.Error(w, "받는 중인 첨부가 아닙니다. 처음부터 다시 보내 주세요", 404)
			return
		}
	}
	if x.size+len(chunk) > uploadMax {
		u.abort(in.ID, x)
		http.Error(w, "첨부는 15MB까지입니다", 413)
		return
	}
	g := u.groups[x.group]
	if g != nil && g.bytes+len(chunk) > groupMaxBytes {
		u.abort(in.ID, x)
		http.Error(w, errGroupFull.Error(), 400)
		return
	}
	if _, err := x.f.Write(chunk); err != nil {
		u.abort(in.ID, x)
		http.Error(w, "첨부를 저장하지 못했습니다", 500)
		return
	}
	x.size += len(chunk)
	x.at = now
	if g != nil {
		g.bytes += len(chunk)
		g.at = now
	}
	if !in.Last {
		writeJSON(w, map[string]any{"id": in.ID, "size": x.size})
		return
	}
	x.f.Close()
	delete(u.open, in.ID)
	s.audit.log(actor, "upload", x.name, x.path)
	out := map[string]any{"id": in.ID, "path": x.path, "name": x.name, "size": x.size}
	d := upDone{actor: actor, path: x.path, name: x.name, size: x.size, at: now}
	if g := u.groups[x.group]; g != nil {
		out["group"], out["groupPath"] = in.Group, g.dir
		d.group, d.gdir = in.Group, g.dir
	}
	if u.done == nil {
		u.done = map[string]upDone{}
	}
	u.done[in.ID] = d
	writeJSON(w, out)
}

// start: 새 파일 하나를 열 자리를 정한다(잠금을 잡은 채). 묶음이면 개수 한도를 먼저 센다.
func (u *uploads) start(actor, name, group, rel string, now time.Time) (*upload, error) {
	month := filepath.Join(u.root, now.Format("2006-01"))
	var p, gk string
	if group == "" {
		if rel != "" {
			return nil, errBadRel // 폴더 안 경로는 묶음과 함께만
		}
		name = safeUploadName(name)
		p = filepath.Join(month, "up-"+randHex(6)+"-"+name)
	} else {
		if !groupIDRe.MatchString(group) {
			return nil, errBadGroup
		}
		var dirs []string
		if rel == "" {
			name = safeUploadName(name)
		} else {
			var err error
			if dirs, name, err = safeRel(rel); err != nil {
				return nil, err
			}
		}
		gk = actor + "\x00" + group
		if u.groups == nil {
			u.groups = map[string]*upGroup{}
		}
		g := u.groups[gk]
		if g == nil {
			g = &upGroup{dir: filepath.Join(month, group)}
			u.groups[gk] = g
		}
		if g.files >= groupMaxFiles {
			return nil, errGroupFull
		}
		p = filepath.Join(append([]string{g.dir}, append(dirs, name)...)...)
	}
	if !inside(u.root, p) {
		return nil, errBadRel
	}
	dir, err := u.tree().parent(p, true)
	if errors.Is(err, errLocalLink) {
		return nil, err
	}
	if err != nil {
		return nil, errors.New("첨부 폴더를 만들지 못했습니다")
	}
	defer dir.Close()
	f, err := dir.OpenFile(filepath.Base(p), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return nil, errUploadExist
		}
		return nil, errors.New("첨부를 저장하지 못했습니다")
	}
	if g := u.groups[gk]; g != nil {
		g.files++
		g.at = now
	}
	return &upload{group: gk, path: p, name: name, f: f}, nil
}

// abort: 받던 파일을 버린다(잠금을 잡은 채). 묶음 합계에서도 뺀다.
func (u *uploads) abort(id string, x *upload) {
	x.f.Close()
	_ = u.tree().remove(x.path)
	delete(u.open, id)
	if g := u.groups[x.group]; g != nil {
		g.bytes -= x.size
		g.files--
	}
}
