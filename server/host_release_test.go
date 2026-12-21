package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hostOK() hostOpts {
	return hostOpts{GOOS: "linux", ReleaseBuild: true, BuildDate: "2026-12-18", Edition: "release", Release: true,
		Addr: "127.0.0.1:4317", Origin: "def", DefAddr: "127.0.0.1:4317", DefOrigin: "def", Web: "/opt/railpunch/web", Exe: "/opt/railpunch/railpunch"}
}

func TestCheckHostMode(t *testing.T) {
	addr, origin, err := checkHostMode(hostOK())
	if err != nil || addr != hostReleaseAddr || origin != "http://127.0.0.1:14317,https://app.railpun.ch" {
		t.Fatal(addr, origin, err)
	}
	// 패키징 스크립트처럼 고정값을 직접 줘도 통과
	o := hostOK()
	o.GOOS, o.Addr, o.Origin = "windows", hostReleaseAddr, hostReleaseOrigins
	if _, _, err := checkHostMode(o); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(*hostOpts){
		"빌드 변수 없음":  func(o *hostOpts) { o.ReleaseBuild = false },
		"Mac":       func(o *hostOpts) { o.GOOS = "darwin" },
		"dev":       func(o *hostOpts) { o.Edition = "dev" },
		"preview":   func(o *hostOpts) { o.Preview = true },
		"다른 주소":     func(o *hostOpts) { o.Addr = "127.0.0.1:4317"; o.DefAddr = "x" },
		"다른 출처":     func(o *hostOpts) { o.Origin = "https://evil.example" },
		"web 없음":    func(o *hostOpts) { o.Web = "" },
		"buildDate": func(o *hostOpts) { o.BuildDate = "" },
		"시험판 경로":    func(o *hostOpts) { o.Exe = `C:\Users\a\AppData\Local\RailpunchPreview\railpunch.exe` },
		"시험판 web":   func(o *hostOpts) { o.Web = "/home/a/.local/share/railpunch-preview/web" },
	}
	for name, f := range bad {
		o := hostOK()
		f(&o)
		if _, _, err := checkHostMode(o); err == nil {
			t.Errorf("%s: 막아야 함", name)
		}
	}
}

func TestCheckHostModeKeepsOthers(t *testing.T) {
	// Mac 기본(dev, 빌드 변수 없음): 받은 값 그대로
	o := hostOpts{GOOS: "darwin", Edition: "dev", Addr: "127.0.0.1:4317", Origin: "x"}
	if a, g, err := checkHostMode(o); err != nil || a != o.Addr || g != o.Origin {
		t.Fatal(a, g, err)
	}
	// -host-preview dev 시험판: 그대로
	o = hostOpts{GOOS: "linux", Edition: "dev", Preview: true, Addr: "127.0.0.1:14317", Origin: "http://127.0.0.1:14317"}
	if a, g, err := checkHostMode(o); err != nil || a != o.Addr || g != o.Origin {
		t.Fatal(a, g, err)
	}
	// 정식판 빌드는 dev·preview로 우회 못 함(-host-release 없이도)
	for _, o := range []hostOpts{
		{ReleaseBuild: true, BuildDate: "2026-12-18", Edition: "dev"},
		{ReleaseBuild: true, BuildDate: "2026-12-18", Edition: "release", Preview: true},
		{ReleaseBuild: true, Edition: "release"},
	} {
		if _, _, err := checkHostMode(o); err == nil {
			t.Errorf("%+v: 막아야 함", o)
		}
	}
	// 정식판 빌드는 -host-release 없이 일반 서버로 켜지 않는다(초기 검사 누락 방지)
	if _, _, err := checkHostMode(hostOpts{GOOS: "linux", ReleaseBuild: true, BuildDate: "2026-12-18", Edition: "release", Web: "/opt/railpunch/web"}); err == nil {
		t.Fatal("정식판 빌드의 일반 시작은 막아야 함")
	}
	// 서버를 켜지 않는 -approve-browser는 통과
	if _, _, err := checkHostMode(hostOpts{ReleaseBuild: true, BuildDate: "2026-12-18", Edition: "release", Approve: true}); err != nil {
		t.Fatal(err)
	}
	// -approve-browser여도 dev·preview·buildDate 없음은 막음
	for _, o := range []hostOpts{
		{ReleaseBuild: true, BuildDate: "2026-12-18", Edition: "dev", Approve: true},
		{ReleaseBuild: true, BuildDate: "2026-12-18", Edition: "release", Preview: true, Approve: true},
		{ReleaseBuild: true, Edition: "release", Approve: true},
	} {
		if _, _, err := checkHostMode(o); err == nil {
			t.Errorf("%+v: 막아야 함", o)
		}
	}
}

