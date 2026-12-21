//go:build !windows

package main

// 1.3.0 ③ 원격 첨부 — 서버 쪽. 설계 문서(⑥ 감사 반영).
//
//	POST /api/sessions/{id}/remote-attach {"uploads":["up-…"], "groups":["g-…"]} → {"paths":["/tmp/railpunch.Ab…/9f…e1.png", …]}
//
//   - 원격 SSH 세션(agent "ssh")에만. 받는 actor는 Mac 화면("mac")과 짝 기기("device:*")뿐(hook·mcp·unknown 거부).
//   - Mac 파일은 경로가 아니라 끝난 업로드 id로 고르고, 같은 actor가 올린 것만(uploads.done, 1시간).
//     열 때: 첨부 루트 아래 일반 파일을 열고 파일 정보와 크기를 확인한다.
//   - tar(PAX)를 표준 입력으로만 보낸다. 낱개 파일 이름은 서버가 정한 16hex + 확장자, 묶음은 16hex 폴더 아래 상대 경로 유지
//     (조각마다 다시 검사, 맞지 않으면 거부, 앞 '-'는 '_'). 항목은 보통 파일 0600·폴더 0700만, uid·gid 0.
//   - 보관 프로세스에 'u'·'d'로 흘리고 'U' 받음 확인을 보며 확인받지 않은 조각을 4개까지만(보관 읽기 루프가 막히지 않게).
//   - 30초 동안 진척이 없거나 전체 10분이 지나면 그만('u' abort).
//   - audit: 세션·파일 수·바이트·원격 폴더만(이름·내용 없음).

import (
	"archive/tar"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	rattachChunk  = 256 << 10
	rattachWindow = 4
	rattachReqMax = 64 << 10
)

var (
	rattachIdle  = 30 * time.Second // 진척(받음 확인·끝 답) 없이 이만큼이면 그만
	rattachTotal = 10 * time.Minute // 전체 상한
)

var (
	rattachDirRe = regexp.MustCompile(`^/tmp/railpunch\.[A-Za-z0-9]{10}$`)
	rattachExtRe = regexp.MustCompile(`^[a-z0-9]{1,8}$`)

	errAttachNotFound = errors.New("attach-not-found")
	errAttachBadPath  = errors.New("attach-bad-path")
	errAttachTooBig   = errors.New("attach-too-big")
)

// rattachLink: 보관 프로세스로 조각 보내기(*heldTerm, 시험은 가짜).
type rattachLink interface {
	send(kind byte, p []byte) error
}

// rattachWait: 전송 id → 'U' 받는 곳. heldTerm.Read 안에서 넣으므로 기다리지 않는다(넘치면 버림 — 창 4 + 끝 답이라 넘치지 않음).
var rattachWait sync.Map

// rattachBusy: 세션 id → 진행 중(세션마다 한 번에 하나).
var rattachBusy sync.Map

func init() {
	heldAttachHook = func(_ *heldTerm, b []byte) { rattachDeliver(b) }
	remoteRouteFns = append(remoteRouteFns, func(s *Server) []route {
		return []route{{Pattern: "POST /api/sessions/{id}/remote-attach", H: s.remoteAttach}}
	})
}

func rattachDeliver(b []byte) {
	var r rattachReply
	if json.Unmarshal(b, &r) != nil || len(r.T) != rattachIDLen {
		return
	}
	if v, ok := rattachWait.Load(r.T); ok {
		select {
		case v.(chan rattachReply) <- r:
		default:
		}
	}
}

func rattachErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSONStatus(w, status, map[string]string{"error": msg, "code": code})
}

// rattachItem: tar에 넣을 것 하나.
type rattachItem struct {
	src  string // Mac 경로(upDone.path)
	name string // tar 안 경로(슬래시)
	size int64
}

// rattachPlan: 고른 업로드로 tar 항목·폴더·돌려줄 원격 상대 경로를 정한다(u.mu 안에서).
type rattachPlan struct {
	items []rattachItem
	dirs  []string // tar 폴더 항목(앞에서부터)
	rel   []string // 돌려줄 경로(원격 폴더 기준)
	bytes int64
}

func rattachRand() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// rattachComp: 묶음 안 경로 조각 하나. 업로드 때와 같은 함수로 다시 검사하고(고쳐 쓰지 않음), 앞 '-'는 '_'.
// '-'→'_'로 바꾼 이름은 다른 조각과 겹치지 않는다: 업로드 때 safeUploadName이 앞 '_'를 잘라 내고, 여기서도
// safeUploadName(c)==c가 아니면(= '_'로 시작하면) 거부하므로 원래 '_'로 시작하는 조각이 없다(감사 검토 nit, TestRemoteAttachDashNoCollision).
func rattachComp(c string) (string, bool) {
	if c == "" || c == "." || c == ".." || strings.HasPrefix(c, ".") || safeUploadName(c) != c {
		return "", false
	}
	if strings.HasPrefix(c, "-") {
		c = "_" + c[1:]
	}
	return c, true
}

