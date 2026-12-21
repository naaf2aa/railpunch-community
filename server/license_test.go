package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func signTestLicense(priv ed25519.PrivateKey, kid string, b licenseBody) []byte {
	bb, _ := json.Marshal(b)
	body := base64.RawURLEncoding.EncodeToString(bb)
	sig := ed25519.Sign(priv, []byte(licenseDomain+body))
	out, _ := json.Marshal(licenseFile{V: 1, Kid: kid, Body: body, Sig: base64.RawURLEncoding.EncodeToString(sig)})
	return out
}

// 라이선스 묶음: 서명·Mac id 확인, 체험 14일, 37일 유예, 업데이트 기간, 개발판은 검사 없음.
func TestLicenseStatus(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	keys := map[string]string{"k1": base64.StdEncoding.EncodeToString(pub)}
	dir := t.TempDir()
	now := time.Now().Add(time.Second) // 체험 시작(실제 시각)보다 조금 뒤: 남은 날 올림이 흔들리지 않게
	l := newLicenser("release", dir, "mac1")
	l.keys, l.now = keys, func() time.Time { return now }
	t.Setenv("RAILPUNCH_TRIAL_START", "")

	if st := l.status(); st.State != "trial" || st.Blocked || st.TrialStart != 0 {
		t.Fatalf("세션 전 체험: %+v", st)
	}
	l.startTrial()
	if st := l.status(); st.State != "trial" || st.DaysLeft != 14 {
		t.Fatalf("체험 시작: %+v", st)
	}
	now = now.Add(15 * 24 * time.Hour)
	if st := l.status(); st.State != "expired" || !st.Blocked {
		t.Fatalf("체험 끝: %+v", st)
	}
	// 앱 키체인 값이 더 이르면 그쪽
	t.Setenv("RAILPUNCH_TRIAL_START", "1")
	if l.trialStart() != 1 {
		t.Fatal("키체인 값")
	}
	t.Setenv("RAILPUNCH_TRIAL_START", "")

	ms := now.UnixMilli()
	good := licenseBody{Lid: "L1", Mac: "mac1", Kind: "paid", Issued: ms, Refresh: ms + 7*86400_000, ValidUntil: ms + 37*86400_000, UpdatesUntil: ms + 365*86400_000}
	if _, err := l.save(signTestLicense(priv, "k1", good)); err != nil {
		t.Fatal(err)
	}
	if st := l.status(); st.State != "licensed" || st.Blocked || st.Lid != "L1" {
		t.Fatalf("라이선스: %+v", st)
	}
	// 남의 Mac·다른 열쇠·고친 내용은 받지 않는다
	other := good
	other.Mac = "mac2"
	if _, err := l.save(signTestLicense(priv, "k1", other)); err == nil {
		t.Fatal("다른 Mac 라이선스를 받음")
	}
	_, priv2, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := l.save(signTestLicense(priv2, "k1", good)); err == nil {
		t.Fatal("다른 열쇠 서명을 받음")
	}
	raw := signTestLicense(priv, "k1", good)
	var f licenseFile
	_ = json.Unmarshal(raw, &f)
	bb, _ := base64.RawURLEncoding.DecodeString(f.Body)
	f.Body = base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(bb), `"paid"`, `"beta"`, 1)))
	tampered, _ := json.Marshal(f)
	if _, err := l.save(tampered); err == nil {
		t.Fatal("고친 라이선스를 받음")
	}
	// 업데이트 기간 뒤에 나온 판
	old := buildDate
	buildDate = now.Add(400 * 24 * time.Hour).Format("2006-01-02")
	if st := l.status(); st.State != "update-expired" || !st.Blocked {
		t.Fatalf("업데이트 기간: %+v", st)
	}
	buildDate = old
	// S56: 다시 받기 예정 전에는 「확인 못 함」 없음, 지나면 날 수. validUntil(37일)이 지나도 licensed 그대로(막지 않음)
	if st := l.status(); st.UncheckedDays != 0 {
		t.Fatalf("예정 전 확인 못 함: %+v", st)
	}
	now = now.Add(38 * 24 * time.Hour)
	if st := l.status(); st.State != "licensed" || st.Blocked || st.Problem != "" || st.UncheckedDays != 38 {
		t.Fatalf("오프라인 38일: %+v", st)
	}
	buildDate = now.Add(400 * 24 * time.Hour).Format("2006-01-02") // 오프라인이어도 업데이트 기간 판단은 그대로
	if st := l.status(); st.State != "update-expired" || !st.Blocked {
		t.Fatalf("오프라인 + 업데이트 기간: %+v", st)
	}
	buildDate = old
	// 개발판은 검사 없음
	if st := newLicenser("dev", dir, "mac1").status(); st.State != "dev" || st.Blocked {
		t.Fatalf("개발판: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "trial.json")); err != nil {
		t.Fatal("trial.json 없음")
	}
}

