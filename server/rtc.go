package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/pion/webrtc/v4"
)

// 판매용 연결 시제품: 휴대폰과 Mac을 WebRTC로 직접 잇는다.
//
//   - 기기 열쇠: Mac은 ~/.hatch/device.json에 ECDSA P-256 열쇠 쌍을 둔다. 휴대폰도 자기 열쇠를 만든다(브라우저 안, 꺼낼 수 없게).
//   - 짝 맺기: Mac 화면의 QR(한 번 쓰는 짝 번호 + Mac 공개 열쇠)을 휴대폰이 찍으면 휴대폰 공개 열쇠가 ~/.hatch/devices.json에 오른다.
//   - 연결: 휴대폰이 offer SDP에 자기 열쇠로 서명해 보내고, Mac은 answer SDP에 Mac 열쇠로 서명해 돌려준다.
//     SDP에는 DTLS 지문이 들어 있어서, 안내(시그널링) 서버가 SDP를 바꿔치기하면 서명이 맞지 않는다. 중간에 끼어들 수 없다.
//   - 안내 서버: 지금은 이 서버(/api/rtc/offer, railpun.ch 뒤)가 대신한다. 판매용은 Cloudflare Workers로 옮긴다.
//   - 데이터 채널 "rp" 위로 기존 API 요청과 터미널 스트림을 싣는다(아래 rtcConn).

type rtcDevice struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Pub      string     `json:"pub"` // SPKI DER, base64
	PairedAt time.Time  `json:"pairedAt"`
	LastSeen time.Time  `json:"lastSeen,omitempty"`
	Pending  bool       `json:"pending,omitempty"`    // Mac 메뉴바에서 승인하기 전(연결 못 함)
	Via      string     `json:"via,omitempty"`        // 어떻게 짝을 맺었나: code(옛 기기는 login)
	Kind     string     `json:"kind,omitempty"`       // web(브라우저) | app(iPhone·iPad 앱) | 빈 값(모름, 옛 기록). 조작권 이름에 쓴다(S10)
	PQ       bool       `json:"pq,omitempty"`         // 4.7: 하이브리드 키 교환(rp-pq1)으로 붙은 적이 있음(기록용. v0는 12/5 S32에 지워 모든 기기가 v1만 씀)
	Origin   string     `json:"origin,omitempty"`     // 짝 맺은 화면 주소(12/6 S42). 비면 옛 기록(railpun.ch 시절)
	ViaMacs  bool       `json:"viaMacs,omitempty"`    // 1.2.0 ⑦: 이 휴대폰이 주인을 거쳐 다른 Mac 세션도 봄(이 Mac 화면에서만 켬, peer_phone.go)
	NoVia    bool       `json:"noVia,omitempty"`      // 1.2.0 ⑦ 일꾼: 이 주인 Mac(kind mac)을 거친 휴대폰을 받지 않음(기본 받음, POST /api/peer/via)
	Fp       string     `json:"fp,omitempty"`         // 기기 열쇠 지문(승인 줄, 1.2.0 짝 정리). 저장하지 않고 내보낼 때만 채운다(withFp)
	Client   *devClient `json:"client,omitempty"`     // 1.3.0: 짝 맺을 때 기기가 보낸 OS·브라우저 이름(정해진 이름만, devlabel.go). 옛 기록은 없음
	Label    string     `json:"label,omitempty"`      // 1.3.0: 사용자가 Mac 화면에서 붙인 이름(POST /api/rtc/devices/{id}/label). 비면 Name
	TestOrig bool       `json:"testOrigin,omitempty"` // 1.3.0: origin이 railpun.ch가 아님(시험 주소). 저장하지 않고 내보낼 때만 채운다(withFp)
}

// dropCodesLocked: 새 짝 번호를 내기 전에 시간이 지난 번호와 **같은 용도의 옛 번호(QR·6자리)**를 지운다.
// 짝 창(웹 PairWindow)이 5분마다 새 번호를 받으면 옛 번호는 그때 바로 무효(1.2.0 짝 정리, 개발총괄 12/10). 용도가 다른 번호(휴대폰 ↔ Mac 짝)는 그대로.
func (r *RTC) dropCodesLocked(worker bool, now time.Time) {
	for c, exp := range r.codes {
		if now.After(exp) || (r.codeFor[c] == "worker") == worker {
			delete(r.codes, c)
			delete(r.codeFor, c)
		}
	}
}

// devFp: 기기 공개 열쇠(SPKI DER base64)의 지문. Mac 지문(pairing fingerprint)과 같은 꼴 「XXXX-XXXX」 = sha256 앞 4바이트.
func devFp(pub string) string {
	der, err := base64.StdEncoding.DecodeString(pub)
	if err != nil || len(der) == 0 {
		return ""
	}
	sum := sha256.Sum256(der)
	return fpWords(sum[:])
}

// withFp: 내보낼 기기 목록 사본에 지문을 채운다(r.devices 원본에는 넣지 않아 devices.json에 남지 않는다).
func withFp(devs []rtcDevice) []rtcDevice {
	for i := range devs {
		devs[i].Fp = devFp(devs[i].Pub)
		devs[i].TestOrig = testOrigin(devs[i].Origin)
	}
	return devs
}

// appOrigin: 휴대폰 웹 앱 주소(12/6 S42, 설계 문서). railpun.ch는 소개·판매 사이트가 된다.
// 옛 railpun.ch는 옮김 기간만 출처 목록에 남긴다.
const appOrigin = "https://app.railpun.ch"

// pairOrigin: 짝 맺기 요청이 온 화면 주소. 안내 서버를 거쳤으면 안내 서버가 확인해 넘긴 값(X-Railpunch-Origin), 직접이면 Origin.
func pairOrigin(req *http.Request) string {
	if req.Header.Get("X-Railpunch-Client-Ip") != "" {
		return clip(req.Header.Get("X-Railpunch-Origin"), 100)
	}
	return clip(req.Header.Get("Origin"), 100)
}

type RTC struct {
	s          *Server
	mu         sync.Mutex
	path       string // devices.json
	key        *ecdsa.PrivateKey
	pubB64     string
	devices    []rtcDevice
	pairingOut bool                 // mu로 보호. 다른 컴퓨터에 짝을 요청하고 답을 기다리는 중
	codes      map[string]time.Time // 짝 번호 → 만료
	fails      map[string]int       // 접속한 곳(IP)마다 틀린 짝 번호 수(5번이면 그곳만 10분 잠금)
	locked     map[string]time.Time
	conns      map[string]*rtcConn  // 기기 → 지금 연결
	seen       map[string]time.Time // 이미 받은 offer 서명(다시 보내기 막기)
	api        *webrtc.API
	turn       *turnCache
	perMac     atomic.Bool                                            // edge.json perMac(안내 서버 Mac마다 길)
	edgeCode   atomic.Pointer[func(string, time.Time)]                // 6자리 번호를 안내 서버에 알리기(perMac 연결 중일 때)
	edgeCall   atomic.Pointer[func(map[string]any) ([]byte, error)]   // 안내 서버에 묻고 답 받기(rid로 짝 맞춤, perMac 연결 중일 때)
	relay      *relayMeter                                            // 중계 사용량·속도 낮추기(relay.go)
	codeFor    map[string]string                                      // 짝 번호 → 용도("worker"면 Mac 짝 전용, 1.2.0 여러 Mac)
	peerMsg    atomic.Pointer[func(c *rtcConn, t string, raw []byte)] // Mac 기기의 w.·g. 메시지 받는 곳(검토 위키·git, 비면 버림)
	peerCaps   atomic.Pointer[[]string]                               // hello caps에 더할 것(검토 wiki1·git1, multiMac일 때만)
	// pairNow: 용도별(true=worker) 지금 살아 있는 짝 번호 한 벌(issueCodes)
	pairNow map[bool]pairIssue
	// direct: 휴대폰 기기 → 그 휴대폰이 직접 짝을 맺은 Mac id(⑦ 알림 겹침 막기, 메모리에만, peer_notify.go)
	direct map[string][]string
}

// pairIssue: 한 번에 낸 짝 번호 한 벌(QR 번호·6자리)과 발급·만료 시각.
type pairIssue struct {
	code, short string
	issued, exp time.Time
}

