package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Windows·Linux 정식판 로컬 웹 호스트(-host-release, R35 B1~B3).
// 메뉴바 앱이 없는 OS에서 브라우저 지문 승인(-approve-browser, 2분 1회)으로 로그인한다.
// Mac 기본 실행과 -host-preview(dev) 경로는 건드리지 않는다.

// hostReleaseBuild: 정식판 묶음 빌드가 -ldflags "-X main.hostReleaseBuild=1"로 넣는다(buildDate와 함께).
// "1"이면 -edition dev와 -host-preview로 우회하지 못한다. 기본 edition도 release가 된다.
var hostReleaseBuild string

const (
	hostReleaseAddr   = "127.0.0.1:14317"
	hostReleaseOrigin = "http://" + hostReleaseAddr
	hostStateMark     = "host-edition" // 상태 폴더 표식: 이 폴더를 처음 연 판(release)
)

// hostReleaseOrigins: 로컬 화면과 edge(app.railpun.ch)가 넘겨주는 짝맺기·offer·ice 요청만.
var hostReleaseOrigins = hostReleaseOrigin + "," + appOrigin

func releaseOnlyBuild() bool { return hostReleaseBuild == "1" }

// defaultEdition: 정식판 묶음 빌드는 인자·환경 변수가 없으면 release.
func defaultEdition() string {
	if releaseOnlyBuild() {
		return envOr("EDITION", "release")
	}
	return envOr("EDITION", "dev")
}

// hostOpts: 켜는 인자 검사에 쓰는 값. 시험이 OS·빌드 값을 바꿔 넣는다.
type hostOpts struct {
	GOOS         string
	ReleaseBuild bool
	BuildDate    string
	Edition      string
	Preview      bool // -host-preview
	Release      bool // -host-release
	Approve      bool // -approve-browser(서버를 켜지 않는 하위 명령)
	Addr         string
	Origin       string
	DefAddr      string // -addr 기본값
	DefOrigin    string // -origin 기본값
	Web          string
	Exe          string
}

// checkHostMode: 켜기 전 인자 검사. 쓸 주소와 출처 목록을 돌려준다(-host-release가 아니면 받은 값 그대로).
// 정식판 빌드는 서버를 -host-release로만 켠다(일반 시작 경로로 빠져 아래 검사를 건너뛰지 않게).
// 서버를 켜지 않는 -approve-browser만 예외다. codex-hook·hold는 flag 전에 갈라져 여기 오지 않는다.
// -host-release의 주소·출처는 RAILPUNCH_ADDR·ORIGIN(-addr·-origin 기본값)이 무엇이든 고정값만 돌려준다.
func checkHostMode(o hostOpts) (addr, origin string, err error) {
	if o.ReleaseBuild {
		if o.Edition != "release" {
			return "", "", errors.New("정식판 빌드는 -edition release로만 켭니다")
		}
		if o.Preview {
			return "", "", errors.New("정식판 빌드에서는 -host-preview를 쓸 수 없습니다(-host-release)")
		}
		if t, e := time.Parse("2006-01-02", o.BuildDate); e != nil || t.IsZero() {
			return "", "", errors.New("정식판 빌드에 buildDate가 없습니다(-X main.buildDate=YYYY-MM-DD)")
		}
	}
	if !o.Release {
		if o.ReleaseBuild && !o.Approve {
			return "", "", errors.New("정식판 빌드는 -host-release로만 서버를 켭니다")
		}
		return o.Addr, o.Origin, nil
	}
	switch {
	case !o.ReleaseBuild:
		return "", "", errors.New("-host-release는 정식판 빌드(-X main.hostReleaseBuild=1)에서만 켭니다")
	case o.GOOS != "windows" && o.GOOS != "linux":
		return "", "", errors.New("-host-release는 Windows·Linux 전용입니다(Mac은 메뉴바 앱)")
	case o.Edition != "release":
		return "", "", errors.New("-host-release는 -edition release에서만 켭니다")
	case o.Preview:
		return "", "", errors.New("-host-release와 -host-preview는 함께 쓸 수 없습니다")
	case o.Addr != o.DefAddr && o.Addr != hostReleaseAddr:
		return "", "", fmt.Errorf("-host-release 주소는 %s 고정입니다", hostReleaseAddr)
	case o.Origin != o.DefOrigin && o.Origin != hostReleaseOrigins:
		return "", "", fmt.Errorf("-host-release 출처는 %s 고정입니다", hostReleaseOrigins)
	case o.Web == "":
		return "", "", errors.New("-host-release는 -web(웹 빌드 폴더)이 필요합니다")
	}
	for _, p := range []string{o.Exe, o.Web} {
		if previewInstallPath(p) {
			return "", "", fmt.Errorf("시험판 설치 경로에서는 정식판을 켜지 않습니다: %s", p)
		}
	}
	return hostReleaseAddr, hostReleaseOrigins, nil
}

