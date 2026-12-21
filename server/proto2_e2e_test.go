package main

import (
	"bytes"
	"crypto/ecdh"
	"crypto/mlkem"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// 실제 pion 연결 두 개로: 휴대폰이 rp(순서)와 rp-ping(순서 없음·재전송 없음)을 열고, caps → 조각 → rp-ping pong.
// withPing=false면 rp-ping 없이(caps에 ping1을 실어도 서버가 넘어지지 않고 rp는 그대로).
func TestProto2EndToEnd(t *testing.T) {
	for _, withPing := range []bool{true, false} {
		t.Run(map[bool]string{true: "rp-ping", false: "rp만"}[withPing], func(t *testing.T) { proto2E2E(t, withPing) })
	}
}

func proto2E2E(t *testing.T, withPing bool) {
	_, rc := newTestRTC(t)
	t.Cleanup(rc.closeAll)
	dev := addTestDevice(t, rc, "phone", false)
	b64 := base64.StdEncoding.EncodeToString
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	ch, _ := pc.CreateDataChannel("rp", nil)
	var pch *webrtc.DataChannel
	if withPing {
		ordered, zero := false, uint16(0)
		pch, err = pc.CreateDataChannel(rtcPingLabel, &webrtc.DataChannelInit{Ordered: &ordered, MaxRetransmits: &zero})
		if err != nil {
			t.Fatal(err)
		}
	}
	of, _ := pc.CreateOffer(nil)
	gathered := webrtc.GatheringCompletePromise(pc)
	_ = pc.SetLocalDescription(of)
	<-gathered
	sdp := pc.LocalDescription().SDP
	dk, _ := mlkem.GenerateKey768()
	px, _ := ecdh.X25519().GenerateKey(nil)
	kex := &pqKex{V: 1, X: b64(px.PublicKey().Bytes()), K: b64(dk.EncapsulationKey().Bytes())}
	ts := time.Now().UnixMilli()
	ot := pqOfferText(ts, kex, sdp)
	body, _ := json.Marshal(map[string]any{"device": dev.id, "sdp": sdp, "ts": ts, "kex": kex, "sig2": dev.sign(ot)})
	w := httptest.NewRecorder()
	rc.offer(w, httptest.NewRequest("POST", "/api/rtc/offer", bytes.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("offer: %d %s", w.Code, w.Body)
	}
	var out struct {
		SDP  string `json:"sdp"`
		Kex  pqKex  `json:"kex"`
		Sig2 string `json:"sig2"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	at := pqAnswerText(ot, &out.Kex, out.SDP)
	ct, _ := base64.StdEncoding.DecodeString(out.Kex.C)
	ssK, _ := dk.Decapsulate(ct)
	mxb, _ := base64.StdEncoding.DecodeString(out.Kex.X)
	mpub, _ := ecdh.X25519().NewPublicKey(mxb)
	ssX, _ := px.ECDH(mpub)
	pm, mp, _ := pqDerive(ssK, ssX, ot, at)
	ppm, pmp, _ := pqDeriveInfo(ssK, ssX, ot, at, pqInfoPingPM, pqInfoPingMP)
	phone, _ := newPQChan(pm, mp)
	pping, _ := newPingChan(ppm, pmp)

	rp := make(chan []byte, 256)
	ch.OnMessage(func(m webrtc.DataChannelMessage) {
		pt, _, err := phone.open(m.Data)
		if err != nil {
			pt = []byte("ERR:" + err.Error())
		}
		rp <- pt
	})
	pongs := make(chan []byte, 16)
	opened := make(chan struct{}, 2)
	ch.OnOpen(func() { opened <- struct{}{} })
	if pch != nil {
		pch.OnOpen(func() { opened <- struct{}{} })
		pch.OnMessage(func(m webrtc.DataChannelMessage) {
			pt, err := pping.open(m.Data)
			if err != nil {
				pt = []byte("ERR:" + err.Error())
			}
			pongs <- pt
		})
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: out.SDP}); err != nil {
		t.Fatal(err)
	}
	for range map[bool]int{true: 2, false: 1}[withPing] {
		select {
		case <-opened:
		case <-time.After(10 * time.Second):
			t.Fatal("채널이 열리지 않음")
		}
	}
	sendRP := func(s string) {
		phone.sendMu.Lock()
		f, _ := phone.sealLocked([]byte(s))
		phone.sendMu.Unlock()
		if err := ch.Send(f); err != nil {
			t.Fatal(err)
		}
	}
	recvRP := func(want string) []byte {
		for {
			select {
			case m := <-rp:
				if strings.HasPrefix(string(m), "ERR:") {
					t.Fatalf("rp: %s", m)
				}
				if isPushKey(m) {
					continue
				}
				if want != "" && !bytes.HasPrefix(m, []byte(want)) {
					t.Fatalf("rp %q, 바람 %q…", m[:min(len(m), 40)], want)
				}
				return m
			case <-time.After(5 * time.Second):
				t.Fatalf("rp에서 %q 안 옴", want)
				return nil
			}
		}
	}
	sendRP(`{"t":"caps","v":["frag1","ping1"]}`)
	recvRP(`{"t":"caps","v":["frag1","ping1"]}`)
	rc.mu.Lock()
	sc := rc.conns[dev.id]
	rc.mu.Unlock()
	if sc == nil || (sc.pingDC.Load() != nil) != withPing {
		t.Fatalf("서버 연결·rp-ping: %v", sc != nil)
	}
	// 큰 메시지: 실제 채널로 'f' 조각이 오고 기준 구현이 원래대로 모은다
	big := bigJSON(300 << 10)
	go sc.sendJSON(json.RawMessage(big))
	var asm fragAsm
	n := 0
	for {
		f := recvRP("f")
		n++
		o, bad := asm.push(f)
		if bad != "" {
			t.Fatalf("조각 위반 %s", bad)
		}
		if o != nil {
			if !bytes.Equal(o, big) {
				t.Fatal("모은 것이 다름")
			}
			break
		}
	}
	if n != (len(big)+rtcFragChunk-1)/rtcFragChunk {
		t.Fatalf("조각 수 %d", n)
	}
	if !withPing {
		// rp-ping이 없으면 서버 sendPing은 넘어지지 않고 오류만, rp ping은 rp pong
		if sc.sendPing([]byte(`{}`)) == nil {
			t.Fatal("rp-ping 없이 보냄")
		}
		sendRP(`{"t":"ping","ts":7}`)
		recvRP(`{"t":"pong","ts":7}`)
		return
	}
	f, _ := pping.seal([]byte(`{"t":"ping","ts":11}`))
	if err := pch.Send(f); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-pongs:
		if string(m) != `{"t":"pong","ts":11}` {
			t.Fatalf("rp-ping pong: %q", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("rp-ping pong 안 옴")
	}
	select {
	case m := <-rp:
		if !isPushKey(m) {
			t.Fatalf("rp-ping ping에 rp로 답함: %q", m)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func isPushKey(m []byte) bool {
	var h struct {
		T string `json:"t"`
	}
	return len(m) > 0 && m[0] == '{' && json.Unmarshal(m, &h) == nil && h.T == "pushkey"
}