func loadRTC(s *Server) (*RTC, error) {
	r := &RTC{s: s, path: filepath.Join(s.state, "devices.json"), codes: map[string]time.Time{}, conns: map[string]*rtcConn{}, seen: map[string]time.Time{}, fails: map[string]int{}, locked: map[string]time.Time{}, codeFor: map[string]string{}, turn: newTurnCache(s.state), relay: newRelayMeter()}
	kp := filepath.Join(s.state, "device.json")
	var kf struct {
		Priv string `json:"priv"`
	}
	if b, err := os.ReadFile(kp); err == nil && json.Unmarshal(b, &kf) == nil {
		if der, err := base64.StdEncoding.DecodeString(kf.Priv); err == nil {
			if k, err := x509.ParseECPrivateKey(der); err == nil {
				r.key = k
			}
		}
	}
	if r.key == nil {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, _ := x509.MarshalECPrivateKey(k)
		b, _ := json.Marshal(map[string]string{"priv": base64.StdEncoding.EncodeToString(der)})
		if err := os.WriteFile(kp, b, 0o600); err != nil {
			return nil, err
		}
		r.key = k
	}
	spki, _ := x509.MarshalPKIXPublicKey(&r.key.PublicKey)
	r.pubB64 = base64.StdEncoding.EncodeToString(spki)
	if b, err := os.ReadFile(r.path); err == nil {
		_ = json.Unmarshal(b, &r.devices)
	}
	se := webrtc.SettingEngine{}
	se.SetICETimeouts(5*time.Second, 15*time.Second, 2*time.Second) // 끊김을 빨리 알아채 다시 붙게
	r.api = webrtc.NewAPI(webrtc.WithSettingEngine(se))
	return r, nil
}

func (r *RTC) save() {
	b, _ := json.MarshalIndent(r.devices, "", "  ")
	_ = os.WriteFile(r.path, b, 0o600)
}

func (r *RTC) device(id string) *rtcDevice {
	for i := range r.devices {
		if r.devices[i].ID == id {
			return &r.devices[i]
		}
	}
	return nil
}

// 서명: SHA-256 + ECDSA, 64바이트 r||s(WebCrypto가 쓰는 모양).
func (r *RTC) sign(msg string) string {
	sum := sha256.Sum256([]byte(msg))
	rr, ss, _ := ecdsa.Sign(rand.Reader, r.key, sum[:])
	out := make([]byte, 64)
	rr.FillBytes(out[:32])
	ss.FillBytes(out[32:])
	return base64.StdEncoding.EncodeToString(out)
}

func verifySig(pubB64, msg, sigB64 string) bool {
	der, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		return false
	}
	pk, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return false
	}
	ec, ok := pk.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil || len(sig) != 64 {
		return false
	}
	sum := sha256.Sum256([]byte(msg))
	return ecdsa.Verify(ec, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// sameOrigin은 브라우저가 다른 사이트에서 보낸 요청을 막는다(토큰이 없는 짝 맺기·연결 경로용).
func (s *Server) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || s.origins[o]
}

// GET /api/rtc/pairing (토큰 필요, Mac 화면): QR에 담을 짝 번호를 준다. 5분 동안 한 번만 쓸 수 있다.
// 같은 용도의 번호가 살아 있으면 새로 만들지 않고 그 번호를 돌려준다(탭 둘·메뉴바 창과 브라우저·127.0.0.1과 localhost가 같은 번호).
// force=1([새 QR] 손으로 바꾸기)일 때만 새 번호를 내고 옛 번호는 그 순간 무효. 답의 issuedAt·expiresAt(ms)로 어느 쪽이 새것인지 가린다(1.2.0 짝 정리, 기획 12/10).
func (r *RTC) pairing(w http.ResponseWriter, req *http.Request) {
	worker := req.URL.Query().Get("purpose") == "worker"
	if worker && !r.s.multiMac() { // 감춤 스위치: 일꾼 입구도 없는 것처럼
		http.NotFound(w, req)
		return
	}
	if worker {
		if actorOf(req) != "mac" {
			http.Error(w, "이 Mac에서만 할 수 있습니다", 403)
			return
		}
		if msg := r.workerBlocked(); msg != "" {
			http.Error(w, msg, http.StatusConflict)
			return
		}
	}
	now := time.Now()
	p, fresh := r.issueCodes(worker, req.URL.Query().Get("force") == "1", now)
	if fresh {
		go r.edgeSendCode(p.short, p.exp) // Mac마다 연결: 번호→이 Mac을 안내 서버에 알린다(edge/src/codes.ts). 끊겨 있으면 당겨 붙고 기다림(edge.go, 1.0.5)
	}
	code, short := p.code, p.short
	r.mu.Lock()
	devs := append([]rtcDevice{}, r.devices...)
	r.mu.Unlock()
	base := r.s.pubBase
	if base == "" {
		base = appOrigin
	}
	if b := req.URL.Query().Get("base"); b != "" && r.s.origins[b] {
		base = b
	}
	pm := ""
	if r.perMac.Load() { // 휴대폰이 첫 짝 맺기부터 ?mac=으로 가게(id는 mac= 지문에서 계산)
		pm = "&pm=1"
	}
	host, _ := os.Hostname()
	name := strings.TrimSuffix(host, ".local")
	// QR에는 Mac 열쇠 대신 열쇠 지문(SHA-256 앞 16바이트)만 넣어 작게 만든다. 휴대폰은 받은 열쇠의 지문을 이것과 맞춰 본다.
	spki, _ := base64.StdEncoding.DecodeString(r.pubB64)
	fp := sha256.Sum256(spki)
	url := fmt.Sprintf("%s/rtc.html#pair=%s&mac=%s&name=%s%s", base, code, base64.RawURLEncoding.EncodeToString(fp[:16]), name, pm)
	if worker { // Mac 짝 번호는 QR 주소를 주지 않는다(휴대폰이 찍어 쓰지 못하게)
		url = ""
	}
	writeJSON(w, map[string]any{"purpose": map[bool]string{true: "worker", false: "device"}[worker], "peer": macPeerVer, "code": code, "short": short, "fingerprint": fpWords(fp[:]), "url": url, "macPub": r.pubB64, "macId": macID(r.pubB64), "perMac": r.perMac.Load(), "devices": withFp(devs), "expires": int(p.exp.Sub(now).Seconds()), "issuedAt": p.issued.UnixMilli(), "expiresAt": p.exp.UnixMilli()})
}

// DELETE /api/rtc/devices/{id} (토큰 필요): 잃어버린 휴대폰을 끊는다.
// 이 Mac 화면(actor mac)이나 그 기기 자신(device:<id>)만 된다(12/12 i7, 한 겹 더: 채널은 /api/rtc/를 이미 막아 휴대폰이 닿는 길은 없지만, 그 막이가 풀려도 다른 기기를 지우지 못하게).
// 휴대폰 웹·iOS에는 다른 기기를 지우는 화면이 없다(웹 PairWindow·MacSettings는 Mac 화면에서만 열림).
func (r *RTC) forget(w http.ResponseWriter, req *http.Request) {
	id := req.PathValue("id")
	actor := actorOf(req)
	if actor != "mac" && (actor != "device:"+id || viaReq(req)) {
		writeJSONStatus(w, 403, map[string]any{"code": "forget-mac-only", "error": "다른 기기는 이 Mac 화면에서만 지울 수 있습니다"})
		return
	}
	c := r.forgetDevice(id, actor, "forget", "")
	writeJSON(w, map[string]bool{"ok": true})
	if actor != "mac" {
		r.closeLater(c) // 스스로 지운 기기: 이 답이 채널로 나간 뒤 닫는다
	} else if c != nil {
		c.close()
	}
}

// POST /api/rtc/leave: 짝 맺은 기기가 「이 기기 짝 끊기」를 할 때 자기 자신을 지운다(12/12 i7, 그 전에는 이 길이 없어 Mac 목록에 줄과 알림 토큰이 남았다).
// 하는 일은 forget과 같다(기기 기록·푸시 열쇠·구독·관문). 기기(device:)만 부를 수 있고 지우는 대상은 늘 자기 자신이다.
func (r *RTC) leave(w http.ResponseWriter, req *http.Request) {
	actor := actorOf(req)
	id, ok := strings.CutPrefix(actor, "device:")
	if !ok || id == "" || viaReq(req) {
		writeJSONStatus(w, 403, map[string]any{"code": "leave-device-only", "error": "짝 맺은 기기만 스스로 짝을 끊을 수 있습니다"})
		return
	}
	c := r.forgetDevice(id, actor, "leave", "기기가 스스로 끊음")
	writeJSON(w, map[string]bool{"ok": true})
	r.closeLater(c)
}

// viaReq: 주인 Mac을 거친 휴대폰 요청(⑦). 이때 actor는 「device:<주인 Mac>」이라 「자기 자신」 판정에 쓰면 주인 Mac 기록을 지우게 된다 — 막는다.
func viaReq(req *http.Request) bool {
	v, ok := req.Context().Value(viaCtxKey{}).(*viaTag)
	return ok && v != nil
}

// rtcLeaveCloseAfter: 스스로 끊은 기기의 연결을 닫기까지 기다리는 시간(답이 데이터 채널로 나갈 틈).
var rtcLeaveCloseAfter = 2 * time.Second

func (r *RTC) closeLater(c *rtcConn) {
	if c == nil {
		return
	}
	time.AfterFunc(rtcLeaveCloseAfter, c.close)
}

