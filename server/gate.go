package main

// 1.3.0 ③ 관문: 휴대폰에서 원격지 SSH를 열기 전에, 사람이 그 휴대폰을 쥐고 있는지 Mac 서버가 직접 확인한다.
// 설계 문서(12/10 개발총괄 감사 통과 + 고칠 것 넷).
//
//   - 휴대폰 ↔ Mac 관문 메시지는 rp-pq1 E2E 채널 안 프레임 {"t":"gate",…}로만 오간다(rtc.go onMessage). 휴대폰용 HTTP 경로는 없다.
//   - 도전값 = nonce(32B) ‖ sha256("railpunch-gate1\n" + 기기 + "\n" + 종류 + "\n" + action). 2분, 한 번만(지우고 검사).
//     action·화면 문구는 서버(② remoteActionText)가 만든다. 응답을 확인할 때 다시 계산해 바뀌었으면 거부(gate-changed).
//   - 패스키(UV required) 기본, 6자리 PIN 대안(scrypt, 틀린 횟수 먼저 디스크에, 5번이면 그 기기 관문 전체 잠금, Mac에서만 풂).
//   - 통과하면 그 기기·그 종류·그 연결에만 15분 유지(메모리). 다시 붙음·짝 풀림·다시 짝·lock 프레임·Mac 「끝내기」면 끝.
//   - 등록 시작·지우기·잠금 풀기·약하게 하기는 Mac 화면(actorOf=="mac")만. 휴대폰은 PIN 대안 끄기(더 세게)만.
//   - ②는 gatePass(r, kind, action)만 부른다. nil은 Mac 화면 하나뿐이고 경유·hook·MCP·unknown은 모두 거부.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// gateEnabled: 토요일 감사·실기를 못 넘으면 false로 내보낸다(휴대폰 SSH 열기는 꺼짐, phone-ssh-off).
const gateEnabled = true

var (
	errGateOff      = errors.New("휴대폰 관문이 꺼져 있거나 이 기기에 등록이 없습니다")
	errGateRequired = errors.New("관문 통과가 필요합니다")
	errGateLocked   = fmt.Errorf("%w(PIN을 5번 틀려 잠겼습니다. Mac에서 풀어 주세요)", errGateRequired)
)

const (
	gateRPID       = "railpun.ch"
	gateChalTTL    = 2 * time.Minute
	gateMaxPending = 4 // 기기마다 살아 있는 도전값 수. 넘으면 새 begin을 거부(gate-busy, 밀어내기로 바꿔치기 막기)
	gateMaxCreds   = 8
	gateMaxDisplay = 600 // 화면 문구 글자 수
)

// gateOrigins: RP railpun.ch로 받는 origin. 지금 휴대폰 웹(app.railpun.ch)과 옛 railpun.ch 둘만.
var gateOrigins = []string{appOrigin, "https://railpun.ch"}

// gateKinds: 관문 종류. 값은 통과 뒤 유지 시간이고, 0이면 유지를 만들지 않는다(매번 새로).
//   - ssh-open: 늘 관문 대상(② 원격지 열기).
//   - input·answer: ⑦ 입력 관문. 프로젝트 PhoneGate가 켜졌을 때만 ⑦(phonegate.go)이 gatePass를 부른다.
//   - decide·gate-settings: 매번 새로. decide는 gateOnPass로 그 결정 하나만 허용한다(⑦ decide_wire.go).
//
// 여기 없는 종류는 관문 대상이 아니다(begin은 gate-off).
var gateKinds = map[string]time.Duration{
	"ssh-open":       15 * time.Minute,
	"input":          15 * time.Minute,
	"answer":         15 * time.Minute,
	"ssh-open-group": 0, // ② 그룹 모두 접속: 매번 새로, 한 번 쓰는 통과 표(gateOnceTTL)
	"decide":         0,
	"gate-settings":  0,
}

// gateOnceTTL: 유지 없는 종류가 통과하면 그 동작(action 해시) 하나에 한 번 쓰는 표를 이만큼 둔다.
// gatePass(r, kind, action)가 같은 기기·같은 연결·같은 action이면 한 번 지나가고 표를 지운다.
const gateOnceTTL = time.Minute

// gateOnPass: 종류별 「통과한 뒤 한 번」 갈고리. 통과 판정과 세대 확인을 마친 뒤 g.mu 밖에서 부른다.
// ⑦이 init에서 decide를 채운다(action 해시는 ⑦ 쪽에서 다시 본다).
// 부른 뒤에도 Mac 끝내기·정책·지우기·다시 붙음·다시 짝이 끼어들 수 있으므로(⑥ 감사), 허용 직전에 다시 확인한다:
//   - 권장: 부르는 쪽 잠금 안에서 p.Still()(잠금 순서 「부르는 쪽 → g.mu」).
//   - 또는 p.Within(f): g.mu 안에서 f(순서 「g.mu → f」). 한 종류 안에서 두 순서를 섞지 않는다(교착).
var gateOnPass = map[string]func(s *Server, p gatePassed){}

// gatePassed: 갈고리에 넘기는 통과 정보.
type gatePassed struct {
	Device, Ref string
	Action      []byte
	g           *Gate
	c           *rtcConn
	stamp       uint64
	paired      time.Time
}

// Still: 지금도 통과가 유효한가(끝내기·정책·지우기·잠금·다시 붙음·다시 짝이 없었나).
func (p gatePassed) Still() bool {
	p.g.mu.Lock()
	defer p.g.mu.Unlock()
	return p.g.stillLocked(p.c, p.stamp, p.paired)
}

// Within: 유효할 때만 g.mu 안에서 f를 부르고 true. 확인과 허용 사이에 끝내기가 끼지 못한다.
func (p gatePassed) Within(f func()) bool {
	p.g.mu.Lock()
	defer p.g.mu.Unlock()
	if !p.g.stillLocked(p.c, p.stamp, p.paired) {
		return false
	}
	f()
	return true
}

// gateDescribers: 종류별 「ref → (화면 문구, action 바이트)」. ②가 init에서 ssh-open을 채운다(gate_wire.go).
var gateDescribers = map[string]func(*Server, string) (string, []byte, error){}

type gateChal struct {
	cid, device, kind, ref string
	action, challenge      []byte
	exp                    time.Time
	conn                   *rtcConn
	stamp                  uint64    // 만들 때의 기기 세대(gateStampLocked). 유지를 주기 직전에 다시 맞춰 본다
	paired                 time.Time // 만들 때의 짝 시각
}

type gateEnroll struct {
	eid, device, method, rpID, user string
	challenge                       []byte
	exp                             time.Time
	conn                            *rtcConn
	stamp                           uint64
	paired                          time.Time
}

type gateOnce struct {
	until  time.Time
	conn   *rtcConn
	paired time.Time
}

type gateHold struct {
	until  time.Time
	conn   *rtcConn
	paired time.Time
}

