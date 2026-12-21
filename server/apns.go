package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// iPhone·iPad 앱 알림(APNs). 웹 푸시(push.go)와 같은 알림을 같은 거르기로 앱에도 보낸다.
//
//   - 설정: ~/.hatch/apns.json {"keyId","teamId","topic","keyFile"}와 Apple 개발자 사이트에서 받은 .p8 열쇠 파일.
//     .p8은 비밀값이라 화면·대화에 내지 않는다. 파일이 없으면 앱 알림만 조용히 꺼진다.
//   - 인증: 토큰 방식. .p8(ECDSA P-256)로 ES256 JWT를 만들어 50분마다 새로 만든다(Apple은 20~60분 사이를 요구).
//   - 기기: 앱이 받은 기기 토큰과 환경(sandbox=Xcode로 설치한 개발 빌드, production=TestFlight·App Store)을
//     /api/push/apns로 올린다. Apple이 410(Unregistered)·400(BadDeviceToken)을 주면 지운다.
//   - 내용(4.7 ②, 12/5): alert는 일반 문구, 내용은 기기 열쇠로 감싸 v·kid·n·e로 싣고 mutable-content로 알림 확장이 푼다(pushseal.go).

type apnsDevice struct {
	Token  string    `json:"token"` // 16진수
	Env    string    `json:"env"`   // sandbox | production
	Member string    `json:"member,omitempty"`
	Lang   string    `json:"lang,omitempty"`
	Device string    `json:"device,omitempty"` // 이 토큰을 올린 짝 맺은 기기(채널로 들어온 등록만). 그 기기 열쇠로 감싼다(pushseal.go)
	Added  time.Time `json:"added"`
}

type apnsTarget struct {
	d   apnsDevice
	key *pushKey
}

type apnsConfig struct {
	KeyID   string `json:"keyId"`
	TeamID  string `json:"teamId"`
	Topic   string `json:"topic"`   // 앱 번들 ID(ch.railpun.app)
	KeyFile string `json:"keyFile"` // .p8 경로. 상대 경로면 ~/.hatch 기준
}

type APNs struct {
	mu     sync.Mutex
	cfg    apnsConfig
	key    *ecdsa.PrivateKey
	jwt    string
	jwtAt  time.Time
	client *http.Client
	hosts  map[string]string // 환경 → 주소(시험에서 바꾼다)
}

func loadAPNs(stateDir string) *APNs {
	a := &APNs{client: &http.Client{Timeout: 15 * time.Second}, hosts: map[string]string{
		"sandbox":    "https://api.sandbox.push.apple.com",
		"production": "https://api.push.apple.com",
	}}
	b, err := os.ReadFile(filepath.Join(stateDir, "apns.json"))
	if err != nil {
		return a
	}
	if err := json.Unmarshal(b, &a.cfg); err != nil {
		log.Printf("앱 알림 설정(apns.json)을 읽지 못했습니다: %v", err)
		return a
	}
	if a.cfg.Topic == "" {
		a.cfg.Topic = "ch.railpun.app"
	}
	kf := a.cfg.KeyFile
	if kf != "" && !filepath.IsAbs(kf) {
		kf = filepath.Join(stateDir, kf)
	}
	k, err := parseP8(kf)
	if err != nil {
		log.Printf("앱 알림 열쇠를 읽지 못했습니다: %v", err)
		return a
	}
	if a.cfg.KeyID == "" || a.cfg.TeamID == "" {
		log.Printf("앱 알림 설정에 keyId·teamId가 없습니다")
		return a
	}
	a.key = k
	log.Printf("앱 알림(APNs) 켜짐: 열쇠 %s, 앱 %s", a.cfg.KeyID, a.cfg.Topic)
	return a
}

func parseP8(path string) (*ecdsa.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("keyFile이 비어 있습니다")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, errors.New("PEM 형식이 아닙니다")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("ECDSA 열쇠가 아닙니다")
	}
	return ek, nil
}

func (a *APNs) ready() bool {
	return a != nil && a.key != nil
}

