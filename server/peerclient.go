package main

// 여러 Mac 1.2.0 — 주인 쪽 연결(설계 문서 2·5·7절).
// 휴대폰 web/src/rtcLink.ts의 Go판: 이 Mac이 일꾼 Mac의 기기(kind mac)로서 offer를 내고, rp-pq1 키를 만들고,
// 데이터 채널 rp로 일꾼 API(req)와 터미널(sub·in·resize·take)을 쓴다.

import (
	"context"
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

// 링크 상태(GET /api/macs의 state, license는 일꾼이 402)
const (
	linkConfirm = "confirm" // 이 Mac에서 지문 확인 전
	linkPending = "pending" // 일꾼 화면 승인 기다림
	linkOnline  = "online"
	linkOffline = "offline"
	linkRevoked = "revoked" // 일꾼이 끊음(다시 짝을 맺어야 함)
	linkLicense = "license" // 일꾼 라이선스·체험이 막혀 연결을 거절함(402). 일꾼 Mac에서 상태 확인
)

var errLinkDown = errors.New("그 Mac과 연결이 끊겨 있습니다. 다시 연결되면 이어서 할 수 있습니다.")

type linkRes struct {
	Status int
	Body   json.RawMessage
}

// macLink: 일꾼 Mac 하나와의 연결. run이 끊기면 다시 붙는다.
type macLink struct {
	h  *macHub
	id string // 일꾼 Mac id

	mu    sync.Mutex
	pc    *webrtc.PeerConnection
	dc    *webrtc.DataChannel
	pq    *pqChan
	state string
	since time.Time
	hello struct {
		Name string
		Caps []string
	}
	waits   map[int64]chan linkRes
	bridges map[string]map[*bridge]struct{} // 세션 → 보는 다리
	closed  chan struct{}                   // 지금 연결이 닫히면 닫힘

	nextID       atomic.Int64
	rtt          atomic.Int64
	lastPong     atomic.Int64
	personalTURN atomic.Bool
	relay        atomic.Bool
	noVia        atomic.Bool // 일꾼이 「주인을 거친 휴대폰 허용」을 껐다(hello noVia). 휴대폰 다리를 걸지 않는다
	notes        noteLimit   // ⑦ 일꾼 세션 알림 횟수 한도(링크당, peer_notify.go)
	stop         chan struct{}
	stopOnce     sync.Once
	wake         chan struct{}
}

func newMacLink(h *macHub, id string) *macLink {
	return &macLink{h: h, id: id, state: linkOffline, since: time.Now(), waits: map[int64]chan linkRes{}, bridges: map[string]map[*bridge]struct{}{}, stop: make(chan struct{}), wake: make(chan struct{}, 1)}
}

func (l *macLink) setState(st string) {
	l.mu.Lock()
	changed := l.state != st
	if changed {
		l.state, l.since = st, time.Now()
	}
	l.mu.Unlock()
	if changed {
		log.Printf("일꾼 Mac %s: %s", l.id, st)
	}
}

func (l *macLink) status() (string, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state == linkOnline && !l.connectedLocked() {
		return linkOffline, l.since
	}
	return l.state, l.since
}

func (l *macLink) connectedLocked() bool {
	if l.dc == nil || l.dc.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	select {
	case <-l.closed:
		return false
	default:
		return true
	}
}

// 상대 서버가 재시작해도 WebRTC 닫힘 통지는 늦게 올 수 있다.
// 실제 요청과 같은 암호화 채널로 읽기만 하는 API를 왕복한다.
func (l *macLink) healthy(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	res, err := l.call(ctx, "GET", "/api/health", nil, "")
	return err == nil && res.Status == 200
}

func (l *macLink) shutdown() {
	l.stopOnce.Do(func() { close(l.stop) })
	l.drop()
}

// kick: 기다리는 중이면 바로 다시 해 본다(확인 직후·원격 다시 켬).
func (l *macLink) kick() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// run: 확인된 일꾼에 붙어 있게 한다. 1→2→4→8→15→30초 간격으로 다시.
func (l *macLink) run() {
	backoff := time.Second
	for {
		select {
		case <-l.stop:
			return
		default:
		}
		rec, ok := l.h.rec(l.id)
		wait := backoff
		switch {
		case !ok:
			return
		case rec.Revoked:
			l.setState(linkRevoked)
			wait = time.Hour
		case !rec.Confirmed:
			l.setState(linkConfirm)
			wait = time.Hour
		case l.h.s.localOnly.Load():
			l.setState(linkOffline)
			wait = time.Hour
		default:
			err := l.connect(rec)
			if err == nil {
				backoff = time.Second
				l.waitClosed()
				l.drop() // 이전 연결 정리를 끝낸 뒤에만 다음 연결을 설치한다.
				l.setState(linkOffline)
				continue
			}
			var ce *codeErr
			if errors.As(err, &ce) {
				switch ce.code {
				case "unpaired":
					l.h.markRevoked(l.id)
					continue
				case "pending":
					l.setState(linkPending)
					wait = 3 * time.Second
				case "license": // offline으로만 보이면 원인을 못 찾는다(감사). 5분마다 다시 해 본다
					l.setState(linkLicense)
					wait = 5 * time.Minute
				}
			}
			if st, _ := l.status(); st != linkPending && st != linkLicense {
				l.setState(linkOffline)
			}
			log.Printf("일꾼 Mac %s에 붙지 못함: %v (%s 뒤 다시)", l.id, err, wait)
			backoff = min(backoff*2, 30*time.Second)
			if backoff == 16*time.Second {
				backoff = 15 * time.Second
			}
		}
		select {
		case <-l.stop:
			return
		case <-l.wake:
		case <-time.After(wait):
		}
	}
}

func (l *macLink) waitClosed() {
	l.mu.Lock()
	ch := l.closed
	l.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case <-ch:
	case <-l.stop:
	}
}

