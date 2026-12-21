// Railpunch 서버 0단계: 이 Mac에서 터미널 세션을 만들고 유지하며, 브라우저가 WebSocket으로 붙는다.
// 127.0.0.1에서만 열고, 실행할 때마다 새로 만드는 토큰이 있어야 쓸 수 있다.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

type Server struct {
	saveWake      chan struct{} // 세션 기록을 바로 저장해 달라는 신호(store.go saveSoon)
	generationMu  sync.RWMutex
	saveMu        sync.Mutex     // sessions.json 쓰기(saveLoop·승격 즉시 저장). 잠금 순서: generationMu → saveMu
	deferredMoves []deferredMove // 승격 즉시 저장이 실패해 미룬 대기 메시지 이동(generations.go, generationMu로 지킴)
	debates       debateStore
	recoveryMu    sync.Mutex // 복구 실행·예약 전송과 중단 기록을 직렬화한다

	root      string
	token     string
	projects  *Registry
	push      *Push
	addr      string
	origins   map[string]bool
	pubBase   string // QR 짝 주소 기본값: 출처 목록(-origin, RAILPUNCH_ORIGIN)의 첫 https 주소, 없으면 appOrigin
	edition   string // dev | release
	web       bool   // 화면을 직접 내주는지(-web)
	state     string // ~/.hatch
	mux       *http.ServeMux
	rtc       *RTC        // 휴대폰 WebRTC 연결(rtc.go)
	macs      *macHub     // 여러 Mac: 이 Mac이 다루는 일꾼 Mac(peers_mac.go, peerclient.go)
	lic       *licenser   // 배포판 라이선스·체험(license.go)
	renewing  atomic.Bool // 갱신 뒤 짧은 간격 다시 받기가 도는 중(license.go renewWatch)
	audit     *audit
	shelf     *shelf    // 보관함·휴지통(lifecycle.go)
	tags      *tagStore // 세션 태그 목록(tags.go)
	health    *health   // 5.6 서버 건강(health.go)
	tools     toolCache // 설치 도우미: claude·codex·git 찾음/없음 캐시(setup_install.go)
	wiki      *Wiki     // 프로젝트 위키(wiki.go)
	wsync     *wikiSync // 여러 Mac 위키 맞추기(wikisync.go, multiMac에서만)
	gits      *gitStore // git 연동(gitsync.go): 세션 기록, 주인 쪽 일꾼 g.done. 경로·받기·올리기는 multiMac에서만
	pins      *wikiPins // 위키 고정(wiki_pins.go)
	msgs      *msgStore // 세션 메시지함(messages.go)
	pii       *PII      // 위키·경로 민감도 등급 표시(pii.go)
	plans     *Plans    // Arena 2단계 계획 비교(arena_plan.go)
	fileKeys  fileKeyStore
	remotes   *Remotes    // 1.3.0 원격지 목록(remotes.go)
	uploads   *uploads    // 새 요청에 붙인 이미지(uploads.go)
	localOnly atomic.Bool // 킬 스위치: 켜면 원격(휴대폰·Cloudflare) 요청을 모두 거절

	ideSave   sync.Mutex
	authFails authFailureCount
	mu        sync.Mutex
	sessions  map[string]*Session
	reserved  map[string]bool // 번호를 골라 두었지만 아직 sessions에 들어가지 않은 티켓 번호

	home   string       // 사용자 홈(비서 작업 폴더 ~/Railpunch/assistant, easy.go)
	easy   *easyStore   // 이지 모드 비서·대화·카드(easy.go)
	webs   *webSessions // 브라우저 세션·WebSocket 일회 표(websession.go)
	week   *weekUsage   // 이번 주 토큰: 원문 경로 목록과 파일 캐시(weekusage.go)
	easyOn bool         // 이지 모드 스위치(easyEnabled를 newServer가 옮겨 둠, easy.go). 시험은 서버마다 바꾼다
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "host-update" && releaseOnlyBuild() {
		exe, err := os.Executable()
		if err != nil {
			os.Exit(1)
		}
		if u := newHostUpdater(exe); u != nil {
			l, err := net.Listen("tcp", hostReleaseAddr)
			if err != nil {
				return
			}
			defer l.Close()
			if err = u.apply(); err != nil {
				log.Print("호스트 업데이트를 적용하지 못했습니다")
			}
		}
		return
	}
	if len(os.Args) >= 3 && os.Args[1] == "codex-hook" {
		var input io.Reader = os.Stdin
		if os.Args[2] == "notify" && len(os.Args) == 4 {
			input = strings.NewReader(os.Args[3])
		}
		if err := nativeHook(os.Args[2], input, os.Stdout); err != nil && os.Args[2] == "decide=1" && os.Getenv("HATCH_GATE") == "1" {
			fmt.Fprintln(os.Stderr, "Railpunch 관문 서버에 닿지 않아 막았습니다")
			os.Exit(2)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "hold-ssh" {
		runSSHHolder(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "hold" { // 세션 보관 프로세스(hold_unix.go)
		runHolder(os.Args[2:])
		return
	}
	home, _ := os.UserHomeDir()
	// 인자 > RAILPUNCH_* > HATCH_* > 기본값(config.go)
	defAddr := envOr("ADDR", "127.0.0.1:4317")
	addr := flag.String("addr", defAddr, "듣는 주소 (127.0.0.1 권장)")
	root := flag.String("root", defaultRoot(home), "새 프로젝트 폴더를 만드는 곳")
	defOrigin := envOr("ORIGIN", "http://localhost:5179,http://127.0.0.1:5179,"+appOrigin+",https://railpun.ch")
	origin := flag.String("origin", defOrigin, "허용할 웹 화면 주소(쉼표로 구분)")
	stateFlag := flag.String("state", envOr("STATE", ""), "토큰·프로젝트·세션 목록을 두는 폴더(비우면 ~/.hatch). 시험할 때 실제 상태와 섞지 않으려고 쓴다")
	webFlag := flag.String("web", envOr("WEB", ""), "웹 빌드(dist) 폴더. 주면 같은 포트에서 화면을 내준다(배포판). 비우면 개발판(Vite 5179)")
	edition := flag.String("edition", defaultEdition(), "dev | release(배포판: 체험 막기 자리)")
	logFlag := flag.String("log", envOr("LOG", ""), "로그 파일. 비면 dev는 표준 출력, release는 <state>/logs/server.log")
	preview := flag.Bool("host-preview", false, "Windows·Linux 내부 시험용 브라우저 인증")
	approve := flag.Bool("approve-browser", false, "해당 브라우저의 지문을 표준 입력에서 받아 2분 동안 한 번 허용")
	hostRelease := flag.Bool("host-release", false, "Windows·Linux 정식판 로컬 웹 호스트(-edition release, 127.0.0.1:14317, 브라우저 지문 승인)")
	flag.Parse()
	if *edition != "dev" && *edition != "release" {
		log.Fatal("-edition은 dev나 release입니다")
	}
	exe, _ := os.Executable()
	{ // 정식판 인자 검사(host_release.go). -host-release가 아니면 주소·출처는 그대로
		a, o, err := checkHostMode(hostOpts{GOOS: runtime.GOOS, ReleaseBuild: releaseOnlyBuild(), BuildDate: buildDate, Edition: *edition, Preview: *preview, Release: *hostRelease, Approve: *approve,
			Addr: *addr, Origin: *origin, DefAddr: defAddr, DefOrigin: defOrigin, Web: resolveWeb(*webFlag, home, exe), Exe: exe})
		if err != nil {
			log.Fatal(err)
		}
		*addr, *origin = a, o
	}

	if !strings.HasPrefix(*addr, "127.0.0.1:") && !strings.HasPrefix(*addr, "localhost:") {
		log.Fatal("0단계 서버는 127.0.0.1에서만 엽니다. 휴대폰은 WebRTC 직접 연결로 붙습니다.")
	}

	dir, defDir := stateDir(home), defaultProjectDir(home)
	if *stateFlag != "" {
		sd := expandHome(*stateFlag, home)
		dir, defDir = sd, customDefaultDir(sd, (*preview && *edition == "dev") || *hostRelease)
		setStateRoot(sd)
	}
	if *approve {
		fmt.Println(tr(hostApprovalLang(), "직접 연 Railpunch 브라우저의 지문만 붙여 넣으세요. 다른 사람이 보낸 값은 승인하지 마세요."))
		if err := approveHost(dir, releaseOnlyBuild(), os.Stdin); err != nil {
			log.Fatal(err)
		}
		fmt.Println(tr(hostApprovalLang(), "2분 안에 브라우저에서 연결을 누르세요."))
		return
	}
	// 복원 전에 포트를 선점한다. 중복 실행이 기존 서버에서 세션을 빼앗지 않게 한다.
	if *hostRelease {
		if err := guardHostState(dir); err != nil {
			log.Fatal(err)
		}
	}
	var listener net.Listener
	if *preview || *hostRelease {
		var err error
		listener, err = net.Listen("tcp", *addr)
		if err != nil {
			log.Fatal(err)
		}
	}
	openLog(logPath(expandHome(*logFlag, home), *edition, dir))
	web := resolveWeb(*webFlag, home, exe)
	s, err := newServer(serverCfg{Addr: *addr, Root: *root, Origins: *origin, Home: home, State: dir, DefDir: defDir, Web: web, Edition: *edition})
	if err != nil {
		log.Fatal(err)
	}
	if *preview && *edition == "dev" && web != "" {
		s.mux.HandleFunc("POST /api/preview-login", s.previewLogin(dir))
	}
	if *hostRelease {
		if err := requireReleaseReady(s); err != nil {
			log.Fatal(err)
		}
		restrictHostOrigins(s)
		s.mux.HandleFunc("POST /api/host-login", s.hostLogin(dir))
	}
	checkLicense(s)
	fmt.Printf("Railpunch 서버 0단계(%s): http://%s\n", *edition, *addr)
	// 주 토큰은 로그에 찍지 않는다(server.log를 세션이 읽으면 토큰이 샌다). 웹은 메뉴바 앱이 토큰을 붙여 연다.
	page := "http://localhost:5179/"
	if *webFlag != "" {
		page = "http://" + *addr + "/"
	}
	fmt.Printf("웹 화면: %s (접속 토큰은 %s)\n", page, filepath.Join(dir, "token"))
	s.start()
	if *hostRelease {
		if u := newHostUpdater(exe); u != nil {
			go u.watch(s)
		}
	}
	if listener != nil {
		log.Fatal(http.Serve(listener, i18nErrors(s.mux)))
	}
	log.Fatal(http.ListenAndServe(*addr, i18nErrors(s.mux)))
}

// serverCfg: 서버를 만드는 데 필요한 값. 시험은 빈 임시 폴더를 넣어 실제 시작과 같은 순서를 탄다(12/5 S19).
type serverCfg struct {
	Addr, Root, Origins string
	Home                string // 위키(~/Railpunch/위키)·첨부를 두는 홈
	State, DefDir       string // ~/.hatch, 기본 프로젝트 폴더
	Web                 string // 웹 빌드 폴더(배포판, webserve.go). 비면 화면을 내주지 않는다
	Edition             string // dev | release(/api/setup에 보임)
}

// newServer: 상태를 읽고 세션을 이어받고 경로를 등록한다(고리는 돌리지 않는다, start가 돌린다).
// 실제 시작(main)과 시험(startup_test.go)이 같은 이 함수를 탄다. 읽는 순서를 바꿀 때는 시험이 잡는다
// (12/5 restorePending이 메시지함을 읽기 전에 불려 켤 때 패닉).
func newServer(c serverCfg) (*Server, error) {
	s := &Server{addr: c.Addr, root: c.Root, token: newToken(), origins: map[string]bool{}, sessions: map[string]*Session{}, edition: c.Edition, web: c.Web != "", saveWake: make(chan struct{}, 1)}
	if s.edition == "" {
		s.edition = "dev"
	}
	if arenaPreview && s.edition == "dev" {
		s.debates.notBefore = debateOpening
		s.debates.claude, s.debates.codex = runDebateCLI, runDebateCLI
	}
	for _, o := range strings.Split(c.Origins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			s.origins[o] = true
			if s.pubBase == "" && strings.HasPrefix(o, "https://") {
				s.pubBase = strings.TrimRight(o, "/")
			}
		}
	}

	dir, defDir, home := c.State, c.DefDir, c.Home
	_ = os.MkdirAll(dir, 0o700)
	// 다시 켜도 같은 토큰을 쓴다(브라우저·휴대폰에 저장한 토큰이 계속 맞게).
	tokPath := filepath.Join(dir, "token")
	if b, err := os.ReadFile(tokPath); err == nil && tokenRe.Match(bytes.TrimSpace(b)) {
		s.token = string(bytes.TrimSpace(b))
	} else {
		_ = os.WriteFile(tokPath, []byte(s.token), 0o600)
	}
	reg, err := loadRegistry(dir, home, c.Root, defDir)
	if err != nil {
		return nil, err
	}
	s.projects = reg
	s.state = dir
	s.home = home
	s.webs = loadWebSessions(dir)   // 브라우저 세션(websession.go)
	bgUsage.Store(loadBgUsage(dir)) // 뒤 호출 사용량(bgusage.go)
	// 이번 주 토큰(weekusage.go)
	s.week = newWeekUsage(dir, time.Now())
	s.restoreSessions()
	s.easy = loadEasy(dir) // 이지 모드(easy.go). 세션을 이어받은 뒤에
	s.easyOn = easyEnabled
	s.push = loadPush(dir)
	s.push.relay = func() func(map[string]any) ([]byte, error) { // 앱 알림 중계(apns_relay.go): Mac마다 안내 서버 연결이 있을 때만
		if s.rtc == nil {
			return nil
		}
		if f := s.rtc.edgeCall.Load(); f != nil {
			return *f
		}
		return nil
	}
	s.audit = newAudit(dir)
	s.shelf = loadShelf(dir)
	s.shelf.mu.Lock()
	shelved := append([]ShelfItem(nil), s.shelf.items...)
	s.shelf.mu.Unlock()
	s.week.backfill(shelved, time.Now()) // 이번 주 토큰: 목록을 처음 만들 때 최근 7일 보관 원문(weekusage.go)
	s.gits = loadGitStore(dir)
	s.tags = loadTags(dir)
	s.wiki = newWikiAt(wikiHome(c.Edition, home))
	s.pins = loadWikiPins(dir)
	s.msgs = loadMsgStore(dir)
	s.restorePending() // 대기 메시지를 Pending으로 되살린다(messages.go). 세션을 이어받고 메시지함을 읽은 뒤에(12/5 켤 때 순서 잘못으로 시작 패닉)
	s.uploads = newUploads(home)
	archiveTeamFiles(dir) // 개인용 Only: 팀 때 쓰던 파일은 보관 폴더로(personal.go)
	s.pii = loadPII(dir)
	loadTermPref(dir)
	s.plans = loadPlans(dir)
	s.remotes = loadRemotes(dir)
	s.loadRemote()

	mux := http.NewServeMux()
	s.mux = mux
	if c.Web != "" { // 배포판: 같은 출처에서 화면을 내준다(webserve.go). 같은 출처 요청의 Origin도 받는다
		mux.Handle("/", newWebFiles(c.Web))
		if _, port, ok := strings.Cut(c.Addr, ":"); ok {
			s.origins["http://127.0.0.1:"+port], s.origins["http://localhost:"+port] = true, true
		}
		log.Printf("웹 화면을 직접 내줌: %s", c.Web)
	}
	if rc, err := loadRTC(s); err != nil {
		log.Printf("WebRTC를 준비하지 못했습니다: %v", err)
	} else {
		s.rtc = rc
		s.lic = newDirectLicenser(s.edition, dir, macID(rc.pubB64))
		mux.HandleFunc("GET /api/rtc/pairing", s.auth(rc.pairing))
		mux.HandleFunc("DELETE /api/rtc/devices/{id}", s.auth(rc.forget))
		mux.HandleFunc("POST /api/rtc/leave", s.auth(rc.leave)) // 짝 맺은 기기가 스스로 짝 끊기(12/12 i7)
		mux.HandleFunc("GET /api/rtc/devices", s.auth(rc.listDevices))
		mux.HandleFunc("POST /api/rtc/devices/{id}/approve", s.auth(rc.approve))
		mux.HandleFunc("POST /api/rtc/devices/{id}/label", s.auth(rc.setLabel)) // 1.3.0 짝 기기 이름(devlabel.go)
		mux.HandleFunc("POST /api/rtc/pair", rc.pair)                           // 짝 번호로 확인
		mux.HandleFunc("POST /api/rtc/offer", rc.offer)                         // 기기 서명으로 확인
		mux.HandleFunc("POST /api/rtc/ice", rc.iceHandler)
		mux.HandleFunc("POST /api/rtc/activity", rc.activityHandler) // 기기 서명으로 확인(Live Activity 토큰, railpun.ch 중계)
		// 여러 Mac 1.2.0(설계 문서): 일꾼 쪽 빠지기, 주인 쪽 일꾼 목록·프록시·다리
		// 감춤 스위치(features.multiMac): 꺼진 판은 주인·일꾼 입구를 모두 등록하지 않는다(404)
		if s.multiMac() {
			mux.HandleFunc("POST /api/peer/leave", s.auth(rc.peerLeave))
			mux.HandleFunc("POST /api/peer/via", s.auth(rc.setPeerVia))                           // ⑦ 일꾼 「주인을 거친 휴대폰 허용」(peer_phone.go)
			mux.HandleFunc("POST /api/rtc/devices/{id}/via", s.auth(rc.setViaMacs))               // ⑦ 휴대폰 「다른 Mac 세션도 보기」(peer_phone.go)
			mux.HandleFunc("POST /api/peer/sessions/{id}/message", s.auth(rc.peerSessionMessage)) // ⑧ 주인 세션 글 → 확인 대기(peer_send.go)
			s.macs = loadMacHub(s)
			s.registerMacs(mux)
			// 1.2.0 위키 맞추기(wikisync.go): 주인 쪽 일꾼마다 켬·프로젝트, 일꾼 쪽 상태
			s.startWikiSync()
			mux.HandleFunc("GET /api/macs/{id}/wiki", s.auth(s.macWiki))
			mux.HandleFunc("PUT /api/macs/{id}/wiki", s.auth(s.macWiki))
			mux.HandleFunc("GET /api/peer/wiki", s.auth(s.peerWiki))
			mux.HandleFunc("POST /api/macs/{id}/wiki/key/{op}", s.auth(s.macWikiKey)) // offer | confirm | cancel
			mux.HandleFunc("POST /api/peer/wiki/key/{op}", s.auth(s.peerWikiKey))     // accept | decline
			// 1.2.0 git 연동(gitsync.go): 프로젝트 스위치, 세션 기록·[브랜치 올리기], 일꾼 결과, 이 Mac 짧은 이름
			mux.HandleFunc("GET /api/projects/{id}/git", s.auth(s.projectGit))
			mux.HandleFunc("POST /api/projects/{id}/git", s.auth(s.projectGit))
			mux.HandleFunc("GET /api/sessions/{id}/git", s.auth(s.sessionGit))
			mux.HandleFunc("POST /api/sessions/{id}/git/push", s.auth(s.sessionGitPush))
			mux.HandleFunc("GET /api/macs/{id}/git", s.auth(s.macGit))
			mux.HandleFunc("GET /api/git/settings", s.auth(s.gitSettings))
			mux.HandleFunc("PUT /api/git/settings", s.auth(s.gitSettings))
		}
	}
	mux.HandleFunc("POST /api/remote", s.auth(s.setRemote))  // 킬 스위치(이 Mac만)
	mux.HandleFunc("POST /api/plans", s.auth(s.plansCreate)) // Arena 2단계: 실행 전 계획 비교(arena_plan.go)
	mux.HandleFunc("GET /api/plans/{id}", s.auth(s.plansGet))
	mux.HandleFunc("POST /api/plans/{id}/pick", s.auth(s.plansPick))
	mux.HandleFunc("GET /api/term", s.auth(s.termPref))
	mux.HandleFunc("PUT /api/term", s.auth(s.termPref))
	mux.HandleFunc("GET /api/me", s.auth(s.me))       // 주인 이름(personal.go)
	mux.HandleFunc("GET /api/pii", s.auth(s.piiList)) // 민감도 등급 표시(pii.go)
	mux.HandleFunc("POST /api/pii/marks", s.auth(s.piiMark))
	mux.HandleFunc("POST /api/pii/marks/{id}/confirm", s.auth(s.piiMark))
	mux.HandleFunc("DELETE /api/pii/marks/{id}", s.auth(s.piiMark))
	mux.HandleFunc("POST /api/login", s.login)                // Mac 화면: 주소의 토큰을 HttpOnly 쿠키로 바꾼다
	mux.HandleFunc("POST /api/logout", s.logout)              // 브라우저 세션 지우기
	mux.HandleFunc("POST /api/ws-ticket", s.auth(s.wsTicket)) // WebSocket 일회 표(websession.go)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "stage": 0})
	})
	mux.HandleFunc("GET /api/projects", s.auth(s.listProjects))
	mux.HandleFunc("POST /api/projects", s.auth(s.createProject))
	mux.HandleFunc("POST /api/projects/{id}/autosend", s.auth(s.setAutoSend))
	mux.HandleFunc("POST /api/projects/{id}/boundary", s.auth(s.setBoundary))
	mux.HandleFunc("POST /api/projects/{id}/tier", s.auth(s.setProjectTier)) // 프로젝트 기본 tier(model.go, M1)
	mux.HandleFunc("PATCH /api/projects/{id}", s.auth(s.editProject))

	mux.HandleFunc("DELETE /api/projects/{id}", s.auth(s.deleteProject)) // 프로젝트 지우기: 이 Mac 화면만, deletedAt만 남김(projects.go)

	mux.HandleFunc("GET /api/projects/{id}/dirs", s.auth(s.listProjectDirs))     // 폴더 권한 기억 목록(permdirs.go, 12/12 ③)
	mux.HandleFunc("DELETE /api/projects/{id}/dirs", s.auth(s.deleteProjectDir)) // ?path=… 지우기(본인 확인 없음, 권한을 줄이는 쪽)

	mux.HandleFunc("GET /api/projects/{id}/fs/tree", s.auth(s.fsTree)) // 간이 IDE(ide.go)
	mux.HandleFunc("GET /api/projects/{id}/fs/file", s.auth(s.fsFile))
	mux.HandleFunc("PUT /api/projects/{id}/fs/file", s.auth(s.fsFile))
	mux.HandleFunc("GET /api/projects/{id}/fs/diff", s.auth(s.fsDiff))
	mux.HandleFunc("GET /api/folders", s.auth(s.listFolders))
	mux.HandleFunc("POST /api/sessions/{id}/meta", s.auth(s.setMeta))
	mux.HandleFunc("POST /api/sessions/{id}/title", s.auth(s.setTitle))
	mux.HandleFunc("POST /api/sessions/{id}/answer", s.auth(s.answer))
	mux.HandleFunc("GET /api/push/key", s.auth(s.pushKey))
	mux.HandleFunc("POST /api/push/subscribe", s.auth(s.pushSubscribe))
	mux.HandleFunc("POST /api/push/unsubscribe", s.auth(s.pushUnsubscribe))
	mux.HandleFunc("POST /api/push/test", s.auth(s.pushTest))
	mux.HandleFunc("POST /api/push/apns", s.auth(s.pushAPNs))           // iPhone·iPad 앱 기기 토큰 올리기
	mux.HandleFunc("DELETE /api/push/apns", s.auth(s.pushAPNs))         // 지우기
	mux.HandleFunc("POST /api/push/fcm", s.auth(s.pushFCM))             // Android 앱 FCM 토큰(fcm.go, 짝 맺은 앱 기기 v1 채널만)
	mux.HandleFunc("DELETE /api/push/fcm", s.auth(s.pushFCM))           // 지우기
	mux.HandleFunc("POST /api/push/activity", s.auth(s.pushActivity))   // 앱 Live Activity 토큰(activity.go)
	mux.HandleFunc("DELETE /api/push/activity", s.auth(s.pushActivity)) // 지우기
	mux.HandleFunc("POST /api/push/presence", s.auth(s.pushPresence))   // 데스크톱을 쓰는 중이면 휴대폰 알림 쉬기
	mux.HandleFunc("GET /api/push/prefs", s.auth(s.pushPrefs))
	mux.HandleFunc("PUT /api/push/prefs", s.auth(s.pushPrefs))
	// 훅은 세션 안의 curl이 부른다. 브라우저에서 오는 요청(Origin 있음)은 받지 않는다.
	mux.HandleFunc("POST /api/hook/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" {
			http.Error(w, "허용하지 않은 출처입니다", http.StatusForbidden)
			return
		}
		s.hook(w, r)
	})
	mux.HandleFunc("POST /api/dispatch", s.auth(s.dispatch))
	// 모델·추론 강도 목록(models_catalog.go, 1.1.0 고급)
	mux.HandleFunc("GET /api/models", s.auth(s.modelsList))
	mux.HandleFunc("GET /api/dispatch/prefs", s.auth(s.dispatchPrefsHandler)) // 디스패처 담당·선호 에이전트·한도(dispatch_run.go)
	mux.HandleFunc("PATCH /api/dispatch/prefs", s.auth(s.dispatchPrefsHandler))
	mux.HandleFunc("DELETE /api/dispatch/limits", s.auth(s.dispatchLimitsClear)) // 「한도 풀림」
	mux.HandleFunc("GET /api/usage/background", s.auth(s.bgUsageGet))            // 뒤 호출 사용량(bgusage.go)
	mux.HandleFunc("GET /api/usage", s.auth(s.usageGet))                         // 에이전트 사용량 「쓴 %」(usage.go, 12/12 U1)
	mux.HandleFunc("GET /api/usage/tokens", s.auth(s.usageReport))
	mux.HandleFunc("GET /api/usage/week", s.auth(s.weekUsageGet)) // 이번 주 토큰 한 줄(weekusage.go)
	mux.HandleFunc("GET /api/sessions/{id}/context", s.auth(s.contextMeter))
	mux.HandleFunc("POST /api/sessions/{id}/context", s.auth(s.contextTransfer))
	mux.HandleFunc("GET /api/sessions/{id}/stopped/preview", s.auth(s.stoppedPreview))  // 복구·넘기기 전 미리 보기: 진행·남은 일·누가 고친 파일·충돌(recover.go)
	mux.HandleFunc("POST /api/sessions/{id}/stopped/{action}", s.auth(s.stoppedAction)) // 한도로 멈춘 일: resume | handoff | revert(stopped.go)
	mux.HandleFunc("POST /api/uploads", s.auth(s.uploadHandler))                        // 새 요청 이미지(uploads.go)
	mux.HandleFunc("/api/mcp/{id}", s.mcp)                                              // 세션 안의 Claude만 쓴다(훅 토큰)
	// 1.3.0 원격지 목록(remotes.go)과 ① SSH·③ 관문 경로(remotes_hooks.go). 모두 s.auth, 바꾸기는 각 핸들러가 Mac 화면만 받는다
	for _, rt := range s.remoteRoutes() {
		mux.HandleFunc(rt.Pattern, s.auth(rt.H))
	}
	mux.HandleFunc("GET /api/sessions", s.auth(s.listSessions))
	if s.debates.enabled() {
		s.registerEasyDebate(mux)
	}
	mux.HandleFunc("GET /api/easy/assistant", s.auth(s.easyGet))                  // 이지 모드 비서 대화(easy.go)
	mux.HandleFunc("POST /api/easy/message", s.auth(s.easyMessage))               // 비서에게 말하기
	mux.HandleFunc("POST /api/easy/new", s.auth(s.easyNew))                       // 새 대화(easy.go easyNew)
	mux.HandleFunc("POST /api/easy/review", s.auth(s.easyReviewAsk))              // 다른 에이전트에게 검토 맡기기(easy_more.go)
	mux.HandleFunc("GET /api/easy/chats", s.auth(s.easyChats))                    // 저장소 이전 대화(easy_store.go)
	mux.HandleFunc("GET /api/easy/chats/{id}", s.auth(s.easyChatGet))             // 대화 하나 읽기
	mux.HandleFunc("POST /api/easy/chats/{id}/resume", s.auth(s.easyChatResume))  // 이 대화 이어서 하기
	mux.HandleFunc("GET /api/easy/outputs", s.auth(s.easyOutputs))                // 저장소 결과물
	mux.HandleFunc("GET /api/easy/cards/{ticket}/workers", s.auth(s.easyWorkers)) // 일꾼 목록(easy_workers.go)
	mux.HandleFunc("GET /api/easy/today", s.auth(s.easyToday))                    // 확인할 것·일하는 중·끝난 일(?since=)
	mux.HandleFunc("GET /api/easy/prefs", s.auth(s.easyPrefs))                    // 비서 에이전트
	mux.HandleFunc("PATCH /api/easy/prefs", s.auth(s.easyPrefs))
	mux.HandleFunc("GET /api/easy/examples", s.auth(s.easyExamples))       // 빈 화면 예시(easy_preview.go)
	mux.HandleFunc("POST /api/dispatch/preview", s.auth(s.previewHandler)) // ⌥Space 미리보기, 이지·일반 모두(easy_preview.go)
	mux.HandleFunc("POST /api/sessions", s.auth(s.createSession))
	mux.HandleFunc("GET /api/license", s.auth(s.licenseGet))
	mux.HandleFunc("POST /api/license/{op}", s.auth(s.licensePost)) // activate | deactivate | renew(license.go)
	mux.HandleFunc("POST /api/sessions/{id}/input", s.auth(s.input))
	s.decideRoutes(mux)                                         // 중대 결정·휴대폰 입력 관문(decide.go·phonegate.go)
	mux.HandleFunc("GET /api/messages", s.auth(s.listMessages)) // 세션 메시지함(messages.go)
	mux.HandleFunc("GET /api/messages/peers", s.auth(s.messagePeers))
	mux.HandleFunc("POST /api/messages/peers/pin", s.auth(s.pinPeer)) // 상대 고정(S27)
	mux.HandleFunc("POST /api/messages/read", s.auth(s.readMessages))
	mux.HandleFunc("GET /api/messages/{id}", s.auth(s.getMessage))
	mux.HandleFunc("POST /api/messages/{id}/{act}", s.auth(s.actMessage)) // send | drop
	mux.HandleFunc("POST /api/sessions/{id}/deliver", s.auth(s.deliver))  // 다른 세션이 걸어 둔 메시지를 사람이 보내기/버리기
	mux.HandleFunc("DELETE /api/sessions/{id}", s.auth(s.deleteSession))
	mux.HandleFunc("POST /api/sessions/{id}/review", s.auth(s.review))                // Arena: 교차 검토(arena.go)
	mux.HandleFunc("POST /api/sessions/{id}/recover", s.auth(s.recoverSession))       // 보관 프로세스를 잃은 세션 이어 열기(recover_session.go)
	mux.HandleFunc("POST /api/sessions/{id}/end", s.auth(s.endSession))               // 끝내기(END)
	mux.HandleFunc("POST /api/sessions/{id}/archive", s.auth(s.archiveSession))       // 보관(요약·대화)
	mux.HandleFunc("POST /api/sessions/{id}/relaunch", s.auth(s.relaunchSession))     // 쉬는·끝난 세션을 새 번호로 이어 열기(chrome.go)
	mux.HandleFunc("GET /api/sessions/{id}/outputs/file", s.auth(s.outputFile))       // 휴대폰 미리 보기(outputs_file.go)
	mux.HandleFunc("POST /api/sessions/{id}/outputs/open", s.auth(s.openOutput))      // 산출물 파일 열기·Finder에서 보기(이 Mac만, outputs_api.go)
	mux.HandleFunc("POST /api/sessions/{id}/outputs/check", s.auth(s.checkOutputs))   // 산출물 파일이 아직 있는지
	mux.HandleFunc("POST /api/sessions/{id}/outputs/remove", s.auth(s.removeOutputs)) // 목록에서 빼기
	mux.HandleFunc("POST /api/sessions/{id}/trash", s.auth(s.trashSession))           // 지우기(휴지통 7일)
	mux.HandleFunc("GET /api/shelf", s.auth(s.listShelf))
	mux.HandleFunc("GET /api/system", s.auth(s.systemStatus))      // 서버 건강(health.go)
	mux.HandleFunc("GET /api/system/prefs", s.auth(s.systemPrefs)) // Mac 상태 기준 설정(health_prefs.go)
	mux.HandleFunc("GET /api/setup", s.auth(s.setupInfo))          // 첫 실행 안내: 판·CLI 찾음/없음(envfile.go)

	mux.HandleFunc("POST /api/setup/install", s.auth(s.setupInstall)) // 설치 도우미: 이 Mac 화면만, 고정 명령 zsh 셸(setup_install.go)
	mux.HandleFunc("PATCH /api/system/prefs", s.auth(s.systemPrefs))
	mux.HandleFunc("GET /api/shelf/{id}/doc", s.auth(s.shelfDoc))
	mux.HandleFunc("POST /api/shelf/{id}/{act}", s.auth(s.shelfAction)) // trash | restore | reopen
	mux.HandleFunc("PUT /api/shelf/{id}/tags", s.auth(s.setShelfTags))  // 세션 태그(tags.go, S46)
	mux.HandleFunc("PUT /api/sessions/{id}/tags", s.auth(s.setSessionTags))
	mux.HandleFunc("PATCH /api/sessions/{id}/mark", s.auth(s.setSessionMark)) // 티켓 강조(marks.go, 1.2.0)
	mux.HandleFunc("POST /api/sessions/{id}/ask/answer", s.auth(s.askAnswer)) // 세션 질문에 답하기(ask.go, 1.2.0)
	mux.HandleFunc("PATCH /api/shelf/{id}/mark", s.auth(s.setShelfMark))
	mux.HandleFunc("PATCH /api/projects/{id}/tint", s.auth(s.setProjectTint)) // 프로젝트 색(marks.go, 1.2.0)
	mux.HandleFunc("GET /api/tags", s.auth(s.listTags))
	mux.HandleFunc("PUT /api/tags/order", s.auth(s.orderTags))
	mux.HandleFunc("PATCH /api/tags/{name}", s.auth(s.renameTag))
	mux.HandleFunc("DELETE /api/tags/{name}", s.auth(s.deleteTag))
	mux.HandleFunc("GET /api/wiki", s.auth(s.wikiList))
	mux.HandleFunc("POST /api/wiki-objects", s.auth(s.wikiReindex))
	mux.HandleFunc("/api/wiki/{project}/{title}", s.auth(s.wikiNote))
	mux.HandleFunc("GET /api/wiki/{project}/{title}/comments", s.auth(s.wikiComments))
	mux.HandleFunc("POST /api/wiki/{project}/{title}/pin", s.auth(s.wikiPin)) // 고정·해제(wiki_pins.go)
	mux.HandleFunc("POST /api/wiki/{project}/{title}/comments", s.auth(s.wikiComments))
	mux.HandleFunc("DELETE /api/wiki/{project}/{title}/comments/{cid}", s.auth(s.wikiComments))
	mux.HandleFunc("GET /api/sessions/{id}/ws", s.auth(s.ws))

	s.health = newHealth(s)
	s.restoreQueuedIDs() // 보관함과 살아 있는 세션을 모두 확인한 뒤, 새 발권 전에 예약한다
	s.easyStartPump()
	return s, nil
}

