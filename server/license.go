package main

// 라이선스와 체험(12/6 라이선스 묶음, 설계 문서·「결정/고객 Mac과 휴대폰 연결」 c).
//   - 배포판(-edition release)만 검사한다. 개발판은 늘 통과.
//   - 라이선스 파일 <state>/license.json: 안내 서버(edge/src/license.ts)가 Ed25519로 서명해 준다. 공개 열쇠는 licensePubKeys에 박는다.
//     {v:1, kid, body:base64url(JSON), sig:base64url(Ed25519("railpunch-license1\n"+body))}
//     body {lid, mac, kind:paid|beta, issued, refresh, validUntil, updatesUntil}
//     · mac이 이 Mac id와 같아야 한다(다른 Mac으로 옮긴 파일은 쓸 수 없음).
//     · 하루 한 번 안내 서버에 다시 받는다(licenseLoop). 안내 서버에 닿지 않으면(offline) validUntil이 지나도 마지막 유효 파일로
//       기간 없이 계속 쓴다(12/7 S56, PRODUCT.md 13번 사용자 결정). 화면에는 licensed + 「확인 못 함 n일」(uncheckedDays)만, 막지 않는다.
//       환불·회수·초기화는 안내 서버가 revoked·not-active로 답할 때만 바로 지운다(S43). 서명·Mac id 검증은 그대로라 파일 위조는 막힌다.
//     · updatesUntil보다 늦게 만든 판(buildDate)은 이 라이선스로 쓰지 못한다(산 판은 계속 씀, 새 판은 갱신 필요).
//   - 체험: 14일, 시작은 첫 세션을 연 날. <state>/trial.json과 앱 키체인 값(RAILPUNCH_TRIAL_START, 밀리초) 중 이른 쪽.
//     재설치로 다시 14일이 되는 정도는 받아들인다(개인 도구, 결정 노트).
//   - 막는 것: 새 세션 열기, 휴대폰 원격 연결(짝 맺기·연결 요청). 이미 도는 세션 보기·끝내기, 기록·위키 보기는 막지 않는다.

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// buyURL: 「라이선스 사기」 주소. 안내 서버 /buy가 지금 결제 대행의 구매 링크로 넘긴다(대행사가 바뀌어도 앱은 그대로).
const buyURL = "https://railpun.ch/buy"

const (
	trialDays     = 14
	licenseDomain = "railpunch-license1\n"
)

// 라이선스 서명 공개 열쇠(kid → Ed25519 공개 열쇠 32바이트 base64). 열쇠 바꾸기 때는 옛·새를 함께 둔다(결정 노트 c).
// t로 시작하는 kid는 Polar sandbox 시험용이라 배포판에 넣지 않는다(license_keys_test.go가 막음). 12/7 B1에 t1을 빼고 k1로 바꿨다
// (t1로 서명된 sandbox 라이선스는 모두 「모르는 열쇠」가 되어 다시 받기를 시도한다).
// 비밀 열쇠는 wrangler secret LICENSE_SIGN_KEY("k1:<열쇠>")와 사용자 키체인 백업에만 있다(edge/scripts/license-key.mjs로 만든다).
var licensePubKeys = map[string]string{
	"k1": "unmxc57nJ3OmC1IPnGdJVAZ7ZpbBUJHcf4Ry2aMgFrw=", // 12/7 B1, 베타·출시용
}

// licenseTestKey: 시험 빌드만 "kid:base64"를 -ldflags -X로 넣는다(배포 빌드는 비움). 로컬 안내 서버 시험용.
var licenseTestKey string

func init() {
	if kid, k, ok := strings.Cut(licenseTestKey, ":"); ok {
		licensePubKeys[kid] = k
	}
}

// buildDate: 이 판을 만든 날(배포 빌드가 -ldflags "-X main.buildDate=2026-12-06"로 넣는다). 비면 업데이트 기간을 보지 않는다.
var buildDate string

type licenseFile struct {
	V    int    `json:"v"`
	Kid  string `json:"kid"`
	Body string `json:"body"`
	Sig  string `json:"sig"`
}

