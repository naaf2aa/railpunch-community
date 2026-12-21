package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// ⑦ 휴대폰 두 Mac 한 목록 — 주인 입구·일꾼 2차·다리(설계 문서 8·9절).

// phoneDo: 주인에 휴대폰(데이터 채널 req와 같은 문맥)으로 부른다.
func phoneDo(s *Server, dev, method, path string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req = req.WithContext(context.WithValue(req.Context(), rtcAuthKey{}, dev))
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, req)
	return w
}

func codeOf(w *httptest.ResponseRecorder) string {
	var x struct{ Code string }
	_ = json.Unmarshal(w.Body.Bytes(), &x)
	return x.Code
}

// pairOnline: 주인·일꾼 짝을 online까지. 일꾼 id와 일꾼 쪽 주인 기기 id.
func pairOnline(t *testing.T) (owner, w *Server, id, masterDev string) {
	t.Helper()
	w = newMacTestServer(t)
	owner = newMacTestServer(t)
	wire(owner, w)
	r := do(owner, "POST", "/api/macs/pair", map[string]string{"code": workerCode(t, w, "worker")})
	var p struct{ ID string }
	_ = json.Unmarshal(r.Body.Bytes(), &p)
	waitState(t, owner, linkConfirm, time.Second)
	do(owner, "POST", "/api/macs/"+p.ID+"/confirm", nil)
	waitState(t, owner, linkPending, 5*time.Second)
	masterDev = w.rtc.devices[0].ID
	do(w, "POST", "/api/rtc/devices/"+masterDev+"/approve", nil)
	waitState(t, owner, linkOnline, 20*time.Second)
	return owner, w, p.ID, masterDev
}

func auditHas(t *testing.T, s *Server, actor, action string) bool {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(s.state, "audit.log"))
	for _, ln := range strings.Split(string(b), "\n") {
		var e struct{ Actor, Action string }
		if json.Unmarshal([]byte(ln), &e) == nil && e.Actor == actor && e.Action == action {
			return true
		}
	}
	return false
}