// forgetDevice: 기기 기록을 지우고 그 기기의 연결을 돌려준다(닫기는 부르는 쪽이). 푸시 열쇠·구독·관문·감사 기록까지 한다.
// why는 서버 로그 꼬리(비면 없음), event는 감사 기록 이름(forget | leave).
func (r *RTC) forgetDevice(id, actor, event, why string) *rtcConn {
	r.mu.Lock()
	keep := r.devices[:0]
	var gone *rtcDevice
	for _, d := range r.devices {
		if d.ID != id {
			keep = append(keep, d)
		} else {
			dd := d
			gone = &dd
		}
	}
	r.devices = keep
	r.save()
	c := r.conns[id]
	delete(r.conns, id)
	r.mu.Unlock()
	if c != nil {
		c.left.Store(true) // 닫히기 전 남은 틈(스스로 끊음 2초)에 오는 요청을 거절한다
	}
	line := forgetLog(id, gone) // 감사 기록뿐 아니라 서버 로그에도(12/5 S25: 로그만 보고 기기가 사라진 까닭을 못 찾았다)
	if why != "" {
		line += " — " + why
	}
	log.Print(line)
	r.s.push.dropDevice(id) // 푸시 열쇠와 그 기기에서 켠 구독도 지운다
	name := ""
	if gone != nil {
		name = gone.Name
	}
	r.s.gateDeviceGone(id, name) // ③ 관문: 등록이 있던 기기면 약해짐으로 기록·남은 기기에 알림(구독을 지운 뒤라 지운 기기엔 안 감)
	r.s.audit.log(actor, event, id, "")
	return c
}

// forgetLog: 기기 지움 한 줄(id·종류·이름만, 열쇠는 찍지 않음).
func forgetLog(id string, d *rtcDevice) string {
	if d == nil {
		return fmt.Sprintf("기기 지움: %s (없는 기기)", id)
	}
	kind := d.Kind
	if kind == "" {
		kind = "종류 모름"
	}
	return fmt.Sprintf("기기 지움: %s (%s, %s)", id, kind, d.Name)
}

// GET /api/rtc/devices (이 Mac만): 짝 맺은 기기와 원격 접속 상태. 메뉴바가 2초마다 본다.
func (r *RTC) listDevices(w http.ResponseWriter, req *http.Request) {
	if actorOf(req) != "mac" {
		http.Error(w, "이 Mac에서만 볼 수 있습니다", 403)
		return
	}
	r.dropStalePendingMacs()
	r.mu.Lock()
	devs := append([]rtcDevice{}, r.devices...)
	online := map[string]bool{}
	conns := map[string]*rtcConn{}
	for id, c := range r.conns {
		online[id] = true
		conns[id] = c
	}
	r.mu.Unlock()
	out := map[string]any{"devices": withFp(devs), "online": online, "remote": !r.s.localOnly.Load(), "activity": macActivity(devs, conns)}
	if r.s.multiMac() {
		out["selfFp"] = keyFP(r.pubB64) // 이 Mac 기기 열쇠 지문(공개 값) — 일꾼 승인 카드의 「이 Mac」 칸
	}
	writeJSON(w, out)
}

// POST /api/rtc/devices/{id}/approve (이 Mac만): 새 기기 승인.
func (r *RTC) approve(w http.ResponseWriter, req *http.Request) {
	if actorOf(req) != "mac" {
		http.Error(w, "이 Mac에서만 승인할 수 있습니다", 403)
		return
	}
	id := req.PathValue("id")
	r.mu.Lock()
	d := r.device(id)
	var newApp bool
	if d != nil {
		d.Pending = false
		newApp = d.Origin == appOrigin
		r.save()
	}
	r.mu.Unlock()
	if d == nil {
		http.Error(w, "없는 기기입니다", 404)
		return
	}
	if newApp { // 새 주소에서 다시 짝 맺음: 옛 railpun.ch 화면의 웹 푸시 구독은 더 받을 곳이 없다(S42)
		r.dropOldOriginPush()
	}
	r.s.audit.log("mac", "approve", id, "")
	log.Printf("기기 승인: %s", id)
	writeJSON(w, map[string]bool{"ok": true})
}

// dropOldOriginPush: 옛 출처(railpun.ch, 또는 출처 기록이 없는 옛 기록)에서 짝 맺은 기기가 켠 웹 푸시 구독을 지운다.
// railpun.ch는 소개 사이트가 되고 옛 서비스워커는 스스로 지워지므로(kill-switch) 그 구독으로 보내면 받을 화면이 없다.
// Mac 화면에서 켠 구독(기기 없음)과 새 주소 기기의 구독은 그대로 둔다.
func (r *RTC) dropOldOriginPush() {
	r.mu.Lock()
	old := map[string]bool{}
	for _, d := range r.devices {
		if d.Origin == "" || d.Origin == "https://railpun.ch" {
			old[d.ID] = true
		}
	}
	r.mu.Unlock()
	p := r.s.push
	if p == nil || len(old) == 0 {
		return
	}
	p.mu.Lock()
	keep := p.Subs[:0]
	n := 0
	for _, x := range p.Subs {
		if dev := p.SubDev[x.Endpoint]; dev != "" && old[dev] {
			delete(p.SubDev, x.Endpoint)
			delete(p.Langs, x.Endpoint)
			n++
			continue
		}
		keep = append(keep, x)
	}
	p.Subs = keep
	if n > 0 {
		p.save()
	}
	p.mu.Unlock()
	if n > 0 {
		log.Printf("옛 주소(railpun.ch) 기기의 웹 푸시 구독 %d개를 지움(새 주소에서 다시 짝 맺음)", n)
	}
}

