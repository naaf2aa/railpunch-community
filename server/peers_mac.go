package main

// 여러 Mac 1.2.0 — 주인 쪽 일꾼 목록·API·다리 웹소켓(설계 문서 3·4·6·7절).
//   - workers.json(0600): 일꾼 공개 열쇠·이름·머리글자·일꾼이 매긴 이 Mac 기기 id만(비밀 없음)
//   - /api/macs*와 다리 웹소켓은 이 Mac 화면(주 토큰, actor mac)만. 훅 토큰은 auth에서 막는다
//   - 휴대폰(device:)은 viaMacs 단추를 켠 것만 목록·세션 목록·choices·⑧ 보내기·허용 목록 프록시(phoneGate, peer_phone.go ⑦)
//     Mac 관리(pair·confirm·PATCH·DELETE)·다리 웹소켓은 휴대폰에 열지 않는다. 휴대폰 터미널은 데이터 채널 「<mac>/<sid>」 다리

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

type workerRec struct {
	ID        string    `json:"id"`     // 일꾼 Mac id(macID(pub))
	Pub       string    `json:"pub"`    // 일꾼 Mac 공개 열쇠(SPKI, base64). answer 서명을 이것으로만 확인
	Name      string    `json:"name"`   // 일꾼 호스트 이름
	Short     string    `json:"short"`  // 머리글자(세션 번호 앞, 기본 M2)
	Device    string    `json:"device"` // 일꾼이 매긴 이 Mac의 기기 id
	Confirmed bool      `json:"confirmed"`
	Revoked   bool      `json:"revoked,omitempty"`
	PairedAt  time.Time `json:"pairedAt"`
}

type macHub struct {
	s      *Server
	path   string
	mu     sync.Mutex
	recs   []workerRec
	links  map[string]*macLink
	lists  map[string]json.RawMessage // 일꾼 → 마지막 세션 목록(끊겼을 때 stale로)
	uiSeen atomic.Int64               // 주인 화면이 마지막으로 일꾼을 본 때(ms). 확인 신호 간격
	// signal: 안내 서버로 짝 맺기·offer를 보낸다(시험은 일꾼 서버를 바로 부르게 바꾼다). mac이 비면 6자리 번호로 찾음.
	signal func(ctx context.Context, path, mac string, body []byte) (int, []byte, error)
	// peerMsg: 일꾼이 보낸 w.·g. 메시지 받는 곳(검토 위키·git, 비면 버림). raw는 풀린 JSON 한 통.
	peerMsg atomic.Pointer[func(l *macLink, t string, raw []byte)]
}

func loadMacHub(s *Server) *macHub {
	h := &macHub{s: s, path: filepath.Join(s.state, "workers.json"), links: map[string]*macLink{}, lists: map[string]json.RawMessage{}}
	h.signal = h.edgeSignal
	// 개발판 시험 전용: 안내 서버 대신 일꾼 서버 주소로 바로(RAILPUNCH_PEER_DIRECT=http://127.0.0.1:4401). 배포판은 보지 않는다.
	if d := envOr("PEER_DIRECT", ""); d != "" && s.edition == "dev" && strings.HasPrefix(d, "http://127.0.0.1:") {
		h.signal = directSignal(d)
		log.Printf("여러 Mac 시험: 안내 서버 대신 %s로 바로 신호", d)
	}
	if b, err := os.ReadFile(h.path); err == nil {
		_ = json.Unmarshal(b, &h.recs)
	}
	return h
}

// start: 저장된 일꾼마다 연결 고리를 돌린다(서버 start에서).
func (h *macHub) start() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.recs {
		h.startLocked(r.ID)
	}
}

func (h *macHub) startLocked(id string) {
	if h.links[id] != nil || h.s.rtc == nil {
		return
	}
	l := newMacLink(h, id)
	h.links[id] = l
	go l.run()
}

func (h *macHub) saveLocked() {
	b, _ := json.MarshalIndent(h.recs, "", "  ")
	_ = os.WriteFile(h.path, b, 0o600)
}

func (h *macHub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.recs)
}