// token: 잠금을 잡은 채 부른다.
func (a *APNs) token() (string, error) {
	if a.jwt != "" && time.Since(a.jwtAt) < 50*time.Minute {
		return a.jwt, nil
	}
	enc := base64.RawURLEncoding
	h, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": a.cfg.KeyID})
	now := time.Now()
	c, _ := json.Marshal(map[string]any{"iss": a.cfg.TeamID, "iat": now.Unix()})
	in := enc.EncodeToString(h) + "." + enc.EncodeToString(c)
	sum := sha256.Sum256([]byte(in))
	r, s, err := ecdsa.Sign(rand.Reader, a.key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	a.jwt, a.jwtAt = in+"."+enc.EncodeToString(sig), now
	return a.jwt, nil
}

// apnsPayload: 앱이 받는 내용. category는 앱이 붙이는 동작 단추(ASK = 바로 답하기)와 맞춘다.
// alert는 일반 문구, 제목·본문은 기기 열쇠로 감싸 바깥에 v·kid·n·e로 싣는다. 알림 확장(mutable-content)이 풀어 바꾼다.
// category·interruption-level·thread-id·ticket·kind·tag는 평문으로 남긴다(버튼이 확실히 붙게, 풀기에 실패해도 티켓이 열리게).
func apnsPayload(m pushMsg, lang string, k *pushKey) []byte {
	gt, gb := pushGeneric(lang, m.Kind)
	aps := map[string]any{
		"alert":           map[string]string{"title": gt, "body": gb},
		"sound":           "default",
		"thread-id":       m.Tag,
		"mutable-content": 1,
	}
	if m.Kind == "ask" {
		aps["interruption-level"] = "time-sensitive"
	}
	sl := sealPush(k, m.Tag, apnsInner(m, lang))
	if c := apnsCategory(m, sl != nil); c != "" {
		aps["category"] = c
	}
	if m.AskID != "" {
		aps["thread-id"] = firstNonEmpty(m.Ticket, m.Tag) // ⑦ 다른 Mac 알림은 바깥 ticket이 비어 tag로
	}
	out := map[string]any{"aps": aps, "ticket": m.Ticket, "kind": m.Kind, "tag": m.Tag}
	if sl != nil {
		out["v"], out["kid"], out["n"], out["e"] = sl.V, sl.Kid, sl.N, sl.E
	}
	b, _ := json.Marshal(out)
	return b
}

// apnsInner: 감싸는 안쪽 글(직접 보내기·중계·웹 푸시 공통).
func apnsInner(m pushMsg, lang string) pushInner {
	in := pushInner{Title: trParts(lang, m.Title), Body: trParts(lang, m.Body), Ticket: firstNonEmpty(m.ViaKey, m.Ticket), Kind: m.Kind, Ans: m.Ans, AskID: m.AskID}
	if m.Card != "" {
		in.Card, in.CardTitle, in.CardText, in.CardQuiet = m.Card, m.CardTitle, trParts(lang, m.CardText), m.CardQuiet
	}
	return in
}

// apnsCategory: 바깥 category(앱이 붙이는 동작 단추, 직접 보내기·중계 공통). 중계에서는 Worker가 sealed 없으면 OPEN 말고는 비운다.
func apnsCategory(m pushMsg, sealed bool) string {
	c := ""
	if m.Kind == "ask" {
		c = "ASK"
	}
	if m.AskID != "" { // railpunch_ask(알림 판 F1): 열쇠가 있고 선택지 2~4개면 「1」~「N」, 아니면 동작 없음
		c = "QASK"
		if sealed && m.Opts >= 2 && m.Opts <= 4 {
			c = "QASK" + strconv.Itoa(m.Opts)
		}
	}
	if m.Open {
		c = "OPEN" // 앱 열기만(decide.go·phonegate.go). 앱이 고르지 않고 서버가 정한다
	}
	return c
}

// send는 기기 하나에 보낸다. gone이면 그 기기 토큰은 더 쓸 수 없다.
func (a *APNs) send(t apnsTarget, m pushMsg) (gone bool, err error) {
	return a.post(t.d.Env, t.d.Token, "alert", "", "10", m.Tag, apnsPayload(m, t.d.Lang, t.key))
}

// post: APNs에 한 번 보낸다. pushType alert | liveactivity, topicSuffix는 번들 ID 뒤에 붙는 것(".push-type.liveactivity").
func (a *APNs) post(env, devToken, pushType, topicSuffix, priority, collapse string, body []byte) (gone bool, err error) {
	a.mu.Lock()
	tok, err := a.token()
	host := a.hosts[env]
	topic := a.cfg.Topic + topicSuffix
	a.mu.Unlock()
	if err != nil {
		return false, err
	}
	if host == "" {
		host = a.hosts["production"]
	}
	req, _ := http.NewRequest("POST", host+"/3/device/"+devToken, bytes.NewReader(body))
	req.Header.Set("authorization", "bearer "+tok)
	req.Header.Set("apns-topic", topic)
	req.Header.Set("apns-push-type", pushType)
	req.Header.Set("apns-priority", priority)
	if pushType == "alert" {
		req.Header.Set("apns-expiration", "0")
	}
	if collapse != "" {
		if len(collapse) > 64 {
			collapse = collapse[:64]
		}
		req.Header.Set("apns-collapse-id", collapse)
	}
	res, err := a.client.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode == 200 {
		return false, nil
	}
	var why struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&why)
	if why.Reason == "ExpiredProviderToken" {
		a.mu.Lock()
		a.jwt = ""
		a.mu.Unlock()
	}
	gone = res.StatusCode == 410 || why.Reason == "BadDeviceToken" || why.Reason == "Unregistered" || why.Reason == "DeviceTokenNotForTopic"
	return gone, errors.New(res.Status + " " + why.Reason)
}