// start: 뒤에서 도는 고리들. newServer 다음에 한 번 부른다.
func (s *Server) start() {
	go s.saveLoop()
	go s.monitorUsage()
	// 이번 주 토큰 목록 저장(weekusage.go)
	go s.week.runSaver()
	go s.peerLoop() // Claude Code 자체 세션 간 메시지도 대시보드 선으로(peers.go)
	if s.macs != nil {
		s.macs.start() // 여러 Mac: 확인된 일꾼에 붙기(peerclient.go)
	}
	s.startObjects()          // 위키 주요 단어 → 오브젝트 페이지(wiki_objects.go)
	prunePromptFiles(s.state) // 남은 codex exec 지시문 파일(initprompt.go)
	go s.replyWatch()         // 맡긴 일이 답 없이 끝나면 맡긴 세션에 알림(reply_end.go)
	go s.backfillTitles()     // 이미 모은 아티팩트에 대화 원문의 제목을 한 번 채운다(artifact_titles.go)
	go s.resumeArchives()     // 서버가 꺼져 멈춘 보관 요약을 이어 만든다(lifecycle.go). 위키를 쓰므로 그 뒤에
	s.shimLiveShells()
	go s.sealExisting() // 4.6: 예전에 표시한 노트도 봉인(sensitivity.go)
	go s.purgeLoop()
	go s.awakeLoop()    // 일하는 세션이 있으면 Mac이 잠들지 않게(awake.go)
	go s.edgeLoop()     // 휴대폰이 Tunnel 없이 Mac을 찾는 길(edge.go)
	go s.modelsLoop()   // 모델 목록 railpun.ch/models.json 하루 한 번(배포판만, models_catalog.go)
	go s.activityLoop() // 앱 Live Activity '답할 것'(activity.go)
	go s.pendingLoop()  // 치는 중이라 대기로 남은 자동 전달 메시지(typing.go)
	go s.health.loop()  // 5.6 서버 건강 측정·알림(health.go)
	go s.licenseLoop()  // 배포판: 7일마다 라이선스 다시 받기(license.go)
	go s.stoppedLoop()  // 한도로 멈춘 일: 풀리면 이어서 하기·오래된 시작점 지우기(stopped.go)
	go s.waitOnStop()   // 꺼질 때 진행 중인 보관 요약을 잠깐 기다린다(lifecycle.go waitBuilds)
}

func newToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// auth는 토큰과 출처를 확인한다. 다른 사이트가 몰래 WebSocket을 여는 것도 막는다.
var tokenRe = regexp.MustCompile(`^[0-9a-f]{48}$`)

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(rtcAuthKey{}) != nil { // 짝 맺은 기기의 WebRTC 채널 안에서 온 요청(서버 안에서만 붙는 표시)
			if s.localOnly.Load() {
				http.Error(w, "원격 접속을 끈 상태입니다(Mac 메뉴바에서 다시 켜세요)", http.StatusForbidden)
				return
			}
			next(w, r)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !s.origins[o] {
			s.authFails.record()
			http.Error(w, "허용하지 않은 출처입니다", http.StatusForbidden)
			return
		}
		dropOldCookie(w, r) // 옛 rp_token 쿠키는 받지 않는다(쿠키는 포트를 가리지 않음, websession.go)
		h := r.Header.Get("Authorization")
		actor := ""
		switch {
		case strings.HasPrefix(h, "Bearer ") && subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(h, "Bearer ")), []byte(s.token)) == 1:
			actor = "mac" // CLI·메뉴바 API
		case strings.HasPrefix(h, "Session ") && s.webs != nil && s.webs.check(strings.TrimPrefix(h, "Session "), time.Now()):
			actor = "mac" // Mac 화면(브라우저 세션)
		case h == "" && wsTicketPath(r) && s.webs != nil && s.webs.useTicket(r.URL.Query().Get("ticket"), time.Now()):
			actor = "mac" // WebSocket 일회 표
		}
		if actor == "" {
			s.authFails.record()
			http.Error(w, "토큰이 맞지 않습니다", http.StatusUnauthorized)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		next(w, r)
	}
}

