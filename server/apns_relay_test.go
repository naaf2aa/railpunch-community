package main

// 앱 알림 중계(apns_relay.go): apns.json이 없으면 안내 서버 call로 {t:"push"}, 프레임 꼴(소문자 토큰·64자 미만 건너뜀·
// kind·lang 정리·category·sealed·Worker 꼴에 안 맞는 tag·ticket), gone이면 토큰 지움, off는 한 번만, 직접 보내기가 먼저, ready 값.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// targets: sendTo처럼 기기마다 열쇠를 붙인다(시험용).
func (p *Push) targets() []apnsTarget {
	var out []apnsTarget
	for _, d := range p.APNs {
		var k *pushKey
		if d.Device != "" && p.Keys[d.Device] != nil {
			k = p.Keys[d.Device]
		}
		out = append(out, apnsTarget{d, k})
	}
	return out
}

func testPushKey(t *testing.T) *pushKey {
	t.Helper()
	return &pushKey{K: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", ID: 1}
}

// directTestAPNs: 가짜 열쇠와 늘 200인 가짜 Apple 서버로 켠 직접 보내기.
func directTestAPNs(t *testing.T) *APNs {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	a := &APNs{cfg: apnsConfig{KeyID: "K", TeamID: "T", Topic: "ch.railpun.app"}, key: k, client: &http.Client{Transport: handlerTransport{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})}},
		hosts: map[string]string{"sandbox": "https://apns.test", "production": "https://apns.test"}}
	return a
}

type fakeRelay struct {
	mu     sync.Mutex
	frames []map[string]any
	reply  func(f map[string]any) string
}

func (f *fakeRelay) call(m map[string]any) ([]byte, error) {
	f.mu.Lock()
	f.frames = append(f.frames, m)
	f.mu.Unlock()
	return []byte(f.reply(m)), nil
}

func relayPush(t *testing.T, fr *fakeRelay) *Push {
	t.Helper()
	p := loadPush(t.TempDir())
	if p.apns.ready() {
		t.Fatal("직접 보내기가 켜짐")
	}
	p.relay = func() func(map[string]any) ([]byte, error) { return fr.call }
	return p
}

func TestAPNsRelayFrames(t *testing.T) {
	gone := strings.Repeat("dd", 32)
	fr := &fakeRelay{reply: func(f map[string]any) string {
		if f["token"] == gone {
			return `{"t":"push","ok":false,"code":"gone","reason":"Unregistered"}`
		}
		return `{"t":"push","ok":true}`
	}}
	p := relayPush(t, fr)
	upper := strings.Repeat("AB", 32)
	p.Keys = map[string]*pushKey{"phone1": testPushKey(t)}
	p.APNs = []apnsDevice{
		{Token: upper, Env: "sandbox", Lang: "en", Device: "phone1"},
		{Token: strings.Repeat("cc", 32), Env: "weird", Lang: "xx"},
		{Token: strings.Repeat("ee", 16), Env: "production"}, // 옛 32자 토큰: 건너뜀
		{Token: gone, Env: "production"},
	}
	p.sendAPNs(p.targets(), pushMsg{Title: "R-01 · 확인 필요", Body: "질문", Tag: "세션-가", Ticket: "가-01", Kind: "ask", AskID: "ask-1", Opts: 3})
	if len(fr.frames) != 3 {
		t.Fatalf("프레임 %d개: %v", len(fr.frames), fr.frames)
	}
	a := fr.frames[0]
	if a["t"] != "push" || a["plat"] != "apns" || a["token"] != strings.ToLower(upper) || a["env"] != "sandbox" || a["lang"] != "en" || a["kind"] != "ask" || a["cat"] != "QASK3" {
		t.Fatalf("첫 프레임: %v", a)
	}
	if !strings.HasPrefix(a["tag"].(string), "h-") || len(a["tag"].(string)) != 18 || a["ticket"] != "" {
		t.Fatalf("한글 tag·ticket: %v %v", a["tag"], a["ticket"])
	}
	s, _ := a["sealed"].(map[string]any)
	if s == nil || s["v"] != 1 || s["n"] == "" {
		t.Fatalf("감싼 값: %v", a["sealed"])
	}
	// 앱처럼 바깥 tag로 푼다(바꾼 tag도 AAD와 같아야 풀림)
	in, err := openPush(testPushKey(t), a["tag"].(string), &pushSealed{V: 1, Kid: s["kid"].(int64), N: s["n"].(string), E: s["e"].(string)})
	if err != nil || in.AskID != "ask-1" || in.Ticket != "가-01" {
		t.Fatalf("바깥 tag로 풀기: %v %+v", err, in)
	}
	b := fr.frames[1]
	if b["env"] != "production" || b["lang"] != "en" || b["sealed"] != nil || b["cat"] != "QASK" {
		t.Fatalf("열쇠 없는 기기: %v", b)
	}
	if bs, _ := json.Marshal(fr.frames[0]); len(bs) > 4096 {
		t.Fatalf("프레임이 4KB를 넘음: %d", len(bs))
	}
	for _, d := range p.APNs {
		if d.Token == gone {
			t.Fatal("gone 토큰을 지우지 않음")
		}
	}
	if len(p.APNs) != 3 {
		t.Fatalf("남은 기기 %d", len(p.APNs))
	}
	// kind·tag가 Worker 꼴이면 그대로, 모르는 kind는 other, ko는 빈 lang에서
	fr.frames = nil
	p.APNs = []apnsDevice{{Token: strings.Repeat("aa", 32), Env: "production"}}
	p.sendAPNs(p.targets(), pushMsg{Title: "x", Tag: "R-02", Ticket: "M2·S-17", Kind: "test"})
	if f := fr.frames[0]; f["tag"] != "R-02" || f["ticket"] != "M2·S-17" || f["kind"] != "other" || f["lang"] != "ko" || f["cat"] != "" {
		t.Fatalf("보통 프레임: %v", f)
	}
}