type Gate struct {
	s       *Server
	path    string
	mu      sync.Mutex
	st      gateFile
	broken  bool // gate.json을 못 읽음 → 관문 꺼짐(fail-closed), Mac에서 초기화
	chals   map[string]*gateChal
	enrolls map[string]*gateEnroll // eid →
	holds   map[string]map[string]gateHold
	once    map[string]map[string]gateOnce // 기기 → kind+"\x00"+action → 한 번 쓰는 통과 표
	pinMu   sync.Mutex                     // scrypt는 한 번에 하나
	// 세대: 끝내기·정책·지우기·잠금·lock마다 그 기기 값을 새로(seq 증가), 초기화면 resetAt.
	// 진행 중이던 답(검증·scrypt가 잠금 밖에서 도는 동안)이 끝난 뒤 유지·등록을 되살리지 못하게 한다(감사 R-17 ②③).
	seq        uint64
	gen        map[string]uint64
	resetAt    uint64
	now        func() time.Time
	testOrigin string // gatedebug 빌드에서만 값이 있다(gate_debug.go)
}

var gates sync.Map // *Server → *Gate (Server 구조체는 ② 파일 경계라 칸을 더하지 않는다)

func (s *Server) gate() *Gate {
	if g, ok := gates.Load(s); ok {
		return g.(*Gate)
	}
	g, _ := gates.LoadOrStore(s, newGate(s))
	return g.(*Gate)
}

func newGate(s *Server) *Gate {
	g := &Gate{s: s, chals: map[string]*gateChal{}, enrolls: map[string]*gateEnroll{}, holds: map[string]map[string]gateHold{}, once: map[string]map[string]gateOnce{}, gen: map[string]uint64{}, now: time.Now, testOrigin: gateTestOrigin()}
	if s.state == "" {
		g.broken = true
		g.st = gateFile{V: 1, Devices: map[string]*gateDev{}}
		return g
	}
	g.path = filepath.Join(s.state, "gate.json")
	st, err := loadGateFile(g.path)
	g.st = st
	if err != nil {
		g.broken = true
		log.Printf("관문: %s를 읽지 못함 → 휴대폰 관문 꺼짐(Mac 화면에서 초기화)", g.path)
	}
	if g.testOrigin != "" {
		log.Printf("관문: 시험 RP %s 받음(gatedebug 빌드)", g.testOrigin)
	}
	return g
}

func (g *Gate) saveLocked() error {
	if g.broken || g.path == "" {
		return errGateStore
	}
	b, err := json.MarshalIndent(g.st, "", "  ")
	if err != nil {
		return err
	}
	return gateWriteFile(g.path, b)
}

// ---------- RP·origin ----------

// gateTestOriginOK: 시험 worker origin은 https://<이름>.railpunch-edge.workers.dev 꼴만(경로·포트·사용자·질의 없음).
func gateTestOriginOK(v string) (string, bool) {
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" {
		return "", false
	}
	host := u.Hostname()
	label, ok := strings.CutSuffix(host, ".railpunch-edge.workers.dev")
	if !ok || label == "" || v != "https://"+host {
		return "", false
	}
	for _, c := range label {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return "", false
		}
	}
	return host, true
}

// originsFor: 그 RP로 받는 origin. 모르는 RP(시험 RP를 끈 빌드에서의 시험 자격 포함)는 nil → 검증 실패.
func (g *Gate) originsFor(rpID string) []string {
	if rpID == gateRPID {
		return gateOrigins
	}
	if host, ok := gateTestOriginOK(g.testOrigin); ok && rpID == host {
		return []string{g.testOrigin}
	}
	return nil
}

// ---------- 문구 검사 ----------

// gateTextOK: 화면 문구에 제어 문자·양방향 제어 문자(보이는 순서 바꾸기)가 없나. ②가 등록 때 막지만 한 번 더(감사 4).
func gateTextOK(s string) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > gateMaxDisplay {
		return false
	}
	for _, r := range s {
		switch {
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return false
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c:
			return false
		}
	}
	return true
}

func gateChallenge(nonce []byte, device, kind string, action []byte) []byte {
	h := sha256.New()
	h.Write([]byte("railpunch-gate1\n" + device + "\n" + kind + "\n"))
	h.Write(action)
	return h.Sum(append([]byte(nil), nonce...))
}

// gateActionNote: 감사 기록용 「remote=<id> h=<action 해시 앞 8B>」(②의 action = "ssh-open\0" + id + "\0" + sha256).
func gateActionNote(action []byte) string {
	sum := sha256.Sum256(action)
	parts := strings.SplitN(string(action), "\x00", 3)
	if len(parts) == 3 && len(parts[2]) >= 8 {
		return "remote=" + clip(parts[1], 64) + " h=" + hex.EncodeToString([]byte(parts[2][:8]))
	}
	return "h=" + hex.EncodeToString(sum[:8])
}

// ---------- 기기·유지 ----------

