package main

// 브라우저 세션(1.4.1 보안 점검 ①, 개발총괄 계약). 쿠키는 포트를 가리지 않아 같은 Mac의 다른 포트 서비스에도 실려 간다.
// 그래서 Mac 화면 인증을 쿠키(주 토큰)에서 「브라우저 세션」 머리로 바꾼다.
//   - POST /api/login {token} → {session}: 주 토큰이 아닌 무작위 값. 서버는 해시만 둔다(<state>/web-sessions.json, 0600, 400일).
//   - 화면은 localStorage(출처=포트마다 따로)에 두고 /api 요청에 Authorization: Session <값>.
//   - WebSocket(머리를 못 싣는 유일한 길, GET …/ws 둘)은 POST /api/ws-ticket → {ticket}: 30초 안에 한 번, 주소 ?ticket=.
//   - 옛 rp_token 쿠키는 받지 않고, 실려 오면 지우는 Set-Cookie를 돌려준다.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	webSessionTTL = 400 * 24 * time.Hour
	webSessionMax = 50 // 오래 안 쓴 것부터 지운다
	wsTicketTTL   = 30 * time.Second
)

type webSessions struct {
	mu      sync.Mutex
	path    string
	Items   map[string]time.Time `json:"items"` // sha256(session) → 마지막으로 쓴 때
	tickets map[string]time.Time // sha256(ticket) → 만료(메모리만)
}

func loadWebSessions(dir string) *webSessions {
	w := &webSessions{path: filepath.Join(dir, "web-sessions.json"), Items: map[string]time.Time{}, tickets: map[string]time.Time{}}
	if b, err := os.ReadFile(w.path); err == nil {
		_ = json.Unmarshal(b, w)
		if w.Items == nil {
			w.Items = map[string]time.Time{}
		}
	}
	return w
}

func webHash(v string) string {
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:])
}

func (w *webSessions) saveLocked() {
	if b, err := json.Marshal(w); err == nil {
		_ = writeFileAtomic(w.path, b, 0o600)
	}
}

// issue: 새 세션 값(64자 hex)을 만들고 해시만 남긴다.
func (w *webSessions) issue(now time.Time) string {
	v := randHex(32)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.Items[webHash(v)] = now
	for k, t := range w.Items {
		if now.Sub(t) > webSessionTTL {
			delete(w.Items, k)
		}
	}
	if len(w.Items) > webSessionMax {
		ks := make([]string, 0, len(w.Items))
		for k := range w.Items {
			ks = append(ks, k)
		}
		sort.Slice(ks, func(i, j int) bool { return w.Items[ks[i]].Before(w.Items[ks[j]]) })
		for _, k := range ks[:len(ks)-webSessionMax] {
			delete(w.Items, k)
		}
	}
	w.saveLocked()
	return v
}

// check: 살아 있는 세션인가. 마지막으로 쓴 때는 하루에 한 번만 저장한다.
func (w *webSessions) check(v string, now time.Time) bool {
	if len(v) != 64 {
		return false
	}
	k := webHash(v)
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.Items[k]
	if !ok || now.Sub(t) > webSessionTTL {
		return false
	}
	if now.Sub(t) > 24*time.Hour {
		w.Items[k] = now
		w.saveLocked()
	}
	return true
}

func (w *webSessions) drop(v string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.Items[webHash(v)]; ok {
		delete(w.Items, webHash(v))
		w.saveLocked()
	}
}

func (w *webSessions) ticket(now time.Time) string {
	v := randHex(24)
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, exp := range w.tickets {
		if now.After(exp) {
			delete(w.tickets, k)
		}
	}
	w.tickets[webHash(v)] = now.Add(wsTicketTTL)
	return v
}

// useTicket: 한 번만(쓰면 지운다), 만료 전에만.
func (w *webSessions) useTicket(v string, now time.Time) bool {
	if v == "" {
		return false
	}
	k := webHash(v)
	w.mu.Lock()
	defer w.mu.Unlock()
	exp, ok := w.tickets[k]
	delete(w.tickets, k)
	return ok && !now.After(exp)
}

// wsTicketPath: 일회 표를 받는 길. 머리를 못 싣는 WebSocket 두 길(이 Mac 세션, 다른 Mac 세션 다리)만.
func wsTicketPath(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/ws") && strings.HasPrefix(r.URL.Path, "/api/") &&
		(strings.HasPrefix(r.URL.Path, "/api/sessions/") || strings.HasPrefix(r.URL.Path, "/api/macs/"))
}

// dropOldCookie: 옛 rp_token 쿠키가 실려 왔으면 지우게 한다(값은 보지 않는다).
func dropOldCookie(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(cookieName); err == nil {
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/api", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	}
}

// POST /api/ws-ticket: 이 Mac 화면만(짝 기기는 WebRTC 채널을 쓴다).
func (s *Server) wsTicket(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" || r.Context().Value(rtcAuthKey{}) != nil {
		http.Error(w, "이 Mac에서만 할 수 있습니다", http.StatusForbidden)
		return
	}
	writeJSON(w, map[string]string{"ticket": s.webs.ticket(time.Now())})
}
