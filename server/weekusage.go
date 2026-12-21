package main

// 이번 주 Railpunch가 쓴 토큰 한 줄(1.4.1.1 ⑤, 사용자 12/14 결정, 총괄 설계 검토·감사 검토·NZX2·FH4X).
// 원문에 적힌 메시지 시각으로 센다. 살아 있는 계량값의 증가분을 추정하지 않는다.
//   - 목록(등록): Railpunch 세션이 읽는 원문 경로(Claude Transcript·서브에이전트 원문, Codex rollout)와 Codex 대화 번호(SID)를
//     「최근 14일 동안 본 것」으로 둔다. 20초 관찰, 훅, 세션 지우기 때 넣는다. 등록은 짧은 잠금(regMu) 안에서 메모리만 바꾼다
//     (훅은 이미 검사한 경로를 addValidPath로 넣어 세션 잠금 안에서 파일에 닿지 않는다). 저장은 runSaver가 1.5초마다 모아서,
//     서버를 끌 때는 close가 「등록 마감 → runSaver 멈춤 → 마지막 저장」 순서로. 목록 파일은 상태 폴더 안에서 localtree.go로 읽고
//     쓴다(링크 거절, 임시 파일 배타 생성 뒤 교체).
//     목록을 처음 만들 때(created 없음) 보관함에서 최근 7일 안에 보관된 항목을 메모리에 일괄 등록한 뒤 created와 함께 한 번 저장한다.
//     도중에 꺼지면 created가 없어 다음에 다시 가져온다. created가 없거나 그 뒤 7일 동안은 partial(화면에 「약」).
//   - 세기(집계): 목록을 복사한 뒤 등록 잠금 밖에서 읽는다. 파일마다 최근 7일(오늘 포함) 안의 시각을 가진 사용량 줄만 날짜별로 더한다.
//       Claude: assistant 줄의 message.usage·timestamp. 같은 message.id는 한 번(파일 안 마지막 줄, 파일 사이 큰 값), <synthetic> 뺌.
//       Codex: event_msg token_count의 last_token_usage와 줄 timestamp. total_token_usage가 바로 앞과 같은 줄(다시 알림)은 뺀다.
//              파일 사이 중복은 (시각, 누적) 열쇠로 뺀다.
//     경로를 모르는 SID가 있을 때만 Codex sessions 날짜 폴더를 한 번 순회해 SID→경로 표를 만든다. 결과는 5분 동안 기억한다:
//     그냥 없음은 partial 아님, 폴더 오류·여러 파일 일치는 기억하는 동안 계속 partial. 지금 목록에 없는 SID의 기억은 지운다.
//   - 읽기 경계: 허용 루트(~/.claude/projects, Codex sessions)에서 폴더를 한 단계씩 링크 없이 열고(localtree.go localWalk), 마지막
//     파일은 일반 파일인지 본 뒤 링크를 따라가지 않고 연다(localRegularWith + weekopen_*.go, Unix는 O_NOFOLLOW|O_NONBLOCK).
//     Codex sessions 루트는 처음 허용할 때의 FileInfo를 기억해 두고 열 때마다 같은 폴더인지 본다(다르면 Codex 전체를 건너뛰고 partial).
//   - 캐시·상한: 파일마다 (같은 파일, 크기, 수정 시각, 오프셋). 커졌으면 이어 읽고, 줄었거나 다른 파일이거나 크기가 같은데 수정 시각이
//     바뀌었으면 처음부터. 실제 읽기는 LimitedReader로 「처음 본 크기·파일당 끝 64MiB·이번 집계의 남은 양(모두 512MiB)」 중 작은
//     만큼만 하고 실제로 읽은 양을 뺀다. 상한·열기 실패(없는 파일 빼고)·읽기 오류·32MiB 넘는 한 줄·집계 시간 제한(10초, SID 순회·
//     읽기·긴 줄·합치기 모든 단계에서 확인)·7일 안 측정 못 한 앞 작업(bgusage NoUsage)이 있으면 partial.
//   - GET /api/usage/week {since, sessions, background, partial}: 30초 캐시. 동시 조회는 진행 중인 계산 하나를 함께 기다리되
//     요청이 끝나거나 12초가 지나면(휴대폰은 15초에 포기) 마지막 값을 partial로(없으면 503) 낸다. 계산 중 패닉이 나도 정리(flight·done·calcMu)는 defer로 한다.
//     background는 bgusage.go의 날짜별 값 그대로(읽기만). 상태는 서버 인스턴스(Server.week)에 둔다.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	weekKeepDays  = 14
	weekLineLimit = 32 << 20 // 한 줄
	weekMaxTokens = 1 << 40  // 화면에 주는 값의 상한(클라이언트 정수 연산이 넘치지 않게)
	weekLineMax   = 100_000_000
	weekDirBatch  = 256
)

