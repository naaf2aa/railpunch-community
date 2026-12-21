package main

// Android 앱 알림(fcm.go): 등록은 짝 맺은 앱 기기의 v1 채널 요청만, 기기마다 토큰 하나·같은 토큰은 한 기기에만,
// DELETE는 자기 기기 것만, 짝 끊기에서 지움, 중계 프레임(plat fcm·env 없음·토큰 원문·sealed 있을 때만 cat),
// gone이면 지움·off 한 번·중계 없으면 조용히, APNs 길과 함께 감, 로그에 토큰·열쇠 없음, 옛 push.json 읽기.

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fcmTok(c byte) string { return "Ab_" + strings.Repeat(string(c), 140) + ":Z-9" }

func fcmServer(t *testing.T) *Server {
	t.Helper()
	s := &Server{push: loadPush(t.TempDir())}
	s.push.relay = func() func(map[string]any) ([]byte, error) { return nil }
	s.rtc = &RTC{s: s, devices: []rtcDevice{
		{ID: "and1", Kind: "app"}, {ID: "and2", Kind: "app"}, {ID: "web1", Kind: "web"},
		{ID: "wait1", Kind: "app", Pending: true}, {ID: "mac1", Kind: "mac"},
	}}
	return s
}

type fcmCtx struct {
	dev string
	pq  bool
	via bool
}

func fcmReq(s *Server, method string, c fcmCtx, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/push/fcm", strings.NewReader(body))
	ctx := r.Context()
	if c.dev != "" {
		ctx = context.WithValue(ctx, rtcAuthKey{}, c.dev)
	}
	if c.pq {
		ctx = context.WithValue(ctx, rtcPQKey{}, true)
	}
	if c.via {
		ctx = context.WithValue(ctx, viaCtxKey{}, &viaTag{})
	}
	w := httptest.NewRecorder()
	s.pushFCM(w, r.WithContext(ctx))
	return w
}

func TestFCMRegisterOnlyPairedAppOnPQ(t *testing.T) {
	s := fcmServer(t)
	body := `{"token":"` + fcmTok('a') + `","lang":"ja"}`
	for name, c := range map[string]fcmCtx{
		"Mac 로컬·훅(기기 없음)": {},
		"v1 아님":           {dev: "and1"},
		"⑦ 경유":            {dev: "and1", pq: true, via: true},
		"웹 기기":            {dev: "web1", pq: true},
		"승인 전":            {dev: "wait1", pq: true},
		"Mac 기기":          {dev: "mac1", pq: true},
		"없는 기기":           {dev: "ghost", pq: true},
	} {
		if w := fcmReq(s, "POST", c, body); w.Code != 403 {
			t.Fatalf("%s: %d", name, w.Code)
		}
	}
	if len(s.push.FCM) != 0 {
		t.Fatal("거절했는데 저장됨")
	}
	w := fcmReq(s, "POST", fcmCtx{dev: "and1", pq: true}, body)
	if w.Code != 200 {
		t.Fatalf("정상 등록: %d %s", w.Code, w.Body)
	}
	if len(s.push.FCM) != 1 || s.push.FCM[0].Device != "and1" || s.push.FCM[0].Lang != "ja" || s.push.FCM[0].Token != fcmTok('a') {
		t.Fatalf("저장: %+v", s.push.FCM)
	}
	if s.push.Keys["and1"] == nil {
		t.Fatal("푸시 열쇠가 만들어지지 않음")
	}
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out["ready"] != false {
		t.Fatal("중계 없는데 ready")
	}
}

func TestFCMTokenRules(t *testing.T) {
	s := fcmServer(t)
	c := fcmCtx{dev: "and1", pq: true}
	for _, bad := range []string{"", strings.Repeat("a", 99), strings.Repeat("a", 301), strings.Repeat("a", 120) + "/", strings.Repeat("a", 120) + " x", strings.Repeat("가", 120)} {
		if w := fcmReq(s, "POST", c, `{"token":"`+bad+`"}`); w.Code != 400 {
			t.Fatalf("나쁜 토큰 %q: %d", bad[:min(len(bad), 10)], w.Code)
		}
	}
	if w := fcmReq(s, "POST", c, `{"token":`); w.Code != 400 {
		t.Fatal("깨진 본문")
	}
	// 모르는 lang은 화면 언어(Accept-Language 없음 → ko → 빈 값)
	if w := fcmReq(s, "POST", c, `{"token":"`+fcmTok('a')+`","lang":"de"}`); w.Code != 200 || s.push.FCM[0].Lang != "" {
		t.Fatalf("lang: %d %+v", w.Code, s.push.FCM)
	}
}

