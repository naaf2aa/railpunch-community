package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 두 서버(주인 M1, 일꾼 W1)를 한 프로세스에서 맞물려 위키 맞추기를 시험한다. 길은 순서를 지키는 비동기 관.
type wsPipe struct {
	ch   chan []byte
	down atomic.Bool
	n    atomic.Int64
}

// wireLinkMsg: peerclient.go 주인 받는 곳(macLink)이 먼저 푸는 봉투와 같은 칸·타입(바뀌면 같이 고칠 것).
type wireLinkMsg struct {
	T      string          `json:"t"`
	ID     int64           `json:"id"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
	S      string          `json:"s"`
	Owner  json.RawMessage `json:"owner"`
	You    bool            `json:"you"`
	TS     float64         `json:"ts"`
	Name   string          `json:"name"`
	Caps   []string        `json:"caps"`
}

// wireErrs: 실제 봉투(일꾼 rtc.go rtcMsg, 주인 peerclient.go)로 풀리지 않은 메시지. 12/8 실기에서 w.ack 맨 위 "id"(문자열)가
// rtcMsg.id(int64)와 부딪혀 조용히 버려졌다. 파이프는 봉투를 건너뛰므로 여기서 같은 디코딩을 거친다.
var wireErrs atomic.Int64

func wireCheck(b []byte) {
	var a rtcMsg
	var l wireLinkMsg
	if json.Unmarshal(b, &a) != nil || json.Unmarshal(b, &l) != nil {
		wireErrs.Add(1)
		var m struct {
			T string `json:"t"`
		}
		_ = json.Unmarshal(b, &m)
		println("봉투로 풀리지 않는 메시지:", m.T)
	}
}

func newWSPipe(deliver func(t string, raw []byte)) *wsPipe {
	p := &wsPipe{ch: make(chan []byte, 4096)}
	go func() {
		for b := range p.ch {
			wireCheck(b)
			var m struct {
				T string `json:"t"`
			}
			_ = json.Unmarshal(b, &m)
			deliver(m.T, b)
			p.n.Add(-1)
		}
	}()
	return p
}

func (p *wsPipe) sendJSON(v any) error {
	if p.down.Load() {
		return errors.New("끊김")
	}
	b, _ := json.Marshal(v)
	p.n.Add(1)
	p.ch <- b
	return nil
}

func wsTestServer(t *testing.T) *Server {
	t.Helper()
	st := t.TempDir()
	before := wireErrs.Load()
	t.Cleanup(func() {
		if n := wireErrs.Load() - before; n != 0 {
			t.Errorf("실제 봉투(rtcMsg·주인 msg)로 풀리지 않는 메시지 %d개(-v로 종류를 봄)", n)
		}
	})
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	s.projects.mu.Lock()
	s.projects.list = append(s.projects.list, Project{ID: "crm", Name: "crm", Letter: "C", Dir: t.TempDir()})
	s.projects.mu.Unlock()
	return s
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("기다려도 안 됨: %s", what)
}

func noteBody(wk *Wiki, project, title string) string {
	doc, _, err := wk.load(wk.path(project, title))
	if err != nil {
		return ""
	}
	return doc
}

func TestWikiSyncTwoMacs(t *testing.T) {
	useKeychain, sealKey = false, nil
	oldDelay := wsPushDelay
	wsPushDelay = 20 * time.Millisecond
	defer func() { wsPushDelay = oldDelay }()

	m, w := wsTestServer(t), wsTestServer(t)
	// 짝 전: 일꾼에 이미 노트가 있고, 주인에도 있다. 기본 프로젝트 노트는 맞추지 않는다
	if _, err := w.wiki.write("crm", "일꾼 옛 노트", "짝 전 내용", "나"); err != nil {
		t.Fatal(err)
	}
	_, _ = w.wiki.write(DefaultID, "일꾼 기본 노트", "기본", "나")
	_, _ = m.wiki.write("crm", "주인 노트", "주인 내용", "주인")
	_, _ = m.wiki.write(DefaultID, "주인 기본 노트", "기본", "주인")

	mws, wws := newWikiSync(m), newWikiSync(w)
	m.wsync, w.wsync = mws, wws
	mws.attach()
	wws.attach()
	mws.mcfg.Workers["W1"] = &wsWorkerSet{On: true, Projects: []string{"crm", DefaultID}}

	var toW, toM *wsPipe
	toM = newWSPipe(func(t string, raw []byte) { mws.fromWorker("W1", toW, t, raw) })
	toW = newWSPipe(func(t string, raw []byte) { wws.fromMaster("M1", toM, t, raw) })
	hello := func() { _ = toW.sendJSON(map[string]any{"t": "w.hello", "v": 1, "name": "주인 Mac"}) }
	hello()

	// 처음 맞추기: 일꾼 옛 노트는 주인에게 가져오기로, 주인 노트는 일꾼 사본으로. 기본 프로젝트는 서로 안 감
	waitFor(t, "주인이 일꾼 옛 노트를 가져옴", func() bool { return strings.Contains(noteBody(m.wiki, "crm", "일꾼 옛 노트"), "짝 전 내용") })
	waitFor(t, "일꾼 사본에 주인 노트", func() bool { return strings.Contains(noteBody(w.wiki, "crm", "주인 노트"), "주인 내용") })
	if !strings.Contains(noteBody(m.wiki, "crm", "일꾼 옛 노트"), "M2에서 가져옴") {
		t.Fatalf("가져오기 글쓴이: %s", noteBody(m.wiki, "crm", "일꾼 옛 노트"))
	}
	if noteBody(m.wiki, DefaultID, "일꾼 기본 노트") != "" || noteBody(w.wiki, DefaultID, "주인 기본 노트") != "" {
		t.Fatal("기본 프로젝트가 맞춰짐")
	}
	if !wws.isMirror("crm") || wws.isMirror(DefaultID) {
		t.Fatal("사본 프로젝트 판단이 틀림")
	}

	// 일꾼 쓰기 → 주인이 씀(글쓴이 앞에 일꾼 짧은 이름) → 결과가 일꾼 사본으로
	if _, err := w.wiki.write("crm", "일꾼 새 글", "새 내용", "세션 W-01"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "주인에 일꾼 새 글", func() bool { return strings.Contains(noteBody(m.wiki, "crm", "일꾼 새 글"), "M2 · 세션 W-01") })
	waitFor(t, "일꾼 사본이 주인 결과와 같음", func() bool {
		return noteBody(w.wiki, "crm", "일꾼 새 글") == noteBody(m.wiki, "crm", "일꾼 새 글")
	})

	// 주인 쓰기 → 일꾼에 밀림
	_, _ = m.wiki.write("crm", "주인 새 글", "밀기", "주인")
	waitFor(t, "주인 새 글이 일꾼에", func() bool { return strings.Contains(noteBody(w.wiki, "crm", "주인 새 글"), "밀기") })
	// 주인 지우기 → 일꾼에서도 지워짐
	_ = m.wiki.remove("crm", "주인 새 글")
	waitFor(t, "주인 지우기가 일꾼에", func() bool { return noteBody(w.wiki, "crm", "주인 새 글") == "" })

	// 끊긴 동안 일꾼이 쓴 것은 줄에 쌓였다가, 다시 붙으면 맞추기보다 먼저 주인에게 간다
	toW.down.Store(true)
	toM.down.Store(true)
	wws.mu.Lock()
	wws.conn = nil
	wws.mu.Unlock()
	_, _ = w.wiki.write("crm", "끊긴 동안 1", "하나", "나")
	_, _ = w.wiki.write("crm", "끊긴 동안 2", "둘", "나")
	wws.mu.Lock()
	n := len(wws.outbox)
	wws.mu.Unlock()
	if n != 2 || noteBody(w.wiki, "crm", "끊긴 동안 1") == "" {
		t.Fatalf("끊긴 동안 줄 %d개, 사본 바로 반영 안 됨", n)
	}
	toW.down.Store(false)
	toM.down.Store(false)
	hello()
	waitFor(t, "다시 붙어 주인에 반영", func() bool {
		return noteBody(m.wiki, "crm", "끊긴 동안 1") != "" && noteBody(m.wiki, "crm", "끊긴 동안 2") != ""
	})
	waitFor(t, "줄이 빔", func() bool { wws.mu.Lock(); defer wws.mu.Unlock(); return len(wws.outbox) == 0 })
	waitFor(t, "사본 맞추기 뒤에도 남음", func() bool { return noteBody(w.wiki, "crm", "끊긴 동안 1") != "" })

	// 상대가 보낸 이상한 경로는 쓰지 않는다
	for _, bad := range []string{"../밖.md", "/abs.md", "a/../../b.md", "x.md.tmp"} {
		raw, _ := json.Marshal(map[string]any{"t": "w.doc", "project": "crm", "path": bad, "size": 1, "sha256": fileSum([]byte("x")), "part": 0, "parts": 1, "data": "eA=="})
		wws.fromMaster("M1", toM, "w.doc", raw)
	}
	if _, err := os.Stat(w.wiki.projectDir("crm") + "/../밖.md"); err == nil {
		t.Fatal("경로 탈출")
	}
	// 64KB 넘는 메시지는 버린다
	big := []byte(`{"t":"w.del","project":"crm","path":"` + strings.Repeat("a", wsMsgMax) + `"}`)
	wws.fromMaster("M1", toM, "w.del", big)

	// 맞추기 끄기 → 일꾼 사본을 지우고 짝 전 위키로 되돌림(짝 전 노트만, 짝 뒤 쓴 것과 주인 노트는 없음)
	mws.mu.Lock()
	mws.mcfg.Workers["W1"].Projects = nil
	mws.mu.Unlock()
	mws.sendShare("W1")
	waitFor(t, "일꾼 되돌림", func() bool { return noteBody(w.wiki, "crm", "주인 노트") == "" })
	if !strings.Contains(noteBody(w.wiki, "crm", "일꾼 옛 노트"), "짝 전 내용") || noteBody(w.wiki, "crm", "일꾼 새 글") != "" {
		t.Fatal("짝 전 상태로 돌아가지 않음")
	}
	if wws.isMirror("crm") {
		t.Fatal("끈 뒤에도 사본")
	}
	// 끈 뒤 일꾼 쓰기는 다시 이 Mac에만
	_, _ = w.wiki.write("crm", "끈 뒤 글", "로컬", "나")
	time.Sleep(50 * time.Millisecond)
	if noteBody(m.wiki, "crm", "끈 뒤 글") != "" {
		t.Fatal("끈 뒤 쓰기가 주인에게 감")
	}
}

// 주인 받기 상한(일꾼마다 1분 200개·2MB, 가져오기 20MB)과 한 번만 적용
func TestWikiSyncMasterRate(t *testing.T) {
	useKeychain, sealKey = false, nil
	m := wsTestServer(t)
	mws := newWikiSync(m)
	m.wsync = mws
	mws.mcfg.Workers["W1"] = &wsWorkerSet{On: true, Projects: []string{"crm"}}
	p := &wsPeer{id: "W1", synced: map[string]bool{}, seen: map[string]bool{}}
	op := func(i int) *wikiOp {
		return &wikiOp{ID: "op" + string(rune('a'+i%26)) + strings.Repeat("x", i/26), Op: "write", Project: "crm", Title: "노트", Body: "글", At: time.Now()}
	}
	for i := 0; i < wsRateN; i++ {
		if a := mws.applyFromWorker(p, op(i)); a["ok"] != true {
			t.Fatalf("%d번째 거절: %v", i, a)
		}
	}
	a := mws.applyFromWorker(p, op(wsRateN))
	if a["ok"] != false || a["code"] != "rate" || a["retryIn"].(int) < 1 {
		t.Fatalf("상한이 안 걸림: %v", a)
	}
	// 같은 id는 다시 적용하지 않는다(상한도 세지 않음)
	if a := mws.applyFromWorker(p, op(0)); a["dup"] != true {
		t.Fatalf("다시 적용: %v", a)
	}
	// 맞추지 않는 프로젝트 쓰기는 거절
	p2 := &wsPeer{id: "W1", synced: map[string]bool{}, seen: map[string]bool{}}
	if a := mws.applyFromWorker(p2, &wikiOp{ID: "z1", Op: "write", Project: DefaultID, Title: "x", Body: "y"}); a["code"] != "not-shared" {
		t.Fatalf("기본 프로젝트 쓰기를 받음: %v", a)
	}
}

// 일꾼 줄 상한: 끊긴 동안 1,000개를 넘으면 쓰기를 거절한다(맞추지 않는 프로젝트는 그대로)
func TestWikiSyncOutboxLimit(t *testing.T) {
	useKeychain, sealKey = false, nil
	old := wsOutboxMaxN
	wsOutboxMaxN = 3
	defer func() { wsOutboxMaxN = old }()
	w := wsTestServer(t)
	wws := newWikiSync(w)
	w.wsync = wws
	wws.attach()
	wws.wcfg.Master.ID, wws.wcfg.Master.Name = "M1", "주인 Mac"
	wws.wcfg.Projects = []string{"crm"}
	for i := 0; i < 3; i++ {
		if _, err := w.wiki.write("crm", "글", "내용", "나"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.wiki.write("crm", "글", "넘침", "나"); err == nil || !strings.Contains(err.Error(), "한도") {
		t.Fatalf("상한이 안 걸림: %v", err)
	}
	if _, err := w.wiki.write(DefaultID, "글", "기본은 됨", "나"); err != nil {
		t.Fatal(err)
	}
	// 다시 켠 서버도 줄을 이어 받는다
	again := newWikiSync(w)
	if len(again.outbox) != 3 {
		t.Fatalf("줄 파일에서 %d개", len(again.outbox))
	}
}