func TestPhoneViaEndToEnd(t *testing.T) {
	owner, w, id, master := pairOnline(t)
	owner.rtc.mu.Lock()
	owner.rtc.devices = append(owner.rtc.devices, rtcDevice{ID: "p1", Kind: "web"}, rtcDevice{ID: "p2", Kind: "app", Pending: true})
	owner.rtc.mu.Unlock()
	base := "/api/macs/" + id

	// 단추 꺼짐(기본): 목록부터 phone-macs-off
	if r := phoneDo(owner, "p1", "GET", "/api/macs", nil); r.Code != 403 || codeOf(r) != "phone-macs-off" {
		t.Fatalf("꺼진 휴대폰: %d %s", r.Code, r.Body)
	}
	if c := viaCall(owner, "p1", "mac", true); c != 200 {
		t.Fatalf("켜기: %d", c)
	}
	viaCall(owner, "p2", "mac", true) // 승인 전 기기는 켜지지 않는다
	if r := phoneDo(owner, "p2", "GET", "/api/macs", nil); r.Code != 403 {
		t.Fatalf("승인 전 휴대폰: %d", r.Code)
	}
	// 허용: 목록·세션 목록·choices
	for _, p := range []string{"/api/macs", base + "/sessions", base + "/choices", base + "/api/sessions", base + "/api/shelf"} {
		if r := phoneDo(owner, "p1", "GET", p, nil); r.Code != 200 {
			t.Fatalf("허용 %s: %d %s", p, r.Code, r.Body)
		}
	}
	// 주인 1차: Mac 관리·다리 웹소켓은 휴대폰에 없다
	for _, c := range []struct{ m, p string }{
		{"POST", "/api/macs/pair"}, {"POST", base + "/confirm"}, {"PATCH", base}, {"DELETE", base},
		{"GET", base + "/sessions/s1/ws"},
	} {
		if r := phoneDo(owner, "p1", c.m, c.p, map[string]string{}); r.Code != 403 {
			t.Fatalf("관리 경로 %s %s: %d", c.m, c.p, r.Code)
		}
	}
	// 프록시: 표 밖과 우회 모양은 not-allowed(일꾼에 닿지 않음)
	for _, c := range []struct{ m, p string }{
		{"GET", base + "/api/rtc/devices"}, {"POST", base + "/api/remote"}, {"GET", base + "/api/license"},
		{"GET", base + "/api/projects/p/fs/tree"}, {"PUT", base + "/api/projects/p/fs/file"},
		{"POST", base + "/api/sessions/s1/git/push"}, {"GET", base + "/api/git/settings"},
		{"GET", base + "/api/pii"}, {"GET", base + "/api/system"}, {"GET", base + "/api/messages"},
		{"GET", base + "/api/peer/wiki"}, {"POST", base + "/api/peer/wiki/key/accept"},
		{"POST", base + "/api/sessions/s1%2Fask%2Fanswer"}, {"POST", base + "/api/sessions/s1%252Finput"},
		{"GET", base + "/api/sessions/s1/ask/answer"},
	} {
		if r := phoneDo(owner, "p1", c.m, c.p, map[string]string{}); r.Code != 403 || codeOf(r) != "not-allowed" {
			t.Fatalf("막을 경로 %s %s: %d %s", c.m, c.p, r.Code, r.Body)
		}
	}
	// 정리 뒤 통과(끝 /, 쿼리) → 일꾼까지 가서 일꾼 답(없는 세션 404)
	if r := phoneDo(owner, "p1", "POST", base+"/api/sessions/Z-99/ask/answer/?x=1", map[string]string{"id": "a"}); r.Code == 403 {
		t.Fatalf("정리 뒤 막힘: %d %s", r.Code, r.Body)
	}
	// 끝내기: 주인 audit(phone-end, 휴대폰 actor)·일꾼 audit(device:<주인>/phone:p1)
	phoneDo(owner, "p1", "POST", base+"/api/sessions/Z-99/end", nil)
	if !auditHas(t, owner, "device:p1", "phone-end") {
		t.Fatal("주인 감사에 휴대폰 끝내기가 없음")
	}
	if !auditHas(t, w, "device:"+master+"/phone:p1", "phone-via") {
		t.Fatal("일꾼 감사에 휴대폰 경유가 없음")
	}
	// ⑧ 사람 보내기도 휴대폰에서(없는 세션은 일꾼 404 그대로)
	if r := phoneDo(owner, "p1", "POST", base+"/sessions/Z-99/message", map[string]string{"text": "x"}); r.Code != 404 {
		t.Fatalf("휴대폰 보내기: %d %s", r.Code, r.Body)
	}
	// 새 세션: choices 밖 프로젝트는 not-allowed, 아는 칸만 남김
	if r := phoneDo(owner, "p1", "POST", base+"/api/sessions", map[string]string{"project": "없는-프로젝트", "agent": "zsh"}); r.Code != 403 || codeOf(r) != "not-allowed" {
		t.Fatalf("choices 밖: %d %s", r.Code, r.Body)
	}
	l := owner.macs.link(id)
	via := &viaTag{K: "phone", Dev: "p1"}
	b, st := owner.macs.phoneCreateBody(context.Background(), l, []byte(`{"project":"`+DefaultID+`","agent":"zsh","cwd":"/etc","root":"/","dir":"/tmp"}`), "", via)
	if st != 200 || strings.Contains(string(b), "cwd") || strings.Contains(string(b), "root") || strings.Contains(string(b), "dir") || !strings.Contains(string(b), `"agent":"zsh"`) {
		t.Fatalf("새 세션 본문: %d %s", st, b)
	}

	// 일꾼 2차(주인 허용 목록을 비운 것과 같음: 주인 입구를 건너 바로 via를 실어 보냄)
	ctx := context.Background()
	for _, c := range []struct{ m, p string }{{"GET", "/api/rtc/devices"}, {"POST", "/api/peer/leave"}, {"GET", "/api/sessions/s1/ask/../../rtc/devices"}, {"GET", "/api/peer/wiki"}} {
		res, err := l.callVia(ctx, c.m, c.p, nil, "", via)
		if c.p == "/api/sessions/s1/ask/../../rtc/devices" && err == nil && res.Status == 400 { // 정규화되지 않은 경로는 채널 검사가 먼저 막음(보안 점검 ③)
			continue
		}
		if err != nil || res.Status != 403 || (!strings.HasPrefix(c.p, "/api/rtc/") && !strings.Contains(string(res.Body), "not-allowed")) { // /api/rtc/는 일꾼 원래 검사가 먼저 막음
			t.Fatalf("일꾼 2차 %s %s: %v %d %s", c.m, c.p, err, res.Status, res.Body)
		}
	}
	if _, ok := w.rtc.device(master), true; !ok || w.rtc.hasMacDevice() == false {
		t.Fatal("2차 검사 시험이 주인 기기를 지움")
	}
	// via-off: 일꾼이 끄면 via 요청은 via-off, 주인은 hello로 알아 휴대폰 다리를 걸지 않음
	if c := do(w, "POST", "/api/peer/via", map[string]bool{"on": false}).Code; c != 200 {
		t.Fatalf("via 끄기: %d", c)
	}
	res, err := l.callVia(ctx, "GET", "/api/sessions", nil, "", via)
	if err != nil || res.Status != 403 || !strings.Contains(string(res.Body), "via-off") {
		t.Fatalf("via-off: %v %d %s", err, res.Status, res.Body)
	}
	if res, _ := l.call(ctx, "GET", "/api/sessions", nil, ""); res.Status != 200 { // 주인 Mac 화면 길은 그대로
		t.Fatalf("via 끔이 주인 화면까지 막음: %d", res.Status)
	}
	for end := time.Now().Add(5 * time.Second); !l.noVia.Load() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if !l.noVia.Load() {
		t.Fatal("주인이 일꾼 via-off를 모름")
	}
	if r := phoneDo(owner, "p1", "GET", base+"/sessions", nil); r.Code != 200 || !strings.Contains(r.Body.String(), `"stale":true`) {
		t.Fatalf("via-off 뒤 휴대폰 목록: %d %s", r.Code, r.Body)
	}
	do(w, "POST", "/api/peer/via", map[string]bool{"on": true})
	for end := time.Now().Add(5 * time.Second); l.noVia.Load() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}

	// 다리: 없는 세션 sub → 일꾼 exit → 휴대폰에 「<mac>/<sid>」 exit
	var mu sync.Mutex
	var got []string
	conn := &rtcConn{r: owner.rtc, device: "p1", subs: map[string]context.CancelFunc{}, sink: func(b []byte) {
		mu.Lock()
		got = append(got, string(b))
		mu.Unlock()
	}}
	conn.phoneFrame(rtcMsg{T: "sub", S: id + "/Z-99"})
	want := `{"s":"` + id + `/Z-99","t":"exit"}`
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		mu.Lock()
		ok := len(got) > 0 && got[len(got)-1] == want
		mu.Unlock()
		if ok {
			return
		}
	}
	t.Fatalf("없는 세션 다리: %q", got)
}

