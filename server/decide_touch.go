package main

// Mac 화면 [Touch ID로 허용] 단추(12/11 사용자 요청, 검토 개발총괄).
//
// 단추는 허용하지 않는다. 서버에 「이 결정에 Touch ID 창을 띄워 달라」는 요청 하나를 남길 뿐이다.
// 메뉴바 앱이 그 요청을 보면(긴 대기 GET /api/decide/touch/wait, 없으면 2초마다 읽는 pending의 touch 칸) Touch ID 창을 띄우고,
// 통과하면 지금과 같은 서명 길(POST /api/decide/{id}/mac, Secure Enclave 키 서명)로 보낸다. 허용 판정은 늘 그 서명뿐이다.
// 그래서 주 토큰을 가진 쪽(세션 포함)이 이 경로를 불러도 할 수 있는 일은 사용자 Mac에 Touch ID 창 하나를 띄우는 것이고,
// 그 창의 설명 글에는 무엇을 허용하는지(번호·규칙·명령)가 보인다.

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"
)

const (
	// decideTouchPick: 요청 뒤 이 안에 메뉴바 앱이 가져가지 않으면 시간 초과(앱이 멈춤 등). 다시 누를 수 있다.
	decideTouchPick = 10 * time.Second
	// decideTouchTTL: 가져간 뒤 이 안에 허용도 취소·실패 보고도 없으면 시간 초과(창을 띄운 채 둠 등). 다시 누를 수 있다.
	decideTouchTTL = 90 * time.Second
	// decideTouchLong: 메뉴바 긴 대기 한 번의 최대 길이. 요청이 오면 바로 깨운다.
	decideTouchLong = 25 * time.Second
)

// decideTouch: 한 결정에 열린 Touch ID 창 요청(결정마다 하나, st.mu 아래).
type decideTouch struct {
	seq    int64 // 요청 번호(nextTouchSeqLocked: 서버를 다시 켜도 앞 번호보다 크게)
	ver    int64 // 이 요청 상태의 판(st.touchVer, 바뀔 때마다 늘어남). decideSetTouch가 옛 쓰기를 버리는 데만 쓴다
	at     time.Time
	picked time.Time // 메뉴바 앱이 가져간 때(비었으면 아직)
	why    string    // ""=열림 | cancel | fail | timeout
}

// DecideTouch: 화면에 보내는 요청 상태(Wait.touch). why가 비면 「Mac에서 Touch ID를 대 주세요」, 아니면 다시 누를 수 있다.
type DecideTouch struct {
	Seq int64  `json:"seq"`
	At  int64  `json:"at"` // 유닉스 ms
	Why string `json:"why,omitempty"`
}

func (t *decideTouch) open() bool { return t != nil && t.why == "" }

func (t *decideTouch) show() *DecideTouch {
	if t == nil {
		return nil
	}
	return &DecideTouch{Seq: t.seq, At: t.at.UnixMilli(), Why: t.why}
}

// touchWakeLocked: 긴 대기 중인 메뉴바를 깨운다(닫고 새 채널).
func (st *decideState) touchWakeLocked() {
	if st.touchWake != nil {
		close(st.touchWake)
	}
	st.touchWake = make(chan struct{})
}

func (st *decideState) touchChLocked() chan struct{} {
	if st.touchWake == nil {
		st.touchWake = make(chan struct{})
	}
	return st.touchWake
}

// nextTouchSeqLocked: 새 요청 번호. 서버 메모리 번호를 0부터 세면 서버를 다시 켠 뒤 메뉴바가 새 요청을 「이미 본 번호」로 여겨
// 무시한다(카드가 90초 「Touch ID를 대 주세요」에 멈춤, 12/11 검토). 그래서 지금 시각(µs)을 바닥으로 삼고 앞 번호보다 늘 크게 한다.
// µs 값(약 1.8e15)은 JS 안전 정수(9e15) 안이라 화면도 그대로 비교할 수 있다.
func (st *decideState) nextTouchSeqLocked() int64 {
	n := st.now().UnixMicro()
	if n <= st.touchSeq {
		n = st.touchSeq + 1
	}
	st.touchSeq = n
	return n
}

// touchBumpLocked: 요청 상태가 바뀔 때마다(요청·취소·실패·시간 초과) 판을 올린다.
func (st *decideState) touchBumpLocked(t *decideTouch) int64 {
	st.touchVer++
	t.ver = st.touchVer
	return t.ver
}