var (
	errWeekRoot    = errors.New("허용한 원문 폴더가 아니거나 처음 허용한 곳과 다릅니다")
	errWeekBusy    = errors.New("이번 주 토큰을 아직 세는 중입니다")
	errWeekLate    = errors.New("이번 주 토큰 집계 시간이 지났습니다")
	weekRolloutRe  = regexp.MustCompile(`^rollout-.*-([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.jsonl$`)
	weekMissForget = 5 * time.Minute
)

type weekPath struct {
	Agent string `json:"agent"`
	Seen  string `json:"seen"` // 마지막으로 본 날(로컬 YYYY-MM-DD)
}

type weekEntry struct {
	Day string
	N   int64
}

type weekFile struct {
	info    os.FileInfo
	offset  int64
	partial bool
	total   int64                // Codex: 바로 앞 token_count의 누적(다시 알림 거르기)
	entries map[string]weekEntry // 열쇠 → 날짜·토큰
}

type weekCall struct {
	done chan struct{}
	res  map[string]any
	err  error
}

type weekRoot struct {
	path string // 링크를 푼 Codex sessions
	info os.FileInfo
}

type weekMiss struct {
	at  time.Time
	bad bool // 폴더 오류·여러 파일 일치(기억하는 동안 partial)
}

type weekUsage struct {
	// 등록(짧은 잠금, 메모리만)
	regMu   sync.Mutex
	dir     string // 상태 폴더(목록 파일 usage-week.json)
	Created time.Time
	Paths   map[string]weekPath // 원문 경로 → 에이전트·본 날
	SIDs    map[string]string   // Codex 대화 번호 → 본 날
	dirty   bool
	closed  bool           // 종료: 이후 등록은 무시
	pending sync.WaitGroup // 마감 전에 시작한 따로 도는 등록(addPathAsync)
	stop    chan struct{}  // runSaver 멈춤
	stopped chan struct{}  // runSaver가 끝남
	saveMu  sync.Mutex     // 디스크 쓰기 하나씩
	// 집계(파일 캐시)
	calcMu    sync.Mutex
	files     map[string]*weekFile
	codexAt   map[string]string   // SID → 찾은 rollout 경로
	codexNo   map[string]weekMiss // 못 찾은 SID
	root      *weekRoot           // Codex sessions(처음 허용할 때 기억)
	limit     int64               // 파일당 한 번에 읽는 양
	total     int64               // 한 번 집계에 읽는 모든 양
	calcFor   time.Duration       // 한 번 집계 시간 제한
	walks     int                 // 시험: SID 찾기 순회 수
	scanHook  func()              // 시험: 집계가 파일을 읽기 직전
	readHook  func(p string)      // 시험: 파일을 연 뒤 읽기 직전
	dirHook   func()              // 시험: SID 순회가 폴더 묶음을 읽을 때마다
	asyncHook func()              // 시험: addPathAsync 고루틴이 검사하기 직전
	// 한 번에 하나 계산, 30초 캐시
	flightMu sync.Mutex
	flight   *weekCall
	cached   map[string]any
	cacheAt  time.Time
	cacheFor time.Duration
	waitFor  time.Duration
}

func (w *weekUsage) listTree() localTree { return localTree{base: w.dir, root: w.dir} }
func (w *weekUsage) listPath() string    { return filepath.Join(w.dir, "usage-week.json") }
func weekCut(now time.Time) string {
	return now.AddDate(0, 0, -(weekKeepDays - 1)).Format("2006-01-02")
}
func weekMissing(err error) bool            { return errors.Is(err, fs.ErrNotExist) }
func weekLateCheck(deadline time.Time) bool { return time.Now().After(deadline) }

func newWeekUsage(dir string, now time.Time) *weekUsage {
	w := &weekUsage{dir: dir, Paths: map[string]weekPath{}, SIDs: map[string]string{}, files: map[string]*weekFile{},
		codexAt: map[string]string{}, codexNo: map[string]weekMiss{},
		limit: 64 << 20, total: 512 << 20, calcFor: 10 * time.Second, cacheFor: 30 * time.Second, waitFor: 12 * time.Second}
	if dir == "" {
		return w
	}
	b, err := w.listTree().read(w.listPath())
	if err != nil {
		if !weekMissing(err) {
			log.Printf("이번 주 토큰 목록을 읽지 못했습니다: %v", err)
		}
		return w
	}
	var saved struct {
		Created time.Time            `json:"created"`
		Paths   map[string]*weekPath `json:"paths"`
		SIDs    map[string]string    `json:"sids"`
	}
	if json.Unmarshal(b, &saved) != nil {
		return w
	}
	cut := weekCut(now)
	w.Created = saved.Created
	for p, v := range saved.Paths { // 손상·오래된 항목은 버린다
		if v != nil && v.Seen >= cut && weekValidPath(v.Agent, p) {
			w.Paths[p] = *v
		}
	}
	for sid, seen := range saved.SIDs {
		if uuidRe.MatchString(sid) && seen >= cut {
			w.SIDs[sid] = seen
		}
	}
	return w
}