// 다리 단위(연결 없이): 엄격 검사·끊김 알림·출력 'o' 머리·ctl 옮기기·짝 끊김 exit·단추 끄기·연결 닫기.
func TestPhoneBridgeUnit(t *testing.T) {
	s := newMacTestServer(t)
	const mac = "dc6ccpbkie57er2vvcf5xpu33u"
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "p1", Kind: "web", ViaMacs: true})
	s.rtc.mu.Unlock()
	s.macs.mu.Lock()
	s.macs.recs = append(s.macs.recs, workerRec{ID: mac, Confirmed: true, Short: "M2"})
	l := newMacLink(s.macs, mac) // 돌리지 않음: offline
	s.macs.links[mac] = l
	s.macs.mu.Unlock()

	var mu, gate sync.Mutex // gate를 잡으면 휴대폰이 느린 것처럼 멈춘다
	var got [][]byte
	pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	conn := &rtcConn{r: s.rtc, device: "p1", pc: pc, subs: map[string]context.CancelFunc{}, sink: func(b []byte) {
		gate.Lock()
		gate.Unlock()
		mu.Lock()
		got = append(got, b)
		mu.Unlock()
	}}
	take := func() [][]byte {
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
	nBridges := func() int {
		l.mu.Lock()
		defer l.mu.Unlock()
		n := 0
		for _, m := range l.bridges {
			n += len(m)
		}
		return n
	}
	// 엄격 검사: 모두 exit, 다리 없음
	for _, k := range []string{strings.ToUpper(mac) + "/s1", "x/s1", mac + "/s1/x", mac + "/../s1", mac + "/", "aaaaaaaaaaaaaaaaaaaaaaaaaa/s1"} {
		conn.phoneFrame(rtcMsg{T: "sub", S: k})
		if out := take(); len(out) != 1 || !strings.Contains(string(out[0]), `"t":"exit"`) || nBridges() != 0 {
			t.Fatalf("%s: %q 다리 %d", k, out, nBridges())
		}
	}
	key := mac + "/기-01" // 한글 세션 id도
	conn.phoneFrame(rtcMsg{T: "sub", S: key, Off: 5})
	if out := take(); len(out) != 1 || string(out[0]) != `{"s":"`+key+`","state":"offline","t":"link"}` || nBridges() != 1 {
		t.Fatalf("끊긴 링크 sub: %q 다리 %d", out, nBridges())
	}
	// 출력: 'o' · 길이 · 「<mac>/<sid>」 · 끝 위치 · 빠진 부분만(off 5부터)
	l.output("기-01", 12, []byte("0123456789AB")[2:])
	out := take()
	if len(out) != 1 || out[0][0] != 'o' || int(out[0][1]) != len(key) || string(out[0][2:2+len(key)]) != key {
		t.Fatalf("o 프레임 머리: %q", out)
	}
	if end := binary.BigEndian.Uint64(out[0][2+len(key):]); end != 12 || string(out[0][10+len(key):]) != "56789AB" {
		t.Fatalf("o 프레임 몸: end %d %q", end, out[0][10+len(key):])
	}
	// ctl·link는 데이터 채널 꼴로
	l.broadcast("기-01", []byte(`{"type":"ctl","owner":"x","you":true}`))
	l.broadcast("기-01", linkMsg(linkOnline))
	out = take()
	if len(out) != 2 || string(out[0]) != `{"owner":"x","s":"`+key+`","t":"ctl","you":true}` || string(out[1]) != `{"s":"`+key+`","state":"online","t":"link"}` {
		t.Fatalf("ctl·link: %q", out)
	}
	// 짝 끊김(revoked) → exit, 다리 거둠. 휴대폰이 느려 쌓임이 꽉 차 있어도 exit가 간다(검토 1)
	gate.Lock()
	l.mu.Lock()
	for b := range l.bridges["기-01"] {
		for len(b.out) < cap(b.out) {
			b.out <- wsFrame{bin: true, b: []byte("x"), end: 1}
		}
	}
	l.mu.Unlock()
	time.Sleep(20 * time.Millisecond) // 다리가 한 조각을 쥐고 휴대폰 앞에서 멈춤
	l.mu.Lock()
	for b := range l.bridges["기-01"] {
		for len(b.out) < cap(b.out) {
			b.out <- wsFrame{bin: true, b: []byte("x"), end: 1}
		}
	}
	l.mu.Unlock()
	s.macs.markRevoked(mac)
	gate.Unlock()
	out = take()
	if len(out) == 0 || len(out) > 2 || string(out[len(out)-1]) != `{"s":"`+key+`","t":"exit"}` || nBridges() != 0 {
		t.Fatalf("revoked(꽉 찬 다리): %d개, 끝 %q, 다리 %d", len(out), out[len(out)-1:], nBridges())
	}
	if conn.phoneFrame(rtcMsg{T: "sub", S: key}); nBridges() != 0 {
		t.Fatal("revoked 일꾼에 다리가 걸림")
	}
	take()
	s.macs.update(mac, func(r *workerRec) { r.Revoked = false })

	// 단추 끄기 → 다리 닫힘
	conn.phoneFrame(rtcMsg{T: "sub", S: key})
	s.rtc.mu.Lock()
	s.rtc.conns["p1"] = conn
	s.rtc.mu.Unlock()
	take()
	if viaCall(s, "p1", "mac", false); nBridges() != 0 {
		t.Fatalf("단추 끈 뒤 다리 %d", nBridges())
	}
	if out := take(); len(out) != 1 || string(out[0]) != `{"s":"`+key+`","t":"exit"}` { // 휴대폰에도 끝을 알림(검토 2)
		t.Fatalf("단추 끈 뒤 휴대폰 알림: %q", out)
	}
	// 단추 꺼진 휴대폰은 sub도 exit
	conn.phoneFrame(rtcMsg{T: "sub", S: key})
	if out := take(); len(out) == 0 || !strings.Contains(string(out[len(out)-1]), `"t":"exit"`) || nBridges() != 0 {
		t.Fatalf("꺼진 휴대폰 sub: %q", out)
	}
	// 연결 닫기(휴대폰 지우기와 같은 길) → 다리 닫힘. unsub도 다리를 거둠
	viaCall(s, "p1", "mac", true)
	conn.phoneFrame(rtcMsg{T: "sub", S: key})
	conn.phoneFrame(rtcMsg{T: "sub", S: mac + "/s2"})
	conn.phoneFrame(rtcMsg{T: "unsub", S: mac + "/s2"})
	if nBridges() != 1 {
		t.Fatalf("unsub 뒤 다리 %d", nBridges())
	}
	conn.close()
	if nBridges() != 0 {
		t.Fatalf("연결 닫은 뒤 다리 %d", nBridges())
	}
}