func validAPNsToken(t string) bool {
	if len(t) < 32 || len(t) > 200 {
		return false
	}
	_, err := hex.DecodeString(t)
	return err == nil
}

// sendAPNs: Push.Send가 거르기를 마친 뒤 부른다(잠금 없이).
// 직접 보내기(apns.json, 개발용)가 있으면 그것, 없으면 안내 서버 중계(apns_relay.go), 둘 다 없으면 꺼짐.
func (p *Push) sendAPNs(devs []apnsTarget, m pushMsg) {
	if len(devs) == 0 {
		return
	}
	if !p.apns.ready() {
		if call := p.relayCall(); call != nil {
			p.dropAPNs(p.relayAPNs(call, devs, m))
		}
		return
	}
	var dead []string
	for _, t := range devs {
		d := t.d
		gone, err := p.apns.send(t, m)
		tail := d.Token
		if len(tail) > 8 {
			tail = tail[len(tail)-8:]
		}
		if err != nil {
			log.Printf("앱 알림 실패 …%s(%s): %v", tail, d.Env, err)
		} else {
			log.Printf("앱 알림 보냄 …%s(%s)", tail, d.Env)
		}
		if gone {
			dead = append(dead, d.Token)
		}
	}
	p.dropAPNs(dead)
}

// dropAPNs: Apple이 사라졌다고 한 기기 토큰을 지운다.
func (p *Push) dropAPNs(dead []string) {
	if len(dead) > 0 {
		p.mu.Lock()
		keep := p.APNs[:0]
		for _, d := range p.APNs {
			if !containsStr(dead, d.Token) {
				keep = append(keep, d)
			}
		}
		p.APNs = keep
		p.save()
		p.mu.Unlock()
	}
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// pushAPNs: 앱이 기기 토큰을 올린다(POST) 또는 지운다(DELETE). 같은 토큰이면 언어·환경만 바로잡는다.
func (s *Server) pushAPNs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
		Env   string `json:"env"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		http.Error(w, "형식이 올바르지 않습니다", 400)
		return
	}
	req.Token = strings.ToLower(strings.TrimSpace(req.Token))
	if !validAPNsToken(req.Token) {
		http.Error(w, "기기 토큰이 올바르지 않습니다", 400)
		return
	}
	if req.Env != "sandbox" {
		req.Env = "production"
	}
	p := s.push
	p.mu.Lock()
	defer p.mu.Unlock()
	keep := p.APNs[:0]
	for _, d := range p.APNs {
		if d.Token != req.Token {
			keep = append(keep, d)
		}
	}
	p.APNs = keep
	if r.Method == http.MethodPost {
		lang := langOf(r)
		if lang == "ko" {
			lang = ""
		}
		p.APNs = append(p.APNs, apnsDevice{Token: req.Token, Env: req.Env, Member: ownerID, Lang: lang, Device: rtcDeviceOf(r), Added: time.Now()})
	}
	p.save()
	writeJSON(w, map[string]any{"ok": true, "ready": p.apns.ready() || p.relayCall() != nil}) // 직접 또는 중계(iOS 앱은 이 값을 읽지 않음)
}
