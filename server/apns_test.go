package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// 가짜 .p8과 가짜 Apple 서버로 앱 알림을 보낸다: JWT 서명·머리글·내용, 사라진 기기 지우기, 구성원 거르기.
func TestAPNsSend(t *testing.T) {
	dir := t.TempDir()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	_ = os.WriteFile(filepath.Join(dir, "AuthKey_TEST.p8"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600)
	cfg, _ := json.Marshal(apnsConfig{KeyID: "KEY123", TeamID: "TEAM456", KeyFile: "AuthKey_TEST.p8"})
	_ = os.WriteFile(filepath.Join(dir, "apns.json"), cfg, 0o600)

	var mu sync.Mutex
	got := map[string]map[string]any{} // 토큰 → 받은 내용
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.URL.Path, "/3/device/")
		if r.Header.Get("apns-topic") != "ch.railpun.app" || r.Header.Get("apns-push-type") != "alert" {
			t.Errorf("머리글이 틀림: %v", r.Header)
		}
		jwt := strings.TrimPrefix(r.Header.Get("authorization"), "bearer ")
		parts := strings.Split(jwt, ".")
		if len(parts) != 3 {
			t.Fatalf("JWT 모양이 틀림: %q", jwt)
		}
		h, _ := base64.RawURLEncoding.DecodeString(parts[0])
		c, _ := base64.RawURLEncoding.DecodeString(parts[1])
		if !strings.Contains(string(h), `"kid":"KEY123"`) || !strings.Contains(string(c), `"iss":"TEAM456"`) {
			t.Errorf("JWT 내용이 틀림: %s %s", h, c)
		}
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if len(sig) != 64 || !ecdsa.Verify(&k.PublicKey, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
			t.Errorf("JWT 서명이 맞지 않음")
		}
		if tok == strings.Repeat("dd", 32) {
			w.WriteHeader(410)
			_, _ = io.WriteString(w, `{"reason":"Unregistered"}`)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		got[tok] = body
		mu.Unlock()
	})

	p := loadPush(dir)
	if !p.apns.ready() {
		t.Fatal("설정을 읽지 못함")
	}
	p.apns.hosts = map[string]string{"sandbox": "https://apns.test", "production": "https://apns.test"}
	p.apns.client.Transport = handlerTransport{h} // 포트를 열지 않고 가짜 Apple 서버로
	owner, other, gone := strings.Repeat("aa", 32), strings.Repeat("bb", 32), strings.Repeat("dd", 32)
	p.APNs = []apnsDevice{
		{Token: owner, Env: "sandbox"},
		{Token: other, Env: "production"},
		{Token: gone, Env: "production"},
	}
	p.Send(pushMsg{Title: "R-01 · 확인 필요", Body: "질문", Tag: "s1", Ticket: "R-01", Kind: "ask"})

	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		n := len(p.APNs)
		p.mu.Unlock()
		mu.Lock()
		_, ok := got[owner]
		mu.Unlock()
		if (ok && n == 2 && got[other] != nil) || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	b := got[owner]
	if b == nil {
		t.Fatal("주인 기기에 오지 않음")
	}
	aps, _ := b["aps"].(map[string]any)
	if aps["category"] != "ASK" || b["ticket"] != "R-01" {
		t.Errorf("내용이 틀림: %v", b)
	}
	if _, ok := got[other]; !ok {
		t.Error("주인의 다른 기기에 오지 않음")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, d := range p.APNs {
		if d.Token == gone {
			t.Error("410 기기를 지우지 않음")
		}
	}
}

type handlerTransport struct{ h http.Handler }

func (t handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.h.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func TestAPNsOffWithoutConfig(t *testing.T) {
	p := loadPush(t.TempDir())
	if p.apns.ready() {
		t.Fatal("설정이 없는데 켜짐")
	}
	p.APNs = []apnsDevice{{Token: strings.Repeat("aa", 32)}}
	p.Send(pushMsg{Title: "x", Kind: "test"}) // 멈추거나 터지지 않아야 한다
}

func TestValidAPNsToken(t *testing.T) {
	if !validAPNsToken(strings.Repeat("ab", 32)) || validAPNsToken("zz") || validAPNsToken(strings.Repeat("g", 64)) {
		t.Fatal("토큰 검사가 틀림")
	}
}