// devInfo: 짝 기기 기록과 지금 연결(rtc.mu). 잠금 순서는 g.mu → r.mu.
func (g *Gate) devInfo(device string) (rtcDevice, *rtcConn, bool) {
	r := g.s.rtc
	if r == nil {
		return rtcDevice{}, nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.device(device)
	if d == nil {
		return rtcDevice{}, nil, false
	}
	return *d, r.conns[device], true
}

// phoneOK: 관문을 쓸 수 있는 휴대폰 기기인가(승인됨, Mac 짝(⑦ 주인·일꾼)이 아님, 그 연결이 지금 연결).
func (g *Gate) phoneOK(c *rtcConn) (rtcDevice, bool) {
	if c == nil || c.closed.Load() || c.pq.Load() == nil {
		return rtcDevice{}, false
	}
	d, cur, ok := g.devInfo(c.device)
	if !ok || d.Pending || d.Kind == "mac" || cur != c {
		return rtcDevice{}, false
	}
	return d, true
}

func (g *Gate) holdValidLocked(device, kind string, now time.Time) (time.Time, bool) {
	h, ok := g.holds[device][kind]
	if !ok {
		return time.Time{}, false
	}
	d, cur, found := g.devInfo(device)
	if !now.Before(h.until) || !found || d.Pending || d.Kind == "mac" || !d.PairedAt.Equal(h.paired) || cur == nil || cur != h.conn || cur.closed.Load() {
		delete(g.holds[device], kind)
		return time.Time{}, false
	}
	return h.until, true
}

func (g *Gate) grantLocked(device, kind string, conn *rtcConn, now time.Time) time.Time {
	dur := gateKinds[kind]
	d, _, ok := g.devInfo(device)
	if dur <= 0 || !ok {
		return now
	}
	if g.holds[device] == nil {
		g.holds[device] = map[string]gateHold{}
	}
	until := now.Add(dur)
	g.holds[device][kind] = gateHold{until: until, conn: conn, paired: d.PairedAt}
	return until
}

// takeOnceLocked: 한 번 쓰는 통과 표를 꺼낸다(꺼내면 지움). 시간 안·같은 연결·같은 짝이어야 한다.
func (g *Gate) takeOnceLocked(device, kind string, action []byte) bool {
	key := kind + "\x00" + string(action)
	o, ok := g.once[device][key]
	if !ok || len(action) == 0 {
		return false
	}
	delete(g.once[device], key)
	d, cur, found := g.devInfo(device)
	return g.now().Before(o.until) && found && !d.Pending && d.Kind != "mac" && d.PairedAt.Equal(o.paired) && cur != nil && cur == o.conn && !cur.closed.Load()
}

// endLocked: 그 기기의 유지·살아 있는 도전값·등록표를 모두 끝내고 세대를 바꾼다(진행 중인 답도 무효).
func (g *Gate) endLocked(device string) {
	delete(g.holds, device)
	delete(g.once, device)
	for id, ch := range g.chals {
		if ch.device == device {
			delete(g.chals, id)
		}
	}
	for id, e := range g.enrolls {
		if e.device == device {
			delete(g.enrolls, id)
		}
	}
	g.seq++
	g.gen[device] = g.seq
}

func (g *Gate) stampLocked(device string) uint64 {
	return max(g.gen[device], g.resetAt)
}

// stillLocked: 도전값·등록표를 만든 뒤로 그 기기에 끝내기·바꾸기가 없었고, 같은 연결·같은 짝인가(g.mu를 잡은 채로).
func (g *Gate) stillLocked(c *rtcConn, stamp uint64, paired time.Time) bool {
	if g.broken || g.stampLocked(c.device) != stamp || c.closed.Load() {
		return false
	}
	d, cur, ok := g.devInfo(c.device)
	return ok && !d.Pending && d.Kind != "mac" && d.PairedAt.Equal(paired) && cur == c
}

func (g *Gate) sweepLocked(now time.Time) {
	for id, ch := range g.chals {
		if !now.Before(ch.exp) {
			delete(g.chals, id)
		}
	}
	for id, e := range g.enrolls {
		if !now.Before(e.exp) {
			delete(g.enrolls, id)
		}
	}
}

// ---------- ②에 내는 검사 ----------

// gatePass: 이 요청이 그 종류의 관문을 통과한 상태인가. nil은 Mac 화면(actor "mac")과 유지가 살아 있는 짝 휴대폰뿐.
// 꺼짐·등록 없음 → errGateOff(② 403 phone-ssh-off), 그 밖 → errGateRequired 계열(② 403 gate-required).
func (s *Server) gatePass(r *http.Request, kind string, action []byte) error {
	actor := actorOf(r)
	if actor == "mac" {
		return nil
	}
	if !gateEnabled {
		return errGateOff
	}
	dev, ok := r.Context().Value(rtcAuthKey{}).(string)
	if !ok || dev == "" || actor != "device:"+dev {
		return errGateRequired // hook·MCP·Cloudflare 로그인·unknown
	}
	if pq, _ := r.Context().Value(rtcPQKey{}).(bool); !pq {
		return errGateRequired
	}
	if v, ok := r.Context().Value(viaCtxKey{}).(*viaTag); ok && v != nil {
		return errGateRequired // ⑦ 주인 Mac을 거친 휴대폰: 이 Mac의 관문을 통과한 적이 없다
	}
	dur, known := gateKinds[kind]
	if !known {
		return errGateRequired
	}
	g := s.gate()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		return errGateOff
	}
	d, _, found := g.devInfo(dev)
	if !found || d.Pending || d.Kind == "mac" {
		return errGateRequired
	}
	gd := g.st.Devices[dev]
	if !gd.usable() {
		return errGateOff
	}
	if gd.lockedNow() {
		return errGateLocked
	}
	if dur <= 0 { // 유지 없는 종류: 그 동작에 한 번 쓰는 통과 표만
		if !g.takeOnceLocked(dev, kind, action) {
			return errGateRequired
		}
		s.audit.log(actor, "gate.pass-once", dev, kind+" "+gateActionNote(action))
		return nil
	}
	if _, ok := g.holdValidLocked(dev, kind, g.now()); !ok {
		return errGateRequired
	}
	s.audit.log(actor, "gate.pass-hold", dev, kind+" "+gateActionNote(action))
	return nil
}

// gateEnrolledAny: 짝 휴대폰(승인됨, Mac 짝 아님) 가운데 쓸 수 있는 관문 등록(패스키나 PIN, 잠기지 않음)이 하나라도 있나.
// ⑦: 있으면 휴대폰 통과만 받고, 없을 때만 10분 기다림 길을 연다. 관문 파일이 깨졌으면 false.
func (s *Server) gateEnrolledAny() bool {
	if !gateEnabled {
		return false
	}
	g := s.gate()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		return false
	}
	g.orphansLocked()
	for id, gd := range g.st.Devices {
		if !gd.usable() || gd.lockedNow() {
			continue
		}
		if d, _, ok := g.devInfo(id); ok && !d.Pending && d.Kind != "mac" {
			return true
		}
	}
	return false
}

// ---------- 휴대폰 프레임 ----------

type gatePasskeyMsg struct {
	ID                string `json:"id"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData"`
	Signature         string `json:"signature"`
}

type gateMsg struct {
	Op                string          `json:"op"`
	ID                json.RawMessage `json:"id"` // 휴대폰이 짝 맞추기에 쓰는 값(그대로 돌려줌)
	Kind              string          `json:"kind"`
	Ref               string          `json:"ref"`
	Cid               string          `json:"cid"`
	Eid               string          `json:"eid"`
	Passkey           *gatePasskeyMsg `json:"passkey"`
	PIN               string          `json:"pin"`
	AttestationObject string          `json:"attestationObject"`
	ClientDataJSON    string          `json:"clientDataJSON"`
	NoPIN             *bool           `json:"noPin"`
}

func gateErr(code string) map[string]any { return map[string]any{"op": "err", "code": code} }

// gateFrame: rtc.go onMessage가 {"t":"gate"} 프레임을 넘기는 곳(v1 채널 안에서만 불린다).
func (s *Server) gateFrame(c *rtcConn, data []byte) {
	var m gateMsg
	if json.Unmarshal(data, &m) != nil {
		return
	}
	out := s.gate().handle(c, m)
	if out == nil {
		return
	}
	out["t"] = "gate"
	if len(m.ID) > 0 && len(m.ID) <= 32 {
		out["id"] = m.ID
	}
	c.sendJSON(out)
}

