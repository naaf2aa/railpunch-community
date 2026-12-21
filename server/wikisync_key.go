package main

// 위키 봉인 열쇠 넘기기(1.2.0, 설계 6절·감사 반영 1). 일꾼 Mac이 주인의 봉인 노트를 읽으려면 주인 봉인 열쇠가 필요하다.
//   1) 주인 [보내기 시작] → w.keyoffer {offer, commit = sha256(nM)}           주인 offered, 일꾼 offered(10분)
//   2) 일꾼 [받기]       → 일회용 X25519·ML-KEM-768 쌍 → w.keyreq {offer, x, k}   일꾼 requested
//   3) 주인              → w.keynonce {offer, nM}. 일꾼은 commit을 검사한다(주인이 x·k를 본 뒤 nM을 고를 수 없게)
//      양쪽 번호 fp = sha256("railpunch-wikikey1"‖offer‖nM‖x‖k) 앞 12자리(XXXX-XXXX-XXXX)를 두 화면에 띄운다
//   4) 사람이 두 번호가 같은지 보고 주인 [보내기] → w.key {offer, x, c, box}: X25519+ML-KEM 공유값을 HKDF로 묶은 열쇠로 AES-GCM
//   5) 일꾼은 풀어 키체인(Railpunch wiki peer / railpunch-peer-<주인 id>)에 넣고 w.keyok
//   - 일꾼 [받지 않기]는 offered·requested 어디서나: 쌍을 버리고 w.keydecline(끊겼으면 다음 인사 때). 그 뒤 온 w.key는 버린다.
//   - 주인 [그만두기]: w.keycancel. 주인 쪽 declined면 [보내기]는 409 key-declined.
//   - 열쇠 값은 화면·로그·위키에 내지 않는다. 일꾼 봉인 노트 읽기는 openDoc이 이 Mac 열쇠 다음에 주인 열쇠를 써 본다.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var wsKeyTTL = 10 * time.Minute

const kcPeerService = "Railpunch wiki peer" // 옛 항목(security가 만듦). 새 항목은 kcPeerSealService

// 주인 쪽(일꾼마다)
type wsKeyM struct {
	state string // offered | requested | sent | done | declined
	offer string
	nM    []byte
	x, k  string
	fp    string
	until time.Time
}

// 일꾼 쪽(주인 하나)
type wsKeyW struct {
	state   string // offered | requested | have
	offer   string
	commit  string
	fp      string
	until   time.Time
	xPriv   *ecdh.PrivateKey
	dk      *mlkem.DecapsulationKey768
	x, k    string
	nonceCh chan []byte
}

func wsFP(offer string, nM []byte, x, k string) string {
	h := sha256.New()
	h.Write([]byte("railpunch-wikikey1\x00" + offer + "\x00"))
	h.Write(nM)
	h.Write([]byte("\x00" + x + "\x00" + k))
	s := strings.ToUpper(hex.EncodeToString(h.Sum(nil))[:12])
	return s[:4] + "-" + s[4:8] + "-" + s[8:]
}

func wsWrapKey(ssK, ssX []byte, offer, fp string) ([]byte, error) {
	return hkdf.Key(sha256.New, append(append([]byte(nil), ssK...), ssX...), []byte(offer), "railpunch-wikikey1 wrap "+fp, 32)
}