// via 칸이 rtcMsg 다른 칸과 부딪히지 않는다(12/8 봉투 칸 타입 부딪힘 같은 일 없게).
func TestViaWireCheck(t *testing.T) {
	var m rtcMsg
	raw := `{"t":"req","id":7,"method":"POST","path":"/api/sessions/s1/input","body":{"text":"x"},"lang":"ko","s":"s1","off":3,"d":"x","c":80,"r":24,"f":true,"ts":1.5,"via":{"k":"phone","dev":"p1","name":"Web"}}`
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m.ID != 7 || m.C != 80 || m.Via == nil || m.Via.Dev != "p1" || m.Via.Name != "Web" {
		t.Fatalf("via 프레임: %v %+v", err, m)
	}
	if _, ok := peerMsgType([]byte(raw)); ok {
		t.Fatal("via 프레임이 w.·g.로 갈림")
	}
	// 휴대폰(kind web)이 via를 실어도 일꾼 2차 문맥으로 보지 않는다
	s := newMacTestServer(t)
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "p1", Kind: "web"}, rtcDevice{ID: "m1", Kind: "mac"})
	s.rtc.mu.Unlock()
	if (&rtcConn{r: s.rtc, device: "p1"}).viaFromMaster(m.Via) != nil {
		t.Fatal("휴대폰이 실은 via를 믿음")
	}
	if (&rtcConn{r: s.rtc, device: "m1"}).viaFromMaster(m.Via) == nil {
		t.Fatal("주인이 실은 via를 못 봄")
	}
}

