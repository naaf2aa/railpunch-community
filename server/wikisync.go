package main

// 여러 Mac 위키 맞추기(1.2.0, 설계 문서).
//   - 주인 Mac이 원본. 맞추는 단위는 두 Mac에 같은 id로 있는 프로젝트의 위키 폴더 전체(노트·댓글·오브젝트).
//   - 일꾼의 쓰기는 할 일(wikiOp)로 주인에게 보내고 주인이 평소 함수로 적용한다. 일꾼은 자기 사본에도 바로 적용하고(낙관적),
//     주인이 보낸 결과 파일로 덮는다. 끊긴 동안은 할 일 줄(<state>/wiki-outbox.jsonl)에 쌓는다(1,000개·8MB까지).
//   - 길: 주인→일꾼 macLink.sendWait → 일꾼 RTC.peerMsg, 일꾼→주인 rtcConn.sendWait → 주인 macHub.peerMsg.
//     메시지는 JSON 한 통 64KB까지, 파일은 48KB 조각. 안내 서버는 아무것도 보지 않는다.
//   - 순서: 연결 → w.hello 주고받기 → (주인이 켰으면) w.share → 일꾼 할 일 줄 다 보냄 → w.sync → 주인 w.manifest → 일꾼 w.get → w.doc.
//     할 일 줄을 먼저 비워야 끊긴 동안 쓴 것이 사본 맞추기로 지워지지 않는다.
//   - multiMac이 꺼진 판은 이 파일의 어떤 것도 걸리지 않는다(main.go의 multiMac 묶음에서만 startWikiSync).

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 상한(설계 4절·감사 반영 2)
var (
	wsMsgMax       = 64 << 10 // 받는 JSON 한 통
	wsChunk        = 48 << 10 // 파일 조각(원문 바이트)
	wsFileMax      = 8 << 20  // 파일 하나
	wsOutboxMaxN   = 1000     // 일꾼 할 일 줄(끊긴 동안)
	wsOutboxMaxB   = 8 << 20
	wsRateN        = 200 // 주인이 일꾼마다 1분에 받는 할 일
	wsRateB        = 2 << 20
	wsRateImportB  = 20 << 20 // 첫 가져오기
	wsSeenMax      = 5000     // 한 번만 적용하려고 기억하는 할 일 id
	wsGetBatch     = 200
	wsManifestPage = 300
	wsPushDelay    = 300 * time.Millisecond // 주인 파일이 바뀐 뒤 모아서 밀기
	wsPollEvery    = 3 * time.Second        // 주인: 일꾼 연결이 새로 열렸는지 보기
)

// wikiOp: 일꾼이 주인에게 보내는 할 일. id로 한 번만 적용한다.
type wikiOp struct {
	ID       string        `json:"id"`
	Op       string        `json:"op"` // write | rename | remove | seal | unseal | comments | import | replace
	Project  string        `json:"project"`
	Title    string        `json:"title"`
	To       string        `json:"to,omitempty"`
	Body     string        `json:"body,omitempty"`
	Level    string        `json:"level,omitempty"`
	Author   string        `json:"author,omitempty"`
	Base     string        `json:"base,omitempty"`     // replace: 일꾼이 읽은 rev(주인이 견줌)
	Comments []WikiComment `json:"comments,omitempty"` // comments: 바꾼 뒤 목록
	Prev     []WikiComment `json:"prev,omitempty"`     // comments: 바꾸기 전(늘어난·빠진 것을 가린다)
	At       time.Time     `json:"at"`
}

func (op *wikiOp) size() int { b, _ := json.Marshal(op); return len(b) }

// wsConn: 상대에게 JSON 한 통 보내기(시험은 함수로 바로 잇는다).
type wsConn interface {
	sendJSON(v any) error
}

type wsFile struct {
	Path string `json:"path"` // 프로젝트 폴더 안 상대 경로(/)
	Size int64  `json:"size"`
	Sum  string `json:"sha256"`
}

// 주인 쪽 설정(<state>/wikisync.json): 일꾼마다 켬·맞출 프로젝트
type wsMasterCfg struct {
	Workers map[string]*wsWorkerSet `json:"workers"`
}

type wsWorkerSet struct {
	On       bool      `json:"on"`
	Projects []string  `json:"projects"` // 프로젝트 id
	Wiped    time.Time `json:"wiped,omitzero"`
}

// 주인 쪽 연결 상태(일꾼마다)
type wsPeer struct {
	id       string
	conn     wsConn
	connKey  any      // 지금 연결을 알아보는 값(macLink.closed). 바뀌면 새 연결
	projects []string // 일꾼이 가진 프로젝트 id
	synced   map[string]bool
	rateAt   time.Time
	rateN    int
	rateB    int
	rateIB   int
	seen     map[string]bool
	seenQ    []string
	lastErr  string
}

// 일꾼 쪽 설정(<state>/wikipeer.json)
type wsWorkerCfg struct {
	Master struct {
		ID    string `json:"id"` // 이 Mac의 기기 표에 오른 주인 Mac 기기 id
		Name  string `json:"name"`
		Short string `json:"short"`
	} `json:"master"`
	Projects []string        `json:"projects"` // 맞추는 프로젝트 id
	Imported map[string]bool `json:"imported"` // 처음 가져오기를 보낸 프로젝트
	Errors   []string        `json:"errors,omitempty"`
	HasKey   bool            `json:"hasKey,omitempty"` // 주인 봉인 열쇠를 받아 키체인에 둠(값은 여기 없음)
}

type wsAsm struct {
	project, path, sum string
	size               int64
	parts              int
	got                map[int][]byte
}

type wikiSync struct {
	s  *Server
	mu sync.Mutex

	// 주인 쪽
	mpath string
	mcfg  wsMasterCfg
	peers map[string]*wsPeer
	dirty map[string]bool // 바뀐 위키 파일(절대 경로)
	timer *time.Timer

	// 일꾼 쪽
	wpath    string
	opath    string
	wcfg     wsWorkerCfg
	conn     wsConn // 주인에게(끊겼으면 nil)
	outbox   []wikiOp
	sending  bool
	waitSync bool                     // 할 일 줄이 비면 w.sync를 보낸다
	waiters  map[string]chan wsAckRes // 주인 ack를 기다리는 본문 바꾸기(wiki_replace.go)
	mans     map[string][]wsFile
	asm      map[string]*wsAsm
	retryAt  time.Time

	// 열쇠 넘기기(wikisync_key.go)
	keysM        map[string]*wsKeyM // 주인 쪽: 일꾼마다
	keyw         *wsKeyW            // 일꾼 쪽
	declineOffer string             // 일꾼: 끊긴 동안 누른 받지 않기
	peerKeys     [][]byte           // 일꾼: 받은 주인 봉인 열쇠(메모리)
}

