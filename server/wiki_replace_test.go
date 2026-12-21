package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func wikiReq(t *testing.T, s *Server, method, project, title, body string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, "/api/wiki/"+project+"/x", strings.NewReader(body))
	r.SetPathValue("project", project)
	r.SetPathValue("title", title)
	w := httptest.NewRecorder()
	s.wikiNote(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func putReplace(t *testing.T, s *Server, project, title, body, base string) (int, map[string]any) {
	b, _ := json.Marshal(map[string]any{"body": body, "replace": true, "base": base})
	return wikiReq(t, s, "PUT", project, title, string(b))
}

func TestWikiReplaceHTTP(t *testing.T) {
	useKeychain, sealKey = false, nil
	s := wsTestServer(t)
	if _, err := s.wiki.write("crm", "결정/고칠 노트", "처음 내용", "R-03 세션"); err != nil {
		t.Fatal(err)
	}
	_, _ = s.wiki.write("crm", "결정/고칠 노트", "덧붙임", "R-04 세션")
	code, n := wikiReq(t, s, "GET", "crm", "결정/고칠 노트", "")
	rev, _ := n["rev"].(string)
	if code != 200 || len(rev) != 16 || rev != docRev(n["body"].(string)) {
		t.Fatalf("GET rev: %d %v", code, n["rev"])
	}
	created := frontValue(n["body"].(string), "created")

	code, out := putReplace(t, s, "crm", "결정/고칠 노트", "# 고칠 노트\n\n새 본문 전체", rev)
	if code != 200 || out["rev"] == rev || out["rev"] == "" {
		t.Fatalf("바꾸기: %d %v", code, out)
	}
	doc := noteBody(s.wiki, "crm", "결정/고칠 노트")
	if !strings.Contains(doc, "새 본문 전체") || strings.Contains(doc, "덧붙임") || strings.Contains(doc, "## ") {
		t.Fatalf("본문이 바뀌지 않음: %s", doc)
	}
	if frontValue(doc, "title") != "결정/고칠 노트" || frontValue(doc, "project") != "crm" || frontValue(doc, "created") != created || frontValue(doc, "author") != s.ownerName() {
		t.Fatalf("머리: %s", doc)
	}
	if docRev(doc) != out["rev"] {
		t.Fatal("돌려준 rev가 파일과 다름")
	}

	// 지난 rev로 다시 → 409, 지금 rev·쓴 쪽·원문
	code, out = putReplace(t, s, "crm", "결정/고칠 노트", "# 고칠 노트\n\n늦은 저장", rev)
	if code != 409 || out["code"] != "conflict" || out["rev"] != docRev(doc) || out["by"] != s.ownerName() || out["body"] != doc {
		t.Fatalf("충돌: %d %v", code, out)
	}
	// [그래도 저장] = 새 rev로 다시
	if code, _ = putReplace(t, s, "crm", "결정/고칠 노트", "# 고칠 노트\n\n그래도 저장", docRev(doc)); code != 200 {
		t.Fatalf("그래도 저장: %d", code)
	}

	for _, c := range []struct {
		title, body, base string
		code              int
		want              string
	}{
		{"결정/고칠 노트", "# x\n\n본문", "", 400, "base-required"},
		{"결정/고칠 노트", "---\ntitle: 가짜\n---\n본문", "abc", 400, "front-matter"},
		{"없는 노트", "# x\n\n본문", "abc", 404, "not-found"},
		{"결정/고칠 노트", strings.Repeat("가", wikiReplaceMax/3+10), "abc", 413, "too-big"},
	} {
		if code, out := putReplace(t, s, "crm", c.title, c.body, c.base); code != c.code || out["code"] != c.want {
			t.Fatalf("%s: %d %v", c.want, code, out)
		}
	}
	// replace가 없으면 지금처럼 덧붙이기
	b, _ := json.Marshal(map[string]any{"body": "또 덧붙임"})
	if code, _ := wikiReq(t, s, "PUT", "crm", "결정/고칠 노트", string(b)); code != 200 || !strings.Contains(noteBody(s.wiki, "crm", "결정/고칠 노트"), "## ") {
		t.Fatal("덧붙이기가 바뀜")
	}
}

// 봉인 노트: 같은 등급으로 다시 봉인. 열쇠를 못 쓰면 403 no-key(reason).
func TestWikiReplaceSealed(t *testing.T) {
	useKeychain, sealKey = false, bytes.Repeat([]byte{4}, 32)
	defer func() { useKeychain, sealKey = false, nil }()
	s := wsTestServer(t)
	_, _ = s.wiki.write("crm", "등급 노트", "비밀 내용", "R-03 세션")
	if err := s.wiki.sealNow("crm", "등급 노트", "restricted"); err != nil {
		t.Fatal(err)
	}
	_, n := wikiReq(t, s, "GET", "crm", "등급 노트", "")
	if code, out := putReplace(t, s, "crm", "등급 노트", "# 등급 노트\n\n바꾼 비밀", n["rev"].(string)); code != 200 {
		t.Fatalf("봉인 노트 바꾸기: %d %v", code, out)
	}
	p := s.wiki.path("crm", "등급 노트")
	raw, _ := os.ReadFile(p)
	if !isSealed(string(raw)) || strings.Contains(string(raw), "바꾼 비밀") || s.wiki.levelOf(p) != "restricted" {
		t.Fatalf("다시 봉인되지 않음: %s", raw)
	}
	if !strings.Contains(noteBody(s.wiki, "crm", "등급 노트"), "바꾼 비밀") {
		t.Fatal("풀어 읽기")
	}
	// 키체인 거부
	useKeychain, sealKey = true, nil
	kcGet = func(svc, acct string) ([]byte, error) { return nil, errKCDenied }
	defer func() {
		kcGet = kcGetSafe
		kcMu.Lock()
		kcState = ""
		kcMu.Unlock()
	}()
	if code, out := putReplace(t, s, "crm", "등급 노트", "# x\n\n또", "abc"); code != 403 || out["code"] != "no-key" || out["reason"] != "denied" {
		t.Fatalf("no-key: %d %v", code, out)
	}
}

// 일꾼 사본: 주인 ack를 기다리고, 주인이 base를 본다. 끊겼으면 503 offline.
func TestWikiReplaceWorker(t *testing.T) {
	useKeychain, sealKey = false, nil
	oldDelay := wsPushDelay
	wsPushDelay = 20 * time.Millisecond
	defer func() { wsPushDelay = oldDelay }()
	m, w := wsTestServer(t), wsTestServer(t)
	_, _ = m.wiki.write("crm", "주인 노트", "주인 내용", "주인")
	mws, wws := newWikiSync(m), newWikiSync(w)
	m.wsync, w.wsync = mws, wws
	mws.attach()
	wws.attach()
	mws.mcfg.Workers["W1"] = &wsWorkerSet{On: true, Projects: []string{"crm"}}
	var toW, toM *wsPipe
	toM = newWSPipe(func(t string, raw []byte) { mws.fromWorker("W1", toW, t, raw) })
	toW = newWSPipe(func(t string, raw []byte) { wws.fromMaster("M1", toM, t, raw) })
	_ = toW.sendJSON(map[string]any{"t": "w.hello", "v": 1, "name": "주인 Mac"})
	waitFor(t, "일꾼 사본", func() bool { return strings.Contains(noteBody(w.wiki, "crm", "주인 노트"), "주인 내용") })

	_, n := wikiReq(t, w, "GET", "crm", "주인 노트", "")
	base := n["rev"].(string)
	if base != docRev(noteBody(m.wiki, "crm", "주인 노트")) {
		t.Fatal("일꾼 사본 rev가 주인과 다름")
	}
	code, out := putReplace(t, w, "crm", "주인 노트", "# 주인 노트\n\n일꾼이 바꿈", base)
	if code != 200 {
		t.Fatalf("일꾼 바꾸기: %d %v", code, out)
	}
	mdoc := noteBody(m.wiki, "crm", "주인 노트")
	if !strings.Contains(mdoc, "일꾼이 바꿈") || !strings.Contains(frontValue(mdoc, "author"), "M2 · ") {
		t.Fatalf("주인 파일: %s", mdoc)
	}
	if out["rev"] != docRev(mdoc) || noteBody(w.wiki, "crm", "주인 노트") != mdoc {
		t.Fatal("일꾼 사본·rev가 주인과 다름")
	}

	// 주인이 먼저 고친 뒤 일꾼이 지난 rev로 → 주인이 409(rev는 주인 것)
	stale := docRev(mdoc)
	if _, _, err := m.wiki.replace("crm", "주인 노트", "# 주인 노트\n\n주인이 먼저", stale, "주인"); err != nil {
		t.Fatal(err)
	}
	code, out = putReplace(t, w, "crm", "주인 노트", "# 주인 노트\n\n일꾼 늦음", stale)
	if code != 409 || out["code"] != "conflict" || out["rev"] != docRev(noteBody(m.wiki, "crm", "주인 노트")) {
		t.Fatalf("일꾼 충돌: %d %v", code, out)
	}
	if strings.Contains(noteBody(m.wiki, "crm", "주인 노트"), "일꾼 늦음") {
		t.Fatal("충돌인데 주인에 씀")
	}
	// 일꾼 사본을 못 풀면 409 대신 403 no-key(빈 body를 주지 않음).
	// 주인의 「주인이 먼저」가 일꾼 사본에 밀려온 뒤에 봉인한다: 먼저 봉인하면 늦게 온 평문이 봉인본을 덮어 일꾼이 풀어 버린다(흔들림, 12/10)
	waitFor(t, "주인 고침이 일꾼 사본에", func() bool { return strings.Contains(noteBody(w.wiki, "crm", "주인 노트"), "주인이 먼저") })
	time.Sleep(3 * wsPushDelay) // 같은 변경의 늦은 밀림이 남지 않게
	sealKey = bytes.Repeat([]byte{6}, 32)
	_ = w.wiki.sealNow("crm", "주인 노트", "restricted")
	sealKey = bytes.Repeat([]byte{7}, 32) // 다른 열쇠 = 못 풂
	code, out = putReplace(t, w, "crm", "주인 노트", "# 주인 노트\n\n못 풂", stale)
	if code != 403 || out["code"] != "no-key" {
		t.Fatalf("일꾼 못 풂: %d %v", code, out)
	}
	sealKey = nil
	// 빈 base는 주인이 받지 않는다(판 확인 없는 덮어쓰기)
	if ack := applyReplace(m.wiki, &wikiOp{Op: "replace", Project: "crm", Title: "주인 노트", Body: "# x\n\n덮기"}, "M2"); ack["code"] != "base-required" {
		t.Fatalf("빈 base: %v", ack)
	}

	// 끊김 → 503 offline, 줄에 쌓지 않음
	toW.down.Store(true)
	toM.down.Store(true)
	wws.mu.Lock()
	wws.conn = nil
	wws.mu.Unlock()
	code, out = putReplace(t, w, "crm", "주인 노트", "# x\n\n끊김", "abc")
	if code != 503 || out["code"] != "offline" {
		t.Fatalf("끊김: %d %v", code, out)
	}
	wws.mu.Lock()
	n2 := len(wws.outbox)
	wws.mu.Unlock()
	if n2 != 0 {
		t.Fatalf("끊긴 동안 바꾸기가 줄에 쌓임: %d", n2)
	}
}

// 봉인 노트 GET도 열쇠를 못 쓰면 403 no-key(reason). 이 Mac 화면·데이터 채널(짝 기기) 둘 다 같은 핸들러.
func TestWikiGetNoKey(t *testing.T) {
	useKeychain, sealKey = false, bytes.Repeat([]byte{4}, 32)
	s := wsTestServer(t)
	_, _ = s.wiki.write("crm", "등급 노트", "비밀", "R-03 세션")
	if err := s.wiki.sealNow("crm", "등급 노트", "restricted"); err != nil {
		t.Fatal(err)
	}
	get := func(viaRTC bool) (int, map[string]any) {
		r := httptest.NewRequest("GET", "/api/wiki/crm/x", nil)
		r.SetPathValue("project", "crm")
		r.SetPathValue("title", "등급 노트")
		if viaRTC {
			r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "phone1"))
		}
		w := httptest.NewRecorder()
		s.wikiNote(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if c, out := get(false); c != 200 || !strings.Contains(out["body"].(string), "비밀") {
		t.Fatalf("열쇠 있음: %d", c)
	}
	useKeychain, sealKey = true, nil
	defer func() {
		useKeychain, sealKey, kcGet = false, nil, kcGetSafe
		kcMu.Lock()
		kcState = ""
		kcMu.Unlock()
	}()
	for _, c := range []struct {
		err    error
		reason string
	}{{errKCDenied, "denied"}, {errKCWaiting, "waiting"}, {errKCNotFound, "missing"}} {
		e := c.err
		kcMu.Lock()
		kcState = ""
		kcMu.Unlock()
		kcGet = func(svc, acct string) ([]byte, error) { return nil, e }
		for _, viaRTC := range []bool{false, true} {
			sealKey = nil
			if code, out := get(viaRTC); code != 403 || out["code"] != "no-key" || out["reason"] != c.reason || out["error"] == "" {
				t.Fatalf("%s rtc=%v: %d %v", c.reason, viaRTC, code, out)
			}
		}
	}
	// 봉인 안 된 없는 노트는 지금처럼 404
	if code, _ := wikiReq(t, s, "GET", "crm", "없는 노트", ""); code != 404 {
		t.Fatalf("없는 노트: %d", code)
	}
}