const cookieName = "rp_token"

// setRemote: 킬 스위치. 끄면 휴대폰 직접 연결을 모두 끊고, 짝 맺기·연결·Cloudflare 로그인 요청을 거절한다.
// 서버를 다시 켜도 유지된다(~/.hatch/remote.json). 이 Mac(토큰)에서만 바꿀 수 있다.
func (s *Server) setRemote(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac에서만 할 수 있습니다", 403)
		return
	}
	var in struct{ On bool }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	s.localOnly.Store(!in.On)
	b, _ := json.Marshal(map[string]bool{"on": in.On})
	_ = os.WriteFile(filepath.Join(s.state, "remote.json"), b, 0o600)
	if !in.On && s.rtc != nil {
		s.rtc.closeAll()
	}
	if s.macs != nil { // 일꾼으로 나가는 연결도 원격으로 본다
		if in.On {
			s.macs.kickAll()
		} else {
			s.macs.closeAll()
		}
	}
	s.audit.log("mac", map[bool]string{true: "remote-on", false: "remote-off"}[in.On], "", "")
	log.Printf("원격 접속 %s", map[bool]string{true: "켬", false: "끔(킬 스위치)"}[in.On])
	writeJSON(w, map[string]bool{"ok": true, "on": in.On})
}

func (s *Server) loadRemote() {
	var st struct{ On bool }
	if b, err := os.ReadFile(filepath.Join(s.state, "remote.json")); err == nil && json.Unmarshal(b, &st) == nil && !st.On {
		s.localOnly.Store(true)
		log.Printf("원격 접속이 꺼진 상태로 시작합니다(킬 스위치)")
	}
}