// RAILPUNCH_ADDR·ORIGIN이 -addr·-origin 기본값이 되어 검사에서 "기본값"으로 통과해도 쓰는 값은 고정값뿐이다.
func TestCheckHostModeEnvDefaultsIgnored(t *testing.T) {
	for _, env := range [][2]string{
		{"127.0.0.1:9999", "https://evil.example"},
		{"0.0.0.0:14317", "http://127.0.0.1:14317,https://evil.example"},
		{hostReleaseAddr, "*"},
	} {
		o := hostOK()
		o.Addr, o.DefAddr, o.Origin, o.DefOrigin = env[0], env[0], env[1], env[1]
		a, g, err := checkHostMode(o)
		if err != nil || a != hostReleaseAddr || g != hostReleaseOrigins {
			t.Fatalf("%v: %s %s %v", env, a, g, err)
		}
	}
}

func TestApproveHost(t *testing.T) {
	root := t.TempDir()
	hash := strings.Repeat("ab", 32)
	// 새 설치에서 서버보다 승인을 먼저 해도: 표식을 먼저 쓰고 승인 파일을 쓴다. 그 뒤 시작 검사 통과
	fresh := filepath.Join(root, "fresh")
	if err := approveHost(fresh, true, strings.NewReader(hash)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(fresh, hostStateMark)); string(b) != "release" {
		t.Fatalf("표식 %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(fresh, "browser-approval")); string(b) != hash {
		t.Fatalf("승인 %q", b)
	}
	if err := guardHostState(fresh); err != nil {
		t.Fatal(err)
	}
	// 표식 없이 승인 파일만 먼저 놓인 폴더: 승인도, 시작도 막고 파일은 그대로 둔다(덮어써 이어 쓰지 않음)
	planted := filepath.Join(root, "planted")
	_ = os.MkdirAll(planted, 0o700)
	_ = os.WriteFile(filepath.Join(planted, "browser-approval"), []byte(strings.Repeat("cd", 32)), 0o600)
	if approveHost(planted, true, strings.NewReader(hash)) == nil {
		t.Fatal("표식 없는 승인 파일 폴더는 막아야 함")
	}
	if b, _ := os.ReadFile(filepath.Join(planted, "browser-approval")); string(b) != strings.Repeat("cd", 32) {
		t.Fatal("막힌 폴더에 승인을 썼음")
	}
	if _, err := os.Stat(filepath.Join(planted, hostStateMark)); err == nil {
		t.Fatal("막힌 폴더에 표식을 썼음")
	}
	if guardHostState(planted) == nil {
		t.Fatal("시작도 막아야 함")
	}
	// 시험판 폴더(옆 workspace-<이름>)와 다른 판 표식에는 승인 파일을 쓰지 않음
	pv := filepath.Join(root, "state")
	_ = os.MkdirAll(filepath.Join(root, "workspace-state"), 0o700)
	dv := filepath.Join(root, "dv")
	_ = os.MkdirAll(dv, 0o700)
	_ = os.WriteFile(filepath.Join(dv, hostStateMark), []byte("dev"), 0o600)
	for _, d := range []string{pv, dv} {
		if approveHost(d, true, strings.NewReader(hash)) == nil {
			t.Fatalf("%s: 막아야 함", d)
		}
		if _, err := os.Lstat(filepath.Join(d, "browser-approval")); err == nil {
			t.Fatalf("%s: 승인 파일을 썼음", d)
		}
	}
	// 잘못된 지문은 표식만 남기고 승인 파일은 쓰지 않음
	bad := filepath.Join(root, "bad")
	if approveHost(bad, true, strings.NewReader("xyz")) == nil {
		t.Fatal("잘못된 지문")
	}
	if _, err := os.Lstat(filepath.Join(bad, "browser-approval")); err == nil {
		t.Fatal("잘못된 지문으로 승인 파일을 씀")
	}
	// 정식판 빌드가 아니면(시험판) 표식 없이 예전처럼 승인만
	dev := filepath.Join(root, "devapprove")
	_ = os.MkdirAll(dev, 0o700)
	if err := approveHost(dev, false, strings.NewReader(hash)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dev, hostStateMark)); err == nil {
		t.Fatal("시험판 승인이 정식판 표식을 씀")
	}
}

func TestDefaultEditionReleaseBuild(t *testing.T) {
	t.Setenv("RAILPUNCH_EDITION", "")
	t.Setenv("HATCH_EDITION", "")
	old := hostReleaseBuild
	defer func() { hostReleaseBuild = old }()
	hostReleaseBuild = ""
	if defaultEdition() != "dev" {
		t.Fatal("dev 기본")
	}
	hostReleaseBuild = "1"
	if defaultEdition() != "release" {
		t.Fatal("정식판 빌드 기본은 release")
	}
}