// previewInstallPath: scripts/host-preview가 쓰는 설치 이름(RailpunchPreview, railpunch-preview).
func previewInstallPath(p string) bool {
	p = strings.ToLower(filepath.ToSlash(p))
	return strings.Contains(p, "railpunchpreview") || strings.Contains(p, "railpunch-preview")
}

// guardHostState: dev 시험판 상태 폴더를 정식판이 이어 쓰지 않게 한다.
// 표식이 release면 통과, 다른 값이면 막음. 표식이 없을 때 시험판 흔적(옆 workspace-<이름> 폴더,
// 남은 browser-approval)이 있으면 막고, 없으면 표식을 쓴다.
func guardHostState(dir string) error {
	mark := filepath.Join(dir, hostStateMark)
	if b, err := os.ReadFile(mark); err == nil {
		if strings.TrimSpace(string(b)) == "release" {
			return nil
		}
		return fmt.Errorf("다른 판(%s)이 쓰던 상태 폴더입니다: %s", strings.TrimSpace(string(b)), dir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	clean := filepath.Clean(dir)
	if fi, err := os.Stat(filepath.Join(filepath.Dir(clean), "workspace-"+filepath.Base(clean))); err == nil && fi.IsDir() {
		return fmt.Errorf("시험판(-host-preview) 상태 폴더로 보입니다. 다른 -state를 쓰세요: %s", dir)
	}
	if _, err := os.Lstat(filepath.Join(dir, "browser-approval")); err == nil {
		return fmt.Errorf("시험판 승인 파일이 남은 상태 폴더입니다: %s", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeFileAtomic(mark, []byte("release"), 0o600)
}

// approveHost: -approve-browser. 정식판 빌드는 승인 파일을 쓰기 전에 상태 폴더 검사(guardHostState)를
// 먼저 해 표식을 남긴다. 그래서 첫 시작 전에 승인부터 해도 서버가 막히지 않고, 시험판·다른 판 폴더에는
// 승인 파일을 쓰지 않는다. 표식 없이 승인 파일만 놓인 폴더는 서버 시작(guardHostState)이 계속 막는다.
func approveHost(dir string, release bool, in io.Reader) error {
	if release {
		if err := guardHostState(dir); err != nil {
			return err
		}
	}
	return approvePreview(dir, in)
}

// requireReleaseReady: 기기 키(RTC)나 라이선스를 준비하지 못하면 이 모드에서는 켜지 않는다
// (Mac처럼 s.lic=nil로 라이선스 막기를 건너뛰지 않게).
func requireReleaseReady(s *Server) error {
	if s.rtc == nil {
		return errors.New("기기 키(WebRTC)를 준비하지 못해 정식판을 켜지 않습니다")
	}
	if s.lic == nil {
		return errors.New("라이선스를 준비하지 못해 정식판을 켜지 않습니다")
	}
	if len(licensePubKeys) == 0 {
		return errors.New("라이선스 서명 공개 열쇠가 없어 정식판을 켜지 않습니다")
	}
	return nil
}

// restrictHostOrigins: newServer가 -web 때 더하는 localhost:<포트>를 뺀다. 출처는 hostReleaseOrigins 둘만.
func restrictHostOrigins(s *Server) {
	allow := map[string]bool{}
	for _, o := range strings.Split(hostReleaseOrigins, ",") {
		allow[o] = true
	}
	for o := range s.origins {
		if !allow[o] {
			delete(s.origins, o)
		}
	}
}

// hostLogin: POST /api/host-login. 검증은 previewLogin(지문 2분 1회)을 그대로 쓰고,
// 앞에서 루프백·고정 Host·고정 Origin만 받고 RTC·프록시를 거친 요청을 막는다.
func (s *Server) hostLogin(dir string) http.HandlerFunc {
	inner := s.previewLogin(dir)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		proxied := r.Header.Get("Cf-Connecting-Ip") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != ""
		if err != nil || ip == nil || !ip.IsLoopback() || proxied || r.Context().Value(rtcAuthKey{}) != nil ||
			r.Host != hostReleaseAddr || r.Header.Get("Origin") != hostReleaseOrigin {
			http.Error(w, "origin", 403)
			return
		}
		inner(w, r)
	}
}