// login: 서버를 켤 때 나온 주소(?token=…)로 연 Mac 화면이 토큰을 한 번 보내면, 자바스크립트가 읽을 수 없는
// 쿠키(HttpOnly, SameSite=Strict)로 바꿔 준다. 화면은 토큰을 주소·localStorage에 남기지 않는다.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" && !s.origins[o] {
		s.authFails.record()
		http.Error(w, "허용하지 않은 출처입니다", http.StatusForbidden)
		return
	}
	var in struct{ Token string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || subtle.ConstantTimeCompare([]byte(in.Token), []byte(s.token)) != 1 {
		s.authFails.record()
		time.Sleep(300 * time.Millisecond)
		http.Error(w, "토큰이 맞지 않습니다", http.StatusUnauthorized)
		return
	}
	dropOldCookie(w, r)
	if s.webs == nil {
		http.Error(w, "준비되지 않았습니다", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "session": s.webs.issue(time.Now())}) // 주 토큰이 아닌 브라우저 세션(websession.go)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	dropOldCookie(w, r)
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Session ") && s.webs != nil {
		s.webs.drop(strings.TrimPrefix(h, "Session "))
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	out := make([]Session, 0, len(s.sessions))
	withEasy := r.URL.Query().Get("assistant") == "1" // 이지 비서 세션은 보통 목록·숫자에서 뺀다(자세히 보기만 ?assistant=1)
	for _, x := range s.sessions {
		if !withEasy && x.kind() == easyKind {
			continue
		}
		out = append(out, x.snapshot())
	}
	s.mu.Unlock()
	lang := langOf(r)
	unread, waiting, pending := s.msgs.counts()
	for i := range out {
		trSnap(lang, &out[i])
		// 메시지함은 티켓으로 적는다: 세대를 넘긴 세션은 티켓 열쇠도 더하되, 원본 고유값이 같은 메시지만(R-13 4차 ⑦·5차 ④)
		k := msgKey{id: out[i].ID, own: out[i].CreatedAt.UTC().Format(time.RFC3339Nano)}
		k.ticket, _ = ticketOf(&out[i])
		k.origin = firstNonEmpty(out[i].TaskLife.Origin, k.own)
		out[i].MsgUnread, out[i].MsgWaiting, out[i].MsgPending = k.countFor(unread), k.countFor(waiting), k.countFor(pending)
		for _, p := range out[i].Pending {
			if p.Quiet {
				out[i].MsgQuiet++
			}
		}
		if e := out[i].DecideEnd; e != nil { // 허용·거부를 다른 쪽이 했으면 elsewhere(묻는 기기 기준)
			c := *e
			c.Why = decideWhyFor(c.Why, c.via, actorOf(r))
			out[i].DecideEnd = &c
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	// ?v=: 여러 Mac 주인이 묻는 모양(설계 10절). 판이 같으면 목록 없이 {same:true}만(중계 한도)
	// ?lite=1: 휴대폰용 가벼운 모양(sessions_lite.go). 늘 {v,sessions}, v는 lite 바이트로
	q := r.URL.Query()
	lite := q.Get("lite") == "1"
	b, err := encodeSessions(out, lite)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if lite || q.Has("v") {
		v := sessionsVersion(b)
		if q.Get("v") == v {
			writeJSON(w, map[string]any{"same": true, "v": v})
			return
		}
		logSessionList(r, out, len(b), lite)
		writeJSON(w, map[string]any{"v": v, "sessions": json.RawMessage(b)})
		return
	}
	logSessionList(r, out, len(b), false)
	writeJSON(w, json.RawMessage(b))
}

type createReq struct {
	CompactLimit int             `json:"compactLimit"`
	ID           string          `json:"id"`
	Project      string          `json:"project"`
	Agent        string          `json:"agent"` // claude | codex | shell
	Prompt       string          `json:"prompt"`
	Permission   string          `json:"permission"` // ask | auto-edit | agent-default(validPermission). 비면 agent-default와 같다
	Meta         json.RawMessage `json:"meta"`
	Tier         string          `json:"tier"`   // fast | normal | thorough(model.go, M1). 비면 인자 없음
	TierBy       string          `json:"tierBy"` // user | project | auto(화면이 정한 쪽, 세션 상태 model.tierBy로 그대로)
	Model        string          `json:"model"`  // 고급: 모델 별칭(tier 매핑보다 이김)
	Effort       string          `json:"effort"` // 고급: 추론 강도

	GitSkip bool `json:"gitSkip"` // git 받기 멈춤 뒤 [받지 않고 시작](gitsync.go)

	Chrome bool `json:"chrome"` // claude --chrome(chrome.go). 이 Mac 화면만, Codex·셸은 무시
}

// command는 세션에서 띄울 프로그램을 정한다. 운영체제마다 다른 부분은 platform_*.go에 있다.
// claudeBaseArgs: 모든 Claude 세션에 붙는 설정(훅·Railpunch MCP·위키 안내).
// 자료 경계(프로젝트 스위치, 기본 꺼짐)가 꺼져 있으면 다른 터미널처럼 사용자의 Claude 설정(MCP·커넥터)을 그대로 쓰고 Railpunch MCP만 더한다.
// 켜져 있으면 --strict-mcp-config로 Railpunch MCP와 허용 목록만, 시스템 프롬프트에 경계 규칙(boundary.go).
// dir은 세션 작업 폴더(statusLine을 넣을지 볼 프로젝트 설정 위치, usage.go U2). 모르면 "".
func claudeBaseArgs(boundary bool, dir string) []string {
	if !boundary {
		return []string{"--settings", claudeSettings(dir), "--append-system-prompt", sessionPrompt(), "--mcp-config", claudeMCP(false)}
	}
	return []string{"--settings", claudeSettings(dir), "--append-system-prompt", sessionPrompt() + "\n\n" + boundaryText(), "--strict-mcp-config", "--mcp-config", claudeMCP(true)}
}

// 새 요청의 권한 칸(createReq.Permission). 12/13 사용자 결정 「「묻기」는 늘 묻게」(1.4.1).
const (
	permAsk          = "ask"           // 늘 묻기: Claude는 --permission-mode default(사용자 Claude 시작 모드가 auto여도 묻는다)
	permAutoEdit     = "auto-edit"     // 파일 고치기는 묻지 않기: Claude acceptEdits, Codex --approve-for-me
	permAgentDefault = "agent-default" // 에이전트 설정 따르기: 권한 인자 없음(1.4.0까지 「묻기」의 동작). 빈 값도 이것
)

func validPermission(p string) bool {
	switch p {
	case "", permAsk, permAutoEdit, permAgentDefault:
		return true
	}
	return false
}

func command(agent, prompt, permission string, boundary bool, dir string) ([]string, error) {
	if shellKinds[agent] {
		return shellArgs(agent)
	}
	switch agent {
	case "claude":
		// 상태를 알려 주는 훅, 세션끼리 이야기하는 도구, 위키 안내
		args := claudeBaseArgs(boundary, dir)
		switch permission {
		case permAutoEdit:
			args = append(args, "--permission-mode", "acceptEdits")
		case permAsk: // 사용자 settings·전역 설정의 시작 모드(auto 등)를 이 세션에서만 덮는다. 세션 안에서 Shift+Tab으로 바꾸는 것은 막지 않는다
			args = append(args, "--permission-mode", "default")
		}
		// 첫 지시문은 실행 인자로 넘기지 않는다: 명령줄(ps)에 보여 다른 세션의 pkill -f에 함께 죽는다.
		// 시작 뒤 서버가 입력으로 넣는다(initprompt.go startFeed, S48b)
		return runInShell("claude", args...), nil
	case "codex":
		args := codexTUIArgs(boundary) // 상태를 알려 주는 notify·훅(hooks.go). 첫 지시문은 위와 같이 시작 뒤 입력으로
		if permission == permAutoEdit {
			// 새 요청 「알아서 고치기」(Claude acceptEdits와 같은 칸): Codex 승인 요청을 자동 검토로(workspace-write 샌드박스, 12/10).
			// 사용자 approval_policy·config.toml은 그대로 두고 이 실행에만 건다. --dangerously-bypass-…는 쓰지 않는다
			args = append(args, "--approve-for-me")
		}
		return runInShell("codex", args...), nil
	}
	return nil, fmt.Errorf("모르는 에이전트입니다: %s", agent)
}

// sessionEnv: 세션 안의 훅·MCP가 쓰는 값(접속 토큰은 넣지 않는다, 그 세션 전용 hook 토큰만).
func (s *Server) sessionEnv(id, hookToken string, boundary bool) []string {
	env := []string{
		"HATCH_HOOK_URL=http://" + s.addr + "/api/hook/" + url.PathEscape(id),
		"HATCH_MCP_URL=http://" + s.addr + "/api/mcp/" + url.PathEscape(id),
		"HATCH_HOOK_TOKEN=" + hookToken,
	}
	// 새 이름도 같은 값으로(S34). 훅·MCP 설정은 아직 HATCH_*를 읽으니 옛 이름은 옛 세션이 다 끝날 때까지 둔다
	for _, kv := range env[:3] {
		env = append(env, "RAILPUNCH_"+strings.TrimPrefix(kv, "HATCH_"))
	}
	if boundary {
		env = append(env, "ENABLE_CLAUDEAI_MCP_SERVERS=false") // 자료 경계: claude.ai 커넥터(Gmail·Drive 등)도 끈다(boundary.go)
	}
	// 1.3.0 중대 결정 관문: 결정 훅이 서버에 닿지 않으면 막기(exit 2). 공용 명령 글은 이 값으로만 막기를 켠다(decide.go).
	// 에이전트가 띄운 셸은 자식이라 Claude·Codex 프로세스의 이 값을 바꾸지 못한다.
	env = append(env, "HATCH_GATE=1")
	return env
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	s.createSessionFrom(w, r, nil)
}

// source는 서버가 검증한 한도 인계 원본이다. 요청 본문이나 meta로 설정할 수 없다.
func (s *Server) createSessionFrom(w http.ResponseWriter, r *http.Request, source *Session) {
	if s.lic != nil { // 배포판 체험이 끝났으면 새 세션은 막는다(지난 세션 보기·끝내기는 그대로)
		if no, msg := s.lic.blocked(); no {
			http.Error(w, msg, http.StatusPaymentRequired)
			return
		}
	}
	var req createReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	dir, err := s.projects.Dir(req.Project)
	if shellKinds[req.Agent] { // 셸은 그 프로젝트 폴더에서, 폴더가 지워졌으면 홈에서 연다(12/5 사용자 결정, projects.go ShellDir)
		var fallback bool
		if dir, fallback, err = s.projects.ShellDir(req.Project); fallback {
			log.Printf("%s 프로젝트 폴더가 없어 셸을 홈에서 엽니다", req.Project)
		}
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if source != nil && source.Dir != dir {
		http.Error(w, "원래 프로젝트 폴더를 확인할 수 없습니다.", 409)
		return
	}
	if req.CompactLimit != 0 && (!validLifeLimit(req.CompactLimit) || (req.Agent != "codex" && req.Agent != "claude")) {
		http.Error(w, "지원하지 않는 세션 수명 설정입니다", 400)
		return
	}
	if !validPermission(req.Permission) {
		http.Error(w, "permission은 ask·auto-edit·agent-default 중 하나여야 합니다", 400)
		return
	}
	boundary := s.projects.Boundary(req.Project)
	args, err := command(req.Agent, req.Prompt, req.Permission, boundary, dir)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	prefs, cat := s.loadDispatchPrefs(), s.loadModelCatalog()
	tiers := prefs.tiers()
	if req.TierBy == "auto" && req.Model == "" && req.Effort == "" && validTier(req.Tier) && isAgentKind(req.Agent) && prefs.Tiers[req.Agent][req.Tier] == nil {
		spec := tiers[req.Agent][req.Tier]
		spec.Model = autoModel(cat, req.Agent, req.Tier)
		tiers[req.Agent][req.Tier] = spec
	}
	msel, err := resolveModel(req.Agent, req.Tier, req.TierBy, req.Model, req.Effort, tiers, cat, time.Now())
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	// 고른 모델·추론 강도는 runInShell의 "$@" 뒤로 그대로 넘어간다
	args = append(args, msel.args(req.Agent)...)
	if req.Agent == "claude" { // 이 프로젝트에서 계속 허용한 폴더(permdirs.go, 12/12 ③)
		args = s.withProjectDirs(req.Project, args)
	}
	chrome, code := chromeWanted(r, req.Chrome, req.Agent, req.Meta)
	if code != "" {
		writeCode(w, 403, code, "Chrome은 이 Mac 화면에서만 켤 수 있습니다", nil)
		return
	}
	if chrome {
		args = append(args, chromeArg)
	}
	var id string
	if source != nil {
		sn := source.snapshot()
		parent, _ := ticketOf(&sn)
		id, err = s.reserveDerivedID(parent)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
	} else {
		if req.ID != "" && !sessionIDOK(req.ID) { // 세션 id 규칙 밖(경로·봉투를 흔들 글자)은 받지 않고 자동 번호로(session_id.go)
			req.ID = ""
		}
		if req.ID == "" { // 번호 없이 왔으면(앱이 기본 프로젝트 셸을 열 때 등) 프로젝트 글자로 읽을 수 있는 번호를 준다
			if l := s.projects.Letter(req.Project); l != "" {
				req.ID = l + "-01"
			}
		}
		id = s.reserveSessionID(req.ID)
	}
	defer s.unreserve(id)
	if id != req.ID {
		req.Meta = renumberMeta(req.Meta, req.ID, id) // 화면 티켓 번호(meta.id)도 같이 바꾼다. 안 바꾸면 서버 ID R-05인데 화면·MCP는 R-01로 갈린다
	}
	hookToken := newToken()
	env := s.sessionEnv(id, hookToken, boundary)
	if shellKinds[req.Agent] { // 셸에서 손으로 띄운 claude·codex에도 훅·도구를 붙인다(shellshim.go)
		a, e, err := shellShim(id, args, boundary, dir)
		if err != nil {
			log.Printf("셸 대리 실행 파일을 만들지 못함(%s): %v", id, err)
		} else {
			args, env = a, append(env, e...)
		}
	}
	gitOK, gitRec := s.gitBeforeStart(w, req.Project, dir, req.Agent, req.GitSkip) // sync 프로젝트면 받기 검사·ff(멈추면 409)
	if !gitOK {
		return
	}
	var check *Checkpoint
	if (req.Agent == "claude" || req.Agent == "codex") && strings.TrimSpace(req.Prompt) != "" { // 새 요청의 시작점(stopped.go)
		check = takeStart(dir, id, s.recoveryFilter(dir, req.Project))
	}
	sess, err := startSessionFn(s.state, id, req.Project, dir, req.Agent, req.Prompt, args, req.Meta, env, hookToken)
	if err != nil {
		http.Error(w, "세션을 시작하지 못했습니다: "+err.Error(), 500)
		return
	}
	sess.mu.Lock()
	sess.Dir = dir
	sess.Check = check
	sess.mu.Unlock()
	s.bindRecovery(sess)
	if s.lic != nil {
		s.lic.startTrial() // 체험은 첫 세션을 연 날부터(배포판만, 이미 있으면 그대로)
	}
	sess.mu.Lock()
	sess.Model = msel
	sess.handoff.Limit = req.CompactLimit
	sess.handoff.AutoContext = req.CompactLimit > 0
	sess.handoff.Permission = req.Permission
	if req.Permission == "" {
		sess.handoff.Permission = permAgentDefault
	}
	sess.onReject = func(kind string) { s.onReject(sess, kind) }
	sess.mu.Unlock()
	sess.CreatedName = s.ownerName()
	// 서버가 확인한 요청자(클라이언트가 적은 parentId 같은 값은 믿지 않는다). 주인을 거친 휴대폰이면 「device:<주인>/phone:<dev>」(⑦)
	sess.CreatedBy = actorWithVia(r)
	if chrome {
		sess.mu.Lock()
		sess.Chrome = true
		sess.mu.Unlock()
		s.audit.log(sess.CreatedBy, "session-chrome", id, "create")
	}
	if source == nil {
		s.startFeed(sess)
	}
	if req.Agent == "codex" && strings.TrimSpace(req.Prompt) != "" {
		sess.setState("working") // Codex는 훅을 믿기 전에는 시작을 알려 주지 않는다
	}
	s.mu.Lock()
	if source != nil {
		source.mu.Lock()
		if s.sessions[source.ID] != source || s.sessions[id] != nil || !source.handoffPending || source.Check == nil || source.Check.Stopped == nil || source.State != "idle" || source.Exited || source.Ended {
			source.mu.Unlock()
			s.mu.Unlock()
			sess.kill()
			http.Error(w, "넘기는 도중 세션이 바뀌었습니다.", 409)
			return
		}
		sess.mu.Lock()
		sess.Seen = append([]string(nil), source.Seen...)
		sess.TaskLife.ContinuedFrom, sess.handoff.Source = source.ID, source.ID
		sess.TaskLife.Origin = taskOrigin(source) // 같은 계보 표시(dispatch.go sameLineage). source.mu를 잡은 채라 필드만 읽는다
		sess.initPending = true
		sess.mu.Unlock()
		source.handoff.Next, source.handoff.NextAt, source.handoff.Recovery = id, sess.CreatedAt, true
		c := *source.Check
		c.ResumeAt, c.ResumeRevision = time.Time{}, ""
		source.Check = &c
		source.mu.Unlock()
	}
	s.sessions[id] = sess
	s.mu.Unlock()
	if source != nil {
		go s.feedPrompt(sess)
	}
	if gitRec != nil {
		s.gits.put(id, *gitRec)
	} else {
		s.gits.forget(id) // 같은 번호를 다시 쓰면 옛 기록을 잇지 않는다
	}
	if shellKinds[req.Agent] && strings.TrimSpace(req.Prompt) != "" {
		go sess.typeWhenReady(strings.TrimSpace(req.Prompt)) // 셸은 요청 글을 첫 명령으로 실행한다
	}
	log.Printf("세션 시작 %s (%s, %s, 만든 쪽 %s)", id, req.Project, req.Agent, sess.CreatedBy)
	s.audit.log(sess.CreatedBy, "create", id, req.Agent+" "+req.Prompt)
	// 웹 화면이 아닌 곳(스크립트, 다른 세션)에서 만든 세션은 티켓 정보가 없다. 휴대폰에 바로 알린다.
	if len(req.Meta) == 0 || string(req.Meta) == "null" {
		go s.notify(sess, "화면 밖에서 새 세션", fmt.Sprintf("%s · %s 세션이 만들어졌습니다(만든 쪽: %s)", id, req.Agent, sess.CreatedBy))
	}
	writeJSON(w, sess.snapshot())
}

func (s *Server) get(id string) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

type inputReq struct {
	Text  string `json:"text"`
	Clear bool   `json:"clear"`
}

// input은 열려 있는 세션에 다음 요청을 보낸다. clear면 대화를 비운 뒤 보낸다(Claude Code의 /clear).
func (s *Server) input(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil || sess.snapshot().Exited {
		http.Error(w, "열려 있는 세션이 아닙니다", 404)
		return
	}
	var req inputReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if !decidePendingOK(w, sess) || !s.phoneGateOK(w, r, sess, "input") { // 결정 대기 중이면 줄에도 두지 않는다(풀린 뒤 권한 창에 들어가지 않게)
		return
	}
	// 1.2.0: 권한·질문 창이 떠 있으면(또는 앞서 줄 선 입력이 있으면) 키를 넣지 않고 줄에 둔다.
	// 끝의 Enter가 창의 강조된 선택지(보통 「예」)를 고르지 않게. 창이 풀리면(idle·working) flushPending이 넣는다.
	if queued, id, err := sess.queueHuman(req.Text, req.Clear); queued || err != nil {
		if errors.Is(err, errHandoff) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusTooManyRequests)
			return
		}
		s.audit.log(actorOf(r), "input-queued", sess.ID, req.Text)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"queued": true, "id": id})
		return
	}
	sess.inMu.Lock()
	defer sess.inMu.Unlock()
	sess.mu.Lock()
	handing, ended := sess.handoffPending, sess.Ended
	sess.mu.Unlock()
	if handing {
		http.Error(w, errHandoff.Error(), http.StatusConflict)
		return
	}
	if ended {
		http.Error(w, "끝난 세션입니다", 409)
		return
	}
	if req.Clear && sess.Agent == "claude" {
		_ = sess.write([]byte("/clear\r"))
		time.Sleep(600 * time.Millisecond)
	}
	// 붙여넣기로 보내야 TUI가 여러 줄을 한 요청으로 받는다. 사람이 보낸 글이므로 전달과 섞이지 않게 inMu 안에서 넣는다.
	sess.humanSubmitted()
	_ = sess.write([]byte("\x1b[200~" + cleanPaste(req.Text) + "\x1b[201~")) // 제어 문자를 지워 붙여넣기 탈출을 막는다
	time.Sleep(80 * time.Millisecond)
	if err := sess.write([]byte("\r")); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if sess.Agent == "codex" {
		sess.setState("working")
	}
	s.audit.log(actorOf(r), "input", sess.ID, req.Text)
	writeJSON(w, map[string]bool{"ok": true})
}