// closeAll은 열린 직접 연결을 모두 끊는다(킬 스위치).
func (r *RTC) closeAll() {
	r.mu.Lock()
	conns := r.conns
	r.conns = map[string]*rtcConn{}
	r.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

// POST /api/rtc/pair (토큰 없음, 짝 번호로 확인): 휴대폰 공개 열쇠를 올린다.
func (r *RTC) pair(w http.ResponseWriter, req *http.Request) {
	if r.s.localOnly.Load() {
		http.Error(w, "원격 접속을 끈 상태입니다(Mac 메뉴바에서 다시 켜세요)", 403)
		return
	}
	if no, msg := r.licenseBlocked(); no {
		http.Error(w, msg, http.StatusPaymentRequired)
		return
	}
	if !r.s.sameOrigin(req) {
		http.Error(w, "허용하지 않은 출처입니다", 403)
		return
	}
	var in struct {
		Code, Pub, Name, Kind string
		Peer                  int             // Mac 짝 규약 판(kind mac만, 1 = 1.2.0)
		Client                json.RawMessage // 1.3.0: OS·브라우저 이름·홈 화면 앱(devlabel.go pairClient, 꼴이 틀려도 짝은 맺음)
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<14)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	der, err := base64.StdEncoding.DecodeString(in.Pub)
	if err != nil {
		http.Error(w, "열쇠 형식이 올바르지 않습니다", 400)
		return
	}
	if pk, err := x509.ParsePKIXPublicKey(der); err != nil {
		http.Error(w, "열쇠 형식이 올바르지 않습니다", 400)
		return
	} else if ec, ok := pk.(*ecdsa.PublicKey); !ok || ec.Curve != elliptic.P256() {
		http.Error(w, "P-256 열쇠만 받습니다", 400)
		return
	}
	if in.Kind == "mac" && !r.s.multiMac() { // 감춤 스위치: Mac 짝은 이 판에 없다
		http.NotFound(w, req)
		return
	}
	who := clientIP(req)
	r.dropStalePendingMacs() // 24시간 넘은 승인 대기 휴대폰·웹(10분 넘은 Mac)은 아래 5대 셈 전에 지운다
	r.mu.Lock()
	if time.Now().Before(r.locked[who]) {
		r.mu.Unlock()
		http.Error(w, "짝 번호를 여러 번 틀려 10분 동안 잠갔습니다", 429)
		return
	}
	exp, ok := r.codes[in.Code]
	purpose := r.codeFor[in.Code]
	// 용도가 다른 번호는 틀린 번호와 같다: 휴대폰 번호로 Mac 짝(터미널 전체 권한)을 맺지 못하고, Mac 번호로 휴대폰 짝도 못 한다.
	if ok && (purpose == "worker") != (in.Kind == "mac") {
		ok = false
	}
	// 1.3.0 짝 5대 제한: 번호가 맞을 때만 센다(번호 없이 대수를 엿보지 못하게). 넘치면 번호를 쓰지 않은 채 거절해,
	// 쓰지 않는 기기를 지운 뒤 같은 QR로 다시 할 수 있다. Mac끼리 짝(kind mac)은 세지도 막지도 않는다.
	if ok && in.Kind != "mac" && time.Now().Before(exp) {
		if n := r.phoneCountLocked(); n >= phonePairMax {
			r.mu.Unlock()
			log.Printf("짝 맺기 거절: 휴대폰·웹 기기가 이미 %d대(최대 %d)", n, phonePairMax)
			pairLimitErr(w, req, n)
			return
		}
	}
	if ok {
		delete(r.codes, in.Code) // 한 번만
		delete(r.codeFor, in.Code)
	}
	if !ok || time.Now().After(exp) {
		// 번호를 마구 넣어 보는 것을 막는다. 잠금은 그 접속지만(다른 기기의 짝 맺기와 유효한 번호는 그대로).
		if r.fails[who]++; r.fails[who] >= 5 {
			delete(r.fails, who)
			r.locked[who] = time.Now().Add(10 * time.Minute)
			log.Printf("짝 맺기 잠금: %s에서 틀린 짝 번호 5번", who)
		}
		r.mu.Unlock()
		http.Error(w, "짝 번호가 맞지 않거나 시간이 지났습니다. Mac 화면의 QR을 다시 찍어 주세요", 403)
		return
	}
	isMac := in.Kind == "mac"
	if isMac {
		if in.Peer < macPeerVer {
			r.mu.Unlock()
			http.Error(w, "다룰 Mac도 Railpunch 1.2.0 이상이어야 합니다", http.StatusUpgradeRequired)
			return
		}
		if msg := r.workerBlockedLocked(); msg != "" {
			r.mu.Unlock()
			http.Error(w, msg, http.StatusConflict)
			return
		}
		if macID(in.Pub) == macID(r.pubB64) {
			r.mu.Unlock()
			http.Error(w, "자기 자신과는 짝을 맺을 수 없습니다", http.StatusConflict)
			return
		}
	}
	name := clip(in.Name, 40)
	if name == "" {
		name = map[bool]string{true: "Mac", false: "휴대폰"}[isMac]
	}
	kind := clientKind(in.Kind, req)
	if isMac {
		kind = "mac"
	}
	d := rtcDevice{ID: "dev-" + randHex(6), Name: name, Pub: in.Pub, PairedAt: time.Now(), Pending: true, Via: "code", Kind: kind, Origin: pairOrigin(req), Client: pairClient(in.Client, kind, req)}
	r.devices = append(r.devices, d)
	delete(r.fails, who)
	r.save()
	r.mu.Unlock()
	log.Printf("기기 짝 맺음(승인 기다림): %s (%s, %s)", d.Name, d.ID, kind)
	r.s.audit.log("ip:"+who, "pair", d.ID, d.Name)
	if isMac {
		r.s.push.Send(pushMsg{Title: "새 Mac이 이 Mac을 다루려 함", Body: fmt.Sprintf("%s Mac이 이 Mac을 다루려 합니다(터미널 전체 권한). 이 Mac 화면에서 번호를 맞춰 보고 허락하세요", d.Name), Tag: "device", Kind: "device"})
	} else {
		r.s.push.Send(pushMsg{Title: "새 기기 승인 필요", Body: fmt.Sprintf("%s 기기가 짝을 맺었습니다. 직접 한 게 아니면 Mac 메뉴바에서 거절하세요", d.Name), Tag: "device", Kind: "device"})
	}
	writeJSON(w, map[string]any{"device": d.ID, "deviceFp": devFp(d.Pub), "macPub": r.pubB64, "macId": macID(r.pubB64), "name": macName(), "perMac": r.perMac.Load(), "peer": macPeerVer})
}

// phonePairMax: 이 Mac과 짝 맺을 수 있는 휴대폰·웹 기기 수(승인 대기 포함). 1.3.0 사용자 결정 12/10.
const phonePairMax = 5

// phoneCountLocked: Mac끼리 짝을 뺀 기기 수(web·app·종류 모름 옛 기록, 승인 대기 포함). r.mu를 잡은 채로.
func (r *RTC) phoneCountLocked() int {
	n := 0
	for _, d := range r.devices {
		if d.Kind != "mac" {
			n++
		}
	}
	return n
}

// pairLimitErr: 409 pair-limit. 웹·앱은 code로 갈라 「휴대폰 연결」 창 안내를 보인다(limit·count는 화면 문구용).
func pairLimitErr(w http.ResponseWriter, req *http.Request, count int) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": tr(langOf(req), pairLimitMsg), "code": "pair-limit", "limit": phonePairMax, "count": count})
}

const pairLimitMsg = "이 Mac에는 휴대폰·브라우저를 5대까지 연결할 수 있습니다. 쓰지 않는 기기를 Mac의 「휴대폰 연결」 창에서 지운 뒤 다시 해 주세요"

func macName() string {
	host, _ := os.Hostname()
	return strings.TrimSuffix(host, ".local")
}

// fpWords: Mac 열쇠 지문 앞 4바이트를 사람이 맞춰 보기 쉬운 "AB12-CD34" 모양으로.
func fpWords(fp []byte) string {
	return strings.ToUpper(fmt.Sprintf("%x-%x", fp[0:2], fp[2:4]))
}

// clientIP: 짝 맺기를 시도한 곳. 안내 서버(edge.go)나 Cloudflare가 붙여 준 값, 없으면 이 Mac.
func clientIP(r *http.Request) string {
	for _, h := range []string{"Cf-Connecting-Ip", "X-Railpunch-Client-Ip"} {
		if v := strings.TrimSpace(r.Header.Get(h)); v != "" {
			return clip(v, 64)
		}
	}
	return "local"
}

// issueCodes: 용도(worker)별 짝 번호 한 벌. 살아 있고(5분 안·둘 다 아직 안 씀) force가 아니면 그대로 돌려준다(fresh=false).
// 아니면 같은 용도 옛 번호·시간 지난 번호를 지우고 새 한 벌(QR 번호 + 손으로 넣는 6자리)을 낸다. 한 잠금 안이라 동시 요청에도 한 벌만 나온다.
// 6자리는 5번 틀리면 그 접속지가 10분 잠기니 맞혀 보기는 사실상 불가능하다.
func (r *RTC) issueCodes(worker, force bool, now time.Time) (pairIssue, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pairNow == nil {
		r.pairNow = map[bool]pairIssue{}
	}
	if p, ok := r.pairNow[worker]; ok && !force && now.Before(p.exp) {
		_, a := r.codes[p.code]
		_, b := r.codes[p.short]
		if a && b {
			return p, false
		}
	}
	r.dropCodesLocked(worker, now)
	p := pairIssue{code: randHex(12), issued: now, exp: now.Add(5 * time.Minute)}
	for p.short == "" || !r.codes[p.short].IsZero() { // 다른 용도의 살아 있는 6자리와 겹치지 않게
		n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
		p.short = fmt.Sprintf("%06d", n.Int64())
	}
	r.codes[p.code], r.codes[p.short] = p.exp, p.exp
	if worker {
		r.codeFor[p.code], r.codeFor[p.short] = "worker", "worker"
	}
	r.pairNow[worker] = p
	return p, true
}

