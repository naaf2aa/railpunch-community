package main

// 5.6 서버 건강(S7, 12/5 확정). 설계: 설계 문서.
//
//   - 30초마다 메모리 압박·스왑·디스크·부하·배터리와 세션별 메모리(RSS)·CPU를 잰다(health_unix.go).
//     외부 명령은 2초 제한이고, 실패한 지표는 그 지표만 빈 값이 된다.
//   - 지표마다 ok·warn·bad. 같은 판정이 2번 연속(1분)일 때만 상태를 바꾼다(깜박임 막기).
//   - 올라가면 "health" 알림을 한 번 보낸다. 같은 지표는 1시간 안에 다시 보내지 않지만 warn→bad로 더 나빠지면 보낸다.
//     ok로 돌아오면 회복 알림(기본 켬, health.json recover:false로 끔). 알림 내용은 S5대로 감싼다(바깥은 일반 문구).
//   - 기록은 메모리에만 1시간(120개). 디스크에 쓰지 않는다.
//   - 설정: ~/.hatch/health.json(없으면 기본값). 알림을 끄려면 알림 설정의 health를 끈다.
//   - 건강 알림은 자동 보관 같은 자동 동작을 하지 않는다. 자동 보관은 이지 비서가 연 작업 세션에만 있다
//     (사용자 12/13 밤 결정, easy_shelf.go: 쉬는 중 + 결과를 비서에게 넘긴 뒤 30분, 「새 대화」 때는 옛 비서가 맡긴 쉬는 세션을 바로).
//     사람이 직접 연 세션은 자동 보관하지 않는다.

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	healthEvery   = 30 * time.Second
	healthKeep    = 120 // 1시간
	healthResend  = time.Hour
	healthLoadFor = 5 * time.Minute
)