func (g *Gate) handle(c *rtcConn, m gateMsg) map[string]any {
	if !gateEnabled {
		return gateErr("gate-off")
	}
	if _, ok := g.phoneOK(c); !ok {
		return gateErr("gate-off")
	}
	switch m.Op {
	case "begin":
		return g.begin(c, m.Kind, m.Ref)
	case "answer":
		return g.answer(c, m)
	case "status": // ④ 화면: 「확인됨 · N분 남음」, 꺼짐, PIN만 있는 기기
		return g.status(c.device)
	case "lock": // 앱 잠김·백그라운드: 유지 끝
		g.mu.Lock()
		g.endLocked(c.device)
		g.mu.Unlock()
		g.s.audit.log("device:"+c.device, "gate.lock", c.device, "")
		return map[string]any{"op": "ended"}
	case "enrolled":
		return g.finishPasskey(c, m)
	case "pin-set":
		return g.finishPIN(c, m)
	case "harden": // 더 세게만: PIN 대안 끄기
		if m.NoPIN == nil || !*m.NoPIN {
			return gateErr("gate-mac-only")
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		gd := g.st.Devices[c.device]
		if gd == nil || g.broken {
			return gateErr("gate-none")
		}
		if !gd.NoPIN {
			gd.NoPIN = true
			if err := g.saveLocked(); err != nil {
				gd.NoPIN = false
				return gateErr("gate-error")
			}
			g.endLocked(c.device) // 진행 중인 PIN 답도 무효
			g.s.audit.log("device:"+c.device, "gate.harden", c.device, "noPin")
		}
		return map[string]any{"op": "hardened", "noPin": true}
	}
	return gateErr("gate-bad-op")
}

// status: 이 기기 관문 상태(비밀 값 없음). until은 Unix ms.
func (g *Gate) status(device string) map[string]any {
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[string]any{"op": "status", "enabled": gateEnabled && !g.broken, "passkey": false, "pin": false, "locked": false, "hold": map[string]int64{}}
	gd := g.st.Devices[device]
	if g.broken || gd == nil {
		return out
	}
	for _, cr := range gd.Creds {
		if g.originsFor(cr.RPID) != nil {
			out["passkey"] = true
		}
	}
	if gd.PIN != nil && !gd.NoPIN {
		out["pin"] = true
		out["left"] = gatePINMaxFails - gd.Fails
	}
	out["locked"] = gd.lockedNow()
	hold := map[string]int64{}
	for kind, dur := range gateKinds {
		if dur <= 0 {
			continue
		}
		if until, ok := g.holdValidLocked(device, kind, now); ok {
			hold[kind] = until.UnixMilli()
		}
	}
	out["hold"] = hold
	return out
}

func (g *Gate) describe(kind, ref string) (string, []byte, error) {
	f := gateDescribers[kind]
	if f == nil {
		return "", nil, errGateOff
	}
	text, action, err := f(g.s, ref)
	if err != nil {
		return "", nil, err
	}
	if len(action) == 0 || !gateTextOK(text) {
		return "", nil, errors.New("gate-changed")
	}
	return text, action, nil
}

func (g *Gate) begin(c *rtcConn, kind, ref string) map[string]any {
	if _, ok := gateKinds[kind]; !ok || gateDescribers[kind] == nil || ref == "" || len(ref) > 128 {
		return gateErr("gate-off")
	}
	text, action, err := g.describe(kind, ref) // ② 잠금을 g.mu 밖에서
	if err != nil {
		if err.Error() == "gate-changed" {
			return gateErr("gate-changed")
		}
		return gateErr("gate-target") // 원격지 없음·서명 틀림(remote-recheck) 등
	}
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		return gateErr("gate-off")
	}
	g.sweepLocked(now)
	gd := g.st.Devices[c.device]
	if !gd.usable() {
		return gateErr("gate-none")
	}
	if gd.lockedNow() {
		return gateErr("gate-locked")
	}
	if until, ok := g.holdValidLocked(c.device, kind, now); ok {
		return map[string]any{"op": "ok", "kind": kind, "until": until.UnixMilli(), "held": true}
	}
	n := 0
	for _, ch := range g.chals {
		if ch.device == c.device {
			n++
		}
	}
	if n >= gateMaxPending {
		return gateErr("gate-busy")
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return gateErr("gate-error")
	}
	d, _, _ := g.devInfo(c.device)
	ch := &gateChal{cid: randHex(16), device: c.device, kind: kind, ref: ref, action: action, challenge: gateChallenge(nonce, c.device, kind, action), exp: now.Add(gateChalTTL), conn: c, stamp: g.stampLocked(c.device), paired: d.PairedAt}
	g.chals[ch.cid] = ch
	allow := []map[string]string{}
	for _, cr := range gd.Creds {
		if g.originsFor(cr.RPID) != nil {
			allow = append(allow, map[string]string{"id": cr.ID, "rpId": cr.RPID})
		}
	}
	return map[string]any{"op": "chal", "cid": ch.cid, "kind": kind, "display": text, "challenge": b64uEnc(ch.challenge), "allow": allow, "pin": gd.PIN != nil && !gd.NoPIN, "exp": ch.exp.UnixMilli()}
}

func (g *Gate) answer(c *rtcConn, m gateMsg) map[string]any {
	now := g.now()
	g.mu.Lock()
	ch := g.chals[m.Cid]
	delete(g.chals, m.Cid) // 한 번만: 검사 전에 지운다
	switch {
	case ch == nil:
		g.mu.Unlock()
		return gateErr("gate-replay")
	case ch.device != c.device || ch.conn != c:
		g.mu.Unlock()
		return gateErr("gate-bad")
	case !now.Before(ch.exp):
		g.mu.Unlock()
		return gateErr("gate-expired")
	}
	if gd := g.st.Devices[c.device]; gd == nil || g.broken {
		g.mu.Unlock()
		return gateErr("gate-none")
	} else if gd.lockedNow() {
		g.mu.Unlock()
		return gateErr("gate-locked")
	}
	g.mu.Unlock()

	// 그사이 원격지가 바뀌었으면(주소·명령·호스트 키) 거부
	_, action, err := g.describe(ch.kind, ch.ref)
	if err != nil || string(action) != string(ch.action) {
		return gateErr("gate-changed")
	}
	var out map[string]any
	switch {
	case m.Passkey != nil:
		out = g.answerPasskey(c, ch, m.Passkey)
	case m.PIN != "":
		out = g.answerPIN(c, ch, m.PIN)
	default:
		return gateErr("gate-bad")
	}
	// 통과(세대 확인까지 끝남)면 그 종류의 갈고리를 한 번(g.mu 밖)
	if out["op"] == "ok" {
		if f := gateOnPass[ch.kind]; f != nil {
			f(g.s, gatePassed{Device: c.device, Ref: ch.ref, Action: ch.action, g: g, c: c, stamp: ch.stamp, paired: ch.paired})
		}
	}
	return out
}

func (g *Gate) passed(c *rtcConn, ch *gateChal, how string) map[string]any {
	// g.mu를 잡은 채로 부른다. 검증하는 동안 Mac 끝내기·정책 바꾸기·잠금·다시 붙음·다시 짝이 있었으면 주지 않는다
	if !g.stillLocked(c, ch.stamp, ch.paired) {
		g.s.audit.log("device:"+c.device, "gate.fail", c.device, ch.kind+" "+how+" ended-during-answer")
		return gateErr("gate-ended")
	}
	g.s.audit.log("device:"+c.device, "gate.pass", c.device, ch.kind+" "+how+" "+gateActionNote(ch.action))
	if gateKinds[ch.kind] <= 0 { // 유지 없음(매번 새로): 이 동작 하나에 한 번 쓰는 표(갈고리가 있는 종류는 갈고리로만)
		if gateOnPass[ch.kind] != nil {
			return map[string]any{"op": "ok", "kind": ch.kind}
		}
		if g.once[c.device] == nil {
			g.once[c.device] = map[string]gateOnce{}
		}
		d, _, _ := g.devInfo(c.device)
		g.once[c.device][ch.kind+"\x00"+string(ch.action)] = gateOnce{until: g.now().Add(gateOnceTTL), conn: c, paired: d.PairedAt}
		return map[string]any{"op": "ok", "kind": ch.kind}
	}
	until := g.grantLocked(c.device, ch.kind, c, g.now())
	return map[string]any{"op": "ok", "kind": ch.kind, "until": until.UnixMilli()}
}

