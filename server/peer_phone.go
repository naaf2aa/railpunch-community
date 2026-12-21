package main

// 휴대폰 두 Mac 한 목록(1.2.0 ⑦, 설계 문서 8절) — 주인 쪽.
//   - 휴대폰마다 켜는 단추 viaMacs(기기 표 칸). 옛 짝·새 짝 모두 꺼진 채 시작, 이 Mac 화면에서만 켠다(PRODUCT 결정 23).
//   - 휴대폰은 /api/system의 viaMacs로 켜짐을 안다(사람 화면 휴대폰에게만).
// 경로 허용 목록·정규화·「<mac>/<sid>」 검사는 via_allow.go, 데이터 채널 다리는 이 파일.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// viaMacsOn: 이 기기(휴대폰)가 다른 Mac 세션도 볼 수 있나. 승인된 web·app 기기이고 단추가 켜졌을 때만.
func (r *RTC) viaMacsOn(device string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.device(device)
	return d != nil && !d.Pending && (d.Kind == "web" || d.Kind == "app") && d.ViaMacs
}

// POST /api/rtc/devices/{id}/via {on}: 이 Mac 화면만. 끄면 그 휴대폰의 일꾼 다리를 바로 닫는다.
func (r *RTC) setViaMacs(w http.ResponseWriter, req *http.Request) {
	if actorOf(req) != "mac" {
		writeCode(w, 403, "mac-only", tr(langOf(req), "이 Mac 화면에서만 바꿀 수 있습니다"), nil)
		return
	}
	var in struct{ On bool }
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<10)).Decode(&in) != nil {
		writeCode(w, 400, "bad-request", tr(langOf(req), "요청 형식이 올바르지 않습니다"), nil)
		return
	}
	id := req.PathValue("id")
	r.mu.Lock()
	d := r.device(id)
	ok := d != nil && (d.Kind == "web" || d.Kind == "app")
	if ok {
		d.ViaMacs = in.On
		r.save()
	}
	c := r.conns[id]
	r.mu.Unlock()
	if !ok {
		writeCode(w, 404, "not-phone", tr(langOf(req), "휴대폰 기기가 아닙니다"), nil)
		return
	}
	if !in.On && c != nil {
		c.closePeerSubs()
	}
	r.s.audit.log("mac", map[bool]string{true: "via-macs-on", false: "via-macs-off"}[in.On], id, "")
	log.Printf("휴대폰 다른 Mac 보기 %s: %v", id, in.On)
	writeJSON(w, map[string]bool{"ok": true, "on": in.On})
}

// closePeerSubs: 이 연결의 일꾼 세션 구독(「<mac>/<sid>」)을 모두 닫고, 휴대폰에 키마다 exit를 알린다(멈춘 터미널이 남지 않게).
func (c *rtcConn) closePeerSubs() {
	c.mu.Lock()
	var keys []string
	for k, cancel := range c.subs {
		if strings.Contains(k, "/") {
			cancel()
			delete(c.subs, k)
			keys = append(keys, k)
		}
	}
	c.mu.Unlock()
	for _, k := range keys {
		c.sendJSON(map[string]any{"t": "exit", "s": k})
	}
}

// ── 주인 → 일꾼 프레임의 via 칸(8-2) ──
// 휴대폰 → 주인 프레임에는 쓰지 않는다. 주인은 휴대폰이 실은 via를 보지 않고(kind mac 연결만 본다), 일꾼은 kind mac(주인)이 실은 것만 본다.

type viaTag struct {
	K    string `json:"k"`              // 늘 "phone"
	Dev  string `json:"dev"`            // 주인 쪽 휴대폰 기기 id
	Name string `json:"name,omitempty"` // 기기 이름(일꾼 메뉴바 「휴대폰 ‘…’을 거쳐」)
}

type viaCtxKey struct{}

// actorWithVia: 감사·createdBy에 쓰는 요청자. 주인을 거친 휴대폰이면 「device:<주인>/phone:<dev>」.
// 권한 판정(actorOf·screenActor)은 바꾸지 않는다 — 일꾼에게 요청자는 여전히 주인 기기다.
func actorWithVia(r *http.Request) string {
	a := actorOf(r)
	if v, ok := r.Context().Value(viaCtxKey{}).(*viaTag); ok && v != nil {
		return a + "/phone:" + v.Dev
	}
	return a
}

func (r *RTC) phoneTag(device string) *viaTag {
	r.mu.Lock()
	defer r.mu.Unlock()
	return &viaTag{K: "phone", Dev: device, Name: clip(deviceLabel(r.device(device)), 60)}
}

// ── 주인 1차: /api/macs* 휴대폰 입구(8-1) ──