type licenseBody struct {
	Lid          string `json:"lid"`
	Mac          string `json:"mac"`
	Kind         string `json:"kind"`
	Issued       int64  `json:"issued"`
	Refresh      int64  `json:"refresh"`
	ValidUntil   int64  `json:"validUntil"`
	UpdatesUntil int64  `json:"updatesUntil"`
}

// verifyLicense: 서명·Mac id·형식을 본다. 기간은 보지 않는다(licenseStatus가 본다).
func verifyLicense(raw []byte, mac string, keys map[string]string) (*licenseBody, error) {
	var f licenseFile
	if err := json.Unmarshal(raw, &f); err != nil || f.V != 1 {
		return nil, errors.New("라이선스 파일 형식이 올바르지 않습니다")
	}
	pk, ok := keys[f.Kid]
	if !ok {
		return nil, fmt.Errorf("모르는 서명 열쇠입니다(%s)", clip(f.Kid, 20))
	}
	pub, err := base64.StdEncoding.DecodeString(pk)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("서명 공개 열쇠가 올바르지 않습니다")
	}
	sig, err := base64.RawURLEncoding.DecodeString(f.Sig)
	if err != nil || !ed25519.Verify(pub, []byte(licenseDomain+f.Body), sig) {
		return nil, errors.New("라이선스 서명이 맞지 않습니다")
	}
	bb, err := base64.RawURLEncoding.DecodeString(f.Body)
	if err != nil {
		return nil, errors.New("라이선스 내용 형식이 올바르지 않습니다")
	}
	var b licenseBody
	if err := json.Unmarshal(bb, &b); err != nil || b.Lid == "" || b.ValidUntil == 0 {
		return nil, errors.New("라이선스 내용 형식이 올바르지 않습니다")
	}
	if b.Mac != mac {
		return nil, errors.New("다른 Mac의 라이선스입니다")
	}
	return &b, nil
}

type licenseStatus struct {
	Direct       bool   `json:"direct,omitempty"`
	Edition      string `json:"edition"`
	State        string `json:"state"` // dev | licensed | trial | expired | update-expired
	Blocked      bool   `json:"blocked"`
	Msg          string `json:"msg,omitempty"`
	TrialStart   int64  `json:"trialStart,omitempty"`
	TrialEnd     int64  `json:"trialEnd,omitempty"`
	DaysLeft     int    `json:"daysLeft,omitempty"`
	Lid          string `json:"lid,omitempty"`
	Kind         string `json:"kind,omitempty"`
	UpdatesUntil int64  `json:"updatesUntil,omitempty"`
	ValidUntil   int64  `json:"validUntil,omitempty"`
	Refresh      int64  `json:"refresh,omitempty"`
	Problem      string `json:"problem,omitempty"` // 파일이 있는데 못 쓰는 까닭
	// 다시 받기 예정(refresh)이 지나도록 안내 서버에 확인하지 못한 날 수(마지막 발급 issued부터). 0이면 표시 안 함. 막지 않는다(S56)
	UncheckedDays int        `json:"uncheckedDays,omitempty"`
	BuyURL        string     `json:"buyUrl,omitempty"` // 배포판만
	Relay         *relayView `json:"relay,omitempty"`  // 휴대폰 중계 사용량·한도·등급(안내 서버 plan을 받은 뒤만, 12/7 S55)
}

// 신규 배포판은 세션·직접 연결·자동 업데이트에 키가 필요 없다.
// 종전 키는 공식 중계 권리 확인과 해제에만 남겨 둔다.
func newDirectLicenser(edition, dir, mac string) *licenser {
	l := newLicenser(edition, dir, mac)
	l.direct = edition == "release"
	return l
}

type licenser struct {
	direct  bool
	mu      sync.Mutex
	edition string
	dir     string
	mac     string
	keys    map[string]string
	now     func() time.Time // 판단 시각(시험 설정이면 앞당김)
	skew    time.Duration
}

func newLicenser(edition, dir, mac string) *licenser {
	l := &licenser{edition: edition, dir: dir, mac: mac, keys: licensePubKeys, now: time.Now}
	if d := licenseSkew(os.Getenv("RAILPUNCH_LICENSE_SKEW")); d > 0 {
		l.skew = d
		l.now = func() time.Time { return time.Now().Add(d) }
	}
	return l
}