func (h *macHub) rec(id string) (workerRec, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.recs {
		if r.ID == id {
			return r, true
		}
	}
	return workerRec{}, false
}

func (h *macHub) update(id string, f func(*workerRec)) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.recs {
		if h.recs[i].ID == id {
			f(&h.recs[i])
			h.saveLocked()
			return true
		}
	}
	return false
}

func (h *macHub) link(id string) *macLink {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.links[id]
}

func (h *macHub) markRevoked(id string) {
	h.update(id, func(r *workerRec) { r.Revoked = true })
	if l := h.link(id); l != nil {
		l.exitPhones() // 휴대폰 다리는 닫는다(8-3)
	}
	log.Printf("일꾼 Mac %s: 일꾼이 연결을 끊음(짝을 새로 맺어야 함)", id)
}

func (h *macHub) learnName(id, name string) {
	if name == "" {
		return
	}
	h.update(id, func(r *workerRec) { r.Name = name })
}

func (h *macHub) touchSeen(string) { h.uiSeen.Store(time.Now().UnixMilli()) }

// closeAll: 원격 접속 끄기(킬 스위치). 나가는 연결도 닫는다. 다시 켜면 kickAll.
func (h *macHub) closeAll() {
	h.mu.Lock()
	ls := make([]*macLink, 0, len(h.links))
	for _, l := range h.links {
		ls = append(ls, l)
	}
	h.mu.Unlock()
	for _, l := range ls {
		l.drop()
	}
}

func (h *macHub) kickAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.links {
		l.kick()
	}
}

// edgeSignal: 이 Mac의 안내 서버(edge.json url의 https 원점)로 POST. 안내 서버가 꺼진 개발판은 짝을 맺을 수 없다.
func (h *macHub) edgeSignal(ctx context.Context, path, mac string, body []byte) (int, []byte, error) {
	cfg := loadEdgeConfig(h.s.state, h.s.edition)
	if cfg.URL == "" {
		return 0, nil, errors.New("안내 서버 연결이 꺼져 있어 다른 컴퓨터와 연결할 수 없습니다.")
	}
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return 0, nil, err
	}
	u.Scheme = map[string]string{"wss": "https", "ws": "http"}[u.Scheme]
	if u.Scheme == "" {
		return 0, nil, errors.New("안내 서버 주소가 올바르지 않습니다")
	}
	u.Path, u.RawQuery = path, ""
	if mac != "" {
		u.RawQuery = "mac=" + url.QueryEscape(mac)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<17))
	return res.StatusCode, b, nil
}

func directSignal(base string) func(ctx context.Context, path, mac string, body []byte) (int, []byte, error) {
	return func(ctx context.Context, path, mac string, body []byte) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, "POST", base+path, bytes.NewReader(body))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<17))
		return res.StatusCode, b, nil
	}
}

func (s *Server) registerMacs(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/macs", s.auth(s.macs.list))
	mux.HandleFunc("POST /api/macs/pair", s.auth(s.macs.pair))
	mux.HandleFunc("POST /api/macs/{id}/confirm", s.auth(s.macs.confirm))
	mux.HandleFunc("PATCH /api/macs/{id}", s.auth(s.macs.patch))
	mux.HandleFunc("DELETE /api/macs/{id}", s.auth(s.macs.remove))
	mux.HandleFunc("GET /api/macs/{id}/sessions", s.auth(s.macs.sessions))
	mux.HandleFunc("GET /api/macs/{id}/choices", s.auth(s.macs.choices))
	mux.HandleFunc("GET /api/macs/{id}/sessions/{sid}/ws", s.auth(s.macs.ws))
	mux.HandleFunc("POST /api/macs/{id}/sessions/{sid}/message", s.auth(s.macs.sessionMessage)) // ⑧ 사람이 일꾼 세션에(peer_send.go)
	mux.HandleFunc("/api/macs/{id}/api/{rest...}", s.auth(s.macs.proxy))
}

func keyFP(pubB64 string) string {
	spki, _ := base64.StdEncoding.DecodeString(pubB64)
	fp := sha256.Sum256(spki)
	return fpWords(fp[:])
}