func (g *Gate) answerPasskey(c *rtcConn, ch *gateChal, pk *gatePasskeyMsg) map[string]any {
	g.mu.Lock()
	gd := g.st.Devices[c.device]
	var cred gateCred
	found := false
	if gd != nil {
		for _, cr := range gd.Creds {
			if cr.ID == strings.TrimRight(pk.ID, "=") {
				cred, found = cr, true
			}
		}
	}
	g.mu.Unlock()
	if !found {
		return gateErr("gate-bad") // 다른 기기의 패스키·모르는 자격
	}
	pub, e1 := b64u(cred.Pub)
	ad, e2 := b64u(pk.AuthenticatorData)
	cd, e3 := b64u(pk.ClientDataJSON)
	sig, e4 := b64u(pk.Signature)
	if errors.Join(e1, e2, e3, e4) != nil || len(sig) > 512 {
		return gateErr("gate-bad")
	}
	count, flags, err := waVerifyGet(cred.Alg, pub, ad, cd, sig, ch.challenge, cred.RPID, g.originsFor(cred.RPID))
	if err != nil {
		log.Printf("관문 %s: 패스키 거부: %v", c.device, err)
		g.s.audit.log("device:"+c.device, "gate.fail", c.device, "passkey "+err.Error())
		return gateErr("gate-bad")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	gd = g.st.Devices[c.device]
	if gd == nil || gd.lockedNow() {
		return gateErr("gate-locked")
	}
	i := slices.IndexFunc(gd.Creds, func(x gateCred) bool { return x.ID == cred.ID })
	if i < 0 {
		return gateErr("gate-bad") // 그사이 Mac에서 지움
	}
	cr := &gd.Creds[i]
	if !waCounterOK(cr.Count, count) {
		cr.Cloned = true
		_ = g.saveLocked()
		log.Printf("관문 %s: 서명 카운터 되감김(저장 %d, 받음 %d) → 거부", c.device, cr.Count, count)
		g.s.audit.log("device:"+c.device, "gate.fail", c.device, "passkey counter")
		return gateErr("gate-cloned")
	}
	cr.Count, cr.LastUsed = count, g.now()
	cr.BE, cr.BS = flags&waFlagBE != 0, flags&waFlagBS != 0
	if err := g.saveLocked(); err != nil {
		return gateErr("gate-error") // 카운터를 못 남기면 통과시키지 않는다
	}
	return g.passed(c, ch, "passkey")
}

func (g *Gate) answerPIN(c *rtcConn, ch *gateChal, pin string) map[string]any {
	g.pinMu.Lock()
	defer g.pinMu.Unlock()
	g.mu.Lock()
	gd := g.st.Devices[c.device]
	switch {
	case gd == nil:
		g.mu.Unlock()
		return gateErr("gate-none")
	case gd.lockedNow():
		g.mu.Unlock()
		return gateErr("gate-locked")
	case gd.PIN == nil || gd.NoPIN:
		g.mu.Unlock()
		return gateErr("gate-bad")
	}
	// 틀린 횟수를 먼저 올려 디스크에 남긴다(비교 도중 꺼져도 횟수가 남게)
	gd.Fails++
	if err := g.saveLocked(); err != nil {
		gd.Fails--
		g.mu.Unlock()
		return gateErr("gate-error")
	}
	p := *gd.PIN
	g.mu.Unlock()

	ok := gatePINCheck(&p, pin)

	g.mu.Lock()
	defer g.mu.Unlock()
	gd = g.st.Devices[c.device]
	if gd == nil {
		return gateErr("gate-none")
	}
	if ok && !gd.Locked && gd.PIN != nil && gd.PIN.Hash == p.Hash {
		gd.Fails = 0
		if err := g.saveLocked(); err != nil {
			return gateErr("gate-error")
		}
		return g.passed(c, ch, "pin")
	}
	if gd.Fails >= gatePINMaxFails && !gd.Locked {
		gd.Locked, gd.LockedAt = true, g.now()
		g.endLocked(c.device)
		_ = g.saveLocked()
		log.Printf("관문 %s: PIN %d번 틀림 → 잠금(Mac에서 풂)", c.device, gd.Fails)
	}
	g.s.audit.log("device:"+c.device, "gate.fail", c.device, fmt.Sprintf("pin %d/%d", gd.Fails, gatePINMaxFails))
	if gd.Locked {
		return gateErr("gate-locked")
	}
	out := gateErr("gate-bad")
	out["left"] = gatePINMaxFails - gd.Fails
	return out
}

// ---------- 등록(Mac 화면이 시작 → 휴대폰이 E2E로 답) ----------

func (g *Gate) takeEnroll(c *rtcConn, eid, method string) (*gateEnroll, string) {
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.enrolls[eid]
	delete(g.enrolls, eid)
	switch {
	case e == nil:
		return nil, "gate-replay"
	case e.device != c.device || e.conn != c || e.method != method:
		return nil, "gate-bad"
	case !now.Before(e.exp):
		return nil, "gate-expired"
	}
	return e, ""
}

func (g *Gate) finishPasskey(c *rtcConn, m gateMsg) map[string]any {
	e, code := g.takeEnroll(c, m.Eid, "passkey")
	if e == nil {
		return gateErr(code)
	}
	att, e1 := b64u(m.AttestationObject)
	cd, e2 := b64u(m.ClientDataJSON)
	if e1 != nil || e2 != nil {
		return gateErr("gate-bad")
	}
	reg, err := waVerifyCreate(att, cd, e.challenge, e.rpID, g.originsFor(e.rpID))
	if err != nil {
		log.Printf("관문 %s: 패스키 등록 거부: %v", c.device, err)
		return gateErr("gate-bad")
	}
	id := b64uEnc(reg.credID)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		return gateErr("gate-off")
	}
	if !g.stillLocked(c, e.stamp, e.paired) { // 등록표를 낸 뒤 Mac에서 지움·끝내기·초기화, 다시 붙음
		return gateErr("gate-ended")
	}
	for did, d := range g.st.Devices {
		for _, cr := range d.Creds {
			if cr.ID == id {
				log.Printf("관문 %s: 패스키 등록 거부 — 자격 %s는 이미 %s 기록에 있음", c.device, gateFP(id), did)
				return gateErr("gate-dup")
			}
		}
	}
	gd := g.st.Devices[c.device]
	if gd == nil {
		gd = &gateDev{User: e.user}
		g.st.Devices[c.device] = gd
	}
	if len(gd.Creds) >= gateMaxCreds {
		return gateErr("gate-full")
	}
	gd.Creds = append(gd.Creds, gateCred{ID: id, RPID: e.rpID, Alg: reg.alg, Pub: b64uEnc(reg.pub), Count: reg.count, BE: reg.flags&waFlagBE != 0, BS: reg.flags&waFlagBS != 0, AAGUID: waAAGUID(reg.aaguid), Created: g.now()})
	oldEver, oldUser := g.markEverLocked(), g.st.User
	if g.st.User == "" { // 처음 성공한 등록의 user.id를 이 Mac 값으로 굳힌다
		g.st.User = e.user
	}
	if err := g.saveLocked(); err != nil {
		gd.Creds = gd.Creds[:len(gd.Creds)-1]
		g.st.Ever, g.st.User = oldEver, oldUser
		return gateErr("gate-error")
	}
	g.s.audit.log("device:"+c.device, "gate.enroll", c.device, fmt.Sprintf("passkey alg %d rp %s", reg.alg, e.rpID))
	log.Printf("관문 %s: 패스키 등록 끝 — 자격 %s, aaguid %s, 백업 가능 %v·백업됨 %v, user %s(Mac 값과 같음 %v), 이 기기 %d개",
		c.device, gateFP(id), waAAGUID(reg.aaguid), reg.flags&waFlagBE != 0, reg.flags&waFlagBS != 0, gateFP(e.user), e.user == g.st.User, len(gd.Creds))
	return map[string]any{"op": "enroll-ok", "method": "passkey"}
}

