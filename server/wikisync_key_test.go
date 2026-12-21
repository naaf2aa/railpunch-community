package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func wsCall(t *testing.T, h http.HandlerFunc, method, path, actor string, pv map[string]string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, path, bytes.NewReader(nil))
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	for k, v := range pv {
		r.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	h(rec, r)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// 열쇠 넘기기: 제안 → 받기(번호) → 두 화면 번호 같음 → 보내기 → 일꾼이 주인 봉인 노트를 읽음. 받지 않기는 requested에서도.
func TestWikiSyncKeyHandover(t *testing.T) {
	useKeychain = false
	k1 := bytes.Repeat([]byte{1}, 32)
	sealMu.Lock()
	sealKey = k1 // 주인 열쇠(한 프로세스라 전역 하나를 번갈아 쓴다)
	sealMu.Unlock()
	defer func() { sealKey, sealExtraKeys = nil, nil }()

	m, w := wsTestServer(t), wsTestServer(t)
	mws, wws := newWikiSync(m), newWikiSync(w)
	m.wsync, w.wsync = mws, wws
	mws.attach()
	wws.attach()
	mws.mcfg.Workers["W1"] = &wsWorkerSet{On: true, Projects: []string{"crm"}}
	var toW, toM *wsPipe
	toM = newWSPipe(func(t string, raw []byte) { mws.fromWorker("W1", toW, t, raw) })
	toW = newWSPipe(func(t string, raw []byte) { wws.fromMaster("M1", toM, t, raw) })
	_ = toW.sendJSON(map[string]any{"t": "w.hello", "v": 1, "name": "주인 Mac"})
	waitFor(t, "연결", func() bool {
		mws.mu.Lock()
		defer mws.mu.Unlock()
		return mws.peers["W1"] != nil && mws.peers["W1"].conn != nil
	})
	waitFor(t, "공유", func() bool { return wws.isMirror("crm") })

	mk := func(op string) (int, map[string]any) {
		return wsCall(t, m.macWikiKey, "POST", "/api/macs/W1/wiki/key/"+op, "mac", map[string]string{"id": "W1", "op": op})
	}
	wk := func(op string) (int, map[string]any) {
		return wsCall(t, w.peerWikiKey, "POST", "/api/peer/wiki/key/"+op, "mac", map[string]string{"op": op})
	}
	keyStateW := func() string { wws.mu.Lock(); defer wws.mu.Unlock(); return wws.keyViewW()["state"].(string) }
	keyViewM := func() map[string]any { mws.mu.Lock(); defer mws.mu.Unlock(); return mws.keyViewM("W1") }

	// Mac 화면이 아니면 못 부른다(휴대폰 기기 등)
	if c, _ := wsCall(t, m.macWikiKey, "POST", "/x", "device:phone1", map[string]string{"id": "W1", "op": "offer"}); c != 403 {
		t.Fatalf("휴대폰에서 제안: %d", c)
	}
	if c, _ := wk("accept"); c != 409 {
		t.Fatalf("제안 없이 받기: %d", c)
	}

	// 1) 제안 → 받기 → 받지 않기(requested에서) → 주인 declined, 보내기 409, 뒤늦은 w.key는 버림
	if c, v := mk("offer"); c != 200 || v["state"] != "offered" || v["until"] == nil {
		t.Fatalf("제안: %d %v", c, v)
	}
	waitFor(t, "일꾼 offered", func() bool { return keyStateW() == "offered" })
	c, v := wk("accept")
	if c != 200 || len(v["fp"].(string)) != 14 {
		t.Fatalf("받기: %d %v", c, v)
	}
	if keyViewM()["fp"] != v["fp"] {
		t.Fatalf("두 화면 번호가 다름: %v / %v", keyViewM()["fp"], v["fp"])
	}
	if c, v := wk("decline"); c != 200 || v["ok"] != true || keyStateW() != "none" {
		t.Fatalf("requested에서 받지 않기: %d %v %s", c, v, keyStateW())
	}
	waitFor(t, "주인 declined", func() bool { return keyViewM()["state"] == "declined" })
	if c, _ := mk("confirm"); c != 409 {
		t.Fatalf("거절 뒤 보내기: %d", c)
	}
	wws.fromMaster("M1", toM, "w.key", []byte(`{"t":"w.key","offer":"x","x":"","c":"","box":""}`))
	if keyStateW() != "none" || len(wws.extraSealKeys()) != 0 {
		t.Fatal("거절 뒤 온 열쇠를 받음")
	}

	// 2) 다시 제안 → 받기 → 보내기 → 일꾼이 열쇠를 가짐
	mk("offer")
	waitFor(t, "일꾼 offered 2", func() bool { return keyStateW() == "offered" })
	c, v = wk("accept")
	if c != 200 || keyViewM()["fp"] != v["fp"] {
		t.Fatalf("받기 2: %d %v", c, v)
	}
	if c, v := mk("confirm"); c != 200 || v["state"] != "sent" {
		t.Fatalf("보내기: %d %v", c, v)
	}
	waitFor(t, "일꾼 have", func() bool { return keyStateW() == "have" })
	waitFor(t, "주인 done", func() bool { return keyViewM()["state"] == "done" })

	// 주인이 봉인한 노트를 일꾼(다른 열쇠)이 받은 주인 열쇠로 읽는다
	sealed, err := sealDoc("---\ntitle: 비밀\n---\n회원 명단", "secret")
	if err != nil {
		t.Fatal(err)
	}
	sealMu.Lock()
	sealKey = bytes.Repeat([]byte{2}, 32) // 일꾼 자기 열쇠
	sealMu.Unlock()
	if doc, ok, err := openDoc(sealed); err != nil || !ok || !strings.Contains(doc, "회원 명단") {
		t.Fatalf("일꾼이 주인 봉인 노트를 못 읽음: %v", err)
	}
	// 다시 켠 일꾼 서버도 열쇠 파일에서 읽는다(값은 wikipeer.json에 없음)
	again := newWikiSync(w)
	if len(again.extraSealKeys()) != 1 {
		t.Fatal("다시 켠 뒤 주인 열쇠가 없음")
	}
	if b, _ := json.Marshal(again.wcfg); strings.Contains(string(b), hex.EncodeToString(k1)) {
		t.Fatal("설정 파일에 열쇠 값")
	}

	// 짝 끊기 → 열쇠·사본·줄을 지운다
	wws.unpairWorker()
	if again := newWikiSync(w); again.wcfg.HasKey || len(again.extraSealKeys()) != 0 || again.isMirror("crm") {
		t.Fatal("짝 끊은 뒤 열쇠·사본이 남음")
	}
	sealMu.Lock()
	sealKey = bytes.Repeat([]byte{2}, 32)
	sealMu.Unlock()
	sealExtraKeys = wws.extraSealKeys
	if _, _, err := openDoc(sealed); err == nil {
		t.Fatal("짝 끊은 뒤에도 주인 봉인 노트가 읽힘")
	}
}

// 일꾼은 주인 nonce가 처음 약속(commit)과 다르면 받기를 그만둔다(주인이 x·k를 본 뒤 번호를 고르지 못하게)
func TestWikiSyncKeyCommit(t *testing.T) {
	w := wsTestServer(t)
	wws := newWikiSync(w)
	c := sha256.Sum256([]byte("약속한 값"))
	wws.keyw = &wsKeyW{state: "requested", offer: "o1", commit: hex.EncodeToString(c[:]), until: time.Now().Add(time.Minute), nonceCh: make(chan []byte, 1)}
	raw, _ := json.Marshal(map[string]any{"t": "w.keynonce", "offer": "o1", "nonce": base64.StdEncoding.EncodeToString([]byte("다른 값"))})
	wws.fromMaster("M1", nil, "w.keynonce", raw)
	if wws.keyw != nil {
		t.Fatal("약속과 다른 nonce를 받아들임")
	}
	// 기다리던 offer가 지나면(10분) 상태가 사라진다
	wws.keyw = &wsKeyW{state: "offered", offer: "o2", until: time.Now().Add(-time.Second)}
	if wws.keyViewW()["state"] != "none" {
		t.Fatal("지난 제안이 남음")
	}
}
