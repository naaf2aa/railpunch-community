package main

// 안내 서버(Cloudflare Workers, edge/)에 밖으로 웹소켓 하나를 열어 두고, 휴대폰의 짝 맺기·연결 요청을 받아 처리한다.
// Tunnel 없이도 휴대폰이 Mac을 찾게 하는 길이다. 실제 데이터는 이 길이 아니라 WebRTC로 직접 오간다.
//
//   - 설정: <상태 폴더>/edge.json {"url": "wss://…/mac/connect", "perMac": true}. 파일이 없으면 배포판은 기본값(defaultEdgeURL, perMac),
//     개발판은 끈다(12/7 S45). 배포판에서 끄려면 {"url": ""}.
//   - Mac임을 증명: 기기 열쇠로 "railpunch-mac\n<시각>"에 서명해 주소에 붙인다. 안내 서버는 공개 열쇠로 확인한다.
//   - 받는 요청: {"id":1,"path":"/api/rtc/offer","body":"…"} → 답: {"id":1,"status":200,"body":"…","type":"…"}
//   - 넘겨받는 경로는 짝 맺기·연결 셋뿐이다(나머지 API는 WebRTC 채널 안에서만).
//   - Mac마다 나누기(12/6 S36 1단계, 설계 문서): edge.json에 "perMac": true면
//     /mac/connect?mac=<Mac id>&pub=<SPKI>로 열고, 안내 서버 DO가 보낸 nonce에 서명한다(도전·응답, 재전송 막기).
//     Mac id = base32(소문자, 채움 없음)(SHA-256(SPKI) 앞 16바이트). 휴대폰은 macPub으로 같은 값을 계산할 수 있다.
//     perMac이 없으면 옛 길(ts 서명, 안내 서버의 Mac 하나) 그대로.

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

var edgePaths = map[string]bool{"/api/rtc/pair": true, "/api/rtc/offer": true, "/api/rtc/ice": true, "/api/rtc/activity": true}

// defaultEdgeURL: 배포판이 edge.json 없이 붙는 안내 서버(Mac마다 길). 12/7 S45b: workers.dev 대신 app.railpun.ch
// (custom domain, Access 없음 — 업그레이드 101·도전 메시지 확인). Worker 이름·계정이 바뀌어도 그대로 쓸 수 있다.
const defaultEdgeURL = "wss://app.railpun.ch/mac/connect"

type edgeConfig struct {
	URL    string
	PerMac bool `json:"perMac"`
}

// loadEdgeConfig: edge.json이 있으면 그대로(깨졌으면 끔), 없으면 배포판만 기본값.
func loadEdgeConfig(state, edition string) edgeConfig {
	var cfg edgeConfig
	b, err := os.ReadFile(filepath.Join(state, "edge.json"))
	if errors.Is(err, os.ErrNotExist) {
		if edition == "release" {
			return edgeConfig{URL: defaultEdgeURL, PerMac: true}
		}
		return cfg
	}
	if err != nil || json.Unmarshal(b, &cfg) != nil {
		log.Printf("edge.json을 읽지 못해 안내 서버에 붙지 않습니다: %v", err)
		return edgeConfig{}
	}
	return cfg
}

func (s *Server) edgeLoop() {
	cfg := loadEdgeConfig(s.state, s.edition)
	if cfg.URL == "" || s.rtc == nil {
		return
	}
	s.rtc.perMac.Store(cfg.PerMac)
	s.edgeRun(context.Background(), cfg.URL, cfg.PerMac)
}

