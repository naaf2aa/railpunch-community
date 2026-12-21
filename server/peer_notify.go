package main

// ⑦ 일꾼 세션 알림(1.2.0, 기획 12/10): 일꾼 세션의 질문·끝남을 주인이 받아 「다른 Mac 세션도 보기」를 켠 휴대폰에 대신 보낸다.
//   - 일꾼: 알림을 만들 때(push.go notify, ask.go notifyAsk) 승인된 주인 연결에 {"t":"notify",…}를 올린다. via-off면 올리지 않는다.
//   - 주인: 링크가 via-off면 버림 → 링크당 분당 30건 → 휴대폰 고르기(승인된 web·app·viaMacs 켬·그 일꾼에 직접 짝 없음) → Push.sendTo.
//   - 휴대폰은 데이터 채널 {"t":"direct","macs":[…]}로 직접 짝이 있는 Mac id를 알린다(메모리에만, 안 알리면 「직접 짝 없음」).
//   - 알림 안(기기 열쇠로 감쌈): ticket 「<mac>/<sid>」, title 「M2·R-03 · …」, 본문·질문·선택지·askId. 바깥 평문: 일반 문구·tag·kind만(ticket·Mac 이름 없음).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"
)

// noteFrame: 일꾼 → 주인 알림 프레임.
type noteFrame struct {
	T      string `json:"t"`
	S      string `json:"s"`
	Ticket string `json:"ticket"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Ans    string `json:"ans"`
	AskID  string `json:"askId"`
	Opts   int    `json:"opts"`
}

// notifyMaster: 이 Mac이 일꾼이고 주인 연결이 살아 있으면 질문·끝남 알림을 주인에게 올린다. 끊겨 있으면 버린다(쌓지 않음).
func (r *RTC) notifyMaster(sid string, m pushMsg) {
	if r == nil || r.s == nil || !r.s.multiMac() || (m.Kind != "ask" && m.Kind != "done") || r.noVia() {
		return
	}
	r.mu.Lock()
	var c *rtcConn
	for _, d := range r.devices {
		if d.Kind == "mac" && !d.Pending {
			c = r.conns[d.ID]
		}
	}
	r.mu.Unlock()
	if c == nil {
		return
	}
	c.sendJSON(noteFrame{T: "notify", S: sid, Ticket: m.Ticket, Kind: m.Kind, Title: m.Title, Body: m.Body, Ans: m.Ans, AskID: m.AskID, Opts: m.Opts})
}

// noteLimit: 링크당 분당 30건(일꾼이 알림을 쏟아내도 휴대폰·푸시 서비스로 번지지 않게).
type noteLimit struct {
	mu  sync.Mutex
	at  time.Time
	cnt int
}

const notesPerMin = 30

func (n *noteLimit) take(now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if now.Sub(n.at) >= time.Minute {
		n.at, n.cnt = now, 0
	}
	if n.cnt >= notesPerMin {
		return false
	}
	n.cnt++
	return true
}

// relayNotify: 주인 쪽. 일꾼이 올린 알림을 조건에 맞는 휴대폰에만 보낸다.
func (l *macLink) relayNotify(raw []byte) {
	m, only, ok := l.noteFor(raw, time.Now())
	if !ok {
		return
	}
	l.h.s.push.sendTo(m, only)
}

// noteFor: 보낼 알림과 받을 기기. 보내지 않으면 ok=false.
func (l *macLink) noteFor(raw []byte, now time.Time) (pushMsg, map[string]bool, bool) {
	s := l.h.s
	if !s.multiMac() || l.noVia.Load() {
		return pushMsg{}, nil, false
	}
	var f noteFrame
	if json.Unmarshal(raw, &f) != nil || (f.Kind != "ask" && f.Kind != "done") {
		return pushMsg{}, nil, false
	}
	key := l.id + "/" + f.S
	ticket := clip(strings.TrimSpace(f.Ticket), 64)
	if _, _, ok := viaSessKey(key); !ok || ticket == "" || strings.ContainsAny(ticket, "·/") || !strings.HasPrefix(f.Title, ticket+" · ") {
		log.Printf("일꾼 Mac %s: 알림 모양이 틀려 버림", l.id)
		return pushMsg{}, nil, false
	}
	only := s.rtc.noteTargets(l.id)
	if len(only) == 0 {
		return pushMsg{}, nil, false
	}
	if !l.notes.take(now) {
		log.Printf("일꾼 Mac %s: 알림이 분당 %d건을 넘어 버림", l.id, notesPerMin)
		return pushMsg{}, nil, false
	}
	short := "M2"
	if rec, ok := s.macs.rec(l.id); ok && rec.Short != "" {
		short = rec.Short
	}
	sum := sha256.Sum256([]byte(key))
	m := pushMsg{
		Title: short + "·" + clip(f.Title, 200), Body: clip(f.Body, 2000), Kind: f.Kind, Ans: clip(f.Ans, 8),
		Tag:    f.Kind + "-" + hex.EncodeToString(sum[:6]), // 바깥 평문에 Mac id·세션 id를 내지 않는다
		ViaKey: key, AskID: clip(f.AskID, 64), Opts: f.Opts,
	}
	return m, only, true
}

// noteTargets: 그 일꾼 세션 알림을 받을 휴대폰. 승인된 web·app이고 viaMacs를 켰고, 그 일꾼에 직접 짝이 없다고(또는 알리지 않음) 한 기기.
func (r *RTC) noteTargets(mac string) map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]bool{}
	for _, d := range r.devices {
		if d.Pending || (d.Kind != "web" && d.Kind != "app") || !d.ViaMacs {
			continue
		}
		direct := false
		for _, m := range r.direct[d.ID] {
			direct = direct || m == mac
		}
		if !direct {
			out[d.ID] = true
		}
	}
	return out
}

var directMacRe = regexp.MustCompile(`^[a-z2-7]{26}$`)

// setDirect: 휴대폰이 알린 직접 짝 Mac 목록. 승인된 web·app만, 16개까지, 꼴이 하나라도 틀리면 통째로 버린다. 받을 때마다 통째로 바꾼다.
func (r *RTC) setDirect(device string, raw []byte) {
	var in struct {
		Macs []string `json:"macs"`
	}
	if json.Unmarshal(raw, &in) != nil || len(in.Macs) > 16 {
		log.Printf("기기 %s: direct 목록이 틀려 버림", device)
		return
	}
	for _, m := range in.Macs {
		if !directMacRe.MatchString(m) {
			log.Printf("기기 %s: direct 목록이 틀려 버림", device)
			return
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.device(device)
	if d == nil || d.Pending || (d.Kind != "web" && d.Kind != "app") {
		return
	}
	if r.direct == nil {
		r.direct = map[string][]string{}
	}
	r.direct[device] = append([]string{}, in.Macs...)
}