// S41: 시험용 시각 앞당김은 미래 쪽만, 체험 시작 기록은 실제 시각.
func TestLicenseSkew(t *testing.T) {
	for in, want := range map[string]time.Duration{"11d": 11 * 24 * time.Hour, "36h": 36 * time.Hour, "-3d": 0, "-1h": 0, "0d": 0, "abc": 0, "": 0, "500d": 0} {
		if got := licenseSkew(in); got != want {
			t.Errorf("%q → %v, 바람 %v", in, got, want)
		}
	}
	t.Setenv("RAILPUNCH_LICENSE_SKEW", "11d")
	t.Setenv("RAILPUNCH_TRIAL_START", "")
	l := newLicenser("release", t.TempDir(), "mac1")
	l.startTrial()
	if d := time.Since(time.UnixMilli(l.trialStart())); d < 0 || d > time.Minute {
		t.Fatalf("체험 시작이 실제 시각이 아님: %v", d)
	}
	if st := l.status(); st.State != "trial" || st.DaysLeft != 3 {
		t.Fatalf("11일 앞당김이면 3일 남음: %+v", st)
	}
	t.Setenv("RAILPUNCH_LICENSE_SKEW", "15d")
	if st := newLicenser("release", l.dir, "mac1").status(); st.State != "expired" || !st.Blocked {
		t.Fatalf("15일 앞당김이면 끝남: %+v", st)
	}
}

func TestLicenseKeyNorm(t *testing.T) {
	for in, want := range map[string]string{
		"RP-ABCDE-FGH1K-MNPQR-STVWX": "RP-ABCDE-FGH1K-MNPQR-STVWX",
		"rp abcde fghik mnpqr stvwx": "RP-ABCDE-FGH1K-MNPQR-STVWX",
		"abcdefgh1kmnpqrstvwo":       "RP-ABCDE-FGH1K-MNPQR-STVW0",
		"RP-ABCDE":                   "",
		"RP-ABCDE-FGH1K-MNPQR-STVWU": "",
	} {
		if got := normLicenseKey(in); got != want {
			t.Errorf("%q → %q, 바람 %q", in, got, want)
		}
	}
}