// licenseSkew(12/6 S41, 앱 체험 알림 시험용): 라이선스 판단 시각을 앞으로만 옮긴다. "11d"·"36h"·"90m".
// 미래 쪽만 받는다(음수·0·형식 오류·400일 넘음은 무시). 그래서 체험을 늘리거나 기간을 늘리는 데는 못 쓴다.
// 체험 시작 기록과 안내 서버 요청(활성화·다시 받기)은 실제 시각 그대로다.
func licenseSkew(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	var d time.Duration
	if n, ok := strings.CutSuffix(v, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil {
			return 0
		}
		d = time.Duration(days) * 24 * time.Hour
	} else if x, err := time.ParseDuration(v); err == nil {
		d = x
	}
	if d <= 0 || d > 400*24*time.Hour {
		return 0
	}
	return d
}

func (l *licenser) path() string      { return filepath.Join(l.dir, "license.json") }
func (l *licenser) trialPath() string { return filepath.Join(l.dir, "trial.json") }

// trialStart: 기록된 체험 시작(밀리초). 없으면 0.
func (l *licenser) trialStart() int64 {
	var t struct{ Start int64 }
	if b, err := os.ReadFile(l.trialPath()); err == nil {
		_ = json.Unmarshal(b, &t)
	}
	if v, err := strconv.ParseInt(os.Getenv("RAILPUNCH_TRIAL_START"), 10, 64); err == nil && v > 0 && (t.Start == 0 || v < t.Start) {
		t.Start = v
	}
	return t.Start
}

// startTrial: 첫 세션을 열 때 부른다(배포판만, 이미 있으면 그대로).
func (l *licenser) startTrial() {
	if l.direct || l.edition != "release" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.trialStart() != 0 {
		return
	}
	b, _ := json.Marshal(map[string]int64{"start": time.Now().UnixMilli()}) // 실제 시각(시험 앞당김을 쓰면 체험이 늘어난다)
	if err := writeFileAtomic(l.trialPath(), b, 0o600); err != nil {
		log.Printf("체험 시작을 적지 못함: %v", err)
		return
	}
	log.Printf("체험 시작(%d일)", trialDays)
}

func (l *licenser) status() licenseStatus {
	st := licenseStatus{Edition: l.edition, Direct: l.direct}
	if l.edition != "release" {
		st.State = "dev"
		return st
	}
	if !l.direct {
		st.BuyURL = buyURL
	}
	now := l.now().UnixMilli()
	if raw, err := os.ReadFile(l.path()); err == nil {
		b, err := verifyLicense(raw, l.mac, l.keys)
		switch {
		case err != nil:
			st.Problem = err.Error()
		case !l.direct && buildDate != "" && b.UpdatesUntil > 0 && buildEnd() > b.UpdatesUntil:
			st.State, st.Blocked = "update-expired", true
			st.Lid, st.Kind, st.UpdatesUntil, st.ValidUntil = b.Lid, b.Kind, b.UpdatesUntil, b.ValidUntil
			st.Msg = "이 판은 라이선스 업데이트 기간 뒤에 나왔습니다. 업데이트를 갱신하거나 기간 안의 판을 쓰세요"
			return st
		default: // validUntil이 지나도(오프라인이 이어짐) licensed(S56). 회수는 licenseCheck가 서버 답으로만 지운다
			st.State = "licensed"
			st.Lid, st.Kind, st.UpdatesUntil, st.ValidUntil, st.Refresh = b.Lid, b.Kind, b.UpdatesUntil, b.ValidUntil, b.Refresh

			if b.Refresh > 0 && now > b.Refresh && b.Issued > 0 {
				st.UncheckedDays = int((now - b.Issued) / 86400_000)
			}
			return st
		}
	}
	if l.direct {
		st.State = "free"
		return st
	}
	start := l.trialStart()
	if start == 0 { // 아직 세션을 연 적 없음: 체험 전(막지 않음)
		st.State, st.DaysLeft = "trial", trialDays
		return st
	}
	end := start + int64(trialDays)*86400_000
	st.TrialStart, st.TrialEnd = start, end
	if now < end {
		st.State = "trial"
		st.DaysLeft = int((end - now + 86400_000 - 1) / 86400_000)
		return st
	}
	st.State, st.Blocked = "expired", true
	st.Msg = "체험 기간이 끝났습니다. 라이선스 키를 넣으면 새 세션과 휴대폰 연결을 다시 쓸 수 있습니다(지난 기록은 그대로 볼 수 있음)"
	return st
}