func weekValidPath(agent, p string) bool {
	switch agent {
	case "claude":
		return validTranscript(p)
	case "codex":
		return validCodexTranscript(p)
	}
	return false
}

func (w *weekUsage) pruneLocked(now time.Time) {
	cut := weekCut(now)
	maps.DeleteFunc(w.Paths, func(_ string, v weekPath) bool { return v.Seen < cut })
	maps.DeleteFunc(w.SIDs, func(_ string, v string) bool { return v < cut })
}

// saveNow: 바뀐 것이 있으면 저장한다(등록 잠금 안에서는 복사만, 쓰기는 밖에서).
func (w *weekUsage) saveNow() {
	if w == nil || w.dir == "" {
		return
	}
	w.saveMu.Lock()
	defer w.saveMu.Unlock()
	w.regMu.Lock()
	if !w.dirty {
		w.regMu.Unlock()
		return
	}
	out := map[string]any{"paths": maps.Clone(w.Paths), "sids": maps.Clone(w.SIDs)}
	if !w.Created.IsZero() { // created가 없으면 다음에 보관함을 다시 가져온다
		out["created"] = w.Created
	}
	w.dirty = false
	w.regMu.Unlock()
	b, err := json.Marshal(out)
	if err == nil {
		err = w.listTree().write(w.listPath(), b)
	}
	if err != nil {
		w.regMu.Lock()
		w.dirty = true
		w.regMu.Unlock()
		log.Printf("이번 주 토큰 목록을 저장하지 못했습니다: %v", err)
	}
}

// runSaver: 등록을 1.5초마다 모아 저장한다(main.go가 띄우고 close가 멈춘다).
func (w *weekUsage) runSaver() {
	if w == nil {
		return
	}
	w.regMu.Lock()
	if w.closed || w.stop != nil {
		w.regMu.Unlock()
		return
	}
	w.stop, w.stopped = make(chan struct{}), make(chan struct{})
	stop, stopped := w.stop, w.stopped
	w.regMu.Unlock()
	defer close(stopped)
	t := time.NewTicker(1500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			w.saveNow()
		case <-stop:
			return
		}
	}
}

// close: 서버를 끌 때(보관 요약 대기 뒤). 등록을 마감하고(이후 add는 무시), 이미 시작한 등록이 끝나길 기다리고, runSaver를 멈추고,
// 마지막으로 저장한다.
func (w *weekUsage) close() {
	if w == nil {
		return
	}
	w.regMu.Lock()
	w.closed = true
	stop, stopped := w.stop, w.stopped
	w.stop = nil
	w.regMu.Unlock()
	w.pending.Wait() // 마감 뒤에는 Add하지 않는다(addPathAsync가 regMu 아래서 closed를 본다)
	if stop != nil {
		close(stop)
		<-stopped
	}
	w.saveNow()
}

// addPath: 원문 경로 하나를 검사해 넣는다(메모리만). 이미 검사한 경로는 addValidPath.
func (w *weekUsage) addPath(agent, p string, now time.Time) {
	if w == nil || p == "" || !weekValidPath(agent, p) {
		return
	}
	w.addValidPath(agent, p, now)
}

// addPathAsync: 검사(파일 확인)를 세션 잠금 밖 고루틴에서 하는 addPath. 마감 전에 시작했으면 close가 끝나길 기다린다.
func (w *weekUsage) addPathAsync(agent, p string, now time.Time) {
	if w == nil || p == "" {
		return
	}
	w.regMu.Lock()
	if w.closed {
		w.regMu.Unlock()
		return
	}
	w.pending.Add(1)
	w.regMu.Unlock()
	go func() {
		defer w.pending.Done()
		if w.asyncHook != nil {
			w.asyncHook()
		}
		if !weekValidPath(agent, p) {
			return
		}
		w.regMu.Lock()
		defer w.regMu.Unlock()
		if w.putPathLocked(agent, p, now) { // 마감 전에 시작한 등록은 마감 뒤에도 넣는다
			w.pruneLocked(now)
		}
	}()
}

// addValidPath: 부르는 쪽이 이미 validTranscript·validCodexTranscript로 검사한 경로(훅, 세션 잠금 안에서 파일에 닿지 않게).
func (w *weekUsage) addValidPath(agent, p string, now time.Time) {
	if w == nil || p == "" || (agent != "claude" && agent != "codex") {
		return
	}
	w.regMu.Lock()
	defer w.regMu.Unlock()
	if w.addPathLocked(agent, p, now) {
		w.pruneLocked(now)
	}
}

