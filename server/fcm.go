package main

// Android 앱 알림(FCM, Mac 1.4.1). 설계: 설계 문서 9절과 감사 반영 칸.
//
//   - 등록: POST|DELETE /api/push/fcm {token, lang}. **짝 맺은 앱 기기(kind app)가 v1(rp-pq1) 채널로 직접 보낸 요청만** 받는다
//     (Mac 로컬 창·훅·Cloudflare 로그인·⑦ 경유는 403). 토큰은 그 기기에 묶이고, 기기마다 토큰 하나(새 토큰이 오면 바꾼다).
//     같은 토큰이 다른 기기에 묶여 있으면 그 줄은 지운다(기기를 다시 짝 맺은 경우).
//   - 보내기: 직접 보내기는 없다(서비스 계정은 Worker 비밀값 FCM_SA에만). 안내 서버 중계(edge.go call)로
//     {t:"push", plat:"fcm"}을 보낸다. env는 없다. 내용은 기기 푸시 열쇠로 감싼 sealed(pushseal.go)이고,
//     cat은 sealed가 있을 때만 싣는다(OPEN은 단추가 없어 늘). Worker가 data 메시지(kind·tag·ticket·cat·v·kid·n·e)를 만든다.
//   - 답: gone이면 토큰을 지운다. off는 한 번만 로그(APNs와 따로). 나머지는 로그 한 줄이고 다시 보내지 않는다.
//   - 로그: 토큰은 어떤 조각도 찍지 않고 sha256 앞 8자만(fcmTail). 푸시 열쇠·sealed도 찍지 않는다.
//   - 짝 끊기(dropDevice)·기기 지우기에서 함께 지운다. 중계가 없으면 조용히 꺼진다(APNs 길은 그대로).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

type fcmDevice struct {
	Token  string    `json:"token"`
	Lang   string    `json:"lang,omitempty"` // 비면 한국어
	Device string    `json:"device"`         // 이 토큰을 올린 짝 맺은 기기(늘 있음). 그 기기 열쇠로 감싼다
	Added  time.Time `json:"added"`
}

type fcmTarget struct {
	d   fcmDevice
	key *pushKey
}

var fcmTokenRe = regexp.MustCompile(`^[A-Za-z0-9_:-]{100,300}$`)

func validFCMToken(t string) bool { return fcmTokenRe.MatchString(t) }

// fcmTail: 로그용 표시. 토큰 원문·끝자리는 쓰지 않는다.
func fcmTail(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return "fcm#" + hex.EncodeToString(h[:4])
}

var fcmRelayOff atomic.Bool // 「FCM 중계 꺼짐(off)」 로그를 한 번만

// Android에서만 쓰는 응답 정보는 봉인 안으로만 보낸다. 다른 Mac·중대 결정은 열기만 가능하다.
func fcmInner(m pushMsg, lang string) pushInner {
	in := apnsInner(m, lang)
	if m.Open || m.ViaKey != "" || m.Kind != "ask" || m.SID == "" {
		in.Ans, in.AskID = "", ""
		return in
	}
	if m.AskID != "" {
		in.SID, in.Opts, in.Ans = m.SID, m.Opts, ""
	} else if m.Ans != "" && m.ReqID != "" {
		in.SID, in.ReqID = m.SID, m.ReqID
	}
	return in
}

// fcmFrame: 기기 하나에 보낼 중계 프레임.
func fcmFrame(t fcmTarget, m pushMsg) map[string]any {
	lang := t.d.Lang
	if lang == "" {
		lang = "ko"
	}
	if !relayLangs[lang] {
		lang = "en"
	}
	kind := m.Kind
	if !relayKinds[kind] {
		kind = "other"
	}
	tag := relayTag(m.Tag)
	sl := sealPush(t.key, tag, fcmInner(m, t.d.Lang)) // AAD는 바깥 tag(APNs 중계와 같음)
	cat := apnsCategory(m, sl != nil)
	if sl == nil && cat != "OPEN" {
		cat = "" // 감사 ① 반영: 감싼 값이 없으면 답하기 단추를 싣지 않는다
	}
	f := map[string]any{"t": "push", "plat": "fcm", "token": t.d.Token, "kind": kind, "lang": lang,
		"cat": cat, "tag": tag, "ticket": relayTicket(m.Ticket)}
	if sl != nil {
		f["sealed"] = map[string]any{"v": sl.V, "kid": sl.Kid, "n": sl.N, "e": sl.E}
	}
	return f
}

// sendFCM: Push.sendTo가 거르기를 마친 뒤 부른다(잠금 없이). 중계가 없으면 꺼짐.
func (p *Push) sendFCM(devs []fcmTarget, m pushMsg) {
	if len(devs) == 0 {
		return
	}
	call := p.relayCall()
	if call == nil {
		return
	}
	p.dropFCM(p.relayFCM(call, devs, m))
}