// POST /api/rtc/offer (토큰 없음, 기기 서명으로 확인): 휴대폰의 offer를 받아 서명한 answer를 돌려준다.
func (r *RTC) offer(w http.ResponseWriter, req *http.Request) {
	if r.s.localOnly.Load() {
		rtcErr(w, req, 403, "remote-off", "원격 접속을 끈 상태입니다(Mac 메뉴바에서 다시 켜세요)")
		return
	}
	if no, _ := r.licenseBlocked(); no { // iOS 앱에는 구매 안내를 하지 않는다(App Store 3.1.3(f)): 「Mac에서 확인하세요」만
		rtcErr(w, req, http.StatusPaymentRequired, "license", "Mac에서 Railpunch 상태를 확인하세요")
		return
	}
	if !r.s.sameOrigin(req) {
		rtcErr(w, req, 403, "bad-origin", "허용하지 않은 출처입니다")
		return
	}
	var in struct {
		Device, SDP, Sig2 string // 옛 v0 서명(sig)은 12/5 S32부터 보지 않는다(와도 무시)
		Kind              string // web | app(S10). 서명에 들지 않지만 이름표와 사람 화면 권한(marks.go screenActor)에 쓴다. 비어 있을 때만 채우고, 이 길로는 mac이 될 수 없다
		Build             string // 웹 번들 해시 앞 8자(S17). 로그에만 쓴다
		TS                int64
		Kex               *pqKex
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<16)).Decode(&in); err != nil {
		rtcErr(w, req, 400, "bad-request", "요청 형식이 올바르지 않습니다")
		return
	}
	// 4.7 v0(서명만, kex 없음) 경로는 12/5 S32에 지웠다: 짝 맺은 기기가 모두 v1으로 고정된 뒤. kex가 없으면 서명을 보기 전에 426.
	// 클라이언트는 code로 「새로 고치라」를 안다(규약 v2 7절). 짝 여부는 알려 주지 않는다.
	if in.Kex == nil {
		log.Printf("WebRTC offer %s: v0 거절(kex 없음)", clip(in.Device, 24))
		rtcErr(w, req, 426, "pq-required", "이 기기는 새 연결 방식만 쓸 수 있습니다. 앱(웹 화면)을 새로 고치세요")
		return
	}
	r.dropStalePendingMacs()
	r.mu.Lock()
	d := r.device(in.Device)
	var pub string
	pending := false
	if d != nil {
		pub, pending = d.Pub, d.Pending
	}
	r.mu.Unlock()
	// 서명 대상: T_offer(시각·두 공개 값·SDP)에 대한 sig2. 2분 넘은 offer는 버린다.
	offerText, sig := pqOfferText(in.TS, in.Kex, in.SDP), in.Sig2
	if d == nil || !verifySig(pub, offerText, sig) {
		rtcErr(w, req, 403, "unpaired", "짝 맺은 기기가 아닙니다")
		return
	}
	if abs64(time.Now().UnixMilli()-in.TS) > 120_000 { // 서명이 맞은 뒤에만 알려 준다(짝 정보는 지우지 말고 시계를 맞추라는 뜻)
		rtcErr(w, req, 403, "stale", "연결 요청 시각이 Mac 시계와 2분 넘게 다릅니다. 휴대폰 시계를 확인하세요")
		return
	}
	if pending {
		rtcErr(w, req, 403, "pending", "Mac의 「휴대폰 연결」 창에서 이 휴대폰을 승인해 주세요.")
		return
	}
	kp, err := pqEncap(in.Kex)
	if err != nil {
		rtcErr(w, req, 400, "bad-kex", "연결 요청의 키가 올바르지 않습니다: "+err.Error())
		return
	}
	// 같은 offer를 다시 보내 정상 연결을 끊는 것을 막는다(sig2마다 한 번만). kex를 지운 내리기는 위 426이 막는다.
	r.mu.Lock()
	for k, t := range r.seen {
		if time.Since(t) > 3*time.Minute {
			delete(r.seen, k)
		}
	}
	if _, dup := r.seen[sig]; dup {
		r.mu.Unlock()
		rtcErr(w, req, 409, "replayed", "이미 쓴 연결 요청입니다")
		return
	}
	r.seen[sig] = time.Now()
	r.mu.Unlock()
	t0 := time.Now()
	c, answer, err := r.accept(in.Device, in.SDP)
	if err != nil {
		rtcErr(w, req, 500, "accept-failed", "연결을 받지 못했습니다: "+err.Error())
		return
	}
	answerText := pqAnswerText(offerText, &kp.kex, answer)
	pc, err := kp.finish(offerText, answerText)
	if err != nil {
		c.close()
		rtcErr(w, req, 500, "accept-failed", "연결을 받지 못했습니다: "+err.Error())
		return
	}
	c.pq.Store(pc) // 휴대폰은 answer를 받은 뒤에야 채널을 열므로, 첫 메시지 전에 키가 있다
	out := map[string]any{"sdp": answer, "kex": kp.kex, "sig2": r.sign(answerText)}
	r.mu.Lock()
	old := r.conns[in.Device]
	r.conns[in.Device] = c
	if dd := r.device(in.Device); dd != nil {
		dd.LastSeen = time.Now()
		if dd.Kind == "" { // 옛 기록: 서명을 확인한 offer 요청 모양으로 종류를 배운다. 이름표와 사람 화면 권한(marks.go screenActor)에 쓴다. 비어 있을 때만 offer의 kind로 채우고, 이 길로는 mac이 될 수 없다
			dd.Kind = clientKind(in.Kind, req)
		}
		r.save()
	}
	r.mu.Unlock()
	if old != nil {
		old.close() // 다시 붙으면 옛 연결은 정리한다
	}
	log.Printf("WebRTC offer %s: answer %dms (pq true, build %s)", in.Device, time.Since(t0).Milliseconds(), buildTag(in.Build))
	writeJSON(w, out)
}

// rtcErr: 기기 서명 경로(offer·ice·activity)의 거절. 클라이언트는 code로 가르고, error는 화면 언어로 옮긴 문구다(규약 v2 7절).
// 한국어 문구가 그대로 들어가므로 예전 클라이언트의 문장 맞추기("짝 맺은 기기가 아닙니다")도 계속 맞는다.
func rtcErr(w http.ResponseWriter, req *http.Request, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": tr(langOf(req), msg), "code": code})
}

// markPQ: 이 기기와 v1으로 처음 프레임을 주고받은 기록(이름표·로그용). v0 offer는 12/5 S32부터 고정과 상관없이 받지 않는다.
func (r *RTC) markPQ(device string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d := r.device(device); d != nil && !d.PQ {
		d.PQ = true
		r.save()
		log.Printf("기기 %s: pq 고정(이제 v0 연결은 거절)", device)
	}
}

// POST /api/rtc/ice (기기 서명으로 확인): 휴대폰이 연결 전에 쓸 ICE 서버(TURN 임시 자격 포함)를 받는다.
func (r *RTC) iceHandler(w http.ResponseWriter, req *http.Request) {
	if r.s.localOnly.Load() {
		rtcErr(w, req, 403, "remote-off", "원격 접속을 끈 상태입니다(Mac 메뉴바에서 다시 켜세요)")
		return
	}
	if !r.s.sameOrigin(req) {
		rtcErr(w, req, 403, "bad-origin", "허용하지 않은 출처입니다")
		return
	}
	var in struct {
		Device, Sig string
		TS          int64
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<12)).Decode(&in); err != nil {
		rtcErr(w, req, 400, "bad-request", "요청 형식이 올바르지 않습니다")
		return
	}
	if !r.signedDevice(w, req, in.Device, in.TS, fmt.Sprintf("railpunch-ice\n%d", in.TS), in.Sig) {
		return
	}
	servers, ttl, _ := r.connectionICE()
	out := map[string]any{"iceServers": servers}
	if ttl > 0 { // TURN 자격이 끝날 때까지 남은 초(웹 iceCache.ts·iOS Link.swift가 「ttl−10분」까지 쓴다). STUN만이면 뺀다
		out["ttl"] = ttl
	}
	writeJSON(w, out)
}

// POST /api/rtc/activity (기기 서명으로 확인, railpun.ch 중계): Live Activity 토큰을 데이터 채널 없이 올린다.
// Mac이 push로 켠 활동의 update 토큰은 앱이 뒤에 있을 때(연결이 끊긴 채) 나오므로, 채널로만 받으면 Mac에 오지 못했다.
// 서명 글: "railpunch-activity\n<ts>\n<kind>\n<env>\n<token>"
func (r *RTC) activityHandler(w http.ResponseWriter, req *http.Request) {
	if r.s.localOnly.Load() {
		rtcErr(w, req, 403, "remote-off", "원격 접속을 끈 상태입니다(Mac 메뉴바에서 다시 켜세요)")
		return
	}
	if !r.s.sameOrigin(req) {
		rtcErr(w, req, 403, "bad-origin", "허용하지 않은 출처입니다")
		return
	}
	var in struct {
		Device, Sig, Token, Env, Kind string
		TS                            int64
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<12)).Decode(&in); err != nil {
		rtcErr(w, req, 400, "bad-request", "요청 형식이 올바르지 않습니다")
		return
	}
	msg := fmt.Sprintf("railpunch-activity\n%d\n%s\n%s\n%s", in.TS, in.Kind, in.Env, in.Token)
	if !r.signedDevice(w, req, in.Device, in.TS, msg, in.Sig) {
		return
	}
	if _, err := r.s.saveActToken(in.Token, in.Env, in.Kind, true); err != nil {
		rtcErr(w, req, 400, "bad-token", err.Error())
		return
	}
	log.Printf("Live Activity 토큰 받음(중계) %s …%s", in.Kind, tail8(in.Token))
	writeJSON(w, map[string]any{"ok": true})
}

// signedDevice: 기기 서명 경로(ice·activity)의 확인. 모르는 기기·서명 틀림은 unpaired, 서명은 맞는데 2분 넘으면 stale,
// 서명은 맞는데 Mac에서 아직 승인하지 않았으면 pending(offer처럼 ice·activity도 못 씀). 승인 여부는 서명을 확인한 뒤에만 알려 준다.
// (12/5: 승인 전 기기가 Live Activity 토큰을 올려 잠금 화면 푸시로 티켓 제목·질문을 받을 수 있던 틈을 막음)
func (r *RTC) signedDevice(w http.ResponseWriter, req *http.Request, device string, ts int64, msg, sig string) bool {
	r.mu.Lock()
	d := r.device(device)
	var pub string
	pending := false
	if d != nil {
		pub, pending = d.Pub, d.Pending
	}
	r.mu.Unlock()
	if d == nil || !verifySig(pub, msg, sig) {
		rtcErr(w, req, 403, "unpaired", "짝 맺은 기기가 아닙니다")
		return false
	}
	if abs64(time.Now().UnixMilli()-ts) > 120_000 {
		rtcErr(w, req, 403, "stale", "연결 요청 시각이 Mac 시계와 2분 넘게 다릅니다. 휴대폰 시계를 확인하세요")
		return false
	}
	if pending {
		rtcErr(w, req, 403, "pending", "Mac의 「휴대폰 연결」 창에서 이 휴대폰을 승인해 주세요.")
		return false
	}
	return true
}

