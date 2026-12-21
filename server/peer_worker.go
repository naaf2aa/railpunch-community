package main

// 여러 Mac 1.2.0 — 일꾼 쪽(설계 문서).
// 주인 Mac은 이 Mac의 기기 하나(kind "mac")로 붙는다. 휴대폰 기기와 같은 경로를 쓰고, 여기에는 Mac 기기에만 있는 규칙을 둔다.
//   - 짝 번호 용도(rtc.go pairing·pair), Mac 기기는 하나만, 주인이면서 일꾼은 안 됨(사슬 금지)
//   - 승인은 이 Mac 화면에서만(rtc.go approve, actor mac), 10분 안에 승인이 없으면 지움
//   - 첫 프레임 뒤 hello, w.·g. 메시지 자리, 주인이 스스로 빠지는 /api/peer/leave
//   - 메뉴바 「이 Mac을 다루는 Mac」의 보는 중·입력 중(activity)

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
)

// macPeerVer: Mac 짝 규약 판. 1 = Railpunch 1.2.0. 짝 요청·응답에 싣고, 낮거나 없으면 짝을 막는다.
const macPeerVer = 1

// multiMacInRelease: 배포판에서 여러 Mac을 켜는지. 1.2.0을 낼 때 true로 바꾼다(개발총괄 12/8 감춤 스위치).
const multiMacInRelease = false

// multiMac: features.multiMac. 개발판은 켬, 배포판은 multiMacInRelease. 꺼지면 /api/macs*·/api/peer/leave를 등록하지 않고
// 일꾼 입구(pairing?purpose=worker, kind mac 짝)도 404.
func (s *Server) multiMac() bool {
	return s.edition != "release" || multiMacInRelease
}

// features: /api/system의 features(화면이 켜진 기능만 그린다).
func (s *Server) features() map[string]bool {
	return map[string]bool{"multiMac": s.multiMac()}
}

// macPendingTTL: Mac 기기를 이 시간 안에 승인하지 않으면 지운다.
const macPendingTTL = 10 * time.Minute

// phonePendingTTL: 휴대폰·웹 기기를 이 시간 안에 승인하지 않으면 지운다(1.3.0 짝 5대 제한, 결정/짝 기기 5대 제한과 팀 판 후보).
const phonePendingTTL = 24 * time.Hour

// workerBlocked: 이 Mac이 일꾼이 될 수 없는 까닭(없으면 빈 값).
func (r *RTC) workerBlocked() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.workerBlockedLocked()
}

// 역할 확인과 자리 확보는 같은 잠금에서 한다. 안내 서버에 접속하는 동안 잠금은 놓는다.
func (r *RTC) reserveController() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if msg := r.workerBlockedLocked(); msg != "" {
		return msg
	}
	r.pairingOut = true
	return ""
}

func (r *RTC) releaseController() {
	r.mu.Lock()
	r.pairingOut = false
	r.mu.Unlock()
}

func (r *RTC) workerBlockedLocked() string {
	if r.pairingOut {
		return "다른 컴퓨터와 연결 중입니다. 연결이 끝난 뒤 다시 시도하세요."
	}
	for _, d := range r.devices {
		if d.Kind == "mac" {
			return "이미 다른 컴퓨터(" + d.Name + ")에서 이 컴퓨터를 제어하고 있습니다. 먼저 기존 연결을 끊으세요."
		}
	}
	if r.s.macs != nil && r.s.macs.count() > 0 {
		return "이 컴퓨터를 포함해 최대 2대까지 연결할 수 있습니다. 먼저 기존 연결을 해제하세요."
	}
	return ""
}

// hasMacDevice: 이 Mac을 다루는 Mac이 있나(있으면 이 Mac은 주인이 될 수 없다).
func (r *RTC) hasMacDevice() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.devices {
		if d.Kind == "mac" {
			return true
		}
	}
	return false
}

// dropStalePendingMacs: 승인 없이 오래된 기기를 지운다. Mac 기기는 10분, 휴대폰·웹은 24시간(1.3.0).
func (r *RTC) dropStalePendingMacs() {
	r.mu.Lock()
	gone := r.dropStalePendingLocked()
	r.mu.Unlock()
	for _, id := range gone {
		r.s.audit.log("mac", "forget", id, "pending-expired")
	}
}

// dropStalePendingLocked: r.mu를 잡은 채로. 지운 번호를 돌려주고, 감사 기록은 부르는 쪽이 잠금 밖에서 남긴다.
func (r *RTC) dropStalePendingLocked() []string {
	keep := r.devices[:0]
	var gone []rtcDevice
	for _, d := range r.devices {
		ttl := phonePendingTTL
		if d.Kind == "mac" {
			ttl = macPendingTTL
		}
		if d.Pending && time.Since(d.PairedAt) > ttl {
			gone = append(gone, d)
			continue
		}
		keep = append(keep, d)
	}
	r.devices = keep
	if len(gone) == 0 {
		return nil
	}
	r.save()
	ids := make([]string, 0, len(gone))
	for _, d := range gone {
		ids = append(ids, d.ID)
		if d.Kind == "mac" {
			log.Printf("Mac 기기 지움: %s (10분 안에 승인하지 않음)", d.ID)
		} else {
			log.Printf("기기 지움: %s (%s, 24시간 안에 승인하지 않음)", d.ID, d.Kind)
		}
	}
	return ids
}

