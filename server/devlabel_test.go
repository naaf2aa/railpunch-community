package main

// 1.3.0 짝 기기 구분(devlabel.go): 짝 맺을 때 설명(client)은 정해진 이름만, 이름 바꾸기는 Mac 화면만,
// 옛 기록은 빈 값, 시험 주소 표시는 내보낼 때만.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func pairWith(t *testing.T, rc *RTC, kind, client string, hdr map[string]string) *rtcDevice {
	t.Helper()
	code := "c" + randHex(4)
	rc.mu.Lock()
	rc.codes[code] = time.Now().Add(time.Minute)
	rc.mu.Unlock()
	body := `{"code":"` + code + `","pub":"` + newPub(t) + `","name":"폰","kind":"` + kind + `"` + client + `}`
	r := httptest.NewRequest("POST", "/api/rtc/pair", strings.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	rc.pair(w, r)
	if w.Code != 200 {
		t.Fatalf("짝 맺기 %d %s", w.Code, w.Body.String())
	}
	var out struct{ Device string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	rc.mu.Lock()
	defer rc.mu.Unlock()
	d := *rc.device(out.Device)
	return &d
}

func TestDevClientOnPair(t *testing.T) {
	_, rc := newTestRTC(t)
	const iphoneUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Mobile/15E148 Safari/604.1"
	for _, c := range []struct {
		name, kind, client string
		hdr                map[string]string
		want               *devClient
	}{
		{"웹이 보냄(대소문자 무시)", "web", `,"client":{"os":"ios","browser":"SAFARI"}`, nil, &devClient{OS: "iOS", Browser: "Safari"}},
		{"판 번호·모델은 버림", "web", `,"client":{"os":"iOS 18.2","browser":"Chrome 131"}`, nil, nil},
		{"모르는 이름은 버림", "web", `,"client":{"os":"Android","browser":"<b>Railpunch 공식</b>"}`, nil, &devClient{OS: "Android"}},
		{"앱은 브라우저·홈 화면 없음", "app", `,"client":{"os":"iPadOS","browser":"Safari","home":true}`, nil, &devClient{OS: "iPadOS"}},
		{"웹 홈 화면 앱", "web", `,"client":{"os":"iOS","browser":"Safari","home":true}`, nil, &devClient{OS: "iOS", Browser: "Safari", Home: true}},
		{"home은 bool만(꼴이 틀리면 설명만 버리고 짝은 맺음)", "web", `,"client":{"os":"iOS","home":"yes"}`, nil, nil},
		{"client가 객체가 아님", "web", `,"client":"iPhone 16 Pro"`, nil, nil},
		{"앱은 브라우저 없음(home 없음)", "app", `,"client":{"os":"iPadOS","browser":"Safari"}`, nil, &devClient{OS: "iPadOS"}},
		{"안 보내고 바로 온 요청은 UA", "", "", map[string]string{"User-Agent": iphoneUA}, &devClient{OS: "iOS", Browser: "Safari"}},
		{"안내 서버를 거치면 UA를 쓰지 않음", "web", "", map[string]string{"User-Agent": iphoneUA, "X-Railpunch-Client-Ip": "203.0.113.9"}, nil},
		{"아무것도 없음", "web", "", nil, nil},
	} {
		rc.mu.Lock()
		rc.devices = nil // 5대 제한에 걸리지 않게 경우마다 비움
		rc.mu.Unlock()
		d := pairWith(t, rc, c.kind, c.client, c.hdr)
		if (d.Client == nil) != (c.want == nil) || (d.Client != nil && *d.Client != *c.want) {
			t.Errorf("%s: %+v, 바람 %+v", c.name, d.Client, c.want)
		}
		if c.want != nil && c.want.Browser == "Safari" { // 저장한 기록에 client가 남고, 내보낼 때만 붙는 칸은 남지 않는다
			b, _ := os.ReadFile(rc.path)
			if !strings.Contains(string(b), `"browser": "Safari"`) || strings.Contains(string(b), "testOrigin") || strings.Contains(string(b), `"fp"`) {
				t.Fatalf("devices.json: %s", b)
			}
		}
	}
}

func TestUAClient(t *testing.T) {
	for ua, want := range map[string]devClient{
		"Mozilla/5.0 (Linux; Android 15; SM-S938N) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/27.0 Chrome/125.0.0.0 Mobile Safari/537.36": {OS: "Android", Browser: "Samsung Internet"},
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0":              {OS: "Windows", Browser: "Edge"},
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                      {OS: "macOS", Browser: "Chrome"},
		"Mozilla/5.0 (iPad; CPU OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0 Mobile/15E148 Safari/604.1":              {OS: "iPadOS", Browser: "Chrome"},
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                                     {OS: "Linux", Browser: "Firefox"},
		"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                             {OS: "ChromeOS", Browser: "Chrome"},
		"Railpunch/1.3.0 CFNetwork/1568 Darwin/24.2.0": {},
	} {
		if got := uaClient(ua); got != want {
			t.Errorf("%s: %+v, 바람 %+v", ua, got, want)
		}
	}
}

func TestDevLabel(t *testing.T) {
	s, rc := newTestRTC(t)
	s.audit = newAudit(t.TempDir())
	rc.mu.Lock()
	rc.devices = append(rc.devices, rtcDevice{ID: "dev-w", Kind: "web", Name: "휴대폰", Pub: newPub(t)}, rtcDevice{ID: "dev-a", Kind: "app", Name: "iPhone", Pub: newPub(t)})
	rc.mu.Unlock()
	call := func(id, actor, body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", "/api/rtc/devices/"+id+"/label", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		rc.setLabel(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	for _, c := range []struct {
		id, actor, body, code string
		st                    int
	}{
		{"dev-w", "device:dev-w", `{"label":"x"}`, "mac-only", 403},
		{"dev-w", "hook:R-1", `{"label":"x"}`, "mac-only", 403},
		{"dev-w", "unknown", `{"label":"x"}`, "mac-only", 403},
		{"dev-w", "mac", `{}`, "bad-request", 400},
		{"dev-w", "mac", `{"label":"` + strings.Repeat("가", 41) + `"}`, "label-too-long", 400},
		{"dev-w", "mac", `{"label":"엄마‮iPad"}`, "bad-label", 400},
		{"dev-w", "mac", `{"label":"줄\n바꿈"}`, "bad-label", 400},
		{"dev-x", "mac", `{"label":"없음"}`, "no-device", 404},
	} {
		if st, out := call(c.id, c.actor, c.body); st != c.st || out["code"] != c.code {
			t.Errorf("%+v: %d %v", c, st, out)
		}
	}
	if st, out := call("dev-w", "mac", `{"label":"  `+strings.Repeat("가", 40)+`  "}`); st != 200 || out["label"] != strings.Repeat("가", 40) {
		t.Fatalf("40자: %d %v", st, out)
	}
	if st, _ := call("dev-a", "mac", `{"label":"엄마 iPad"}`); st != 200 {
		t.Fatal(st)
	}
	rc.mu.Lock()
	if got := deviceLabel(rc.device("dev-a")); got != "엄마 iPad" {
		t.Errorf("조작권 이름 %q", got)
	}
	rc.mu.Unlock()
	// 빈 값이면 원래 이름으로
	if st, out := call("dev-a", "mac", `{"label":""}`); st != 200 || out["label"] != "" {
		t.Fatalf("지우기 %d %v", st, out)
	}
	rc.mu.Lock()
	if got := deviceLabel(rc.device("dev-a")); got != "iPhone" {
		t.Errorf("지운 뒤 %q", got)
	}
	rc.mu.Unlock()
	// 다시 읽어도 이름이 남는다
	call("dev-w", "mac", `{"label":"회사 노트북"}`)
	rc2, err := loadRTC(s)
	if err != nil {
		t.Fatal(err)
	}
	if d := rc2.device("dev-w"); d == nil || d.Label != "회사 노트북" {
		t.Fatalf("다시 읽기 %+v", d)
	}
}

// 옛 기록(1.2.x devices.json)은 새 칸이 없어 빈 값, 목록에는 시험 주소 표시만 계산해 붙는다.
func TestDevOldRecordAndTestOrigin(t *testing.T) {
	var devs []rtcDevice
	old := `[{"id":"dev-1","name":"휴대폰","pub":"","pairedAt":"2026-12-01T00:00:00Z","kind":"web","origin":"https://app.railpun.ch"},
		{"id":"dev-2","name":"iPhone","pub":"","pairedAt":"2026-12-01T00:00:00Z"},
		{"id":"dev-3","name":"폰","pub":"","pairedAt":"2026-12-01T00:00:00Z","kind":"web","origin":"https://rp-test.example.workers.dev"}]`
	if err := json.Unmarshal([]byte(old), &devs); err != nil {
		t.Fatal(err)
	}
	for _, d := range devs {
		if d.Client != nil || d.Label != "" || d.TestOrig {
			t.Fatalf("옛 기록 %+v", d)
		}
	}
	out := withFp(append([]rtcDevice{}, devs...))
	if out[0].TestOrig || out[1].TestOrig || !out[2].TestOrig || devs[2].TestOrig {
		t.Fatalf("시험 주소 %v %v %v (원본 %v)", out[0].TestOrig, out[1].TestOrig, out[2].TestOrig, devs[2].TestOrig)
	}
	b, _ := json.Marshal(out[0])
	if strings.Contains(string(b), "client") || strings.Contains(string(b), "label") || strings.Contains(string(b), "testOrigin") {
		t.Fatalf("빈 칸이 나감: %s", b)
	}
	for o, want := range map[string]bool{
		"": false, "https://railpun.ch": false, "https://app.railpun.ch": false, "https://APP.railpun.ch": false,
		"http://app.railpun.ch": true, "https://railpun.ch.evil.dev": true, "https://xrailpun.ch": true,
		"https://rp-test.example.workers.dev": true, "http://localhost:5179": true, "%%": true,
	} {
		if got := testOrigin(o); got != want {
			t.Errorf("testOrigin(%q) = %v", o, got)
		}
	}
}
