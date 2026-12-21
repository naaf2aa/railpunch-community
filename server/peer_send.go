package main

// 다른 Mac 세션에 보내기(1.2.0 ⑧, 설계 문서, 개발총괄 12/9 승인).
//   - 한 방향만: 주인 Mac → 일꾼 Mac 세션. 일꾼 → 주인, 일꾼끼리는 안 된다(일꾼은 주인을 다룰 수 없다).
//   - 사람(주인 Mac 화면): POST /api/macs/{id}/sessions/{sid}/message {text} → 일꾼 /api/sessions/{sid}/input 그대로(바로 넣음, 창이 떠 있으면 줄).
//   - 세션(hook·MCP railpunch_send "M2·R-03"): 일꾼 POST /api/peer/sessions/{id}/message {short, from, text} → 늘 확인 대기.
//     받는 Mac의 자동 전달 설정을 타지 않고 deliverNow를 부르지 않는다. 사람이 그 Mac 화면(또는 주인 화면 프록시)에서 「보내기」.
//   - 등급 자료를 본 세션(Seen)은 다른 Mac에 보내지 못한다. 등급 이름표는 Mac마다 달라 넘겨도 받는 쪽이 이어받을 수 없어서.
//   - railpunch_sessions에는 일꾼 세션의 번호·상태·에이전트 종류만 싣는다(요청문·출력·경로 없음: 일꾼 내용을 읽는 길이 되지 않게).
// 문구는 DESIGN.md 「다른 Mac 세션에 보내기」, 웹은 code로 i18n 글을 고른다.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const peerMsgMax = 4000   // 글자 수(넘으면 자르지 않고 거절)
const peerMsgPerMin = 30  // 다루는 Mac 링크 하나가 1분에 보낼 수 있는 글
const peerPendingMax = 10 // 세션 하나에 걸어 둘 수 있는 확인 대기(로컬과 같음)

// peerRate: 다루는 Mac 기기 → 최근 1분 동안 보낸 때.
var peerRate = struct {
	mu sync.Mutex
	m  map[string][]time.Time
}{m: map[string][]time.Time{}}

func peerRateOK(dev string, now time.Time) bool {
	peerRate.mu.Lock()
	defer peerRate.mu.Unlock()
	keep := peerRate.m[dev][:0]
	for _, t := range peerRate.m[dev] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= peerMsgPerMin {
		peerRate.m[dev] = keep
		return false
	}
	peerRate.m[dev] = append(keep, now)
	return true
}

// findSession: 세션 id나 티켓 번호로 찾는다.
func (s *Server) findSession(key string) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.sessions {
		sn := x.snapshot()
		if id, _ := ticketOf(&sn); !sn.Ended && !sn.Exited && (id == key || x.ID == key) {
			return x
		}
	}
	return nil
}