// codeErr: 일꾼(또는 안내 서버)이 돌려준 거절 code(unpaired·pending·remote-off…).
type codeErr struct {
	status int
	code   string
	msg    string
}

func (e *codeErr) Error() string { return fmt.Sprintf("%d %s %s", e.status, e.code, e.msg) }

// peerConfig: 일꾼 연결 설정. 개발판 시험 전용 RAILPUNCH_PEER_RELAY=1이면 중계(TURN) 후보만 써서
// 같은 망의 두 Mac에서도 중계 사용량을 잴 수 있다(12/12 중간 점검). 배포판은 보지 않는다.
func (h *macHub) peerConfig(ice []webrtc.ICEServer) webrtc.Configuration {
	c := webrtc.Configuration{ICEServers: ice}
	if h.s.edition == "dev" && envOr("PEER_RELAY", "") == "1" {
		c.ICETransportPolicy = webrtc.ICETransportPolicyRelay
	}
	return c
}

// connect: offer를 내고 answer를 확인한 뒤 채널이 열릴 때까지 기다린다.
func (l *macLink) connect(rec workerRec) error {
	rtc := l.h.s.rtc
	personal := rtc.turn.personalConfigured()
	l.personalTURN.Store(personal)
	servers, _, _ := rtc.connectionICEFor(personal)
	pc, err := rtc.api.NewPeerConnection(l.h.peerConfig(pionICE(servers)))
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			pc.Close()
		}
	}()
	dc, err := pc.CreateDataChannel("rp", nil)
	if err != nil {
		return err
	}
	// 버리는 키 둘: X25519, ML-KEM-768(휴대폰 newKex와 같다)
	xk, err := ecdh.X25519().GenerateKey(nil)
	if err != nil {
		return err
	}
	dk, err := mlkem.GenerateKey768()
	if err != nil {
		return err
	}
	kex := &pqKex{V: 1, X: base64.StdEncoding.EncodeToString(xk.PublicKey().Bytes()), K: base64.StdEncoding.EncodeToString(dk.EncapsulationKey().Bytes())}
	off, err := pc.CreateOffer(nil)
	if err != nil {
		return err
	}
	done := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(off); err != nil {
		return err
	}
	select { // trickle 없이 한 번에(일꾼 accept와 같은 방식). 다 못 모아도 2초면 보낸다
	case <-done:
	case <-time.After(2 * time.Second):
	}
	sdp := pc.LocalDescription().SDP
	ts := time.Now().UnixMilli()
	offerText := pqOfferText(ts, kex, sdp)
	body, _ := json.Marshal(map[string]any{"device": rec.Device, "sdp": sdp, "sig2": rtc.sign(offerText), "ts": ts, "kex": kex, "kind": "mac", "build": "mac"})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, out, err := l.h.signal(ctx, "/api/rtc/offer", l.id, body)
	if err != nil {
		return err
	}
	if st != 200 {
		var e struct{ Error, Code string }
		_ = json.Unmarshal(out, &e)
		return &codeErr{status: st, code: e.Code, msg: clip(e.Error, 200)}
	}
	var ans struct {
		SDP  string `json:"sdp"`
		Kex  *pqKex `json:"kex"`
		Sig2 string `json:"sig2"`
	}
	if json.Unmarshal(out, &ans) != nil || ans.Kex == nil || ans.Kex.V != 1 || ans.Sig2 == "" {
		return errors.New("일꾼 답 형식이 올바르지 않습니다(kex 없음)")
	}
	answerText := pqAnswerText(offerText, ans.Kex, ans.SDP)
	if !verifySig(rec.Pub, answerText, ans.Sig2) { // 짝 맺을 때 지문을 맞춘 일꾼 열쇠로만
		return errors.New("일꾼 답 서명이 맞지 않습니다")
	}
	ch, err := pqDecap(dk, xk, ans.Kex, offerText, answerText)
	if err != nil {
		return err
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ans.SDP}); err != nil {
		return err
	}
	opened := make(chan struct{})
	closed := make(chan struct{})
	var closeOnce sync.Once
	closeNow := func() { closeOnce.Do(func() { close(closed) }) }
	dc.OnOpen(func() { close(opened) })
	dc.OnClose(closeNow)
	dc.OnMessage(func(m webrtc.DataChannelMessage) { l.onMessage(ch, m, closeNow) })
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateConnected {
			go l.watchRelay(pc)
		}
		if s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateClosed {
			closeNow()
		}
	})
	select {
	case <-opened:
	case <-closed:
		return errors.New("채널이 열리기 전에 닫힘")
	case <-time.After(15 * time.Second):
		return errors.New("채널이 15초 안에 열리지 않음")
	case <-l.stop:
		return errors.New("멈춤")
	}
	ok = true
	l.mu.Lock()
	l.pc, l.dc, l.pq, l.closed = pc, dc, ch, closed
	l.mu.Unlock()
	if !l.healthy(ctx) {
		l.drop()
		return errLinkDown
	}
	l.mu.Lock()
	sessions := make([]string, 0, len(l.bridges))
	for sid := range l.bridges {
		sessions = append(sessions, sid)
	}
	l.mu.Unlock()
	l.lastPong.Store(time.Now().UnixMilli())
	l.setState(linkOnline)
	l.h.touchSeen(l.id)
	go l.pingLoop(closed, ch)
	for _, sid := range sessions { // 다시 붙음: 보던 세션을 빠진 곳부터 이어 받기
		l.resub(sid)
		l.broadcast(sid, linkMsg(linkOnline))
	}
	return nil
}

