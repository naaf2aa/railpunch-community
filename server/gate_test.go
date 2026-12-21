package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type gateFix struct {
	t      *testing.T
	s      *Server
	g      *Gate
	c, c2  *rtcConn // ph1, ph2
	frames []map[string]any
	now    time.Time
	text   string
	action []byte
}

func newGateFix(t *testing.T) *gateFix {
	t.Helper()
	old := gatePINCost
	gatePINCost = struct{ N, R, P int }{16, 1, 1}
	oldD := gateDescribers["ssh-open"]
	t.Cleanup(func() { gatePINCost = old; gateDescribers["ssh-open"] = oldD })
	f := &gateFix{t: t, now: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC), text: "Air qa@air.local:22에 접속하면 실행: claude", action: []byte("ssh-open\x00r1\x00" + strings.Repeat("h", 32))}
	f.s = &Server{state: t.TempDir(), sessions: map[string]*Session{}}
	paired := f.now.Add(-time.Hour)
	f.s.rtc = &RTC{s: f.s, conns: map[string]*rtcConn{}, devices: []rtcDevice{
		{ID: "ph1", Kind: "web", PairedAt: paired}, {ID: "ph2", Kind: "app", PairedAt: paired}, {ID: "boss", Kind: "mac", PairedAt: paired},
	}}
	f.c = f.conn("ph1")
	f.c2 = f.conn("ph2")
	gateDescribers["ssh-open"] = func(_ *Server, ref string) (string, []byte, error) {
		if ref != "r1" {
			return "", nil, errors.New("not-found")
		}
		return f.text, f.action, nil
	}
	f.restart()
	return f
}

func (f *gateFix) conn(dev string) *rtcConn {
	c := &rtcConn{r: f.s.rtc, device: dev}
	c.sink = func(b []byte) {
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.frames = append(f.frames, m)
	}
	c.pq.Store(&pqChan{})
	f.s.rtc.conns[dev] = c
	return c
}

// restart: 서버를 다시 켠 것처럼 Gate를 새로 읽는다.
func (f *gateFix) restart() {
	gates.Delete(f.s)
	f.g = f.s.gate()
	f.g.now = func() time.Time { return f.now }
	f.t.Cleanup(func() { gates.Delete(f.s) })
}

func (f *gateFix) mac(method, path, body string) *httptest.ResponseRecorder {
	return f.api("mac", method, path, body)
}

func (f *gateFix) api(actor, method, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	for _, r := range f.s.gateRoutes() {
		mux.HandleFunc(r.Pattern, r.H)
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if strings.HasPrefix(actor, "device:") {
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
	} else if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func (f *gateFix) send(c *rtcConn, m gateMsg) map[string]any {
	b, _ := json.Marshal(m)
	f.frames = nil
	f.s.gateFrame(c, b)
	if len(f.frames) == 0 {
		return nil
	}
	return f.frames[len(f.frames)-1]
}

func code(m map[string]any) string {
	if m == nil {
		return "<없음>"
	}
	if m["op"] == "err" {
		return m["code"].(string)
	}
	return m["op"].(string)
}

// enrollPasskey: Mac 화면이 시작 → 휴대폰이 E2E로 등록 결과를 보냄.
func (f *gateFix) enrollPasskey(c *rtcConn, k *fakeKey) {
	f.t.Helper()
	f.frames = nil
	w := f.mac("POST", "/api/gate/devices/"+c.device+"/enroll", `{"method":"passkey"}`)
	if w.Code != 200 || len(f.frames) != 1 {
		f.t.Fatalf("등록 시작: %d %s %v", w.Code, w.Body, f.frames)
	}
	fr := f.frames[0]
	opt := fr["options"].(map[string]any)
	if opt["authenticatorSelection"].(map[string]any)["userVerification"] != "required" || opt["rp"].(map[string]any)["id"] != gateRPID {
		f.t.Fatalf("등록 옵션: %v", opt)
	}
	chal, _ := b64u(opt["challenge"].(string))
	out := f.send(c, gateMsg{Op: "enrolled", Eid: fr["eid"].(string), AttestationObject: b64uEnc(k.attObj(gateRPID, fUPUV|waFlagAT)), ClientDataJSON: b64uEnc(fakeClientData("webauthn.create", chal, appOrigin))})
	if code(out) != "enroll-ok" {
		f.t.Fatalf("등록: %v", out)
	}
}

func (f *gateFix) enrollPIN(c *rtcConn, pin string) {
	f.t.Helper()
	f.frames = nil
	if w := f.mac("POST", "/api/gate/devices/"+c.device+"/enroll", `{"method":"pin"}`); w.Code != 200 {
		f.t.Fatalf("PIN 등록 시작: %d %s", w.Code, w.Body)
	}
	if out := f.send(c, gateMsg{Op: "pin-set", Eid: f.frames[0]["eid"].(string), PIN: pin}); code(out) != "enroll-ok" {
		f.t.Fatalf("PIN 등록: %v", out)
	}
}

func (f *gateFix) begin(c *rtcConn) map[string]any {
	return f.send(c, gateMsg{Op: "begin", Kind: "ssh-open", Ref: "r1"})
}

func (f *gateFix) assert(c *rtcConn, k *fakeKey, ch map[string]any, flags byte) map[string]any {
	chal, _ := b64u(ch["challenge"].(string))
	k.count++
	ad := fakeAuthData(gateRPID, flags, k.count, nil)
	cd := fakeClientData("webauthn.get", chal, appOrigin)
	return f.send(c, gateMsg{Op: "answer", Cid: ch["cid"].(string), Passkey: &gatePasskeyMsg{ID: b64uEnc(k.id), AuthenticatorData: b64uEnc(ad), ClientDataJSON: b64uEnc(cd), Signature: b64uEnc(k.sign(ad, cd))}})
}

func (f *gateFix) pass(dev string, pq bool) error {
	r := httptest.NewRequest("POST", "/api/remotes/r1/open", nil)
	r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, dev))
	r = r.WithContext(context.WithValue(r.Context(), rtcPQKey{}, pq))
	return f.s.gatePass(r, "ssh-open", f.action)
}

// ---------- 시험 ----------

func TestGatePasskeyFlowAndHold(t *testing.T) {
	f := newGateFix(t)
	k := newFakeKey(t, coseES256)
	f.enrollPasskey(f.c, k)
	if err := f.pass("ph1", true); !errors.Is(err, errGateRequired) {
		t.Fatalf("통과 전: %v", err)
	}
	ch := f.begin(f.c)
	if code(ch) != "chal" || ch["display"] != f.text || ch["pin"] != false {
		t.Fatalf("begin: %v", ch)
	}
	// 도전값 = nonce32 ‖ sha256(기기·종류·action)
	chal, _ := b64u(ch["challenge"].(string))
	want := sha256.Sum256(append([]byte("railpunch-gate1\nph1\nssh-open\n"), f.action...))
	if len(chal) != 64 || !bytes.Equal(chal[32:], want[:]) {
		t.Fatalf("도전값 모양: %x", chal)
	}
	if out := f.assert(f.c, k, ch, fUPUV); code(out) != "ok" {
		t.Fatalf("answer: %v", out)
	}
	if err := f.pass("ph1", true); err != nil {
		t.Fatalf("유지: %v", err)
	}
	// 유지는 다른 종류로 번지지 않는다
	r := httptest.NewRequest("POST", "/", nil)
	r = r.WithContext(context.WithValue(context.WithValue(r.Context(), rtcAuthKey{}, "ph1"), rtcPQKey{}, true))
	if err := f.s.gatePass(r, "pay", nil); !errors.Is(err, errGateRequired) {
		t.Fatalf("다른 종류: %v", err)
	}
	// 다른 기기로 번지지 않는다
	if err := f.pass("ph2", true); err == nil {
		t.Fatal("다른 기기가 통과")
	}
	// 다시 begin하면 유지 중이라 ok(도전값 없음)
	if out := f.begin(f.c); code(out) != "ok" || out["held"] != true {
		t.Fatalf("유지 중 begin: %v", out)
	}
	// 상태 프레임(④): 비밀 값 없이 수단·유지만
	st := f.send(f.c, gateMsg{Op: "status"})
	if code(st) != "status" || st["enabled"] != true || st["passkey"] != true || st["pin"] != false || st["locked"] != false {
		t.Fatalf("status: %v", st)
	}
	if h := st["hold"].(map[string]any); h["ssh-open"] == nil {
		t.Fatalf("status hold: %v", st)
	}
	if b, _ := json.Marshal(st); bytes.Contains(b, []byte(`"pub"`)) || bytes.Contains(b, []byte(`"hash"`)) {
		t.Fatalf("status에 비밀 값: %s", b)
	}
	// 15분 지나면 끝
	f.now = f.now.Add(15*time.Minute + time.Second)
	if err := f.pass("ph1", true); !errors.Is(err, errGateRequired) {
		t.Fatalf("15분 뒤: %v", err)
	}
}