// phoneGate: 이 Mac 화면이면 (nil, "", true) — 지금 그대로. 휴대폰이면 viaMacs 단추 → 허용 목록(allowPhoneMacs).
// fwd는 정리된 경로(「/api/macs/<mac>…」). 그 밖(훅·모름·승인 전 기기)은 403.
func (h *macHub) phoneGate(w http.ResponseWriter, r *http.Request) (*viaTag, string, bool) {
	a := actorOf(r)
	if a == "mac" {
		return nil, "", true
	}
	dev, ok := strings.CutPrefix(a, "device:")
	if !ok || h.s.rtc == nil {
		http.Error(w, "이 Mac 화면에서만 쓸 수 있습니다", 403)
		return nil, "", false
	}
	if !h.s.rtc.viaMacsOn(dev) {
		rtcErr(w, r, 403, "phone-macs-off", "이 휴대폰은 다른 Mac 세션을 볼 수 없습니다. 짝을 맺은 Mac의 설정 → Mac → 「휴대폰에서 다른 Mac 세션도 보기」에서 이 휴대폰을 켜 주세요.")
		return nil, "", false
	}
	raw := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		raw += "?" + r.URL.RawQuery
	}
	fwd, ok := allowPhoneMacs(r.Method, raw)
	if !ok {
		rtcErr(w, r, 403, "not-allowed", "휴대폰에서는 할 수 없는 일입니다. 그 세션이 있는 Mac 화면에서 해 주세요.")
		return nil, "", false
	}
	return h.s.rtc.phoneTag(dev), fwd, true
}

// phoneCreateBody: 휴대폰이 일꾼에 새 세션(POST /api/sessions). 아는 칸만 남기고(경로를 주는 칸은 없앰),
// 프로젝트는 일꾼 프로젝트 목록(choices와 같은 /api/projects)에 있어야 한다.
var phoneCreateKeys = []string{"id", "project", "agent", "prompt", "permission", "meta", "tier", "tierBy", "model", "effort", "gitSkip"}

func (h *macHub) phoneCreateBody(ctx context.Context, l *macLink, body []byte, lang string, via *viaTag) ([]byte, int) {
	var in map[string]json.RawMessage
	if json.Unmarshal(body, &in) != nil {
		return nil, 400
	}
	out := map[string]json.RawMessage{}
	for _, k := range phoneCreateKeys {
		if v, ok := in[k]; ok {
			out[k] = v
		}
	}
	var project string
	if v, ok := out["project"]; !ok || json.Unmarshal(v, &project) != nil || project == "" {
		return nil, 403
	}
	res, err := l.callVia(ctx, "GET", "/api/projects", nil, lang, via)
	if err != nil || res.Status != 200 {
		return nil, 503
	}
	var ps []struct{ ID string }
	if json.Unmarshal(res.Body, &ps) != nil || !slices.ContainsFunc(ps, func(p struct{ ID string }) bool { return p.ID == project }) {
		return nil, 403
	}
	b, _ := json.Marshal(out)
	return b, 200
}

// ── 주인: 휴대폰 데이터 채널 「<mac>/<sid>」 다리(8-2·8-3) ──

// phoneLink: 이 휴대폰이 그 일꾼 세션을 볼 수 있으면 링크·세션 id·via. 아니면 nil(부르는 쪽이 exit).
func (c *rtcConn) phoneLink(key string) (*macLink, string, *viaTag) {
	h := c.r.s.macs
	if h == nil || !c.r.s.multiMac() || !c.r.viaMacsOn(c.device) {
		return nil, "", nil
	}
	mac, sid, ok := viaSessKey(key)
	if !ok {
		return nil, "", nil
	}
	if rec, ok := h.rec(mac); !ok || !rec.Confirmed || rec.Revoked {
		return nil, "", nil
	}
	l := h.link(mac)
	if l == nil || l.noVia.Load() {
		return nil, "", nil
	}
	return l, sid, c.r.phoneTag(c.device)
}

