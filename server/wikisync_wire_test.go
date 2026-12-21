package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// 검토 실기 재현: 일꾼에 위키 폴더가 없는 새 프로젝트를 켜고, 맞추는 중에 일꾼이 첫 노트를 쓴 뒤 두 번째·세 번째 쓰기·지우기
func TestWikiSyncR175(t *testing.T) {
	useKeychain, sealKey = false, nil
	oldDelay := wsPushDelay
	wsPushDelay = 20 * time.Millisecond
	defer func() { wsPushDelay = oldDelay }()
	m, w := wsTestServer(t), wsTestServer(t)
	for _, s := range []*Server{m, w} {
		s.projects.mu.Lock()
		s.projects.list = append(s.projects.list, Project{ID: "wsync-test", Name: "wsync-test", Letter: "W", Dir: t.TempDir()})
		s.projects.mu.Unlock()
	}
	mws, wws := newWikiSync(m), newWikiSync(w)
	m.wsync, w.wsync = mws, wws
	mws.attach()
	wws.attach()
	var toW, toM *wsPipe
	toM = newWSPipe(func(t string, raw []byte) { mws.fromWorker("W1", toW, t, raw) })
	toW = newWSPipe(func(t string, raw []byte) { wws.fromMaster("M1", toM, t, raw) })
	_ = toW.sendJSON(map[string]any{"t": "w.hello", "v": 1, "name": "주인 Mac"})
	waitFor(t, "인사", func() bool {
		mws.mu.Lock()
		defer mws.mu.Unlock()
		return mws.peers["W1"] != nil && len(mws.peers["W1"].projects) > 0
	})
	// 켜기
	mws.mu.Lock()
	mws.mcfg.Workers["W1"] = &wsWorkerSet{On: true, Projects: []string{"wsync-test"}}
	mws.mu.Unlock()
	mws.sendShare("W1")
	// 켜진 뒤(짝 전 보관을 뜬 뒤)에 쓴다. 그 전에 쓰면 짝 전 위키에 들어가 끈 뒤 되돌아오는 것이 맞다
	waitFor(t, "켜짐", func() bool { return wws.isMirror("wsync-test") })
	_, err := w.wiki.write("wsync-test", "일꾼 노트1", "첫", "qa")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "첫 노트 주인에", func() bool { return strings.Contains(noteBody(m.wiki, "wsync-test", "일꾼 노트1"), "첫") })
	time.Sleep(100 * time.Millisecond)
	if _, err := w.wiki.write("wsync-test", "일꾼이 작성한 노트2", "둘", "qa"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "두 번째 노트 주인에", func() bool {
		return strings.Contains(noteBody(m.wiki, "wsync-test", "일꾼이 작성한 노트2"), "둘")
	})
	if _, err := w.wiki.write("wsync-test", "노트3", "셋", "qa"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "세 번째 노트 주인에", func() bool { return noteBody(m.wiki, "wsync-test", "노트3") != "" })
	_ = w.wiki.remove("wsync-test", "일꾼 노트1")
	waitFor(t, "지우기 주인에", func() bool { return noteBody(m.wiki, "wsync-test", "일꾼 노트1") == "" })
	// 봉인 노트도 하나
	_, _ = m.wiki.write("wsync-test", "봉인 노트", "비밀", "주인")
	_ = m.wiki.seal("wsync-test", "봉인 노트", "restricted")
	waitFor(t, "봉인 노트 일꾼에", func() bool { return w.wiki.levelOf(w.wiki.path("wsync-test", "봉인 노트")) != "" })
	// 끄기(on:true, projects:[]) → 일꾼 사본이 빔
	mws.mu.Lock()
	mws.mcfg.Workers["W1"].Projects = nil
	mws.mu.Unlock()
	mws.sendShare("W1")
	waitFor(t, "끈 뒤 일꾼 비움", func() bool {
		return len(w.wiki.list("wsync-test")) == 0
	})
}

// 섞인 판(옛 주인 1.2.0 첫 판 ↔ 새 일꾼). 모든 맞추기 시험의 메시지가 실제 봉투로 풀리는지는 wsTestServer가 끝에 본다(wireCheck).
func TestWikiSyncWire(t *testing.T) {
	// 섞인 판: 옛 주인의 w.ack {"id"}·w.key {"c"}도 새 일꾼이 받는다(본 시험은 키 시험에서 「ct」 길로)
	useKeychain, sealKey = false, nil
	w := wsTestServer(t)
	ws := newWikiSync(w)
	w.wsync = ws
	ws.attach()
	ws.mu.Lock()
	ws.wcfg.Master.ID = "M1"
	ws.outbox = []wikiOp{{ID: "op-old", Op: "write", Project: "crm", Title: "x", Body: "y"}, {ID: "op-new", Op: "write", Project: "crm", Title: "x2", Body: "y"}}
	ws.sending = true
	ws.mu.Unlock()
	ws.fromMaster("M1", newWSPipe(func(string, []byte) {}), "w.ack", []byte(`{"t":"w.ack","id":"op-old","ok":true}`))
	ws.fromMaster("M1", newWSPipe(func(string, []byte) {}), "w.ack", []byte(`{"t":"w.ack","opId":"op-new","ok":true}`))
	ws.mu.Lock()
	n := len(ws.outbox)
	ws.mu.Unlock()
	if n != 0 {
		t.Fatalf("옛 id·새 opId ack 둘 다 받아야 함: 남은 %d", n)
	}
	// 새 주인의 ack은 맨 위 id가 없다(옛 일꾼 봉투에서 버려지지 않음은 wireCheck가 봄)
	var a rtcMsg
	if json.Unmarshal([]byte(`{"t":"w.ack","opId":"abc","ok":true}`), &a) != nil || json.Unmarshal([]byte(`{"t":"w.ack","id":"abc"}`), &a) == nil {
		t.Fatal("봉투 가정이 바뀜")
	}
}