func (g *Gate) finishPIN(c *rtcConn, m gateMsg) map[string]any {
	e, code := g.takeEnroll(c, m.Eid, "pin")
	if e == nil {
		return gateErr(code)
	}
	if !gatePINValid(m.PIN) {
		return gateErr("gate-bad")
	}
	g.pinMu.Lock()
	p, err := gatePINHash(m.PIN, g.now())
	g.pinMu.Unlock()
	if err != nil {
		return gateErr("gate-error")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		return gateErr("gate-off")
	}
	if !g.stillLocked(c, e.stamp, e.paired) {
		return gateErr("gate-ended")
	}
	gd := g.st.Devices[c.device]
	if gd == nil {
		gd = &gateDev{User: e.user}
		g.st.Devices[c.device] = gd
	}
	old, oldFails := gd.PIN, gd.Fails
	gd.PIN = p
	if !gd.lockedNow() {
		gd.Fails = 0
	}
	oldEver := g.markEverLocked()
	if err := g.saveLocked(); err != nil {
		gd.PIN, gd.Fails = old, oldFails
		g.st.Ever = oldEver
		return gateErr("gate-error")
	}
	g.s.audit.log("device:"+c.device, "gate.enroll", c.device, "pin")
	return map[string]any{"op": "enroll-ok", "method": "pin"}
}

// ---------- Mac 화면 API ----------

// gateRoutes: ②가 s.auth로 감싸 붙인다(gate_wire.go, route는 ② remotes_hooks.go). 모두 Mac 화면만.
func (s *Server) gateRoutes() []route {
	g := func(h func(*Gate, http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if actorOf(r) != "mac" {
				writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "Mac 화면에서만 바꿀 수 있습니다", "code": "gate-mac-only"})
				return
			}
			h(s.gate(), w, r, r.PathValue("id"))
		}
	}
	return []route{
		{"GET /api/gate", g((*Gate).apiList)},
		{"DELETE /api/gate", g((*Gate).apiReset)},
		{"POST /api/gate/devices/{id}/enroll", g((*Gate).apiEnroll)},
		{"DELETE /api/gate/devices/{id}", g((*Gate).apiForget)},
		{"DELETE /api/gate/devices/{id}/passkeys/{cred}", g((*Gate).apiDelPasskey)},
		{"DELETE /api/gate/devices/{id}/pin", g((*Gate).apiDelPIN)},
		{"POST /api/gate/devices/{id}/unlock", g((*Gate).apiUnlock)},
		{"POST /api/gate/devices/{id}/end", g((*Gate).apiEnd)},
		{"PUT /api/gate/devices/{id}/policy", g((*Gate).apiPolicy)},
	}
}

func gateAPIErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSONStatus(w, status, map[string]string{"error": msg, "code": code})
}

func (g *Gate) apiList(w http.ResponseWriter, r *http.Request, _ string) {
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	type credOut struct {
		ID       string    `json:"id"`
		RPID     string    `json:"rpId"`
		Alg      int       `json:"alg"`
		BE       bool      `json:"be"`
		BS       bool      `json:"bs"`
		Cloned   bool      `json:"cloned"`
		Usable   bool      `json:"usable"` // 이 빌드가 받는 RP인가
		Created  time.Time `json:"created"`
		LastUsed time.Time `json:"lastUsed,omitzero"`
	}
	type devOut struct {
		ID       string           `json:"id"`
		Name     string           `json:"name"`
		Paired   bool             `json:"paired"`
		Creds    []credOut        `json:"creds"`
		PIN      bool             `json:"pin"`
		NoPIN    bool             `json:"noPin"`
		Fails    int              `json:"fails"`
		Locked   bool             `json:"locked"`
		LockedAt time.Time        `json:"lockedAt,omitzero"`
		Holds    map[string]int64 `json:"holds"`
	}
	out := []devOut{}
	ids := map[string]bool{}
	for id := range g.st.Devices {
		ids[id] = true
	}
	if r2 := g.s.rtc; r2 != nil {
		r2.mu.Lock()
		for _, d := range r2.devices {
			if d.Kind != "mac" && !d.Pending {
				ids[d.ID] = true
			}
		}
		r2.mu.Unlock()
	}
	for _, id := range slices.Sorted(func(yield func(string) bool) {
		for id := range ids {
			if !yield(id) {
				return
			}
		}
	}) {
		o := devOut{ID: id, Creds: []credOut{}, Holds: map[string]int64{}}
		if d, _, ok := g.devInfo(id); ok {
			o.Name, o.Paired = deviceLabel(&d), true
		}
		if gd := g.st.Devices[id]; gd != nil {
			for _, cr := range gd.Creds {
				o.Creds = append(o.Creds, credOut{cr.ID, cr.RPID, cr.Alg, cr.BE, cr.BS, cr.Cloned, g.originsFor(cr.RPID) != nil, cr.Created, cr.LastUsed})
			}
			o.PIN, o.NoPIN, o.Fails, o.Locked, o.LockedAt = gd.PIN != nil, gd.NoPIN, gd.Fails, gd.lockedNow(), gd.LockedAt
		}
		for kind, dur := range gateKinds {
			if dur <= 0 {
				continue
			}
			if until, ok := g.holdValidLocked(id, kind, now); ok {
				o.Holds[kind] = until.UnixMilli()
			}
		}
		out = append(out, o)
	}
	writeJSON(w, map[string]any{"enabled": gateEnabled, "broken": g.broken, "testOrigin": g.testOrigin, "devices": out})
}

// apiReset: 깨진 gate.json을 비우고 다시 시작(모든 기기 관문 등록이 지워진다).
func (g *Gate) apiReset(w http.ResponseWriter, r *http.Request, _ string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.path == "" {
		gateAPIErr(w, http.StatusConflict, "gate-error", "상태 폴더가 없습니다")
		return
	}
	old, oldBroken := g.st, g.broken
	ever := old.Ever // Ever는 초기화해도 남긴다. 깨진 파일이었으면 알 수 없으니 닫힌 쪽(있었던 것으로)
	if oldBroken {
		ever = g.now()
	}
	user := old.User // 이 Mac의 user.id도 남긴다(깨진 파일이었으면 빈 값 → 다음 등록 때 새로)
	if oldBroken {
		user = ""
	}
	g.st, g.broken = gateFile{V: 1, Devices: map[string]*gateDev{}, Weakened: g.now(), Ever: ever, User: user}, false
	if err := g.saveLocked(); err != nil {
		g.st, g.broken = old, oldBroken
		gateAPIErr(w, http.StatusInternalServerError, "gate-error", "저장하지 못했습니다")
		return
	}
	g.holds, g.chals, g.enrolls = map[string]map[string]gateHold{}, map[string]*gateChal{}, map[string]*gateEnroll{}
	g.seq++
	g.resetAt = g.seq
	g.s.audit.log(actorOf(r), "gate.reset", "", "")
	g.notifyWeakened("")
	writeJSON(w, map[string]bool{"ok": true})
}