// 기기마다 토큰 하나(바꾸기), 같은 토큰은 마지막에 올린 기기에만, DELETE는 자기 것만.
func TestFCMReplaceAndDelete(t *testing.T) {
	s := fcmServer(t)
	one, two := fcmCtx{dev: "and1", pq: true}, fcmCtx{dev: "and2", pq: true}
	fcmReq(s, "POST", one, `{"token":"`+fcmTok('a')+`"}`)
	fcmReq(s, "POST", one, `{"token":"`+fcmTok('b')+`"}`)
	if len(s.push.FCM) != 1 || s.push.FCM[0].Token != fcmTok('b') {
		t.Fatalf("교체: %+v", s.push.FCM)
	}
	fcmReq(s, "POST", two, `{"token":"`+fcmTok('c')+`"}`)
	fcmReq(s, "POST", two, `{"token":"`+fcmTok('b')+`"}`) // and1의 토큰을 and2가 올림(다시 짝 맺음) → and2만
	if len(s.push.FCM) != 1 || s.push.FCM[0].Device != "and2" {
		t.Fatalf("같은 토큰 옮김: %+v", s.push.FCM)
	}
	fcmReq(s, "POST", one, `{"token":"`+fcmTok('a')+`"}`)
	// and1이 and2 토큰을 지우려 해도 안 지워짐
	if w := fcmReq(s, "DELETE", one, `{"token":"`+fcmTok('b')+`"}`); w.Code != 200 || len(s.push.FCM) != 2 {
		t.Fatalf("남의 토큰 지움: %d %+v", w.Code, s.push.FCM)
	}
	if w := fcmReq(s, "DELETE", fcmCtx{}, `{"token":"`+fcmTok('b')+`"}`); w.Code != 403 {
		t.Fatal("채널 밖 DELETE 받음")
	}
	if w := fcmReq(s, "DELETE", one, `{"token":"x"}`); w.Code != 400 {
		t.Fatal("나쁜 토큰 DELETE")
	}
	fcmReq(s, "DELETE", one, `{}`) // 토큰 없이: 자기 기기 것 모두
	if len(s.push.FCM) != 1 || s.push.FCM[0].Device != "and2" {
		t.Fatalf("자기 것 지움: %+v", s.push.FCM)
	}
	// 짝 끊기
	s.push.APNs = []apnsDevice{{Token: strings.Repeat("aa", 32), Device: "and9"}}
	s.push.dropDevice("and2")
	if len(s.push.FCM) != 0 || len(s.push.APNs) != 1 || s.push.Keys["and2"] != nil {
		t.Fatalf("dropDevice: %+v %+v", s.push.FCM, s.push.APNs)
	}
}

func TestFCMFrame(t *testing.T) {
	k := testPushKey(t)
	tok := fcmTok('Q')
	m := pushMsg{Title: "R-12 · 확인 필요", Body: "비밀 본문", Tag: "R-12", Ticket: "R-12", Kind: "ask", Ans: "perm", SID: "C-123", ReqID: "request-secret"}
	f := fcmFrame(fcmTarget{fcmDevice{Token: tok, Lang: "fr", Device: "and1"}, k}, m)
	if f["plat"] != "fcm" || f["t"] != "push" || f["token"] != tok || f["lang"] != "fr" || f["kind"] != "ask" || f["cat"] != "ASK" || f["tag"] != "R-12" || f["ticket"] != "R-12" {
		t.Fatalf("프레임: %v", f)
	}
	if _, ok := f["env"]; ok {
		t.Fatal("env가 있음")
	}
	b, _ := json.Marshal(f)
	if bytes.Contains(b, []byte("request-secret")) || bytes.Contains(b, []byte("C-123")) || bytes.Contains(b, []byte("비밀 본문")) || bytes.Contains(b, []byte(k.K)) {
		t.Fatal("평문 본문이나 열쇠가 프레임에 있음")
	}
	sm := f["sealed"].(map[string]any)
	in, err := openPush(k, "R-12", &pushSealed{V: sm["v"].(int), Kid: sm["kid"].(int64), N: sm["n"].(string), E: sm["e"].(string)})
	if err != nil || in.Body != "비밀 본문" || in.Ans != "perm" || in.ReqID != "request-secret" || in.SID != "C-123" {
		t.Fatalf("풀기: %v %+v", err, in)
	}
	if len(b) > 4096 {
		t.Fatalf("4KB 넘음 %d", len(b))
	}
	// 열쇠 없으면 sealed·단추 없음, OPEN은 남음
	f = fcmFrame(fcmTarget{fcmDevice{Token: tok, Device: "and1"}, nil}, m)
	if f["cat"] != "" || f["sealed"] != nil || f["lang"] != "ko" {
		t.Fatalf("열쇠 없음: %v", f)
	}
	m.Open = true
	if f = fcmFrame(fcmTarget{fcmDevice{Token: tok}, nil}, m); f["cat"] != "OPEN" {
		t.Fatalf("OPEN: %v", f)
	}
	// 한글 tag는 h-로, ticket 비움. 모르는 kind는 other
	f = fcmFrame(fcmTarget{fcmDevice{Token: tok, Lang: "de"}, k}, pushMsg{Tag: "세션-하나", Ticket: "M2 S-17", Kind: "test"})
	if !strings.HasPrefix(f["tag"].(string), "h-") || f["ticket"] != "" || f["kind"] != "other" || f["lang"] != "en" {
		t.Fatalf("정리: %v", f)
	}
	sm = f["sealed"].(map[string]any)
	if _, err := openPush(k, f["tag"].(string), &pushSealed{V: 1, Kid: sm["kid"].(int64), N: sm["n"].(string), E: sm["e"].(string)}); err != nil {
		t.Fatal("바깥 tag로 풀리지 않음")
	}
}