func (w *weekUsage) addPathLocked(agent, p string, now time.Time) bool {
	return !w.closed && w.putPathLocked(agent, p, now)
}

func (w *weekUsage) putPathLocked(agent, p string, now time.Time) bool {
	day := now.Format("2006-01-02")
	if v, ok := w.Paths[p]; ok && v.Seen == day && v.Agent == agent {
		return false
	}
	w.Paths[p] = weekPath{Agent: agent, Seen: day}
	w.dirty = true
	return true
}

// addSID: Codex 대화 번호 하나를 넣는다(원문 경로 없이 번호만 오는 notify·/new·자식 스레드).
func (w *weekUsage) addSID(sid string, now time.Time) {
	if w == nil || !uuidRe.MatchString(sid) {
		return
	}
	w.regMu.Lock()
	defer w.regMu.Unlock()
	if w.addSIDLocked(sid, now) {
		w.pruneLocked(now)
	}
}

func (w *weekUsage) addSIDLocked(sid string, now time.Time) bool {
	day := now.Format("2006-01-02")
	if w.closed || w.SIDs[sid] == day {
		return false
	}
	w.SIDs[sid] = day
	w.dirty = true
	return true
}

// noteSession: 세션이 읽는 원문을 넣는다. Codex는 번호와, 번호가 맞는 원문 경로(transcriptMeter.read와 같은 검사)만.
func (w *weekUsage) noteSession(sn *Session, now time.Time) {
	if w == nil {
		return
	}
	switch sn.Agent {
	case "claude":
		w.addPath("claude", sn.Transcript, now)
	case "codex":
		w.addSID(sn.CodexSID, now)
		if uuidRe.MatchString(sn.CodexSID) && strings.HasSuffix(sn.Transcript, sn.CodexSID+".jsonl") {
			w.addPath("codex", sn.Transcript, now)
		}
	}
}

// backfill: 목록을 처음 만들 때(created 없음), 최근 7일 안에 보관된 항목의 원문·SID를 메모리에 일괄 등록하고 created와 함께 한 번 저장한다.
func (w *weekUsage) backfill(items []ShelfItem, now time.Time) {
	if w == nil {
		return
	}
	type pick struct{ agent, path, sid string }
	var picks []pick
	since := now.AddDate(0, 0, -7)
	for _, it := range items { // 검사(파일 확인)는 등록 잠금 밖에서
		at := it.EndedAt
		for _, t := range []time.Time{it.BuildAt, it.DeletedAt} {
			if t.After(at) {
				at = t
			}
		}
		if at.Before(since) {
			continue
		}
		switch it.Agent {
		case "claude":
			if it.TransPath != "" && weekValidPath("claude", it.TransPath) {
				picks = append(picks, pick{agent: "claude", path: it.TransPath})
			}
		case "codex":
			if uuidRe.MatchString(it.CodexSID) {
				p := pick{agent: "codex", sid: it.CodexSID}
				if strings.HasSuffix(it.TransPath, it.CodexSID+".jsonl") && weekValidPath("codex", it.TransPath) {
					p.path = it.TransPath
				}
				picks = append(picks, p)
			}
		}
	}
	w.regMu.Lock()
	if !w.Created.IsZero() || w.closed {
		w.regMu.Unlock()
		return
	}
	for _, p := range picks {
		if p.path != "" {
			w.addPathLocked(p.agent, p.path, now)
		}
		if p.sid != "" {
			w.addSIDLocked(p.sid, now)
		}
	}
	w.pruneLocked(now) // 정리는 한 번
	w.Created, w.dirty = now, true
	w.regMu.Unlock()
	w.saveNow()
}

// codexRootLocked: Codex sessions(링크를 푼 곳)와 처음 허용할 때의 FileInfo(calcMu를 잡은 채).
func (w *weekUsage) codexRootLocked() (*weekRoot, error) {
	if w.root != nil {
		return w.root, nil
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(codexHome(), "sessions"))
	if err != nil {
		return nil, err
	}
	r, err := weekOpenRoot(resolved)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	info, err := r.Stat(".")
	if err != nil {
		return nil, err
	}
	w.root = &weekRoot{path: resolved, info: info}
	return w.root, nil
}

// weekRootDir: 허용 루트가 링크가 아닌 폴더인지 열기 전에 본다(FIFO 등에서 막히지 않게). 없으면 그대로(partial 아님).
// Windows의 weekOpenRoot가 쓴다. Unix는 폴더 전용으로 먼저 열어 검사와 열기 사이의 바꿔치기도 막는다(weekopen_unix.go).
func weekRootDir(p string) error {
	info, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errWeekRoot
	}
	return nil
}