func TestGateHoldEnds(t *testing.T) {
	f := newGateFix(t)
	k := newFakeKey(t, coseEdDSA)
	f.enrollPasskey(f.c, k)
	grant := func() {
		t.Helper()
		ch := f.begin(f.c)
		if code(ch) != "chal" {
			t.Fatalf("begin: %v", ch)
		}
		if out := f.assert(f.c, k, ch, fUPUV); code(out) != "ok" {
			t.Fatalf("통과: %v", out)
		}
		if err := f.pass("ph1", true); err != nil {
			t.Fatalf("통과 직후: %v", err)
		}
	}
	// lock 프레임(앱 잠김)
	grant()
	if out := f.send(f.c, gateMsg{Op: "lock"}); code(out) != "ended" {
		t.Fatalf("lock: %v", out)
	}
	if f.pass("ph1", true) == nil {
		t.Fatal("lock 뒤 통과")
	}
	// 다시 붙음(연결 바뀜)
	grant()
	old := f.c
	f.c = f.conn("ph1")
	if f.pass("ph1", true) == nil {
		t.Fatal("다시 붙은 뒤 통과")
	}
	if out := f.begin(old); code(out) != "gate-off" {
		t.Fatalf("옛 연결 begin: %v", out)
	}
	// 연결 닫힘
	grant()
	f.c.closed.Store(true)
	if f.pass("ph1", true) == nil {
		t.Fatal("닫힌 뒤 통과")
	}
	f.c = f.conn("ph1")
	// 다시 짝(PairedAt 바뀜)
	grant()
	f.s.rtc.devices[0].PairedAt = f.now
	if f.pass("ph1", true) == nil {
		t.Fatal("다시 짝 뒤 통과")
	}
	// 짝 풀림
	grant()
	f.s.rtc.devices = f.s.rtc.devices[1:]
	if f.pass("ph1", true) == nil {
		t.Fatal("짝 풀린 뒤 통과")
	}
	f.s.rtc.devices = append([]rtcDevice{{ID: "ph1", Kind: "web", PairedAt: f.now.Add(time.Second)}}, f.s.rtc.devices...) // 다시 짝 = 새 시각
	// Mac 「끝내기」
	grant()
	if w := f.mac("POST", "/api/gate/devices/ph1/end", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if f.pass("ph1", true) == nil {
		t.Fatal("Mac 끝내기 뒤 통과")
	}
	// 서버 다시 켬(유지는 메모리에만)
	grant()
	f.restart()
	if f.pass("ph1", true) == nil {
		t.Fatal("다시 켠 뒤 통과")
	}
}

func TestGateChallengeRules(t *testing.T) {
	f := newGateFix(t)
	k := newFakeKey(t, coseES256)
	k2 := newFakeKey(t, coseES256)
	f.enrollPasskey(f.c, k)
	f.enrollPasskey(f.c2, k2)

	// 재사용: 한 번 쓴 cid는 다시 못 씀
	ch := f.begin(f.c)
	if code(f.assert(f.c, k, ch, fUPUV)) != "ok" {
		t.Fatal("첫 통과 실패")
	}
	if out := f.assert(f.c, k, ch, fUPUV); code(out) != "gate-replay" {
		t.Fatalf("재사용: %v", out)
	}
	f.mac("POST", "/api/gate/devices/ph1/end", "")

	// 2분 지남
	ch = f.begin(f.c)
	f.now = f.now.Add(gateChalTTL)
	if out := f.assert(f.c, k, ch, fUPUV); code(out) != "gate-expired" {
		t.Fatalf("2분: %v", out)
	}
	// 실패한 시도도 cid를 태운다(다시 못 씀)
	if out := f.assert(f.c, k, ch, fUPUV); code(out) != "gate-replay" {
		t.Fatalf("만료 뒤 재사용: %v", out)
	}

	// 다른 기기의 연결로 답함
	ch = f.begin(f.c)
	if out := f.assert(f.c2, k2, ch, fUPUV); code(out) != "gate-bad" {
		t.Fatalf("다른 기기: %v", out)
	}
	// 다른 기기의 패스키로 답함
	ch = f.begin(f.c)
	if out := f.assert(f.c, k2, ch, fUPUV); code(out) != "gate-bad" {
		t.Fatalf("다른 기기 패스키: %v", out)
	}
	// UV 없음
	ch = f.begin(f.c)
	if out := f.assert(f.c, k, ch, waFlagUP); code(out) != "gate-bad" {
		t.Fatalf("UV 없음: %v", out)
	}
	// 다른 도전값에 한 서명(도전값 바꿔치기)
	chA, chB := f.begin(f.c), f.begin(f.c)
	chA["cid"] = chB["cid"]
	if out := f.assert(f.c, k, chA, fUPUV); code(out) != "gate-bad" {
		t.Fatalf("다른 도전값 서명: %v", out)
	}
	// 동작이 바뀜(그사이 원격지 시작 명령이 바뀜)
	ch = f.begin(f.c)
	f.action = []byte("ssh-open\x00r1\x00" + strings.Repeat("X", 32))
	if out := f.assert(f.c, k, ch, fUPUV); code(out) != "gate-changed" {
		t.Fatalf("동작 바뀜: %v", out)
	}
	if f.pass("ph1", true) == nil {
		t.Fatal("거부들 뒤에 통과됨")
	}
}

func TestGateBusyAndText(t *testing.T) {
	f := newGateFix(t)
	f.enrollPasskey(f.c, newFakeKey(t, coseES256))
	for i := 0; i < gateMaxPending; i++ {
		if out := f.begin(f.c); code(out) != "chal" {
			t.Fatalf("begin %d: %v", i, out)
		}
	}
	if out := f.begin(f.c); code(out) != "gate-busy" {
		t.Fatalf("다섯째 begin: %v", out)
	}
	// 2분 지나 대기표가 비면 다시
	f.now = f.now.Add(gateChalTTL)
	if out := f.begin(f.c); code(out) != "chal" {
		t.Fatalf("만료 뒤 begin: %v", out)
	}
	// 양방향 제어·제어 문자
	for _, bad := range []string{"Air ‮cmd", "Air ⁦x", "a\nb", "a\x1bb", "a‏b"} {
		f.text = bad
		f.now = f.now.Add(gateChalTTL)
		if out := f.begin(f.c); code(out) != "gate-changed" {
			t.Errorf("%q: %v", bad, out)
		}
	}
	// 없는 원격지·모르는 종류
	f.text = "ok"
	if out := f.send(f.c, gateMsg{Op: "begin", Kind: "ssh-open", Ref: "nope"}); code(out) != "gate-target" {
		t.Fatalf("없는 원격지: %v", out)
	}
	if out := f.send(f.c, gateMsg{Op: "begin", Kind: "pay", Ref: "r1"}); code(out) != "gate-off" {
		t.Fatalf("모르는 종류: %v", out)
	}
	// 등록 없는 기기
	if out := f.begin(f.c2); code(out) != "gate-none" {
		t.Fatalf("등록 없음: %v", out)
	}
}

func TestGateCounterRollback(t *testing.T) {
	f := newGateFix(t)
	k := newFakeKey(t, coseES256)
	k.count = 10
	f.enrollPasskey(f.c, k)
	k.count = 4 // assert가 5로 올림 < 10
	if out := f.assert(f.c, k, f.begin(f.c), fUPUV); code(out) != "gate-cloned" {
		t.Fatalf("되감김: %v", out)
	}
	if !f.g.st.Devices["ph1"].Creds[0].Cloned {
		t.Fatal("cloned 표시 없음")
	}
	// 0/0(iCloud 패스키)은 통과
	f2 := newGateFix(t)
	z := newFakeKey(t, coseEdDSA)
	f2.enrollPasskey(f2.c, z)
	ch := f2.begin(f2.c)
	c2, _ := b64u(ch["challenge"].(string))
	ad := fakeAuthData(gateRPID, fUPUV, 0, nil)
	cd := fakeClientData("webauthn.get", c2, appOrigin)
	out := f2.send(f2.c, gateMsg{Op: "answer", Cid: ch["cid"].(string), Passkey: &gatePasskeyMsg{ID: b64uEnc(z.id), AuthenticatorData: b64uEnc(ad), ClientDataJSON: b64uEnc(cd), Signature: b64uEnc(z.sign(ad, cd))}})
	if code(out) != "ok" {
		t.Fatalf("0/0: %v", out)
	}
}

func TestGatePINLockSurvivesRestart(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "482913")
	f.enrollPIN(f.c2, "111111")
	for i := 1; i <= 4; i++ {
		out := f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "000000"})
		if code(out) != "gate-bad" || int(out["left"].(float64)) != gatePINMaxFails-i {
			t.Fatalf("틀림 %d: %v", i, out)
		}
		// 틀린 횟수는 비교 전에 디스크에 있다
		b, _ := os.ReadFile(filepath.Join(f.s.state, "gate.json"))
		var st gateFile
		_ = json.Unmarshal(b, &st)
		if st.Devices["ph1"].Fails != i {
			t.Fatalf("디스크 fails %d, 기대 %d", st.Devices["ph1"].Fails, i)
		}
	}
	f.restart() // 서버 다시 켬: 횟수는 이어진다
	if f.g.st.Devices["ph1"].Fails != 4 {
		t.Fatalf("다시 켠 뒤 fails %d", f.g.st.Devices["ph1"].Fails)
	}
	if st := f.send(f.c, gateMsg{Op: "status"}); st["pin"] != true || int(st["left"].(float64)) != 1 || st["passkey"] != false {
		t.Fatalf("PIN 기기 status: %v", st)
	}
	if out := f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "999999"}); code(out) != "gate-locked" {
		t.Fatalf("다섯째: %v", out)
	}
	f.restart()
	if out := f.begin(f.c); code(out) != "gate-locked" {
		t.Fatalf("잠금이 재시작 뒤에도: %v", out)
	}
	if err := f.pass("ph1", true); !errors.Is(err, errGateLocked) || !errors.Is(err, errGateRequired) {
		t.Fatalf("잠긴 기기 gatePass: %v", err)
	}
	// 다른 기기는 영향 없음
	if out := f.send(f.c2, gateMsg{Op: "answer", Cid: f.begin(f.c2)["cid"].(string), PIN: "111111"}); code(out) != "ok" {
		t.Fatalf("ph2: %v", out)
	}
	// 휴대폰은 풀 수 없다(Mac 화면 API는 device actor면 403)
	if w := f.api("device:ph1", "POST", "/api/gate/devices/ph1/unlock", ""); w.Code != 403 {
		t.Fatalf("휴대폰 풀기: %d", w.Code)
	}
	if w := f.mac("POST", "/api/gate/devices/ph1/unlock", ""); w.Code != 200 {
		t.Fatalf("Mac 풀기: %d %s", w.Code, w.Body)
	}
	if out := f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "482913"}); code(out) != "ok" {
		t.Fatalf("풀린 뒤 맞는 PIN: %v", out)
	}
	if f.g.st.Devices["ph1"].Fails != 0 {
		t.Fatal("맞은 뒤 fails가 0이 아님")
	}
	if b, _ := os.ReadFile(filepath.Join(f.s.state, "gate.json")); bytes.Contains(b, []byte("482913")) {
		t.Fatal("PIN 평문이 파일에 있음")
	}
}