func TestFCMRelaySendGoneOff(t *testing.T) {
	gone := fcmTok('g')
	fr := &fakeRelay{reply: func(f map[string]any) string {
		if f["token"] == gone {
			return `{"t":"push","ok":false,"code":"gone","reason":"UNREGISTERED"}`
		}
		return `{"t":"push","ok":true}`
	}}
	p := relayPush(t, fr)
	p.Keys = map[string]*pushKey{"and1": testPushKey(t)}
	p.FCM = []fcmDevice{{Token: fcmTok('a'), Device: "and1"}, {Token: gone, Device: "and2"}}
	p.APNs = []apnsDevice{{Token: strings.Repeat("aa", 32), Device: "ios1"}}
	p.sendTo(pushMsg{Title: "x", Tag: "R-1", Kind: "ask"}, nil)
	deadline := time.Now().Add(2 * time.Second)
	for {
		fr.mu.Lock()
		n := len(fr.frames)
		fr.mu.Unlock()
		p.mu.Lock()
		left := len(p.FCM)
		p.mu.Unlock()
		if n == 3 && left == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("frames %d, FCM %d", n, left)
		}
		time.Sleep(10 * time.Millisecond)
	}
	plats := map[string]int{}
	fr.mu.Lock()
	for _, f := range fr.frames {
		plats[f["plat"].(string)]++
	}
	fr.mu.Unlock()
	if plats["fcm"] != 2 || plats["apns"] != 1 {
		t.Fatalf("plat: %v", plats)
	}
	if p.FCM[0].Device != "and1" || len(p.APNs) != 1 {
		t.Fatal("gone이 다른 토큰을 지움")
	}
	// off: 한 번만 로그, 뒤 기기에 안 보냄
	off := &fakeRelay{reply: func(map[string]any) string { return `{"ok":false,"code":"off"}` }}
	fcmRelayOff.Store(false)
	dead := p.relayFCM(off.call, []fcmTarget{{d: fcmDevice{Token: fcmTok('a')}}, {d: fcmDevice{Token: fcmTok('b')}}}, pushMsg{Kind: "done"})
	if len(off.frames) != 1 || len(dead) != 0 || !fcmRelayOff.Load() {
		t.Fatalf("off: %d %v", len(off.frames), dead)
	}
	// 중계 없음: 보내지 않고 멈추지 않음, 토큰 그대로
	p.relay = func() func(map[string]any) ([]byte, error) { return nil }
	p.sendFCM([]fcmTarget{{d: p.FCM[0]}}, pushMsg{Kind: "done"})
	if len(p.FCM) != 1 {
		t.Fatal("중계 없을 때 토큰을 지움")
	}
}