// licenseBlocked: 배포판 체험이 끝났으면 휴대폰 원격 연결(짝 맺기·연결 요청)을 막는다(license.go).
func (r *RTC) licenseBlocked() (bool, string) {
	if r.s.lic == nil {
		return false, ""
	}
	no, _ := r.s.lic.blocked()
	return no, "Mac에서 Railpunch 상태를 확인하세요"
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func (r *RTC) accept(device, offerSDP string) (*rtcConn, string, error) {
	personal := r.turn.personalConfigured()
	servers, _, directOnly := r.connectionICEFor(personal)
	if directOnly {
		offerSDP = withoutRelayCandidates(offerSDP)
	}
	pc, err := r.api.NewPeerConnection(webrtc.Configuration{ICEServers: pionICE(servers)})
	if err != nil {
		return nil, "", err
	}
	c := &rtcConn{r: r, device: device, pc: pc, directOnly: directOnly, personalTURN: personal, subs: map[string]context.CancelFunc{}}
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() == rtcPingLabel { // 규약 2 ② 순서 없는 ping 채널(rtc_proto2.go). 옛 서버는 아래에서 버렸다
			c.pingDC.Store(dc)
			dc.OnMessage(c.onPing)
			dc.OnClose(func() { c.pingOff("closed") })
			return
		}
		if dc.Label() != "rp" {
			return
		}
		c.dc = dc
		c.dcOK.Store(true)
		dc.OnMessage(c.onMessage)
		dc.OnClose(func() { c.close() })
	})
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateConnected {
			go c.watchRelay()
		}
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			c.close()
		}
	})
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offerSDP}); err != nil {
		pc.Close()
		return nil, "", err
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		pc.Close()
		return nil, "", err
	}
	done := webrtc.GatheringCompletePromise(pc)
	// 인터넷 주소(srflx) 후보가 나오면 0.2초만 더 기다리고 보낸다. 중계 후보는 휴대폰 쪽 것으로 충분하다.
	srflx := make(chan struct{})
	var once sync.Once
	pc.OnICECandidate(func(cand *webrtc.ICECandidate) {
		if cand != nil && cand.Typ == webrtc.ICECandidateTypeSrflx {
			once.Do(func() { close(srflx) })
		}
	})
	if err := pc.SetLocalDescription(ans); err != nil {
		pc.Close()
		return nil, "", err
	}
	select { // 시제품: trickle 없이 한 번에 보낸다
	case <-done:
	case <-srflx:
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	case <-time.After(1500 * time.Millisecond):
	}
	return c, pc.LocalDescription().SDP, nil
}

// rtcConn은 기기 하나와의 연결이다. 데이터 채널 메시지:
//
//	휴대폰 → Mac (JSON):
//	  {"t":"req","id":7,"method":"GET","path":"/api/sessions","body":…}  기존 API 그대로
//	  {"t":"sub","s":"D-03","off":12345}  터미널 출력 받기(off부터, 다시 붙을 때 빠진 것만)
//	  {"t":"unsub","s":"D-03"} · {"t":"in","s":"D-03","d":"ls\r"} · {"t":"resize","s":"D-03","c":100,"r":30}
//	  {"t":"ping","ts":…}
//	Mac → 휴대폰:
//	  JSON {"t":"res","id":7,"status":200,"body":…} · {"t":"exit","s":"D-03"} · {"t":"pong","ts":…}
//	  바이너리 터미널 출력: 'o' · id 길이(1) · id · 끝 위치(8, 빅엔디언) · 출력
//	규약 2(rtc_proto2.go, 설계 문서): 휴대폰이 첫 메시지로 {"t":"caps","v":["frag1","ping1"]}를 보낸 연결만
//	  frag1: 64KB 넘는 JSON을 'f' · mid(4) · total(4) · off(4) · data(16KB까지) 조각으로
//	  ping1: 두 번째 채널 「rp-ping」(순서 없음·재전송 없음, 0xE2 프레임, pq_ping.go)으로 ping·pong, rp가 10초 조용하면 {"t":"tick"}
type rtcConn struct {
	personalTURN bool
	directOnly   bool
	r            *RTC
	device       string
	pc           *webrtc.PeerConnection
	dc           *webrtc.DataChannel
	mu           sync.Mutex
	subs         map[string]context.CancelFunc
	closed       atomic.Bool
	left         atomic.Bool            // 이 기기 기록을 지웠다(스스로 끊음·Mac 화면에서 지움, 12/12 i7). 닫히기 전 남은 틈에 오는 요청을 거절한다
	sent         atomic.Int64           // 보낸 바이트(데이터량 재기)
	relay        atomic.Bool            // 선택된 ICE 쌍이 TURN 중계(relay.go)
	lastIn       atomic.Int64           // 마지막 입력 시각(ms). Mac 기기 「입력 중」 표시(peer_worker.go)
	pq           atomic.Pointer[pqChan] // rp-pq1 키: 모든 메시지를 이 키로 감싼다(pq.go). 없으면 아무것도 주고받지 않는다(v0 평문은 12/5 S32에 지움)

	// ⑦ 일꾼: 마지막 입력이 주인을 거친 휴대폰이면 그 기기(아니면 nil)
	lastVia atomic.Pointer[viaTag]
	// 시험 전용: 있으면 감싸지 않고 여기로(데이터 채널 없이 휴대폰 쪽 프레임을 본다)
	sink   func([]byte)
	sinkMu sync.Mutex // sink 길에서도 만들기·보내기를 한 줄로(mid 차례)
	// 시험 전용: 있으면 rp-ping 대신 여기로(봉한 프레임)
	pingSink func([]byte)
	// 시험 전용: 있으면 dc.BufferedAmount 대신 이 값을 쓴다(rtc_buf.go)
	bufTest func() uint64
	// dcOK: dc를 정한 뒤 켠다. 다른 고루틴(일꾼 알림 notifyMaster 등)이 send할 때 dc 읽기 순서를 맞춘다
	dcOK atomic.Bool

	// 규약 2(rtc_proto2.go, 설계 문서)
	pingDC    atomic.Pointer[webrtc.DataChannel] // rp-ping(순서 없음). 있어도 ping1이 아니면 쓰지 않는다
	capsGot   atomic.Bool                        // caps는 연결마다 한 번만 받는다
	frag1     atomic.Bool                        // 64KB 넘는 JSON을 'f' 조각으로
	ping1     atomic.Bool                        // rp-ping으로 pong, rp로 tick
	mid       atomic.Uint32                      // 'f' 묶음 번호(보내기 잠금 안에서 1부터)
	lastSend  atomic.Int64                       // rp로 마지막 보낸 때(UnixNano), tick 판단
	pingFails atomic.Int32                       // rp-ping 복호 실패 수(3이면 ping1 끔)
	fragMu    sync.Mutex                         // 아래 둘(휴대폰 다시 모으기 상한을 서버가 먼저 지킨다)
	fragOpen  int                                // 다 보내지 않은 'f' 묶음 수(rtcFragMaxOpen까지)
	fragSum   int                                // 그 묶음들의 total 합(rtcFragMaxTotal까지)

	// 큰 res 로그: 다 나가기를 지켜볼 것들과, 지켜보는 고루틴(연결당 하나)이 도는지(rtc_buf.go)
	bigMu  sync.Mutex
	bigQ   []bigRes
	bigRun bool
}

func (c *rtcConn) close() {
	if c.closed.Swap(true) {
		return
	}
	c.mu.Lock()
	for _, cancel := range c.subs {
		cancel()
	}
	c.subs = map[string]context.CancelFunc{}
	c.mu.Unlock()
	_ = c.pc.Close()
	log.Printf("WebRTC 닫힘 %s (보낸 데이터 %d바이트)", c.device, c.sent.Load())
}

func (c *rtcConn) sendJSON(v any) {
	b, _ := json.Marshal(v)
	if err := c.sendMsg(b); errors.Is(err, errFragTooBig) { // res는 sendRes가 413으로 대신한다. 그 밖은 버리되 남긴다(⑥ nit ②)
		var t any
		if m, ok := v.(map[string]any); ok {
			t = m["t"]
		}
		rtcResLog("WebRTC %s: 32MB 넘는 메시지 버림(t %v, %dKB)", c.device, t, len(b)>>10)
	}
}

// send: 메시지 하나를 seq를 매기고 감싸서 바이너리로 보낸다(매기기와 보내기를 한 잠금 안에서 해 순서를 지킨다).
// text는 옛 v0 때 쓰던 인자로, 지금은 보지 않는다.
func (c *rtcConn) send(b []byte, text bool) error {
	return c.sendBuild(len(b), func() []byte { return b })
}