// buildEnd: buildDate 날의 끝(UTC, 밀리초)
func buildEnd() int64 {
	t, err := time.Parse("2006-01-02", buildDate)
	if err != nil {
		return 0
	}
	return t.Add(24*time.Hour - time.Millisecond).UnixMilli()
}

// blocked: 막아야 하면 까닭(화면에 그대로).
func (l *licenser) blocked() (bool, string) {
	st := l.status()
	return st.Blocked, st.Msg
}

// save: 안내 서버가 준 라이선스 파일을 확인하고 저장한다.
func (l *licenser) save(raw []byte) (*licenseBody, error) {
	b, err := verifyLicense(raw, l.mac, l.keys)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := writeFileAtomic(l.path(), raw, 0o600); err != nil {
		return nil, err
	}
	return b, nil
}

func (l *licenser) remove() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.Remove(l.path()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ── 안내 서버 요청(edge.go의 Mac마다 연결로) ──

// edgeLicense: {t:"license", op, key?} → 안내 서버 답 JSON. Mac마다 연결이 없으면 오류.
func (s *Server) edgeLicense(op string, extra map[string]any) (map[string]any, error) {
	f := s.rtc.edgeCall.Load()
	if f == nil {
		s.rtc.kickEdge("라이선스 요청") // 기다리는 중이면 다시 붙기를 당긴다. 사람이 누른 요청은 licensePost가 먼저 edgeReady로 1분 창을 연다(edge.go, 1.0.5)
		return nil, s.rtc.edgeOfflineErr(time.Now())
	}
	msg := map[string]any{"t": "license", "op": op}
	for k, v := range extra {
		msg[k] = v
	}
	data, err := (*f)(msg)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if e, _ := out["error"].(string); e != "" {
		code, _ := out["code"].(string)
		return out, &licenseErr{msg: clip(e, 200), code: clip(code, 40)}
	}
	return out, nil
}

func (s *Server) saveEdgeLicense(out map[string]any) (*licenseBody, error) {
	lic, _ := out["license"].(map[string]any)
	if lic == nil {
		return nil, errors.New("안내 서버 답에 라이선스가 없습니다")
	}
	raw, _ := json.Marshal(lic)
	return s.lic.save(raw)
}

// licenseErr: 안내 서버가 준 오류. code가 있으면 화면이 그걸로 고른다(mac-limit 등).
type licenseErr struct{ msg, code string }

func (e *licenseErr) Error() string { return e.msg }

// licenseFail: 400 {error, code}. code: mac-limit(Mac 2대 넘음) | bad-key | revoked | not-active | offline | 빈 값
func licenseFail(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	var rc *edgeReconnecting
	if errors.As(err, &rc) { // 안내 서버에 다시 붙는 중(1분 창, edge.go): 웹이 2초마다 다시 시도하며 진행을 그린다
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "code": "reconnecting", "retryIn": rc.RetryIn, "until": rc.Until})
		return
	}
	code := "offline"
	var le *licenseErr
	if errors.As(err, &le) {
		code = le.code
	}
	out := map[string]any{"error": err.Error(), "code": code}
	var eo *edgeOfflineError
	if errors.As(err, &eo) && eo.Code != 0 { // 안내 서버가 닫은 코드·이유(4029 등, edge.go)
		out["edgeCode"], out["reason"] = eo.Code, eo.Reason
	}
	w.WriteHeader(400)
	_ = json.NewEncoder(w).Encode(out)
}

