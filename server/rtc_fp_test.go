package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// 짝 정리(1.2.0): 승인 줄 지문 — 기기 목록 fp, 짝 답 deviceFp. 같은 값이고 Mac 지문과 같은 꼴, 저장 파일에는 없다.
func TestPairDeviceFp(t *testing.T) {
	s, rc := newTestRTC(t)
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	pub := base64.StdEncoding.EncodeToString(der)
	sum := sha256.Sum256(der)
	want := strings.ToUpper(fmt.Sprintf("%x-%x", sum[0:2], sum[2:4]))
	if got := devFp(pub); got != want || !regexp.MustCompile(`^[0-9A-F]{4}-[0-9A-F]{4}$`).MatchString(got) {
		t.Fatalf("devFp: %q, 바람 %q", got, want)
	}
	if devFp("!!") != "" || devFp("") != "" {
		t.Fatal("깨진 열쇠는 빈 지문")
	}

	rc.codes["654321"] = time.Now().Add(time.Minute)
	r := httptest.NewRequest("POST", "/api/rtc/pair", strings.NewReader(`{"code":"654321","pub":"`+pub+`","name":"폰"}`))
	w := httptest.NewRecorder()
	rc.pair(w, r)
	var pr map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &pr)
	if w.Code != 200 || pr["deviceFp"] != want {
		t.Fatalf("짝 답 deviceFp: %d %v", w.Code, pr)
	}

	lr := httptest.NewRequest("GET", "/api/rtc/devices", nil).WithContext(context.WithValue(context.Background(), actorKey{}, "mac"))
	lw := httptest.NewRecorder()
	rc.listDevices(lw, lr)
	var lst struct {
		Devices []rtcDevice `json:"devices"`
	}
	_ = json.Unmarshal(lw.Body.Bytes(), &lst)
	if len(lst.Devices) != 1 || !lst.Devices[0].Pending || lst.Devices[0].Fp != want {
		t.Fatalf("대기 기기 fp: %s", lw.Body)
	}
	// 원본·저장 파일에는 남지 않는다
	rc.mu.Lock()
	inMem := rc.devices[0].Fp
	rc.save()
	rc.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(s.state, "*.json"))
	for _, f := range files {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), `"fp"`) {
			t.Fatalf("%s에 fp가 저장됨", filepath.Base(f))
		}
	}
	if inMem != "" {
		t.Fatal("원본 기기 기록에 fp가 들어감")
	}
}

// 짝 정리(1.2.0): 새 번호를 받으면 같은 용도의 옛 번호(QR·6자리)는 바로 무효, 다른 용도 번호와 시간 한도(5분)는 그대로. 다시 받기 횟수 제한은 없다.
func TestPairingDropsOldCodes(t *testing.T) {
	_, rc := newTestRTC(t)
	now := time.Now()
	rc.mu.Lock()
	rc.codes["oldqr"], rc.codes["111111"] = now.Add(4*time.Minute), now.Add(4*time.Minute) // 휴대폰용 옛 번호
	rc.codes["wkqr"], rc.codeFor["wkqr"] = now.Add(4*time.Minute), "worker"                // Mac 짝 번호
	rc.codes["gone"] = now.Add(-time.Second)                                               // 시간 지남
	rc.dropCodesLocked(false, now)
	_, oldQR := rc.codes["oldqr"]
	_, oldShort := rc.codes["111111"]
	_, wk := rc.codes["wkqr"]
	_, gone := rc.codes["gone"]
	rc.mu.Unlock()
	if oldQR || oldShort || gone || !wk {
		t.Fatalf("휴대폰 번호 다시 받기: oldqr=%v short=%v gone=%v worker=%v", oldQR, oldShort, gone, wk)
	}
	rc.mu.Lock()
	rc.codes["newqr"] = now.Add(5 * time.Minute)
	rc.dropCodesLocked(true, now) // Mac 짝 번호를 새로 받아도 휴대폰 번호는 그대로
	_, wk = rc.codes["wkqr"]
	_, nq := rc.codes["newqr"]
	rc.mu.Unlock()
	if wk || !nq {
		t.Fatalf("Mac 짝 번호 다시 받기: worker=%v newqr=%v", wk, nq)
	}
	// 5분마다 하루 내내(288번) 다시 받아도 막히지 않는다(서버에 다시 받기 한도 없음)
	for i := 0; i < 288; i++ {
		rc.mu.Lock()
		rc.dropCodesLocked(false, now)
		rc.codes[fmt.Sprint("c", i)] = now.Add(5 * time.Minute)
		n := len(rc.codes)
		rc.mu.Unlock()
		if n != 1 { // 늘 지금 번호 하나만 산다
			t.Fatalf("%d번째 다시 받기 뒤 번호 수 %d", i, n)
		}
	}
}

