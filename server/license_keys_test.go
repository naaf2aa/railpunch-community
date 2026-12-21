package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// B1(12/7): 배포판 공개 열쇠는 k로 시작하는 kid만(sandbox 시험용 t* 없음), 모두 32바이트 Ed25519
func TestLicensePubKeysRelease(t *testing.T) {
	if len(licensePubKeys) == 0 {
		t.Fatal("공개 열쇠가 없음")
	}
	for kid, k := range licensePubKeys {
		if !strings.HasPrefix(kid, "k") {
			t.Fatalf("시험용 kid가 남음: %s", kid)
		}
		if b, err := base64.StdEncoding.DecodeString(k); err != nil || len(b) != ed25519.PublicKeySize {
			t.Fatalf("%s 공개 열쇠 형식", kid)
		}
	}
}

// B1: 안내 서버(edge/src/licsign.ts signLicense, WebCrypto)가 서명한 파일을 서버가 검증한다(시험 열쇠로 만든 표본, 비밀 열쇠는 버림)
func TestLicenseEdgeFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/license_edge_fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Kid     string          `json:"kid"`
		Pub     string          `json:"pub"`
		License json.RawMessage `json:"license"`
	}
	_ = json.Unmarshal(b, &fx)
	keys := map[string]string{fx.Kid: fx.Pub}
	body, err := verifyLicense(fx.License, "aaaaaaaaaaaaaaaaaaaaaaaaaa", keys)
	if err != nil || body.Lid != "L-fixture" || body.Kind != "new" {
		t.Fatalf("edge 서명 검증: %v %+v", err, body)
	}
	if _, err := verifyLicense(fx.License, "bbbbbbbbbbbbbbbbbbbbbbbbbb", keys); err == nil {
		t.Fatal("다른 Mac인데 통과")
	}
	if _, err := verifyLicense(fx.License, "aaaaaaaaaaaaaaaaaaaaaaaaaa", map[string]string{"t1": fx.Pub}); err == nil {
		t.Fatal("kid가 다른데 통과")
	}
	var lf licenseFile
	_ = json.Unmarshal(fx.License, &lf)
	sig := []byte(lf.Sig)
	sig[10] ^= 1 // 서명 한 글자 바꿈
	lf.Sig = string(sig)
	bad, _ := json.Marshal(lf)
	if _, err := verifyLicense(bad, "aaaaaaaaaaaaaaaaaaaaaaaaaa", keys); err == nil {
		t.Fatal("서명이 틀렸는데 통과")
	}
}

// S55: GET /api/license에 중계 사용량·한도·등급(안내 서버 plan을 받은 뒤만)
func TestLicenseRelayView(t *testing.T) {
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	get := func() map[string]any {
		w := httptest.NewRecorder()
		s.licenseGet(w, httptest.NewRequest("GET", "/api/license", nil))
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	if _, ok := get()["relay"]; ok {
		t.Fatal("plan 전인데 relay가 있음")
	}
	var p edgePlan
	_ = json.Unmarshal([]byte(`{"month":"2026-12","relay":1024,"limit":5368709120,"throttle":false,"relayTier":"expired"}`), &p)
	s.rtc.relay.setPlan(p)
	r, _ := get()["relay"].(map[string]any)
	if r["tier"] != "expired" || r["used"] != float64(1024) || r["limit"] != float64(5368709120) || r["month"] != "2026-12" || r["throttle"] != false {
		t.Fatalf("relay: %v", r)
	}
}