func TestGateLockCoversPasskey(t *testing.T) {
	f := newGateFix(t)
	k := newFakeKey(t, coseES256)
	f.enrollPasskey(f.c, k)
	f.enrollPIN(f.c, "123456")
	ch := f.begin(f.c) // 잠기기 전에 받은 도전값
	for i := 0; i < gatePINMaxFails; i++ {
		f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "654321"})
	}
	if out := f.assert(f.c, k, ch, fUPUV); code(out) != "gate-locked" && code(out) != "gate-replay" {
		t.Fatalf("잠긴 뒤 패스키: %v", out)
	}
	if out := f.begin(f.c); code(out) != "gate-locked" {
		t.Fatalf("잠긴 뒤 begin: %v", out)
	}
}

func TestGatePassActors(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	req := func(ctx ...[2]any) *http.Request {
		r := httptest.NewRequest("POST", "/", nil)
		for _, kv := range ctx {
			r = r.WithContext(context.WithValue(r.Context(), kv[0], kv[1]))
		}
		return r
	}
	if err := f.s.gatePass(req([2]any{actorKey{}, "mac"}), "ssh-open", nil); err != nil {
		t.Fatalf("Mac 화면: %v", err)
	}
	if out := f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "123456"}); code(out) != "ok" {
		t.Fatal(out)
	}
	if err := f.pass("ph1", true); err != nil {
		t.Fatalf("통과한 기기: %v", err)
	}
	bad := map[string]*http.Request{
		"hook":           req([2]any{actorKey{}, "hook:R-01"}),
		"mcp":            req([2]any{actorKey{}, "mcp:R-01"}),
		"unknown":        req(),
		"Cloudflare":     req([2]any{actorKey{}, "cf:someone"}),
		"pq 아님":          req([2]any{rtcAuthKey{}, "ph1"}),
		"⑦ 경유":           req([2]any{rtcAuthKey{}, "ph1"}, [2]any{rtcPQKey{}, true}, [2]any{viaCtxKey{}, &viaTag{}}),
		"⑦ 주인 Mac 기기":    req([2]any{rtcAuthKey{}, "boss"}, [2]any{rtcPQKey{}, true}),
		"없는 기기":          req([2]any{rtcAuthKey{}, "ghost"}, [2]any{rtcPQKey{}, true}),
		"hook+device 섞음": req([2]any{actorKey{}, "hook:R-01"}, [2]any{rtcPQKey{}, true}),
	}
	for name, r := range bad {
		if err := f.s.gatePass(r, "ssh-open", f.action); err == nil {
			t.Errorf("%s: 통과", name)
		}
	}
	// 등록 없는 기기는 「꺼짐」
	if err := f.pass("ph2", true); !errors.Is(err, errGateOff) {
		t.Fatalf("등록 없음: %v", err)
	}
	// Mac 기기(⑦)는 관문 프레임도 못 씀
	boss := f.conn("boss")
	if out := f.send(boss, gateMsg{Op: "begin", Kind: "ssh-open", Ref: "r1"}); code(out) != "gate-off" {
		t.Fatalf("Mac 기기 begin: %v", out)
	}
}