func (r *RTC) kindOf(device string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d := r.device(device); d != nil {
		return d.Kind
	}
	return ""
}

// helloIfMac: Mac 기기와 첫 프레임이 열리면 이 Mac 이름과 할 수 있는 것을 알린다.
func (r *RTC) helloIfMac(c *rtcConn) {
	if r.kindOf(c.device) != "mac" {
		return
	}
	caps := []string{"sessions"}
	if r.peerMsg.Load() != nil {
		caps = append(caps, "peer-msg")
	}
	if extra := r.peerCaps.Load(); extra != nil && r.s.multiMac() {
		caps = append(caps, (*extra)...)
	}
	c.sendJSON(map[string]any{"t": "hello", "v": macPeerVer, "name": macName(), "caps": caps, "noVia": r.noVia()})
}

// peerMsgType: 풀린 JSON의 t만 본다. w.·g.로 시작하면 (t, true). 받는 곳이 전체 구조체로 풀기 전에 가른다.
func peerMsgType(b []byte) (string, bool) {
	var h struct {
		T string `json:"t"`
	}
	if json.Unmarshal(b, &h) != nil {
		return "", false
	}
	return h.T, strings.HasPrefix(h.T, "w.") || strings.HasPrefix(h.T, "g.")
}

// peerMessage: w.·g. 메시지. Mac 기기가 아니면 버린다. 받는 곳이 없으면 버린다.
func (r *RTC) peerMessage(c *rtcConn, t string, raw []byte) {
	if !r.s.multiMac() || r.kindOf(c.device) != "mac" {
		log.Printf("WebRTC %s: Mac 기기가 아닌 곳에서 온 %s 메시지 버림", c.device, clip(t, 16))
		return
	}
	if f := r.peerMsg.Load(); f != nil {
		(*f)(c, t, raw)
	}
}

// sendWait: 일꾼 → 주인 Mac. send와 같되 데이터 채널에 1MB 넘게 쌓여 있으면 줄 때까지 기다린다(큰 파일 조각용).
func (c *rtcConn) sendWait(ctx context.Context, b []byte) error {
	if c.dc == nil {
		return errors.New("채널 없음")
	}
	if err := waitBuffered(ctx, c.dc); err != nil {
		return err
	}
	return c.send(b, false)
}

// macActivity: Mac 기기마다 보는 세션 수와 마지막 입력 시각(메뉴바 「지금 보는 중/입력 중」).
func macActivity(devs []rtcDevice, conns map[string]*rtcConn) map[string]any {
	out := map[string]any{}
	for _, d := range devs {
		if d.Kind != "mac" {
			continue
		}
		c := conns[d.ID]
		if c == nil {
			out[d.ID] = map[string]any{"viewing": 0, "typingAt": 0}
			continue
		}
		c.mu.Lock()
		n := len(c.subs)
		c.mu.Unlock()
		a := map[string]any{"viewing": n, "typingAt": c.lastIn.Load()}
		if v := c.lastVia.Load(); v != nil { // ⑦: 마지막 입력이 주인을 거친 휴대폰이면 그 이름(메뉴바 「휴대폰 ‘…’을 거쳐」)
			a["via"] = v.Name
		}
		out[d.ID] = a
	}
	return out
}

// POST /api/peer/leave: 주인 Mac이 스스로 빠진다(주인에서 「이 일꾼 빼기」). Mac 기기만 부를 수 있다.
func (r *RTC) peerLeave(w http.ResponseWriter, req *http.Request) {
	actor := actorOf(req)
	id, ok := strings.CutPrefix(actor, "device:")
	if !ok || r.kindOf(id) != "mac" {
		http.Error(w, "다루는 Mac만 부를 수 있습니다", 403)
		return
	}
	r.mu.Lock()
	keep := r.devices[:0]
	for _, d := range r.devices {
		if d.ID != id {
			keep = append(keep, d)
		}
	}
	r.devices = keep
	r.save()
	c := r.conns[id]
	delete(r.conns, id)
	r.mu.Unlock()
	log.Printf("Mac 기기 지움: %s (주인이 뺌)", id)
	r.s.audit.log(actor, "forget", id, "peer-leave")
	writeJSON(w, map[string]bool{"ok": true})
	if c != nil { // 답이 나간 뒤에 닫는다
		go func() { time.Sleep(300 * time.Millisecond); c.close() }()
	}
}

// otherMacTicket: 「M2·R-03」처럼 Mac 머리글자가 붙은 세션 번호(화면 표기, R-58 확인 전이라 ·과 공백·:을 모두 본다).
func otherMacTicket(to string) bool {
	for _, sep := range []string{"·", " ", ":"} {
		if pre, rest, ok := strings.Cut(to, sep); ok && shortRe.MatchString(pre) && rest != "" {
			return true
		}
	}
	return false
}