// edgeRun: 붙고, 끊기면 기다렸다 다시 붙는다. 기다리는 중에도 당기기(kickEdge: 라이선스·짝 요청, 주소 바뀜)가 오면 바로 다시.
func (s *Server) edgeRun(stop context.Context, raw string, perMac bool) {
	s.rtc.linkSet(func(l *edgeLink) { l.Configured = true })
	go s.rtc.edgeNetWatch(stop, edgeNetEvery, edgeAddrsNow)
	wait := time.Second
	for stop.Err() == nil {
		t0 := time.Now()
		err := s.edgeOnce(raw, perMac)
		if time.Since(t0) > time.Minute {
			wait = time.Second // 오래 붙어 있었으면 바로 다시
		}
		d := wait
		now := time.Now()
		if code := s.rtc.linkDown(err, now); code == 4003 || code == 4029 {
			d = edgeRefusedWait // 안내 서버가 거절했다: 금방 다시 해도 같은 답이라 천천히(요청이 오면 당김)
		}
		s.rtc.linkSet(func(l *edgeLink) { l.RetryAt = now.Add(d).Truncate(time.Second) })
		log.Printf("안내 서버 연결 끊김: %v (%s 뒤 다시)", err, d)
		select {
		case <-time.After(d):
		case why := <-s.rtc.box().kick:
			log.Printf("안내 서버 다시 붙기를 당김: %s", why)
		case <-stop.Done():
			return
		}
		wait = min(wait*2, 30*time.Second)
	}
}

// ── 다시 붙기 당기기(1.0.5): 라이선스·짝 요청이 왔는데 기다리는 중이면, 또는 이 Mac의 네트워크 주소가 바뀌면 ──

func (r *RTC) kickEdge(why string) {
	select {
	case r.box().kick <- why:
	default:
	}
}

var ( // 시험은 바꿔 끼운다
	edgeWindow      = time.Minute      // 다시 연결 창
	edgeWindowGrace = 10 * time.Second // 창이 끝난 뒤 이만큼은 최종 오류를 그대로(웹이 멈출 틈), 그 뒤 요청은 새 창
	edgePollEvery   = 2 * time.Second  // 짝 번호가 기다리는 동안 당기는 간격(웹 다시 시도와 같음)
	edgeNetEvery    = 3 * time.Second
	edgeAddrsNow    = localAddrs
)

// ── 1분 다시 연결 창(1.0.5, 사용자 결정 12/8): 라이선스·짝 요청이 왔는데 끊겨 있으면 창을 열고 바로 당긴다.
// HTTP 요청은 붙잡지 않고 즉시 503 {code:"reconnecting", retryIn, until}. 웹이 2초마다 다시 시도하며 진행을 그리고,
// 요청마다 다시 당긴다. 1분이 지나거나 안내 서버가 거절(4003·4029)하면 최종 오류(이유 포함). 붙으면 창은 닫힌다.

// edgeReconnecting: 창 안의 답(503).
type edgeReconnecting struct {
	RetryIn int // 창이 끝날 때까지 남은 초(진행 표시 N초)
	Until   time.Time
}

func (e *edgeReconnecting) Error() string {
	return fmt.Sprintf("안내 서버에 다시 연결하는 중입니다(%d초). 잠시만 기다려 주세요", e.RetryIn)
}

func ceilSec(d time.Duration) int {
	n := int((d + time.Second - 1) / time.Second)
	if n < 1 {
		n = 1
	}
	return n
}

// edgeOpenWindow: 끊겨 있으면 창을 연다(이미 열려 있으면 그대로, 끝난 지 edgeWindowGrace가 지났으면 새로).
// 돌려주는 값: 창 안이고 아직 판정이 나지 않았으면 until, 최종(창 끝·거절)이면 final=true.
func (r *RTC) edgeOpenWindow(now time.Time) (until time.Time, final bool) {
	b := r.box()
	b.mu.Lock()
	defer b.mu.Unlock()
	l := &b.v
	if l.winUntil.IsZero() || now.After(l.winUntil.Add(edgeWindowGrace)) {
		l.winStart, l.winUntil = now, now.Add(edgeWindow).Truncate(time.Second)
	}
	if l.Refused && l.downAt.After(l.winStart) { // 창을 연 뒤 다시 해 봤는데도 거절
		return l.winUntil, true
	}
	return l.winUntil, !now.Before(l.winUntil)
}

