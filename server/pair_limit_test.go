package main

// 1.3.0 짝 5대 제한(결정/짝 기기 5대 제한과 팀 판 후보, 12/10): 휴대폰·웹은 승인 대기 포함 최대 5대, Mac끼리 짝은 세지 않음,
// 넘치면 409 pair-limit(번호는 쓰지 않은 채 남음), 지운 뒤 다시 됨, 승인 대기 휴대폰·웹은 24시간 뒤 지움(Mac은 10분).

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newPub(t *testing.T) string {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return base64.StdEncoding.EncodeToString(der)
}

func pairTry(t *testing.T, rc *RTC, code, kind string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	rc.mu.Lock()
	if _, ok := rc.codes[code]; !ok {
		rc.codes[code] = time.Now().Add(time.Minute)
	}
	rc.mu.Unlock()
	body := `{"code":"` + code + `","pub":"` + newPub(t) + `","name":"폰","kind":"` + kind + `"}`
	r := httptest.NewRequest("POST", "/api/rtc/pair", strings.NewReader(body))
	w := httptest.NewRecorder()
	rc.pair(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func TestPairLimit(t *testing.T) {
	_, rc := newTestRTC(t)
	// 이미 짝: 승인한 앱 2, 승인 대기 웹 1, 종류 모름 옛 기록 1, Mac 3(세지 않음)
	rc.mu.Lock()
	now := time.Now()
	rc.devices = append(rc.devices,
		rtcDevice{ID: "dev-a1", Kind: "app", Pub: newPub(t), PairedAt: now},
		rtcDevice{ID: "dev-a2", Kind: "app", Pub: newPub(t), PairedAt: now},
		rtcDevice{ID: "dev-w1", Kind: "web", Pub: newPub(t), PairedAt: now, Pending: true},
		rtcDevice{ID: "dev-old", Pub: newPub(t), PairedAt: now},
		rtcDevice{ID: "dev-m1", Kind: "mac", Pub: newPub(t), PairedAt: now},
		rtcDevice{ID: "dev-m2", Kind: "mac", Pub: newPub(t), PairedAt: now},
		rtcDevice{ID: "dev-m3", Kind: "mac", Pub: newPub(t), PairedAt: now, Pending: true},
	)
	if n := rc.phoneCountLocked(); n != 4 {
		t.Fatalf("셈 %d, 바람 4(Mac 빼고 대기·옛 기록 포함)", n)
	}
	rc.mu.Unlock()

	// 5대째는 된다(승인 대기로 들어가 셈에 든다)
	if w, _ := pairTry(t, rc, "100001", "web"); w.Code != 200 {
		t.Fatalf("5대째: %d %s", w.Code, w.Body)
	}
	// 6대째는 409 pair-limit, 번호는 남는다
	w, out := pairTry(t, rc, "100002", "app")
	if w.Code != 409 || out["code"] != "pair-limit" || out["limit"] != float64(5) || out["count"] != float64(5) || !strings.Contains(out["error"].(string), "5대까지") {
		t.Fatalf("6대째: %d %s", w.Code, w.Body)
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatal("JSON이 아님")
	}
	rc.mu.Lock()
	_, kept := rc.codes["100002"]
	n := len(rc.devices)
	rc.mu.Unlock()
	if !kept || n != 8 {
		t.Fatalf("번호 남음 %v, 기기 %d", kept, n)
	}
	// 틀린 번호는 대수를 알려 주지 않는다(지금처럼 403 글)
	r := httptest.NewRequest("POST", "/api/rtc/pair", strings.NewReader(`{"code":"999999","pub":"`+newPub(t)+`"}`))
	ww := httptest.NewRecorder()
	rc.pair(ww, r)
	if ww.Code != 403 || strings.Contains(ww.Body.String(), "pair-limit") {
		t.Fatalf("틀린 번호: %d %s", ww.Code, ww.Body)
	}
	// Mac 짝 요청은 5대 셈으로 막지 않는다(이 판에서는 감춤 스위치로 404일 수 있음, pair-limit은 아님)
	rc.mu.Lock()
	rc.codes["100003"], rc.codeFor["100003"] = time.Now().Add(time.Minute), "worker"
	rc.mu.Unlock()
	if w, out := pairTry(t, rc, "100003", "mac"); w.Code == 409 && out["code"] == "pair-limit" {
		t.Fatal("Mac 짝을 5대 셈으로 막음")
	}

	// 하나 지우면 같은 번호(QR)로 다시 된다
	rc.mu.Lock()
	for i, d := range rc.devices {
		if d.ID == "dev-old" {
			rc.devices = append(rc.devices[:i], rc.devices[i+1:]...)
			break
		}
	}
	rc.mu.Unlock()
	if w, _ := pairTry(t, rc, "100002", "app"); w.Code != 200 {
		t.Fatalf("지운 뒤 다시: %d %s", w.Code, w.Body)
	}
	rc.mu.Lock()
	_, kept = rc.codes["100002"]
	rc.mu.Unlock()
	if kept {
		t.Fatal("성공한 번호가 남음(한 번만)")
	}
	if w, out := pairTry(t, rc, "100004", "web"); w.Code != 409 || out["code"] != "pair-limit" {
		t.Fatalf("다시 6대째: %d %s", w.Code, w.Body)
	}
}

// 승인 대기 정리: 휴대폰·웹 24시간, Mac 10분. 승인한 기기는 오래돼도 그대로. 정리 뒤 빈자리로 짝이 된다.
func TestPairPendingExpiry(t *testing.T) {
	_, rc := newTestRTC(t)
	now := time.Now()
	rc.mu.Lock()
	rc.devices = append(rc.devices,
		rtcDevice{ID: "dev-w-old", Kind: "web", Pub: newPub(t), PairedAt: now.Add(-25 * time.Hour), Pending: true},
		rtcDevice{ID: "dev-a-23h", Kind: "app", Pub: newPub(t), PairedAt: now.Add(-23 * time.Hour), Pending: true},
		rtcDevice{ID: "dev-x-old", Pub: newPub(t), PairedAt: now.Add(-48 * time.Hour), Pending: true}, // 종류 모름도 휴대폰 쪽
		rtcDevice{ID: "dev-a-ok", Kind: "app", Pub: newPub(t), PairedAt: now.Add(-90 * 24 * time.Hour)},
		rtcDevice{ID: "dev-m-11m", Kind: "mac", Pub: newPub(t), PairedAt: now.Add(-11 * time.Minute), Pending: true},
		rtcDevice{ID: "dev-m-9m", Kind: "mac", Pub: newPub(t), PairedAt: now.Add(-9 * time.Minute), Pending: true},
		rtcDevice{ID: "dev-w2", Kind: "web", Pub: newPub(t), PairedAt: now},
		rtcDevice{ID: "dev-w3", Kind: "web", Pub: newPub(t), PairedAt: now},
	)
	rc.mu.Unlock()
	rc.dropStalePendingMacs()
	rc.mu.Lock()
	var ids []string
	for _, d := range rc.devices {
		ids = append(ids, d.ID)
	}
	n := rc.phoneCountLocked()
	rc.mu.Unlock()
	if got := strings.Join(ids, ","); got != "dev-a-23h,dev-a-ok,dev-m-9m,dev-w2,dev-w3" {
		t.Fatalf("남은 기기: %s", got)
	}
	if n != 4 {
		t.Fatalf("셈 %d", n)
	}

	// pair가 셈 전에 정리한다: 24시간 넘은 대기 하나를 더 두고 5대를 채워도, 짝은 된다
	rc.mu.Lock()
	rc.devices = append(rc.devices, rtcDevice{ID: "dev-w-stale", Kind: "web", Pub: newPub(t), PairedAt: now.Add(-30 * time.Hour), Pending: true})
	rc.mu.Unlock()
	if w, _ := pairTry(t, rc, "200001", "web"); w.Code != 200 {
		t.Fatalf("정리 뒤 짝: %d %s", w.Code, w.Body)
	}
	rc.mu.Lock()
	for _, d := range rc.devices {
		if d.ID == "dev-w-stale" {
			t.Error("오래된 대기 기기가 남음")
		}
	}
	rc.mu.Unlock()
}