// phoneFrame: 휴대폰 → 주인 sub·unsub·in·resize·take 중 s에 「/」가 있는 것. 입력·크기는 그 세션을 보고 있을 때만 넘긴다.
func (c *rtcConn) phoneFrame(msg rtcMsg) {
	if msg.T == "unsub" {
		c.mu.Lock()
		cancel := c.subs[msg.S]
		delete(c.subs, msg.S)
		c.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return
	}
	l, sid, via := c.phoneLink(msg.S)
	if l == nil {
		if msg.T == "sub" {
			log.Printf("휴대폰 %s 다른 Mac 세션 보기 거절: %q(단추 꺼짐·모양·짝 상태·일꾼 via 끔 중 하나)", c.device, clip(msg.S, 100)) // 실기 진단(⑦)
			c.sendJSON(map[string]any{"t": "exit", "s": msg.S})
		}
		return
	}
	if msg.T == "sub" {
		log.Printf("휴대폰 %s 다른 Mac 세션 보기: %s (off %d)", c.device, msg.S, msg.Off)
		c.phoneSub(l, msg.S, sid, msg.Off, via)
		return
	}
	c.mu.Lock()
	watching := c.subs[msg.S] != nil
	c.mu.Unlock()
	if !watching {
		return
	}
	switch msg.T {
	case "in": // 끊긴 동안의 입력은 버린다(send가 실패, 설계 7절)
		c.lastIn.Store(time.Now().UnixMilli())
		_ = l.sendJSON(map[string]any{"t": "in", "s": sid, "d": msg.D, "via": via})
	case "resize":
		_ = l.sendJSON(map[string]any{"t": "resize", "s": sid, "c": msg.C, "r": msg.R, "f": msg.F, "via": via})
	case "take":
		_ = l.sendJSON(map[string]any{"t": "take", "s": sid, "c": msg.C, "r": msg.R, "via": via})
	}
}

// phoneSub: 휴대폰 채널로 내보내는 다리. 출력은 'o' 프레임(머리 id 자리에 「<mac>/<sid>」), ctl·exit·link는 데이터 채널 꼴로.
// 다리를 거두는 것(removeBridge, 마지막이면 일꾼 unsub)은 stop 안에서 바로 한다 — 같은 세션을 다시 sub할 때 unsub이 새 sub 뒤로 가지 않게.
func (c *rtcConn) phoneSub(l *macLink, key, sid string, off int64, via *viaTag) {
	b := &bridge{off: max(off, 0), out: make(chan wsFrame, 512), first: true, phone: true}
	ctx, cancelCtx := context.WithCancel(context.Background())
	var once sync.Once
	stop := func() { once.Do(func() { cancelCtx(); l.removeBridge(sid, b) }) }
	c.mu.Lock()
	old := c.subs[key]
	c.subs[key] = stop
	c.mu.Unlock()
	if old != nil {
		old()
	}
	if c.closed.Load() { // close가 subs를 이미 비웠다
		stop()
		return
	}
	l.addBridge(sid, b)
	go func() {
		defer stop()
		sent := b.off
		if st, _ := l.status(); st == linkOnline {
			l.resubVia(sid, via)
		} else {
			c.sendJSON(map[string]any{"t": "link", "s": key, "state": linkOffline})
		}
		for {
			select {
			case <-ctx.Done():
				return
			case f := <-b.out:
				switch {
				case f.b == nil: // 휴대폰이 따라오지 못해 쌓임이 넘쳤다: 보낸 곳부터 다시 받는다
					for len(b.out) > 0 {
						<-b.out
					}
					l.mu.Lock()
					b.off = sent
					l.mu.Unlock()
					l.resubVia(sid, via)
				case f.bin:
					if c.sendOut(ctx, key, f.end, f.b) != nil {
						return
					}
					sent = f.end
				default:
					var m struct {
						Type  string          `json:"type"`
						State string          `json:"state"`
						Owner json.RawMessage `json:"owner"`
						You   bool            `json:"you"`
					}
					if json.Unmarshal(f.b, &m) != nil {
						continue
					}
					switch m.Type {
					case "ctl":
						c.sendJSON(map[string]any{"t": "ctl", "s": key, "owner": m.Owner, "you": m.You})
					case "link":
						c.sendJSON(map[string]any{"t": "link", "s": key, "state": m.State})
					case "exited":
						c.sendJSON(map[string]any{"t": "exit", "s": key})
						return
					}
				}
			}
		}
	}()
}