// pqDecap: 주인(offer 쪽) 키 교환 끝내기. 보내기 = phone->mac(pm), 받기 = mac->phone(mp). pq.go pqEncap의 짝.
func pqDecap(dk *mlkem.DecapsulationKey768, xk *ecdh.PrivateKey, ans *pqKex, offerText, answerText string) (*pqChan, error) {
	px, err := base64.StdEncoding.DecodeString(ans.X)
	if err != nil || len(px) != 32 {
		return nil, errors.New("answer kex.x가 올바르지 않습니다")
	}
	ct, err := base64.StdEncoding.DecodeString(ans.C)
	if err != nil || len(ct) != mlkem.CiphertextSize768 {
		return nil, errors.New("answer kex.c가 올바르지 않습니다")
	}
	ppub, err := ecdh.X25519().NewPublicKey(px)
	if err != nil {
		return nil, errors.New("answer kex.x가 올바르지 않습니다")
	}
	ssX, err := xk.ECDH(ppub)
	if err != nil || subtle.ConstantTimeCompare(ssX, make([]byte, 32)) == 1 {
		return nil, errors.New("X25519 결과가 올바르지 않습니다")
	}
	ssK, err := dk.Decapsulate(ct)
	if err != nil {
		return nil, err
	}
	pm, mp, err := pqDerive(ssK, ssX, offerText, answerText)
	clear(ssK)
	clear(ssX)
	if err != nil {
		return nil, err
	}
	return newPQChan(pm, mp)
}