// 짝 정리(1.2.0, 기획 12/10): 같은 용도의 번호가 살아 있으면 다시 물어도 같은 번호(탭 둘·메뉴바 창·127.0.0.1/localhost),
// force=1이면 새 번호·옛 번호 무효, 만료 뒤에는 저절로 새 번호, worker 용도는 따로. 답에 issuedAt·expiresAt(ms).
func TestPairingReusesLiveCode(t *testing.T) {
	_, rc := newTestRTC(t)
	type ans struct {
		Code, Short         string
		IssuedAt, ExpiresAt int64
		Expires             int
	}
	ask := func(q string) ans {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/rtc/pairing"+q, nil).WithContext(context.WithValue(context.Background(), actorKey{}, "mac"))
		w := httptest.NewRecorder()
		rc.pairing(w, r)
		var a ans
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil || a.Code == "" || a.Short == "" {
			t.Fatalf("pairing%s: %d %s", q, w.Code, w.Body)
		}
		if a.ExpiresAt-a.IssuedAt != 300_000 || a.Expires < 290 || a.Expires > 300 {
			t.Fatalf("pairing%s 시각: %+v", q, a)
		}
		a.Expires = 0 // 남은 초는 물을 때마다 줄어든다: 같은 번호 비교에서 뺀다
		return a
	}
	live := func(c string) bool { rc.mu.Lock(); defer rc.mu.Unlock(); _, ok := rc.codes[c]; return ok }

	a := ask("")
	if b := ask("?base=https://railpun.ch"); b != a { // 살아 있으면 같은 번호·같은 발급 시각(다른 base로 물어도)
		t.Fatalf("살아 있는데 새 번호: %+v → %+v", a, b)
	}
	w := ask("?purpose=worker") // worker 용도는 따로, 휴대폰 번호는 그대로
	if w.Code == a.Code || w.Short == a.Short || !live(a.Code) || !live(a.Short) {
		t.Fatalf("worker 번호가 휴대폰 번호를 건드림: %+v %+v", a, w)
	}
	if w2 := ask("?purpose=worker"); w2 != w {
		t.Fatalf("worker 살아 있는데 새 번호: %+v → %+v", w, w2)
	}

	f := ask("?force=1") // [새 QR]: 새 번호, 옛 번호 바로 무효, worker 번호는 그대로
	if f.Code == a.Code || f.IssuedAt < a.IssuedAt || live(a.Code) || live(a.Short) || !live(f.Code) || !live(f.Short) || !live(w.Code) {
		t.Fatalf("force: 옛 %+v 새 %+v", a, f)
	}
	if g := ask(""); g != f {
		t.Fatalf("force 뒤 다시 물으면 같은 새 번호여야: %+v → %+v", f, g)
	}

	// 한쪽(QR)을 이미 썼으면 그 벌은 끝: 새 번호
	rc.mu.Lock()
	delete(rc.codes, f.Code)
	rc.mu.Unlock()
	u := ask("")
	if u.Code == f.Code || live(f.Short) {
		t.Fatalf("쓴 번호 뒤: %+v → %+v", f, u)
	}

	// 만료 뒤에는 저절로 새 번호
	rc.mu.Lock()
	p := rc.pairNow[false]
	p.exp = time.Now().Add(-time.Second)
	rc.pairNow[false] = p
	rc.codes[p.code], rc.codes[p.short] = p.exp, p.exp
	rc.mu.Unlock()
	e := ask("")
	if e.Code == u.Code || e.Short == u.Short || live(u.Code) || !live(w.Code) {
		t.Fatalf("만료 뒤: %+v → %+v", u, e)
	}
}