var errWaiting = errors.New("이 세션은 지금 입력을 받을 수 없는 상태입니다. 잠시 뒤 다시 보내 주세요")
var errInitPrompt = errors.New("이 세션에 아직 첫 지시문이 들어가지 않았습니다. 들어간 뒤 다시 보내 주세요")

// deliverNow: 걸어 둔 메시지를 받는 세션에 출처를 붙여 입력한다. 셸·권한 창이 뜬 세션에는 넣지 않는다.
// auto: 자동 전달(최근 사람 키도 본다). 사람이 누른 '보내기'는 false(입력창에 글이 남았을 때만 막는다).
func (s *Server) deliverNow(sess *Session, msg PendingMsg, auto bool) error {
	return s.deliverWith(sess, &msg, auto)
}

// deliverWith: want가 nil이면 쌓인 메시지만 넣는다(flushQuiet). 쌓인 것을 고르고 넣고 Pending에서 빼는 일은 모두 inMu 안에서 한다
// (다른 전달이 같은 묶음을 먼저 넣었으면 다시 넣지 않게, 감사 검토 ①).
func (s *Server) deliverWith(sess *Session, want *PendingMsg, auto bool) error {
	sn := sess.snapshot()
	if shellKinds[sn.Agent] {
		return errors.New("셸 세션에는 보낼 수 없습니다")
	}
	if sn.State == "waiting" { // 끝의 Enter가 권한 창의 "예"가 되지 않게
		return errWaiting
	}
	sess.mu.Lock()
	hidden := sess.approvalHiddenLocked() // 아직 내보내지 않은 승인 대기(permShowDelay)도 같이 막는다
	initPending := sess.initPending
	sess.mu.Unlock()
	if hidden {
		return errWaiting
	}
	if initPending { // 첫 지시문보다 먼저 들어가지 않게(initprompt.go). 대기로 두면 넣은 뒤 보낸다
		return errInitPrompt
	}
	// 넘기기 권고는 대화 원문을 읽어 느릴 수 있어 상태 검사보다 먼저 잠금 밖에서 정한다(감사 검토 ①).
	// 넣었으면 adviceDone(true)로 전달 끝을 저장하고, 못 넣었으면 adviceDone(false)로 예약만 푼다(dispatch_size.go)
	advice, adviceDone := s.handoffAdvice(sess)
	defer adviceDone(false) // 어느 길로 나가도 예약을 푼다(넣은 경우 아래 adviceDone(true)가 먼저 돈다, sync.Once)
	// 사람 키와 섞이지 않게 붙여넣기~Enter 동안 사람 입력을 기다리게 하고, 그 안에서 치는 중인지 다시 본다(typing.go)
	sess.inMu.Lock()
	defer sess.inMu.Unlock()
	if sess.typingHold(auto, time.Now()) {
		adviceDone(false)
		log.Printf("치던 글 때문에 막음 %s (%s, 자동=%v)", sess.ID, sess.holdNote(time.Now()), auto)
		return errTyping
	}
	stamp, err := sess.pasteState(auto)
	if err != nil {
		adviceDone(false)
		return err
	}
	// 깨우지 않음으로 쌓인 메시지를 이번 메시지 앞에 붙여 한 번에 넣는다(nowake.go). 넣는 지금 자동 전달 여부를 하나씩 다시 판정한다.
	msg, stack, dups, err := s.pickQuiet(sess, want, stamp)
	if err != nil {
		return err
	}
	// 대기열에서 고른 것은 붙여넣기·Enter 직전에 아직 대기열에 있는지 다시 본다(typing.go pasteAndSubmit)
	for _, m := range append(stack, dups...) {
		stamp.need = append(stamp.need, m.ID)
	}
	sess.mu.Lock()                                  // 이번 메시지는 대기열에서 온 것일 때만(대기열에 오르기 전의 새 결과는 제외)
	if sess.hasAllPendingLocked([]string{msg.ID}) { // want가 없으면(쌓인 것만 넣기) msg도 대기열에서 고른 것: 한 건일 때도 직전 검사를 탄다(R-13 6차 감사 ④)
		stamp.need = append(stamp.need, msg.ID)
	}
	sess.mu.Unlock()
	// 붙여넣기·Enter 직전에 메시지함에서 그사이 만료·버림됐는지도 본다(이번 메시지 포함, 기록 없는 것은 지나감, 7667 ③)
	stamp.gone = s.msgs.anyFinishedFn(append(append([]string(nil), stamp.need...), msg.ID))
	if !sameTask(sess, msg.ToOrigin) { // 번호가 다시 쓰인 새 과제에는 넣지 않는다(7667 ②)
		return errGone
	}
	sess.taint(msg.Seen...)
	for _, q := range append(stack, dups...) {
		sess.taint(q.Seen...)
	}
	stamp.fromParent = s.fromParent(&sn, msg)
	for _, q := range stack {
		stamp.fromParent = stamp.fromParent || s.fromParent(&sn, q)
	}
	body := quietBody(stack, msg)
	if err := sess.pasteAndSubmit(body+advice, stamp, auto); err != nil {
		// 입력 줄에 올라간 글(Enter만 못 함)에는 권고도 들어 있어 전달로 본다. 붙여넣기부터 실패했거나 막혔으면 풂
		adviceDone(errors.Is(err, errStaged) && !errors.Is(err, errPasteWrite))
		if errors.Is(err, errStaged) {
			for _, m := range append(append(stack, dups...), msg) { // 붙여 넣은 쌓인 것도 이번 메시지와 같이 사람 확인으로
				reason := ""
				if m.Quiet { // 쌓인 것은 쌓인 칸에 그대로 둔다(보통 대기 한도를 넘겨 결과를 밀어내지 않게, 감사 ③)
					reason = quietStaged
				}
				sess.setPendingAuto(m.ID, reason, false)
				s.msgs.update(m.ID, func(m *Msg) {
					if !m.done() {
						m.Status, m.Reason = msgStPend, reason
					}
				})
			}
		}
		return err
	}
	adviceDone(true)
	all := append(append(stack, dups...), msg) // 쌓인 것은 서버가 넣었으므로 auto. dups는 같은 글이라 한 번만 넣었다
	done := map[string]bool{}
	for _, m := range all {
		from, to := s.msgs.delivered(m.ID, auto || m.ID != msg.ID) // 메시지함의 실제 서버 세션 번호를 쓴다.
		if to == sess.ID && from != "" {
			s.requestDelivered(sess, from, m.ID)
		}
		done[m.ID] = true
	}
	sess.mu.Lock()
	sess.deliveredAt = time.Now()
	keep := sess.Pending[:0]
	for _, p := range sess.Pending {
		if !done[p.ID] {
			keep = append(keep, p)
		}
	}
	sess.Pending = keep
	sess.mu.Unlock()
	// 보낸 쪽 기록(대시보드의 점선)
	toID, _ := ticketOf(&sn)
	s.mu.Lock()
	for _, x := range s.sessions {
		xs := x.snapshot()
		id, _ := ticketOf(&xs)
		for _, m := range all {
			if id != m.From || !sameTask(x, m.FromOrigin) { // 번호가 다시 쓰인 다른 과제에 지난 글의 전달 기록을 붙이지 않는다(R-13 7차 감사 ⑥)
				continue
			}
			x.mu.Lock()
			x.Links = append(x.Links, Link{To: toID, Note: clip(m.Text, 60), At: time.Now()})
			if len(x.Links) > 50 {
				x.Links = x.Links[len(x.Links)-50:]
			}
			x.mu.Unlock()
		}
	}
	s.mu.Unlock()
	return nil
}