// drop: 지금 연결을 닫고, 기다리던 요청을 끝내고, 보던 다리에 「연결 끊김」을 알린다.
func (l *macLink) drop() {
	l.dropIfCurrent(nil)
}

func (l *macLink) dropIfCurrent(expected *pqChan) {
	l.mu.Lock()
	if expected != nil && expected != l.pq {
		l.mu.Unlock()
		return
	}
	pc := l.pc
	l.pc, l.dc, l.pq = nil, nil, nil
	l.waits = map[int64]chan linkRes{} // 기다리던 call은 closed 채널로 끝난다(여기서 닫지 않음: res와 겹치면 닫힌 채널에 보냄)
	sessions := make([]string, 0, len(l.bridges))
	for sid := range l.bridges {
		sessions = append(sessions, sid)
	}
	l.mu.Unlock()
	if pc == nil {
		return
	}
	_ = pc.Close()
	for _, sid := range sessions {
		l.broadcast(sid, linkMsg(linkOffline))
	}
}

func (l *macLink) watchRelay(pc *webrtc.PeerConnection) {
	sctp := pc.SCTP()
	if sctp == nil || sctp.Transport() == nil || sctp.Transport().ICETransport() == nil {
		return
	}
	it := sctp.Transport().ICETransport()
	set := func(p *webrtc.ICECandidatePair) {
		r := isRelayPair(p)
		if l.relay.Swap(r) != r {
			log.Printf("일꾼 Mac %s: %s", l.id, map[bool]string{true: "TURN 중계로 연결", false: "직접 연결"}[r])
		}
	}
	it.OnSelectedCandidatePairChange(set)
	if p, err := it.GetSelectedCandidatePair(); err == nil {
		set(p)
	}
}

// send: 메시지 하나를 rp-pq1로 감싸 보낸다. 중계면 이 Mac 한도에 센다(relay.go).
func (l *macLink) send(b []byte) error {
	l.mu.Lock()
	dc, p := l.dc, l.pq
	l.mu.Unlock()
	return l.sendOn(dc, p, b)
}

func (l *macLink) sendOn(dc *webrtc.DataChannel, p *pqChan, b []byte) error {
	if dc == nil || p == nil {
		return errLinkDown
	}
	if !l.personalTURN.Load() && l.relay.Load() && l.h.s.rtc.relay != nil {
		l.h.s.rtc.relay.add(context.Background(), len(b)+64, true)
	}
	p.sendMu.Lock()
	f, err := p.sealLocked(b)
	if err == nil {
		err = dc.Send(f)
	}
	p.sendMu.Unlock()
	if errors.Is(err, errPQSeqExhausted) {
		go l.dropIfCurrent(p)
	}
	return err
}

func (l *macLink) sendJSON(v any) error {
	b, _ := json.Marshal(v)
	return l.send(b)
}

// call: 일꾼 API 하나(req → res). 25초 안에 답이 없거나 끊기면 오류.
func (l *macLink) call(ctx context.Context, method, path string, body []byte, lang string) (linkRes, error) {
	return l.callVia(ctx, method, path, body, lang, nil)
}

// callVia: call과 같되 휴대폰을 거친 요청이면 via를 싣는다(⑦, 일꾼이 허용 목록으로 2차 검사).
func (l *macLink) callVia(ctx context.Context, method, path string, body []byte, lang string, via *viaTag) (linkRes, error) {
	id := l.nextID.Add(1)
	ch := make(chan linkRes, 1)
	l.mu.Lock()
	if !l.connectedLocked() {
		l.mu.Unlock()
		return linkRes{}, errLinkDown
	}
	l.waits[id] = ch
	closed, dc, p := l.closed, l.dc, l.pq
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.waits, id)
		l.mu.Unlock()
	}()
	msg := map[string]any{"t": "req", "id": id, "method": method, "path": path, "lang": lang}
	if via != nil {
		msg["via"] = via
	}
	if len(body) > 0 {
		if json.Valid(body) {
			msg["body"] = json.RawMessage(body)
		} else {
			return linkRes{}, errors.New("본문은 JSON이어야 합니다")
		}
	}
	// 응답 대기를 등록한 연결로만 보낸다. 도중에 다시 붙은 연결로 POST가 넘어가면 안 된다.
	b, err := json.Marshal(msg)
	if err != nil {
		return linkRes{}, err
	}
	if err := l.sendOn(dc, p, b); err != nil {
		return linkRes{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	select {
	case r := <-ch:
		return r, nil
	case <-closed:
		return linkRes{}, errLinkDown
	case <-ctx.Done():
		return linkRes{}, errors.New("일꾼 Mac이 25초 안에 답하지 않았습니다")
	}
}

// onMessage: 일꾼에서 온 프레임. 형식·seq·복호가 틀리면 끊는다(규약 v2 6절).
func (l *macLink) onMessage(ch *pqChan, m webrtc.DataChannelMessage, closeNow func()) {
	if !l.personalTURN.Load() && l.relay.Load() && l.h.s.rtc.relay != nil {
		l.h.s.rtc.relay.add(context.Background(), len(m.Data), false)
	}
	if m.IsString {
		log.Printf("일꾼 Mac %s: 평문 프레임 → 끊음", l.id)
		go closeNow()
		return
	}
	pt, _, err := ch.open(m.Data)
	if err != nil {
		log.Printf("일꾼 Mac %s: %v → 끊음", l.id, err)
		go closeNow()
		return
	}
	if len(pt) > 0 && pt[0] == 'o' { // 터미널 출력: 'o' · id 길이 · id · 끝 위치(8) · 출력
		if len(pt) < 2 || len(pt) < 2+int(pt[1])+8 {
			return
		}
		n := int(pt[1])
		sid := string(pt[2 : 2+n])
		end := int64(binary.BigEndian.Uint64(pt[2+n : 10+n]))
		l.output(sid, end, pt[10+n:])
		return
	}
	t, ok := peerMsgType(pt)
	if ok { // 전체 구조체로 풀기 전에 가른다(맨 위 칸 타입 부딪힘으로 버려지지 않게, 12/8 실기)
		if f := l.h.peerMsg.Load(); f != nil {
			(*f)(l, t, pt)
		}
		return
	}
	if t == "notify" { // ⑦ 일꾼 세션 질문·끝남: 휴대폰에 대신 보낸다(peer_notify.go)
		go l.relayNotify(pt)
		return
	}
	var msg struct {
		T      string          `json:"t"`
		ID     int64           `json:"id"`
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
		S      string          `json:"s"`
		Owner  json.RawMessage `json:"owner"`
		You    bool            `json:"you"`
		TS     float64         `json:"ts"`
		Name   string          `json:"name"`
		Caps   []string        `json:"caps"`
		NoVia  bool            `json:"noVia"`
	}
	if json.Unmarshal(pt, &msg) != nil {
		return
	}
	switch msg.T {
	case "res":
		l.mu.Lock()
		w := l.waits[msg.ID]
		delete(l.waits, msg.ID)
		l.mu.Unlock()
		if w != nil {
			w <- linkRes{Status: msg.Status, Body: msg.Body}
		}
	case "pong":
		l.lastPong.Store(time.Now().UnixMilli())
		l.rtt.Store(time.Now().UnixMilli() - int64(msg.TS))
	case "hello":
		l.mu.Lock()
		l.hello.Name, l.hello.Caps = clip(msg.Name, 60), msg.Caps
		l.mu.Unlock()
		l.h.learnName(l.id, clip(msg.Name, 60))
		if l.noVia.Swap(msg.NoVia) != msg.NoVia && msg.NoVia {
			l.exitPhones() // 일꾼이 「주인을 거친 휴대폰 허용」을 껐다
		}
	case "ctl":
		b, _ := json.Marshal(map[string]any{"type": "ctl", "owner": msg.Owner, "you": msg.You})
		l.broadcast(msg.S, b)
	case "exit":
		l.exited(msg.S)
	}
}

// hasCap: 일꾼 hello가 알린 할 수 있는 것(wiki1·git1 등). hello 전이면 false.
func (l *macLink) hasCap(c string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.hello.Caps, c)
}

// sendWait: send와 같되 데이터 채널에 1MB 넘게 쌓여 있으면 줄 때까지 기다린다(큰 파일 조각용).
func (l *macLink) sendWait(ctx context.Context, b []byte) error {
	l.mu.Lock()
	dc := l.dc
	l.mu.Unlock()
	if dc == nil {
		return errLinkDown
	}
	if err := waitBuffered(ctx, dc); err != nil {
		return err
	}
	return l.send(b)
}

// waitBuffered: 데이터 채널 BufferedAmount가 1MB 아래로 내려갈 때까지 20ms씩 기다린다.
func waitBuffered(ctx context.Context, dc *webrtc.DataChannel) error {
	for dc.BufferedAmount() > 1<<20 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return nil
}

// pingLoop: 누가 보고 있으면 2초(5초 무응답이면 끊김), 아무도 안 보면 15초(30초).
func (l *macLink) pingLoop(closed chan struct{}, ch *pqChan) {
	for {
		every, dead := 15*time.Second, 30*time.Second
		if l.watching() {
			every, dead = 2*time.Second, 5*time.Second
		}
		select {
		case <-closed:
			return
		case <-l.stop:
			return
		case <-time.After(every):
		}
		if time.Now().UnixMilli()-l.lastPong.Load() > dead.Milliseconds()+every.Milliseconds() {
			log.Printf("일꾼 Mac %s: 확인 신호 답 없음 → 끊음", l.id)
			l.dropIfCurrent(ch)
			return
		}
		_ = l.sendJSON(map[string]any{"t": "ping", "ts": time.Now().UnixMilli(), "idle": every > 2*time.Second})
	}
}

// watching: 다리가 열려 있거나 주인 화면이 10초 안에 목록을 봤나.
func (l *macLink) watching() bool {
	l.mu.Lock()
	n := len(l.bridges)
	l.mu.Unlock()
	return n > 0 || time.Since(time.UnixMilli(l.h.uiSeen.Load())) < 10*time.Second
}

func linkMsg(st string) []byte {
	b, _ := json.Marshal(map[string]string{"type": "link", "state": st})
	return b
}
