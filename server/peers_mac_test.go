package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/pion/webrtc/v4"
)

// 여러 Mac 1.2.0 시험(설계 문서 12절, 감사 필수 네 가지 포함).

func newMacTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4401", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s.macs != nil {
			s.macs.mu.Lock()
			ls := s.macs.links
			s.macs.mu.Unlock()
			for _, l := range ls {
				l.shutdown()
			}
		}
		if s.rtc != nil {
			s.rtc.closeAll()
		}
	})
	return s
}

// do: 이 Mac 화면(주 토큰)으로 부른다.
func do(s *Server, method, path string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Authorization", "Bearer "+s.token)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, req)
	return w
}

// wire: 주인의 안내 서버 길을 일꾼 서버로 바로 잇는다.
func wire(owner, worker *Server) {
	owner.macs.signal = func(ctx context.Context, path, mac string, body []byte) (int, []byte, error) {
		w := httptest.NewRecorder()
		worker.mux.ServeHTTP(w, httptest.NewRequest("POST", path, bytes.NewReader(body)))
		return w.Code, w.Body.Bytes(), nil
	}
}

func workerCode(t *testing.T, s *Server, purpose string) string {
	t.Helper()
	p := "/api/rtc/pairing"
	if purpose != "" {
		p += "?purpose=" + purpose
	}
	w := do(s, "GET", p, nil)
	if w.Code != 200 {
		t.Fatalf("pairing %s: %d %s", purpose, w.Code, w.Body)
	}
	var out struct{ Short, URL string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if purpose == "worker" && out.URL != "" {
		t.Fatal("Mac 짝 번호에 QR 주소가 실림")
	}
	return out.Short
}

func rawPair(s *Server, body map[string]any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/rtc/pair", bytes.NewReader(b)))
	return w
}

// 필수 ②: 짝 번호 용도 분리 — 휴대폰 번호로 Mac 짝 안 됨, Mac 번호로 휴대폰 짝 안 됨, 판 낮은 주인 거절.
func TestMacPairCodePurpose(t *testing.T) {
	w := newMacTestServer(t)
	owner := newMacTestServer(t)
	pub := owner.rtc.pubB64
	if r := rawPair(w, map[string]any{"code": workerCode(t, w, ""), "pub": pub, "kind": "mac", "peer": macPeerVer}); r.Code != 403 {
		t.Fatalf("휴대폰 번호로 Mac 짝이 됨: %d", r.Code)
	}
	if r := rawPair(w, map[string]any{"code": workerCode(t, w, "worker"), "pub": pub, "kind": "web"}); r.Code != 403 {
		t.Fatalf("Mac 번호로 휴대폰 짝이 됨: %d", r.Code)
	}
	if r := rawPair(w, map[string]any{"code": workerCode(t, w, "worker"), "pub": pub, "kind": "mac"}); r.Code != http.StatusUpgradeRequired {
		t.Fatalf("판 없는 주인을 받음: %d", r.Code)
	}
	r := rawPair(w, map[string]any{"code": workerCode(t, w, "worker"), "pub": pub, "kind": "mac", "peer": macPeerVer, "name": "owner"})
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"peer":1`) {
		t.Fatalf("Mac 짝 실패: %d %s", r.Code, r.Body)
	}
	devs := w.rtc.devices
	if len(devs) != 1 || devs[0].Kind != "mac" || !devs[0].Pending {
		t.Fatalf("Mac 기기 기록: %+v", devs)
	}
	// 둘째 Mac 기기는 안 됨(번호 만들기부터 409)
	if c := do(w, "GET", "/api/rtc/pairing?purpose=worker", nil).Code; c != http.StatusConflict {
		t.Fatalf("Mac 기기가 있는데 일꾼 번호가 나옴: %d", c)
	}
	// 10분 지난 승인 대기 Mac 기기는 지움
	w.rtc.mu.Lock()
	w.rtc.devices[0].PairedAt = time.Now().Add(-11 * time.Minute)
	w.rtc.mu.Unlock()
	w.rtc.dropStalePendingMacs()
	if len(w.rtc.devices) != 0 {
		t.Fatal("승인 없는 Mac 기기가 10분 뒤에도 남음")
	}
}

// 필수 ③: 사슬 거절 — 일꾼은 주인이 못 되고, 주인은 일꾼이 못 된다.
func TestMacChainRefused(t *testing.T) {
	w := newMacTestServer(t)
	owner := newMacTestServer(t)
	wire(owner, w)
	if r := do(owner, "POST", "/api/macs/pair", map[string]string{"code": workerCode(t, w, "worker")}); r.Code != 200 {
		t.Fatalf("짝: %d %s", r.Code, r.Body)
	}
	// 일꾼(Mac 기기 있음)이 주인이 되려 함
	if r := do(w, "POST", "/api/macs/pair", map[string]string{"code": "123456"}); r.Code != http.StatusConflict {
		t.Fatalf("일꾼이 주인이 됨: %d", r.Code)
	}
	// 주인(일꾼 있음)이 일꾼이 되려 함
	if c := do(owner, "GET", "/api/rtc/pairing?purpose=worker", nil).Code; c != http.StatusConflict {
		t.Fatalf("주인이 일꾼 번호를 냄: %d", c)
	}
	// 주인은 일꾼 하나만
	if r := do(owner, "POST", "/api/macs/pair", map[string]string{"code": "123456"}); r.Code != http.StatusConflict {
		t.Fatalf("일꾼 둘째: %d", r.Code)
	}
}

// 판 맞추기(감사 ②): peer 없는 옛 일꾼 답은 「일꾼 Mac도 1.2.0 이상」으로 막는다.
func TestMacOldWorkerRefused(t *testing.T) {
	owner := newMacTestServer(t)
	other := newMacTestServer(t)
	owner.macs.signal = func(ctx context.Context, path, mac string, body []byte) (int, []byte, error) {
		b, _ := json.Marshal(map[string]any{"device": "dev-x", "macPub": other.rtc.pubB64, "macId": macID(other.rtc.pubB64), "name": "old"})
		return 200, b, nil
	}
	r := do(owner, "POST", "/api/macs/pair", map[string]string{"code": "123456"})
	if r.Code != http.StatusUpgradeRequired || !strings.Contains(r.Body.String(), "1.2.0") {
		t.Fatalf("옛 일꾼을 받음: %d %s", r.Code, r.Body)
	}
	if owner.macs.count() != 0 {
		t.Fatal("옛 일꾼이 기록됨")
	}
}

func waitState(t *testing.T, s *Server, want string, d time.Duration) {
	t.Helper()
	end := time.Now().Add(d)
	var last string
	for time.Now().Before(end) {
		var ms []macView
		_ = json.Unmarshal(do(s, "GET", "/api/macs", nil).Body.Bytes(), &ms)
		if len(ms) == 1 {
			last = ms[0].State
			if last == want {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("상태 %s를 기다렸지만 %s", want, last)
}

// 끝까지: 짝 → 지문 → 일꾼 승인 → 주인 확인 → 연결 → 목록(?v= same) → choices → 다리 → 끊기 → 재연결 거절(필수 ①·④).
func TestMacEndToEnd(t *testing.T) {
	w := newMacTestServer(t)
	owner := newMacTestServer(t)
	wire(owner, w)
	r := do(owner, "POST", "/api/macs/pair", map[string]string{"code": workerCode(t, w, "worker")})
	if r.Code != 200 {
		t.Fatalf("짝: %d %s", r.Code, r.Body)
	}
	var p struct{ ID, WorkerFp, SelfFp string }
	_ = json.Unmarshal(r.Body.Bytes(), &p)
	if p.ID != macID(w.rtc.pubB64) || p.WorkerFp != keyFP(w.rtc.pubB64) || p.SelfFp != keyFP(owner.rtc.pubB64) {
		t.Fatalf("지문·id가 맞지 않음: %+v", p)
	}
	waitState(t, owner, linkConfirm, time.Second)
	// 주인 확인 → 일꾼 승인 전이라 pending
	do(owner, "POST", "/api/macs/"+p.ID+"/confirm", nil)
	waitState(t, owner, linkPending, 5*time.Second)
	dev := w.rtc.devices[0].ID
	// 승인은 일꾼 화면(주 토큰)에서만
	if c := do(w, "POST", "/api/rtc/devices/"+dev+"/approve", nil).Code; c != 200 {
		t.Fatalf("승인: %d", c)
	}
	waitState(t, owner, linkOnline, 20*time.Second)

	// 목록 ?v=: 두 번째 일꾼 답은 same(필수 ①). 주인 화면이 v를 들고 오면 same
	r = do(owner, "GET", "/api/macs/"+p.ID+"/sessions", nil)
	var l1 struct {
		V        string
		Sessions json.RawMessage
		Stale    bool
	}
	_ = json.Unmarshal(r.Body.Bytes(), &l1)
	if r.Code != 200 || l1.V == "" || l1.Stale || string(l1.Sessions) != "[]" {
		t.Fatalf("목록: %d %s", r.Code, r.Body)
	}
	if r := do(owner, "GET", "/api/macs/"+p.ID+"/sessions?v="+l1.V, nil); !strings.Contains(r.Body.String(), `"same":true`) {
		t.Fatalf("같은 판인데 목록을 다시 보냄: %s", r.Body)
	}
	// choices: 일꾼의 프로젝트·에이전트
	r = do(owner, "GET", "/api/macs/"+p.ID+"/choices", nil)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"agents"`) || !strings.Contains(r.Body.String(), `"shell":true`) {
		t.Fatalf("choices: %d %s", r.Code, r.Body)
	}
	// 경로가 유효하면 없는 한글 세션도 영문과 같이 404다. 이중 경로 구분자는 거부한다.
	for _, tc := range []struct {
		id   string
		want int
	}{{"Z-99", 404}, {"%EA%B8%B0-99", 404}, {"Z%2F99", 400}} {
		if c := do(owner, "POST", "/api/macs/"+p.ID+"/api/sessions/"+tc.id+"/input", map[string]string{"text": "test"}).Code; c != tc.want {
			t.Fatalf("proxy %s: %d want %d", tc.id, c, tc.want)
		}
	}
	// 프록시: 일꾼의 「이 Mac만」 경로는 주인도 못 부름
	if c := do(owner, "GET", "/api/macs/"+p.ID+"/api/rtc/devices", nil).Code; c != 403 {
		t.Fatalf("일꾼 기기 목록이 주인에게 열림: %d", c)
	}
	if c := do(owner, "POST", "/api/macs/"+p.ID+"/api/remote", map[string]bool{"on": false}).Code; c != 403 {
		t.Fatalf("주인이 일꾼 원격 끄기를 부름: %d", c)
	}
	// 일꾼 메뉴바 activity
	var dl struct {
		Activity map[string]struct{ Viewing int } `json:"activity"`
	}
	_ = json.Unmarshal(do(w, "GET", "/api/rtc/devices", nil).Body.Bytes(), &dl)
	if _, ok := dl.Activity[dev]; !ok {
		t.Fatalf("activity에 Mac 기기가 없음: %+v", dl)
	}

	// 다리: 없는 세션 → exited
	srv := httptest.NewServer(owner.mux)
	defer srv.Close()
	hdr := http.Header{"Authorization": {"Bearer " + owner.token}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/macs/"+p.ID+"/sessions/Z-99/ws", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	_, msg, err := c.Read(ctx)
	if err != nil || string(msg) != `{"type":"exited"}` {
		t.Fatalf("없는 세션 다리: %s %v", msg, err)
	}
	c.CloseNow()

	// 필수 ④: 일꾼에서 끊기 → 바로 닫힘 → 주인 revoked, 다시 offer는 unpaired
	if c := do(w, "DELETE", "/api/rtc/devices/"+dev, nil).Code; c != 200 {
		t.Fatalf("끊기: %d", c)
	}
	waitState(t, owner, linkRevoked, 40*time.Second)
	if r := do(owner, "GET", "/api/macs/"+p.ID+"/sessions", nil); !strings.Contains(r.Body.String(), `"stale":true`) {
		t.Fatalf("끊긴 뒤 목록이 stale이 아님: %s", r.Body)
	}
	rec, _ := owner.macs.rec(p.ID)
	if err := newMacLink(owner.macs, p.ID).connect(rec); err == nil || !strings.Contains(err.Error(), "unpaired") {
		t.Fatalf("끊은 뒤 재연결이 됨: %v", err)
	}
}

// 주인 빼기: 일꾼에도 알려 일꾼 기록이 지워진다(/api/peer/leave).
func TestMacOwnerRemove(t *testing.T) {
	w := newMacTestServer(t)
	owner := newMacTestServer(t)
	wire(owner, w)
	r := do(owner, "POST", "/api/macs/pair", map[string]string{"code": workerCode(t, w, "worker")})
	var p struct{ ID string }
	_ = json.Unmarshal(r.Body.Bytes(), &p)
	do(w, "POST", "/api/rtc/devices/"+w.rtc.devices[0].ID+"/approve", nil)
	do(owner, "POST", "/api/macs/"+p.ID+"/confirm", nil)
	waitState(t, owner, linkOnline, 20*time.Second)
	r = do(owner, "DELETE", "/api/macs/"+p.ID, nil)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"told":true`) {
		t.Fatalf("빼기: %d %s", r.Code, r.Body)
	}
	if w.rtc.hasMacDevice() || owner.macs.count() != 0 {
		t.Fatal("빼기 뒤 기록이 남음")
	}
}

// 휴대폰(device:)과 일반 기기는 /api/macs*·/api/peer/leave를 못 부른다.
func TestMacActorChecks(t *testing.T) {
	s := newMacTestServer(t)
	ctx := context.WithValue(context.Background(), rtcAuthKey{}, "dev-phone")
	for _, p := range []string{"/api/macs", "/api/macs/x/sessions", "/api/macs/x/choices"} {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest("GET", p, nil).WithContext(ctx))
		if w.Code != 403 {
			t.Fatalf("휴대폰이 %s를 부름: %d", p, w.Code)
		}
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/peer/leave", nil).WithContext(ctx))
	if w.Code != 403 {
		t.Fatalf("휴대폰이 peer/leave를 부름: %d", w.Code)
	}
	// 토큰 없음 → 401
	w = httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/macs", nil))
	if w.Code != 401 {
		t.Fatalf("토큰 없이 /api/macs: %d", w.Code)
	}
}

// 다리 이어 받기: 겹친 출력은 빼고 빠진 것만(다시 붙을 때 sub를 가장 앞 위치로 다시 보내도 중복 없음).
func TestBridgeOutputDedup(t *testing.T) {
	l := newMacLink(&macHub{}, "m")
	a := &bridge{off: 0, out: make(chan wsFrame, 8)}
	b := &bridge{off: 5, out: make(chan wsFrame, 8)}
	l.bridges["R-1"] = map[*bridge]struct{}{a: {}, b: {}}
	l.output("R-1", 8, []byte("01234567"))
	if f := <-a.out; string(f.b) != "01234567" {
		t.Fatalf("a: %q", f.b)
	}
	if f := <-b.out; string(f.b) != "567" {
		t.Fatalf("b: %q", f.b)
	}
	l.output("R-1", 8, []byte("01234567")) // 다시 받은 같은 조각
	if len(a.out)+len(b.out) != 0 {
		t.Fatal("겹친 출력을 다시 보냄")
	}
}

func TestOtherMacTicket(t *testing.T) {
	for in, want := range map[string]bool{"M2·R-03": true, "M2 R-03": true, "R-09-R25": false, "H-12": false, "MAC9·R-1": false} {
		if otherMacTicket(in) != want {
			t.Fatalf("%s: %v", in, !want)
		}
	}
}

// 일꾼 라이선스가 막히면(402 license) state가 offline이 아니라 license(감사 권고).
func TestMacLicenseState(t *testing.T) {
	owner := newMacTestServer(t)
	other := newMacTestServer(t)
	owner.macs.signal = func(ctx context.Context, path, mac string, body []byte) (int, []byte, error) {
		return http.StatusPaymentRequired, []byte(`{"error":"Mac에서 Railpunch 상태를 확인하세요","code":"license"}`), nil
	}
	id := macID(other.rtc.pubB64)
	owner.macs.mu.Lock()
	owner.macs.recs = append(owner.macs.recs, workerRec{ID: id, Pub: other.rtc.pubB64, Short: "M2", Device: "dev-x", Confirmed: true})
	owner.macs.startLocked(id)
	owner.macs.mu.Unlock()
	waitState(t, owner, linkLicense, 10*time.Second)
}

// 감춤 스위치: 배포판(1.2.0 전)은 features.multiMac=false, 주인·일꾼 입구가 모두 404. 개발판은 켬.
func TestMultiMacHiddenInRelease(t *testing.T) {
	if multiMacInRelease {
		t.Skip("배포판에서 여러 Mac을 켠 판")
	}
	rel, err := newServer(serverCfg{Addr: "127.0.0.1:4401", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir(), Edition: "release"})
	if err != nil {
		t.Fatal(err)
	}
	dev := newMacTestServer(t)
	feat := func(s *Server) string {
		var out struct{ Features map[string]bool }
		r := do(s, "GET", "/api/system", nil)
		_ = json.Unmarshal(r.Body.Bytes(), &out)
		return strconv.FormatBool(out.Features["multiMac"]) + "/" + strconv.Itoa(r.Code)
	}
	if got := feat(rel); got != "false/200" {
		t.Fatalf("배포판 features.multiMac: %s", got)
	}
	if got := feat(dev); got != "true/200" {
		t.Fatalf("개발판 features.multiMac: %s", got)
	}
	for _, c := range []struct{ m, p string }{{"GET", "/api/macs"}, {"POST", "/api/macs/pair"}, {"GET", "/api/macs/x/sessions"}, {"GET", "/api/macs/x/api/sessions"}, {"GET", "/api/rtc/pairing?purpose=worker"}, {"POST", "/api/peer/leave"}} {
		if r := do(rel, c.m, c.p, nil); r.Code != 404 {
			t.Fatalf("배포판 %s %s: %d", c.m, c.p, r.Code)
		}
	}
	// kind mac 짝 거절(휴대폰 번호를 써도, 번호 검사 전에)
	code := workerCode(t, rel, "")
	if r := rawPair(rel, map[string]any{"code": code, "pub": dev.rtc.pubB64, "kind": "mac", "peer": macPeerVer}); r.Code == 200 {
		t.Fatalf("배포판이 Mac 짝을 받음: %d", r.Code)
	} else if r.Code != 404 {
		t.Fatalf("배포판 Mac 짝: %d %s", r.Code, r.Body)
	}
	if rel.rtc.hasMacDevice() || rel.macs != nil {
		t.Fatal("배포판에 Mac 기기·일꾼 목록이 생김")
	}
	// 개발판은 지금과 같다
	if r := do(dev, "GET", "/api/macs", nil); r.Code != 200 {
		t.Fatalf("개발판 /api/macs: %d", r.Code)
	}
	// selfFp: 개발판 이 Mac 화면에만, 배포판(꺼짐)에는 없음, 휴대폰은 403
	selfFp := func(s *Server) string {
		var out struct{ SelfFp *string }
		r := do(s, "GET", "/api/rtc/devices", nil)
		_ = json.Unmarshal(r.Body.Bytes(), &out)
		if r.Code != 200 {
			return "code " + strconv.Itoa(r.Code)
		}
		if out.SelfFp == nil {
			return "none"
		}
		return *out.SelfFp
	}
	if got := selfFp(dev); got != keyFP(dev.rtc.pubB64) || len(got) != 9 || got[4] != '-' {
		t.Fatalf("개발판 selfFp: %q", got)
	}
	if got := selfFp(rel); got != "none" {
		t.Fatalf("배포판 selfFp: %q", got)
	}
	phone := context.WithValue(context.Background(), rtcAuthKey{}, "dev-phone")
	w := httptest.NewRecorder()
	dev.mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/rtc/devices", nil).WithContext(phone))
	if w.Code != 403 {
		t.Fatalf("휴대폰이 /api/rtc/devices: %d", w.Code)
	}
}

// 검토 꽂는 곳: 주인→일꾼(RTC.peerMsg)·일꾼→주인(macHub.peerMsg) w.·g. 메시지, hello caps 더하기, 기다리는 send.
func TestMacPeerMsgBothWays(t *testing.T) {
	w := newMacTestServer(t)
	owner := newMacTestServer(t)
	wire(owner, w)
	w.rtc.peerCaps.Store(&[]string{"wiki1", "git1"})
	toWorker := make(chan string, 4)
	fw := func(c *rtcConn, typ string, raw []byte) {
		toWorker <- typ
		_ = c.sendWait(context.Background(), []byte(`{"t":"g.done","id":"op-uuid-1","n":1}`))
	}
	w.rtc.peerMsg.Store(&fw)
	toOwner := make(chan string, 4)
	fo := func(l *macLink, typ string, raw []byte) { toOwner <- typ + " " + string(raw) }
	owner.macs.peerMsg.Store(&fo)

	r := do(owner, "POST", "/api/macs/pair", map[string]string{"code": workerCode(t, w, "worker")})
	var p struct{ ID string }
	_ = json.Unmarshal(r.Body.Bytes(), &p)
	do(owner, "POST", "/api/macs/"+p.ID+"/confirm", nil)
	waitState(t, owner, linkPending, 5*time.Second)
	do(w, "POST", "/api/rtc/devices/"+w.rtc.devices[0].ID+"/approve", nil)
	waitState(t, owner, linkOnline, 20*time.Second)
	owner.macs.mu.Lock()
	l := owner.macs.links[p.ID]
	owner.macs.mu.Unlock()
	end := time.Now().Add(3 * time.Second)
	for !l.hasCap("git1") && time.Now().Before(end) {
		time.Sleep(50 * time.Millisecond)
	}
	if !l.hasCap("wiki1") || !l.hasCap("git1") || !l.hasCap("peer-msg") {
		t.Fatalf("hello caps: %v", l.hello.Caps)
	}
	if err := l.sendWait(context.Background(), []byte(`{"t":"w.ack","id":"op-uuid-2","s":3,"off":"x"}`)); err != nil {
		t.Fatal(err)
	}
	// w.key: 맨 위 "c"가 문자열(rtcMsg.c는 uint16) — 열쇠 넘기기 마지막 단계가 버려지던 경우(검토 12/8)
	if err := l.sendWait(context.Background(), []byte(`{"t":"w.key","c":"sealed-b64","r":"x","f":true,"ts":"now"}`)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"w.ack", "w.key"} { // 맨 위 칸 타입이 rtcMsg와 달라도 버려지지 않아야(12/8 실기)
		select {
		case got := <-toWorker:
			if got != want {
				t.Fatalf("일꾼이 받은 것: %s, 기대 %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("일꾼이 %s를 못 받음", want)
		}
	}
	select {
	case got := <-toOwner:
		if got != `g.done {"t":"g.done","id":"op-uuid-1","n":1}` { // 주인 쪽도 맨 위 id가 문자열이어도
			t.Fatalf("주인이 받은 것: %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("주인이 g.done을 못 받음")
	}
}

// 중계 강제(RAILPUNCH_PEER_RELAY=1)는 개발판에서만.
func TestPeerRelayOnlyDevEdition(t *testing.T) {
	t.Setenv("RAILPUNCH_PEER_RELAY", "1")
	dev := &macHub{s: &Server{edition: "dev"}}
	rel := &macHub{s: &Server{edition: "release"}}
	if dev.peerConfig(nil).ICETransportPolicy != webrtc.ICETransportPolicyRelay {
		t.Fatal("개발판인데 중계만 쓰지 않음")
	}
	if rel.peerConfig(nil).ICETransportPolicy == webrtc.ICETransportPolicyRelay {
		t.Fatal("배포판이 RAILPUNCH_PEER_RELAY를 봄")
	}
	t.Setenv("RAILPUNCH_PEER_RELAY", "")
	if dev.peerConfig(nil).ICETransportPolicy == webrtc.ICETransportPolicyRelay {
		t.Fatal("스위치 없이 중계만 씀")
	}
}

// RAILPUNCH_WIKI_HOME(위키 폴더만 옮김)은 개발판·절대 경로에서만.
func TestWikiHomeDevOnly(t *testing.T) {
	t.Setenv("RAILPUNCH_WIKI_HOME", "/tmp/rp-wiki-test")
	if got := wikiHome("dev", "/Users/x"); got != "/tmp/rp-wiki-test" {
		t.Fatalf("개발판: %s", got)
	}
	if got := wikiHome("release", "/Users/x"); got != "/Users/x" {
		t.Fatalf("배포판이 WIKI_HOME을 봄: %s", got)
	}
	t.Setenv("RAILPUNCH_WIKI_HOME", "rel/path")
	if got := wikiHome("dev", "/Users/x"); got != "/Users/x" {
		t.Fatalf("상대 경로를 받음: %s", got)
	}
}

// 신호 응답 전에 다른 창에서 같은 방향·반대 방향으로 연결해도 세 번째 컴퓨터가 들어오면 안 된다.
func TestMacPairReservation(t *testing.T) {
	a, b, c := newMacTestServer(t), newMacTestServer(t), newMacTestServer(t)
	old := workerCode(t, a, "worker")
	start, release, done := make(chan struct{}), make(chan struct{}), make(chan int, 1)
	a.macs.signal = func(ctx context.Context, path, mac string, body []byte) (int, []byte, error) {
		select {
		case <-start:
			return 502, nil, nil
		default:
			close(start)
		}
		<-release
		return 503, nil, nil
	}
	pair := func() int { return do(a, "POST", "/api/macs/pair", map[string]string{"code": "123456"}).Code }
	go func() { done <- pair() }()
	select {
	case <-start:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("pair did not start")
	}
	if got := pair(); got != 409 {
		t.Errorf("second outgoing: %d", got)
	}
	if got := do(a, "GET", "/api/rtc/pairing?purpose=worker", nil).Code; got != 409 {
		t.Errorf("reverse code: %d", got)
	}
	wire(c, a)
	if got := do(c, "POST", "/api/macs/pair", map[string]string{"code": old}).Code; got != 409 {
		t.Errorf("old reverse code: %d", got)
	}
	if got := do(a, "GET", "/api/rtc/pairing", nil).Code; got != 200 {
		t.Errorf("phone: %d", got)
	}
	close(release)
	if got := <-done; got != 503 {
		t.Fatal(got)
	}
	wire(a, b)
	if got := do(a, "POST", "/api/macs/pair", map[string]string{"code": workerCode(t, b, "worker")}).Code; got != 200 {
		t.Fatalf("retry: %d", got)
	}
	if a.macs.count() != 1 || a.rtc.hasMacDevice() {
		t.Fatal("invalid role or count")
	}
}