func rattachExt(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if rattachExtRe.MatchString(ext) {
		return "." + ext
	}
	return ""
}

func (u *uploads) rattachPick(actor string, ids, groups []string, now time.Time) (*rattachPlan, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.sweep(now)
	p := &rattachPlan{}
	seen := map[string]bool{}
	add := func(d upDone, name string) error {
		if seen[d.path] {
			return nil
		}
		seen[d.path] = true
		p.items = append(p.items, rattachItem{src: d.path, name: name, size: int64(d.size)})
		p.bytes += int64(d.size)
		if len(p.items) > groupMaxFiles || p.bytes > groupMaxBytes || d.size > uploadMax {
			return errAttachTooBig
		}
		return nil
	}
	for _, id := range ids {
		d, ok := u.done[id]
		if !ok || d.actor != actor || d.group != "" {
			return nil, errAttachNotFound
		}
		name := rattachRand() + rattachExt(d.name)
		if err := add(d, name); err != nil {
			return nil, err
		}
		p.rel = append(p.rel, name)
	}
	for _, gid := range groups {
		top := rattachRand()
		var found []upDone
		for _, d := range u.done {
			if d.group == gid && d.actor == actor && d.gdir != "" {
				found = append(found, d)
			}
		}
		if len(found) == 0 {
			return nil, errAttachNotFound
		}
		dirSeen, firstSeen := map[string]bool{}, map[string]bool{}
		for _, d := range found {
			rel, err := filepath.Rel(d.gdir, d.path)
			if err != nil {
				return nil, errAttachBadPath
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) == 0 || len(parts) > relMaxDepth+1 {
				return nil, errAttachBadPath
			}
			for i, c := range parts {
				cc, ok := rattachComp(c)
				if !ok {
					return nil, errAttachBadPath
				}
				parts[i] = cc
			}
			for i := 1; i < len(parts); i++ {
				dir := path.Join(append([]string{top}, parts[:i]...)...)
				if !dirSeen[dir] {
					dirSeen[dir] = true
					p.dirs = append(p.dirs, dir)
				}
			}
			if err := add(d, path.Join(append([]string{top}, parts...)...)); err != nil {
				return nil, err
			}
			if f := path.Join(top, parts[0]); !firstSeen[f] {
				firstSeen[f] = true
				p.rel = append(p.rel, f)
			}
		}
		p.dirs = append([]string{top}, p.dirs...)
	}
	return p, nil
}

// rattachOpen: 첨부 폴더 안 보통 파일만, 링크를 따라가지 않고 연다.
func rattachOpen(tree localTree, path string, want int64) (*os.File, error) {
	dir, err := tree.parent(path, false)
	if os.IsNotExist(err) {
		return nil, errAttachNotFound
	}
	if err != nil {
		return nil, errAttachBadPath
	}
	defer dir.Close()
	f, info, err := localRegular(dir, filepath.Base(path))
	if os.IsNotExist(err) {
		return nil, errAttachNotFound
	}
	if err != nil {
		return nil, errAttachBadPath
	}
	if info.Size() > uploadMax || info.Size() != want {
		f.Close()
		return nil, errAttachBadPath
	}
	return f, nil
}

// rattachTar: 미리 연 파일로 tar를 w에 쓴다.
func rattachTar(w io.Writer, p *rattachPlan, files []*os.File, now time.Time) error {
	tw := tar.NewWriter(w)
	mt := now.Truncate(time.Second)
	for _, d := range p.dirs {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: d + "/", Mode: 0o700, ModTime: mt, Format: tar.FormatPAX}); err != nil {
			return err
		}
	}
	for i, it := range p.items {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: it.name, Mode: 0o600, Size: it.size, ModTime: mt, Format: tar.FormatPAX}); err != nil {
			return err
		}
		if _, err := io.CopyN(tw, files[i], it.size); err != nil {
			return err
		}
	}
	return tw.Close()
}