// sendBuild: send와 같고, 평문을 보내기 잠금 안에서 만든다(규약 2 'f' 첫 조각이 mid를 보내는 차례대로 매기게, rtc_proto2.go).
// n은 중계 대기에 쓸 대략의 크기.
func (c *rtcConn) sendBuild(n int, build func() []byte) error {
	if c.sink != nil {
		c.sinkMu.Lock()
		b := build()
		c.sink(append([]byte(nil), b...))
		c.sinkMu.Unlock()
		c.sent.Add(int64(len(b)))
		c.lastSend.Store(time.Now().UnixNano())
		return nil
	}
	if !c.dcOK.Load() {
		return errors.New("채널 없음")
	}
	dc := c.dc
	p := c.pq.Load()
	if p == nil {
		return errors.New("pq 키 없음(평문으로 보내지 않음)")
	}
	if !c.personalTURN && c.relay.Load() && c.r.relay != nil { // 중계 한도를 넘었으면 여기서 64KB/s로 기다린다
		c.r.relay.add(context.Background(), n+64, true)
	}
	p.sendMu.Lock()
	f, err := p.sealLocked(build())
	if err == nil {
		err = dc.Send(f)
	}
	p.sendMu.Unlock()
	if err != nil {
		if errors.Is(err, errPQSeqExhausted) {
			log.Printf("WebRTC %s: %v", c.device, err)
			go c.close()
		}
		return err
	}
	c.sent.Add(int64(len(f)))
	c.lastSend.Store(time.Now().UnixNano())
	return nil
}

type rtcMsg struct {
	T      string          `json:"t"`
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body"`
	Lang   string          `json:"lang"` // 화면 언어(X-Lang과 같다)
	S      string          `json:"s"`
	Off    int64           `json:"off"`
	D      string          `json:"d"`
	C      uint16          `json:"c"`
	R      uint16          `json:"r"`
	F      bool            `json:"f"`  // resize: 크기가 같아도 다시 그리게(처음 붙을 때만)
	TS     float64         `json:"ts"` // ping 시각. 웹 performance.now()·앱 ms가 소수라 int64면 메시지째 버려져 pong이 안 갔다(12/4)

	// ⑦ 주인 → 일꾼에만: 주인을 거친 휴대폰(peer_phone.go). 다른 연결이 실으면 보지 않는다
	Via *viaTag `json:"via"`
}

func (c *rtcConn) onMessage(m webrtc.DataChannelMessage) {
	data := m.Data
	if !c.personalTURN && c.relay.Load() && c.r.relay != nil {
		c.r.relay.add(context.Background(), len(data), false)
	}
	p := c.pq.Load()
	if p == nil { // 키 없이 온 프레임: v0 평문은 받지 않는다(S32)
		log.Printf("WebRTC %s: pq 키 없이 온 프레임 거절", c.device)
		go c.close()
		return
	}
	// v1: 텍스트나 0xE1이 아닌 바이너리, seq 어긋남, 복호 실패는 모두 끊는다(규약 v2 6절). 이유는 로그에 따로 남긴다.
	if m.IsString {
		log.Printf("WebRTC %s: pq 평문 프레임 거절(텍스트)", c.device)
		go c.close()
		return
	}
	pt, first, err := p.open(m.Data)
	if err != nil {
		log.Printf("WebRTC %s: %v → 끊음", c.device, err)
		go c.close()
		return
	}
	if first {
		c.r.markPQ(c.device) // 첫 프레임이 열린 뒤에야 고정한다(v1 버그로 한 번도 못 붙은 기기를 묶지 않게)
		// 푸시 열쇠는 v1 채널로만, 연결마다 같은 값으로 다시 보낸다(기기 저장소가 비워져도 돌아오게, pushseal.go)
		c.r.helloIfMac(c)
		if m := c.r.s.push.pushKeyMsg(c.device); m != nil {
			c.sendJSON(m)
			log.Printf("기기 %s: 푸시 열쇠 보냄(kid %v)", c.device, m["id"]) // 열쇠 값은 로그에 내지 않는다
		}
	}
	data = pt
	if c.dropIfLeft(data) { // 지운 기기(닫히기까지 2초 틈): in·take·resize·sub 등 모든 프레임을 버린다(검토 권고)
		return
	}
	// 여러 Mac 위키·git 자리: t만 먼저 보고 w.·g.이면 rtcMsg로 풀지 않고 넘긴다.
	// 맨 위 칸 타입이 rtcMsg와 부딪히면(예: "id"가 문자열) 통째로 버려지던 것(12/8 실기 w.ack)을 막는다.
	t, ok := peerMsgType(data)
	if ok {
		c.r.peerMessage(c, t, data)
		return
	}
	if t == "gate" { // 1.3.0 ③ 관문: 패스키·PIN은 이 E2E 채널로만(gate.go)
		c.r.s.gateFrame(c, data)
		return
	}
	if t == "caps" { // 규약 2 판 협상(rtc_proto2.go). 옛 서버는 아래 rtcMsg switch에서 버렸다
		c.onCaps(data)
		return
	}
	if t == "direct" { // ⑦ 휴대폰: 직접 짝이 있는 Mac 목록(rtcMsg 칸을 늘리지 않게 따로 푼다)
		c.r.setDirect(c.device, data)
		return
	}
	var msg rtcMsg
	if json.Unmarshal(data, &msg) != nil {
		return
	}
	// ⑦ 주인: 휴대폰이 「<일꾼 Mac id>/<세션 id>」를 보면 일꾼 다리로(peer_phone.go). 세션 id에는 「/」가 없다
	if strings.Contains(msg.S, "/") && (msg.T == "sub" || msg.T == "unsub" || msg.T == "in" || msg.T == "resize" || msg.T == "take") {
		c.phoneFrame(msg)
		return
	}
	// ⑦ 일꾼 2차: 주인이 실은 via(휴대폰을 거침)인데 「주인을 거친 휴대폰 허용」이 꺼졌으면 보기·입력을 받지 않는다
	via := c.viaFromMaster(msg.Via)
	if via != nil && msg.T != "req" && c.r.noVia() { // req는 request가 403 via-off로 답한다
		if msg.T == "sub" {
			c.sendJSON(map[string]any{"t": "exit", "s": msg.S})
		}
		return
	}
	switch msg.T {
	case "ping":
		c.sendJSON(map[string]any{"t": "pong", "ts": msg.TS})
	case "req":
		go c.request(msg)
	case "sub":
		c.subscribe(msg.S, msg.Off)
	case "unsub":
		c.mu.Lock()
		if cancel := c.subs[msg.S]; cancel != nil {
			cancel()
			delete(c.subs, msg.S)
		}
		c.mu.Unlock()
	case "in":
		if !c.canShell(msg.S) {
			return // 없는 세션
		}
		if sess := c.r.s.get(msg.S); sess != nil && sess.owns(c.key()) {
			if !c.phoneGateIn(sess, "input", via) { // 휴대폰 입력 관문(phonegate.go): 막힌 키는 버린다
				return
			}
			c.lastIn.Store(time.Now().UnixMilli())
			c.lastVia.Store(via)
			_ = sess.humanWrite([]byte(msg.D)) // 치던 글 기록(typing.go)
		}
	case "take": // 여기에서 조작하기(control.go). 크기를 같이 보낸다
		if sess := c.r.s.get(msg.S); sess != nil && c.phoneGateIn(sess, "input", via) && sess.take(c.key()) {
			sess.resize(msg.C, msg.R, true)
		}
	case "resize":
		if !c.canShell(msg.S) {
			return
		}
		if sess := c.r.s.get(msg.S); sess != nil && sess.owns(c.key()) {
			// 크기가 같으면 아무것도 안 한다. 예전엔 늘 한 줄 줄였다 되돌려(강제) 휴대폰이 크기를 보낼 때마다
			// Claude Code가 화면을 통째로 다시 그렸고, 한글 조합 중이면 글자가 끊겼다(12/4).
			sess.resize(msg.C, msg.R, msg.F)
		}
	}
}

// key·label: 조작권(control.go)에서 이 기기를 부르는 열쇠와 다른 기기에 보일 이름.
func (c *rtcConn) key() string { return "rtc:" + c.device }
func (c *rtcConn) label() string {
	c.r.mu.Lock()
	defer c.r.mu.Unlock()
	return deviceLabel(c.r.device(c.device))
}

// deviceLabel: 조작권 이름(S10, 사용자 요청). 브라우저는 기기를 가리지 않고 "Web"(번역하지 않는 고유 이름),
// 앱은 짝 맺을 때 받은 기기 이름, 종류를 모르는 옛 기록은 이름 그대로.
func deviceLabel(d *rtcDevice) string {
	if d == nil {
		return "휴대폰"
	}
	if d.Label != "" { // 1.3.0: 사용자가 붙인 이름이 먼저
		return d.Label
	}
	if d.Kind == "web" {
		return "Web"
	}
	if d.Name != "" {
		return d.Name
	}
	return "휴대폰"
}