// decideSetTouch: 결정 카드 Wait.touch를 바꾼다(Wait는 새 값으로 갈아 끼우고 화면을 깨운다).
// 상태는 st.mu 아래에서 정하고 화면 쓰기는 sess.mu 아래에서 하므로 두 쓰기의 순서가 뒤바뀔 수 있다(요청 직후 취소 보고 등).
// ver가 이미 쓴 판보다 크지 않으면 버려 카드가 옛 「기다림」으로 돌아가지 않게 한다(d.touchShown, sess.mu 아래).
func (s *Server) decideSetTouch(d *decision, t *DecideTouch, ver int64) {
	sess := s.get(d.sessID)
	if sess == nil {
		return
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if ver <= d.touchShown {
		return
	}
	d.touchShown = ver
	nw := *d.wait
	nw.Touch = t
	d.wait = &nw
	if sess.Wait != nil && sess.Wait.ReqID == d.ID {
		sess.Wait = &nw
		sess.wakeLocked()
	}
}

// decideTouchPost: POST /api/decide/{id}/touch — 이 Mac 화면만. 휴대폰·위성 경유(device:·access:)는 403, hook 토큰·MCP는 auth에서 401.
func (s *Server) decideTouchPost(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		writeJSONStatus(w, 403, map[string]any{"code": "touch-mac-only", "error": "Touch ID 창은 이 Mac 화면에서만 띄울 수 있습니다"})
		return
	}
	st := s.decideSt()
	id := r.PathValue("id")
	d := st.get(id)
	if d == nil {
		http.Error(w, "없거나 끝난 결정입니다", 404)
		return
	}
	if d.tooLong {
		writeJSONStatus(w, 409, map[string]any{"code": "too-long", "error": "명령이 너무 길어 허용할 수 없습니다"})
		return
	}
	if p := s.decidePaths(); p.Mac != "ok" { // 잠금 순서: decidePaths는 st.mu·③을 스스로 잡는다(여기서는 잡지 않은 채로)
		writeJSONStatus(w, 409, map[string]any{"code": "touch-no-path", "mac": p.Mac, "error": "지금은 Mac Touch ID로 허용할 수 없습니다(" + p.logText() + ")"})
		return
	}
	st.mu.Lock()
	if st.byID[id] != d { // 그사이 끝남
		st.mu.Unlock()
		http.Error(w, "없거나 끝난 결정입니다", 404)
		return
	}
	if d.touch.open() { // 같은 결정에 열린 요청은 하나만: 그대로 돌려준다
		t := d.touch.show()
		st.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "touch": t, "again": true})
		return
	}
	d.touch = &decideTouch{seq: st.nextTouchSeqLocked(), at: st.now()}
	ver := st.touchBumpLocked(d.touch)
	t := d.touch.show()
	st.touchWakeLocked()
	st.mu.Unlock()
	s.decideSetTouch(d, t, ver)
	s.audit.log("mac", "decide.touch", d.sessID, "seq="+strconv.FormatInt(t.Seq, 10))
	log.Printf("결정 관문 %s %s Mac 화면이 Touch ID 창을 요청", d.sessID, d.ID)
	writeJSON(w, map[string]any{"ok": true, "touch": t})
}

// touchOpenLocked: 열려 있고 아직 가져가지 않은(또는 after보다 새) 요청들. 가져간 것으로 표시한다.
func (st *decideState) touchOpenLocked(after int64) []map[string]any {
	out := []map[string]any{}
	for _, d := range st.byID {
		if d.touch.open() && d.touch.seq > after {
			if d.touch.picked.IsZero() {
				d.touch.picked = st.now()
			}
			out = append(out, map[string]any{"id": d.ID, "seq": d.touch.seq})
		}
	}
	return out
}

// decideTouchWait: GET /api/decide/touch/wait?after=<seq> — 메뉴바 앱 긴 대기. 열린 요청이 있으면 바로, 없으면 올 때까지(최대 25초).
// 메뉴바가 2초마다 읽는 pending에도 같은 요청(touch 칸)이 실리므로, 이 경로는 Touch ID까지의 시간을 1초 안쪽으로 줄이는 데만 쓴다.
func (s *Server) decideTouchWait(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac에서만 볼 수 있습니다", 403)
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	st := s.decideSt()
	limit := time.NewTimer(decideTouchLong)
	defer limit.Stop()
	for {
		st.mu.Lock()
		st.barAt = st.now() // 긴 대기도 메뉴바가 살아 있다는 표시
		items := st.touchOpenLocked(after)
		ch := st.touchChLocked()
		st.mu.Unlock()
		if len(items) > 0 {
			writeJSON(w, map[string]any{"items": items})
			return
		}
		select {
		case <-ch:
		case <-limit.C:
			writeJSON(w, map[string]any{"items": items})
			return
		case <-r.Context().Done():
			return
		}
	}
}

// decideTouchEnd: POST /api/decide/{id}/touch/end {seq, why: cancel|fail} — 메뉴바 앱이 Touch ID 취소·실패를 알린다(다시 누를 수 있게).
// 허용은 이 경로로 알리지 않는다(서명 길이 결정을 끝낸다).
func (s *Server) decideTouchEnd(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac에서만 할 수 있습니다", 403)
		return
	}
	var in struct {
		Seq int64  `json:"seq"`
		Why string `json:"why"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || (in.Why != "cancel" && in.Why != "fail") {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	st := s.decideSt()
	id := r.PathValue("id")
	st.mu.Lock()
	d := st.byID[id]
	if d == nil {
		st.mu.Unlock()
		http.Error(w, "없거나 끝난 결정입니다", 404)
		return
	}
	if !d.touch.open() || d.touch.seq != in.Seq { // 옛 요청의 보고는 버린다(새로 누른 요청을 닫지 않게)
		st.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "stale": true})
		return
	}
	d.touch.why = in.Why
	ver := st.touchBumpLocked(d.touch)
	t := d.touch.show()
	st.mu.Unlock()
	s.decideSetTouch(d, t, ver)
	s.audit.log("mac", "decide.touch-end", d.sessID, in.Why)
	writeJSON(w, map[string]bool{"ok": true})
}

// decideTouchExpire: 붙잡은 동안 다시 재기(decidePathsEvery)마다. 가져가지 않았거나 답이 없는 요청을 시간 초과로 닫는다.
func (s *Server) decideTouchExpire(d *decision) {
	st := s.decideSt()
	st.mu.Lock()
	t := d.touch
	if !t.open() {
		st.mu.Unlock()
		return
	}
	now := st.now()
	if (t.picked.IsZero() && now.Sub(t.at) > decideTouchPick) || now.Sub(t.at) > decideTouchTTL {
		t.why = "timeout"
		ver := st.touchBumpLocked(t)
		show := t.show()
		st.mu.Unlock()
		s.decideSetTouch(d, show, ver)
		return
	}
	st.mu.Unlock()
}