// rattachSend: tar 스트림을 보관에 흘리고 원격 폴더를 받는다.
func rattachSend(l rattachLink, tid string, src io.Reader, size int64) (string, string, error) {
	ch := make(chan rattachReply, 16)
	rattachWait.Store(tid, ch)
	defer rattachWait.Delete(tid)
	ctl := func(c rattachCtl) error { b, _ := json.Marshal(c); return l.send('u', b) }
	abort := func() { _ = ctl(rattachCtl{T: tid, Abort: true}) }
	if err := ctl(rattachCtl{T: tid, Size: size}); err != nil {
		return "", "remote-offline", err
	}
	total := time.NewTimer(rattachTotal)
	defer total.Stop()
	idle := time.NewTimer(rattachIdle)
	defer idle.Stop()
	buf := make([]byte, rattachChunk)
	sent, acked, eof := 0, 0, false
	for {
		for !eof && sent-acked < rattachWindow {
			n, err := io.ReadFull(src, buf)
			if n > 0 {
				if e := l.send('d', append([]byte(tid), buf[:n]...)); e != nil {
					return "", "remote-offline", e
				}
				sent++
			}
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				eof = true
				if e := ctl(rattachCtl{T: tid, End: true}); e != nil {
					return "", "remote-offline", e
				}
			} else if err != nil {
				abort()
				return "", "remote-attach-failed", err
			}
		}
		select {
		case r := <-ch:
			if r.Done {
				switch {
				case r.OK && rattachDirRe.MatchString(r.Dir):
					return r.Dir, "", nil
				case r.Err == "busy":
					return "", "remote-attach-busy", errors.New(r.Err)
				case r.Err == "not-connected" || r.Err == "ended":
					return "", "remote-offline", errors.New(r.Err)
				}
				return "", "remote-attach-failed", fmt.Errorf("원격: %s", clip(r.Err, 32))
			}
			if r.Ack > acked && r.Ack <= sent {
				acked = r.Ack
				if !idle.Stop() {
					select {
					case <-idle.C:
					default:
					}
				}
				idle.Reset(rattachIdle)
			}
		case <-idle.C:
			abort()
			return "", "remote-attach-timeout", errors.New("진척 없음")
		case <-total.C:
			abort()
			return "", "remote-attach-timeout", errors.New("전체 시간 넘음")
		}
	}
}

var rattachStatus = map[string]int{
	"not-remote": 400, "remote-offline": 409, "attach-too-big": 413, "attach-not-found": 404, "attach-bad-path": 400,
	"remote-attach-busy": 429, "remote-attach-failed": 502, "remote-attach-timeout": 504, "attach-forbidden": 403,
}

var rattachMsg = map[string]string{
	"remote-attach-failed": "원격에 올리지 못했습니다(원격 셸 시작 파일이 글을 찍거나 tar·mktemp가 없으면 실패할 수 있습니다)",
}

func rattachFail(w http.ResponseWriter, code string) {
	msg := rattachMsg[code]
	if msg == "" {
		msg = code
	}
	rattachErr(w, rattachStatus[code], code, msg)
}

func (s *Server) remoteAttach(w http.ResponseWriter, r *http.Request) {
	actor := actorOf(r)
	if actor != "mac" && !strings.HasPrefix(actor, "device:") {
		rattachFail(w, "attach-forbidden") // hook·mcp·unknown: 원격 세션에 hook이 없으니 거부로 고정
		return
	}
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		rattachErr(w, 404, "not-found", "세션이 없습니다")
		return
	}
	exited := sess.snapshot().Exited
	sess.mu.Lock()
	agent, term := sess.Agent, sess.term
	sess.mu.Unlock()
	if agent != sshAgentKind {
		rattachFail(w, "not-remote")
		return
	}
	ht, ok := term.(*heldTerm)
	if !ok || exited {
		rattachFail(w, "remote-offline")
		return
	}
	var in struct {
		Uploads []string `json:"uploads"`
		Groups  []string `json:"groups"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, rattachReqMax)).Decode(&in) != nil || len(in.Uploads)+len(in.Groups) == 0 || len(in.Uploads)+len(in.Groups) > groupMaxFiles {
		rattachFail(w, "attach-bad-path")
		return
	}
	if _, busy := rattachBusy.LoadOrStore(sess.ID, true); busy {
		rattachFail(w, "remote-attach-busy")
		return
	}
	defer rattachBusy.Delete(sess.ID)
	now := time.Now()
	plan, err := s.uploads.rattachPick(actor, in.Uploads, in.Groups, now)
	if err != nil {
		rattachFail(w, err.Error())
		return
	}
	files := make([]*os.File, 0, len(plan.items))
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	for _, it := range plan.items {
		f, err := rattachOpen(s.uploads.tree(), it.src, it.size)
		if err != nil {
			rattachFail(w, err.Error())
			return
		}
		files = append(files, f)
	}
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(rattachTar(pw, plan, files, now)) }()
	defer pr.CloseWithError(errors.New("그만"))
	dir, code, err := rattachSend(ht, rattachRand(), pr, plan.bytes)
	if err != nil {
		s.audit.log(actor, "remote-attach-fail", sess.ID, fmt.Sprintf("n=%d bytes=%d code=%s", len(plan.items), plan.bytes, code))
		rattachFail(w, code)
		return
	}
	paths := make([]string, len(plan.rel))
	for i, rel := range plan.rel {
		paths[i] = dir + "/" + rel
	}
	s.audit.log(actor, "remote-attach", sess.ID, fmt.Sprintf("n=%d bytes=%d dir=%s", len(plan.items), plan.bytes, dir))
	writeJSON(w, map[string]any{"paths": paths})
}