// GET /api/license
func (s *Server) licenseGet(w http.ResponseWriter, r *http.Request) {
	st := s.lic.status()
	if st.Direct {
		st.UpdatesUntil = 0
	}
	if s.rtc != nil {
		st.Relay = s.rtc.relay.view()
	}
	writeJSON(w, st)
}

// POST /api/license/{op}: activate {key} | deactivate | renew(갱신 결제 주소)
func (s *Server) licensePost(w http.ResponseWriter, r *http.Request) {
	op := r.PathValue("op")
	var in struct{ Key string }
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in)
	switch op {
	case "activate":
		key := normLicenseKey(in.Key)
		if key == "" {
			licenseFail(w, &licenseErr{msg: "라이선스 키 모양이 올바르지 않습니다(RP-로 시작하는 20자)", code: "bad-key"})
			return
		}
		if err := s.edgeReady(time.Now()); err != nil { // 끊겨 있으면 1분 다시 연결 창: 503 reconnecting(edge.go, 1.0.5)
			licenseFail(w, err)
			return
		}
		out, err := s.edgeLicense("activate", map[string]any{"key": key})
		if err != nil {
			licenseFail(w, err)
			return
		}
		s.refreshLicenseRelay()
		if _, err := s.saveEdgeLicense(out); err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		log.Printf("라이선스 활성화됨")
	case "deactivate":
		if err := s.edgeReady(time.Now()); err != nil { // 끊겨 있으면 1분 다시 연결 창: 503 reconnecting(edge.go, 1.0.5)
			licenseFail(w, err)
			return
		}
		if _, err := s.edgeLicense("deactivate", nil); err != nil {
			licenseFail(w, err)
			return
		}
		s.refreshLicenseRelay()
		if err := s.lic.remove(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		log.Printf("이 Mac 라이선스 활성화 해제")
	case "relay-checkout", "relay-sync":
		if actorOf(r) != "mac" || s.rtc == nil || !s.lic.direct {
			http.Error(w, "이 컴퓨터에서만 사용할 수 있습니다", 403)
			return
		}
		if err := s.edgeReady(time.Now()); err != nil {
			licenseFail(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if op == "relay-checkout" {
			if s.lic.status().State == "licensed" {
				s.licenseCheck()
				if s.lic.status().State == "licensed" {
					s.licenseGet(w, r)
					return
				}
			}
			out, err := s.edgeLicense(op, nil)
			if err != nil {
				licenseFail(w, err)
				return
			}
			if out["plan"] != nil {
				s.refreshLicenseRelay()
				s.licenseGet(w, r)
				return
			}
			u, _ := out["url"].(string)
			if !strings.HasPrefix(u, "https://polar.sh/") && !strings.HasPrefix(u, "https://sandbox.polar.sh/") {
				http.Error(w, "결제 주소를 확인할 수 없습니다", 502)
				return
			}
			writeJSON(w, map[string]string{"url": u})
			return
		}
		if _, err := s.rtc.syncRelayPlan(); err != nil {
			licenseFail(w, err)
			return
		}
		s.rtc.turn.resetOfficial()
		s.licenseGet(w, r)
		return
	case "renew":
		if err := s.edgeReady(time.Now()); err != nil { // 끊겨 있으면 1분 다시 연결 창: 503 reconnecting(edge.go, 1.0.5)
			licenseFail(w, err)
			return
		}
		out, err := s.edgeLicense("renew", nil)
		if err != nil {
			licenseFail(w, err)
			return
		}
		go s.renewWatch(s.lic.status().UpdatesUntil)
		writeJSON(w, map[string]any{"url": out["url"]})
		return
	default:
		http.Error(w, "모르는 동작입니다", 404)
		return
	}
	s.licenseGet(w, r)
}

// normLicenseKey: 사람이 친 키를 표준 모양 RP-XXXXX-XXXXX-XXXXX-XXXXX로(Crockford base32, 헷갈리는 글자 바로잡기).
func normLicenseKey(k string) string {
	k = strings.ToUpper(strings.TrimSpace(k))
	k = strings.TrimPrefix(strings.TrimPrefix(k, "RP-"), "RP")
	var b strings.Builder
	for _, c := range k {
		switch {
		case c == '-' || c == ' ':
			continue
		case c == 'O':
			c = '0'
		case c == 'I' || c == 'L':
			c = '1'
		}
		if !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", c) {
			return ""
		}
		b.WriteRune(c)
	}
	s := b.String()
	if len(s) != 20 {
		return ""
	}
	return "RP-" + s[0:5] + "-" + s[5:10] + "-" + s[10:15] + "-" + s[15:20]
}

// licenseLoop: 하루 한 번(켜고 1분 뒤 포함) 안내 서버에 다시 받는다(12/6 S43).
// 환불·회수(revoked)나 지원 초기화·다른 곳에서 해제(not-active)로 답하면 유예 없이 바로 지운다(체험이 남았으면 체험, 아니면 만료).
// 인터넷이 안 되면(답 없음) 마지막 파일을 기간 없이 그대로 쓴다(S56). 지우는 것은 서버 답이 revoked·not-active일 때뿐.
func (s *Server) licenseLoop() {
	if s.lic.edition != "release" {
		return
	}
	time.Sleep(time.Minute) // 켜고 안내 서버에 붙을 시간
	var last time.Time
	for {
		if time.Since(last) >= 24*time.Hour {
			if s.licenseCheck() {
				last = time.Now()
			}
		}
		time.Sleep(time.Hour)
	}
}

// 갱신 결제 주소를 연 뒤 짧은 간격으로 다시 받는다(하루 한 번 확인을 기다리지 않고 업데이트 기간을 바로 반영, 12/7).
var renewEvery, renewFor = 30 * time.Second, 20 * time.Minute

// renewWatch: 업데이트 기간이 before보다 늘면 멈춘다. 한 번에 하나만 돈다.
func (s *Server) renewWatch(before int64) {
	if !s.renewing.CompareAndSwap(false, true) {
		return
	}
	defer s.renewing.Store(false)
	for end := time.Now().Add(renewFor); time.Now().Before(end); {
		time.Sleep(renewEvery)
		out, err := s.edgeLicense("refresh", nil)
		if err != nil {
			var le *licenseErr
			if errors.As(err, &le) && le.code != "offline" {
				return // 회수·해제 등은 정기 확인이 처리한다
			}
			continue
		}
		if _, err := s.saveEdgeLicense(out); err == nil && s.lic.status().UpdatesUntil > before {
			s.refreshLicenseRelay()
			log.Printf("갱신 반영됨: 업데이트 기간 %s까지", time.UnixMilli(s.lic.status().UpdatesUntil).Format("2006-01-02"))
			return
		}
	}
}

// licenseCheck: 한 번 확인. 답을 받았으면(성공·회수 모두) 참, 연결 문제면 거짓(한 시간 뒤 다시).
func (s *Server) licenseCheck() bool {
	st := s.lic.status()
	// 파일이 있는데 못 쓰는 경우(모르는 kid = 열쇠 바꾸기 뒤, 확인 기간 지남)도 다시 받아 본다.
	// 안내 서버가 이 Mac이 그 라이선스에 활성화돼 있을 때만 새 열쇠로 서명해 주므로 막기를 우회하지 못한다.
	if st.State != "licensed" && st.State != "update-expired" && st.Problem == "" {
		return true
	}
	out, err := s.edgeLicense("refresh", nil)
	if err == nil {
		if _, err = s.saveEdgeLicense(out); err == nil {
			s.refreshLicenseRelay()
			log.Printf("라이선스 확인됨")
			return true
		}
	}
	var le *licenseErr
	if errors.As(err, &le) && (le.code == "revoked" || le.code == "not-active") {
		s.refreshLicenseRelay()
		if rerr := s.lic.remove(); rerr != nil {
			log.Printf("라이선스를 지우지 못함: %v", rerr)
			return false
		}
		log.Printf("라이선스 해제됨(%s): %s", le.code, le.msg)
		return true
	}
	log.Printf("라이선스 확인 실패(마지막 파일로 계속 씀, 마지막 확인 %d일 전): %v", st.UncheckedDays, err)
	return false
}