// openRootLocked: 허용 루트를 연다. Codex는 기억한 루트와 같은 폴더인지 본다.
func (w *weekUsage) openRootLocked(agent string) (*os.Root, string, string, error) {
	switch agent {
	case "claude":
		t := claudeTranscriptTree()
		r, err := weekOpenRoot(t.base)
		return r, t.base, t.root, err
	case "codex":
		pin, err := w.codexRootLocked()
		if err != nil {
			return nil, "", "", err
		}
		r, err := weekOpenRoot(pin.path)
		if err != nil {
			return nil, "", "", err
		}
		if st, err := r.Stat("."); err != nil || !os.SameFile(st, pin.info) {
			r.Close()
			return nil, "", "", errWeekRoot
		}
		return r, pin.path, pin.path, nil
	}
	return nil, "", "", errLocalPath
}

// weekOpen: 허용 루트에서 폴더를 링크 없이 열고(localWalk), 일반 파일만 링크를 따라가지 않고 연다(localRegularWith).
func (w *weekUsage) weekOpen(agent, p string) (*os.File, os.FileInfo, error) {
	root, base, allowed, err := w.openRootLocked(agent)
	if err != nil {
		return nil, nil, err
	}
	path := filepath.Clean(p)
	if agent == "codex" { // 등록은 원래 sessions 기준일 수 있다: 기억한 루트 기준으로
		if rel, e := filepath.Rel(filepath.Join(codexHome(), "sessions"), path); e == nil && filepath.IsLocal(rel) {
			path = filepath.Join(base, rel)
		}
	}
	if _, err := localRel(allowed, path); err != nil {
		root.Close()
		return nil, nil, err
	}
	rel, err := localRel(base, filepath.Dir(path))
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	dir, err := localWalk(root, rel, false, 0)
	if err != nil {
		return nil, nil, err
	}
	defer dir.Close()
	return localRegularWith(dir, filepath.Base(path), weekOpenFile)
}

// scanLocked: 파일 하나를 캐시에 맞춰 읽는다(calcMu를 잡은 채). budget은 이번 집계에 남은 읽기 양.
// 돌려주는 bad는 이 파일 때문에 값이 모자랄 수 있음(열지 못함·읽기 오류·긴 줄·상한·시간).
func (w *weekUsage) scanLocked(p, agent string, windowStart time.Time, first string, budget *int64, deadline time.Time) (f *weekFile, bad bool, err error) {
	fh, st, err := w.weekOpen(agent, p)
	if err != nil {
		delete(w.files, p)
		return nil, !weekMissing(err), err
	}
	defer fh.Close()
	if st.ModTime().Before(windowStart) { // 창보다 먼저 끝난 원문: 창 안 줄이 없다
		delete(w.files, p)
		return nil, false, nil
	}
	f = w.files[p]
	sameSizeRewrite := f != nil && f.info != nil && st.Size() == f.offset && !st.ModTime().Equal(f.info.ModTime())
	shrunk := f != nil && f.info != nil && st.Size() < f.info.Size() // 지난번에 본 크기보다 작다
	if f == nil || !os.SameFile(f.info, st) || st.Size() < f.offset || shrunk || sameSizeRewrite {
		f = &weekFile{entries: map[string]weekEntry{}}
		w.files[p] = f
	}
	if f.info != nil && st.Size() == f.offset {
		return f, f.partial, nil
	}
	start, skip := f.offset, false
	if st.Size()-start > w.limit { // 끝 limit만 읽는다
		start, skip, f.partial = st.Size()-w.limit, true, true
	}
	want := st.Size() - start // 처음 본 크기까지만(읽는 중에 커진 것은 다음에)
	if want > *budget {
		want, bad = *budget, true
	}
	if want <= 0 { // 빈 파일은 partial 아님, 남은 양이 없으면 partial
		f.info = st
		return f, bad || f.partial, nil
	}
	if _, err := fh.Seek(start, io.SeekStart); err != nil {
		return f, true, nil
	}
	if w.readHook != nil {
		w.readHook(p)
	}
	lr := &io.LimitedReader{R: fh, N: want}
	defer func() { *budget -= want - lr.N }() // 실제로 읽은 양(개행 없이 끝난 줄 포함)
	r := bufio.NewReaderSize(lr, 65536)
	pos := start
	// readLine: 한 줄(32MiB까지 모음). 긴 줄을 넘기는 동안에도 시간을 본다.
	readLine := func() (line []byte, n int64, e error) {
		for chunks := 1; ; chunks++ {
			var part []byte
			part, e = r.ReadSlice('\n')
			n += int64(len(part))
			if len(line) <= weekLineLimit {
				line = append(line, part...)
			}
			if e != bufio.ErrBufferFull {
				return line, n, e
			}
			if chunks%256 == 0 && weekLateCheck(deadline) {
				return line, n, errWeekLate
			}
		}
	}
	if skip { // 잘린 첫 줄은 버린다
		_, n, e := readLine()
		pos += n
		if e != nil { // 남은 양 안에 개행이 없다: 읽은 데까지 넘기고 다음에 이어 읽는다
			f.info, f.offset = st, pos
			return f, true, nil
		}
	}
	for lines := 1; ; lines++ {
		if lines%4096 == 0 && weekLateCheck(deadline) {
			bad = true
			break
		}
		line, n, e := readLine()
		if e != nil { // 쓰다 만 줄(또는 상한·시간에서 끊긴 줄)은 다음에 다시 읽는다
			bad = bad || e != io.EOF
			break
		}
		if len(line) <= weekLineLimit {
			f.consume(agent, p, pos, line)
		} else {
			f.partial = true // 32MiB 넘는 한 줄
		}
		pos += n
	}
	f.info, f.offset = st, pos // 끊겼으면 offset이 크기보다 작아 다음 조회가 이어 읽는다
	maps.DeleteFunc(f.entries, func(_ string, v weekEntry) bool { return v.Day < first })
	return f, bad || f.partial, nil
}