// onlyMacScreen: /api/macs*는 이 Mac 화면(주 토큰)만. 휴대폰은 일꾼에 직접 붙는다(설계 8절).
func onlyMacScreen(w http.ResponseWriter, r *http.Request) bool {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac 화면에서만 쓸 수 있습니다", 403)
		return false
	}
	return true
}

type macView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Short    string    `json:"short"`
	State    string    `json:"state"`
	Since    time.Time `json:"since"`
	Relay    bool      `json:"relay"`
	RTTms    int64     `json:"rttMs"`
	PairedAt time.Time `json:"pairedAt"`
	WorkerFp string    `json:"workerFp"`
	SelfFp   string    `json:"selfFp"`
}

// GET /api/macs
func (h *macHub) list(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := h.phoneGate(w, r); !ok {
		return
	}
	h.touchSeen("")
	h.mu.Lock()
	recs := append([]workerRec{}, h.recs...)
	h.mu.Unlock()
	out := make([]macView, 0, len(recs))
	for _, rec := range recs {
		v := macView{ID: rec.ID, Name: rec.Name, Short: rec.Short, PairedAt: rec.PairedAt, WorkerFp: keyFP(rec.Pub), SelfFp: keyFP(h.s.rtc.pubB64), State: linkOffline}
		if l := h.link(rec.ID); l != nil {
			v.State, v.Since = l.status()
			if v.State == linkOnline && !l.healthy(r.Context()) {
				v.State = linkOffline
			}
			v.Relay, v.RTTms = l.relay.Load(), l.rtt.Load()
		}
		if rec.Revoked {
			v.State = linkRevoked
		} else if !rec.Confirmed {
			v.State = linkConfirm
		}
		out = append(out, v)
	}
	writeJSON(w, out)
}

var pairCodeRe = regexp.MustCompile(`^[0-9]{6}$`)