// clientKind: 요청 본문의 kind 값(web|app)이 있으면 그것, 없으면 요청의 User-Agent로 가린다(Mac에 바로 온 요청만.
// railpun.ch를 거친 요청은 edge가 본문만 넘기므로 UA가 없다). 브라우저는 "Mozilla/", 앱(URLSession)은 "… CFNetwork/…". 둘 다 아니면 모름.
func clientKind(kind string, req *http.Request) string {
	if kind == "web" || kind == "app" {
		return kind
	}
	ua := req.UserAgent()
	switch {
	case strings.HasPrefix(ua, "Mozilla/"):
		return "web"
	case strings.Contains(ua, "CFNetwork"):
		return "app"
	}
	return ""
}

// canShell: 그 세션에 입력·크기 바꾸기를 할 수 있나.
func (c *rtcConn) canShell(id string) bool { return c.r.s.get(id) != nil }

type rtcAuthKey struct{}

// rtcPQKey: 데이터 채널 요청이 v1(rp-pq1) 채널로 왔는지(서버 안에서만 붙는 표시).
type rtcPQKey struct{}

// request는 기존 API를 그대로 부른다. 짝 맺은 기기라는 것은 연결할 때 서명으로 이미 확인했다.
// dropIfLeft: 기기 기록을 지운 연결이면 프레임을 버리고 true(12/12 i7, 검토 권고). 복호(seq)는 이미 끝난 뒤라 채널 순서는 그대로다.
// req만은 기다리는 쪽이 있어 403으로 답하고(request와 같은 글), 나머지(in·take·resize·sub·unsub·ping·관문·위키 등)는 말없이 버린다.
func (c *rtcConn) dropIfLeft(data []byte) bool {
	if !c.left.Load() {
		return false
	}
	var m struct {
		T  string `json:"t"`
		ID int64  `json:"id"`
	}
	if json.Unmarshal(data, &m) == nil && m.T == "req" {
		c.sendJSON(map[string]any{"t": "res", "id": m.ID, "status": 403, "body": "짝이 끊긴 기기입니다"})
	}
	return true
}

func (c *rtcConn) request(msg rtcMsg) {
	if c.left.Load() { // 기기 기록을 지운 연결(닫히기까지 2초 틈): 아무것도 받지 않는다
		c.sendJSON(map[string]any{"t": "res", "id": msg.ID, "status": 403, "body": "짝이 끊긴 기기입니다"})
		return
	}
	// /api/rtc/는 채널로 쓸 수 없다. 예외는 정확히 POST /api/rtc/leave 하나(기기가 스스로 짝 끊기, 12/12 i7 — 쿼리·다른 글자는 막힘).
	// 경유(via)는 아래 viaRequest의 허용 목록에서 다시 막히고, 핸들러(leave)도 한 번 더 막는다
	if i := strings.IndexByte(msg.Path, '#'); i >= 0 { // 조각은 서버로 가지 않는 부분이라 뗀다(httptest.NewRequest 때와 같음)
		msg.Path = msg.Path[:i]
	}
	if !channelReqOK(msg.Method, msg.Path) { // 잘못된 메서드·경로로 요청을 만들다 서버가 멈추지 않게, 정규화된 경로만(보안 점검 ③)
		c.sendJSON(map[string]any{"t": "res", "id": msg.ID, "status": 400, "body": "요청 형식이 올바르지 않습니다"})
		return
	}
	leave := msg.Method == "POST" && msg.Path == "/api/rtc/leave"
	if !strings.HasPrefix(msg.Path, "/api/") || (strings.HasPrefix(msg.Path, "/api/rtc/") && !leave) || strings.HasPrefix(msg.Path, "/api/hook/") || strings.HasPrefix(msg.Path, "/api/mcp/") {
		c.sendJSON(map[string]any{"t": "res", "id": msg.ID, "status": 403, "body": "이 경로는 쓸 수 없습니다"})
		return
	}
	method := msg.Method
	if method == "" {
		method = "GET"
	}
	// ⑦ 일꾼 2차: 주인이 via를 실었으면(휴대폰을 거침) 같은 허용 목록으로 다시 거르고, 감사·createdBy에 휴대폰을 남긴다
	path, via, st, why := c.viaRequest(msg, method)
	if st != 0 {
		c.sendJSON(map[string]any{"t": "res", "id": msg.ID, "status": st, "body": why})
		return
	}
	msg.Path = path
	body := strings.NewReader("")
	if len(msg.Body) > 0 && string(msg.Body) != "null" {
		body = strings.NewReader(string(msg.Body))
	}
	req, err := http.NewRequestWithContext(context.Background(), method, msg.Path, body)
	if err != nil {
		c.sendJSON(map[string]any{"t": "res", "id": msg.ID, "status": 400, "body": "요청 형식이 올바르지 않습니다"})
		return
	}
	req.RemoteAddr, req.Host = "192.0.2.1:1234", "railpunch.local" // httptest.NewRequest와 같은 모양(처리기가 비었다고 보지 않게)
	req = req.WithContext(context.WithValue(req.Context(), rtcAuthKey{}, c.device))
	req = req.WithContext(context.WithValue(req.Context(), rtcPQKey{}, c.pq.Load() != nil)) // v1(양자 내성) 채널인가(등급 원문, messages.go)
	if via != nil {
		req = req.WithContext(context.WithValue(req.Context(), viaCtxKey{}, via))
	}
	req.Header.Set("Content-Type", "application/json")
	if msg.Lang != "" {
		req.Header.Set("X-Lang", msg.Lang)
	}
	rec := httptest.NewRecorder()
	i18nErrors(c.r.s.mux).ServeHTTP(rec, req)
	var out any = rec.Body.String()
	if json.Valid(rec.Body.Bytes()) {
		out = json.RawMessage(rec.Body.Bytes())
	}
	c.sendRes(resRouteTag(req), rec.Code, map[string]any{"t": "res", "id": msg.ID, "status": rec.Code, "body": out})
}

// subscribe는 세션 출력을 off부터 보낸다. 보관 프로세스가 쥔 최근 출력보다 앞이면 남아 있는 처음부터.
func (c *rtcConn) subscribe(id string, off int64) {
	sess := c.r.s.get(id)
	if sess == nil {
		c.sendJSON(map[string]any{"t": "exit", "s": id})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	if old := c.subs[id]; old != nil {
		old()
	}
	c.subs[id] = cancel
	c.mu.Unlock()
	key := c.key()
	sess.attach(key, c.label()) // 크기 메시지보다 먼저(같은 고리에서 바로)
	go func() {
		defer sess.detach(key)
		ch, _ := sess.subscribe()
		defer sess.unsubscribe(ch)
		ctlSent := int64(-1)
		endSent := sess.decideEndVer()
		send := func() (bool, error) {
			if ver, owner, you := sess.ctl(key); ver != ctlSent {
				ctlSent = ver
				c.sendJSON(map[string]any{"t": "ctl", "s": id, "owner": owner, "you": you})
			}
			var ev map[string]any
			if ev, endSent = sess.decideEndFor("device:"+c.device, endSent); ev != nil { // 중대 결정이 끝난 까닭(decide.go)
				ev["t"], ev["s"] = "decide", id
				c.sendJSON(ev)
			}
			data, next, exited := sess.readFrom(off)
			off = next
			// 16KB 안쪽 'o' 조각으로, 휴대폰이 느리면 쌓인 양이 rtcBufHigh 아래로 내려갈 때까지 기다리며(sendOut)
			if err := c.sendOut(ctx, id, next, data); err != nil {
				return false, err
			}
			return exited, nil
		}
		for {
			exited, err := send()
			if err != nil {
				return
			}
			if exited {
				c.sendJSON(map[string]any{"t": "exit", "s": id})
				return
			}
			select {
			case <-ctx.Done():
				return
			case _, ok := <-ch:
				if !ok {
					_, _ = send()
					c.sendJSON(map[string]any{"t": "exit", "s": id})
					return
				}
			}
		}
	}()
}

// buildTag: offer의 build 값을 로그에 찍을 모양으로(영숫자만 8자까지, 없으면 「없음」). 신호 경로에서 바꿀 수 있는 값이라 로그를 어지럽히지 않게 거른다.
func buildTag(b string) string {
	var out []rune
	for _, r := range b {
		if len(out) == 8 {
			break
		}
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return "없음"
	}
	return string(out)
}

// channelReqOK: 채널 요청의 메서드·경로 검사(보안 점검 ③). 메서드는 다섯 가지, 경로는 /api/로 시작하고 정규화된 꼴
// (.. · // · 끝 / 없음, 조각·제어 문자 없음)만 받는다. 쿼리는 그대로 둔다.
func channelReqOK(method, raw string) bool {
	switch method {
	case "", "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		return false
	}
	if !strings.HasPrefix(raw, "/api/") || strings.ContainsAny(raw, "#\\ ") || strings.IndexFunc(raw, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return false
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host != "" || u.Path == "" || path.Clean(u.Path) != u.Path || u.RawPath != "" {
		return false
	}
	return true
}