func (f *weekFile) consume(agent, p string, pos int64, line []byte) {
	switch agent {
	case "claude":
		if !bytes.Contains(line, []byte(`"assistant"`)) || !bytes.Contains(line, []byte(`"usage"`)) {
			return
		}
		var ev struct {
			Type      string
			Timestamp time.Time
			Message   struct {
				ID, Model string
				Usage     *tokenCounts
			}
		}
		if json.Unmarshal(line, &ev) != nil || ev.Type != "assistant" || ev.Message.Usage == nil || ev.Message.Model == "<synthetic>" || ev.Timestamp.IsZero() {
			return
		}
		u := ev.Message.Usage.normalized()
		n := u.contextSize() + u.Output
		if u.Input < 0 || u.Read < 0 || u.Write < 0 || u.Output < 0 || n <= 0 || n > weekLineMax {
			return
		}
		key := "claude:" + ev.Message.ID
		if ev.Message.ID == "" {
			key = "claude-line:" + p + "#" + strconv.FormatInt(pos, 10)
		}
		f.entries[key] = weekEntry{Day: ev.Timestamp.Local().Format("2006-01-02"), N: n} // 같은 id는 마지막 줄
	case "codex":
		if !bytes.Contains(line, []byte("token_count")) {
			return
		}
		var ev struct {
			Type      string
			Timestamp time.Time
			Payload   struct {
				Type string
				Info *struct {
					Last  tokenCounts `json:"last_token_usage"`
					Total tokenCounts `json:"total_token_usage"`
				}
			}
		}
		if json.Unmarshal(line, &ev) != nil || ev.Type != "event_msg" || ev.Payload.Type != "token_count" || ev.Payload.Info == nil || ev.Timestamp.IsZero() {
			return
		}
		t := ev.Payload.Info.Total.normalized()
		total := t.contextSize() + t.Output
		if total > 0 && total == f.total { // 같은 차례를 다시 알림
			return
		}
		f.total = total
		u := ev.Payload.Info.Last.normalized()
		n := u.contextSize() + u.Output
		if u.Input < 0 || u.Read < 0 || u.Write < 0 || u.Output < 0 || n <= 0 || n > weekLineMax {
			return
		}
		key := "codex:" + ev.Timestamp.UTC().Format(time.RFC3339Nano) + ":" + strconv.FormatInt(total, 10)
		f.entries[key] = weekEntry{Day: ev.Timestamp.Local().Format("2006-01-02"), N: n}
	}
}