func untilMs(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

// ---------- 주인 쪽 ----------

func (ws *wikiSync) keyM(id string) *wsKeyM {
	if ws.keysM == nil {
		ws.keysM = map[string]*wsKeyM{}
	}
	k := ws.keysM[id]
	if k != nil && (k.state == "offered" || k.state == "requested") && time.Now().After(k.until) {
		delete(ws.keysM, id)
		return nil
	}
	return k
}

func (ws *wikiSync) keyViewM(id string) map[string]any {
	k := ws.keyM(id)
	if k == nil {
		return map[string]any{"state": "none"}
	}
	out := map[string]any{"state": k.state, "until": untilMs(k.until)}
	if k.state == "requested" {
		out["fp"] = k.fp
	}
	return out
}

// POST /api/macs/{id}/wiki/key/{op}  op = offer | confirm | cancel (주인 Mac 화면만)
func (s *Server) macWikiKey(w http.ResponseWriter, r *http.Request) {
	kw := &keyAuditW{ResponseWriter: w}
	defer s.auditWikiKey(r, kw, r.PathValue("id"))
	w = kw
	if s.wsync == nil {
		http.Error(w, "없음", 404)
		return
	}
	if !onlyMacScreen(w, r) {
		return
	}
	ws, id, op := s.wsync, r.PathValue("id"), r.PathValue("op")
	ws.mu.Lock()
	p := ws.peers[id]
	var conn wsConn
	if p != nil {
		conn = p.conn
	}
	k := ws.keyM(id)
	switch op {
	case "offer":
		if conn == nil {
			ws.mu.Unlock()
			http.Error(w, "그 Mac과 연결되어 있지 않습니다", 409)
			return
		}
		nM := make([]byte, 32)
		_, _ = rand.Read(nM)
		c := sha256.Sum256(nM)
		k = &wsKeyM{state: "offered", offer: wsID(), nM: nM, until: time.Now().Add(wsKeyTTL)}
		ws.keysM[id] = k
		msg := map[string]any{"t": "w.keyoffer", "offer": k.offer, "commit": hex.EncodeToString(c[:]), "ttl": int(wsKeyTTL / time.Second)}
		ws.mu.Unlock()
		_ = conn.sendJSON(msg)
	case "confirm":
		if k == nil || k.state == "declined" {
			code := "key-none"
			if k != nil {
				code = "key-declined"
			}
			ws.mu.Unlock()
			http.Error(w, code, 409)
			return
		}
		if k.state != "requested" || conn == nil {
			ws.mu.Unlock()
			http.Error(w, "key-not-requested", 409)
			return
		}
		pend, err := pqEncap(&pqKex{V: 1, X: k.x, K: k.k})
		if err != nil {
			ws.mu.Unlock()
			http.Error(w, "받는 쪽 열쇠가 올바르지 않습니다", 400)
			return
		}
		wrap, err := wsWrapKey(pend.ssK, pend.ssX, k.offer, k.fp)
		clear(pend.ssK)
		clear(pend.ssX)
		if err != nil {
			ws.mu.Unlock()
			http.Error(w, "열쇠를 싸지 못했습니다", 500)
			return
		}
		ws.mu.Unlock()
		sk, err := wikiKey()
		if err != nil {
			http.Error(w, "봉인 열쇠를 꺼내지 못했습니다", 500)
			return
		}
		blk, _ := aes.NewCipher(wrap)
		g, _ := cipher.NewGCM(blk)
		nonce := make([]byte, g.NonceSize())
		_, _ = rand.Read(nonce)
		box := g.Seal(nonce, nonce, sk, []byte("railpunch-wikikey1 "+k.offer))
		clear(wrap)
		ws.mu.Lock()
		k.state = "sent"
		k.until = time.Time{}
		ws.mu.Unlock()
		_ = conn.sendJSON(map[string]any{"t": "w.key", "offer": k.offer, "x": pend.kex.X, "ct": pend.kex.C, "box": base64.StdEncoding.EncodeToString(box)}) // "c"는 rtcMsg.c(uint16)와 부딪힌다
	case "cancel":
		delete(ws.keysM, id)
		ws.mu.Unlock()
		if conn != nil {
			_ = conn.sendJSON(map[string]any{"t": "w.keycancel"})
		}
	default:
		ws.mu.Unlock()
		http.Error(w, "없음", 404)
		return
	}
	ws.mu.Lock()
	v := ws.keyViewM(id)
	ws.mu.Unlock()
	writeJSON(w, v)
}

// fromWorkerKey: 일꾼이 보낸 열쇠 메시지(주인 쪽)
func (ws *wikiSync) fromWorkerKey(id string, conn wsConn, t string, raw []byte) {
	var m struct {
		Offer string `json:"offer"`
		X     string `json:"x"`
		K     string `json:"k"`
	}
	if !wsDecode(t, raw, &m) {
		return
	}
	ws.mu.Lock()
	k := ws.keyM(id)
	if k == nil || (m.Offer != "" && m.Offer != k.offer) {
		ws.mu.Unlock()
		return
	}
	switch t {
	case "w.keyreq":
		if k.state != "offered" || len(m.X) > 64 || len(m.K) > 2048 {
			ws.mu.Unlock()
			return
		}
		if _, err := pqEncap(&pqKex{V: 1, X: m.X, K: m.K}); err != nil { // 모양만 미리 검사
			ws.mu.Unlock()
			return
		}
		k.state, k.x, k.k = "requested", m.X, m.K
		k.fp = wsFP(k.offer, k.nM, k.x, k.k)
		msg := map[string]any{"t": "w.keynonce", "offer": k.offer, "nonce": base64.StdEncoding.EncodeToString(k.nM)}
		ws.mu.Unlock()
		_ = conn.sendJSON(msg)
		return
	case "w.keydecline":
		k.state, k.x, k.k, k.fp, k.until = "declined", "", "", "", time.Time{}
	case "w.keyok":
		if k.state == "sent" {
			k.state = "done"
			clear(k.nM)
		}
	}
	ws.mu.Unlock()
}

// ---------- 일꾼 쪽 ----------

func (ws *wikiSync) keyW() *wsKeyW {
	k := ws.keyw
	if k != nil && (k.state == "offered" || k.state == "requested") && time.Now().After(k.until) {
		ws.keyw = nil
		return nil
	}
	return k
}

func (ws *wikiSync) keyViewW() map[string]any {
	if k := ws.keyW(); k != nil {
		out := map[string]any{"state": k.state, "until": untilMs(k.until)}
		if k.state == "requested" && k.fp != "" {
			out["fp"] = k.fp
		}
		return out
	}
	if ws.wcfg.Master.ID != "" && ws.wcfg.HasKey {
		return map[string]any{"state": "have"}
	}
	return map[string]any{"state": "none"}
}

func (ws *wikiSync) fromMasterKey(device string, conn wsConn, t string, raw []byte) {
	var m struct {
		Offer  string `json:"offer"`
		Commit string `json:"commit"`
		TTL    int    `json:"ttl"`
		Nonce  string `json:"nonce"`
		X      string `json:"x"`
		C      string `json:"c"` // 옛 주인이 보내던 키
		CT     string `json:"ct"`
		Box    string `json:"box"`
	}
	if !wsDecode(t, raw, &m) {
		return
	}
	if m.CT != "" {
		m.C = m.CT
	}
	ws.mu.Lock()
	if ws.wcfg.Master.ID != "" && ws.wcfg.Master.ID != device {
		ws.mu.Unlock()
		return
	}
	k := ws.keyW()
	switch t {
	case "w.keyoffer":
		if len(m.Commit) != 64 || m.Offer == "" {
			break
		}
		ttl := time.Duration(min(max(m.TTL, 60), 600)) * time.Second
		ws.keyw = &wsKeyW{state: "offered", offer: m.Offer, commit: m.Commit, until: time.Now().Add(ttl)}
	case "w.keynonce":
		if k == nil || k.state != "requested" || k.offer != m.Offer || k.nonceCh == nil {
			break
		}
		nM, err := base64.StdEncoding.DecodeString(m.Nonce)
		c := sha256.Sum256(nM)
		if err != nil || subtle.ConstantTimeCompare([]byte(hex.EncodeToString(c[:])), []byte(k.commit)) != 1 {
			log.Printf("위키 열쇠: 주인 nonce가 약속과 다름 — 받기를 그만둠")
			ws.dropKeyWLocked()
			break
		}
		select {
		case k.nonceCh <- nM:
		default:
		}
	case "w.key":
		if k == nil || k.state != "requested" || k.offer != m.Offer || k.fp == "" || k.dk == nil {
			log.Printf("위키 열쇠: 기다리지 않던 열쇠를 버림")
			break
		}
		sk, err := ws.unwrapLocked(k, m.X, m.C, m.Box)
		if err != nil {
			log.Printf("위키 열쇠: 풀지 못함: %v", err)
			ws.dropKeyWLocked()
			break
		}
		master := ws.wcfg.Master.ID
		if master == "" {
			master = device
		}
		if err := storePeerKey(ws.s.state, master, sk); err != nil {
			log.Printf("위키 열쇠: 넣지 못함: %v", err)
			clear(sk)
			ws.dropKeyWLocked()
			break
		}
		ws.peerKeys = append(ws.peerKeys, sk)
		ws.wcfg.HasKey = true
		ws.saveWorkerLocked()
		ws.dropKeyWLocked()
		ws.mu.Unlock()
		_ = conn.sendJSON(map[string]any{"t": "w.keyok", "offer": m.Offer})
		log.Printf("위키 열쇠: 주인 봉인 열쇠를 받음")
		return
	case "w.keycancel":
		ws.dropKeyWLocked()
	}
	ws.mu.Unlock()
}

func (ws *wikiSync) dropKeyWLocked() {
	if k := ws.keyw; k != nil {
		k.xPriv, k.dk = nil, nil
	}
	ws.keyw = nil
}

func (ws *wikiSync) unwrapLocked(k *wsKeyW, x, c, box string) ([]byte, error) {
	mx, err := base64.StdEncoding.DecodeString(x)
	if err != nil || len(mx) != 32 {
		return nil, errors.New("x")
	}
	pub, err := ecdh.X25519().NewPublicKey(mx)
	if err != nil {
		return nil, err
	}
	ssX, err := k.xPriv.ECDH(pub)
	if err != nil || subtle.ConstantTimeCompare(ssX, make([]byte, 32)) == 1 {
		return nil, errors.New("x25519")
	}
	ct, err := base64.StdEncoding.DecodeString(c)
	if err != nil {
		return nil, errors.New("c")
	}
	ssK, err := k.dk.Decapsulate(ct)
	if err != nil {
		return nil, err
	}
	wrap, err := wsWrapKey(ssK, ssX, k.offer, k.fp)
	clear(ssK)
	clear(ssX)
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(box)
	if err != nil {
		return nil, errors.New("box")
	}
	blk, _ := aes.NewCipher(wrap)
	g, _ := cipher.NewGCM(blk)
	clear(wrap)
	if len(b) < g.NonceSize() {
		return nil, errors.New("box")
	}
	sk, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], []byte("railpunch-wikikey1 "+k.offer))
	if err != nil || len(sk) != 32 {
		return nil, errors.New("열쇠 상자가 맞지 않음")
	}
	return sk, nil
}

