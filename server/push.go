package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// 휴대폰·브라우저 웹 푸시. 세션이 답을 기다리거나 일을 마치면 알린다.
// 아이폰은 https 주소 + 홈 화면에 추가한 웹 앱에서만 받을 수 있다(Cloudflare를 붙인 뒤).

type Push struct {
	mu        sync.Mutex
	path      string
	Public    string                 `json:"public"`
	Private   string                 `json:"private"`
	Subs      []webpush.Subscription `json:"subs"`
	Langs     map[string]string      `json:"langs,omitempty"`  // 구독(endpoint) → 화면 언어. 비면 한국어
	Prefs     map[string]*PushPrefs  `json:"prefs,omitempty"`  // ownerID → 알림 설정(팀 기능 때 형식 그대로)
	APNs      []apnsDevice           `json:"apns,omitempty"`   // iPhone·iPad 앱 기기(apns.go)
	FCM       []fcmDevice            `json:"fcm,omitempty"`    // Android 앱 기기(fcm.go). 늘 짝 맺은 기기에 묶임
	Acts      []actToken             `json:"acts,omitempty"`   // 앱 Live Activity 토큰(activity.go)
	Keys      map[string]*pushKey    `json:"keys,omitempty"`   // 짝 맺은 기기 → 푸시 열쇠(pushseal.go). 비밀값: 화면·로그에 내지 않는다
	SubDev    map[string]string      `json:"subDev,omitempty"` // 구독(endpoint) → 그 구독을 켠 기기(채널로 들어온 구독만)
	apns      *APNs
	relay     func() func(map[string]any) ([]byte, error) // 안내 서버 call(apns_relay.go). nil이거나 nil을 돌려주면 중계 없음
	relayOff  atomic.Bool                                 // 「중계 꺼짐(off)」 로그를 한 번만
	actLast   map[string]actSent                          // ownerID → 마지막으로 보낸 '답할 것' 요약(activity.go)
	actStarts []time.Time                                 // 최근 Live Activity 시작 푸시 시각(시간당 한도, activity.go actStartMax)
	last      map[string]time.Time                        // 같은 세션에 너무 자주 보내지 않게
	desk      map[string]time.Time                        // ownerID → 데스크톱 화면을 마지막으로 쓴 때(기억만)
}

// PushPrefs: 알림 설정. Off는 끈 종류, DeskOn은 데스크톱을 쓰는 중에도 휴대폰 알림을 받을지(기본: 받지 않음).
type PushPrefs struct {
	Off    map[string]bool `json:"off,omitempty"`
	DeskOn bool            `json:"deskOn,omitempty"`
}

// 알림 종류. device(새 기기 승인)는 보안 알림이라 끌 수 없다.
var pushKinds = []string{"ask", "done", "ticket", "health"}

const deskWindow = 2 * time.Minute

// quiet: 이 종류를 보내지 않을지.
func (p *Push) quiet(mid, kind string) bool {
	if kind == "test" || kind == "device" {
		return false
	}
	pr := p.Prefs[mid]
	if pr != nil && pr.Off[kind] {
		return true
	}
	if pr != nil && pr.DeskOn {
		return false
	}
	t, ok := p.desk[mid]
	return ok && time.Since(t) < deskWindow
}

func loadPush(stateDir string) *Push {
	p := &Push{path: filepath.Join(stateDir, "push.json"), last: map[string]time.Time{}, desk: map[string]time.Time{}, apns: loadAPNs(stateDir)}
	if b, err := os.ReadFile(p.path); err == nil {
		_ = json.Unmarshal(b, p)
	}
	if p.Public == "" {
		priv, pub, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			log.Printf("푸시 키를 만들지 못했습니다: %v", err)
			return p
		}
		p.Public, p.Private = pub, priv
		p.save()
	}
	return p
}

func (p *Push) save() {
	b, _ := json.MarshalIndent(p, "", "  ")
	_ = os.WriteFile(p.path, b, 0o600)
}