func TestGuardHostState(t *testing.T) {
	root := t.TempDir()
	fresh := filepath.Join(root, "fresh")
	if err := guardHostState(fresh); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(fresh, hostStateMark)); string(b) != "release" {
		t.Fatalf("표식 %q", b)
	}
	if err := guardHostState(fresh); err != nil { // 다시 켜도 통과
		t.Fatal(err)
	}
	// 시험판 흔적: 옆 workspace-<이름>
	pv := filepath.Join(root, "state")
	_ = os.MkdirAll(filepath.Join(root, "workspace-state"), 0o700)
	if guardHostState(pv) == nil {
		t.Fatal("시험판 상태 폴더는 막아야 함")
	}
	// 남은 browser-approval
	ap := filepath.Join(root, "ap")
	_ = os.MkdirAll(ap, 0o700)
	_ = os.WriteFile(filepath.Join(ap, "browser-approval"), []byte("x"), 0o600)
	if guardHostState(ap) == nil {
		t.Fatal("승인 파일이 남은 폴더는 막아야 함")
	}
	// 다른 표식
	dv := filepath.Join(root, "dv")
	_ = os.MkdirAll(dv, 0o700)
	_ = os.WriteFile(filepath.Join(dv, hostStateMark), []byte("dev"), 0o600)
	if guardHostState(dv) == nil {
		t.Fatal("dev 표식은 막아야 함")
	}
}

func TestRequireReleaseReady(t *testing.T) {
	if requireReleaseReady(&Server{}) == nil {
		t.Fatal("rtc 없음")
	}
	if requireReleaseReady(&Server{rtc: &RTC{}}) == nil {
		t.Fatal("lic 없음")
	}
	s := &Server{rtc: &RTC{}, lic: newLicenser("release", t.TempDir(), "m")}
	if err := requireReleaseReady(s); (err == nil) != (len(licensePubKeys) > 0) {
		t.Fatal(err)
	}
}

func TestRestrictHostOrigins(t *testing.T) {
	s := &Server{origins: map[string]bool{hostReleaseOrigin: true, appOrigin: true, "http://localhost:14317": true, "https://railpun.ch": true}}
	restrictHostOrigins(s)
	if len(s.origins) != 2 || !s.origins[hostReleaseOrigin] || !s.origins[appOrigin] {
		t.Fatal(s.origins)
	}
}

func TestHostLogin(t *testing.T) {
	dir := t.TempDir()
	s := Server{webs: loadWebSessions(dir), origins: map[string]bool{hostReleaseOrigin: true, appOrigin: true}}
	login := s.hostLogin(dir)
	proof := newToken()
	send := func(mod func(*http.Request), want int) {
		t.Helper()
		req := httptest.NewRequest("POST", hostReleaseOrigin+"/api/host-login", strings.NewReader(proof))
		req.RemoteAddr = "127.0.0.1:50000"
		req.Header.Set("Origin", hostReleaseOrigin)
		req.Header.Set("Content-Type", "text/plain")
		if mod != nil {
			mod(req)
		}
		w := httptest.NewRecorder()
		login(w, req)
		if w.Code != want {
			t.Fatalf("status %d, want %d", w.Code, want)
		}
		if want == 200 && !strings.Contains(w.Body.String(), `"session"`) {
			t.Fatal(w.Body.String())
		}
	}
	send(nil, 401) // 승인 전
	if err := approvePreview(dir, strings.NewReader(webHash(proof))); err != nil {
		t.Fatal(err)
	}
	// 승인이 있어도 막히는 요청(승인 파일을 쓰지 않음)
	send(func(r *http.Request) { r.Header.Set("Origin", appOrigin) }, 403)
	send(func(r *http.Request) { r.Header.Set("Origin", "http://localhost:14317"); r.Host = "localhost:14317" }, 403)
	send(func(r *http.Request) { r.Host = "evil.example:14317" }, 403)
	send(func(r *http.Request) { r.RemoteAddr = "192.168.0.5:50000" }, 403)
	send(func(r *http.Request) { r.Header.Set("Cf-Connecting-Ip", "1.2.3.4") }, 403)
	send(func(r *http.Request) { r.Header.Set("X-Forwarded-For", "1.2.3.4") }, 403)
	send(func(r *http.Request) { *r = *r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "phone")) }, 403)
	send(func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }, 403)
	send(nil, 200)
	send(nil, 401) // 한 번만
}