// POST /api/macs/pair {code}: 일꾼 화면의 6자리 번호로 짝. 지문 둘을 돌려준다(두 화면에서 맞춰 봄).
func (h *macHub) pair(w http.ResponseWriter, r *http.Request) {
	if !onlyMacScreen(w, r) {
		return
	}
	var in struct{ Code string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in) != nil || !pairCodeRe.MatchString(strings.TrimSpace(in.Code)) {
		http.Error(w, "연결할 컴퓨터에 표시된 6자리 번호를 입력하세요.", 400)
		return
	}
	if h.s.localOnly.Load() {
		http.Error(w, "원격 접속이 꺼져 있습니다. 이 컴퓨터에서 원격 접속을 켜세요.", 403)
		return
	}
	if msg := h.s.rtc.reserveController(); msg != "" {
		http.Error(w, msg, http.StatusConflict)
		return
	}
	defer h.s.rtc.releaseController()
	body, _ := json.Marshal(map[string]any{"code": strings.TrimSpace(in.Code), "pub": h.s.rtc.pubB64, "name": macName(), "kind": "mac", "peer": macPeerVer})
	st, out, err := h.signal(r.Context(), "/api/rtc/pair", "", body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if st != 200 {
		msg := strings.TrimSpace(string(out))
		if st == http.StatusUpgradeRequired {
			msg = "이 컴퓨터의 Railpunch를 1.2.0 이상으로 업데이트하세요."
		}
		http.Error(w, clip(msg, 300), st)
		return
	}
	var res struct {
		Device, MacPub, MacID, Name string
		Peer                        int
	}
	if json.Unmarshal(out, &res) != nil || res.Device == "" || res.MacPub == "" {
		http.Error(w, "일꾼 답 형식이 올바르지 않습니다", http.StatusBadGateway)
		return
	}
	if res.Peer < macPeerVer { // 판 맞추기(감사 조건 ②): 1.2.0 아닌 일꾼은 여기서 막는다
		http.Error(w, "연결할 컴퓨터의 Railpunch를 1.2.0 이상으로 업데이트하세요.", http.StatusUpgradeRequired)
		return
	}
	if macID(res.MacPub) != res.MacID {
		http.Error(w, "일꾼 열쇠가 Mac id와 맞지 않습니다", http.StatusBadGateway)
		return
	}
	rec := workerRec{ID: res.MacID, Pub: res.MacPub, Name: clip(res.Name, 60), Short: "M2", Device: res.Device, PairedAt: time.Now()}
	h.mu.Lock()
	h.recs = append(h.recs, rec)
	h.saveLocked()
	h.startLocked(rec.ID)
	h.mu.Unlock()
	h.s.audit.log("mac", "worker-pair", rec.ID, rec.Name)
	log.Printf("일꾼 Mac 짝 맺음(확인 전): %s (%s)", rec.Name, rec.ID)
	writeJSON(w, map[string]any{"id": rec.ID, "name": rec.Name, "workerFp": keyFP(rec.Pub), "selfFp": keyFP(h.s.rtc.pubB64)})
}

// POST /api/macs/{id}/confirm: 두 화면 지문이 같다고 사람이 확인. 이것 전에는 offer를 보내지 않는다.
func (h *macHub) confirm(w http.ResponseWriter, r *http.Request) {
	if !onlyMacScreen(w, r) {
		return
	}
	id := r.PathValue("id")
	if !h.update(id, func(rec *workerRec) { rec.Confirmed = true }) {
		http.Error(w, "없는 일꾼입니다", 404)
		return
	}
	h.s.audit.log("mac", "worker-confirm", id, "")
	if l := h.link(id); l != nil {
		l.kick()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

var shortRe = regexp.MustCompile(`^[A-Za-z0-9]{1,3}$`)

// PATCH /api/macs/{id} {short}
func (h *macHub) patch(w http.ResponseWriter, r *http.Request) {
	if !onlyMacScreen(w, r) {
		return
	}
	var in struct{ Short string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in) != nil || !shortRe.MatchString(in.Short) {
		http.Error(w, "머리글자는 영문·숫자 1~3자입니다", 400)
		return
	}
	if !h.update(r.PathValue("id"), func(rec *workerRec) { rec.Short = strings.ToUpper(in.Short) }) {
		http.Error(w, "없는 일꾼입니다", 404)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// DELETE /api/macs/{id}: 이 일꾼 빼기. 붙어 있으면 일꾼에도 빠진다고 알린다(실패해도 여기 기록은 지움).
func (h *macHub) remove(w http.ResponseWriter, r *http.Request) {
	if !onlyMacScreen(w, r) {
		return
	}
	id := r.PathValue("id")
	l := h.link(id)
	told := false
	if l != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		res, err := l.call(ctx, "POST", "/api/peer/leave", nil, "")
		cancel()
		told = err == nil && res.Status == 200
		l.exitPhones()
		l.shutdown()
	}
	h.mu.Lock()
	keep := h.recs[:0]
	found := false
	for _, rec := range h.recs {
		if rec.ID == id {
			found = true
			continue
		}
		keep = append(keep, rec)
	}
	h.recs = keep
	delete(h.links, id)
	delete(h.lists, id)
	h.saveLocked()
	h.mu.Unlock()
	if !found {
		http.Error(w, "없는 일꾼입니다", 404)
		return
	}
	h.s.audit.log("mac", "worker-remove", id, map[bool]string{true: "told", false: "local-only"}[told])
	writeJSON(w, map[string]any{"ok": true, "told": told})
}

func (h *macHub) onlineLink(w http.ResponseWriter, r *http.Request) *macLink {
	id := r.PathValue("id")
	if _, ok := h.rec(id); !ok {
		http.Error(w, "없는 일꾼입니다", 404)
		return nil
	}
	return h.link(id)
}

func writeOffline(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": tr(langOf(r), "그 Mac과 연결이 끊겨 있습니다. 다시 연결되면 이어서 할 수 있습니다."), "code": "offline"})
}

// ANY /api/macs/{id}/api/{rest...}: 일꾼 API로 그대로 넘긴다(일꾼이 경로마다 다시 막는다).
// 휴대폰(⑦)이면 phoneGate가 허용 목록으로 거른 경로만, 새 세션은 아는 칸·일꾼 프로젝트만, 바꾸는 요청은 이 Mac 감사에도 남긴다.
func (h *macHub) proxy(w http.ResponseWriter, r *http.Request) {
	via, fwd, ok := h.phoneGate(w, r)
	if !ok {
		return
	}
	l := h.onlineLink(w, r)
	if l == nil {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "본문이 너무 큽니다", 413)
		return
	}
	// PathValue는 이미 디코딩돼 있다. 한글 ID와 인코딩된 구분자를 원형대로 전달해
	// 받는 쪽의 channelReqOK가 같은 경로를 검증하게 한다.
	path, ok := strings.CutPrefix(r.URL.EscapedPath(), "/api/macs/"+l.id)
	if !ok || !strings.HasPrefix(path, "/api/") {
		http.Error(w, "요청 경로가 올바르지 않습니다", 400)
		return
	}
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	if via != nil {
		path = strings.TrimPrefix(fwd, "/api/macs/"+l.id)
		if r.Method == "POST" && path == "/api/sessions" {
			b, st := h.phoneCreateBody(r.Context(), l, body, langOf(r), via)
			switch st {
			case 200:
				body = b
			case 503:
				writeOffline(w, r)
				return
			case 400:
				http.Error(w, "요청 형식이 올바르지 않습니다", 400)
				return
			default:
				rtcErr(w, r, 403, "not-allowed", "그 Mac에 없는 프로젝트입니다.")
				return
			}
		}
		if r.Method != "GET" {
			act := "phone-via"
			if r.Method == "DELETE" || strings.HasSuffix(path, "/end") {
				act = "phone-end" // 끝내기는 주인 화면에서도 누가 했는지 보이게(8-7)
			}
			h.s.audit.log(actorOf(r), act, l.id, r.Method+" "+path)
		}
	}
	res, err := l.callVia(r.Context(), r.Method, path, body, langOf(r), via)
	if err != nil {
		writeOffline(w, r)
		return
	}
	writeRaw(w, res)
}

func writeRaw(w http.ResponseWriter, res linkRes) {
	b := []byte(res.Body)
	var s string
	if json.Unmarshal(b, &s) == nil { // 일꾼이 JSON이 아닌 답(문자열)을 줬다
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(res.Status)
		_, _ = io.WriteString(w, s)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(res.Status)
	_, _ = w.Write(b)
}

// GET /api/macs/{id}/sessions?v=: 일꾼 세션 목록. 바뀐 게 없으면 일꾼이 {same:true}만 보낸다(중계 한도, 설계 10절).
// 끊겼으면 마지막 목록에 stale:true.
func (h *macHub) sessions(w http.ResponseWriter, r *http.Request) {
	via, _, ok := h.phoneGate(w, r)
	if !ok {
		return
	}
	h.touchSeen("")
	id := r.PathValue("id")
	rec, ok := h.rec(id)
	if !ok {
		http.Error(w, "없는 일꾼입니다", 404)
		return
	}
	mac := map[string]string{"id": rec.ID, "short": rec.Short, "name": rec.Name}
	h.mu.Lock()
	last := h.lists[id]
	h.mu.Unlock()
	lastV := listVersion(last)
	l := h.link(id)
	var res linkRes
	err := errLinkDown
	if l != nil {
		ask := lastV
		if ask == "" { // 빈 v는 휴대폰 허용 목록(allowVia)이 떼어 일꾼이 옛 모양(배열)으로 답한다. 맞지 않는 판 「0」이면 늘 전체 목록
			ask = "0"
		}
		res, err = l.callVia(r.Context(), "GET", "/api/sessions?v="+url.QueryEscape(ask), nil, langOf(r), via)
	}
	if err != nil || res.Status != 200 {
		writeJSON(w, map[string]any{"mac": mac, "stale": true, "v": lastV, "sessions": sessionsOf(last)})
		return
	}
	var got struct {
		Same     bool            `json:"same"`
		V        string          `json:"v"`
		Sessions json.RawMessage `json:"sessions"`
	}
	if json.Unmarshal(res.Body, &got) != nil {
		writeOffline(w, r)
		return
	}
	if !got.Same {
		h.mu.Lock()
		h.lists[id] = res.Body
		h.mu.Unlock()
		last = res.Body
	}
	// 화면도 v를 들고 오면 같을 때 목록을 다시 싣지 않는다(이 Mac 안이라 한도와 상관없지만 그리기를 줄인다)
	if v := r.URL.Query().Get("v"); v != "" && v == got.V {
		writeJSON(w, map[string]any{"mac": mac, "same": true, "v": got.V})
		return
	}
	writeJSON(w, map[string]any{"mac": mac, "v": got.V, "sessions": sessionsOf(last)})
}

func listVersion(b json.RawMessage) string {
	var x struct{ V string }
	_ = json.Unmarshal(b, &x)
	return x.V
}

func sessionsOf(b json.RawMessage) json.RawMessage {
	var x struct{ Sessions json.RawMessage }
	_ = json.Unmarshal(b, &x)
	if len(x.Sessions) == 0 {
		return json.RawMessage("[]")
	}
	return x.Sessions
}

// GET /api/macs/{id}/choices: 새 요청 Mac 고르기 — 일꾼의 프로젝트와 에이전트 설치 여부.
func (h *macHub) choices(w http.ResponseWriter, r *http.Request) {
	via, _, ok := h.phoneGate(w, r)
	if !ok {
		return
	}
	l := h.onlineLink(w, r)
	if l == nil {
		return
	}
	pr, err1 := l.callVia(r.Context(), "GET", "/api/projects", nil, langOf(r), via)
	su, err2 := l.callVia(r.Context(), "GET", "/api/setup", nil, langOf(r), via)
	if err1 != nil || err2 != nil || pr.Status != 200 || su.Status != 200 {
		writeOffline(w, r)
		return
	}
	writeJSON(w, map[string]any{"projects": pr.Body, "agents": agentsOf(su.Body)})
}

// agentsOf: /api/setup 답에서 claude·codex를 찾았는지만 꺼낸다(모양이 바뀌어도 없으면 false).
func agentsOf(b json.RawMessage) map[string]bool {
	var x struct {
		CLI map[string]struct {
			Found bool `json:"found"`
		} `json:"cli"`
	}
	_ = json.Unmarshal(b, &x)
	out := map[string]bool{"claude": false, "codex": false, "shell": true}
	for k := range out {
		if c, ok := x.CLI[k]; ok {
			out[k] = c.Found
		}
	}
	return out
}

// ── 다리 웹소켓: 이 Mac 화면 ↔ 이 서버 ↔ 일꾼 sub. 모양은 /api/sessions/{id}/ws와 같다 ──

type wsFrame struct {
	bin bool
	b   []byte
	end int64 // 출력이면 이 조각의 끝 위치(일꾼 기준). 휴대폰 다리가 'o' 프레임 머리에 쓴다
}

type bridge struct {
	off   int64 // 이 다리가 받은 끝 위치(link.mu 안에서만)
	out   chan wsFrame
	first bool
	phone bool // 휴대폰 데이터 채널 다리(⑦, peer_phone.go). 짝 끊김·일꾼 via-off면 exit
}

func (l *macLink) addBridge(sid string, b *bridge) {
	l.mu.Lock()
	if l.bridges[sid] == nil {
		l.bridges[sid] = map[*bridge]struct{}{}
	}
	l.bridges[sid][b] = struct{}{}
	l.mu.Unlock()
}

func (l *macLink) removeBridge(sid string, b *bridge) {
	l.mu.Lock()
	m := l.bridges[sid]
	delete(m, b)
	last := len(m) == 0
	if last {
		delete(l.bridges, sid)
	}
	l.mu.Unlock()
	if last {
		_ = l.sendJSON(map[string]any{"t": "unsub", "s": sid})
	}
}

// resub: 다리 중 가장 앞 위치부터 다시 받는다(일꾼은 같은 세션 sub를 바꿔 끼운다). 겹친 출력은 output이 거른다.
func (l *macLink) resub(sid string) {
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
	_ = l.sendJSON(map[string]any{"t": "sub", "s": sid, "off": off})
}

func (b *bridge) push(f wsFrame) {
	select {
	case b.out <- f:
	default: // 화면이 너무 느리면 이 다리만 닫는다(다시 열면 off부터 이어 받음)
		select {
		case b.out <- wsFrame{}:
		default:
		}
	}
}

// output: 일꾼 출력 한 조각을 다리마다 빠진 부분만 보낸다.
func (l *macLink) output(sid string, end int64, data []byte) {
	start := end - int64(len(data))
	l.mu.Lock()
	defer l.mu.Unlock()
	for b := range l.bridges[sid] {
		if b.off >= end {
			continue
		}
		skip := int64(0)
		if b.off > start {
			skip = b.off - start
		}
		chunk := append([]byte(nil), data[skip:]...)
		b.off = end
		b.push(wsFrame{bin: true, b: chunk, end: end})
	}
}

func (l *macLink) broadcast(sid string, text []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for b := range l.bridges[sid] {
		b.push(wsFrame{b: text})
	}
}

func (l *macLink) exited(sid string) {
	l.broadcast(sid, []byte(`{"type":"exited"}`))
}

// GET /api/macs/{id}/sessions/{sid}/ws?off=: 일꾼 세션 터미널. 끊기면 {type:"link",state:"offline"}, 다시 붙으면 online + 이어 받기.
func (h *macHub) ws(w http.ResponseWriter, r *http.Request) {
	if !onlyMacScreen(w, r) {
		return
	}
	l := h.onlineLink(w, r)
	if l == nil {
		return
	}
	sid := r.PathValue("sid")
	if !sessionIDOK(sid) { // 세션 id 규칙 한 곳(session_id.go)
		http.Error(w, "세션 번호가 올바르지 않습니다", 400)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionContextTakeover})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	off, _ := strconv.ParseInt(r.URL.Query().Get("off"), 10, 64)
	b := &bridge{off: max(off, 0), out: make(chan wsFrame, 512), first: true}
	l.addBridge(sid, b)
	defer l.removeBridge(sid, b)
	if st, _ := l.status(); st == linkOnline {
		l.resub(sid)
	} else {
		b.push(wsFrame{b: linkMsg(linkOffline)})
	}

	go func() { // 화면 → 일꾼. 끊긴 동안의 입력은 버린다(다시 붙은 뒤 엉뚱한 입력이 가지 않게, 설계 7절)
		defer cancel()
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				_ = l.sendJSON(map[string]any{"t": "in", "s": sid, "d": string(data)})
				continue
			}
			var m ctrlMsg
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			switch m.Type {
			case "resize":
				_ = l.sendJSON(map[string]any{"t": "resize", "s": sid, "c": m.Cols, "r": m.Rows, "f": b.first})
				b.first = false
			case "take":
				_ = l.sendJSON(map[string]any{"t": "take", "s": sid, "c": m.Cols, "r": m.Rows})
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-b.out:
			if f.b == nil {
				c.Close(websocket.StatusPolicyViolation, "화면이 출력을 따라오지 못해 닫았습니다(다시 열면 이어서)")
				return
			}
			typ := websocket.MessageText
			if f.bin {
				typ = websocket.MessageBinary
			}
			wctx, wc := context.WithTimeout(ctx, 15*time.Second)
			err := c.Write(wctx, typ, f.b)
			wc()
			if err != nil {
				return
			}
			if !f.bin && bytes.Equal(f.b, []byte(`{"type":"exited"}`)) {
				c.Close(websocket.StatusNormalClosure, "세션이 끝났습니다")
				return
			}
		}
	}
}

// sessionsVersion: 세션 목록 JSON의 판(앞 8바이트 SHA-256). 같으면 일꾼이 목록을 다시 보내지 않는다.
func sessionsVersion(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