// POST /api/peer/sessions/{id}/message {short, from, text}: 일꾼 쪽. 주인 Mac 세션이 보낸 글을 확인 대기로 건다.
func (r *RTC) peerSessionMessage(w http.ResponseWriter, req *http.Request) {
	actor := actorOf(req)
	dev, ok := strings.CutPrefix(actor, "device:")
	if !ok || r.kindOf(dev) != "mac" {
		rtcErr(w, req, 403, "peer-only", "이 일은 주인 Mac에서만 할 수 있습니다.")
		return
	}
	var in struct{ Short, From, Text string }
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10)).Decode(&in) != nil || !shortRe.MatchString(in.Short) || !sessionIDOK(in.From) || strings.TrimSpace(in.Text) == "" {
		rtcErr(w, req, 400, "bad", "요청 형식이 올바르지 않습니다")
		return
	}
	if utf8.RuneCountInString(in.Text) > peerMsgMax {
		rtcErr(w, req, 413, "too-long", "글이 너무 깁니다(4000자까지). 줄여서 보내 주세요.")
		return
	}
	if !peerRateOK(dev, time.Now()) {
		rtcErr(w, req, 429, "too-many", "그 Mac에 너무 자주 보냈습니다. 잠시 뒤 다시 보내 주세요.")
		return
	}
	s := r.s
	target := s.findSession(req.PathValue("id"))
	if target == nil || target.snapshot().Exited {
		rtcErr(w, req, 404, "no-session", "그 세션이 없거나 끝났습니다")
		return
	}
	tsn := target.snapshot()
	toID, _ := ticketOf(&tsn)
	if shellKinds[tsn.Agent] || tsn.Agent == sshAgentKind { // 원격 SSH 세션도(1.3.0 ①)
		rtcErr(w, req, 409, "shell", "세션은 그 Mac의 셸에 보낼 수 없습니다. 사람이 화면에서 보내 주세요.")
		return
	}
	from := strings.ToUpper(in.Short) + "·" + in.From // 머리글자는 주인이 정한 이 Mac 짧은 이름. 받는 쪽 화면에서 「M1」 칩 + 세션 번호
	msg := PendingMsg{ID: randHex(4), From: from, PeerMac: strings.ToUpper(in.Short), PeerFrom: in.From, Text: cleanPaste(in.Text), At: time.Now(), ToOrigin: originKey(target)}
	target.mu.Lock()
	if target.handoffPending {
		target.mu.Unlock()
		rtcErr(w, req, 409, "handoff", errHandoff.Error())
		return
	}
	if target.shelving || target.Ended || target.Exited {
		target.mu.Unlock()
		rtcErr(w, req, 409, "ended", "끝난 세션입니다")
		return
	}
	if normal, _ := target.pendingCountsLocked(); normal >= peerPendingMax {
		target.mu.Unlock()
		rtcErr(w, req, 429, "full", "그 세션에 확인을 기다리는 글이 10개 찼습니다. 그 Mac에서 보내거나 지운 뒤 다시 보내 주세요.")
		return
	}
	target.Pending = append(target.Pending, msg) // 자동 전달 없음: deliverNow를 부르지 않는다
	notify := target.notify
	target.mu.Unlock()
	s.msgs.add(Msg{ID: msg.ID, Project: tsn.Project, From: from, To: toID, ToSession: target.ID, ToOrigin: msg.ToOrigin, Text: msg.Text, At: msg.At, PeerMac: msg.PeerMac, PeerFrom: msg.PeerFrom})
	if notify != nil {
		go notify("메시지 확인 필요", fmt.Sprintf("%s에서 %s에 보내려 합니다: %s", from, toID, clip(msg.Text, 80)))
	}
	s.audit.log(actor, "send-peer", target.ID, msg.Text)
	log.Printf("다른 Mac 세션 메시지 %s → %s (사람 확인 대기)", from, toID)
	writeJSON(w, map[string]any{"ok": true, "to": toID, "id": msg.ID})
}