func (g *Gate) apiEnroll(w http.ResponseWriter, r *http.Request, id string) {
	if !gateEnabled {
		gateAPIErr(w, http.StatusConflict, "gate-off", "관문이 꺼져 있습니다")
		return
	}
	var in struct {
		Method string `json:"method"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in) != nil || (in.Method != "passkey" && in.Method != "pin") {
		gateAPIErr(w, http.StatusBadRequest, "gate-bad", "method는 passkey나 pin입니다")
		return
	}
	d, cur, ok := g.devInfo(id)
	if !ok || d.Pending || d.Kind == "mac" {
		gateAPIErr(w, http.StatusNotFound, "gate-no-device", "짝 맺은 휴대폰이 아닙니다")
		return
	}
	if cur == nil || cur.closed.Load() || cur.pq.Load() == nil {
		gateAPIErr(w, http.StatusConflict, "gate-offline", "그 휴대폰이 지금 연결돼 있지 않습니다")
		return
	}
	now := g.now()
	g.mu.Lock()
	if g.broken {
		g.mu.Unlock()
		gateAPIErr(w, http.StatusConflict, "gate-broken", "관문 파일을 먼저 초기화하세요")
		return
	}
	g.sweepLocked(now)
	gd := g.st.Devices[id]
	if in.Method == "passkey" && gd != nil && len(gd.Creds) >= gateMaxCreds {
		g.mu.Unlock()
		gateAPIErr(w, http.StatusConflict, "gate-full", "패스키가 너무 많습니다")
		return
	}
	user := g.macUserLocked()
	rpID := gateRPID
	if host, ok := gateTestOriginOK(g.testOrigin); ok && d.Origin == g.testOrigin {
		rpID = host
	}
	chal := make([]byte, 32)
	if _, err := rand.Read(chal); err != nil {
		g.mu.Unlock()
		gateAPIErr(w, http.StatusInternalServerError, "gate-error", "난수를 만들지 못했습니다")
		return
	}
	for eid, e := range g.enrolls { // 기기마다 등록표는 하나(Mac이 다시 누르면 새것)
		if e.device == id {
			delete(g.enrolls, eid)
		}
	}
	e := &gateEnroll{eid: randHex(16), device: id, method: in.Method, rpID: rpID, user: user, challenge: chal, exp: now.Add(gateChalTTL), conn: cur, stamp: g.stampLocked(id), paired: d.PairedAt}
	g.enrolls[e.eid] = e
	// 이 Mac에 등록된 모든 기기의 패스키를 뺀다(그 기기 것만 넣으면 같은 iPhone의 Safari·홈 화면 앱·iOS 앱처럼 짝 기록이 다를 때
	// iCloud 키체인에 이미 있는 이 Mac용 패스키가 빠져 새로 발급됐다, w10 QA 검토). 이미 있으면 브라우저가 InvalidStateError → gate.passkeyDup.
	exclude := []map[string]string{}
	for _, did := range slices.Sorted(maps.Keys(g.st.Devices)) {
		for _, cr := range g.st.Devices[did].Creds {
			if cr.RPID == rpID {
				exclude = append(exclude, map[string]string{"type": "public-key", "id": cr.ID})
			}
		}
	}
	mine := 0
	if gd != nil {
		for _, cr := range gd.Creds {
			if cr.RPID == rpID {
				mine++
			}
		}
	}
	g.mu.Unlock()
	if in.Method == "passkey" { // 진단(w10 재실패 12/13): 제외 개수와 user.id 지문. 자격 id·user.id 원문은 찍지 않는다
		log.Printf("관문 %s: 패스키 등록 시작 — rp %s, 제외 %d개(이 기기 %d개), user %s", id, rpID, len(exclude), mine, gateFP(user))
	}

	frame := map[string]any{"t": "gate", "op": "enroll", "eid": e.eid, "method": in.Method, "exp": e.exp.UnixMilli()}
	if in.Method == "passkey" {
		frame["options"] = map[string]any{
			"challenge": b64uEnc(chal),
			"rp":        map[string]string{"id": rpID, "name": "Railpunch"},
			"user":      map[string]string{"id": user, "name": "railpunch-" + macName(), "displayName": "Railpunch · " + macName()},
			"pubKeyCredParams": []map[string]any{
				{"type": "public-key", "alg": coseES256}, {"type": "public-key", "alg": coseEdDSA},
			},
			"authenticatorSelection": map[string]string{"userVerification": "required", "residentKey": "preferred"},
			"attestation":            "none",
			"excludeCredentials":     exclude,
			"timeout":                int(gateChalTTL / time.Millisecond),
		}
	}
	cur.sendJSON(frame)
	g.s.audit.log(actorOf(r), "gate.enroll-start", id, in.Method)
	writeJSON(w, map[string]any{"ok": true, "eid": e.eid, "exp": e.exp.UnixMilli()})
}

// macChange: 그 기기 기록을 바꾸고 저장한다. 바꾸면 유지도 끝낸다(약하게 하든 세게 하든 다시 관문).
func (g *Gate) macChange(w http.ResponseWriter, r *http.Request, id, action string, weaken bool, f func(gd *gateDev) bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		gateAPIErr(w, http.StatusConflict, "gate-broken", "관문 파일을 먼저 초기화하세요")
		return
	}
	gd := g.st.Devices[id]
	if gd == nil {
		gateAPIErr(w, http.StatusNotFound, "gate-none", "이 기기에는 관문 등록이 없습니다")
		return
	}
	before, _ := json.Marshal(gd)
	if !f(gd) {
		gateAPIErr(w, http.StatusNotFound, "gate-none", "찾지 못했습니다")
		return
	}
	oldW := g.st.Weakened
	if weaken {
		g.st.Weakened = g.now()
	}
	if err := g.saveLocked(); err != nil {
		var back gateDev
		_ = json.Unmarshal(before, &back)
		*gd = back
		g.st.Weakened = oldW
		gateAPIErr(w, http.StatusInternalServerError, "gate-error", "저장하지 못했습니다")
		return
	}
	g.endLocked(id)
	g.s.audit.log(actorOf(r), action, id, "")
	if weaken {
		g.notifyWeakened(id)
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// gateWeakenHold: Mac에서 관문을 지우거나 약하게 한 뒤 ⑦이 10분 기다림 길을 닫아 두는 시간(권장값, ⑦이 고름).
const gateWeakenHold = 24 * time.Hour

// gateWeakenedAt: Mac에서 관문을 마지막으로 지우거나 약하게 한 때(없으면 0). 관문 등록이 있던 기기의 짝을 지운 것도 든다.
// 관문 파일이 깨졌으면 지금 시각(닫힌 쪽).
func (s *Server) gateWeakenedAt() time.Time {
	g := s.gate()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		return g.now()
	}
	g.orphansLocked()
	return g.st.Weakened
}

// gateEverEnrolled: 이 Mac에서 휴대폰 관문 등록이 한 번이라도 성공했나(지워도 true). 관문 파일이 깨졌으면 true(닫힌 쪽).
// ⑦: true면 등록이 지금 없어도 10분 기다림 길을 열지 않는다.
func (s *Server) gateEverEnrolled() bool {
	g := s.gate()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.broken || !g.st.Ever.IsZero()
}

// gateFP: 로그에 찍을 짧은 지문(sha256 앞 8글자). 자격 id·user.id 원문을 남기지 않고 같은 값인지만 대 볼 수 있게.
func gateFP(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:4])
}

// macUserLocked: 패스키 등록에 쓸 이 Mac의 user.id. 굳힌 값이 없으면(1.3.0 처음 판의 파일) 가장 최근 패스키를 등록한 기기의
// 옛 user.id를 이어받는다(그 기기의 키체인 항목과 같은 값이라 다시 등록하면 바꿔 끼워짐). 그것도 없으면 새로 만든다. 저장은 등록이 성공할 때(finishPasskey).
func (g *Gate) macUserLocked() string {
	if g.st.User != "" {
		return g.st.User
	}
	best, at := "", time.Time{}
	for _, did := range slices.Sorted(maps.Keys(g.st.Devices)) {
		gd := g.st.Devices[did]
		if gd.User == "" {
			continue
		}
		if best == "" {
			best = gd.User
		}
		for _, cr := range gd.Creds {
			if cr.Created.After(at) {
				best, at = gd.User, cr.Created
			}
		}
	}
	if best != "" {
		return best
	}
	u := make([]byte, 16)
	_, _ = rand.Read(u)
	return b64uEnc(u)
}

// markEverLocked: 등록 성공 때 Ever를 채운다(처음 한 번). 저장 실패 때 되돌릴 옛 값을 돌려준다.
func (g *Gate) markEverLocked() time.Time {
	old := g.st.Ever
	if old.IsZero() {
		g.st.Ever = g.now()
	}
	return old
}

// gateDeviceGone: 짝 기기를 지웠을 때(rtc.go forget, 푸시 구독을 지운 뒤) 부른다. 그 기기에 관문 등록이 있었으면
// 기록을 지우고 약하게 한 것으로 남기며, 남은 기기에 알린다(감사 검토: 주 토큰으로 짝만 지워 10분 길을 여는 것 막기).
func (s *Server) gateDeviceGone(id, name string) {
	if !gateEnabled {
		return
	}
	g := s.gate()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.broken {
		return
	}
	g.goneLocked(id, name)
}

// goneLocked: 등록이 있던 기기 기록 하나를 지우고 Weakened·audit·알림.
func (g *Gate) goneLocked(id, name string) {
	gd := g.st.Devices[id]
	if gd == nil {
		return
	}
	delete(g.st.Devices, id)
	if len(gd.Creds) == 0 && gd.PIN == nil {
		_ = g.saveLocked() // 등록 없던 기록(정책만): 약해짐 아님
		g.endLocked(id)
		return
	}
	oldW := g.st.Weakened
	g.st.Weakened = g.now()
	if err := g.saveLocked(); err != nil {
		g.st.Devices[id] = gd
		g.st.Weakened = oldW
		g.broken = true // 저장 못 하면 닫힌 쪽(gateWeakenedAt이 지금 시각, gateEnrolledAny false·gateEverEnrolled true)
		log.Printf("관문: 짝 지운 기기 %s의 관문 기록을 저장하지 못해 관문 파일을 닫음: %v", clip(id, 16), err)
		return
	}
	g.endLocked(id)
	g.s.audit.log("mac", "gate.device-gone", id, "")
	log.Printf("관문: 관문 등록이 있던 기기 %s의 짝이 지워져 약해짐으로 기록", clip(id, 16))
	label := clip(id, 16)
	if name != "" && gateTextOK(name) {
		label = clip(name, 40)
	}
	g.notifyWeakenedName(label)
}

// orphansLocked: 짝이 없는데 관문 등록이 남은 기기(서버가 꺼진 사이 지움, 다른 정리 경로)를 찾아 goneLocked로.
func (g *Gate) orphansLocked() {
	r := g.s.rtc
	if r == nil {
		return
	}
	for id := range g.st.Devices {
		if g.broken {
			return
		}
		if _, _, ok := g.devInfo(id); !ok {
			g.goneLocked(id, "")
		}
	}
}

// notifyWeakened: 관문을 지우거나 약하게 하면 휴대폰에 알린다(끌 수 없는 device 알림). 본인이 한 일이 아니면 알아채게.
func (g *Gate) notifyWeakened(id string) {
	name := "모든 기기"
	if id != "" {
		name = "기기 " + clip(id, 16)
		if d, _, ok := g.devInfo(id); ok && d.Name != "" && gateTextOK(d.Name) {
			name = clip(d.Name, 40)
		}
	}
	g.notifyWeakenedName(name)
}

func (g *Gate) notifyWeakenedName(name string) {
	if g.s.push == nil {
		return
	}
	go g.s.push.Send(pushMsg{Title: "휴대폰 관문 등록이 바뀌었습니다", Body: "Mac에서 " + name + "의 관문 등록을 지우거나 약하게 했습니다. 본인이 한 일이 아니면 Mac을 확인하세요.", Tag: "gate-weaken", Kind: "device"})
}

func (g *Gate) apiForget(w http.ResponseWriter, r *http.Request, id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	gd, ok := g.st.Devices[id]
	if !ok {
		gateAPIErr(w, http.StatusNotFound, "gate-none", "이 기기에는 관문 등록이 없습니다")
		return
	}
	delete(g.st.Devices, id)
	oldW := g.st.Weakened
	g.st.Weakened = g.now()
	if err := g.saveLocked(); err != nil {
		g.st.Devices[id] = gd
		g.st.Weakened = oldW
		gateAPIErr(w, http.StatusInternalServerError, "gate-error", "저장하지 못했습니다")
		return
	}
	g.endLocked(id)
	g.s.audit.log(actorOf(r), "gate.forget", id, "")
	g.notifyWeakened(id)
	writeJSON(w, map[string]bool{"ok": true})
}

func (g *Gate) apiDelPasskey(w http.ResponseWriter, r *http.Request, id string) {
	cred := strings.TrimRight(r.PathValue("cred"), "=")
	g.macChange(w, r, id, "gate.del-passkey", true, func(gd *gateDev) bool {
		i := slices.IndexFunc(gd.Creds, func(c gateCred) bool { return c.ID == cred })
		if i < 0 {
			return false
		}
		gd.Creds = slices.Delete(gd.Creds, i, i+1)
		return true
	})
}

func (g *Gate) apiDelPIN(w http.ResponseWriter, r *http.Request, id string) {
	g.macChange(w, r, id, "gate.del-pin", true, func(gd *gateDev) bool {
		if gd.PIN == nil {
			return false
		}
		gd.PIN, gd.Fails = nil, 0
		return true
	})
}

func (g *Gate) apiUnlock(w http.ResponseWriter, r *http.Request, id string) {
	g.macChange(w, r, id, "gate.unlock", false, func(gd *gateDev) bool {
		gd.Locked, gd.LockedAt, gd.Fails = false, time.Time{}, 0
		return true
	})
}

func (g *Gate) apiEnd(w http.ResponseWriter, r *http.Request, id string) {
	g.mu.Lock()
	g.endLocked(id)
	g.mu.Unlock()
	g.s.audit.log(actorOf(r), "gate.end", id, "")
	writeJSON(w, map[string]bool{"ok": true})
}

func (g *Gate) apiPolicy(w http.ResponseWriter, r *http.Request, id string) {
	var in struct {
		NoPIN *bool `json:"noPin"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in) != nil || in.NoPIN == nil {
		gateAPIErr(w, http.StatusBadRequest, "gate-bad", "noPin 값이 필요합니다")
		return
	}
	g.macChange(w, r, id, fmt.Sprintf("gate.policy noPin=%v", *in.NoPIN), *in.NoPIN, func(gd *gateDev) bool {
		gd.NoPIN = *in.NoPIN
		return true
	})
}
