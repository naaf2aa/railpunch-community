package main

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/pion/turn/v5"
	"github.com/pion/webrtc/v4"
)

// 통계와 결제 상태만 모의 처리한다. TURN, ICE 및 데이터 채널은 루프백에서 연결한다.
func TestRelayQuotaAcrossConnections(t *testing.T) {
	dir := os.Getenv("RP_QUOTA_TEST_DIR")
	if dir == "" {
		dir = t.TempDir()
		for _, phase := range []string{"before", "restart", "replacement"} {
			cmd := exec.Command(os.Args[0], "-test.run=^TestRelayQuotaAcrossConnections$", "-test.timeout=45s")
			cmd.Env = append(os.Environ(), "RP_QUOTA_TEST_DIR="+dir, "RP_QUOTA_TEST_PHASE="+phase)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", phase, err, out)
			}
		}
		return
	}
	phase := os.Getenv("RP_QUOTA_TEST_PHASE")
	state := filepath.Join(dir, "original")
	if phase == "replacement" {
		state = filepath.Join(dir, "replacement")
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: dir, Home: dir, State: state, DefDir: dir, Edition: "release"})
	if err != nil || s.rtc == nil {
		t.Fatal("server startup", err)
	}
	r := s.rtc
	idFile := filepath.Join(dir, "original-id")
	if phase == "before" {
		if err := os.WriteFile(idFile, []byte(macID(r.pubB64)), 0600); err != nil {
			t.Fatal(err)
		}
	} else {
		original, err := os.ReadFile(idFile)
		if err != nil || (string(original) == macID(r.pubB64)) != (phase == "restart") {
			t.Fatal("installation identity")
		}
	}
	socket, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { socket.Close() })
	const secret = "local-test"
	srv, err := turn.NewServer(turn.ServerConfig{Realm: "localhost", AuthHandler: turn.NewLongTermAuthHandler(secret, nil),
		PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: socket, RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{
			RelayAddress: net.IPv4(127, 0, 0, 1), Address: "127.0.0.1",
		}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	username, password, err := turn.GenerateLongTermCredentials(secret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	local := iceServer{URLs: []string{"turn:" + socket.LocalAddr().String() + "?transport=udp"}, Username: username, Credential: password}
	old := stunOnly
	stunOnly = []iceServer{{URLs: []string{"stun:" + socket.LocalAddr().String()}}}
	t.Cleanup(func() { stunOnly = old })
	se := webrtc.SettingEngine{}
	se.SetIncludeLoopbackCandidate(true)
	se.SetIPFilter(func(ip net.IP) bool { return ip.Equal(net.IPv4(127, 0, 0, 1)) })
	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))
	r.api = api
	const limit = 10_000_000_000
	plan := edgePlan{Tier: "paid", Month: "2026-12-20", Limit: limit, Relay: limit - 1}
	calls := 0
	fetch := func() ([]iceServer, time.Duration, error) { calls++; return []iceServer{local}, 30 * time.Minute, nil }
	syncPlan := func(q map[string]any) ([]byte, error) {
		if q["op"] != "relay-sync" {
			t.Fatalf("unexpected op %v", q["op"])
		}
		return json.Marshal(map[string]any{"plan": plan})
	}
	configure := func() {
		r.turn.edge.Store(&fetch)
		r.edgeCall.Store(&syncPlan)
		r.relay.setPlan(plan)
	}
	connect := func(relayed bool) func() {
		t.Helper()
		cfg := webrtc.Configuration{}
		if relayed {
			cfg.ICEServers = pionICE([]iceServer{local})
			cfg.ICETransportPolicy = webrtc.ICETransportPolicyRelay
		}
		phone, err := api.NewPeerConnection(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { phone.Close() })
		dc, err := phone.CreateDataChannel("rp", nil)
		if err != nil {
			t.Fatal(err)
		}
		data := make(chan string, 2)
		dc.OnMessage(func(m webrtc.DataChannelMessage) { data <- string(m.Data) })
		offer, err := phone.CreateOffer(nil)
		if err != nil {
			t.Fatal(err)
		}
		done := webrtc.GatheringCompletePromise(phone)
		if err = phone.SetLocalDescription(offer); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("ICE gathering")
		}
		c, answer, err := r.accept("phone", phone.LocalDescription().SDP)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.close)
		if err = phone.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(6 * time.Second)
		for !(c.dcOK.Load() && c.dc.ReadyState() == webrtc.DataChannelStateOpen && c.relay.Load() == relayed) {
			if time.Now().After(deadline) {
				t.Fatalf("relay=%v state=%v", relayed, phone.ConnectionState())
			}
			time.Sleep(10 * time.Millisecond)
		}
		return func() {
			t.Helper()
			if err := c.dc.Send([]byte("probe")); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-data:
				if got != "probe" {
					t.Fatal("payload")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("channel closed")
			}
		}
	}
	checkBlocked := func(wantCalls int) {
		t.Helper()
		if ice, ttl, direct := r.connectionICE(); !direct || ttl != 0 || len(ice) != len(stunOnly) || calls != wantCalls {
			t.Fatalf("TURN at quota: ttl=%d calls=%d", ttl, calls)
		}
	}
	switch phase {
	case "before":
		configure()
		ping := connect(true)
		ping()
		plan.Relay, plan.Tier = limit, "exhausted"
		checkBlocked(1)
		connect(false)()
		ping()
	case "restart":
		checkBlocked(0)
		plan.Relay, plan.Tier = limit, "exhausted"
		configure()
		checkBlocked(0)
		connect(false)()
		plan.Month, plan.Tier, plan.Relay = "2027-01-20", "paid", 0
		connect(true)()
		if calls != 1 {
			t.Fatalf("new cycle: calls=%d", calls)
		}
	case "replacement":
		plan = edgePlan{Tier: "free", Month: "2026-12"}
		configure()
		checkBlocked(0)
		connect(false)()
	default:
		t.Fatal("invalid phase")
	}
}