// POST /api/macs/{id}/sessions/{sid}/message {text}: 주인 쪽, 이 Mac 화면의 사람이 일꾼 세션에 보낸다.
// 일꾼의 /input을 그대로 부른다(그 Mac에서 사람이 친 것과 같음: 바로 넣고, 권한 창이 떠 있으면 줄에 둠).
func (h *macHub) sessionMessage(w http.ResponseWriter, r *http.Request) {
	via, _, ok := h.phoneGate(w, r) // 휴대폰은 viaMacs를 켠 것만, 사람으로 바로(⑦ 11절)
	if !ok {
		return
	}
	sid := r.PathValue("sid")
	if !sessionIDOK(sid) { // 세션 id 규칙 한 곳(session_id.go)
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	var in struct{ Text string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in) != nil || strings.TrimSpace(in.Text) == "" {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if utf8.RuneCountInString(in.Text) > peerMsgMax {
		rtcErr(w, r, 413, "too-long", "글이 너무 깁니다(4000자까지). 줄여서 보내 주세요.")
		return
	}
	l := h.onlineLink(w, r)
	if l == nil {
		return
	}
	body, _ := json.Marshal(map[string]string{"text": in.Text})
	res, err := l.callVia(r.Context(), "POST", "/api/sessions/"+url.PathEscape(sid)+"/input", body, langOf(r), via)
	if err != nil {
		rtcErr(w, r, 503, "offline", "그 Mac 연결이 끊겨 보내지 못했습니다. 다시 연결된 뒤 보내 주세요.")
		return
	}
	h.s.audit.log(actorOf(r), "send-peer-human", l.id+"/"+sid, in.Text)
	writeRaw(w, res)
}

// sendOtherMac: railpunch_send의 다른 Mac 갈래(주인 쪽). to는 「M2·R-03」 꼴(otherMacTicket이 참).
func (s *Server) sendOtherMac(me *Session, myID, to, text string) (string, bool) {
	if s.macs == nil || s.rtc == nil {
		return to + "은 다른 Mac의 세션인데, 이 Mac에는 여러 Mac이 켜져 있지 않습니다.", true
	}
	if s.rtc.hasMacDevice() {
		return "이 Mac은 다른 Mac이 다루는 일꾼이라 주인 Mac 세션에는 보낼 수 없습니다.", true
	}
	if len(me.snapshot().Seen) > 0 {
		return "등급 자료를 본 세션은 다른 Mac 세션에 보낼 수 없습니다. 사람이 화면에서 보내 주세요.", true
	}
	pre, rest := splitMacTicket(to)
	var rec workerRec
	found := false
	s.macs.mu.Lock()
	for _, x := range s.macs.recs {
		if strings.EqualFold(x.Short, pre) {
			rec, found = x, true
		}
	}
	s.macs.mu.Unlock()
	if !found {
		return pre + "라는 Mac이 없습니다. railpunch_sessions로 목록을 보세요.", true
	}
	if rec.Revoked {
		return pre + " Mac은 연결이 끊겼습니다(다시 짝을 맺어야 함).", true
	}
	if utf8.RuneCountInString(text) > peerMsgMax {
		return "글이 너무 깁니다(4000자까지). 줄여서 보내 주세요.", true
	}
	l := s.macs.link(rec.ID)
	if l == nil {
		return "그 Mac 연결이 끊겨 보내지 못했습니다. 다시 연결된 뒤 보내 주세요.", true
	}
	body, _ := json.Marshal(map[string]string{"short": s.gitShort(), "from": myID, "text": text})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res, err := l.call(ctx, "POST", "/api/peer/sessions/"+url.PathEscape(rest)+"/message", body, "ko")
	if err != nil {
		return "그 Mac 연결이 끊겨 보내지 못했습니다. 다시 연결된 뒤 보내 주세요.", true
	}
	if res.Status != 200 {
		var e struct{ Error string }
		if json.Unmarshal(res.Body, &e) == nil && e.Error != "" {
			return to + ": " + e.Error, true
		}
		var plain string
		if json.Unmarshal(res.Body, &plain) == nil && plain != "" {
			return to + ": " + strings.TrimSpace(plain), true
		}
		return fmt.Sprintf("%s에 보내지 못했습니다(%d).", to, res.Status), true
	}
	s.audit.log("hook:"+me.ID, "send-peer-request", rec.ID+"/"+rest, text)
	log.Printf("다른 Mac 세션 메시지 요청 %s → %s (그 Mac 사람 확인 대기)", myID, to)
	return to + " 세션에 걸어 두었습니다. 그 Mac에서 사람이 「보내기」를 눌러야 들어갑니다.", false
}

// splitMacTicket: 「M2·R-03」 → M2, R-03(otherMacTicket과 같은 구분자).
func splitMacTicket(to string) (string, string) {
	for _, sep := range []string{"·", " ", ":"} {
		if pre, rest, ok := strings.Cut(to, sep); ok && shortRe.MatchString(pre) && rest != "" {
			return pre, strings.TrimSpace(rest)
		}
	}
	return "", to
}

// otherMacSessionLines: railpunch_sessions에 붙일 일꾼 세션 줄. 마지막으로 받은 목록에서 번호·상태·에이전트 종류만.
func (s *Server) otherMacSessionLines() string {
	if s.macs == nil {
		return ""
	}
	var b strings.Builder
	s.macs.mu.Lock()
	defer s.macs.mu.Unlock()
	for _, rec := range s.macs.recs {
		if rec.Revoked {
			continue
		}
		var list []struct {
			ID     string          `json:"id"`
			Agent  string          `json:"agent"`
			State  string          `json:"state"`
			Exited bool            `json:"exited"`
			Meta   json.RawMessage `json:"meta"`
		}
		_ = json.Unmarshal(sessionsOf(s.macs.lists[rec.ID]), &list)
		for _, x := range list {
			if x.Exited {
				continue
			}
			sn := Session{ID: x.ID, Meta: x.Meta}
			id, _ := ticketOf(&sn)
			st := map[string]string{"working": "일하는 중", "waiting": "사람 답 기다림", "idle": "쉬는 중", "": "셸"}[x.State]
			kind := x.Agent
			if shellKinds[x.Agent] {
				kind, st = "셸(보낼 수 없음)", "셸"
			}
			fmt.Fprintf(&b, "- %s·%s · 다른 Mac(%s) · %s · %s\n", rec.Short, id, rec.Name, kind, st)
		}
	}
	return b.String()
}