// 기획 12/9(검토 보안 점검 ②): 단추·일꾼 설정 실패에 code.
func TestViaSettingCodes(t *testing.T) {
	s := newMacTestServer(t)
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "p1", Kind: "web"}, rtcDevice{ID: "m1", Kind: "mac"})
	s.rtc.mu.Unlock()
	call := func(f func(http.ResponseWriter, *http.Request), path, id, actor, body string) (int, string) {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		f(w, r)
		var x struct{ Code string }
		_ = json.Unmarshal(w.Body.Bytes(), &x)
		return w.Code, x.Code
	}
	for _, c := range []struct {
		id, actor, body, code string
		st                    int
	}{
		{"p1", "device:p1", `{"on":true}`, "mac-only", 403},
		{"p1", "mac", `{`, "bad-request", 400},
		{"m1", "mac", `{"on":true}`, "not-phone", 404},
	} {
		if st, code := call(s.rtc.setViaMacs, "/api/rtc/devices/"+c.id+"/via", c.id, c.actor, c.body); st != c.st || code != c.code {
			t.Fatalf("단추 %+v: %d %s", c, st, code)
		}
	}
	if st, code := call(s.rtc.setPeerVia, "/api/peer/via", "", "device:m1", `{"on":false}`); st != 403 || code != "mac-only" {
		t.Fatalf("일꾼 설정 휴대폰: %d %s", st, code)
	}
	if st, _ := call(s.rtc.setPeerVia, "/api/peer/via", "", "mac", `{"on":false}`); st != 200 || !s.rtc.noVia() {
		t.Fatalf("일꾼 설정 끄기: %d", st)
	}
}

// 기획 12/9(검토 보안 점검 ①): 위키 열쇠 넘기기 단계마다 감사 한 줄(상대 Mac id·결과 번호만).
func TestWikiKeyAudit(t *testing.T) {
	s := newMacTestServer(t)
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "m1", Kind: "mac"})
	s.rtc.mu.Unlock()
	const mac = "dc6ccpbkie57er2vvcf5xpu33u"
	do(s, "POST", "/api/macs/"+mac+"/wiki/key/offer", nil)   // 연결 없음 → 409
	do(s, "POST", "/api/macs/"+mac+"/wiki/key/cancel", nil)  // 200
	do(s, "POST", "/api/macs/"+mac+"/wiki/key/confirm", nil) // 409
	do(s, "POST", "/api/peer/wiki/key/accept", nil)          // 409
	do(s, "POST", "/api/peer/wiki/key/decline", nil)         // 200
	b, _ := os.ReadFile(filepath.Join(s.state, "audit.log"))
	for _, want := range []string{
		`"action":"wiki-key-offer","actor":"mac","at"`, `"action":"wiki-key-cancel"`, `"action":"wiki-key-confirm"`,
		`"action":"wiki-key-accept"`, `"action":"wiki-key-decline"`,
	} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("감사에 %s 없음:\n%s", want, b)
		}
	}
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e struct{ Action, Target, Detail string }
		_ = json.Unmarshal([]byte(ln), &e)
		if !strings.HasPrefix(e.Action, "wiki-key-") {
			continue
		}
		want := mac
		if e.Action == "wiki-key-accept" || e.Action == "wiki-key-decline" {
			want = "m1"
		}
		if e.Target != want || (e.Detail != "200" && e.Detail != "409") {
			t.Fatalf("감사 줄: %s", ln)
		}
	}
}