// off는 한 번만 로그하고 그 차례의 남은 기기는 보내지 않는다. 중계가 없으면 아무것도 하지 않는다.
func TestAPNsRelayOffAndNone(t *testing.T) {
	fr := &fakeRelay{reply: func(map[string]any) string { return `{"t":"push","ok":false,"code":"off"}` }}
	p := relayPush(t, fr)
	p.APNs = []apnsDevice{{Token: strings.Repeat("aa", 32)}, {Token: strings.Repeat("bb", 32)}}
	p.sendAPNs(p.targets(), pushMsg{Title: "x", Kind: "done"})
	if len(fr.frames) != 1 || !p.relayOff.Load() || len(p.APNs) != 2 {
		t.Fatalf("off: %d %v %d", len(fr.frames), p.relayOff.Load(), len(p.APNs))
	}
	p.relay = func() func(map[string]any) ([]byte, error) { return nil }
	p.sendAPNs(p.targets(), pushMsg{Title: "x", Kind: "done"}) // 멈추거나 터지지 않음
	if len(fr.frames) != 1 {
		t.Fatal("중계 없을 때 보냄")
	}
}

// pushAPNs의 ready·/api/push의 appsReady는 직접 또는 중계.
func TestAPNsRelayReady(t *testing.T) {
	s := &Server{push: loadPush(t.TempDir())}
	s.push.relay = func() func(map[string]any) ([]byte, error) { return nil }
	ready := func() bool {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/push/apns", strings.NewReader(`{"token":"`+strings.Repeat("ab", 32)+`","env":"sandbox"}`))
		s.pushAPNs(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out["ready"] == true
	}
	if ready() {
		t.Fatal("중계도 직접도 없는데 ready")
	}
	fr := &fakeRelay{reply: func(map[string]any) string { return `{"ok":true}` }}
	s.push.relay = func() func(map[string]any) ([]byte, error) { return fr.call }
	if !ready() {
		t.Fatal("중계가 있는데 ready 아님")
	}
}

// 직접 보내기(apns.json)가 있으면 중계를 쓰지 않는다.
func TestAPNsDirectBeatsRelay(t *testing.T) {
	fr := &fakeRelay{reply: func(map[string]any) string { return `{"ok":true}` }}
	p := loadPush(t.TempDir())
	p.apns = directTestAPNs(t)
	p.relay = func() func(map[string]any) ([]byte, error) { return fr.call }
	p.APNs = []apnsDevice{{Token: strings.Repeat("aa", 32), Env: "sandbox"}}
	p.sendAPNs(p.targets(), pushMsg{Title: "x", Kind: "done", Tag: "t"})
	if len(fr.frames) != 0 {
		t.Fatal("직접 보내기가 있는데 중계함")
	}
}