// 배포판 체험이 끝나면 새 세션과 휴대폰 연결을 막는다.
func TestLegacyLicenseBlocks(t *testing.T) {
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir(), Edition: "release"})
	if err != nil || s.lic == nil {
		t.Fatal(err)
	}
	s.lic.direct = false                   // 이전 판매판 호환 시험
	t.Setenv("RAILPUNCH_TRIAL_START", "1") // 오래전에 시작한 체험
	req := httptest.NewRequest("POST", "/api/sessions", strings.NewReader(`{"agent":"shell","project":"`+DefaultID+`"}`))
	req.Header.Set("Authorization", "Bearer "+s.token)
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("새 세션: %d %s", rec.Code, rec.Body)
	}
	req = httptest.NewRequest("POST", "/api/rtc/offer", strings.NewReader(`{}`))
	req.Header.Set("Origin", "https://railpun.ch")
	rec = httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusPaymentRequired || !strings.Contains(rec.Body.String(), "license") {
		t.Fatalf("원격 연결: %d %s", rec.Code, rec.Body)
	}
	req = httptest.NewRequest("GET", "/api/license", nil)
	req.Header.Set("Authorization", "Bearer "+s.token)
	rec = httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"state":"expired"`) || !strings.Contains(rec.Body.String(), `"buyUrl":"https://railpun.ch/buy"`) {
		t.Fatalf("상태: %s", rec.Body)
	}
	// 안내 서버에 붙지 않았으면 활성화는 알기 쉬운 오류
	req = httptest.NewRequest("POST", "/api/license/activate", strings.NewReader(`{"key":"RP-ABCDE-FGH1K-MNPQR-STVWX"}`))
	req.Header.Set("Authorization", "Bearer "+s.token)
	rec = httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "안내 서버") || !strings.Contains(rec.Body.String(), `"code":"offline"`) {
		t.Fatalf("활성화: %d %s", rec.Code, rec.Body)
	}
}

// S43: 확인에서 회수(revoked)·해제(not-active)면 유예 없이 지우고, 연결 문제면 그대로 둔다.
func TestLicenseCheckRevoked(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir(), Edition: "release"})
	if err != nil || s.lic == nil {
		t.Fatal(err)
	}
	t.Setenv("RAILPUNCH_TRIAL_START", "")
	s.lic.keys = map[string]string{"k1": base64.StdEncoding.EncodeToString(pub)}
	ms := time.Now().UnixMilli()
	lic := licenseBody{Lid: "L1", Mac: s.lic.mac, Kind: "paid", Issued: ms, Refresh: ms + 7*86400_000, ValidUntil: ms + 37*86400_000, UpdatesUntil: ms + 365*86400_000}
	answer := `{"error":"인터넷 문제"}`
	var fail error
	call := func(map[string]any) ([]byte, error) { return []byte(answer), fail }
	s.rtc.edgeCall.Store(&call)
	save := func() {
		if _, err := s.lic.save(signTestLicense(priv, "k1", lic)); err != nil {
			t.Fatal(err)
		}
	}
	save()
	fail = errors.New("안내 서버 답 없음")
	if s.licenseCheck() || s.lic.status().State != "licensed" {
		t.Fatal("연결 문제인데 지움")
	}
	// S56: 오프라인이 40일 이어져(validUntil 지남)도 licensed, 그 사이 서버가 revoked로 답하면 바로 지움
	lic40 := lic
	lic40.Issued, lic40.Refresh, lic40.ValidUntil = ms-40*86400_000, ms-33*86400_000, ms-3*86400_000
	if _, err := s.lic.save(signTestLicense(priv, "k1", lic40)); err != nil {
		t.Fatal(err)
	}
	if s.licenseCheck() {
		t.Fatal("연결 문제인데 답을 받은 것으로 봄")
	}
	if st := s.lic.status(); st.State != "licensed" || st.Blocked || st.UncheckedDays != 40 {
		t.Fatalf("오프라인 40일: %+v", st)
	}
	if b, _ := s.lic.blocked(); b {
		t.Fatal("오프라인 40일인데 막음")
	}
	fail = nil
	answer = `{"error":"사용할 수 없는 라이선스입니다(환불 또는 회수됨)","code":"revoked"}`
	if !s.licenseCheck() || s.lic.status().State != "free" {
		t.Fatalf("회수인데 남음: %+v", s.lic.status())
	}
	save()
	answer = `{"error":"이 Mac은 활성화가 해제되었습니다","code":"not-active"}`
	if !s.licenseCheck() || s.lic.status().State == "licensed" {
		t.Fatal("해제인데 남음")
	}
	// 모르는 kid로 서명된 옛 파일(열쇠 바꾸기 뒤)도 다시 받아 새 파일로 바꾼다
	if _, err := os.Stat(s.lic.path()); err == nil {
		t.Fatal("앞 시험이 파일을 남김")
	}
	_ = os.WriteFile(s.lic.path(), signTestLicense(priv, "old", lic), 0o600)
	if st := s.lic.status(); st.Problem == "" {
		t.Fatalf("모르는 kid인데 문제 없음: %+v", st)
	}
	lic3 := lic
	b3, _ := json.Marshal(map[string]any{"license": json.RawMessage(signTestLicense(priv, "k1", lic3))})
	answer = string(b3)
	if !s.licenseCheck() || s.lic.status().State != "licensed" {
		t.Fatalf("열쇠 바꾸기 뒤 다시 받기 실패: %+v", s.lic.status())
	}
	save()
	lic2 := lic
	lic2.Issued = ms + 1000
	b, _ := json.Marshal(map[string]any{"license": json.RawMessage(signTestLicense(priv, "k1", lic2))})
	answer = string(b)
	if !s.licenseCheck() || s.lic.status().State != "licensed" {
		t.Fatal("다시 받기 실패")
	}
}

// 갱신 결제 주소를 연 뒤: 업데이트 기간이 늘 때까지 짧게 다시 받고, 늘면 멈춘다.
func TestRenewWatch(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir(), Edition: "release"})
	if err != nil || s.lic == nil {
		t.Fatal(err)
	}
	t.Setenv("RAILPUNCH_TRIAL_START", "")
	s.lic.keys = map[string]string{"k1": base64.StdEncoding.EncodeToString(pub)}
	oldEvery, oldFor := renewEvery, renewFor
	renewEvery, renewFor = 10*time.Millisecond, 2*time.Second
	defer func() { renewEvery, renewFor = oldEvery, oldFor }()
	ms := time.Now().UnixMilli()
	lic := licenseBody{Lid: "L1", Mac: s.lic.mac, Kind: "paid", Issued: ms, Refresh: ms + 7*86400_000, ValidUntil: ms + 37*86400_000, UpdatesUntil: ms + 365*86400_000}
	if _, err := s.lic.save(signTestLicense(priv, "k1", lic)); err != nil {
		t.Fatal(err)
	}
	before := s.lic.status().UpdatesUntil
	var mu sync.Mutex
	calls, syncs := 0, 0
	call := func(q map[string]any) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if q["op"] == "relay-sync" {
			syncs++
			return []byte(`{"plan":{"month":"2026-12","relayTier":"licensed"}}`), nil
		}
		if q["op"] != "refresh" {
			t.Fatalf("unexpected operation %v", q["op"])
		}
		calls++
		l := lic
		if calls >= 3 { // 세 번째 확인에서 웹훅이 처리돼 1년 늘었다
			l.UpdatesUntil += 365 * 86400_000
		}
		b, _ := json.Marshal(map[string]any{"license": json.RawMessage(signTestLicense(priv, "k1", l))})
		return b, nil
	}
	s.rtc.edgeCall.Store(&call)
	s.renewWatch(before)
	if got := s.lic.status().UpdatesUntil; got <= before {
		t.Fatalf("늘지 않음: %d <= %d", got, before)
	}
	if syncs != 1 || s.rtc.relay.planNow().Tier != "licensed" {
		t.Fatalf("갱신 후 중계 재확인 %d번", syncs)
	}
	if calls != 3 {
		t.Fatalf("늘어난 뒤에도 계속 물음: %d번", calls)
	}
	if s.renewing.Load() {
		t.Fatal("끝났는데 도는 중 표시")
	}
}

func TestRelayLicenseTransitions(t *testing.T) {
	s, r := newTestRTC(t)
	s.lic = newDirectLicenser("release", s.state, "test")
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s.lic.keys = map[string]string{"k1": base64.StdEncoding.EncodeToString(pub)}
	now := time.Now().UnixMilli()
	lic := signTestLicense(priv, "k1", licenseBody{Lid: "L1", Mac: "test", Kind: "paid", Issued: now, Refresh: now + 7*86400_000, ValidUntil: now + 37*86400_000, UpdatesUntil: now + 365*86400_000})
	plan := edgePlan{Month: "2026-12", Tier: "trial"}
	call := func(q map[string]any) ([]byte, error) {
		switch q["op"] {
		case "activate":
			plan.Tier = "licensed"
			return json.Marshal(map[string]any{"license": json.RawMessage(lic)})
		case "deactivate":
			plan.Tier = "free"
			return []byte(`{"ok":true}`), nil
		case "relay-sync":
			return json.Marshal(map[string]any{"plan": plan})
		}
		return nil, errors.New("unexpected operation")
	}
	r.edgeCall.Store(&call)
	fetch := func() ([]iceServer, time.Duration, error) {
		return []iceServer{{URLs: []string{"turn:test.invalid"}}}, 4 * time.Hour, nil
	}
	r.turn.edge.Store(&fetch)
	r.relay.setPlan(plan)
	if _, ttl, direct := r.connectionICE(); direct || ttl == 0 {
		t.Error("trial blocked before rollout")
	}
	r.relay.setPlan(edgePlan{Month: plan.Month, Tier: "free"})
	for _, op := range []string{"activate", "deactivate"} {
		req := httptest.NewRequest("POST", "/api/license/"+op, strings.NewReader(`{"key":"RP-ABCDE-FGH1K-MNPQR-STVWX"}`))
		req.SetPathValue("op", op)
		rec := httptest.NewRecorder()
		s.licensePost(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s status %d", op, rec.Code)
		}
		if r.relay.planNow().Tier != plan.Tier || !r.turn.until.IsZero() {
			t.Errorf("stale grant after %s", op)
		}
		if _, ttl, direct := r.connectionICE(); (ttl > 0) != (op == "activate") || direct != (op == "deactivate") {
			t.Errorf("incorrect ICE after %s", op)
		}
	}
}
