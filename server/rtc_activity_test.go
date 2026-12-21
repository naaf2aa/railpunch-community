package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 시험용 기기: 열쇠를 만들어 devices.json에 올린다.
type testDevice struct {
	id  string
	key *ecdsa.PrivateKey
}

func addTestDevice(t *testing.T, rc *RTC, id string, pending bool) testDevice {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	rc.devices = append(rc.devices, rtcDevice{ID: id, Name: id, Pub: base64.StdEncoding.EncodeToString(der), PairedAt: time.Now(), Pending: pending})
	return testDevice{id, k}
}

func (d testDevice) sign(msg string) string {
	sum := sha256.Sum256([]byte(msg))
	r, s, _ := ecdsa.Sign(rand.Reader, d.key, sum[:])
	out := make([]byte, 64)
	r.FillBytes(out[:32])
	s.FillBytes(out[32:])
	return base64.StdEncoding.EncodeToString(out)
}

func newTestRTC(t *testing.T) (*Server, *RTC) {
	t.Helper()
	dir := t.TempDir()
	s := &Server{state: dir, origins: map[string]bool{"https://railpun.ch": true}, push: loadPush(dir), sessions: map[string]*Session{}}
	rc, err := loadRTC(s)
	if err != nil {
		t.Fatal(err)
	}
	s.rtc = rc
	return s, rc
}

// 불변식: /api/rtc/activity는 짝 맺고 승인한 기기가 2분 안에 서명한 요청만 받아 Live Activity 토큰을 저장한다.
func TestRTCActivityHandler(t *testing.T) {
	s, rc := newTestRTC(t)
	ok := addTestDevice(t, rc, "dev-ok", false)
	pend := addTestDevice(t, rc, "dev-pending", true)
	stranger := testDevice{"dev-ok", func() *ecdsa.PrivateKey { k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader); return k }()}
	tok := strings.Repeat("ab", 32)

	type req struct {
		dev          testDevice
		ts           int64
		kind, env    string
		token        string
		origin       string
		signOverride string // 서명할 글을 바꿔 치기(내용 바꿔치기 시험)
	}
	call := func(q req) int {
		if q.ts == 0 {
			q.ts = time.Now().UnixMilli()
		}
		msg := fmt.Sprintf("railpunch-activity\n%d\n%s\n%s\n%s", q.ts, q.kind, q.env, q.token)
		if q.signOverride != "" {
			msg = q.signOverride
		}
		body, _ := json.Marshal(map[string]any{"device": q.dev.id, "ts": q.ts, "kind": q.kind, "env": q.env, "token": q.token, "sig": q.dev.sign(msg)})
		r := httptest.NewRequest("POST", "/api/rtc/activity", strings.NewReader(string(body)))
		if q.origin != "" {
			r.Header.Set("Origin", q.origin)
		}
		w := httptest.NewRecorder()
		rc.activityHandler(w, r)
		return w.Code
	}
	acts := func() []actToken {
		s.push.mu.Lock()
		defer s.push.mu.Unlock()
		return append([]actToken(nil), s.push.Acts...)
	}

	cases := []struct {
		name string
		q    req
		want int
	}{
		{"승인 전 기기", req{dev: pend, kind: "update", env: "sandbox", token: tok}, 403},
		{"모르는 기기", req{dev: testDevice{"nobody", ok.key}, kind: "update", env: "sandbox", token: tok}, 403},
		{"다른 열쇠로 서명", req{dev: stranger, kind: "update", env: "sandbox", token: tok}, 403},
		{"2분 넘은 요청", req{dev: ok, ts: time.Now().Add(-3 * time.Minute).UnixMilli(), kind: "update", env: "sandbox", token: tok}, 403},
		{"서명 뒤 토큰 바꿔치기", req{dev: ok, kind: "update", env: "sandbox", token: tok, signOverride: fmt.Sprintf("railpunch-activity\n%d\nupdate\nsandbox\n%s", time.Now().UnixMilli(), strings.Repeat("cd", 32))}, 403},
		{"허용하지 않은 출처", req{dev: ok, kind: "update", env: "sandbox", token: tok, origin: "https://evil.example"}, 403},
		{"올바르지 않은 토큰", req{dev: ok, kind: "update", env: "sandbox", token: "zz"}, 400},
	}
	for _, c := range cases {
		if got := call(c.q); got != c.want {
			t.Errorf("%s: %d, 기대 %d", c.name, got, c.want)
		}
	}
	if n := len(acts()); n != 0 {
		t.Fatalf("거절한 요청의 토큰이 저장됨: %d개", n)
	}

	if got := call(req{dev: ok, kind: "update", env: "sandbox", token: tok, origin: "https://railpun.ch"}); got != 200 {
		t.Fatalf("정상 요청이 거절됨: %d", got)
	}
	a := acts()
	if len(a) != 1 || a[0].Token != tok || a[0].Kind != "update" || a[0].Env != "sandbox" || a[0].Member != ownerID {
		t.Fatalf("저장된 토큰이 틀림: %+v", a)
	}
	// start는 환경마다 하나만 남는다
	tok2, tok3 := strings.Repeat("cd", 32), strings.Repeat("ef", 32)
	call(req{dev: ok, kind: "start", env: "production", token: tok2})
	call(req{dev: ok, kind: "start", env: "production", token: tok3})
	starts := 0
	for _, t2 := range acts() {
		if t2.Kind == "start" {
			starts++
			if t2.Token != tok3 {
				t.Fatalf("옛 start 토큰이 남음: %s", t2.Token)
			}
		}
	}
	if starts != 1 {
		t.Fatalf("start 토큰 %d개", starts)
	}

	// 원격 접속을 끄면 받지 않는다
	s.localOnly.Store(true)
	if got := call(req{dev: ok, kind: "update", env: "sandbox", token: strings.Repeat("12", 32)}); got != 403 {
		t.Fatalf("원격 접속을 끈 상태에서 받음: %d", got)
	}
}