type pushMsg struct {
	SID    string `json:"-"` // Android의 알림 응답은 표시용 티켓과 별개로 실제 세션·요청 번호에 묶는다.
	ReqID  string `json:"-"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Tag    string `json:"tag"`    // 같은 세션 알림은 하나로 덮어쓴다
	Ticket string `json:"ticket"` // 누르면 열 티켓
	Kind   string `json:"kind"`   // ask | done | ticket | device | test (ask·done·ticket은 설정에서 끌 수 있다)
	Ans    string `json:"-"`      // 답 모양 perm | text(감싼 내용에만 넣는다, pushseal.go)
	AskID  string `json:"-"`      // railpunch_ask 질문 id(감싼 내용에만, 알림 판 F1)
	Opts   int    `json:"-"`      // railpunch_ask 선택지 수(category QASK2~4)
	Open   bool   `json:"-"`      // 동작 단추 없이 앱 열기만(APNs category OPEN, 웹은 actions 없음): 중대 결정·휴대폰 입력 관문 프로젝트(decide.go, 서버가 정한다)
	ViaKey string `json:"-"`      // ⑦ 다른 Mac 세션 알림: 감싼 내용의 ticket 「<mac>/<sid>」(바깥 ticket은 비움, peer_notify.go)
	// 이지 작업 세션 알림(1.4.1 「일 하나에 하나」, DESIGN 6ccc407): 감싼 내용에만 싣는다. 이지 모드 기기의 알림 확장이
	// 제목·본문을 이것으로 바꾸고 같은 card 알림을 바꿔 끼운다. 일반 세션 알림에는 비운다(easy_push.go).
	Card      string `json:"-"`
	CardTitle string `json:"-"`
	CardText  string `json:"-"`
	CardQuiet bool   `json:"-"` // 같은 일의 다른 작업 세션이 아직 일함: 소리 없이 바꿔 끼우기만
}

// Send는 등록된 모든 기기에 보낸다. 사라진 구독(410·404)은 지운다.
func (p *Push) Send(m pushMsg) {
	if m.Open { // 잠금 화면에서 답하는 길(허용·선택지)을 싣지 않는다
		m.Ans, m.AskID, m.Opts = "", "", 0
	}
	p.sendTo(m, nil)
}

// sendTo: only가 nil이 아니면 그 기기(짝 맺은 기기 id)에 이어진 구독·앱에만 보낸다(⑦ 다른 Mac 세션 알림).
func (p *Push) sendTo(m pushMsg, only map[string]bool) {
	if p == nil { // push 없이 만든 시험 서버: 남은 첫 지시문 감시(initprompt.go)가 2분 뒤 알림을 보내도 패닉하지 않게
		return
	}
	p.mu.Lock()
	if t, ok := p.last[m.Tag+m.Title]; ok && time.Since(t) < 3*time.Second {
		p.mu.Unlock()
		return
	}
	p.last[m.Tag+m.Title] = time.Now()
	type target struct {
		sub  webpush.Subscription
		lang string
		key  *pushKey
	}
	var subs []target
	for _, s := range p.Subs {
		if only != nil && !only[p.SubDev[s.Endpoint]] {
			continue
		}
		if !p.quiet(ownerID, m.Kind) {
			var k *pushKey
			if dev := p.SubDev[s.Endpoint]; dev != "" && p.Keys[dev] != nil {
				kc := *p.Keys[dev]
				k = &kc
			}
			subs = append(subs, target{s, p.Langs[s.Endpoint], k})
		}
	}
	var apps []apnsTarget
	for _, d := range p.APNs {
		if only != nil && !only[d.Device] {
			continue
		}
		if !p.quiet(ownerID, m.Kind) {
			var k *pushKey
			if d.Device != "" && p.Keys[d.Device] != nil {
				kc := *p.Keys[d.Device]
				k = &kc
			}
			apps = append(apps, apnsTarget{d, k})
		}
	}
	var droids []fcmTarget
	for _, d := range p.FCM {
		if only != nil && !only[d.Device] {
			continue
		}
		if !p.quiet(ownerID, m.Kind) {
			var k *pushKey
			if d.Device != "" && p.Keys[d.Device] != nil {
				kc := *p.Keys[d.Device]
				k = &kc
			}
			droids = append(droids, fcmTarget{d, k})
		}
	}
	pub, priv := p.Public, p.Private
	p.mu.Unlock()
	// 알림 원인 구분용. 제목·본문·기기·요청 번호는 남기지 않는다.
	if len(subs)+len(apps)+len(droids) > 0 {
		kind := "other"
		switch m.Kind {
		case "ask", "ticket", "done", "device", "health", "test":
			kind = m.Kind
		}
		if m.Kind == "ask" {
			switch {
			case m.Open:
				kind = "open"
			case m.AskID != "":
				kind = "question"
			case m.Ans == "perm":
				kind = "permission"
			case m.Ans == "text":
				kind = "text"
			default:
				kind = "manual"
			}
		}
		log.Printf("알림 전달 종류=%s web=%d apns=%d fcm=%d", kind, len(subs), len(apps), len(droids))
	}
	go p.sendAPNs(apps, m)
	go p.sendFCM(droids, m)
	if len(subs) == 0 {
		return
	}
	var dead []string
	for _, t := range subs {
		s := t.sub
		body := webPushBody(m, t.lang, t.key)
		res, err := webpush.SendNotification(body, &s, &webpush.Options{
			Subscriber: "https://railpun.ch", VAPIDPublicKey: pub, VAPIDPrivateKey: priv, TTL: 3600, Urgency: webpush.UrgencyHigh,
		})
		if err != nil {
			log.Printf("푸시 실패: %v", err)
			continue
		}
		if res.StatusCode == 404 || res.StatusCode == 410 {
			dead = append(dead, s.Endpoint)
		}
		if res.StatusCode >= 300 {
			msg, _ := io.ReadAll(io.LimitReader(res.Body, 300))
			log.Printf("푸시 거절 %d %s: %s", res.StatusCode, host(s.Endpoint), strings.TrimSpace(string(msg)))
		} else {
			log.Printf("푸시 보냄 %d %s", res.StatusCode, host(s.Endpoint))
		}
		res.Body.Close()
	}
	if len(dead) > 0 {
		p.mu.Lock()
		keep := p.Subs[:0]
		for _, s := range p.Subs {
			gone := false
			for _, d := range dead {
				gone = gone || s.Endpoint == d
			}
			if !gone {
				keep = append(keep, s)
			}
		}
		p.Subs = keep
		p.save()
		p.mu.Unlock()
	}
}

func (s *Server) pushKey(w http.ResponseWriter, r *http.Request) {
	s.push.mu.Lock()
	defer s.push.mu.Unlock()
	writeJSON(w, map[string]any{"key": s.push.Public, "devices": len(s.push.Subs), "apps": len(s.push.APNs), "appsReady": s.push.apns.ready() || s.push.relayCall() != nil})
}

// webPushBody: 웹 푸시 본문. 바깥은 일반 문구와 tag·ticket·kind, 내용은 기기 열쇠로 감싼 v·kid·n·e(열쇠가 없으면 빠짐).
// 옛 서비스워커는 title·body(일반 문구)를 그대로 보여 주고, 새 워커는 e를 풀어 덮어쓴다.
func webPushBody(m pushMsg, lang string, k *pushKey) []byte {
	gt, gb := pushGeneric(lang, m.Kind)
	out := map[string]any{"title": gt, "body": gb, "tag": m.Tag, "ticket": m.Ticket, "kind": m.Kind}
	if sl := sealPush(k, m.Tag, apnsInner(m, lang)); sl != nil {
		out["v"], out["kid"], out["n"], out["e"] = sl.V, sl.Kid, sl.N, sl.E
	}
	b, _ := json.Marshal(out)
	return b
}

// setSubDev: 잠금을 잡은 채 부른다. 짝 맺은 기기의 채널로 들어온 구독이면 그 기기에 잇는다(그 기기 열쇠로 감싸게).
func (p *Push) setSubDev(endpoint, device string) {
	if p.SubDev == nil {
		p.SubDev = map[string]string{}
	}
	if device == "" {
		delete(p.SubDev, endpoint)
	} else {
		p.SubDev[endpoint] = device
	}
}

// subDevLog: 웹 구독이 어느 기기에 이어졌는지(봉인 여부를 로그로 미리 보게, 12/5 S21). 열쇠 값·endpoint 전체는 찍지 않는다.
func subDevLog(h, dev string, hasKey bool) string {
	switch {
	case dev == "":
		return fmt.Sprintf("웹 구독 %s: 기기 채널 밖에서 옴(봉인하지 않음)", h)
	case !hasKey:
		return fmt.Sprintf("웹 구독 %s: 기기 %s에 이음(아직 푸시 열쇠 없음, 봉인하지 않음)", h, dev)
	}
	return fmt.Sprintf("웹 구독 %s: 기기 %s에 이음(봉인함)", h, dev)
}

func rtcDeviceOf(r *http.Request) string {
	d, _ := r.Context().Value(rtcAuthKey{}).(string)
	return d
}

func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	var sub webpush.Subscription
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&sub); err != nil || sub.Endpoint == "" {
		http.Error(w, "구독 형식이 올바르지 않습니다", 400)
		return
	}
	dev := rtcDeviceOf(r)
	s.push.mu.Lock()
	s.push.setSubDev(sub.Endpoint, dev)
	log.Print(subDevLog(host(sub.Endpoint), dev, s.push.Keys[dev] != nil)) // p.mu 안(keyFor가 Keys에 쓰는 것과 겹치지 않게)
	for _, x := range s.push.Subs {
		if x.Endpoint == sub.Endpoint {
			s.push.setLang(sub.Endpoint, langOf(r))
			s.push.save()
			s.push.mu.Unlock()
			writeJSON(w, map[string]bool{"ok": true})
			return
		}
	}
	s.push.Subs = append(s.push.Subs, sub)
	s.push.setLang(sub.Endpoint, langOf(r))
	s.push.save()
	s.push.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req)
	s.push.mu.Lock()
	keep := s.push.Subs[:0]
	for _, x := range s.push.Subs {
		if x.Endpoint != req.Endpoint {
			keep = append(keep, x)
		}
	}
	s.push.Subs = keep
	delete(s.push.SubDev, req.Endpoint)
	s.push.save()
	s.push.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

// 시험용: 등록된 기기에 알림 하나를 보낸다.
func (s *Server) pushTest(w http.ResponseWriter, r *http.Request) {
	go s.push.Send(pushMsg{Title: "Railpunch 알림 시험", Body: "이 기기로 알림이 옵니다.", Tag: "test", Kind: "test"})
	writeJSON(w, map[string]bool{"ok": true})
}

// notify는 세션 상태가 바뀌었을 때 알림을 보낸다.
// 답하지 않은 railpunch_ask가 열려 있으면 「답을 마쳤습니다」는 보내지 않는다(12/13 실기 G1): 같은 세션의 thread-id로
// 묶여 잠금 화면에서 질문 알림의 답 단추를 가렸다. 열린 질문 = 확인 필요가 우선(메뉴바·위젯과 같은 규칙).
// 여기서 거르면 웹 푸시·직접 APNs·Worker 중계·주인 Mac 전달이 모두 같다. 답·닫기 뒤의 다음 턴 끝남은 평소대로 나간다.
func (s *Server) notify(sess *Session, title, body string) {
	s.notifyCurrent(sess, title, body, nil)
}

// 지연 타이머가 잠금을 놓은 뒤 답하거나 철회한 카드로는 푸시를 만들지 않는다.
// 같은 문구로 다시 요청해도 이전 카드와 별개의 요청이다.
func (s *Server) notifyWait(sess *Session, card *Wait) {
	if card != nil {
		s.notifyCurrent(sess, "확인 필요", card.Text, card)
	}
}

func (s *Server) notifyCurrent(sess *Session, title, body string, card *Wait) {
	snap := sess.snapshot()
	if card != nil && (snap.Wait != card || snap.State != "waiting" || snap.Exited || snap.Ended) {
		return
	}
	if title == "답을 마쳤습니다" && snap.Ask != nil { // snapshot은 끝난 세션의 질문을 싣지 않는다(liveAskLocked)
		log.Printf("끝남 알림 건너뜀 %s: 답하지 않은 질문 %s", snap.ID, snap.Ask.ID)
		return
	}
	m := notifyMsg(&snap, title, body)
	s.easyPushCard(&snap, &m)                   // 이지 작업 세션이면 카드 칸(easy_push.go)
	m.Open = s.projects.PhoneGate(snap.Project) // 휴대폰 입력 관문 프로젝트: 「허용」 단추 없이 앱 열기(phonegate.go)
	go s.push.Send(m)
	s.rtc.notifyMaster(snap.ID, m) // ⑦ 이 Mac이 일꾼이면 주인에게도(주인이 휴대폰에 대신 보냄)
}

// notifyMsg: 세션 알림 내용(제목 "번호 · 문구", 본문).
func notifyMsg(snap *Session, title, body string) pushMsg {
	var meta struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(snap.Meta, &meta)
	id := firstNonEmpty(snap.TaskLife.Ticket, meta.ID)
	if id == "" {
		id = snap.ID
	}
	what := meta.Text
	if title == "답을 마쳤습니다" { // 쉬는 중이 됨(세션 '끝남'과 다르다, 12/5 S13): 이름 → 요청 글 → 첫 요청 순
		what = firstNonEmpty(snap.Name, meta.Text, snap.Prompt)
	}
	what = clipRunes(strings.TrimSpace(what), 40)
	if body == "" {
		body = what
	}
	if title == "답을 마쳤습니다" {
		body = strings.TrimPrefix(body+" · 다음 지시를 기다립니다", " · ")
	}
	ans := ""
	if notifyKind[title] == "ask" {
		ans = pushAns(snap.Wait)
	}
	var sid, req string
	if w := snap.Wait; ans != "" && body == w.Text && w.ReqID != "" && (w.Kind == "permission" ||
		(w.Kind == "question" && w.Hooked && len(w.Questions) == 1 && !w.Questions[0].Multi)) {
		sid, req = snap.ID, w.ReqID
	}
	return pushMsg{SID: sid, ReqID: req, Title: id + " · " + title, Body: body, Tag: snap.ID, Ticket: id, Kind: notifyKind[title], Ans: ans}
}

func host(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "?"
	}
	p := u.Path
	if len(p) > 8 {
		p = p[:8] + "…"
	}
	return u.Host + p
}

// setLang: 잠금을 잡은 채 부른다.
func (p *Push) setLang(endpoint, lang string) {
	if p.Langs == nil {
		p.Langs = map[string]string{}
	}
	if lang == "ko" {
		delete(p.Langs, endpoint)
	} else {
		p.Langs[endpoint] = lang
	}
}

// notifyKind: 세션 알림 제목 → 종류.
var notifyKind = map[string]string{
	"확인 필요": "ask", "답을 마쳤습니다": "done", "새 티켓 발권": "ticket", "화면 밖에서 새 세션": "ticket",
	"계획 비교 준비됨": "done",
}

// pushPresence: 데스크톱 웹 화면이 보이고 사람이 쓰는 중일 때 30초마다 온다. 그동안 휴대폰 알림을 쉰다.
func (s *Server) pushPresence(w http.ResponseWriter, r *http.Request) {
	mid := ownerID
	s.push.mu.Lock()
	s.push.desk[mid] = time.Now()
	s.push.mu.Unlock()
	w.WriteHeader(204)
}

// pushPrefs: 내 알림 설정 보기(GET)·바꾸기(PUT).
func (s *Server) pushPrefs(w http.ResponseWriter, r *http.Request) {
	mid := ownerID
	if r.Method == http.MethodPut {
		var in PushPrefs
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil {
			http.Error(w, "요청 형식이 올바르지 않습니다", 400)
			return
		}
		off := map[string]bool{}
		for _, k := range pushKinds {
			if in.Off[k] {
				off[k] = true
			}
		}
		s.push.mu.Lock()
		if s.push.Prefs == nil {
			s.push.Prefs = map[string]*PushPrefs{}
		}
		s.push.Prefs[mid] = &PushPrefs{Off: off, DeskOn: in.DeskOn}
		s.push.save()
		s.push.mu.Unlock()
	}
	s.push.mu.Lock()
	pr := PushPrefs{Off: map[string]bool{}}
	if x := s.push.Prefs[mid]; x != nil {
		pr.DeskOn = x.DeskOn
		for k, v := range x.Off {
			pr.Off[k] = v
		}
	}
	s.push.mu.Unlock()
	writeJSON(w, map[string]any{"off": pr.Off, "deskOn": pr.DeskOn, "kinds": pushKinds})
}

func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