// 등록·보내기 로그에 토큰 원문·끝자리·열쇠·감싼 값이 없다.
func TestFCMLogsNoSecrets(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	s := fcmServer(t)
	tok := fcmTok('k')
	fr := &fakeRelay{reply: func(map[string]any) string { return `{"ok":true}` }}
	s.push.relay = func() func(map[string]any) ([]byte, error) { return fr.call }
	fcmReq(s, "POST", fcmCtx{dev: "and1", pq: true}, `{"token":"`+tok+`"}`)
	key := s.push.Keys["and1"].K
	dead := s.push.relayFCM(fr.call, []fcmTarget{{d: s.push.FCM[0], key: s.push.Keys["and1"]}}, pushMsg{Kind: "ask", Tag: "R-1", Body: "몰래"})
	fr2 := &fakeRelay{reply: func(map[string]any) string { return `{"ok":false,"code":"gone"}` }}
	s.push.relayFCM(fr2.call, []fcmTarget{{d: s.push.FCM[0]}}, pushMsg{Kind: "ask"})
	fcmReq(s, "DELETE", fcmCtx{dev: "and1", pq: true}, `{"token":"`+tok+`"}`)
	out := buf.String()
	sealedE := fr.frames[0]["sealed"].(map[string]any)["e"].(string)
	for _, bad := range []string{tok, tok[len(tok)-8:], tok[:16], key, sealedE, "몰래"} {
		if strings.Contains(out, bad) {
			t.Fatalf("로그에 비밀이 나옴: %q", bad[:min(len(bad), 12)])
		}
	}
	if !strings.Contains(out, fcmTail(tok)) || len(dead) != 0 {
		t.Fatalf("로그 표시: %s", out)
	}
}

// 옛 push.json(fcm 없음)을 읽고, 새 칸은 저장했다 다시 읽힌다.
func TestFCMMigration(t *testing.T) {
	dir := t.TempDir()
	old := `{"public":"P","private":"Q","apns":[{"token":"` + strings.Repeat("aa", 32) + `","env":"sandbox","added":"2026-12-01T00:00:00Z"}]}`
	if err := os.WriteFile(filepath.Join(dir, "push.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	p := loadPush(dir)
	if len(p.APNs) != 1 || len(p.FCM) != 0 || p.Public != "P" {
		t.Fatalf("옛 파일: %+v", p)
	}
	p.FCM = []fcmDevice{{Token: fcmTok('m'), Device: "and1", Added: time.Now()}}
	p.save()
	q := loadPush(dir)
	if len(q.FCM) != 1 || q.FCM[0].Device != "and1" || len(q.APNs) != 1 {
		t.Fatalf("다시 읽기: %+v", q.FCM)
	}
	st, _ := os.Stat(filepath.Join(dir, "push.json"))
	if st.Mode().Perm() != 0o600 {
		t.Fatal("권한")
	}
}

// 라우트: 인증 뒤 POST·DELETE만.
func TestFCMRoutes(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{`"POST /api/push/fcm", s.auth(s.pushFCM)`, `"DELETE /api/push/fcm", s.auth(s.pushFCM)`} {
		if !bytes.Contains(b, []byte(l)) {
			t.Fatalf("라우트 없음: %s", l)
		}
	}
}

func TestFCMReplyBinding(t *testing.T) {
	for _, tc := range []struct {
		w       Wait
		allowed bool
	}{
		{Wait{Kind: "permission", ReqID: "id"}, true},
		{Wait{Kind: "permission", Manual: true, ReqID: "id"}, false},
		{Wait{Kind: "question", Hooked: true, ReqID: "id", Questions: []Question{{}}}, true},
		{Wait{Kind: "question", Hooked: true, ReqID: "id", Questions: []Question{{Multi: true}}}, false},
		{Wait{Kind: "question", Hooked: true, ReqID: "id", Questions: []Question{{}, {}}}, false},
		{Wait{Kind: "trust", ReqID: "id"}, false},
		{Wait{Kind: "hooks", ReqID: "id"}, false},
		{Wait{Kind: "decide", ReqID: "id"}, false},
	} {
		m := notifyMsg(&Session{ID: "C-01", Wait: &tc.w}, "확인 필요", "")
		in := fcmInner(m, "ko")
		if (in.ReqID == "id" && in.SID == "C-01") != tc.allowed {
			t.Errorf("%+v", tc)
		}
	}
	m := pushMsg{Kind: "ask", SID: "C-01", AskID: "ask-a", Opts: 3}
	if in := fcmInner(m, "ko"); in.Opts != 3 || in.AskID != m.AskID || in.SID != m.SID || in.ReqID != "" {
		t.Fatal(in)
	}
	m.Open = true
	if in := fcmInner(m, "ko"); in.Opts != 0 || in.AskID != "" || in.SID != "" {
		t.Fatal(in)
	}
}

func TestFCMStaleTextCannotAnswerNewWait(t *testing.T) {
	s := &Session{ID: "C-03", Wait: &Wait{Kind: "permission", Text: "new", ReqID: "next"}}
	in := fcmInner(notifyMsg(s, "확인 필요", "old"), "en")
	if in.SID != "" || in.ReqID != "" || in.Ans != "" {
		t.Fatal("지난 알림에 새 요청의 응답 정보가 실림")
	}
}