func TestGateMacOnlyAPI(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	routes := [][2]string{
		{"GET", "/api/gate"}, {"DELETE", "/api/gate"}, {"POST", "/api/gate/devices/ph1/enroll"}, {"DELETE", "/api/gate/devices/ph1"},
		{"DELETE", "/api/gate/devices/ph1/passkeys/x"}, {"DELETE", "/api/gate/devices/ph1/pin"}, {"POST", "/api/gate/devices/ph1/unlock"},
		{"POST", "/api/gate/devices/ph1/end"}, {"PUT", "/api/gate/devices/ph1/policy"},
	}
	for _, actor := range []string{"device:ph1", "hook:R-01", ""} {
		for _, rt := range routes {
			if w := f.api(actor, rt[0], rt[1], `{"method":"pin","noPin":false}`); w.Code != 403 {
				t.Errorf("%s %s %s: %d", actor, rt[0], rt[1], w.Code)
			}
		}
	}
	if len(f.s.gateRoutes()) != len(routes) {
		t.Fatalf("경로 수 %d", len(f.s.gateRoutes()))
	}
	// 휴대폰은 더 세게만: PIN 대안 끄기는 되고, 다시 켜기는 안 됨
	no, yes := false, true
	if out := f.send(f.c, gateMsg{Op: "harden", NoPIN: &no}); code(out) != "gate-mac-only" {
		t.Fatalf("약하게: %v", out)
	}
	if out := f.send(f.c, gateMsg{Op: "harden", NoPIN: &yes}); code(out) != "hardened" {
		t.Fatalf("세게: %v", out)
	}
	if out := f.begin(f.c); code(out) != "gate-none" { // PIN만 있고 PIN을 껐으니 열 수단 없음
		t.Fatalf("PIN 끈 뒤: %v", out)
	}
	if w := f.mac("PUT", "/api/gate/devices/ph1/policy", `{"noPin":false}`); w.Code != 200 {
		t.Fatalf("Mac 다시 켜기: %d %s", w.Code, w.Body)
	}
	if out := f.begin(f.c); code(out) != "chal" {
		t.Fatalf("Mac이 켠 뒤: %v", out)
	}
	// 휴대폰에서 등록·지우기 프레임은 없다(Mac이 연 등록표 없이 보낸 결과는 거부)
	if out := f.send(f.c, gateMsg{Op: "pin-set", Eid: "made-up", PIN: "000000"}); code(out) != "gate-replay" {
		t.Fatalf("등록표 없는 pin-set: %v", out)
	}
	// 목록
	w := f.mac("GET", "/api/gate", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"ph1"`) || strings.Contains(w.Body.String(), `"hash"`) {
		t.Fatalf("목록: %s", w.Body)
	}
}

func TestGateEnrollChecks(t *testing.T) {
	f := newGateFix(t)
	k := newFakeKey(t, coseES256)
	// 연결 안 된 기기·Mac 기기·없는 기기
	delete(f.s.rtc.conns, "ph2")
	if w := f.mac("POST", "/api/gate/devices/ph2/enroll", `{"method":"passkey"}`); w.Code != 409 {
		t.Fatalf("연결 없음: %d", w.Code)
	}
	for _, id := range []string{"boss", "ghost"} {
		if w := f.mac("POST", "/api/gate/devices/"+id+"/enroll", `{"method":"passkey"}`); w.Code != 404 {
			t.Fatalf("%s: %d", id, w.Code)
		}
	}
	// 등록 응답의 UV 없음·origin 틀림·다른 연결
	start := func() (string, []byte) {
		f.frames = nil
		f.mac("POST", "/api/gate/devices/ph1/enroll", `{"method":"passkey"}`)
		chal, _ := b64u(f.frames[0]["options"].(map[string]any)["challenge"].(string))
		return f.frames[0]["eid"].(string), chal
	}
	eid, chal := start()
	if out := f.send(f.c, gateMsg{Op: "enrolled", Eid: eid, AttestationObject: b64uEnc(k.attObj(gateRPID, waFlagUP|waFlagAT)), ClientDataJSON: b64uEnc(fakeClientData("webauthn.create", chal, appOrigin))}); code(out) != "gate-bad" {
		t.Fatalf("UV 없는 등록: %v", out)
	}
	eid, chal = start()
	if out := f.send(f.c, gateMsg{Op: "enrolled", Eid: eid, AttestationObject: b64uEnc(k.attObj(gateRPID, fUPUV|waFlagAT)), ClientDataJSON: b64uEnc(fakeClientData("webauthn.create", chal, "https://t1.railpunch-edge.workers.dev"))}); code(out) != "gate-bad" {
		t.Fatalf("시험 worker origin(보통 빌드): %v", out)
	}
	eid, chal = start()
	f.c = f.conn("ph1") // 다시 붙음
	if out := f.send(f.c, gateMsg{Op: "enrolled", Eid: eid, AttestationObject: b64uEnc(k.attObj(gateRPID, fUPUV|waFlagAT)), ClientDataJSON: b64uEnc(fakeClientData("webauthn.create", chal, appOrigin))}); code(out) != "gate-bad" {
		t.Fatalf("다른 연결: %v", out)
	}
	if f.g.st.Devices["ph1"] != nil {
		t.Fatal("거부된 등록이 남음")
	}
	// 같은 패스키를 다른 기기에 또 등록
	f.enrollPasskey(f.c, k)
	f.c2 = f.conn("ph2")
	f.frames = nil
	f.mac("POST", "/api/gate/devices/ph2/enroll", `{"method":"passkey"}`)
	chal, _ = b64u(f.frames[0]["options"].(map[string]any)["challenge"].(string))
	if out := f.send(f.c2, gateMsg{Op: "enrolled", Eid: f.frames[0]["eid"].(string), AttestationObject: b64uEnc(k.attObj(gateRPID, fUPUV|waFlagAT)), ClientDataJSON: b64uEnc(fakeClientData("webauthn.create", chal, appOrigin))}); code(out) != "gate-dup" {
		t.Fatalf("같은 패스키를 다른 기기에: %v", out)
	}
}

func TestGateBrokenFileFailsClosed(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	p := filepath.Join(f.s.state, "gate.json")
	if err := os.WriteFile(p, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.restart()
	if err := f.pass("ph1", true); !errors.Is(err, errGateOff) {
		t.Fatalf("깨진 파일: %v", err)
	}
	if out := f.begin(f.c); code(out) != "gate-off" {
		t.Fatalf("깨진 파일 begin: %v", out)
	}
	if b, _ := os.ReadFile(p); string(b) != "{broken" {
		t.Fatal("깨진 파일을 덮어씀")
	}
	if w := f.mac("DELETE", "/api/gate", ""); w.Code != 200 {
		t.Fatalf("초기화: %d", w.Code)
	}
	if err := f.pass("ph1", true); !errors.Is(err, errGateOff) { // 초기화 = 등록 없음
		t.Fatalf("초기화 뒤: %v", err)
	}
}

func TestGateTestOrigin(t *testing.T) {
	good := []string{"https://t1.railpunch-edge.workers.dev", "https://gate-test-2.railpunch-edge.workers.dev"}
	bad := []string{
		"http://t1.railpunch-edge.workers.dev", "https://t1.railpunch-edge.workers.dev/", "https://t1.railpunch-edge.workers.dev:8443",
		"https://a.b.railpunch-edge.workers.dev", "https://railpunch-edge.workers.dev", "https://t1.railpunch-edge.workers.dev.evil.com",
		"https://T1.railpunch-edge.workers.dev", "https://x@t1.railpunch-edge.workers.dev", "https://t1.other.workers.dev", "",
		"https://t1.railpunch-edge.workers.dev?x=1",
	}
	for _, v := range good {
		if _, ok := gateTestOriginOK(v); !ok {
			t.Errorf("받아야 함: %s", v)
		}
	}
	for _, v := range bad {
		if _, ok := gateTestOriginOK(v); ok {
			t.Errorf("거부해야 함: %s", v)
		}
	}
	g := &Gate{}
	if g.originsFor("t1.railpunch-edge.workers.dev") != nil || len(g.originsFor(gateRPID)) != 2 {
		t.Fatal("originsFor")
	}
	g.testOrigin = good[0]
	if o := g.originsFor("t1.railpunch-edge.workers.dev"); len(o) != 1 || o[0] != good[0] {
		t.Fatalf("시험 RP origins: %v", o)
	}
}

// ---------- 감사 R-17(12/11 00:41) 고칠 것 넷 ----------

// ① 다섯 번째 비교 도중 꺼짐(Fails=5·Locked=false가 디스크에): 다시 켜면 PIN·패스키 둘 다 막힌다.
func TestGateCrashDuringFifthPIN(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	k := newFakeKey(t, coseES256)
	f.enrollPasskey(f.c, k)
	ch := f.begin(f.c) // 꺼지기 전에 받아 둔 도전값(다시 켜면 메모리에서 사라짐)
	f.g.mu.Lock()
	f.g.st.Devices["ph1"].Fails, f.g.st.Devices["ph1"].Locked = gatePINMaxFails, false
	if err := f.g.saveLocked(); err != nil {
		t.Fatal(err)
	}
	f.g.mu.Unlock()
	f.restart()
	if out := f.begin(f.c); code(out) != "gate-locked" {
		t.Fatalf("다시 켠 뒤 begin: %v", out)
	}
	if out := f.assert(f.c, k, ch, fUPUV); code(out) == "ok" {
		t.Fatalf("다시 켠 뒤 패스키: %v", out)
	}
	if err := f.pass("ph1", true); !errors.Is(err, errGateLocked) {
		t.Fatalf("gatePass: %v", err)
	}
	if st := f.send(f.c, gateMsg{Op: "status"}); st["locked"] != true {
		t.Fatalf("status: %v", st)
	}
	// 잠금이 Locked=true로 바로잡혀 다음 저장 뒤에도 남고, Mac에서만 풀린다
	if !f.g.st.Devices["ph1"].Locked {
		t.Fatal("읽을 때 Locked로 바로잡지 않음")
	}
	if w := f.mac("POST", "/api/gate/devices/ph1/unlock", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if out := f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "123456"}); code(out) != "ok" {
		t.Fatalf("Mac이 푼 뒤: %v", out)
	}
}

// 진행 중인 다섯 번째 시도 자체는 맞으면 통과한다(잠금 바로잡기가 자기 시도를 막지 않음).
func TestGateFifthPINInFlightStillWorks(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	for i := 0; i < gatePINMaxFails-1; i++ {
		f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "000000"})
	}
	if out := f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "123456"}); code(out) != "ok" {
		t.Fatalf("다섯째 맞음: %v", out)
	}
}

// ② 답을 검사하는 동안 Mac 「끝내기」·정책·지우기·다시 붙음이 있으면 끝난 뒤 유지를 다시 만들지 않는다(PIN·패스키).
func TestGateEndDuringAnswer(t *testing.T) {
	// 감사 재현 그대로: PIN이 pinMu를 기다리는 동안 Mac 끝내기
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	ch := f.begin(f.c)
	described := make(chan struct{})
	gateDescribers["ssh-open"] = func(*Server, string) (string, []byte, error) { close(described); return f.text, f.action, nil }
	f.g.pinMu.Lock()
	result := make(chan map[string]any, 1)
	go func() { result <- f.g.handle(f.c, gateMsg{Op: "answer", Cid: ch["cid"].(string), PIN: "123456"}) }()
	<-described
	if w := f.mac("POST", "/api/gate/devices/ph1/end", ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	f.g.pinMu.Unlock()
	if out := <-result; code(out) != "gate-ended" {
		t.Fatalf("PIN 진행 중 끝내기: %v", out)
	}
	if f.pass("ph1", true) == nil {
		t.Fatal("끝내기 뒤 통과")
	}

	// 패스키·PIN × 끝내기·정책·연결 바뀜·다시 짝: 답의 동작 재확인(describe) 때 끼어든다
	type mid func(f *gateFix)
	mids := map[string]mid{
		"Mac 끝내기": func(f *gateFix) { f.mac("POST", "/api/gate/devices/ph1/end", "") },
		"Mac 정책":  func(f *gateFix) { f.mac("PUT", "/api/gate/devices/ph1/policy", `{"noPin":false}`) },
		"다시 붙음":   func(f *gateFix) { f.s.rtc.conns["ph1"] = &rtcConn{r: f.s.rtc, device: "ph1"} },
		"다시 짝":    func(f *gateFix) { f.s.rtc.devices[0].PairedAt = f.now.Add(time.Minute) },
	}
	for name, m := range mids {
		for _, how := range []string{"passkey", "pin"} {
			f := newGateFix(t)
			k := newFakeKey(t, coseEdDSA)
			f.enrollPasskey(f.c, k)
			f.enrollPIN(f.c, "123456")
			ch := f.begin(f.c)
			calls := 0
			gateDescribers["ssh-open"] = func(*Server, string) (string, []byte, error) {
				if calls++; calls == 1 { // answer의 재확인(잠금 밖)
					m(f)
				}
				return f.text, f.action, nil
			}
			var out map[string]any
			if how == "passkey" {
				out = f.assert(f.c, k, ch, fUPUV)
			} else {
				out = f.send(f.c, gateMsg{Op: "answer", Cid: ch["cid"].(string), PIN: "123456"})
			}
			if code(out) == "ok" || f.pass("ph1", true) == nil {
				t.Errorf("%s 중 %s: %v", name, how, out)
			}
		}
	}
}

// ③ Mac에서 기기 등록을 지우면 남은 등록표와 진행 중인 등록 완료도 무효(PIN·패스키).
func TestGateForgetCancelsEnrollment(t *testing.T) {
	for _, method := range []string{"pin", "passkey"} {
		f := newGateFix(t)
		k := newFakeKey(t, coseES256)
		f.enrollPIN(f.c, "123456")
		finish := func(eid string, chal []byte) map[string]any {
			if method == "pin" {
				return f.send(f.c, gateMsg{Op: "pin-set", Eid: eid, PIN: "654321"})
			}
			return f.send(f.c, gateMsg{Op: "enrolled", Eid: eid, AttestationObject: b64uEnc(k.attObj(gateRPID, fUPUV|waFlagAT)), ClientDataJSON: b64uEnc(fakeClientData("webauthn.create", chal, appOrigin))})
		}
		start := func() (string, []byte) {
			f.frames = nil
			if w := f.mac("POST", "/api/gate/devices/ph1/enroll", `{"method":"`+method+`"}`); w.Code != 200 {
				t.Fatalf("등록 시작: %d", w.Code)
			}
			var chal []byte
			if o, ok := f.frames[0]["options"].(map[string]any); ok {
				chal, _ = b64u(o["challenge"].(string))
			}
			return f.frames[0]["eid"].(string), chal
		}
		// 남은 eid
		eid, chal := start()
		if w := f.mac("DELETE", "/api/gate/devices/ph1", ""); w.Code != 200 {
			t.Fatal(w.Code)
		}
		if out := finish(eid, chal); code(out) == "enroll-ok" || f.g.st.Devices["ph1"] != nil {
			t.Fatalf("%s: 지운 뒤 남은 eid로 등록됨: %v", method, out)
		}
		// 진행 중(등록표를 이미 꺼낸 뒤 Mac이 지움): 세대가 바뀌어 거부
		f.enrollPIN(f.c, "123456")
		eid, chal = start()
		f.g.mu.Lock()
		e := f.g.enrolls[eid]
		f.g.mu.Unlock()
		f.mac("DELETE", "/api/gate/devices/ph1", "")
		f.g.mu.Lock()
		f.g.enrolls[eid] = e // 지우기 전에 이미 꺼내 검증 중이던 것처럼
		f.g.mu.Unlock()
		if out := finish(eid, chal); code(out) != "gate-ended" || f.g.st.Devices["ph1"] != nil {
			t.Fatalf("%s: 진행 중 등록: %v", method, out)
		}
		// 초기화(DELETE /api/gate)도 같다
		f.enrollPIN(f.c, "123456")
		eid, chal = start()
		f.g.mu.Lock()
		e = f.g.enrolls[eid]
		f.g.mu.Unlock()
		f.mac("DELETE", "/api/gate", "")
		f.g.mu.Lock()
		f.g.enrolls[eid] = e
		f.g.mu.Unlock()
		if out := finish(eid, chal); code(out) != "gate-ended" {
			t.Fatalf("%s: 초기화 뒤 등록: %v", method, out)
		}
	}
}

// ④ 남은 옛 임시 파일(0644)의 권한을 물려받지 않고, 넓은 권한의 gate.json은 읽을 때 좁힌다.
func TestGateFilePermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gate.json")
	if err := os.WriteFile(path+".tmp", []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := gateWriteFile(path, []byte(`{"v":1,"devices":{}}`)); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("gate.json 권한 %04o", st.Mode().Perm())
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".gate-*.tmp")); len(m) != 0 {
		t.Fatalf("임시 파일이 남음: %v", m)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadGateFile(path); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("읽은 뒤 권한 %04o", st.Mode().Perm())
	}
}

// 감사 기록에 PIN·서명·도전값 원문이 없고, 근거(enroll·pass·pass-hold·remote·해시)는 있다.
func TestGateAuditNoSecrets(t *testing.T) {
	f := newGateFix(t)
	f.s.audit = newAudit(f.s.state)
	f.enrollPIN(f.c, "123456")
	k := newFakeKey(t, coseES256)
	f.enrollPasskey(f.c, k)
	ch := f.begin(f.c)
	chal, _ := b64u(ch["challenge"].(string))
	if out := f.assert(f.c, k, ch, fUPUV); code(out) != "ok" {
		t.Fatal(out)
	}
	if f.pass("ph1", true) != nil {
		t.Fatal("유지")
	}
	b, err := os.ReadFile(filepath.Join(f.s.state, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"123456", b64uEnc(chal)} {
		if strings.Contains(string(b), v) {
			t.Errorf("audit에 원문: %s", v)
		}
	}
	for _, v := range []string{"gate.enroll", "gate.pass", "gate.pass-hold", "remote=r1 h=6868686868686868"} {
		if !strings.Contains(string(b), v) {
			t.Errorf("audit 근거 없음: %s", v)
		}
	}
}

// ⑦ 결정·입력 관문: 유지 없는 종류, 통과 갈고리, input·answer 유지가 서로·ssh-open으로 번지지 않음.
func TestGateKindsForDecideAndInput(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	for _, k := range []string{"decide", "input", "answer"} {
		kind := k
		old := gateDescribers[kind]
		gateDescribers[kind] = func(_ *Server, ref string) (string, []byte, error) {
			return "결정 " + ref, []byte(kind + "\x00" + ref + "\x00" + strings.Repeat("d", 32)), nil
		}
		t.Cleanup(func() { gateDescribers[kind] = old })
	}
	var calls []string
	oldHook := gateOnPass["decide"]
	gateOnPass["decide"] = func(_ *Server, p gatePassed) {
		f.g.mu.Lock() // g.mu 밖에서 불려야 한다(잡혀 있으면 여기서 멈춤)
		f.g.mu.Unlock()
		p.Within(func() { calls = append(calls, p.Device+" "+p.Ref+" "+string(p.Action[:6])) })
	}
	t.Cleanup(func() { gateOnPass["decide"] = oldHook })
	pin := func(kind, ref, p string) map[string]any {
		ch := f.send(f.c, gateMsg{Op: "begin", Kind: kind, Ref: ref})
		if code(ch) != "chal" {
			t.Fatalf("%s begin: %v", kind, ch)
		}
		return f.send(f.c, gateMsg{Op: "answer", Cid: ch["cid"].(string), PIN: p})
	}
	// decide: 통과하면 갈고리 한 번, 유지는 없음(until 없음, 다시 begin하면 새 도전값)
	if out := pin("decide", "q1", "123456"); code(out) != "ok" || out["until"] != nil {
		t.Fatalf("decide: %v", out)
	}
	if len(calls) != 1 || calls[0] != "ph1 q1 decide" {
		t.Fatalf("갈고리: %v", calls)
	}
	if out := f.send(f.c, gateMsg{Op: "begin", Kind: "decide", Ref: "q2"}); code(out) != "chal" {
		t.Fatalf("decide는 매번 새로: %v", out)
	}
	req := func(kind string) error {
		r := httptest.NewRequest("POST", "/", nil)
		r = r.WithContext(context.WithValue(context.WithValue(r.Context(), rtcAuthKey{}, "ph1"), rtcPQKey{}, true))
		return f.s.gatePass(r, kind, nil)
	}
	if err := req("decide"); !errors.Is(err, errGateRequired) {
		t.Fatalf("gatePass decide: %v", err)
	}
	// 틀리면 갈고리 없음
	if out := pin("decide", "q3", "000000"); code(out) != "gate-bad" || len(calls) != 1 {
		t.Fatalf("틀린 decide: %v %v", out, calls)
	}
	// input 유지는 input에만(answer·ssh-open으로 번지지 않음)
	if out := pin("input", "R-01", "123456"); code(out) != "ok" || out["until"] == nil {
		t.Fatalf("input: %v", out)
	}
	if req("input") != nil || req("answer") == nil || req("ssh-open") == nil {
		t.Fatal("input 유지가 번짐")
	}
	if st := f.send(f.c, gateMsg{Op: "status"}); st["hold"].(map[string]any)["input"] == nil || st["hold"].(map[string]any)["decide"] != nil {
		t.Fatalf("status hold: %v", st)
	}
	f.send(f.c, gateMsg{Op: "lock"})
	if req("input") == nil {
		t.Fatal("lock 뒤 input 유지")
	}
	// 통과 중 세대가 바뀌면(gate-ended) 갈고리도 없음
	ch := f.send(f.c, gateMsg{Op: "begin", Kind: "decide", Ref: "q4"})
	n := 0
	gateDescribers["decide"] = func(_ *Server, ref string) (string, []byte, error) {
		if n++; n == 1 {
			f.mac("POST", "/api/gate/devices/ph1/end", "")
		}
		return "결정 " + ref, []byte("decide\x00" + ref + "\x00" + strings.Repeat("d", 32)), nil
	}
	if out := f.send(f.c, gateMsg{Op: "answer", Cid: ch["cid"].(string), PIN: "123456"}); code(out) != "gate-ended" || len(calls) != 1 {
		t.Fatalf("끝내기 중 decide: %v %v", out, calls)
	}
}

// ② 그룹 모두 접속(ssh-open-group): 유지 없음, 그 동작에 한 번 쓰는 통과 표(1분, 같은 연결).
func TestGateOnceForGroupOpen(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	act := []byte("ssh-open-group\x00g1\x00" + strings.Repeat("g", 32))
	old := gateDescribers["ssh-open-group"]
	gateDescribers["ssh-open-group"] = func(_ *Server, ref string) (string, []byte, error) { return "그룹 g1 2곳", act, nil }
	t.Cleanup(func() { gateDescribers["ssh-open-group"] = old })
	pass := func(a []byte) error {
		r := httptest.NewRequest("POST", "/", nil)
		r = r.WithContext(context.WithValue(context.WithValue(r.Context(), rtcAuthKey{}, "ph1"), rtcPQKey{}, true))
		return f.s.gatePass(r, "ssh-open-group", a)
	}
	grant := func() {
		t.Helper()
		ch := f.send(f.c, gateMsg{Op: "begin", Kind: "ssh-open-group", Ref: "g1"})
		if out := f.send(f.c, gateMsg{Op: "answer", Cid: ch["cid"].(string), PIN: "123456"}); code(out) != "ok" || out["until"] != nil {
			t.Fatalf("그룹 통과: %v", out)
		}
	}
	if pass(act) == nil {
		t.Fatal("통과 전")
	}
	grant()
	if pass([]byte("ssh-open-group\x00g1\x00other")) == nil {
		t.Fatal("다른 동작이 통과")
	}
	if err := pass(act); err != nil {
		t.Fatalf("한 번: %v", err)
	}
	if pass(act) == nil {
		t.Fatal("두 번 통과")
	}
	if out := f.send(f.c, gateMsg{Op: "begin", Kind: "ssh-open-group", Ref: "g1"}); code(out) != "chal" {
		t.Fatalf("유지 없이 매번 새로: %v", out)
	}
	// ssh-open 유지가 생기지 않는다
	if f.pass("ph1", true) == nil {
		t.Fatal("그룹 통과가 ssh-open 유지를 만듦")
	}
	// 1분 지남
	f.g.mu.Lock()
	f.g.chals = map[string]*gateChal{}
	f.g.mu.Unlock()
	grant()
	f.now = f.now.Add(gateOnceTTL)
	if pass(act) == nil {
		t.Fatal("1분 뒤 통과")
	}
	// 다시 붙음
	grant()
	f.c = f.conn("ph1")
	if pass(act) == nil {
		t.Fatal("다시 붙은 뒤 통과")
	}
	// Mac 끝내기
	grant()
	f.mac("POST", "/api/gate/devices/ph1/end", "")
	if pass(act) == nil {
		t.Fatal("끝내기 뒤 통과")
	}
}

// ⑥ 감사: 갈고리를 부른 뒤 허용 전에 Mac 끝내기가 끼면 Within이 거부한다. decide는 한 번 쓰는 표를 만들지 않는다.
func TestGateOnPassEndBeforeAllow(t *testing.T) {
	f := newGateFix(t)
	f.enrollPIN(f.c, "123456")
	old := gateDescribers["decide"]
	gateDescribers["decide"] = func(_ *Server, ref string) (string, []byte, error) {
		return "결정 " + ref, []byte("decide\x00" + ref + "\x00" + strings.Repeat("d", 32)), nil
	}
	t.Cleanup(func() { gateDescribers["decide"] = old })
	var allowed, still []bool
	oldHook := gateOnPass["decide"]
	gateOnPass["decide"] = func(_ *Server, p gatePassed) {
		before := p.Still()
		f.mac("POST", "/api/gate/devices/ph1/end", "") // 갈고리와 허용 사이에 끼어든 끝내기
		still = append(still, before, p.Still())
		allowed = append(allowed, p.Within(func() {}))
	}
	t.Cleanup(func() { gateOnPass["decide"] = oldHook })
	ch := f.send(f.c, gateMsg{Op: "begin", Kind: "decide", Ref: "q1"})
	if out := f.send(f.c, gateMsg{Op: "answer", Cid: ch["cid"].(string), PIN: "123456"}); code(out) != "ok" {
		t.Fatalf("decide: %v", out)
	}
	if len(allowed) != 1 || allowed[0] || !still[0] || still[1] {
		t.Fatalf("끝내기 뒤 허용됨: allowed=%v still=%v", allowed, still)
	}
	f.g.mu.Lock()
	n := len(f.g.once["ph1"])
	f.g.mu.Unlock()
	if n != 0 {
		t.Fatal("갈고리 종류가 한 번 쓰는 표를 만듦")
	}
}

func TestGateEnrolledAny(t *testing.T) {
	f := newGateFix(t)
	if f.s.gateEnrolledAny() {
		t.Fatal("등록 없음인데 true")
	}
	f.enrollPIN(f.c, "123456")
	if !f.s.gateEnrolledAny() {
		t.Fatal("PIN 등록인데 false")
	}
	for i := 0; i < gatePINMaxFails; i++ { // 잠김
		f.send(f.c, gateMsg{Op: "answer", Cid: f.begin(f.c)["cid"].(string), PIN: "000000"})
	}
	if f.s.gateEnrolledAny() {
		t.Fatal("잠긴 기기만 있는데 true")
	}
	f.mac("POST", "/api/gate/devices/ph1/unlock", "")
	f.s.rtc.devices[0].Pending = true // 승인 전 기기
	if f.s.gateEnrolledAny() {
		t.Fatal("승인 전 기기인데 true")
	}
	f.s.rtc.devices[0].Pending = false
	f.s.rtc.devices = f.s.rtc.devices[1:] // 짝 풀림(관문 기록만 남음)
	if f.s.gateEnrolledAny() {
		t.Fatal("짝 풀린 기기 기록인데 true")
	}
}

// ⑥ 감사: Mac에서 지우거나 약하게 하면 시각이 남고(다시 켜도), 세게 하기·잠금 풀기는 남기지 않는다. 깨진 파일은 닫힌 쪽.
func TestGateWeakenedAt(t *testing.T) {
	f := newGateFix(t)
	if !f.s.gateWeakenedAt().IsZero() {
		t.Fatal("처음부터 시각이 있음")
	}
	f.enrollPIN(f.c, "123456")
	f.mac("POST", "/api/gate/devices/ph1/unlock", "")
	f.mac("PUT", "/api/gate/devices/ph1/policy", `{"noPin":false}`)
	if !f.s.gateWeakenedAt().IsZero() {
		t.Fatal("잠금 풀기·noPin=false가 약하게 하기로 셈")
	}
	steps := []struct{ method, path, body string }{
		{"PUT", "/api/gate/devices/ph1/policy", `{"noPin":true}`},
		{"DELETE", "/api/gate/devices/ph1/pin", ""},
		{"DELETE", "/api/gate/devices/ph1", ""},
		{"DELETE", "/api/gate", ""},
	}
	for i, st := range steps {
		if i == 1 {
			f.mac("PUT", "/api/gate/devices/ph1/policy", `{"noPin":false}`)
			f.enrollPIN(f.c, "123456")
		}
		if i == 2 {
			f.enrollPIN(f.c, "123456")
		}
		f.s.gate().mu.Lock()
		f.s.gate().st.Weakened = time.Time{}
		f.s.gate().mu.Unlock()
		f.now = f.now.Add(time.Minute)
		if w := f.mac(st.method, st.path, st.body); w.Code != 200 {
			t.Fatalf("%s %s: %d %s", st.method, st.path, w.Code, w.Body.String())
		}
		if got := f.s.gateWeakenedAt(); !got.Equal(f.now) {
			t.Fatalf("%s %s 뒤 시각 %v, 바람 %v", st.method, st.path, got, f.now)
		}
	}
	f.restart() // 다시 켬: 파일에서 읽는다
	if got := f.s.gateWeakenedAt(); !got.Equal(f.now) {
		t.Fatalf("다시 켠 뒤 %v", got)
	}
	_ = os.WriteFile(filepath.Join(f.s.state, "gate.json"), []byte("{깨짐"), 0o600)
	f.now = f.now.Add(time.Hour)
	f.restart()
	if got := f.s.gateWeakenedAt(); !got.Equal(f.now) {
		t.Fatalf("깨진 파일인데 %v", got)
	}
}

// 감사 검토: Ever는 등록 성공 때 남고 지워도·다시 켜도 남는다. Ever가 없던 옛 파일은 등록이 있으면 채운다.
func TestGateEver(t *testing.T) {
	f := newGateFix(t)
	if f.s.gateEverEnrolled() {
		t.Fatal("등록 전 Ever")
	}
	f.enrollPIN(f.c, "123456")
	if !f.s.gateEverEnrolled() {
		t.Fatal("PIN 등록 뒤 Ever 없음")
	}
	f.mac("DELETE", "/api/gate/devices/ph1/pin", "")
	f.restart()
	if !f.s.gateEverEnrolled() {
		t.Fatal("지우고 다시 켠 뒤 Ever 없음")
	}
	// 옛 파일(ever 없음) + 등록 있음
	g := newGateFix(t)
	g.enrollPIN(g.c, "123456")
	p := filepath.Join(g.s.state, "gate.json")
	b, _ := os.ReadFile(p)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	delete(m, "ever")
	b, _ = json.Marshal(m)
	_ = os.WriteFile(p, b, 0o600)
	g.restart()
	if !g.s.gateEverEnrolled() {
		t.Fatal("옛 파일인데 Ever를 채우지 않음")
	}
	g.mac("DELETE", "/api/gate", "") // 전체 초기화해도 남는다
	g.restart()
	if !g.s.gateEverEnrolled() {
		t.Fatal("초기화 뒤 Ever 없음")
	}
	_ = os.WriteFile(p, []byte("{깨짐"), 0o600)
	g.restart()
	if !g.s.gateEverEnrolled() {
		t.Fatal("깨진 파일은 닫힌 쪽(true)이어야 함")
	}
	h := newGateFix(t) // 등록한 적 없음 + 깨진 파일 → 초기화: 알 수 없으니 true
	_ = os.WriteFile(filepath.Join(h.s.state, "gate.json"), []byte("{깨짐"), 0o600)
	h.restart()
	h.mac("DELETE", "/api/gate", "")
	if !h.s.gateEverEnrolled() {
		t.Fatal("깨진 파일을 초기화하면 Ever를 닫힌 쪽으로 채워야 함")
	}
}

// 감사 검토: 주 토큰으로 짝만 지워도(DELETE /api/rtc/devices/{id}) 약해짐으로 남고, 관문 기록은 지워지며 Ever는 남는다.
// 서버가 꺼진 사이 짝이 지워진 경우도 다음 확인 때 같은 처리.
func TestGateDeviceGoneWeakens(t *testing.T) {
	f := newGateFix(t)
	f.s.push = loadPush(t.TempDir())
	f.s.audit = newAudit(t.TempDir())
	f.s.rtc.path = filepath.Join(t.TempDir(), "devices.json")
	f.enrollPIN(f.c, "123456")
	f.now = f.now.Add(time.Minute)
	delete(f.s.rtc.conns, "ph1") // 가짜 연결(WebRTC 없음)은 forget이 닫지 못한다
	r := httptest.NewRequest("DELETE", "/api/rtc/devices/ph1", nil)
	r.SetPathValue("id", "ph1")
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	f.s.rtc.forget(httptest.NewRecorder(), r)
	if f.s.gateEnrolledAny() || !f.s.gateEverEnrolled() {
		t.Fatal("짝 지운 뒤 등록 있음 또는 Ever 없음")
	}
	if got := f.s.gateWeakenedAt(); !got.Equal(f.now) {
		t.Fatalf("짝 지움이 약해짐으로 남지 않음: %v", got)
	}
	f.restart()
	if got := f.s.gateWeakenedAt(); !got.Equal(f.now) {
		t.Fatalf("다시 켠 뒤 %v", got)
	}
	f.s.gate().mu.Lock()
	_, left := f.s.gate().st.Devices["ph1"]
	f.s.gate().mu.Unlock()
	if left {
		t.Fatal("짝 지운 기기의 관문 기록이 남음")
	}
	if b, _ := os.ReadFile(f.s.audit.path); !strings.Contains(string(b), "gate.device-gone") {
		t.Fatalf("audit %s", b)
	}
	// 서버가 꺼진 사이 짝이 지워짐: ph2 등록 뒤 rtc에서만 빼고 다시 켬
	f.enrollPIN(f.c2, "654321")
	f.s.rtc.devices = f.s.rtc.devices[1:] // ph1은 이미 없음 → ph2를 뺀다
	for i, d := range f.s.rtc.devices {
		if d.ID == "ph2" {
			f.s.rtc.devices = append(f.s.rtc.devices[:i], f.s.rtc.devices[i+1:]...)
			break
		}
	}
	f.now = f.now.Add(time.Hour)
	f.restart()
	if got := f.s.gateWeakenedAt(); !got.Equal(f.now) {
		t.Fatalf("꺼진 사이 지운 짝이 약해짐으로 남지 않음: %v", got)
	}
	// 등록 없던 기록(정책만)의 짝을 지우는 것은 약해짐이 아님
	h := newGateFix(t)
	h.mac("PUT", "/api/gate/devices/ph1/policy", `{"noPin":false}`)
	h.s.gate().mu.Lock()
	h.s.gate().st.Devices["ph1"] = &gateDev{}
	h.s.gate().mu.Unlock()
	h.s.gateDeviceGone("ph1", "")
	if !h.s.gateWeakenedAt().IsZero() {
		t.Fatal("등록 없던 기록이 약해짐으로 셈")
	}
}

// w10 패스키 중복(QA 검토, 12/12): 등록 excludeCredentials에는 이 Mac 모든 기기의 패스키를 넣고, user.id는 Mac 하나에 하나로 굳힌다.
// 1.3.0 처음 판 파일(기기별 user.id)은 가장 최근 패스키 기기의 값을 이어받고, 옛 패스키는 그대로 검증된다.
// 같은 기기에 패스키가 둘 생겨도(브라우저가 exclude를 무시한 경우) 목록·지우기가 맞고, 초기화해도 user.id는 남는다.
func TestGateEnrollExcludesAllAndMacUser(t *testing.T) {
	f := newGateFix(t)
	k1, k2, k3 := newFakeKey(t, coseES256), newFakeKey(t, coseES256), newFakeKey(t, coseEdDSA)
	f.enrollPasskey(f.c, k1)
	// 처음 판 파일 흉내: Mac 값 없음, 기기 기록에 옛 user.id
	f.g.mu.Lock()
	f.g.st.User, f.g.st.Devices["ph1"].User = "", "b2xkLXBoMS11c2VyLWlk"
	if err := f.g.saveLocked(); err != nil {
		t.Fatal(err)
	}
	f.g.mu.Unlock()
	f.restart()

	startOpts := func(dev string) (string, map[string]any) {
		t.Helper()
		f.frames = nil
		if w := f.mac("POST", "/api/gate/devices/"+dev+"/enroll", `{"method":"passkey"}`); w.Code != 200 || len(f.frames) != 1 {
			t.Fatalf("%s 등록 시작: %d %s", dev, w.Code, w.Body)
		}
		return f.frames[0]["eid"].(string), f.frames[0]["options"].(map[string]any)
	}
	excl := func(o map[string]any) []string {
		var ids []string
		for _, x := range o["excludeCredentials"].([]any) {
			ids = append(ids, x.(map[string]any)["id"].(string))
		}
		return ids
	}
	userOf := func(o map[string]any) string { return o["user"].(map[string]any)["id"].(string) }

	// 다른 기기(ph2) 등록에도 ph1 패스키가 빠지고, user.id는 이어받은 값
	eid, o := startOpts("ph2")
	if got := excl(o); !slices.Equal(got, []string{b64uEnc(k1.id)}) {
		t.Fatalf("ph2 exclude: %v", got)
	}
	if userOf(o) != "b2xkLXBoMS11c2VyLWlk" {
		t.Fatalf("이어받은 user.id: %s", userOf(o))
	}
	chal, _ := b64u(o["challenge"].(string))
	if out := f.send(f.c2, gateMsg{Op: "enrolled", Eid: eid, AttestationObject: b64uEnc(k2.attObj(gateRPID, fUPUV|waFlagAT)), ClientDataJSON: b64uEnc(fakeClientData("webauthn.create", chal, appOrigin))}); code(out) != "enroll-ok" {
		t.Fatalf("ph2 등록: %v", out)
	}
	f.restart()
	if f.g.st.User != "b2xkLXBoMS11c2VyLWlk" {
		t.Fatalf("Mac user.id가 저장되지 않음: %q", f.g.st.User)
	}

	// 같은 기기 다시 등록: 두 기기 패스키가 모두 빠지고 user.id는 같다
	_, o = startOpts("ph1")
	if got := excl(o); !slices.Equal(got, []string{b64uEnc(k1.id), b64uEnc(k2.id)}) || userOf(o) != f.g.st.User {
		t.Fatalf("ph1 다시 등록 옵션: %v %s", got, userOf(o))
	}
	// 브라우저가 exclude를 무시해 같은 기기에 패스키가 둘 생긴 경우
	f.enrollPasskey(f.c, k3)
	var list struct {
		Devices []struct {
			ID    string `json:"id"`
			Creds []struct {
				ID string `json:"id"`
			} `json:"creds"`
		} `json:"devices"`
	}
	creds := func() []string {
		t.Helper()
		w := f.mac("GET", "/api/gate", "")
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		for _, d := range list.Devices {
			if d.ID == "ph1" {
				var ids []string
				for _, c := range d.Creds {
					ids = append(ids, c.ID)
				}
				return ids
			}
		}
		return nil
	}
	if got := creds(); !slices.Equal(got, []string{b64uEnc(k1.id), b64uEnc(k3.id)}) {
		t.Fatalf("ph1 패스키 둘: %v", got)
	}
	if w := f.mac("DELETE", "/api/gate/devices/ph1/passkeys/"+b64uEnc(k3.id), ""); w.Code != 200 {
		t.Fatalf("하나 지우기: %d %s", w.Code, w.Body)
	}
	if got := creds(); !slices.Equal(got, []string{b64uEnc(k1.id)}) {
		t.Fatalf("지운 뒤: %v", got)
	}
	// 처음 판에 등록한 옛 패스키는 Mac user.id가 굳은 뒤에도 그대로 통한다
	if out := f.assert(f.c, k1, f.begin(f.c), fUPUV); code(out) != "ok" {
		t.Fatalf("옛 패스키 검증: %v", out)
	}
	// 지운 패스키는 다음 exclude에서도 빠진다(Mac에서 지우면 다시 등록할 수 있게)
	if _, o = startOpts("ph1"); slices.Contains(excl(o), b64uEnc(k3.id)) {
		t.Fatalf("지운 패스키가 exclude에 남음: %v", excl(o))
	}
	// 초기화해도 Mac user.id는 남는다(다시 등록하면 키체인 옛 항목을 바꿔 끼우게)
	if w := f.mac("DELETE", "/api/gate", ""); w.Code != 200 {
		t.Fatalf("초기화: %d", w.Code)
	}
	if _, o = startOpts("ph1"); userOf(o) != "b2xkLXBoMS11c2VyLWlk" || len(excl(o)) != 0 {
		t.Fatalf("초기화 뒤 옵션: %s %v", userOf(o), excl(o))
	}
}

// 아무 기록도 없는 Mac: user.id는 새로 만들고, 첫 등록이 성공하면 그 값으로 굳는다(실패한 시작은 저장하지 않음).
func TestGateMacUserFresh(t *testing.T) {
	f := newGateFix(t)
	f.frames = nil
	f.mac("POST", "/api/gate/devices/ph1/enroll", `{"method":"passkey"}`)
	u1 := f.frames[0]["options"].(map[string]any)["user"].(map[string]any)["id"].(string)
	if b, _ := b64u(u1); len(b) != 16 || f.g.st.User != "" {
		t.Fatalf("새 user.id: %q 저장 %q", u1, f.g.st.User)
	}
	f.enrollPasskey(f.c, newFakeKey(t, coseES256))
	u := f.g.st.User
	if u == "" || u == u1 {
		t.Fatalf("첫 등록 뒤 Mac user.id: %q (버린 시작 %q)", u, u1)
	}
	f.frames = nil
	f.mac("POST", "/api/gate/devices/ph2/enroll", `{"method":"passkey"}`)
	if got := f.frames[0]["options"].(map[string]any)["user"].(map[string]any)["id"].(string); got != u {
		t.Fatalf("다른 기기 user.id: %s, Mac %s", got, u)
	}
}

// w10 재실패 진단(12/13): 등록 시작·끝을 서버 로그에 남기되 user.id·자격 id는 지문(sha256 앞 8글자)만, 공개키·challenge는 남기지 않는다.
// 인증기 종류(AAGUID)는 자격 기록에 남는다.
func TestGateEnrollDiagLog(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	f := newGateFix(t)
	k := newFakeKey(t, coseES256)
	copy(k.aaguid[:], []byte{0xea, 0x9b, 0x8d, 0x66, 0x4d, 0x01, 0x1d, 0x21, 0x3c, 0xe4, 0xb6, 0xb4, 0x8c, 0xb5, 0x75, 0xd4})
	f.frames = nil
	f.mac("POST", "/api/gate/devices/ph1/enroll", `{"method":"passkey"}`)
	opt := f.frames[0]["options"].(map[string]any)
	user, chal := opt["user"].(map[string]any)["id"].(string), opt["challenge"].(string)
	f.enrollPasskey(f.c, k)
	cr := f.g.st.Devices["ph1"].Creds[0]
	if cr.AAGUID != "ea9b8d66-4d01-1d21-3ce4-b6b48cb575d4" {
		t.Fatalf("AAGUID: %q", cr.AAGUID)
	}
	out := buf.String()
	for _, want := range []string{"관문 ph1: 패스키 등록 시작 — rp " + gateRPID + ", 제외 0개(이 기기 0개), user " + gateFP(user),
		"관문 ph1: 패스키 등록 끝 — 자격 " + gateFP(cr.ID) + ", aaguid ea9b8d66-4d01-1d21-3ce4-b6b48cb575d4", "Mac 값과 같음 true"} {
		if !strings.Contains(out, want) {
			t.Fatalf("로그에 %q 없음:\n%s", want, out)
		}
	}
	for _, raw := range []string{user, chal, cr.ID, cr.Pub, f.g.st.User} {
		if strings.Contains(out, raw) {
			t.Fatalf("로그에 원문 값이 남음 %q:\n%s", raw, out)
		}
	}
	// 다른 기기 기록에 이미 있는 자격: 거부 줄도 지문만
	f.c2 = f.conn("ph2")
	f.frames = nil
	f.mac("POST", "/api/gate/devices/ph2/enroll", `{"method":"passkey"}`)
	if !strings.Contains(buf.String(), "제외 1개(이 기기 0개)") {
		t.Fatalf("ph2 시작 줄:\n%s", buf.String())
	}
	c2, _ := b64u(f.frames[0]["options"].(map[string]any)["challenge"].(string))
	f.send(f.c2, gateMsg{Op: "enrolled", Eid: f.frames[0]["eid"].(string), AttestationObject: b64uEnc(k.attObj(gateRPID, fUPUV|waFlagAT)), ClientDataJSON: b64uEnc(fakeClientData("webauthn.create", c2, appOrigin))})
	if !strings.Contains(buf.String(), "관문 ph2: 패스키 등록 거부 — 자격 "+gateFP(cr.ID)+"는 이미 ph1 기록에 있음") {
		t.Fatalf("거부 줄:\n%s", buf.String())
	}
}