type diskStat struct {
	Path  string `json:"path"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

type battStat struct {
	Pct      int  `json:"pct"`
	Charging bool `json:"charging"`
	OnAC     bool `json:"onAC"`
}

type procStat struct {
	PID, PPID int
	RSSKB     int64
	CPU       float64
	Cmd       string
}

// sysSample: 한 번 잰 값. 모르는 값은 0·nil(Has… false).
type sysSample struct {
	At          time.Time
	MemPressure int // 1 정상 · 2 경고 · 4 위험 · 0 모름
	SwapUsed    int64
	SwapTotal   int64
	HasSwap     bool
	Disks       []diskStat
	Load1       float64
	HasLoad     bool
	Cores       int
	Batt        *battStat
	Procs       []procStat
	MemTotal    int64 // 실제 메모리(바이트), 모르면 0
}

type healthCfg struct {
	Recover     *bool      `json:"recover,omitempty"`
	SwapWarn    float64    `json:"swapWarnPct,omitempty"`
	SwapBad     float64    `json:"swapBadPct,omitempty"`
	DiskWarnGB  float64    `json:"diskWarnGB,omitempty"`
	DiskBadGB   float64    `json:"diskBadGB,omitempty"`
	DiskWarnPct float64    `json:"diskWarnPct,omitempty"`
	DiskBadPct  float64    `json:"diskBadPct,omitempty"`
	LoadWarn    float64    `json:"loadWarnPerCore,omitempty"`
	BattWarn    int        `json:"battWarnPct,omitempty"`
	Tour        *tourState `json:"tour,omitempty"`      // 첫 실행 둘러보기(12/7 T1s, health_prefs.go). 건강 측정과 무관, 같은 파일에 둘 뿐
	SetupAsk    *askPref   `json:"setupAsk,omitempty"`  // 설치 도우미 「다시 묻지 않기」(health_prefs.go)
	SummonTip   *tipState  `json:"summonTip,omitempty"` // ⌥Space 처음 안내 카드를 닫음(1.4.0 ui34, health_prefs.go)
}

func (c healthCfg) withDefaults() healthCfg {
	def := func(v *float64, d float64) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&c.SwapWarn, 80)
	def(&c.SwapBad, 95)
	def(&c.DiskWarnGB, 10)
	def(&c.DiskBadGB, 3)
	def(&c.DiskWarnPct, 5)
	def(&c.DiskBadPct, 2)
	def(&c.LoadWarn, 1.5)
	if c.BattWarn <= 0 {
		c.BattWarn = 20
	}
	if c.Recover == nil {
		t := true
		c.Recover = &t
	}
	return c
}

func loadHealthCfg(state string) healthCfg { return readHealthRaw(state).effective() }

// readHealthRaw: health.json 그대로(기본값을 채우지 않음). 설정 API가 고친 값만 덧쓰게(health_prefs.go).
func readHealthRaw(state string) healthCfg {
	var c healthCfg
	if b, err := os.ReadFile(filepath.Join(state, "health.json")); err == nil {
		if json.Unmarshal(b, &c) != nil {
			log.Printf("health.json 형식이 틀려 기본값을 씁니다")
			c = healthCfg{}
		}
	}
	return c
}

// metricState: 지표 하나의 판정.
type metricState struct {
	Name  string
	State string // ok | warn | bad
	Text  string // 알림에 쓰는 말(한국어, 조각마다 번역)
}

const (
	stOK   = "ok"
	stWarn = "warn"
	stBad  = "bad"
)

func stRank(s string) int { return map[string]int{stOK: 0, stWarn: 1, stBad: 2}[s] }

func gb(b uint64) float64 { return float64(b) / (1 << 30) }

// evaluate: 한 번 잰 값으로 지표마다 판정한다. loadHigh는 최근 5분 내내 부하가 높았는지.
func evaluate(c healthCfg, x sysSample, loadHigh bool) []metricState {
	var out []metricState
	switch x.MemPressure {
	case 1:
		out = append(out, metricState{"memPressure", stOK, "메모리 정상"})
	case 2:
		out = append(out, metricState{"memPressure", stWarn, "메모리 압박 경고"})
	case 4:
		out = append(out, metricState{"memPressure", stBad, "메모리 압박 위험"})
	}
	// 스왑은 숫자만 보인다(늘 ok). macOS는 압박이 없어도 스왑을 크게 잡아 두어 「주의」 오판이 났다(개발총괄 12/10).
	// 주의·위험은 메모리 압박(2 warn, 4 bad)으로만 정한다. swapWarnPct·swapBadPct 설정은 읽기만 하고 쓰지 않는다.
	if x.HasSwap && x.SwapTotal > 0 {
		pct := float64(x.SwapUsed) * 100 / float64(x.SwapTotal)
		out = append(out, metricState{"swap", stOK, fmt.Sprintf("스왑 %.0f%%", pct)})
	}
	for _, d := range x.Disks {
		if d.Total == 0 {
			continue
		}
		free, pct := gb(d.Free), float64(d.Free)*100/float64(d.Total)
		st := stOK
		if free < c.DiskBadGB || pct < c.DiskBadPct {
			st = stBad
		} else if free < c.DiskWarnGB || pct < c.DiskWarnPct {
			st = stWarn
		}
		out = append(out, metricState{"disk:" + d.Path, st, fmt.Sprintf("디스크 남은 공간 %.1fGB", free)})
	}
	if x.HasLoad && x.Cores > 0 {
		st := stOK
		if loadHigh {
			st = stWarn
		}
		out = append(out, metricState{"load", st, fmt.Sprintf("부하 높음(코어당 %.1f)", x.Load1/float64(x.Cores))})
	}
	if x.Batt != nil {
		st := stOK
		if !x.Batt.OnAC && x.Batt.Pct < c.BattWarn {
			st = stWarn // 전원이 빠져 있고 낮을 때만: Mac이 꺼지면 세션도 멈춘다
		}
		out = append(out, metricState{"battery", st, fmt.Sprintf("배터리 %d%%", x.Batt.Pct)})
	}
	return out
}

type sessUse struct {
	ID     string  `json:"id"`
	Ticket string  `json:"ticket"`
	RSSMB  int64   `json:"rssMB"`
	CPU    float64 `json:"cpu"`
	// 1.2.1 서버 상태 화면(응답 때 채움, 기록에는 없음)
	GrowMB  *int64  `json:"growMB,omitempty"` // 10분 사이 늘어난 MB(5분 넘게 잰 뒤에만)
	Spark   []int64 `json:"spark,omitempty"`  // 최근 10분 RSS(MB, 30초마다)
	Agent   string  `json:"agent,omitempty"`
	Project string  `json:"project,omitempty"`
	Title   string  `json:"title,omitempty"`
	State   string  `json:"state,omitempty"`
}

// railUse: Railpunch 자신이 쓰는 메모리. 프로세스는 pid·MB(·세션 id)만 내고 명령줄은 내지 않는다.
type railUse struct {
	ServerMB   int64       `json:"serverMB"`
	SessionsMB int64       `json:"sessionsMB"`
	Orphans    []orphanUse `json:"orphans"` // 살아 있는 세션에 묶이지 않은 이 서버의 보관 프로세스(보여 주기만)
}

type orphanUse struct {
	PID   int    `json:"pid"`
	RSSMB int64  `json:"rssMB"`
	ID    string `json:"id"` // 그 보관 프로세스가 맡았던 세션(보관함·저장 기록에서 소켓으로 찾음)
}

// treeUse: root 아래 프로세스 트리의 RSS(KB)·CPU 합.
func treeUse(root int, kids map[int][]int, by map[int]procStat) (int64, float64) {
	var rss int64
	var cpu float64
	seen := map[int]bool{}
	stack := []int{root}
	for len(stack) > 0 {
		pid := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		rss += by[pid].RSSKB
		cpu += by[pid].CPU
		stack = append(stack, kids[pid]...)
	}
	return rss, cpu
}

// holderSock: ps 한 줄이 이 서버 실행 파일(exe와 같은 이름)의 보관 프로세스(<exe> hold <sock> … 또는 SSH 보관 <exe> hold-ssh <sock> …, 1.3.0 ①)면 그 소켓.
// 이 서버가 띄운 것인지는 부르는 쪽이 아는 소켓 표(sockPath(state, id))와 맞춰 본다. 명령줄은 여기서만 읽고 밖으로 내지 않는다.
func holderSock(cmd, exe string) string {
	f := strings.Fields(cmd)
	if len(f) >= 3 && (f[1] == "hold" || f[1] == "hold-ssh") && exe != "" && filepath.Base(f[0]) == filepath.Base(exe) {
		return f[2]
	}
	return ""
}

// railpunchUse: 서버 자신(pid self), 세션 합, 주인 없는 보관 프로세스. known은 이 서버가 띄웠을 수 있는 소켓 → 세션 id
// (살아 있는 세션 + 보관함·휴지통 항목). 표에 없는 소켓(다른 Railpunch 서버의 것 등)은 세지 않는다.
func railpunchUse(procs []procStat, self int, exe string, live map[string][2]string, known map[string]string, use []sessUse) railUse {
	kids := map[int][]int{}
	by := map[int]procStat{}
	for _, p := range procs {
		kids[p.PPID] = append(kids[p.PPID], p.PID)
		by[p.PID] = p
	}
	out := railUse{Orphans: []orphanUse{}}
	if p, ok := by[self]; ok {
		out.ServerMB = p.RSSKB / 1024
	}
	for _, u := range use {
		out.SessionsMB += u.RSSMB
	}
	for _, p := range procs {
		sock := holderSock(p.Cmd, exe)
		if sock == "" {
			continue
		}
		if _, alive := live[sock]; alive {
			continue
		}
		id, ours := known[sock]
		if !ours {
			continue
		}
		rss, _ := treeUse(p.PID, kids, by)
		out.Orphans = append(out.Orphans, orphanUse{PID: p.PID, RSSMB: rss / 1024, ID: id})
	}
	sort.Slice(out.Orphans, func(i, j int) bool { return out.Orphans[i].RSSMB > out.Orphans[j].RSSMB })
	return out
}

// sessionUse: 세션마다 보관 프로세스("hatch-server hold <sock> …") 아래 프로세스 트리의 RSS·CPU를 합한다.
func sessionUse(procs []procStat, socks map[string][2]string) []sessUse {
	kids := map[int][]int{}
	by := map[int]procStat{}
	for _, p := range procs {
		kids[p.PPID] = append(kids[p.PPID], p.PID)
		by[p.PID] = p
	}
	var out []sessUse
	for sock, idt := range socks {
		if sock == "" {
			continue
		}
		root := 0
		for _, p := range procs {
			if strings.Contains(p.Cmd, " hold "+sock+" ") {
				root = p.PID
				break
			}
		}
		if root == 0 {
			continue
		}
		u := sessUse{ID: idt[0], Ticket: idt[1]}
		rss, cpu := treeUse(root, kids, by)
		u.RSSMB, u.CPU = rss/1024, cpu
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RSSMB > out[j].RSSMB })
	return out
}

type metricMem struct {
	state    string // 굳힌 상태
	pending  string // 직전 판정(2번 연속이면 굳힌다)
	sentAt   time.Time
	sentRank int  // 마지막으로 알린 상태
	alerted  bool // 알린 뒤 아직 회복하지 않음
	text     string
}

type health struct {
	mu     sync.Mutex
	cfg    healthCfg
	probe  func() sysSample
	send   func(pushMsg)
	socks  func() map[string][2]string // sock → {세션 id, 티켓}
	known  func() map[string]string    // 이 서버가 띄웠을 수 있는 보관 프로세스 소켓 → 세션 id(주인 없는 holder 찾기)
	self   int                         // 이 서버 pid
	exe    string                      // 이 서버 실행 파일(보관 프로세스 argv[0]와 맞춤)
	edge   func() *edgeLink            // 안내 서버 연결 상태(edge.go, 1.0.5). 비면 null
	hist   []sysSample
	mem    map[string]*metricMem
	last   []metricState
	use    []sessUse
	rail   railUse
	useHis map[string][]useAt // 세션별 RSS 기록(1시간, 메모리만)
	loadHi []time.Time        // 부하가 문턱을 넘은 표본 시각들
}

type useAt struct {
	At time.Time
	MB int64
}

func newHealth(s *Server) *health {
	return &health{
		cfg:   loadHealthCfg(s.state),
		probe: func() sysSample { return probeSystem([]string{s.state, s.root}) },
		send:  func(m pushMsg) { s.push.Send(m) },
		socks: s.sessionSocks,
		known: s.knownSocks,
		self:  os.Getpid(),
		exe:   selfExe(),
		edge:  func() *edgeLink { return s.rtc.edgeStatus() },
		mem:   map[string]*metricMem{},
	}
}

func (s *Server) sessionSocks() map[string][2]string {
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	out := map[string][2]string{}
	for _, x := range list {
		sn := x.snapshot()
		if sn.Exited {
			continue
		}
		t, _ := ticketOf(&sn)
		x.mu.Lock()
		out[x.sock] = [2]string{x.ID, t}
		x.mu.Unlock()
	}
	return out
}

func selfExe() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}

// knownSocks: 이 서버가 띄웠을 수 있는 보관 프로세스 소켓 표(살아 있는 세션 + 보관함·휴지통 항목의 세션 id로 sockPath).
// 주인 없는 holder는 이 표에 있는 것만 센다(명령줄 패턴으로 남의 것을 세지 않게).
func (s *Server) knownSocks() map[string]string {
	ids := map[string]bool{}
	s.mu.Lock()
	for id := range s.sessions {
		ids[id] = true
	}
	s.mu.Unlock()
	if s.shelf != nil {
		s.shelf.mu.Lock()
		for _, it := range s.shelf.items {
			ids[it.ID] = true
		}
		s.shelf.mu.Unlock()
	}
	out := map[string]string{}
	for id := range ids {
		if p := sockPath(s.state, id); p != "" {
			out[p] = id
		}
	}
	return out
}

// recordUseLocked: 세션별 RSS를 1시간 쌓는다. 사라진 세션 기록은 버린다.
func (h *health) recordUseLocked(now time.Time, use []sessUse) {
	if h.useHis == nil {
		h.useHis = map[string][]useAt{}
	}
	seen := map[string]bool{}
	for _, u := range use {
		seen[u.ID] = true
		l := append(h.useHis[u.ID], useAt{now, u.RSSMB})
		if len(l) > healthKeep {
			l = l[len(l)-healthKeep:]
		}
		h.useHis[u.ID] = l
	}
	for id := range h.useHis {
		if !seen[id] {
			delete(h.useHis, id)
		}
	}
}

// growOf: 10분 사이 늘어난 MB와 최근 10분 기록. 5분 넘게 잰 뒤에만 grow를 준다.
func growOf(l []useAt, now time.Time) (*int64, []int64) {
	if len(l) == 0 {
		return nil, nil
	}
	var spark []int64
	base := -1
	for i, a := range l {
		if now.Sub(a.At) <= 10*time.Minute+healthEvery/2 {
			if base < 0 {
				base = i
			}
			spark = append(spark, a.MB)
		}
	}
	if base < 0 {
		return nil, nil
	}
	if now.Sub(l[base].At) < 5*time.Minute {
		return nil, spark
	}
	g := l[len(l)-1].MB - l[base].MB
	return &g, spark
}

func (h *health) loop() {
	h.tick(time.Now())
	t := time.NewTicker(healthEvery)
	defer t.Stop()
	for now := range t.C {
		h.tick(now)
	}
}

// tick: 한 번 재고, 판정하고, 필요하면 알린다.
func (h *health) tick(now time.Time) {
	x := h.probe()
	x.At = now
	live := h.socks()
	use := sessionUse(x.Procs, live)
	var known map[string]string
	if h.known != nil {
		known = h.known()
	}
	rail := railpunchUse(x.Procs, h.self, h.exe, live, known, use)
	x.Procs = nil

	h.mu.Lock()
	h.hist = append(h.hist, x)
	if len(h.hist) > healthKeep {
		h.hist = h.hist[len(h.hist)-healthKeep:]
	}
	// 부하: 최근 5분 표본이 모두 문턱 위일 때만 높다
	loadHigh := false
	if x.HasLoad && x.Cores > 0 {
		var span time.Duration
		all := true
		for i := len(h.hist) - 1; i >= 0; i-- {
			y := h.hist[i]
			if now.Sub(y.At) > healthLoadFor {
				break
			}
			if !y.HasLoad || y.Load1/float64(max(y.Cores, 1)) < h.cfg.LoadWarn {
				all = false
				break
			}
			span = now.Sub(y.At)
		}
		loadHigh = all && span >= healthLoadFor-healthEvery
	}
	ms := evaluate(h.cfg, x, loadHigh)
	h.last, h.use, h.rail = ms, use, rail
	h.recordUseLocked(now, use)

	var up, rec []metricState
	for _, m := range ms {
		mm := h.mem[m.Name]
		if mm == nil {
			mm = &metricMem{state: stOK}
			h.mem[m.Name] = mm
		}
		mm.text = m.Text
		if m.State != mm.pending {
			mm.pending = m.State
			continue // 한 번만 나온 판정은 아직 굳히지 않는다
		}
		if m.State == mm.state {
			continue
		}
		prev := mm.state
		mm.state = m.State
		switch {
		case stRank(m.State) > stRank(prev):
			if stRank(m.State) > mm.sentRank || now.Sub(mm.sentAt) >= healthResend {
				up = append(up, m)
				mm.sentAt, mm.sentRank, mm.alerted = now, stRank(m.State), true
			}
		case m.State == stOK && mm.alerted:
			if *h.cfg.Recover {
				rec = append(rec, m)
			}
			mm.alerted = false // sentRank·sentAt은 남겨 1시간 안에 같은 경고를 다시 보내지 않는다
		}
	}
	h.mu.Unlock()

	if len(up) > 0 {
		h.send(pushMsg{Title: "Mac · 상태 확인 필요", Body: healthBody(up, use), Tag: "health", Kind: "health"})
	}
	if len(rec) > 0 {
		h.send(pushMsg{Title: "Mac · 회복", Body: healthBody(rec, nil), Tag: "health", Kind: "health"})
	}
}

// healthBody: "메모리 압박 위험 · 스왑 96% · 큰 세션 R-03 2.1GB, R-07 0.9GB". 조각마다 번역된다(trParts).
func healthBody(ms []metricState, use []sessUse) string {
	var parts []string
	for _, m := range ms {
		parts = append(parts, m.Text)
	}
	var big []string
	for i, u := range use {
		if i == 3 {
			break
		}
		big = append(big, fmt.Sprintf("%s %.1fGB", u.Ticket, float64(u.RSSMB)/1024))
	}
	if len(big) > 0 {
		parts = append(parts, "큰 세션 "+strings.Join(big, ", "))
	}
	return strings.Join(parts, " · ")
}

// GET /api/system: 지금 상태와 최근 1시간 기록. 데이터 채널로도 같다.
func (s *Server) systemStatus(w http.ResponseWriter, r *http.Request) {
	h := s.health
	if h == nil {
		http.Error(w, "건강 측정이 꺼져 있습니다", 503)
		return
	}
	h.mu.Lock()
	snap := h.snapshotLocked()
	now := time.Now()
	use := make([]sessUse, len(h.use))
	copy(use, h.use)
	for i := range use {
		use[i].GrowMB, use[i].Spark = growOf(h.useHis[use[i].ID], now)
	}
	rail := h.rail
	rail.Orphans = append([]orphanUse{}, h.rail.Orphans...)
	h.mu.Unlock()
	// 1.2.1 서버 상태 화면: 세션 이름·상태, 추이, Railpunch 자신. 사람 화면(이 Mac·짝 휴대폰)에만 싣는다(marks.go 허용 목록과 같은 판정).
	if ok, _ := s.screenActor(r, false); ok {
		for i := range use {
			if sess := s.get(use[i].ID); sess != nil {
				sn := sess.snapshot()
				_, title := ticketOf(&sn)
				use[i].Agent, use[i].Project, use[i].Title, use[i].State = sn.Agent, sn.Project, clip(title, 120), sn.State
			}
		}
		snap["sessions"] = use
		snap["railpunch"] = rail
		// ⑨ 위키 열쇠 키체인: 거부·기다림·오류일 때만 한 줄(메뉴바·웹이 그대로 보인다)
		if t := s.tools.view(s); t != nil { // 첫 실행 설치 도우미: claude·codex·git 찾음/없음(setup_install.go)
			snap["tools"] = t
		}
		if o := s.decideGateOff(); o != nil { // 중대 결정 관문 꺼짐: 서버 상태 화면에 띠(decide_switch.go)
			snap["decideOff"] = map[string]any{"at": o.At}
		}
		if st, msg := wikiKeyState(); st != "" {
			snap["wikiKey"] = map[string]string{"state": st, "msg": msg}
		}
		// ⑦ 휴대폰 두 Mac 한 목록: 사람 화면 휴대폰에게만 그 기기 단추 값(이 Mac 화면은 늘 됨이라 싣지 않음, peer_phone.go)
		if dev, isDev := strings.CutPrefix(actorOf(r), "device:"); isDev && s.multiMac() && s.rtc != nil {
			snap["viaMacs"] = s.rtc.viaMacsOn(dev)
		}
	}
	snap["features"] = s.features() // 화면이 감춘 기능을 그리지 않게(여러 Mac 감춤 스위치)
	writeJSON(w, snap)
}

func (h *health) snapshotLocked() map[string]any {
	state := stOK
	metrics := map[string]any{}
	var disks []map[string]any
	var cur sysSample
	if len(h.hist) > 0 {
		cur = h.hist[len(h.hist)-1]
	}
	for _, m := range h.last {
		st := stOK
		if mm := h.mem[m.Name]; mm != nil {
			st = mm.state
		}
		if stRank(st) > stRank(state) {
			state = st
		}
		switch {
		case m.Name == "memPressure":
			metrics["memPressure"] = map[string]any{"v": cur.MemPressure, "state": st, "totalMB": cur.MemTotal >> 20}
		case m.Name == "swap":
			metrics["swap"] = map[string]any{"used": cur.SwapUsed, "total": cur.SwapTotal, "state": st}
		case strings.HasPrefix(m.Name, "disk:"):
			for _, d := range cur.Disks {
				if "disk:"+d.Path == m.Name {
					disks = append(disks, map[string]any{"path": d.Path, "freeGB": round1(gb(d.Free)), "pct": round1(float64(d.Free) * 100 / float64(d.Total)), "state": st})
				}
			}
		case m.Name == "load":
			metrics["load"] = map[string]any{"v": round1(cur.Load1), "cores": cur.Cores, "state": st}
		case m.Name == "battery":
			metrics["battery"] = map[string]any{"pct": cur.Batt.Pct, "charging": cur.Batt.Charging, "onAC": cur.Batt.OnAC, "state": st}
		}
	}
	if disks != nil {
		metrics["disk"] = disks
	}
	hist := make([]map[string]any, 0, len(h.hist))
	for _, y := range h.hist {
		e := map[string]any{"at": y.At, "memPressure": y.MemPressure}
		if y.HasSwap && y.SwapTotal > 0 {
			e["swapPct"] = round1(float64(y.SwapUsed) * 100 / float64(y.SwapTotal))
		}
		if y.HasLoad {
			e["load"] = round1(y.Load1)
		}
		hist = append(hist, e)
	}
	use := h.use
	if use == nil {
		use = []sessUse{}
	}
	return map[string]any{"at": cur.At, "state": state, "metrics": metrics, "sessions": use, "history": hist, "edge": h.edgeNow()} // edge: 안내 서버 연결(edge.go, 1.0.5)
}

func (h *health) edgeNow() *edgeLink {
	if h.edge == nil {
		return nil
	}
	return h.edge()
}

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }
