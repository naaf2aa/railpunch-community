package main

import (
	"bytes"
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/mlkem/mlkemtest"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sha256hex(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// 불변식: 규약(설계 문서 9절) 시험 값이 그대로 나온다. 웹(noble)·iOS(CryptoKit)도 같은 값을 낸다.
func TestPQVectors(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	dk, _ := mlkem.NewDecapsulationKey768(bytes.Repeat([]byte{0x01}, 64))
	px, _ := ecdh.X25519().NewPrivateKey(bytes.Repeat([]byte{0x11}, 32))
	mx, _ := ecdh.X25519().NewPrivateKey(bytes.Repeat([]byte{0x22}, 32))
	ek := dk.EncapsulationKey().Bytes()
	offer := &pqKex{V: 1, X: b64(px.PublicKey().Bytes()), K: b64(ek)}
	if offer.X != "e06Qm75//kTEZaIgA31gjuNYl9Me+XLwf3SJLLD3PxM=" || sha256hex(string(ek)) != "e68d60857f9cb41f88c278ca430e472c6df5679fd5bac3ce872334293c5d0c42" {
		t.Fatal("휴대폰 공개 값이 시험 값과 다름")
	}
	ssK, ct, _ := mlkemtest.Encapsulate768(dk.EncapsulationKey(), bytes.Repeat([]byte{0x33}, 32))
	ssX, _ := mx.ECDH(px.PublicKey())
	answer := &pqKex{V: 1, X: b64(mx.PublicKey().Bytes()), C: b64(ct)}
	if answer.X != "D6poTtKIZ7l/Smot7l34zpdOdrcBjj8iocTPJnhXDyA=" || sha256hex(string(ct)) != "c6e990d81871ba824d55bde3a0dbcc1d761984836e6db5f69fb455203019ab20" {
		t.Fatal("Mac 공개 값·암호문이 시험 값과 다름")
	}
	if hex.EncodeToString(ssK) != "a1ab161d9f356bb12c11b5f11bd570e019e6fb0c53c7219d935ee6ae06b58500" || hex.EncodeToString(ssX) != "9e004098efc091d4ec2663b4e9f5cfd4d7064571690b4bea97ab146ab9f35056" {
		t.Fatal("공유값이 시험 값과 다름")
	}
	ot := pqOfferText(1765000000000, offer, "v=0\r\no=- offer\r\n")
	at := pqAnswerText(ot, answer, "v=0\r\no=- answer\r\n")
	if sha256hex(ot) != "025cba2319d5ea83a9dfcbd714b3933f4e1c59b34abf339f826e19586d32c4df" || sha256hex(at) != "6404bfa6f504d25984bf5ca67ae899fadcd2bb64684de3fb4bdbb44778da7279" {
		t.Fatal("서명 문장이 시험 값과 다름")
	}
	pm, mp, err := pqDerive(ssK, ssX, ot, at)
	if err != nil || hex.EncodeToString(pm) != "268647750763b5d4cda57e8863f1f47c65cbb94cf20359c98f5f0b8fac0514ee" || hex.EncodeToString(mp) != "76fde173f7ab8b90c045314b11c9db0e24c3a62f49266cb0771f508e07978cbf" {
		t.Fatal("방향별 키가 시험 값과 다름")
	}
	mac, _ := newPQChan(append([]byte(nil), mp...), append([]byte(nil), pm...))
	phone, _ := newPQChan(append([]byte(nil), pm...), append([]byte(nil), mp...))
	out := append([]byte{'o', 4}, "R-01"...)
	out = binary.BigEndian.AppendUint64(out, 3)
	out = append(out, "hi\n"...)
	f0, _ := mac.sealLocked(out)
	f1, _ := mac.sealLocked([]byte(`{"t":"ping","ts":1}`))
	if hex.EncodeToString(f0) != "e10000000000000000b14bcc13a2a40764e37c75f420e2449ad52b898ca7aaff9940a92556cdedeac0b8" ||
		hex.EncodeToString(f1) != "e100000000000000010e16c999158cfa2c219a2e23c1b7fac56d5af3a4bba0a2351421291a8ddc62c384112a" {
		t.Fatal("Mac 프레임이 시험 값과 다름")
	}
	ping := unhex(t, "e100000000000000009e3779feb055a63ac399c8cfa1ee9d3021cca0091296ae3164849a69b9ed3dc0a53211")
	pt, first, err := mac.open(ping)
	if err != nil || !first || string(pt) != `{"t":"ping","ts":1}` {
		t.Fatalf("휴대폰 프레임을 열지 못함: %q %v %v", pt, first, err)
	}
	if pt, first, err := phone.open(f0); err != nil || !first || !bytes.Equal(pt, out) {
		t.Fatalf("휴대폰이 Mac 프레임을 열지 못함: %v", err)
	}
}

// 불변식: v1 채널은 seq가 어긋나거나, 바뀌었거나, 0xE1이 아니거나, 다른 방향 키로 만든 프레임을 받지 않는다.
func TestPQChanRejects(t *testing.T) {
	k1, k2 := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	newPair := func() (*pqChan, *pqChan) {
		a, _ := newPQChan(append([]byte(nil), k1...), append([]byte(nil), k2...))
		b, _ := newPQChan(append([]byte(nil), k2...), append([]byte(nil), k1...))
		return a, b
	}
	a, b := newPair()
	f0, _ := a.sealLocked([]byte("{}"))
	f1, _ := a.sealLocked([]byte("{}"))
	if _, _, err := b.open(f1); err == nil || !strings.Contains(err.Error(), "seq 어긋남") {
		t.Fatalf("seq 1을 먼저 받음: %v", err)
	}
	a, b = newPair()
	f0, _ = a.sealLocked([]byte("{}"))
	bad := append([]byte(nil), f0...)
	bad[len(bad)-1] ^= 1
	if _, _, err := b.open(bad); err == nil || !strings.Contains(err.Error(), "첫 프레임 복호 실패") {
		t.Fatalf("바뀐 프레임을 받음: %v", err)
	}
	if _, _, err := b.open([]byte(`{"t":"ping"}`)); err == nil || !strings.Contains(err.Error(), "평문") {
		t.Fatalf("평문을 받음: %v", err)
	}
	// 내가 보낸 프레임(같은 방향 키)을 되돌려 보내도 열리지 않는다
	if _, _, err := a.open(f0); err == nil {
		t.Fatal("되돌린 프레임이 열림")
	}
	if _, first, err := b.open(f0); err != nil || !first {
		t.Fatalf("정상 프레임을 못 엶: %v", err)
	}
	if _, _, err := b.open(f0); err == nil {
		t.Fatal("같은 프레임을 두 번 받음")
	}
}

// 불변식(끝까지): 휴대폰 역할의 pion 피어가 v1 offer로 붙으면 answer 서명(sig2)이 맞고, 암호 프레임으로 ping→pong이 오가고,
// 첫 프레임 뒤 기기가 pq로 고정된다. offer는 sig 없이 sig2만으로 붙는다(웹 W43·앱, S32). kex가 없으면 426, sig2가 틀리면 403.
func TestPQOfferEndToEnd(t *testing.T) {
	_, rc := newTestRTC(t)
	dev := addTestDevice(t, rc, "phone", false)
	b64 := base64.StdEncoding.EncodeToString

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	ch, err := pc.CreateDataChannel("rp", nil)
	if err != nil {
		t.Fatal(err)
	}
	of, _ := pc.CreateOffer(nil)
	gathered := webrtc.GatheringCompletePromise(pc)
	_ = pc.SetLocalDescription(of)
	<-gathered
	sdp := pc.LocalDescription().SDP

	dk, _ := mlkem.GenerateKey768()
	px, _ := ecdh.X25519().GenerateKey(nil)
	kex := &pqKex{V: 1, X: b64(px.PublicKey().Bytes()), K: b64(dk.EncapsulationKey().Bytes())}
	call := func(body map[string]any) (int, map[string]json.RawMessage) {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		rc.offer(w, httptest.NewRequest("POST", "/api/rtc/offer", bytes.NewReader(b)))
		var out map[string]json.RawMessage
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	// kex는 있는데 sig2가 틀림(옛 v0 서명을 sig2 자리에) → 403 unpaired
	ts := time.Now().UnixMilli()
	v0sig := dev.sign(fmt.Sprintf("railpunch-offer\n%d\n%s", ts, sdp))
	if code, out := call(map[string]any{"device": dev.id, "sdp": sdp, "ts": ts, "kex": kex, "sig2": v0sig}); code != 403 || string(out["code"]) != `"unpaired"` {
		t.Fatalf("sig2가 틀린 v1 offer를 받음: %d %s", code, out["code"])
	}

	// sig 없이 sig2만 → 200(S32)
	ot := pqOfferText(ts, kex, sdp)
	code, out := call(map[string]any{"device": dev.id, "sdp": sdp, "ts": ts, "kex": kex, "sig2": dev.sign(ot)})
	if code != 200 {
		t.Fatalf("sig2만 있는 v1 offer가 거절됨: %d %v", code, out)
	}
	// kex를 지우고 옛 v0 서명으로 보내기(내리기) → 426
	if code, out := call(map[string]any{"device": dev.id, "sdp": sdp, "ts": ts, "sig": v0sig}); code != 426 || string(out["code"]) != `"pq-required"` {
		t.Fatalf("kex 없는 offer: %d %s", code, out["code"])
	}
	var ansSDP, sig2 string
	var akex pqKex
	_ = json.Unmarshal(out["sdp"], &ansSDP)
	_ = json.Unmarshal(out["sig2"], &sig2)
	_ = json.Unmarshal(out["kex"], &akex)
	if _, has := out["sig"]; has {
		t.Fatal("v1 answer에 v0 sig가 있음")
	}
	at := pqAnswerText(ot, &akex, ansSDP)
	if !verifySig(rc.pubB64, at, sig2) {
		t.Fatal("answer sig2가 Mac 열쇠로 확인되지 않음")
	}
	// 휴대폰 쪽 키 만들기(setRemoteDescription 전에)
	ct, _ := base64.StdEncoding.DecodeString(akex.C)
	ssK, err := dk.Decapsulate(ct)
	if err != nil {
		t.Fatal(err)
	}
	mxb, _ := base64.StdEncoding.DecodeString(akex.X)
	mpub, _ := ecdh.X25519().NewPublicKey(mxb)
	ssX, _ := px.ECDH(mpub)
	pm, mp, _ := pqDerive(ssK, ssX, ot, at)
	phone, _ := newPQChan(pm, mp)

	got := make(chan []byte, 4)
	ch.OnMessage(func(m webrtc.DataChannelMessage) {
		if m.IsString {
			got <- []byte("TEXT:" + string(m.Data))
			return
		}
		pt, _, err := phone.open(m.Data)
		if err != nil {
			got <- []byte("ERR:" + err.Error())
			return
		}
		got <- pt
	})
	opened := make(chan struct{})
	ch.OnOpen(func() { close(opened) })
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ansSDP}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-opened:
	case <-time.After(10 * time.Second):
		t.Fatal("데이터 채널이 열리지 않음")
	}
	phone.sendMu.Lock()
	f, _ := phone.sealLocked([]byte(`{"t":"ping","ts":42}`))
	phone.sendMu.Unlock()
	if err := ch.Send(f); err != nil {
		t.Fatal(err)
	}
	// 첫 프레임이 열리면 Mac이 푸시 열쇠를 먼저 보내고(v1에서만), 그다음 pong
	recv := func() []byte {
		select {
		case m := <-got:
			return m
		case <-time.After(5 * time.Second):
			t.Fatal("암호 메시지가 오지 않음")
			return nil
		}
	}
	var pk struct {
		T  string `json:"t"`
		K  string `json:"k"`
		ID int64  `json:"id"`
	}
	if m := recv(); json.Unmarshal(m, &pk) != nil || pk.T != "pushkey" || pk.ID == 0 {
		t.Fatalf("pushkey가 아님: %q", m)
	}
	if kb, _ := base64.StdEncoding.DecodeString(pk.K); len(kb) != 32 {
		t.Fatalf("푸시 열쇠 길이가 틀림: %d", len(kb))
	}
	if m := recv(); string(m) != `{"t":"pong","ts":42}` {
		t.Fatalf("pong이 아님: %q", m)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		rc.mu.Lock()
		pinned := rc.device(dev.id).PQ
		rc.mu.Unlock()
		if pinned {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("첫 프레임 뒤 pq 고정이 안 됨")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 서명은 맞는데 시각이 3분 어긋남 → 403 stale(짝은 지우지 않게)
	ts3 := time.Now().Add(-3 * time.Minute).UnixMilli()
	if code, out := call(map[string]any{"device": dev.id, "sdp": sdp, "ts": ts3, "kex": kex, "sig2": dev.sign(pqOfferText(ts3, kex, sdp))}); code != 403 || string(out["code"]) != `"stale"` {
		t.Fatalf("시각 어긋남이 stale이 아님: %d %s", code, out["code"])
	}
	// 고정 뒤 v0 offer → 426 pq-required
	ts2 := time.Now().UnixMilli()
	if code, out := call(map[string]any{"device": dev.id, "sdp": sdp, "ts": ts2, "sig": dev.sign(fmt.Sprintf("railpunch-offer\n%d\n%s", ts2, sdp))}); code != 426 || string(out["code"]) != `"pq-required"` {
		t.Fatalf("고정된 기기의 v0 offer를 받음: %d %s", code, out["code"])
	}
	rc.closeAll()
}

// 불변식(S32, 12/5 v0 삭제): kex 없는 offer는 고정 여부·짝 여부와 상관없이 426 pq-required(서명을 보기 전).
// v1 offer에 옛 sig가 같이 와도 무시하고 sig2로만 판단하며, 같은 sig2는 409 replayed.
func TestPQOfferV0Rejected(t *testing.T) {
	_, rc := newTestRTC(t)
	dev := addTestDevice(t, rc, "old", false) // 고정 전 기기
	pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	defer pc.Close()
	_, _ = pc.CreateDataChannel("rp", nil)
	of, _ := pc.CreateOffer(nil)
	g := webrtc.GatheringCompletePromise(pc)
	_ = pc.SetLocalDescription(of)
	<-g
	sdp := pc.LocalDescription().SDP
	ts := time.Now().UnixMilli()
	call := func(body map[string]any) (int, string) {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		rc.offer(w, httptest.NewRequest("POST", "/api/rtc/offer", bytes.NewReader(b)))
		var out struct{ Code string }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out.Code
	}
	v0 := dev.sign(fmt.Sprintf("railpunch-offer\n%d\n%s", ts, sdp))
	if c, code := call(map[string]any{"device": dev.id, "sdp": sdp, "ts": ts, "sig": v0}); c != 426 || code != "pq-required" {
		t.Fatalf("고정 전 기기의 v0 offer: %d %s", c, code)
	}
	if c, code := call(map[string]any{"device": "dev-nobody", "sdp": sdp, "ts": ts, "sig": "x"}); c != 426 || code != "pq-required" {
		t.Fatalf("모르는 기기의 kex 없는 offer: %d %s", c, code)
	}
	b64 := base64.StdEncoding.EncodeToString
	dk, _ := mlkem.GenerateKey768()
	px, _ := ecdh.X25519().GenerateKey(nil)
	kex := &pqKex{V: 1, X: b64(px.PublicKey().Bytes()), K: b64(dk.EncapsulationKey().Bytes())}
	body := map[string]any{"device": dev.id, "sdp": sdp, "ts": ts, "sig": "옛 서명은 무시", "kex": kex, "sig2": dev.sign(pqOfferText(ts, kex, sdp))}
	if c, code := call(body); c != 200 {
		t.Fatalf("옛 sig가 같이 온 v1 offer: %d %s", c, code)
	}
	if c, code := call(body); c != 409 || code != "replayed" {
		t.Fatalf("같은 sig2를 다시: %d %s", c, code)
	}
	rc.closeAll()
}
