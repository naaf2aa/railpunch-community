package main

import (
	"os"
	"testing"
	"time"
)

func TestDirectRelease(t *testing.T) {
	l := newDirectLicenser("release", t.TempDir(), "example")
	t.Setenv("RAILPUNCH_TRIAL_START", "2020-01-01")
	l.startTrial()
	if _, err := os.Stat(l.trialPath()); !os.IsNotExist(err) {
		t.Fatal("trial file written")
	}
	st := l.status()
	if st.State != "free" || st.Blocked || st.BuyURL != "" || st.TrialEnd != 0 {
		t.Fatalf("not free: %+v", st)
	}
	if !(hostManifest{Date: "2026-12-20"}).permitted(st) {
		t.Fatal("update blocked")
	}
}
func TestDirectRelaySync(t *testing.T) {
	c := newTurnCache(t.TempDir())
	paid := false
	calls := 0
	f := func() ([]iceServer, time.Duration, error) {
		calls++
		if !paid {
			return nil, 0, nil
		}
		return []iceServer{{URLs: []string{"turn:example.invalid"}}}, 30 * time.Minute, nil
	}
	c.edge.Store(&f)
	if ice, ttl := c.iceTTL(); len(ice) != len(stunOnly) || ttl != 0 {
		t.Fatal("free turn")
	}
	paid = true
	c.resetOfficial()
	for i := 0; i < 2; i++ {
		if ice, ttl := c.iceTTL(); len(ice) != len(stunOnly)+1 || ttl > 1800 || ttl < 1790 {
			t.Fatal("paid ttl")
		}
	}
	if calls != 2 {
		t.Fatal("cache")
	}
	paid = false
	c.resetOfficial()
	if _, ttl := c.iceTTL(); ttl != 0 {
		t.Fatal("stale turn")
	}
}

func TestDirectAfterRestart(t *testing.T) {
	r := &RTC{turn: newTurnCache(t.TempDir()), relay: newRelayMeter()}
	r.turn.until = time.Now().Add(time.Hour * 3)
	r.turn.servers = []iceServer{{URLs: []string{"turn:old.invalid"}}}
	r.relay.setPlan(edgePlan{Tier: "free"})
	servers, ttl, direct := r.connectionICE()
	if !direct || ttl != 0 || servers[0].URLs[0] != stunOnly[0].URLs[0] {
		t.Fatal("old TURN credential reused")
	}
	const directOffer = "v=0\r\na=candidate:0 1 udp 1 192.0.2.2 1234 typ host\r\n"
	if withoutRelayCandidates(directOffer+"a=candidate:1 1 udp 2 192.0.2.3 4567 typ relay raddr 0.0.0.0\r\n") != directOffer {
		t.Fatal("relay candidate retained")
	}
}

func TestPaidNewConnectionRechecksQuota(t *testing.T) {
	s := &Server{}
	r := &RTC{s: s, turn: newTurnCache(t.TempDir()), relay: newRelayMeter()}
	s.rtc = r
	r.relay.setPlan(edgePlan{Tier: "paid", Month: "2026-12-20", Limit: 10000000000})
	r.turn.until = time.Now().Add(3 * time.Hour)
	r.turn.servers = []iceServer{{URLs: []string{"turn:cached.invalid"}}}
	call := func(msg map[string]any) ([]byte, error) {
		if msg["op"] != "relay-sync" {
			t.Fatal("unexpected operation")
		}
		return []byte(`{"plan":{"month":"2026-12-20","relayTier":"exhausted","subscription":{"state":"ending","until":1800000000000},"relay":10000000000,"limit":10000000000}}`), nil
	}
	r.edgeCall.Store(&call)
	if servers, ttl, direct := r.connectionICE(); !direct || ttl != 0 || servers[0].URLs[0] != stunOnly[0].URLs[0] {
		t.Fatal("cached TURN after limit")
	}
	if sub := r.relay.view().Subscription; sub == nil || sub.State != "ending" || sub.Until != 1800000000000 {
		t.Fatal("subscription details lost at quota")
	}
	if r.relay.planNow().Tier != "exhausted" {
		t.Fatal("quota not reflected")
	}
}