// 불변식: 승인 전 기기는 TURN 임시 자격(/api/rtc/ice)도 받지 못한다.
func TestRTCIcePending(t *testing.T) {
	_, rc := newTestRTC(t)
	ok := addTestDevice(t, rc, "dev-ok", false)
	pend := addTestDevice(t, rc, "dev-pending", true)
	var lastBody string
	call := func(d testDevice) int {
		ts := time.Now().UnixMilli()
		body, _ := json.Marshal(map[string]any{"device": d.id, "ts": ts, "sig": d.sign(fmt.Sprintf("railpunch-ice\n%d", ts))})
		w := httptest.NewRecorder()
		rc.iceHandler(w, httptest.NewRequest("POST", "/api/rtc/ice", strings.NewReader(string(body))))
		lastBody = w.Body.String()
		return w.Code
	}
	if c := call(pend); c != 403 || !strings.Contains(lastBody, `"code":"pending"`) {
		t.Fatalf("승인 전 기기가 ICE를 받음(또는 code가 pending이 아님): %d %s", c, lastBody)
	}
	if c := call(ok); c != 200 {
		t.Fatalf("승인한 기기가 ICE를 못 받음: %d", c)
	}
}

// S10: 조작권 이름. 브라우저는 "Web", 앱은 짝 맺을 때 받은 이름, 종류를 모르는 옛 기록은 이름 그대로.
func TestDeviceLabelKind(t *testing.T) {
	req := func(ua string) *http.Request {
		r := httptest.NewRequest("POST", "/api/rtc/offer", nil)
		r.Header.Set("User-Agent", ua)
		return r
	}
	if clientKind("app", req("Mozilla/5.0")) != "app" || clientKind("x", req("Mozilla/5.0 (iPhone)")) != "web" ||
		clientKind("", req("Railpunch/12 CFNetwork/3826 Darwin/25.0.0")) != "app" || clientKind("", req("Go-http-client/1.1")) != "" {
		t.Fatal("clientKind가 틀림")
	}
	for _, c := range []struct {
		d    *rtcDevice
		want string
	}{
		{&rtcDevice{Name: "iPhone", Kind: "web"}, "Web"},
		{&rtcDevice{Name: "iPad", Kind: "app"}, "iPad"},
		{&rtcDevice{Name: "iPhone"}, "iPhone"},
		{&rtcDevice{}, "휴대폰"},
		{nil, "휴대폰"},
	} {
		if got := deviceLabel(c.d); got != c.want {
			t.Errorf("%+v → %q, 기대 %q", c.d, got, c.want)
		}
	}
}

// S17: offer의 build 값은 영숫자 8자까지만 로그에 찍고, 없으면 「없음」.
func TestBuildTag(t *testing.T) {
	cases := map[string]string{"DpxaAc5E9z": "DpxaAc5E", "": "없음", "a\nb\x1b[31m": "ab31m", "가나다": "없음", "ab-12_cd": "ab12cd"}
	for in, want := range cases {
		if got := buildTag(in); got != want {
			t.Errorf("%q → %q, 기대 %q", in, got, want)
		}
	}
}

// S25: 기기 지움 로그 한 줄(id·kind·이름, 열쇠는 안 찍음).
func TestForgetLog(t *testing.T) {
	d := &rtcDevice{ID: "dev-1", Name: "iPhone", Kind: "web", Pub: "PUBKEYVALUE"}
	if got := forgetLog("dev-1", d); got != "기기 지움: dev-1 (web, iPhone)" {
		t.Fatal(got)
	}
	if got := forgetLog("dev-2", &rtcDevice{Name: "iPhone"}); got != "기기 지움: dev-2 (종류 모름, iPhone)" {
		t.Fatal(got)
	}
	if got := forgetLog("dev-3", nil); got != "기기 지움: dev-3 (없는 기기)" {
		t.Fatal(got)
	}
}