// sendOut: 출력 한 조각을 'o' 프레임(16KB 안쪽)으로. end는 이 조각의 끝 위치(일꾼 기준).
func (c *rtcConn) sendOut(ctx context.Context, key string, end int64, data []byte) error {
	start := end - int64(len(data))
	for len(data) > 0 {
		n := min(len(data), 16*1024)
		start += int64(n)
		f := make([]byte, 0, 10+len(key)+n)
		f = append(f, 'o', byte(len(key)))
		f = append(f, key...)
		f = binary.BigEndian.AppendUint64(f, uint64(start))
		f = append(f, data[:n]...)
		if c.dc == nil && c.sink == nil {
			return errors.New("채널 없음")
		}
		if err := c.waitBuf(ctx); err != nil {
			return err
		}
		if err := c.send(f, false); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// exitPhones: 이 링크의 휴대폰 다리에 끝을 알린다(짝 끊김·빼기·일꾼이 via-off). 이 Mac 화면 다리는 그대로(링크 띠로 알림).
func (l *macLink) exitPhones() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, m := range l.bridges {
		for b := range m {
			if b.phone { // 쌓인 출력을 비우고 넣는다: 꽉 차 있으면 push가 넘침 표시로 바꿔 exit 대신 다시 붙으려 한다
				for drained := false; !drained; {
					select {
					case <-b.out:
					default:
						drained = true
					}
				}
				b.push(wsFrame{b: []byte(`{"type":"exited"}`)})
			}
		}
	}
}

// resubVia: resub과 같되 휴대폰 다리가 처음 걸 때 via를 싣는다(일꾼이 via-off면 exit로 답함).
func (l *macLink) resubVia(sid string, via *viaTag) {
	if via == nil {
		l.resub(sid)
		return
	}
	l.mu.Lock()
	off := int64(-1)
	for b := range l.bridges[sid] {
		if off < 0 || b.off < off {
			off = b.off
		}
	}
	l.mu.Unlock()
	if off < 0 {
		return
	}
	_ = l.sendJSON(map[string]any{"t": "sub", "s": sid, "off": off, "via": via})
}

// ── 일꾼 2차: via가 붙은 요청·프레임(3절) ──

// noVia: 이 일꾼의 「주인을 거친 휴대폰 허용」이 꺼졌나(주인 Mac 기기 칸 NoVia, 기본 켬).
func (r *RTC) noVia() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.devices {
		if d.Kind == "mac" && d.NoVia {
			return true
		}
	}
	return false
}

// viaFromMaster: 이 연결이 주인(kind mac)이고 via를 실었으면 그 값. 휴대폰이 스스로 실은 via는 보지 않는다.
func (c *rtcConn) viaFromMaster(v *viaTag) *viaTag {
	if v == nil || v.Dev == "" || c.r.kindOf(c.device) != "mac" {
		return nil
	}
	return v
}

// viaRequest: 일꾼이 받은 req에 via가 있으면 2차 검사. 통과면 넘길 경로와 via를 실은 문맥, 아니면 답할 상태·본문.
func (c *rtcConn) viaRequest(msg rtcMsg, method string) (string, *viaTag, int, any) {
	v := c.viaFromMaster(msg.Via)
	if v == nil {
		return msg.Path, nil, 0, nil
	}
	if c.r.noVia() {
		return "", nil, 403, map[string]string{"code": "via-off", "error": tr(msg.Lang, "그 Mac이 다른 Mac을 거친 휴대폰 접속을 막아 두었습니다. 그 Mac의 설정 → Mac → 「다루는 Mac을 거친 휴대폰도 받기」에서 켤 수 있습니다.")}
	}
	fwd, ok := allowVia(method, msg.Path)
	if !ok {
		return "", nil, 403, map[string]string{"code": "not-allowed", "error": tr(msg.Lang, "휴대폰에서는 할 수 없는 일입니다. 그 세션이 있는 Mac 화면에서 해 주세요.")}
	}
	if method != "GET" {
		c.r.s.audit.log("device:"+c.device+"/phone:"+v.Dev, "phone-via", fwd, method) // target 경로, detail 방법(주인 쪽과 같은 차례)
	}
	return fwd, v, 0, nil
}

// POST /api/peer/via {on}: 일꾼 설정 「주인을 거친 휴대폰 허용」(이 Mac 화면만, 기본 켬). 끄면 주인에게 hello로 알린다(주인이 휴대폰 다리를 닫음).
func (r *RTC) setPeerVia(w http.ResponseWriter, req *http.Request) {
	if actorOf(req) != "mac" {
		writeCode(w, 403, "mac-only", tr(langOf(req), "이 Mac 화면에서만 바꿀 수 있습니다"), nil)
		return
	}
	var in struct{ On bool }
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<10)).Decode(&in) != nil {
		writeCode(w, 400, "bad-request", tr(langOf(req), "요청 형식이 올바르지 않습니다"), nil)
		return
	}
	r.mu.Lock()
	var conns []*rtcConn
	found := false
	for i := range r.devices {
		if r.devices[i].Kind == "mac" {
			found = true
			r.devices[i].NoVia = !in.On
			if c := r.conns[r.devices[i].ID]; c != nil {
				conns = append(conns, c)
			}
		}
	}
	if found {
		r.save()
	}
	r.mu.Unlock()
	if !found {
		writeCode(w, 404, "no-master", tr(langOf(req), "이 Mac을 다루는 Mac이 없습니다"), nil)
		return
	}
	for _, c := range conns {
		r.helloIfMac(c)
	}
	r.s.audit.log("mac", map[bool]string{true: "peer-via-on", false: "peer-via-off"}[in.On], "", "")
	log.Printf("주인을 거친 휴대폰 허용: %v", in.On)
	writeJSON(w, map[string]bool{"ok": true, "on": in.On})
}