func newWikiSync(s *Server) *wikiSync {
	ws := &wikiSync{s: s, mpath: filepath.Join(s.state, "wikisync.json"), wpath: filepath.Join(s.state, "wikipeer.json"),
		opath: filepath.Join(s.state, "wiki-outbox.jsonl"), peers: map[string]*wsPeer{}, dirty: map[string]bool{},
		mans: map[string][]wsFile{}, asm: map[string]*wsAsm{}}
	if b, err := os.ReadFile(ws.mpath); err == nil {
		_ = json.Unmarshal(b, &ws.mcfg)
	}
	if ws.mcfg.Workers == nil {
		ws.mcfg.Workers = map[string]*wsWorkerSet{}
	}
	if b, err := os.ReadFile(ws.wpath); err == nil {
		_ = json.Unmarshal(b, &ws.wcfg)
	}
	if ws.wcfg.Imported == nil {
		ws.wcfg.Imported = map[string]bool{}
	}
	if b, err := os.ReadFile(ws.opath); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			var op wikiOp
			if line != "" && json.Unmarshal([]byte(line), &op) == nil && op.ID != "" {
				ws.outbox = append(ws.outbox, op)
			}
		}
	}
	return ws
}

// attach: 위키에 갈래·훅을 건다.
func (ws *wikiSync) attach() {
	wk := ws.s.wiki
	wk.divert = ws.divert
	wk.divertReplace = ws.divertReplace
	wk.onTouch = ws.touch
	wk.objectsOff = ws.isMirror
	sealExtraKeys = ws.extraSealKeys
}

// ---------- 공통 ----------

func wsID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func fileSum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// safeRel: 프로젝트 폴더 안 상대 경로인가(상대가 보낸 경로는 이것을 지나야 쓴다).
func wsSafeRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") || strings.ContainsRune(rel, 0) {
		return false
	}
	if filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel))) != rel {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." || seg == "." || seg == "" {
			return false
		}
	}
	return !strings.HasSuffix(rel, ".tmp")
}

func (ws *wikiSync) projDir(project string) string { return ws.s.wiki.projectDir(project) }