// resolveSIDsLocked: 경로가 등록되지 않은 SID를 rollout 경로로 푼다(calcMu를 잡은 채). 모르는 것이 있을 때만 날짜 폴더를 한 번,
// 묶음(256)으로 읽으며 시간을 보고 순회한다. bad는 폴더 오류·여러 파일 일치·루트가 바뀜·시간 초과(기억한 것 포함).
func (w *weekUsage) resolveSIDsLocked(sids []string, now, deadline time.Time) (paths []string, bad bool) {
	live := map[string]bool{}
	var unknown []string
	for _, sid := range sids {
		live[sid] = true
		miss, missed := w.codexNo[sid]
		switch {
		case w.codexAt[sid] != "" && weekExists(w.codexAt[sid]):
			paths = append(paths, w.codexAt[sid])
		case missed && now.Sub(miss.at) >= 0 && now.Sub(miss.at) < weekMissForget:
			bad = bad || miss.bad
		default:
			unknown = append(unknown, sid)
		}
	}
	// 지금 목록에 없는 SID의 기억은 지운다
	maps.DeleteFunc(w.codexAt, func(sid, _ string) bool { return !live[sid] })
	maps.DeleteFunc(w.codexNo, func(sid string, _ weekMiss) bool { return !live[sid] })
	if len(unknown) == 0 {
		return paths, bad
	}
	remember := func(sid string, b bool) { w.codexNo[sid] = weekMiss{at: now, bad: b}; delete(w.codexAt, sid) }
	root, _, _, err := w.openRootLocked("codex")
	if err != nil {
		walkBad := !weekMissing(err)
		for _, sid := range unknown {
			remember(sid, walkBad)
		}
		return paths, bad || walkBad
	}
	defer root.Close()
	w.walks++
	want := map[string]bool{}
	for _, sid := range unknown {
		want[strings.ToLower(sid)] = true
	}
	found := map[string][]string{}
	walkBad := false
	var walk func(d *os.Root, rel string, depth int)
	walk = func(d *os.Root, rel string, depth int) {
		fh, err := d.Open(".")
		if err != nil {
			walkBad = true
			return
		}
		defer fh.Close()
		for !walkBad {
			if w.dirHook != nil {
				w.dirHook()
			}
			if weekLateCheck(deadline) {
				walkBad = true
				return
			}
			ents, err := fh.ReadDir(weekDirBatch)
			for _, e := range ents {
				name := e.Name()
				if depth < 3 {
					if !e.IsDir() || e.Type()&os.ModeSymlink != 0 {
						continue
					}
					child, err := localChildDir(d, name, false, 0)
					if err != nil {
						walkBad = true
						continue
					}
					walk(child, filepath.Join(rel, name), depth+1)
					child.Close()
				} else if m := weekRolloutRe.FindStringSubmatch(name); m != nil && want[strings.ToLower(m[1])] && e.Type().IsRegular() {
					found[strings.ToLower(m[1])] = append(found[strings.ToLower(m[1])], filepath.Join(rel, name))
				}
			}
			if err == io.EOF {
				return
			}
			if err != nil {
				walkBad = true
				return
			}
		}
	}
	walk(root, "", 0)
	pin, _ := w.codexRootLocked()
	for _, sid := range unknown {
		bad = bad || len(found[strings.ToLower(sid)]) > 1
		ps := found[strings.ToLower(sid)]
		switch {
		case len(ps) == 1 && !walkBad:
			w.codexAt[sid] = filepath.Join(pin.path, ps[0])
			delete(w.codexNo, sid)
			paths = append(paths, w.codexAt[sid])
		case len(ps) == 1: // 순회가 끊겼지만 찾은 것은 쓴다(다음에 다시 찾음)
			paths = append(paths, filepath.Join(pin.path, ps[0]))
			remember(sid, true)
		default: // 없음은 partial 아님, 여러 파일 일치·순회 오류는 기억하는 동안 partial
			remember(sid, len(ps) > 1 || walkBad)
		}
	}
	return paths, bad || walkBad
}

func weekExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// view: 지난 7일(오늘 포함)의 세션 토큰·앞 작업 토큰. 30초 캐시, 동시 조회는 계산 하나를 함께 기다린다(요청이 끝나거나 waitFor가
// 지나거나 계산이 실패하면 마지막 값을 partial로, 없으면 오류).
func (w *weekUsage) view(ctx context.Context, bg *bgUsageStore, now time.Time) (map[string]any, error) {
	w.flightMu.Lock()
	if w.cached != nil && now.Sub(w.cacheAt) >= 0 && now.Sub(w.cacheAt) < w.cacheFor {
		res := w.cached
		w.flightMu.Unlock()
		return res, nil
	}
	c := w.flight
	if c == nil {
		c = &weekCall{done: make(chan struct{})}
		w.flight = c
		w.flightMu.Unlock()
		go w.lead(c, bg, now) // 요청이 먼저 끝나도 계산은 마쳐서 다음 조회가 쓴다
	} else {
		w.flightMu.Unlock()
	}
	timer := time.NewTimer(w.waitFor)
	defer timer.Stop()
	select {
	case <-c.done:
		if c.err == nil {
			return c.res, nil
		}
	case <-ctx.Done():
	case <-timer.C:
	}
	w.flightMu.Lock()
	last := w.cached
	w.flightMu.Unlock()
	if last == nil {
		return nil, errWeekBusy
	}
	out := maps.Clone(last)
	out["partial"] = true
	return out, nil
}