// POST /api/peer/wiki/key/{op}  op = accept | decline (일꾼 Mac 화면만)
func (s *Server) peerWikiKey(w http.ResponseWriter, r *http.Request) {
	kw := &keyAuditW{ResponseWriter: w}
	defer func() { s.auditWikiKey(r, kw, s.rtc.masterID()) }()
	w = kw
	if s.wsync == nil {
		http.Error(w, "없음", 404)
		return
	}
	if !onlyMacScreen(w, r) {
		return
	}
	ws := s.wsync
	switch r.PathValue("op") {
	case "accept":
		ws.mu.Lock()
		k := ws.keyW()
		if k == nil || k.state != "offered" {
			ws.mu.Unlock()
			http.Error(w, "key-not-offered", 409)
			return
		}
		conn := ws.conn
		if conn == nil {
			ws.mu.Unlock()
			http.Error(w, "주인 Mac과 연결되어 있지 않습니다", 409)
			return
		}
		xp, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			ws.mu.Unlock()
			http.Error(w, "열쇠 쌍을 만들지 못했습니다", 500)
			return
		}
		dk, err := mlkem.GenerateKey768()
		if err != nil {
			ws.mu.Unlock()
			http.Error(w, "열쇠 쌍을 만들지 못했습니다", 500)
			return
		}
		k.state, k.xPriv, k.dk, k.nonceCh = "requested", xp, dk, make(chan []byte, 1)
		k.x = base64.StdEncoding.EncodeToString(xp.PublicKey().Bytes())
		k.k = base64.StdEncoding.EncodeToString(dk.EncapsulationKey().Bytes())
		ch, offer := k.nonceCh, k.offer
		msg := map[string]any{"t": "w.keyreq", "offer": offer, "x": k.x, "k": k.k}
		ws.mu.Unlock()
		if err := conn.sendJSON(msg); err != nil {
			http.Error(w, "주인 Mac에 보내지 못했습니다", 502)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		select {
		case nM := <-ch:
			ws.mu.Lock()
			k2 := ws.keyW()
			if k2 != k || k.state != "requested" {
				ws.mu.Unlock()
				http.Error(w, "key-cancelled", 409)
				return
			}
			k.fp = wsFP(offer, nM, k.x, k.k)
			fp := k.fp
			ws.mu.Unlock()
			writeJSON(w, map[string]any{"fp": fp})
		case <-ctx.Done():
			http.Error(w, "주인 Mac이 답하지 않습니다", 504)
		}
	case "decline":
		ws.mu.Lock()
		k := ws.keyW()
		if k == nil || (k.state != "offered" && k.state != "requested") {
			ws.mu.Unlock()
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		offer, conn := k.offer, ws.conn
		ws.dropKeyWLocked()
		if conn == nil {
			ws.declineOffer = offer
		}
		ws.mu.Unlock()
		if conn != nil {
			if err := conn.sendJSON(map[string]any{"t": "w.keydecline", "offer": offer}); err != nil {
				ws.mu.Lock()
				ws.declineOffer = offer
				ws.mu.Unlock()
			}
		}
		writeJSON(w, map[string]any{"ok": true})
	default:
		http.Error(w, "없음", 404)
	}
}

// sendPendingDecline: 다시 붙었을 때 끊긴 동안 누른 받지 않기를 보낸다.
func (ws *wikiSync) sendPendingDecline(conn wsConn) {
	ws.mu.Lock()
	offer := ws.declineOffer
	ws.declineOffer = ""
	ws.mu.Unlock()
	if offer != "" {
		_ = conn.sendJSON(map[string]any{"t": "w.keydecline", "offer": offer})
	}
}

// ---------- 열쇠 보관 ----------

func peerKeyFile(state, master string) string {
	return filepath.Join(state, "wiki-peer-"+safeName(master)+".key")
}

func peerKCAccount(master string) string { return "railpunch-peer-" + master }

// storePeerKey: 받은 주인 열쇠. 키체인은 새 항목(Security 프레임워크)에만 쓰고, 옛 항목이 남아 있으면 지운다.
func storePeerKey(state, master string, k []byte) error {
	if useKeychain {
		if err := kcPut(kcPeerSealService, peerKCAccount(master), kcPeerSealLabel, k); err != nil {
			return err
		}
		_ = legacyDel(kcPeerService, peerKCAccount(master))
		return nil
	}
	return writeFileAtomic(peerKeyFile(state, master), []byte(hex.EncodeToString(k)), 0o600)
}

func loadPeerKey(state, master string) []byte {
	if useKeychain {
		k, _ := kcLoad(kcPeerSealService, kcPeerService, peerKCAccount(master), kcPeerSealLabel)
		return k
	}
	s, _ := os.ReadFile(peerKeyFile(state, master))
	k, err := hex.DecodeString(strings.TrimSpace(string(s)))
	if err != nil || len(k) != 32 {
		return nil
	}
	return k
}

// dropPeerKey: 짝 끊기 때. 이 서비스·이 계정 이름 하나만 지운다(다른 키체인 항목은 건드리지 않음). 새 항목과 남은 옛 항목 둘 다.
func dropPeerKey(state, master string) {
	if master == "" {
		return
	}
	if useKeychain {
		_ = kcDel(kcPeerSealService, peerKCAccount(master))
		_ = legacyDel(kcPeerService, peerKCAccount(master))
	}
	_ = os.Remove(peerKeyFile(state, master))
}

// extraSealKeys: openDoc이 이 Mac 열쇠로 못 풀면 써 보는 주인 열쇠들
func (ws *wikiSync) extraSealKeys() [][]byte {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if len(ws.peerKeys) == 0 && ws.wcfg.HasKey && ws.wcfg.Master.ID != "" {
		if k := loadPeerKey(ws.s.state, ws.wcfg.Master.ID); k != nil {
			ws.peerKeys = append(ws.peerKeys, k)
		}
	}
	return ws.peerKeys
}

// ── 열쇠 넘기기 감사 기록(12/9 검토 보안 점검): offer·confirm·cancel(주인)·accept·decline(일꾼) 한 단계에 한 줄 ──
// 남기는 것은 요청자·단계·상대 Mac(주인 쪽은 일꾼 Mac id, 일꾼 쪽은 주인 기기 id)·결과 상태 번호뿐이다. 열쇠·지문·본문은 남기지 않는다.

type keyAuditW struct {
	http.ResponseWriter
	code int
}

func (k *keyAuditW) WriteHeader(c int) {
	if k.code == 0 {
		k.code = c
	}
	k.ResponseWriter.WriteHeader(c)
}

func (s *Server) auditWikiKey(r *http.Request, kw *keyAuditW, peer string) {
	op := r.PathValue("op")
	switch op {
	case "offer", "confirm", "cancel", "accept", "decline":
	default:
		return
	}
	code := kw.code
	if code == 0 {
		code = 200
	}
	s.audit.log(actorOf(r), "wiki-key-"+op, peer, strconv.Itoa(code))
}

// masterID: 이 일꾼을 다루는 주인 Mac 기기 id(없으면 빈 값).
func (r *RTC) masterID() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.devices {
		if d.Kind == "mac" {
			return d.ID
		}
	}
	return ""
}