// relayFCM: 기기마다 안내 서버에 보내고, 사라진 토큰을 돌려준다.
func (p *Push) relayFCM(call func(map[string]any) ([]byte, error), devs []fcmTarget, m pushMsg) (dead []string) {
	for _, t := range devs {
		tail := fcmTail(t.d.Token)
		data, err := call(fcmFrame(t, m))
		if err != nil {
			log.Printf("Android 알림 중계 실패 %s: %v", tail, err)
			continue
		}
		var r struct {
			OK     bool   `json:"ok"`
			Code   string `json:"code"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal(data, &r) != nil {
			log.Printf("Android 알림 중계 답을 읽지 못함 %s", tail)
			continue
		}
		switch {
		case r.OK:
			fcmRelayOff.Store(false)
			log.Printf("Android 알림 중계 보냄 %s", tail)
		case r.Code == "gone":
			log.Printf("Android 알림 중계: 사라진 기기 %s %s", tail, clip(r.Reason, 40))
			dead = append(dead, t.d.Token)
		case r.Code == "off":
			if !fcmRelayOff.Swap(true) {
				log.Printf("Android 알림 꺼짐: 안내 서버에 FCM 열쇠가 없습니다(중계 없음)")
			}
			return dead
		default:
			log.Printf("Android 알림 중계 실패 %s: %s %s", tail, clip(r.Code, 20), clip(r.Reason, 40))
		}
	}
	return dead
}

// dropFCM: FCM이 사라졌다고 한 토큰을 지운다.
func (p *Push) dropFCM(dead []string) {
	if len(dead) == 0 {
		return
	}
	p.mu.Lock()
	keep := p.FCM[:0]
	for _, d := range p.FCM {
		if !containsStr(dead, d.Token) {
			keep = append(keep, d)
		}
	}
	p.FCM = keep
	p.save()
	p.mu.Unlock()
}

// fcmDevice: 요청이 FCM 토큰을 묶어도 되는 기기에서 왔는지. 되면 기기 id.
// 짝 맺은 앱 기기가 v1 채널로 직접(⑦ 경유 아님) 보낸 요청만. 승인 전·Mac 기기·지운 기기는 안 됨.
func (s *Server) fcmDeviceOf(r *http.Request) (string, bool) {
	dev := rtcDeviceOf(r)
	if dev == "" || actorOf(r) != "device:"+dev {
		return "", false
	}
	if pq, _ := r.Context().Value(rtcPQKey{}).(bool); !pq {
		return "", false
	}
	if v, ok := r.Context().Value(viaCtxKey{}).(*viaTag); ok && v != nil {
		return "", false
	}
	if s.rtc == nil {
		return "", false
	}
	s.rtc.mu.Lock()
	d := s.rtc.device(dev)
	ok := d != nil && !d.Pending && d.Kind == "app"
	s.rtc.mu.Unlock()
	return dev, ok
}

// pushFCM: Android 앱이 FCM 토큰을 올린다(POST) 또는 지운다(DELETE).
// POST는 그 기기의 옛 토큰을 바꾸고, DELETE는 그 기기에 묶인 토큰만 지운다(token이 비면 그 기기 것 모두).
func (s *Server) pushFCM(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.fcmDeviceOf(r)
	if !ok {
		http.Error(w, "짝 맺은 앱 기기에서만 쓸 수 있습니다", 403)
		return
	}
	var req struct {
		Token string `json:"token"`
		Lang  string `json:"lang"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		http.Error(w, "형식이 올바르지 않습니다", 400)
		return
	}
	req.Token = strings.TrimSpace(req.Token)
	post := r.Method == http.MethodPost
	if (post || req.Token != "") && !validFCMToken(req.Token) {
		http.Error(w, "기기 토큰이 올바르지 않습니다", 400)
		return
	}
	p := s.push
	p.mu.Lock()
	keep := p.FCM[:0]
	for _, d := range p.FCM {
		mine := d.Device == dev
		switch {
		case post && (mine || d.Token == req.Token): // 기기마다 하나, 같은 토큰은 한 기기에만
		case !post && mine && (req.Token == "" || d.Token == req.Token):
		default:
			keep = append(keep, d)
		}
	}
	p.FCM = keep
	if post {
		lang := strings.TrimSpace(req.Lang)
		if !relayLangs[lang] {
			lang = langOf(r)
		}
		if lang == "ko" {
			lang = ""
		}
		p.FCM = append(p.FCM, fcmDevice{Token: req.Token, Lang: lang, Device: dev, Added: time.Now()})
		p.keyFor(dev) // 열쇠가 없으면 만든다(다음 채널 연결 때 앱에 간다, pushseal.go)
	}
	p.save()
	p.mu.Unlock()
	if post {
		log.Printf("Android 알림 토큰 등록 %s: 기기 %s", fcmTail(req.Token), dev)
	} else {
		log.Printf("Android 알림 토큰 해지: 기기 %s", dev)
	}
	writeJSON(w, map[string]any{"ok": true, "ready": p.relayCall() != nil})
}