// lead: 계산 하나를 돌리고, 패닉이 나도 flight를 비우고 done을 닫는다.
func (w *weekUsage) lead(c *weekCall, bg *bgUsageStore, now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("이번 주 토큰 집계 중 패닉: %v", r)
			c.res, c.err = nil, fmt.Errorf("이번 주 토큰을 세지 못했습니다")
		}
		w.flightMu.Lock()
		if c.err == nil {
			w.cached, w.cacheAt = c.res, now
		}
		w.flight = nil
		w.flightMu.Unlock()
		close(c.done)
	}()
	c.res = w.compute(bg, now)
}

func (w *weekUsage) compute(bg *bgUsageStore, now time.Time) map[string]any {
	deadline := time.Now().Add(w.calcFor)
	// 목록을 복사하고 등록 잠금을 바로 푼다. 경로가 등록된 SID는 찾지 않는다
	w.regMu.Lock()
	cut := weekCut(now)
	paths := map[string]string{}
	known := map[string]bool{}
	for p, v := range w.Paths {
		if v.Seen >= cut {
			paths[p] = v.Agent
			if m := weekRolloutRe.FindStringSubmatch(filepath.Base(p)); v.Agent == "codex" && m != nil {
				known[strings.ToLower(m[1])] = true
			}
		}
	}
	var sids []string
	for sid, seen := range w.SIDs {
		if seen >= cut && !known[strings.ToLower(sid)] {
			sids = append(sids, sid)
		}
	}
	// created가 없거나(보관함을 아직 못 가져옴) 그 뒤 7일: 업데이트 전 세션을 놓쳤을 수 있다
	partial := w.Created.IsZero() || now.Sub(w.Created) < 7*24*time.Hour
	w.regMu.Unlock()

	y, m, d := now.Date()
	windowStart := time.Date(y, m, d, 0, 0, 0, 0, now.Location()).AddDate(0, 0, -6)
	first, today := windowStart.Format("2006-01-02"), now.Format("2006-01-02")

	var sessions int64
	func() {
		w.calcMu.Lock()
		defer w.calcMu.Unlock()
		found, bad := w.resolveSIDsLocked(sids, now, deadline)
		partial = partial || bad
		for _, p := range found {
			if _, ok := paths[p]; !ok {
				paths[p] = "codex"
			}
		}
		all := map[string]weekEntry{}
		budget := w.total
		codexGone := false
		for p, agent := range paths {
			if weekLateCheck(deadline) {
				partial = true
				break
			}
			if agent == "codex" && codexGone {
				continue
			}
			if w.scanHook != nil {
				w.scanHook()
			}
			f, bad, err := w.scanLocked(p, agent, windowStart, first, &budget, deadline)
			partial = partial || bad
			if agent == "codex" && errors.Is(err, errWeekRoot) { // Codex 루트가 바뀜: Codex 전체를 건너뛴다(Claude 루트 문제는 Claude만)
				codexGone = true
				continue
			}
			if f == nil {
				continue
			}
			i := 0
			for k, e := range f.entries { // 파일 사이 중복은 큰 값 하나
				if i++; i%4096 == 0 && weekLateCheck(deadline) {
					partial = true
					break
				}
				if old, ok := all[k]; !ok || e.N > old.N {
					all[k] = e
				}
			}
		}
		maps.DeleteFunc(w.files, func(p string, _ *weekFile) bool { _, ok := paths[p]; return !ok })
		for _, e := range all {
			if e.Day >= first && e.Day <= today {
				sessions += e.N
			}
		}
	}()

	var background int64
	for i := 0; i < 7; i++ {
		n, unmeasured := bgDayTokens(bg, now.AddDate(0, 0, -i).Format("2006-01-02"))
		background += n
		partial = partial || unmeasured // 측정 못 한 앞 작업(Codex·읽지 못한 답)
	}
	return map[string]any{
		"since":      first,
		"sessions":   min(sessions, weekMaxTokens),
		"background": min(background, weekMaxTokens),
		"partial":    partial,
	}
}

// bgDayTokens: 그날 앞 작업 토큰과 측정 못 한 호출이 있었는지(bgusage.go는 읽기만).
func bgDayTokens(bg *bgUsageStore, day string) (int64, bool) {
	if bg == nil {
		return 0, false
	}
	bg.mu.Lock()
	defer bg.mu.Unlock()
	var n int64
	unmeasured := false
	for _, a := range bg.Days[day] {
		if a != nil {
			n += a.Input + a.Output + a.CacheWrite + a.CacheRead
			unmeasured = unmeasured || a.NoUsage > 0
		}
	}
	return n, unmeasured
}

// GET /api/usage/week
func (s *Server) weekUsageGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	wk := s.week
	if wk == nil {
		wk = newWeekUsage("", time.Now())
	}
	out, err := wk.view(r.Context(), bgUsage.Load(), time.Now())
	if err != nil {
		writeCode(w, http.StatusServiceUnavailable, "busy", err.Error(), nil)
		return
	}
	writeJSON(w, out)
}