// edgeReady: 사람이 누른 라이선스 요청 앞에서 부른다. 붙어 있으면 nil, 창 안이면 *edgeReconnecting, 최종이면 이유를 담은 오류.
func (s *Server) edgeReady(now time.Time) error {
	if s.rtc == nil || s.rtc.edgeCall.Load() != nil {
		return nil
	}
	if s.rtc.edgeStatus() == nil {
		return s.rtc.edgeOfflineErr(now) // 안내 서버를 쓰지 않는 설정
	}
	until, final := s.rtc.edgeOpenWindow(now)
	if final {
		return s.rtc.edgeOfflineErr(now)
	}
	s.rtc.kickEdge("요청이 기다림")
	return &edgeReconnecting{RetryIn: ceilSec(until.Sub(now)), Until: until}
}

// edgeSendCode: 짝 번호를 안내 서버에 알린다. 끊겨 있으면 같은 1분 창을 열고 2초마다 당기며(/api/system edge.reconnecting으로 보임),
// 창이 끝나도 번호가 살아 있는 동안은 보통 다시 붙기를 기다렸다 알린다.
func (r *RTC) edgeSendCode(short string, exp time.Time) {
	var lastKick, until time.Time
	for now := time.Now(); now.Before(exp); now = time.Now() {
		if f := r.edgeCode.Load(); f != nil {
			(*f)(short, exp)
			return
		}
		if r.edgeStatus() == nil {
			return // 안내 서버를 쓰지 않음(개발판 기본)
		}
		if lastKick.IsZero() { // 창은 처음 한 번만 연다(이미 열려 있으면 그 창)
			until, _ = r.edgeOpenWindow(now)
			r.kickEdge("짝 번호")
			lastKick = now
		} else if now.Before(until) && now.Sub(lastKick) >= edgePollEvery { // 창 안에서만 2초마다 당긴다
			r.kickEdge("짝 번호")
			lastKick = now
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// edgeNetWatch: 몇 초마다 이 Mac의 주소 목록을 비교해, 바뀌면(와이파이 바꿈·잠자기 뒤) 기다리지 않고 바로 다시 붙는다.
// 메뉴바 앱 신호에 기대지 않아 Windows·Linux에서도 같다.
func (r *RTC) edgeNetWatch(stop context.Context, every time.Duration, addrsNow func() string) {
	last := addrsNow()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop.Done():
			return
		case <-t.C:
		}
		now := addrsNow()
		if now == last {
			continue
		}
		last = now
		if c := r.box().cur.Load(); c != nil {
			(*c)() // 붙어 있던 길을 끊는다(새 주소로 다시)
		}
		r.kickEdge("네트워크 주소 바뀜")
	}
}

// localAddrs: 켜진 인터페이스의 주소(루프백·링크 로컬 빼고)를 정렬해 한 줄로.
func localAddrs() string {
	ifs, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var out []string
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() || ipn.IP.IsLoopback() {
				continue
			}
			out = append(out, ipn.IP.String())
		}
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// ── 안내 서버 연결 상태(1.0.5): 안내 서버가 닫은 코드·이유를 기억해 /api/system edge와 라이선스 오류에 싣는다 ──
// 안내 서버(edge/src/index.ts)가 닫는 코드: 4000 새 연결로 바뀜, 4003 Mac 서명이 맞지 않음, 4008 서명 시간 지남,
// 4029 오늘 이 접속지에서 새 Mac을 더 등록할 수 없음. 그 밖의 끊김(인터넷·DNS·시간 초과)은 code 0.

type edgeLink struct {
	Configured   bool      `json:"configured"`             // 안내 서버를 쓰는 설정인가(개발판 기본은 꺼짐)
	Connected    bool      `json:"connected"`              // 지금 붙어 있나(Mac마다 길은 서명 확인까지 끝난 뒤)
	Code         int       `json:"code,omitempty"`         // 마지막 끊김의 웹소켓 닫힘 코드(4000~4999만, 그 밖은 0)
	Reason       string    `json:"reason,omitempty"`       // 안내 서버가 보낸 닫힘 이유 원문
	Message      string    `json:"message,omitempty"`      // 화면에 보일 문장(4029는 고정 문구, 그 밖은 이유 그대로). 웹은 code로 화면 언어 문구를 먼저 고른다
	Detail       string    `json:"detail,omitempty"`       // 닫힘 코드가 없는 끊김의 오류 글(120자)
	Since        time.Time `json:"since,omitempty"`        // 지금 상태(붙음·끊김)가 된 때
	Refused      bool      `json:"refused,omitempty"`      // 안내 서버가 거절함(4003·4029): 다시 시도해도 같을 가능성이 큼
	RetryAt      time.Time `json:"retryAt,omitempty"`      // 끊겨 있을 때 다음 시도 예정(요청이 오거나 주소가 바뀌면 당김)
	Reconnecting bool      `json:"reconnecting,omitempty"` // 1분 다시 연결 창 안(라이선스·짝 요청이 열었음). 화면은 「다시 연결하는 중… N초」
	RetryIn      int       `json:"retryIn,omitempty"`      // 창이 끝날 때까지 남은 초
	Until        time.Time `json:"until,omitempty"`        // 창이 끝나는 때

	winStart, winUntil time.Time // 창(edgeOpenWindow)
	downAt             time.Time // 마지막으로 끊긴 때(같은 이유로 거듭 끊겨도 매번 바뀜)
}

const edgeMsg4029 = "오늘 이 인터넷 연결에서 새 Mac을 너무 많이 등록했습니다. 내일 다시 시도하거나 support@railpun.ch로 알려 주세요"

var edgeRefusedWait = 5 * time.Minute

// edgeBox: RTC(서버)마다 안내 서버 연결 상태·당기기 신호·지금 연결 끊기. rtc.go를 고치지 않으려고 여기서 RTC를 열쇠로 둔다.
type edgeBox struct {
	mu   sync.Mutex
	v    edgeLink
	kick chan string
	cur  atomic.Pointer[context.CancelFunc] // 지금 연결을 끊는 함수(주소가 바뀌면 옛 길은 죽었을 수 있어 바로 새로 붙는다)
}

var edgeBoxes sync.Map // *RTC → *edgeBox

func (r *RTC) box() *edgeBox {
	if v, ok := edgeBoxes.Load(r); ok {
		return v.(*edgeBox)
	}
	v, _ := edgeBoxes.LoadOrStore(r, &edgeBox{kick: make(chan string, 1)})
	return v.(*edgeBox)
}

func (r *RTC) linkSet(f func(*edgeLink)) {
	b := r.box()
	b.mu.Lock()
	defer b.mu.Unlock()
	f(&b.v)
}

// edgeLinkUp: 붙음(마지막 끊김 이유는 지운다).
func (r *RTC) linkUp(now time.Time) {
	r.linkSet(func(l *edgeLink) { *l = edgeLink{Configured: true, Connected: true, Since: now} })
}

// edgeLinkDown: 끊김을 기록하고 닫힘 코드(없으면 0)를 돌려준다.
func (r *RTC) linkDown(err error, now time.Time) int {
	n := edgeLink{Configured: true, Since: now}
	var ce websocket.CloseError
	if errors.As(err, &ce) && ce.Code >= 4000 && ce.Code <= 4999 {
		n.Code, n.Reason = int(ce.Code), clip(ce.Reason, 120)
		n.Message = n.Reason
		if n.Code == 4029 {
			n.Message = edgeMsg4029
		}
		n.Refused = n.Code == 4003 || n.Code == 4029
	} else if err != nil {
		n.Detail = clip(err.Error(), 120)
	}
	n.downAt = now
	r.linkSet(func(l *edgeLink) {
		if !l.Connected && l.Code == n.Code && l.Reason == n.Reason && !l.Since.IsZero() {
			n.Since = l.Since // 같은 이유로 계속 끊겨 있으면 처음 끊긴 때를 그대로
		}
		n.winStart, n.winUntil = l.winStart, l.winUntil // 창은 붙을 때까지 이어진다
		*l = n
	})
	return n.Code
}

// edgeStatus: /api/system의 edge 칸. 안내 서버를 쓰지 않으면 nil.
func (r *RTC) edgeStatus() *edgeLink {
	if r == nil {
		return nil
	}
	b := r.box()
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.v.Configured {
		return nil
	}
	v := b.v
	if now := time.Now(); !v.Connected && now.Before(v.winUntil) && !(v.Refused && v.downAt.After(v.winStart)) {
		v.Reconnecting, v.RetryIn, v.Until = true, ceilSec(v.winUntil.Sub(now)), v.winUntil
	}
	return &v
}

// edgeOfflineErr: 안내 서버에 붙어 있지 않을 때의 오류.
//   - 안내 서버가 닫은 이유(4029·4003 등)가 있으면 그 문장
//   - 다시 붙기를 기다리는 중이면 「다시 연결하는 중입니다(N초 뒤)」
//   - 안내 서버를 쓰지 않는 설정이면 옛 문구
func (r *RTC) edgeOfflineErr(now time.Time) error {
	l := r.edgeStatus()
	switch {
	case l != nil && l.Message != "":
		return &edgeOfflineError{msg: "안내 서버가 연결을 받지 않았습니다: " + l.Message, Code: l.Code, Reason: l.Reason}
	case l != nil:
		return &edgeOfflineError{msg: fmt.Sprintf("안내 서버에 다시 연결하는 중입니다(%d초 뒤). 잠시 뒤 다시 눌러 주세요", ceilSec(l.RetryAt.Sub(now)))}
	}
	return &edgeOfflineError{msg: "안내 서버에 붙어 있지 않습니다. 인터넷 연결을 확인해 주세요"}
}

// edgeOfflineError: 최종 오류. licenseFail이 400 {code:"offline", edgeCode?, reason?}로 싣는다.
type edgeOfflineError struct {
	msg    string
	Code   int
	Reason string
}

func (e *edgeOfflineError) Error() string { return e.msg }

func (s *Server) edgeOnce(raw string, perMac bool) error {
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	q := u.Query()
	id := macID(s.rtc.pubB64)
	if perMac {
		q.Set("mac", id)
		q.Set("pub", s.rtc.pubB64)
	} else {
		q.Set("ts", ts)
		q.Set("sig", s.rtc.sign("railpunch-mac\n"+ts))
	}
	u.RawQuery = q.Encode()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.rtc.box().cur.Store(&cancel)
	defer s.rtc.box().cur.CompareAndSwap(&cancel, nil)
	dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
	c, _, err := websocket.Dial(dctx, u.String(), nil)
	dcancel()
	if err != nil {
		return err
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 17)
	// Mac마다 연결: TURN 자격 요청 답을 기다리는 곳(rid → 답)
	writing := make(chan struct{}, 1)
	writeWithin := func(parent context.Context, b []byte) error {
		wctx, wc := context.WithTimeout(parent, 5*time.Second)
		defer wc()
		select {
		case writing <- struct{}{}:
			defer func() { <-writing }()
		case <-wctx.Done():
			return wctx.Err()
		}
		return c.Write(wctx, websocket.MessageText, b)
	}
	write := func(b []byte) error { return writeWithin(ctx, b) }
	var pmu sync.Mutex
	waits := map[int64]chan []byte{}
	var rid atomic.Int64
	if perMac {
		ok, err := edgeAuth(ctx, c, id, s.rtc.sign)
		if err != nil {
			return err
		}
		var hello struct {
			Trial struct{ Start, Days int64 } `json:"trial"`
			Plan  *edgePlan                   `json:"plan"`
		}
		_ = json.Unmarshal(ok, &hello)
		if hello.Plan != nil {
			s.rtc.relay.setPlan(*hello.Plan)
		}
		log.Printf("안내 서버에 붙음: %s (Mac %s, 체험 시작 %s)", u.Host, id, time.UnixMilli(hello.Trial.Start).Format("2006-01-02"))
		s.rtc.linkUp(time.Now())
		// call: 안내 서버에 묻고 rid가 같은 답을 기다린다(TURN 자격, 라이선스)
		call := func(msg map[string]any) ([]byte, error) {
			n := rid.Add(1)
			ch := make(chan []byte, 1)
			pmu.Lock()
			waits[n] = ch
			pmu.Unlock()
			defer func() { pmu.Lock(); delete(waits, n); pmu.Unlock() }()
			msg["rid"] = n
			b, _ := json.Marshal(msg)
			// 안내 서버의 전달 제한은 10초다. 상태 확인과 자격 발급 뒤에도 직접 연결 후보를 모을 시간을 남긴다.
			budget := 10 * time.Second
			if msg["op"] == "relay-sync" || msg["t"] == "turn" {
				budget = 3 * time.Second
			}
			callCtx, cancel := context.WithTimeout(ctx, budget)
			defer cancel()
			if err := writeWithin(callCtx, b); err != nil {
				return nil, err
			}
			select {
			case data := <-ch:
				return data, nil
			case <-callCtx.Done():
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, errors.New("안내 서버 답 없음")
			}
		}
		s.rtc.edgeCall.Store(&call)
		defer s.rtc.edgeCall.CompareAndSwap(&call, nil)
		fetch := func() ([]iceServer, time.Duration, error) {
			data, err := call(map[string]any{"t": "turn"})
			if err != nil {
				return nil, 0, err
			}
			var r struct {
				ICEServers []iceServer `json:"iceServers"`
				TTL        int64       `json:"ttl"`
				Error      string      `json:"error"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return nil, 0, err
			}
			if r.Error == "" && len(r.ICEServers) == 0 && r.TTL == 0 {
				return nil, 0, nil
			}
			if r.Error != "" || len(r.ICEServers) == 0 {
				return nil, 0, fmt.Errorf("%s", clip(r.Error, 120))
			}
			ttl := time.Duration(r.TTL) * time.Second
			if ttl <= 0 || ttl > 24*time.Hour {
				return nil, 0, fmt.Errorf("TURN 자격 시간 오류")
			}
			return r.ICEServers, ttl, nil
		}
		s.rtc.turn.edge.Store(&fetch)
		defer s.rtc.turn.edge.CompareAndSwap(&fetch, nil)
		code := func(c string, exp time.Time) {
			b, _ := json.Marshal(map[string]any{"t": "code", "code": c, "exp": exp.UnixMilli()})
			if err := write(b); err != nil {
				log.Printf("짝 번호를 안내 서버에 알리지 못함: %v", err)
			}
		}
		s.rtc.edgeCode.Store(&code)
		defer s.rtc.edgeCode.CompareAndSwap(&code, nil)
		go s.rtc.relay.usageLoop(ctx, func(n int64) error {
			switch s.rtc.relay.planNow().Tier {
			case "paid", "exhausted", "free", "unavailable":
				return nil // 공식 중계는 Cloudflare 통계, 개인 TURN은 집계하지 않는다.
			}
			b, _ := json.Marshal(map[string]any{"t": "usage", "relay": n})
			return write(b)
		})
	} else {
		log.Printf("안내 서버에 붙음: %s", u.Host)
		s.rtc.linkUp(time.Now())
	}
	go func() { // 30초마다 살아 있음 알리기(안내 서버가 깨어나지 않고 바로 답한다)
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if write([]byte("ping")) != nil {
					cancel()
					return
				}
			}
		}
	}()
	var last atomic.Int64 // 마지막으로 받은 시각(감시 고루틴과 같이 읽어 atomic, 12/7 race 고침)
	last.Store(time.Now().UnixNano())
	go func() { // 답(pong)이 90초 넘게 없으면 끊긴 것으로 본다
		for ctx.Err() == nil {
			time.Sleep(10 * time.Second)
			if time.Since(time.Unix(0, last.Load())) > 90*time.Second {
				cancel()
				c.CloseNow()
			}
		}
	}()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return err
		}
		last.Store(time.Now().UnixNano())
		if string(data) == "pong" {
			continue
		}
		if perMac && len(data) > 0 && data[0] == '{' {
			var t struct {
				T   string `json:"t"`
				RID int64  `json:"rid"`
			}
			if json.Unmarshal(data, &t) == nil && t.T != "" {
				switch t.T {
				case "turn", "license", "push":
					pmu.Lock()
					ch := waits[t.RID]
					pmu.Unlock()
					if ch != nil {
						select {
						case ch <- data:
						default:
						}
					}
				case "plan":
					var p edgePlan
					if json.Unmarshal(data, &p) == nil {
						s.rtc.relay.setPlan(p)
					}
				}
				continue
			}
		}
		var m struct {
			ID     int64  `json:"id"`
			Path   string `json:"path"`
			Body   string `json:"body"`
			IP     string `json:"ip"`
			Origin string `json:"origin"` // 안내 서버가 확인한 화면 주소(옛 안내 서버는 보내지 않음)
		}
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		go func() {
			status, body, typ := 403, "이 경로는 쓸 수 없습니다", "text/plain; charset=utf-8"
			if edgePaths[m.Path] {
				req := httptest.NewRequest("POST", m.Path, strings.NewReader(m.Body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", appOrigin) // 안내 서버가 출처를 이미 확인했다
				if s.origins[m.Origin] {
					req.Header.Set("X-Railpunch-Origin", m.Origin) // 짝 맺은 주소 기록용(rtc.go pairOrigin)
				}
				req.Header.Set("X-Railpunch-Client-Ip", m.IP) // 짝 번호 잠금을 접속지마다 하려고
				rec := httptest.NewRecorder()
				s.mux.ServeHTTP(rec, req)
				status, body, typ = rec.Code, rec.Body.String(), rec.Header().Get("Content-Type")
			}
			out, _ := json.Marshal(map[string]any{"id": m.ID, "status": status, "body": body, "type": typ})
			_ = write(out)
		}()
	}
}

// macID: Mac id = base32 소문자·채움 없음(SHA-256(SPKI) 앞 16바이트), 26자. 안내 서버(edge/src/index.ts macId)와 같은 계산.
func macID(pubB64 string) string {
	spki, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(spki) == 0 {
		return ""
	}
	h := sha256.Sum256(spki)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h[:16]))
}

// edgeAuth: 도전·응답. 안내 서버가 {"t":"challenge","n":"…"}를 보내면 "railpunch-mac2\n<id>\n<n>"에 서명해 {"t":"auth","sig"}로 답하고
// {"t":"ok"}를 기다린다(10초). nonce는 연결마다 새것이라 옛 서명을 다시 보내도 쓸 수 없다.
func edgeAuth(ctx context.Context, c *websocket.Conn, id string, sign func(string) string) ([]byte, error) {
	actx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var m struct{ T, N string }
	_, data, err := c.Read(actx)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(data, &m) != nil || m.T != "challenge" || len(m.N) < 32 || len(m.N) > 128 {
		return nil, errors.New("안내 서버 도전이 아님")
	}
	out, _ := json.Marshal(map[string]string{"t": "auth", "sig": sign("railpunch-mac2\n" + id + "\n" + m.N)})
	if err := c.Write(actx, websocket.MessageText, out); err != nil {
		return nil, err
	}
	_, data, err = c.Read(actx)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(data, &m) != nil || m.T != "ok" {
		return nil, fmt.Errorf("안내 서버가 Mac 서명을 받지 않음: %.80s", data)
	}
	return data, nil
}