func TestRelayLegacyUpdatesEnded(t *testing.T) {
	s, r := newTestRTC(t)
	s.lic = newDirectLicenser("release", s.state, "test")
	fetch := func() ([]iceServer, time.Duration, error) {
		return []iceServer{{URLs: []string{"turn:legacy.invalid"}}}, 4 * time.Hour, nil
	}
	r.turn.edge.Store(&fetch)
	syncPlan := func(q map[string]any) ([]byte, error) {
		return []byte(`{"plan":{"month":"2026-12","relayTier":"expired","limit":5368709120}}`), nil
	}
	r.edgeCall.Store(&syncPlan)
	for _, tier := range []string{"paid", "expired", "trial", "free"} {
		r.relay.setPlan(edgePlan{Tier: tier})
		_, ttl, direct := r.connectionICE()
		want := tier != "free"
		if (ttl > 0) != want || direct == want {
			t.Fatalf("tier=%s ttl=%d direct=%v", tier, ttl, direct)
		}
	}
}

// 개인 설정이 생겼을 때 공식 자격을 재사용하거나 설정 오류를 공식 중계로 대체하지 않는다.
func TestRelaySourceIsolation(t *testing.T) {
	_, r := newTestRTC(t)
	r.relay.setPlan(edgePlan{Tier: "licensed"})
	calls := 0
	fetch := func() ([]iceServer, time.Duration, error) {
		calls++
		return []iceServer{{URLs: []string{"turn:official.invalid"}}}, 4 * time.Hour, nil
	}
	r.turn.edge.Store(&fetch)
	if _, ttl, _ := r.connectionICE(); ttl == 0 || calls != 1 {
		t.Fatal("missing initial credential")
	}
	r.relay.setPlan(edgePlan{Tier: "exhausted"})
	if err := os.WriteFile(r.turn.path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ttl, direct := r.connectionICE(); ttl != 0 || !direct || calls != 1 {
		t.Fatal("official credential leaked into private mode")
	}
	r.turn.servers = append(append([]iceServer{}, stunOnly...), iceServer{URLs: []string{"turn:private.invalid"}})
	r.turn.until = time.Now().Add(2 * time.Hour)
	r.turn.resetOfficial()
	if ice, ttl, direct := r.connectionICE(); direct || ttl == 0 || ice[len(ice)-1].URLs[0] != "turn:private.invalid" {
		t.Fatal("private TURN blocked")
	}
	if err := os.Remove(r.turn.path); err != nil {
		t.Fatal(err)
	}
	r.relay.setPlan(edgePlan{Tier: "licensed"})
	if ice, ttl, _ := r.connectionICE(); calls != 2 || ttl == 0 || ice[len(ice)-1].URLs[0] != "turn:official.invalid" {
		t.Fatal("private credential reused")
	}
}

func TestRelayComplimentaryExpiry(t *testing.T) {
	s, r := newTestRTC(t)
	s.lic = newDirectLicenser("release", s.state, "test")
	p := edgePlan{Tier: "complimentary", Month: "2026-12", Limit: 5 << 30, ComplimentaryUntil: time.Now().Add(time.Hour).UnixMilli()}
	r.relay.setPlan(p)
	syncPlan := func(q map[string]any) ([]byte, error) {
		return json.Marshal(map[string]any{"plan": p})
	}
	r.edgeCall.Store(&syncPlan)
	fetch := func() ([]iceServer, time.Duration, error) {
		return []iceServer{{URLs: []string{"turn:gift.invalid"}}}, 4 * time.Hour, nil
	}
	r.turn.edge.Store(&fetch)
	if _, ttl, direct := r.connectionICE(); ttl == 0 || direct || r.relay.view().ComplimentaryUntil != p.ComplimentaryUntil {
		t.Fatal("missing complimentary relay")
	}
	p = edgePlan{Tier: "free", Month: "2027-12", Checkout: true}
	if _, ttl, direct := r.connectionICE(); ttl != 0 || !direct || !r.relay.view().Checkout {
		t.Fatal("old credential after expiry")
	}
}

func TestRelayPendingOrderRecovers(t *testing.T) {
	_, r := newTestRTC(t)
	p := edgePlan{Month: "2026-12", Tier: "free", Checkout: false}
	r.relay.setPlan(p)
	syncPlan := func(q map[string]any) ([]byte, error) { return json.Marshal(map[string]any{"plan": p}) }
	r.edgeCall.Store(&syncPlan)
	fetch := func() ([]iceServer, time.Duration, error) {
		return []iceServer{{URLs: []string{"turn:test.invalid"}}}, 30 * time.Minute, nil
	}
	r.turn.edge.Store(&fetch)
	if _, ttl, direct := r.connectionICE(); ttl != 0 || !direct {
		t.Fatal("granted before payment")
	}
	p.Tier = "paid"
	if _, ttl, direct := r.connectionICE(); ttl == 0 || direct {
		t.Fatal("paid order not rechecked")
	}
}