// POST /api/projects/{id}/autosend {"on":bool}: 같은 프로젝트 세션끼리 메시지 자동 전달(이 Mac에서만 바꿈).
func (s *Server) setAutoSend(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" && !strings.HasPrefix(actorOf(r), "device:") {
		http.Error(w, "짝 맺은 기기나 이 Mac에서만 바꿀 수 있습니다", 403)
		return
	}
	var in struct{ On bool }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if err := s.projects.SetAutoSend(r.PathValue("id"), in.On); err != nil {
		http.Error(w, err.Error(), 404)
		return
	}
	s.audit.log(actorOf(r), map[bool]string{true: "autosend-on", false: "autosend-off"}[in.On], r.PathValue("id"), "")
	writeJSON(w, map[string]bool{"ok": true, "on": in.On})
}

// POST /api/projects/{id}/boundary {"on":bool}: 프로젝트 자료 경계 켜고 끄기(새 세션부터 적용, boundary.go).
func (s *Server) setBoundary(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" && !strings.HasPrefix(actorOf(r), "device:") {
		http.Error(w, "짝 맺은 기기나 이 Mac에서만 바꿀 수 있습니다", 403)
		return
	}
	var in struct{ On bool }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if err := s.projects.SetBoundary(r.PathValue("id"), in.On); err != nil {
		http.Error(w, err.Error(), 404)
		return
	}
	s.audit.log(actorOf(r), map[bool]string{true: "boundary-on", false: "boundary-off"}[in.On], r.PathValue("id"), "")
	writeJSON(w, map[string]bool{"ok": true, "on": in.On})
}