// manifest: 프로젝트 위키 폴더의 파일 목록(.tmp 뺌, 숨김 폴더 .댓글 포함).
func (ws *wikiSync) manifest(project string) []wsFile {
	top := ws.projDir(project)
	out := []wsFile{}
	tree := ws.s.wiki.tree()
	dir, err := tree.dir(top, false)
	if err != nil {
		return out
	}
	defer dir.Close()
	_ = fs.WalkDir(dir.FS(), ".", func(rel string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() || strings.HasSuffix(rel, ".tmp") {
			return nil
		}
		b, err := tree.read(filepath.Join(top, filepath.FromSlash(rel)))
		if err == nil && len(b) <= wsFileMax {
			out = append(out, wsFile{Path: rel, Size: int64(len(b)), Sum: fileSum(b)})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// projectOfPath: 위키 절대 경로 → (프로젝트 폴더 이름, 상대 경로)
func (ws *wikiSync) projectOfPath(p string) (string, string, bool) {
	rel, err := filepath.Rel(ws.s.wiki.root, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", "", false
	}
	rel = filepath.ToSlash(rel)
	proj, rest, ok := strings.Cut(rel, "/")
	return proj, rest, ok && rest != ""
}

func (ws *wikiSync) saveMasterLocked() {
	b, _ := json.MarshalIndent(ws.mcfg, "", " ")
	_ = writeFileAtomic(ws.mpath, b, 0o600)
}

func (ws *wikiSync) saveWorkerLocked() {
	b, _ := json.MarshalIndent(ws.wcfg, "", " ")
	_ = writeFileAtomic(ws.wpath, b, 0o600)
}

func (ws *wikiSync) saveOutboxLocked() {
	var sb strings.Builder
	for _, op := range ws.outbox {
		b, _ := json.Marshal(op)
		sb.Write(b)
		sb.WriteByte('\n')
	}
	_ = writeFileAtomic(ws.opath, []byte(sb.String()), 0o600)
}

func (ws *wikiSync) localProjects() []string {
	var out []string
	if ws.s.projects == nil {
		return out
	}
	for _, p := range ws.s.projects.List() {
		out = append(out, p.ID)
	}
	sort.Strings(out)
	return out
}

// 받은 JSON 한 통(64KB 상한은 여기서 본다)
// wsDecode: 받은 w.* 메시지를 푼다. 크기를 넘거나 풀지 못하면 버리고, 종류와 까닭만 로그에 남긴다(본문은 남기지 않음).
func wsDecode(t string, raw []byte, v any) bool {
	if len(raw) > wsMsgMax {
		log.Printf("위키 맞추기: %s 메시지 버림(%dB, 상한 넘음)", clip(t, 16), len(raw))
		return false
	}
	if err := json.Unmarshal(raw, v); err != nil {
		var te *json.UnmarshalTypeError
		why := "형식 오류"
		if errors.As(err, &te) {
			why = "칸 " + clip(te.Field, 24) + " 타입 오류"
		}
		log.Printf("위키 맞추기: %s 메시지 버림(%s)", clip(t, 16), why)
		return false
	}
	return true
}

// ---------- 일꾼 쪽: 갈래·할 일 줄 ----------

func (ws *wikiSync) isMirror(project string) bool {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return ws.isMirrorLocked(project)
}

func (ws *wikiSync) isMirrorLocked(project string) bool {
	if ws.wcfg.Master.ID == "" {
		return false
	}
	for _, p := range ws.wcfg.Projects {
		if safeName(p) == safeName(project) {
			return true
		}
	}
	return false
}

func (ws *wikiSync) outboxBytesLocked() int {
	n := 0
	for i := range ws.outbox {
		n += ws.outbox[i].size()
	}
	return n
}

var errOutboxFull = errors.New("outbox full")

// divert: 사본 프로젝트의 쓰기를 할 일로. 이 Mac에도 바로 적용한다.
func (ws *wikiSync) divert(op *wikiOp) (string, error, bool) {
	ws.mu.Lock()
	if !ws.isMirrorLocked(op.Project) {
		ws.mu.Unlock()
		return "", nil, false
	}
	if op.Op != "import" && (len(ws.outbox) >= wsOutboxMaxN || ws.outboxBytesLocked()+op.size() > wsOutboxMaxB) {
		name := ws.wcfg.Master.Name
		ws.mu.Unlock()
		return "", fmt.Errorf("‘%s’ 연결이 끊긴 동안 쌓인 위키 쓰기가 한도(%d개 또는 %dMB)에 닿았습니다. 다시 연결되면 쓸 수 있습니다. 맞추지 않는 프로젝트에는 지금도 쓸 수 있습니다", name, wsOutboxMaxN, wsOutboxMaxB>>20), true
	}
	op.ID, op.At = wsID(), time.Now()
	ws.outbox = append(ws.outbox, *op)
	ws.saveOutboxLocked()
	ws.mu.Unlock()
	t, err := ws.applyLocal(op)
	go ws.flush()
	return t, err, true
}

// applyLocal: 일꾼 사본에 바로 적용(낙관적). 주인 결과가 오면 덮인다.
func (ws *wikiSync) applyLocal(op *wikiOp) (string, error) {
	wk := ws.s.wiki
	switch op.Op {
	case "write":
		return wk.writeNow(op.Project, op.Title, op.Body, op.Author)
	case "rename":
		return wk.renameNow(op.Project, op.Title, op.To)
	case "remove":
		return "", wk.removeNow(op.Project, op.Title)
	case "seal":
		return "", wk.sealNow(op.Project, op.Title, op.Level)
	case "unseal":
		return "", wk.unsealNow(op.Project, op.Title)
	case "comments":
		return "", wk.saveCommentsNow(op.Project, op.Title, op.Comments)
	}
	return "", nil
}

// flush: 할 일 줄 맨 앞부터 하나씩 보낸다(ack을 받아야 다음). 비면 기다리던 w.sync를 보낸다.
func (ws *wikiSync) flush() {
	ws.mu.Lock()
	if ws.conn == nil || ws.sending || time.Now().Before(ws.retryAt) {
		ws.mu.Unlock()
		return
	}
	if len(ws.outbox) == 0 {
		if ws.waitSync {
			ws.waitSync = false
			conn, projects := ws.conn, append([]string(nil), ws.wcfg.Projects...)
			ws.mu.Unlock()
			_ = conn.sendJSON(map[string]any{"t": "w.sync", "projects": projects})
			return
		}
		ws.mu.Unlock()
		return
	}
	op, conn := ws.outbox[0], ws.conn
	ws.sending = true
	ws.mu.Unlock()
	if err := conn.sendJSON(map[string]any{"t": "w.op", "op": op}); err != nil {
		ws.mu.Lock()
		ws.sending = false
		if ws.conn == conn {
			ws.conn = nil // 끊김: 다음 w.hello에서 다시
		}
		ws.mu.Unlock()
	}
}

// ---------- 일꾼 쪽: 받기 ----------

// fromMaster: 주인 Mac 기기(device)에서 온 w.* 메시지.
func (ws *wikiSync) fromMaster(device string, conn wsConn, t string, raw []byte) {
	switch t {
	case "w.hello":
		var m struct {
			Name string `json:"name"`
		}
		if !wsDecode(t, raw, &m) {
			return
		}
		ws.mu.Lock()
		if ws.wcfg.Master.ID != "" && ws.wcfg.Master.ID != device {
			ws.mu.Unlock()
			log.Printf("위키 맞추기: 다른 주인(%s)의 인사 무시", clip(device, 12))
			return
		}
		ws.conn, ws.sending = conn, false
		if m.Name != "" {
			ws.wcfg.Master.Name = clip(m.Name, 60)
		}
		ws.mu.Unlock()
		_ = conn.sendJSON(map[string]any{"t": "w.hello", "v": 1, "projects": ws.localProjects()})
		ws.sendPendingDecline(conn)
		go ws.flush()
	case "w.keyoffer", "w.keynonce", "w.key", "w.keycancel":
		ws.fromMasterKey(device, conn, t, raw)
	case "w.share":
		var m struct {
			Projects []string `json:"projects"`
			Short    string   `json:"short"`
			Name     string   `json:"name"`
		}
		if !wsDecode(t, raw, &m) {
			return
		}
		ws.applyShare(device, conn, m.Projects, m.Short, m.Name)
	case "w.ack":
		var m struct {
			OpID    string `json:"opId"`
			ID      string `json:"id"` // 옛 주인(1.2.0 첫 판)이 보내던 키
			OK      bool   `json:"ok"`
			Code    string `json:"code"`
			RetryIn int    `json:"retryIn"`
			Title   string `json:"title"`
			Rev     string `json:"rev"`    // replace
			By      string `json:"by"`     // replace conflict
			Author  string `json:"author"` // replace ok: 주인이 붙인 author(일꾼 사본도 같게)
		}
		if !wsDecode(t, raw, &m) {
			return
		}
		if m.OpID == "" {
			m.OpID = m.ID
		}
		ws.mu.Lock()
		ws.sending = false
		if len(ws.outbox) > 0 && ws.outbox[0].ID == m.OpID {
			if m.Code == "rate" {
				ws.retryAt = time.Now().Add(time.Duration(max(m.RetryIn, 1)) * time.Second)
				d := time.Until(ws.retryAt)
				ws.mu.Unlock()
				time.AfterFunc(d+10*time.Millisecond, ws.flush)
				return
			}
			op := ws.outbox[0]
			ws.outbox = ws.outbox[1:]
			ws.saveOutboxLocked()
			ws.ackWaiterLocked(op.ID, wsAckRes{OK: m.OK, Code: m.Code, Rev: m.Rev, By: m.By, A: m.Author})
			if !m.OK {
				msg := fmt.Sprintf("%s 적용 못 한 일: %s %s (%s)", time.Now().Format("01-02 15:04"), op.Op, clip(op.Title, 60), m.Code)
				ws.wcfg.Errors = append(ws.wcfg.Errors, msg)
				if len(ws.wcfg.Errors) > 50 {
					ws.wcfg.Errors = ws.wcfg.Errors[len(ws.wcfg.Errors)-50:]
				}
				ws.saveWorkerLocked()
				log.Printf("위키 맞추기: %s", msg)
			}
		}
		ws.mu.Unlock()
		ws.flush()
	case "w.manifest":
		var m struct {
			Project string   `json:"project"`
			Part    int      `json:"part"`
			Parts   int      `json:"parts"`
			Files   []wsFile `json:"files"`
		}
		if !wsDecode(t, raw, &m) || !ws.isMirror(m.Project) {
			return
		}
		ws.mu.Lock()
		if m.Part == 0 {
			ws.mans[m.Project] = nil
		}
		ws.mans[m.Project] = append(ws.mans[m.Project], m.Files...)
		done := m.Part >= m.Parts-1
		files := ws.mans[m.Project]
		if done {
			delete(ws.mans, m.Project)
		}
		ws.mu.Unlock()
		if done {
			ws.reconcile(conn, m.Project, files)
		}
	case "w.doc":
		var m struct {
			Project string `json:"project"`
			Path    string `json:"path"`
			Size    int64  `json:"size"`
			Sum     string `json:"sha256"`
			Part    int    `json:"part"`
			Parts   int    `json:"parts"`
			Data    string `json:"data"`
		}
		if !wsDecode(t, raw, &m) || !ws.isMirror(m.Project) || !wsSafeRel(m.Path) || m.Size > int64(wsFileMax) || m.Parts < 1 || m.Part < 0 || m.Part >= m.Parts {
			return
		}
		data, err := base64.StdEncoding.DecodeString(m.Data)
		if err != nil {
			return
		}
		ws.gotPart(m.Project, m.Path, m.Sum, m.Size, m.Part, m.Parts, data)
	case "w.del":
		var m struct {
			Project string `json:"project"`
			Path    string `json:"path"`
		}
		if !wsDecode(t, raw, &m) || !ws.isMirror(m.Project) || !wsSafeRel(m.Path) {
			return
		}
		ws.removeMirrorFile(m.Project, m.Path)
	}
}

func (ws *wikiSync) applyShare(device string, conn wsConn, projects []string, short, name string) {
	ws.mu.Lock()
	ws.wcfg.Master.ID = device
	if short != "" {
		ws.wcfg.Master.Short = clip(short, 3)
	}
	if name != "" {
		ws.wcfg.Master.Name = clip(name, 60)
	}
	have := map[string]bool{}
	for _, p := range ws.localProjects() {
		have[p] = true
	}
	var keep, added []string
	old := map[string]bool{}
	for _, p := range ws.wcfg.Projects {
		old[p] = true
	}
	for _, p := range projects {
		if !have[p] || p == DefaultID {
			continue // 이 Mac에 없는 프로젝트와 기본 프로젝트는 맞추지 않는다
		}
		keep = append(keep, p)
		if !old[p] {
			added = append(added, p)
		}
	}
	var removed []string
	now := map[string]bool{}
	for _, p := range keep {
		now[p] = true
	}
	for _, p := range ws.wcfg.Projects {
		if !now[p] {
			removed = append(removed, p)
		}
	}
	ws.wcfg.Projects = keep
	ws.saveWorkerLocked()
	ws.conn = conn
	ws.mu.Unlock()
	for _, p := range removed {
		ws.wipeProject(p)
	}
	for _, p := range added {
		ws.importProject(p)
	}
	ws.mu.Lock()
	ws.waitSync = true
	ws.mu.Unlock()
	ws.flush()
}

// importProject: 처음 맞출 때 짝 전 위키를 보관하고, 노트를 주인에게 가져오기 할 일로 보낸다.
func (ws *wikiSync) importProject(project string) {
	ws.mu.Lock()
	done := ws.wcfg.Imported[project]
	master := ws.wcfg.Master.ID
	ws.mu.Unlock()
	if done {
		return
	}
	top := ws.projDir(project)
	if err := backupDir(ws.s.wiki.tree(), top, ws.backupTree(), ws.backupPath(master, project)); err != nil {
		log.Printf("위키 맞추기: %s 보관 실패: %v", project, err)
	}
	wk := ws.s.wiki
	var ops []wikiOp
	for _, n := range wk.list(project) {
		if strings.HasPrefix(n.Title, objectDir+"/") {
			continue // 오브젝트는 주인이 다시 뽑는다
		}
		p := wk.path(project, n.Title)
		doc, _, err := wk.load(p)
		if err != nil {
			continue
		}
		ops = append(ops, wikiOp{ID: wsID(), Op: "import", Project: project, Title: n.Title, Body: stripFront(doc), Level: wk.levelOf(p), Author: frontValue(doc, "author"), At: time.Now()})
	}
	ws.mu.Lock()
	ws.outbox = append(ws.outbox, ops...)
	ws.wcfg.Imported[project] = true
	ws.saveOutboxLocked()
	ws.saveWorkerLocked()
	ws.mu.Unlock()
	log.Printf("위키 맞추기: %s 노트 %d개를 주인에게 가져오기로 보냄", project, len(ops))
}

// stripFront: 머리말(--- … ---) 뒤 본문.
func stripFront(doc string) string {
	if strings.HasPrefix(doc, "---\n") {
		if i := strings.Index(doc[4:], "\n---\n"); i >= 0 {
			return strings.TrimSpace(doc[4+i+5:])
		}
	}
	return strings.TrimSpace(doc)
}

// reconcile: 주인 목록과 사본을 맞춘다(다른 것만 받고, 주인에 없는 사본 파일은 지운다).
func (ws *wikiSync) reconcile(conn wsConn, project string, files []wsFile) {
	want := map[string]wsFile{}
	for _, f := range files {
		if wsSafeRel(f.Path) && f.Size <= int64(wsFileMax) {
			want[f.Path] = f
		}
	}
	have := map[string]wsFile{}
	for _, f := range ws.manifest(project) {
		have[f.Path] = f
	}
	for p := range have {
		if _, ok := want[p]; !ok {
			ws.removeMirrorFile(project, p)
		}
	}
	var need []string
	for p, f := range want {
		if h, ok := have[p]; !ok || h.Sum != f.Sum {
			need = append(need, p)
		}
	}
	sort.Strings(need)
	for i := 0; i < len(need); i += wsGetBatch {
		_ = conn.sendJSON(map[string]any{"t": "w.get", "project": project, "paths": need[i:min(i+wsGetBatch, len(need))]})
	}
}

func (ws *wikiSync) gotPart(project, rel, sum string, size int64, part, parts int, data []byte) {
	key := project + "\x00" + rel
	ws.mu.Lock()
	a := ws.asm[key]
	if a == nil || part == 0 || a.sum != sum {
		a = &wsAsm{project: project, path: rel, sum: sum, size: size, parts: parts, got: map[int][]byte{}}
		ws.asm[key] = a
	}
	a.got[part] = data
	if len(a.got) < a.parts {
		ws.mu.Unlock()
		return
	}
	delete(ws.asm, key)
	ws.mu.Unlock()
	var buf []byte
	for i := 0; i < a.parts; i++ {
		b, ok := a.got[i]
		if !ok {
			return // 조각이 빠짐: 버리고 다음 맞추기에서 다시
		}
		buf = append(buf, b...)
	}
	if int64(len(buf)) != a.size || fileSum(buf) != a.sum {
		log.Printf("위키 맞추기: %s/%s 받은 파일이 맞지 않아 버림", clip(project, 30), clip(rel, 60))
		return
	}
	ws.writeMirrorFile(project, rel, buf)
}

func (ws *wikiSync) writeMirrorFile(project, rel string, b []byte) {
	wk := ws.s.wiki
	top := ws.projDir(project)
	p := filepath.Join(top, filepath.FromSlash(rel))
	if !strings.HasPrefix(p, top+string(os.PathSeparator)) {
		return
	}
	wk.mu.Lock()
	defer wk.mu.Unlock()
	_ = wk.tree().write(p, b)
}

func (ws *wikiSync) removeMirrorFile(project, rel string) {
	wk := ws.s.wiki
	top := ws.projDir(project)
	p := filepath.Join(top, filepath.FromSlash(rel))
	if !strings.HasPrefix(p, top+string(os.PathSeparator)) {
		return
	}
	wk.mu.Lock()
	defer wk.mu.Unlock()
	if wk.tree().remove(p) == nil {
		wk.pruneDirs(project, filepath.Dir(p))
	}
}

// ---------- 일꾼 쪽: 보관·지우기 ----------

func (ws *wikiSync) backupPath(master, project string) string {
	return filepath.Join(ws.s.state, "wiki-before-peer", safeName(master), safeName(project)+".tar")
}

func (ws *wikiSync) backupTree() localTree {
	return localTree{base: ws.s.state, root: filepath.Join(ws.s.state, "wiki-before-peer")}
}

// backupDir: 짝 맺기 전 위키를 보관한다. 기존 보관본은 그대로 둔다.
func backupDir(wiki localTree, path string, backup localTree, out string) error {
	source, err := wiki.dir(path, false)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer source.Close()
	parent, err := backup.parent(out, true)
	if err != nil {
		return err
	}
	defer parent.Close()
	name := filepath.Base(out)
	if info, err := parent.Lstat(name); err == nil {
		if !info.Mode().IsRegular() {
			return errLocalPath
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp := ".railpunch-" + randHex(16) + ".tmp"
	f, err := parent.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer parent.Remove(tmp)
	tw := tar.NewWriter(f)
	werr := fs.WalkDir(source.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() || strings.HasSuffix(rel, ".tmp") {
			return nil
		}
		data, err := wiki.read(filepath.Join(path, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: rel, Mode: 0o600, Size: int64(len(data)), ModTime: time.Now()}); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err := errors.Join(werr, tw.Close(), f.Close()); err != nil {
		return err
	}
	return parent.Rename(tmp, name)
}

// restoreDir: 사본을 비우고 짝 맺기 전 보관본을 복원한다.
func restoreDir(backup localTree, tarPath string, wiki localTree, path string) error {
	var input *os.File
	if parent, err := backup.parent(tarPath, false); err == nil {
		input, _, err = localRegular(parent, filepath.Base(tarPath))
		parent.Close()
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if input != nil {
		defer input.Close()
	}
	if dir, err := wiki.parent(path, false); err == nil {
		name := filepath.Base(path)
		info, err := dir.Lstat(name)
		if err == nil && !info.IsDir() {
			dir.Close()
			return errLocalPath
		}
		if err == nil || os.IsNotExist(err) {
			err = dir.RemoveAll(name)
		}
		dir.Close()
		if err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if input == nil {
		return nil
	}
	tr := tar.NewReader(input)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if (h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA) || !wsSafeRel(h.Name) || h.Size > int64(wsFileMax) {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, int64(wsFileMax)))
		if err != nil {
			return err
		}
		if err := wiki.write(filepath.Join(path, filepath.FromSlash(h.Name)), b); err != nil {
			return err
		}
	}
}

// wipeProject: 그 프로젝트 사본을 지우고 짝 전 위키로 되돌린다(할 일 줄의 그 프로젝트 몫도 뺀다).
func (ws *wikiSync) wipeProject(project string) {
	ws.mu.Lock()
	master := ws.wcfg.Master.ID
	keep := ws.outbox[:0]
	for _, op := range ws.outbox {
		if safeName(op.Project) != safeName(project) {
			keep = append(keep, op)
		}
	}
	ws.outbox = keep
	delete(ws.wcfg.Imported, project)
	ws.saveOutboxLocked()
	ws.saveWorkerLocked()
	ws.mu.Unlock()
	bp := ws.backupPath(master, project)
	ws.s.wiki.mu.Lock()
	err := restoreDir(ws.backupTree(), bp, ws.s.wiki.tree(), ws.projDir(project))
	ws.s.wiki.mu.Unlock()
	if err != nil {
		log.Printf("위키 맞추기: %s 되돌리기 실패: %v", project, err)
		return
	}
	_ = ws.backupTree().remove(bp)
	log.Printf("위키 맞추기: %s 사본을 지우고 짝 전 위키로 되돌림", project)
}

// ---------- 주인 쪽 ----------

// fromWorker: 일꾼 Mac(id)에서 온 w.* 메시지.
func (ws *wikiSync) fromWorker(id string, conn wsConn, t string, raw []byte) {
	ws.mu.Lock()
	p := ws.peers[id]
	if p == nil {
		p = &wsPeer{id: id, synced: map[string]bool{}, seen: map[string]bool{}}
		ws.peers[id] = p
	}
	p.conn = conn
	ws.mu.Unlock()
	switch t {
	case "w.hello":
		var m struct {
			Projects []string `json:"projects"`
		}
		if !wsDecode(t, raw, &m) {
			return
		}
		ws.mu.Lock()
		p.projects = m.Projects
		p.synced = map[string]bool{}
		ws.mu.Unlock()
		ws.sendShare(id)
	case "w.op":
		var m struct {
			Op wikiOp `json:"op"`
		}
		if !wsDecode(t, raw, &m) || m.Op.ID == "" {
			return
		}
		ack := ws.applyFromWorker(p, &m.Op)
		ack["t"] = "w.ack"
		ack["opId"] = m.Op.ID // 맨 위 "id"는 rtcMsg·linkMsg의 id(int64)와 부딪혀 받는 쪽 봉투에서 버려진다(12/8 실기)
		_ = conn.sendJSON(ack)
	case "w.sync":
		var m struct {
			Projects []string `json:"projects"`
		}
		if !wsDecode(t, raw, &m) {
			return
		}
		for _, proj := range m.Projects {
			if !ws.shares(id, proj) {
				continue
			}
			files := ws.manifest(proj)
			parts := max(1, (len(files)+wsManifestPage-1)/wsManifestPage)
			for i := 0; i < parts; i++ {
				_ = conn.sendJSON(map[string]any{"t": "w.manifest", "project": proj, "part": i, "parts": parts, "files": files[i*wsManifestPage : min((i+1)*wsManifestPage, len(files))]})
			}
			ws.mu.Lock()
			p.synced[safeName(proj)] = true
			ws.mu.Unlock()
		}
	case "w.get":
		var m struct {
			Project string   `json:"project"`
			Paths   []string `json:"paths"`
		}
		if !wsDecode(t, raw, &m) || !ws.shares(id, m.Project) || len(m.Paths) > wsGetBatch {
			return
		}
		for _, rel := range m.Paths {
			if wsSafeRel(rel) {
				ws.sendFile(conn, m.Project, rel)
			}
		}
	case "w.keyreq", "w.keydecline", "w.keyok":
		ws.fromWorkerKey(id, conn, t, raw)
	case "w.wiped":
		ws.mu.Lock()
		if c := ws.mcfg.Workers[id]; c != nil {
			c.Wiped = time.Now()
			ws.saveMasterLocked()
		}
		ws.mu.Unlock()
	}
}

// shares: 이 일꾼과 그 프로젝트를 맞추는가(주인이 켰고 고른 것, 일꾼도 가짐).
func (ws *wikiSync) shares(id, project string) bool {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return ws.sharesLocked(id, project)
}

func (ws *wikiSync) sharesLocked(id, project string) bool {
	c := ws.mcfg.Workers[id]
	if c == nil || !c.On || project == DefaultID {
		return false
	}
	for _, p := range c.Projects {
		if safeName(p) == safeName(project) {
			return true
		}
	}
	return false
}

func (ws *wikiSync) sendShare(id string) {
	ws.mu.Lock()
	p, c := ws.peers[id], ws.mcfg.Workers[id]
	if p == nil || p.conn == nil {
		ws.mu.Unlock()
		return
	}
	var projects []string
	if c != nil && c.On {
		has := map[string]bool{}
		for _, x := range p.projects {
			has[x] = true
		}
		for _, x := range c.Projects {
			if has[x] {
				projects = append(projects, x)
			}
		}
	}
	conn := p.conn
	ws.mu.Unlock()
	if projects == nil {
		projects = []string{}
	}
	_ = conn.sendJSON(map[string]any{"t": "w.share", "projects": projects, "short": ws.workerShort(id), "name": ws.s.ownerName()})
}

func (ws *wikiSync) workerShort(id string) string {
	if ws.s.macs != nil {
		ws.s.macs.mu.Lock()
		defer ws.s.macs.mu.Unlock()
		for _, r := range ws.s.macs.recs {
			if r.ID == id && r.Short != "" {
				return r.Short
			}
		}
	}
	return "M2"
}

// applyFromWorker: 받기 상한 → 한 번만 → 평소 함수로 적용.
func (ws *wikiSync) applyFromWorker(p *wsPeer, op *wikiOp) map[string]any {
	ws.mu.Lock()
	if p.seen[op.ID] {
		ws.mu.Unlock()
		return map[string]any{"ok": true, "dup": true}
	}
	now := time.Now()
	if now.Sub(p.rateAt) >= time.Minute {
		p.rateAt, p.rateN, p.rateB, p.rateIB = now, 0, 0, 0
	}
	sz := op.size()
	if op.Op == "import" {
		if p.rateIB+sz > wsRateImportB {
			retry := int(time.Minute-now.Sub(p.rateAt))/int(time.Second) + 1
			ws.mu.Unlock()
			return map[string]any{"ok": false, "code": "rate", "retryIn": retry}
		}
		p.rateIB += sz
	} else {
		if p.rateN+1 > wsRateN || p.rateB+sz > wsRateB {
			retry := int(time.Minute-now.Sub(p.rateAt))/int(time.Second) + 1
			ws.mu.Unlock()
			return map[string]any{"ok": false, "code": "rate", "retryIn": retry}
		}
		p.rateN++
		p.rateB += sz
	}
	if !ws.sharesLocked(p.id, op.Project) {
		ws.mu.Unlock()
		return map[string]any{"ok": false, "code": "not-shared"}
	}
	p.seen[op.ID] = true
	p.seenQ = append(p.seenQ, op.ID)
	if len(p.seenQ) > wsSeenMax {
		delete(p.seen, p.seenQ[0])
		p.seenQ = p.seenQ[1:]
	}
	ws.mu.Unlock()
	short := ws.workerShort(p.id)
	author := short
	if op.Author != "" {
		author = short + " · " + clip(op.Author, 60)
	}
	wk := ws.s.wiki
	exists := func(title string) bool { _, err := wk.tree().stat(wk.path(op.Project, title)); return err == nil }
	switch op.Op {
	case "replace":
		return applyReplace(wk, op, author)
	case "write":
		t, err := wk.writeNow(op.Project, op.Title, op.Body, author)
		if err != nil {
			return map[string]any{"ok": false, "code": "error"}
		}
		return map[string]any{"ok": true, "title": t}
	case "import":
		body := op.Body
		if body == "" {
			body = "(빈 노트)"
		}
		if len(body) > 20000 {
			body = body[:20000]
		}
		t, err := wk.writeNow(op.Project, op.Title, body, short+"에서 가져옴")
		if err != nil {
			return map[string]any{"ok": false, "code": "error"}
		}
		if op.Level != "" {
			_ = wk.sealNow(op.Project, t, op.Level)
		}
		return map[string]any{"ok": true, "title": t}
	case "rename":
		if !exists(op.Title) {
			return map[string]any{"ok": false, "code": "gone"}
		}
		t, err := wk.renameNow(op.Project, op.Title, op.To)
		if err != nil {
			return map[string]any{"ok": false, "code": "exists"}
		}
		return map[string]any{"ok": true, "title": t}
	case "remove":
		if !exists(op.Title) {
			return map[string]any{"ok": false, "code": "gone"}
		}
		_ = wk.removeNow(op.Project, op.Title)
		return map[string]any{"ok": true}
	case "seal", "unseal":
		if !exists(op.Title) {
			return map[string]any{"ok": false, "code": "gone"}
		}
		if op.Op == "seal" {
			_ = wk.sealNow(op.Project, op.Title, op.Level)
		} else {
			_ = wk.unsealNow(op.Project, op.Title)
		}
		return map[string]any{"ok": true}
	case "comments":
		if !exists(op.Title) {
			return map[string]any{"ok": false, "code": "gone"}
		}
		wk.mu.Lock()
		defer wk.mu.Unlock()
		cur := wk.comments(op.Project, op.Title)
		prev := map[string]bool{}
		for _, c := range op.Prev {
			prev[c.ID] = true
		}
		next := map[string]WikiComment{}
		for _, c := range op.Comments {
			next[c.ID] = c
		}
		var out []WikiComment
		have := map[string]bool{}
		for _, c := range cur { // 일꾼이 지운 것(prev에 있고 next에 없음)만 뺀다
			if prev[c.ID] {
				if _, ok := next[c.ID]; !ok {
					continue
				}
			}
			out = append(out, c)
			have[c.ID] = true
		}
		for _, c := range op.Comments { // 일꾼이 더한 것
			if !prev[c.ID] && !have[c.ID] && len(c.Text) <= 4000 {
				c.Author = clip(short+" · "+c.Author, 80)
				out = append(out, c)
			}
		}
		if out == nil {
			out = []WikiComment{}
		}
		_ = wk.saveCommentsNow(op.Project, op.Title, out)
		return map[string]any{"ok": true}
	}
	return map[string]any{"ok": false, "code": "unknown"}
}

// sendFile: 파일 하나를 48KB 조각으로.
func (ws *wikiSync) sendFile(conn wsConn, project, rel string) {
	top := ws.projDir(project)
	p := filepath.Join(top, filepath.FromSlash(rel))
	if !strings.HasPrefix(p, top+string(os.PathSeparator)) {
		return
	}
	b, err := ws.s.wiki.tree().read(p)
	if err != nil {
		if os.IsNotExist(err) {
			_ = conn.sendJSON(map[string]any{"t": "w.del", "project": project, "path": rel})
		}
		return
	}
	if len(b) > wsFileMax {
		log.Printf("위키 맞추기: %s/%s 너무 커서 맞추지 않음(%dMB)", clip(project, 30), clip(rel, 60), len(b)>>20)
		return
	}
	sum := fileSum(b)
	parts := max(1, (len(b)+wsChunk-1)/wsChunk)
	for i := 0; i < parts; i++ {
		chunk := b[i*wsChunk : min((i+1)*wsChunk, len(b))]
		if err := conn.sendJSON(map[string]any{"t": "w.doc", "project": project, "path": rel, "size": len(b), "sha256": sum, "part": i, "parts": parts, "data": base64.StdEncoding.EncodeToString(chunk)}); err != nil {
			return
		}
	}
}

// touch: 주인 위키 파일이 바뀜 → 모아서 맞추는 일꾼들에게 민다.
func (ws *wikiSync) touch(p string) {
	if strings.HasSuffix(p, ".tmp") {
		return
	}
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if len(ws.mcfg.Workers) == 0 {
		return
	}
	ws.dirty[p] = true
	if ws.timer == nil {
		ws.timer = time.AfterFunc(wsPushDelay, ws.push)
	}
}

func (ws *wikiSync) push() {
	ws.mu.Lock()
	dirty := ws.dirty
	ws.dirty, ws.timer = map[string]bool{}, nil
	type target struct {
		conn wsConn
		id   string
	}
	var targets []target
	for id, p := range ws.peers {
		if p.conn != nil {
			targets = append(targets, target{p.conn, id})
		}
	}
	ws.mu.Unlock()
	paths := make([]string, 0, len(dirty))
	for p := range dirty {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, abs := range paths {
		proj, rel, ok := ws.projectOfPath(abs)
		if !ok || !wsSafeRel(rel) {
			continue
		}
		for _, t := range targets {
			ws.mu.Lock()
			pp := ws.peers[t.id]
			ok := ws.sharesLocked(t.id, proj) && pp != nil && pp.synced[proj]
			ws.mu.Unlock()
			if ok {
				ws.sendFile(t.conn, proj, rel)
			}
		}
	}
}

// ---------- 연결(주인 쪽 3초마다 새 연결 보기) ----------

type wsLinkConn struct{ l *macLink }

func (c wsLinkConn) sendJSON(v any) error {
	b, _ := json.Marshal(v)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return c.l.sendWait(ctx, b)
}

type wsRTCConn struct{ c *rtcConn }

func (c wsRTCConn) sendJSON(v any) error {
	b, _ := json.Marshal(v)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return c.c.sendWait(ctx, b)
}

// unpairWorker: 일꾼 쪽 짝 끊김(주인 기기가 기기 표에서 사라짐). 사본·열쇠·할 일 줄을 지우고 짝 전 위키로 되돌린다.
func (ws *wikiSync) unpairWorker() {
	ws.mu.Lock()
	master, projects := ws.wcfg.Master.ID, append([]string(nil), ws.wcfg.Projects...)
	ws.mu.Unlock()
	if master == "" {
		return
	}
	for _, p := range projects {
		ws.wipeProject(p)
	}
	dropPeerKey(ws.s.state, master)
	ws.mu.Lock()
	ws.outbox, ws.conn, ws.peerKeys = nil, nil, nil
	ws.dropKeyWLocked()
	ws.wcfg = wsWorkerCfg{Imported: map[string]bool{}}
	ws.saveOutboxLocked()
	ws.saveWorkerLocked()
	ws.mu.Unlock()
	_ = os.RemoveAll(filepath.Join(ws.s.state, "wiki-before-peer", safeName(master)))
	log.Printf("위키 맞추기: 주인 Mac과 짝이 끊겨 사본·열쇠·할 일 줄을 지움")
}

// workerLoop: 주인 기기가 이 Mac 기기 표에서 사라졌는지 10초마다 본다(주인이 빼기 또는 이 Mac이 지움).
func (ws *wikiSync) workerLoop() {
	for {
		time.Sleep(10 * time.Second)
		ws.mu.Lock()
		master := ws.wcfg.Master.ID
		ws.mu.Unlock()
		if master != "" && ws.s.rtc != nil && ws.s.rtc.kindOf(master) == "" {
			ws.unpairWorker()
		}
	}
}

// masterLoop: 켠 일꾼의 연결이 새로 열렸고 wiki1을 알면 인사한다(그 뒤는 일꾼이 끌고 간다).
// 일꾼이 Mac 목록에서 빠지면 그 일꾼 설정·열쇠 기록도 지운다.
func (ws *wikiSync) masterLoop() {
	for {
		time.Sleep(wsPollEvery)
		h := ws.s.macs
		if h == nil {
			continue
		}
		h.mu.Lock()
		known := map[string]bool{}
		for _, r := range h.recs {
			known[r.ID] = true
		}
		h.mu.Unlock()
		ws.mu.Lock()
		for id := range ws.mcfg.Workers {
			if !known[id] {
				delete(ws.mcfg.Workers, id)
				delete(ws.peers, id)
				delete(ws.keysM, id)
				ws.saveMasterLocked()
			}
		}
		ws.mu.Unlock()
		ws.mu.Lock()
		var ids []string
		for id, c := range ws.mcfg.Workers {
			if c.On {
				ids = append(ids, id)
			}
		}
		ws.mu.Unlock()
		for _, id := range ids {
			h.mu.Lock()
			l := h.links[id]
			h.mu.Unlock()
			if l == nil {
				continue
			}
			l.mu.Lock()
			online, key := l.state == linkOnline, any(l.closed)
			l.mu.Unlock()
			ws.mu.Lock()
			p := ws.peers[id]
			if !online {
				if p != nil {
					p.conn, p.connKey = nil, nil
				}
				ws.mu.Unlock()
				continue
			}
			if p != nil && p.connKey == key {
				ws.mu.Unlock()
				continue
			}
			if !l.hasCap("wiki1") {
				ws.mu.Unlock()
				continue
			}
			if p == nil {
				p = &wsPeer{id: id, synced: map[string]bool{}, seen: map[string]bool{}}
				ws.peers[id] = p
			}
			p.conn, p.connKey, p.synced = wsLinkConn{l}, key, map[string]bool{}
			conn := p.conn
			ws.mu.Unlock()
			_ = conn.sendJSON(map[string]any{"t": "w.hello", "v": 1, "name": ws.s.ownerName(), "projects": ws.localProjects()})
		}
	}
}

// startWikiSync: multiMac일 때만(main.go). 받는 곳·caps를 걸고 주인 쪽 연결 보기를 돌린다.
func (s *Server) startWikiSync() {
	ws := newWikiSync(s)
	s.wsync = ws
	ws.attach()
	if s.rtc != nil {
		caps := []string{"wiki1", "git1"}
		s.rtc.peerCaps.Store(&caps)
		f := func(c *rtcConn, t string, raw []byte) {
			if strings.HasPrefix(t, "w.") {
				ws.fromMaster(c.device, wsRTCConn{c}, t, raw)
			}
		}
		s.rtc.peerMsg.Store(&f)
		go ws.workerLoop()
	}
	if s.macs != nil {
		f := func(l *macLink, t string, raw []byte) {
			if strings.HasPrefix(t, "w.") {
				ws.fromWorker(l.id, wsLinkConn{l}, t, raw)
			} else if t == "g.done" {
				s.gitFromWorker(l.id, raw) // gitsync.go
			}
		}
		s.macs.peerMsg.Store(&f)
		go ws.masterLoop()
	}
}

// ---------- API ----------

// GET·PUT /api/macs/{id}/wiki (주인 Mac 화면만)
func (s *Server) macWiki(w http.ResponseWriter, r *http.Request) {
	if !onlyMacScreen(w, r) || s.wsync == nil {
		if s.wsync == nil {
			http.Error(w, "없음", 404)
		}
		return
	}
	ws, id := s.wsync, r.PathValue("id")
	if r.Method == http.MethodPut {
		var in struct {
			On       bool     `json:"on"`
			Projects []string `json:"projects"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			http.Error(w, "본문이 올바르지 않습니다", 400)
			return
		}
		ws.mu.Lock()
		c := ws.mcfg.Workers[id]
		if c == nil {
			c = &wsWorkerSet{}
			ws.mcfg.Workers[id] = c
		}
		c.On, c.Projects = in.On, nil
		for _, p := range in.Projects {
			if p != "" && p != DefaultID && len(c.Projects) < 200 { // 기본 프로젝트는 Mac마다 따로(설계 1절)
				c.Projects = append(c.Projects, clip(p, 80))
			}
		}
		ws.saveMasterLocked()
		ws.mu.Unlock()
		ws.sendShare(id)
	}
	writeJSON(w, ws.masterView(id))
}

func (ws *wikiSync) masterView(id string) map[string]any {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	c := ws.mcfg.Workers[id]
	p := ws.peers[id]
	state, on := "off", c != nil && c.On
	shared := map[string]bool{}
	if c != nil {
		for _, x := range c.Projects {
			shared[x] = true
		}
	}
	workerHas := map[string]bool{}
	if p != nil {
		for _, x := range p.projects {
			workerHas[x] = true
		}
	}
	if on {
		state = "offline"
		if p != nil && p.conn != nil {
			state = "syncing"
			if len(p.synced) > 0 {
				state = "ok"
			}
		}
	}
	projects := []map[string]any{}
	if ws.s.projects != nil {
		for _, pr := range ws.s.projects.List() {
			if p != nil && !workerHas[pr.ID] {
				continue // 일꾼에 없는 프로젝트는 고를 수 없다(일꾼 목록을 아직 모르면 다 보인다)
			}
			projects = append(projects, map[string]any{"id": pr.ID, "name": pr.Name, "shared": shared[pr.ID], "synced": p != nil && p.synced[safeName(pr.ID)]})
		}
	}
	var wiped any
	if c != nil && !c.Wiped.IsZero() {
		wiped = map[string]any{"at": c.Wiped}
	}
	available := false
	if ws.s.macs != nil {
		ws.s.macs.mu.Lock()
		l := ws.s.macs.links[id]
		ws.s.macs.mu.Unlock()
		available = l != nil && l.hasCap("wiki1")
	}
	return map[string]any{"available": available, "on": on, "state": state, "projects": projects, "wiped": wiped, "key": ws.keyViewM(id)}
}

// GET /api/peer/wiki (일꾼 Mac 화면만)
func (s *Server) peerWiki(w http.ResponseWriter, r *http.Request) {
	if !onlyMacScreen(w, r) || s.wsync == nil {
		if s.wsync == nil {
			http.Error(w, "없음", 404)
		}
		return
	}
	ws := s.wsync
	ws.mu.Lock()
	defer ws.mu.Unlock()
	var master any
	if ws.wcfg.Master.ID != "" {
		master = map[string]any{"name": ws.wcfg.Master.Name, "short": ws.wcfg.Master.Short}
	}
	state := "off"
	if ws.wcfg.Master.ID != "" && len(ws.wcfg.Projects) > 0 {
		state = "offline"
		if ws.conn != nil {
			state = "ok"
		}
	}
	var backups []string
	if ents, err := os.ReadDir(filepath.Join(ws.s.state, "wiki-before-peer", safeName(ws.wcfg.Master.ID))); err == nil && ws.wcfg.Master.ID != "" {
		for _, e := range ents {
			backups = append(backups, strings.TrimSuffix(e.Name(), ".tar"))
		}
	}
	writeJSON(w, map[string]any{
		"master": master, "state": state, "projects": ws.wcfg.Projects,
		"outbox": map[string]any{"n": len(ws.outbox), "bytes": ws.outboxBytesLocked(), "max": map[string]any{"n": wsOutboxMaxN, "bytes": wsOutboxMaxB}},
		"backup": map[string]any{"projects": backups}, "errors": ws.wcfg.Errors, "key": ws.keyViewW(),
	})
}