// deliver: 다른 세션이 걸어 둔 메시지를 사람이 확인하고 보내거나 버린다.
func (s *Server) deliver(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil || sess.snapshot().Exited {
		http.Error(w, "열려 있는 세션이 아닙니다", 404)
		return
	}
	var req struct {
		ID   string `json:"id"`
		Send bool   `json:"send"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if req.Send && (!decidePendingOK(w, sess) || !s.phoneGateOK(w, r, sess, "input")) {
		return
	}
	s.deliverPending(w, r, sess, req.ID, req.Send)
}

// holdReason: 넣지 못한 까닭(화면 표시용). typing(입력창에 치던 글) | waiting(권한 창) | 빈 값.
func holdReason(err error) string {
	switch {
	case errors.Is(err, errTyping):
		return "typing"
	case errors.Is(err, errWaiting), errors.Is(err, errInitPrompt):
		return "waiting"
	}
	return ""
}

// deliverPending: 걸어 둔 메시지를 사람이 보내기(send) 또는 버리기. 세션 deliver와 메시지함 send·drop이 같이 쓴다.
// 넣지 못하면 409 {"error","reason"}(reason: typing | waiting).
func (s *Server) deliverPending(w http.ResponseWriter, r *http.Request, sess *Session, id string, send bool) {
	if !send { // 버리기도 inMu 안에서: 전달이 고르고 넣는 사이에 빠지지 않게(R-13 재감사 ③)
		sess.inMu.Lock()
		defer sess.inMu.Unlock()
	}
	sess.mu.Lock()
	var msg *PendingMsg
	for i := range sess.Pending {
		if sess.Pending[i].ID == id {
			m := sess.Pending[i]
			msg = &m
			if !send {
				sess.Pending = append(sess.Pending[:i], sess.Pending[i+1:]...)
			}
			break
		}
	}
	sess.mu.Unlock()
	if msg == nil {
		http.Error(w, "이미 처리한 메시지입니다", 404)
		return
	}
	if send && msg.Human { // 사람 줄은 창이 풀리면 서버가 넣는다(지우기만 받는다)
		http.Error(w, "줄에 선 입력은 창이 풀리면 저절로 들어갑니다. 지우려면 send:false로 부르세요", 400)
		return
	}
	if !send {
		if msg.Human {
			s.audit.log(actorOf(r), "input-queued-drop", sess.ID, msg.Text)
			writeJSON(w, map[string]bool{"ok": true})
			return
		}
		s.msgs.setStatus(id, msgStDrop)
		s.audit.log(actorOf(r), "send-drop", sess.ID, msg.Text)
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	if err := s.deliverNow(sess, *msg, false); err != nil {
		if reason := holdReason(err); reason != "" {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(409)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": tr(langOf(r), err.Error()), "reason": reason})
			return
		}
		http.Error(w, err.Error(), 400)
		return
	}
	s.audit.log(actorOf(r), "send-deliver", sess.ID, msg.Text)
	log.Printf("세션 메시지 전달 %s → %s (사람이 보냄)", msg.From, sess.ID)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess := s.get(id)
	if sess == nil {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	// 복구와 겹쳐도 새 프로세스가 붙지 않게 먼저 표시한다(revive가 Ended·shelving이면 거절, 이미 붙었으면 kill이 닫는다).
	sess.mu.Lock()
	sess.Ended, sess.shelving = true, true
	sess.clearRecoverLocked()
	sess.mu.Unlock()
	sess.kill()
	if s.week != nil { // 이번 주 토큰이 읽을 원문(weekusage.go)
		sn := sess.snapshot()
		s.week.noteSession(&sn, time.Now())
	}
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

type ctrlMsg struct {
	Type string `json:"type"` // resize | take(여기에서 조작하기, 크기를 같이 보낸다)
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	// 출처는 auth에서 이미 확인했다.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionContextTakeover})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	ch, off := sess.subscribe()
	defer sess.unsubscribe(ch)
	// 조작권 열쇠: 탭마다(주소의 v). Mac 화면에서만 웹소켓을 쓴다.
	key := "ws:" + r.URL.Query().Get("v")
	if key == "ws:" {
		key = "ws:" + randHex(6)
	}
	sess.attach(key, "Web") // Mac 브라우저·Mac 앱 창 모두 브라우저라 "Web"(S10, rtc.go deviceLabel)
	defer sess.detach(key)

	go func() {
		defer cancel()
		first := true
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				if sess.owns(key) || sess.takeSameMac(key) { // 같은 Mac의 다른 탭·창이 쥐고 있었으면 친 창이 가져온다(control.go)
					_ = sess.humanWrite(data) // 치던 글 기록(typing.go)
				}
				continue
			}
			var m ctrlMsg
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			switch m.Type {
			case "resize":
				if sess.owns(key) {
					sess.resize(m.Cols, m.Rows, first)
					first = false
				}
			case "take":
				if sess.take(key) {
					sess.resize(m.Cols, m.Rows, true) // 내 크기로 다시 그리게
				}
			}
		}
	}()

	ctlSent := int64(-1)
	viewer, endSent := actorOf(r), sess.decideEndVer()
	send := func() (bool, error) {
		if ver, owner, you := sess.ctl(key); ver != ctlSent {
			ctlSent = ver
			b, _ := json.Marshal(map[string]any{"type": "ctl", "owner": owner, "you": you})
			if err := c.Write(ctx, websocket.MessageText, b); err != nil {
				return false, err
			}
		}
		var ev map[string]any
		if ev, endSent = sess.decideEndFor(viewer, endSent); ev != nil { // 중대 결정이 끝난 까닭(decide.go)
			ev["type"] = "decide"
			b, _ := json.Marshal(ev)
			if err := c.Write(ctx, websocket.MessageText, b); err != nil {
				return false, err
			}
		}
		data, next, exited := sess.readFrom(off)
		off = next
		if len(data) > 0 {
			wctx, wcancel := context.WithTimeout(ctx, 15*time.Second)
			err := c.Write(wctx, websocket.MessageBinary, data)
			wcancel()
			if err != nil {
				return false, err
			}
		}
		return exited, nil
	}
	for {
		exited, err := send()
		if err != nil {
			return
		}
		if exited {
			_ = c.Write(context.Background(), websocket.MessageText, []byte(`{"type":"exited"}`))
			c.Close(websocket.StatusNormalClosure, "세션이 끝났습니다")
			return
		}
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ch:
			if !ok {
				ch = nil // 끝났다: 남은 출력을 보내고 닫는다.
				if _, err := send(); err == nil {
					_ = c.Write(context.Background(), websocket.MessageText, []byte(`{"type":"exited"}`))
					c.Close(websocket.StatusNormalClosure, "세션이 끝났습니다")
				}
				return
			}
		}
	}
}

// freeSessionIDLocked: 요청한 번호가 살아 있는 세션이나 보관함(휴지통 포함)에 이미 있으면 다음 빈 번호를 쓴다.
// 보관함 항목은 세션 번호로 찾으므로 같은 번호가 둘이면 휴지통·되살리기가 엉뚱한 항목에 간다(12/4 앱 자가 시험에서 R-03 두 장).
// "글자-숫자" 꼴이면 숫자를 올리고, 아니면 예전처럼 s-<시각>. s.mu를 잡은 채로 부른다.
func (s *Server) freeSessionIDLocked(want string) string {
	used := s.usedSessionIDsLocked()
	if want != "" && !used[want] {
		return want
	}
	if m := ticketNum.FindStringSubmatch(want); m != nil {
		n, _ := strconv.Atoi(m[2])
		for i := n + 1; i < n+1000; i++ {
			if id := fmt.Sprintf("%s-%02d", m[1], i); !used[id] {
				return id
			}
		}
	}
	for n := time.Now().UnixNano(); ; n++ {
		if id := fmt.Sprintf("s-%d", n); !used[id] {
			return id
		}
	}
}

// 앞자리 한두 글자(R·P 같은 영문, 기본 프로젝트의 "기" 같은 한글, 두 글자 AA·AP, 옛 데이터의 숫자 "27") + 「-」 + 번호.
// 예전엔 A-Z만(12/5 S14), 그 뒤 한 글자만 받아서 두 글자 앞자리가 겹치면 s-<시각>이 됐다. 「-」로 나뉘어 앞자리 숫자와 번호가 섞이지 않는다.
var ticketNum = regexp.MustCompile(`^([\p{L}\p{N}]{1,2})-(\d+)$`)

// renumberMeta: 웹·앱이 보낸 meta에서 옛 번호를 새 번호로 바꾼다(id, route.session). 형식이 다르면 그대로 둔다.
func renumberMeta(meta json.RawMessage, old, id string) json.RawMessage {
	var m map[string]any
	if len(meta) == 0 || json.Unmarshal(meta, &m) != nil || m == nil {
		return meta
	}
	if v, _ := m["id"].(string); v == "" || v == old {
		m["id"] = id
	}
	if r, ok := m["route"].(map[string]any); ok {
		if v, _ := r["session"].(string); v == old {
			r["session"] = id
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return meta
	}
	return b
}

// waitOnStop: launchctl kickstart -k·종료 신호를 받으면 진행 중인 보관 요약을 최대 15초 기다린 뒤 끈다.
// 못 끝낸 요약은 다음에 켜질 때 resumeArchives가 보관 순간 남긴 기록으로 이어 만든다.
func (s *Server) waitOnStop() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, os.Interrupt)
	sig := <-ch
	log.Printf("종료 신호(%v): 진행 중인 보관 요약을 기다립니다", sig)
	if !s.shelf.waitBuilds(15 * time.Second) {
		log.Printf("보관 요약을 다 끝내지 못하고 끕니다(다음에 켜질 때 이어 만듭니다)")
	}
	s.week.close() // 이번 주 토큰 목록: 등록 마감 → 시작한 등록 기다림 → 저장 고루틴 멈춤 → 마지막 저장(weekusage.go)
	os.Exit(0)
}
