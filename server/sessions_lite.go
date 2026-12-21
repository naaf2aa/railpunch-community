package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"
)

// 휴대폰 세션 목록 줄이기(1.2.1, 설계 문서).
//
// GET /api/sessions?lite=1&v=<지난 판>: 화면이 읽지 않는 칸을 뺀 모양. 늘 {v,sessions}(판이 같으면 {same:true,v}).
//   - meta: liteMetaKeys만 남긴다(웹이 저장한 티켓 전체 사본 중 pending·links·outputs 같은 낡은 사본을 뺀다)
//   - prompt: meta.text가 문자열이면 뺀다(웹 toTicket·iOS title 모두 meta.text를 먼저 본다)
//   - pending: 메시지함 기록이 있는 대기 메시지 본문은 200자 미리보기 + textCut(전체는 GET /api/messages/{id}, R-13 5차 감사 ⑥)
//   - lastOutput·outBytes: 끝나지 않은(exited도 ended도 아닌) 세션은 뺀다(화면은 끝난 세션의 doneAt에만 쓴다). 출력만 나와서는 판이 바뀌지 않게
// v는 lite 바이트로 잰다. lite 없는 모양(전체·?v=)은 예전과 바이트까지 같다.

// liteMetaKeys: 화면이 세션 meta에서 읽는 키.
// 웹 live.ts toTicket 19키(handoffShown이 읽는 text·handoffReq 포함) + rtc.ts 세션 고르기의 id.
// iOS Models.swift Meta 9키(text, request, projectId, agent, planId, planSide, parentId, reopenOf, permission)는 모두 이 안에 든다.
var liteMetaKeys = map[string]bool{
	"projectId": true, "text": true, "request": true, "createdAt": true, "agent": true, "permission": true,
	"attachments": true, "route": true, "dispatched": true, "dispatch": true, "tierMark": true,
	"handoffFrom": true, "handoffReq": true, "why": true, "parentId": true, "reopenOf": true, "reopenAncestors": true,
	"group": true, "planId": true, "planSide": true,
	"id": true,
}

// encodeSessions는 목록을 JSON 배열로 만든다. lite가 아니면 json.Marshal(out)과 같은 바이트.
func encodeSessions(out []Session, lite bool) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i := range out {
		if i > 0 {
			buf.WriteByte(',')
		}
		b, err := json.Marshal(&out[i])
		if err != nil {
			return nil, err
		}
		if lite {
			if b, err = liteSession(&out[i], b); err != nil {
				return nil, err
			}
		}
		buf.Write(b)
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// liteSession은 세션 하나의 전체 JSON(full)에서 lite 모양을 만든다. 키 순서는 이름순(판이 늘 같게).
func liteSession(x *Session, full []byte) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(full, &m); err != nil {
		return nil, err
	}
	if meta, hasText, ok := liteMeta(x.Meta); ok {
		m["meta"] = meta
		if hasText {
			delete(m, "prompt")
		}
	}
	if raw, ok := m["pending"]; ok {
		if b, changed := litePending(raw); changed {
			m["pending"] = b
		}
	}
	if !x.Exited && !x.Ended { // 웹은 exited || ended면 doneAt에 lastOutput을 쓴다(live.ts stateToPatch)
		delete(m, "lastOutput")
		delete(m, "outBytes")
	}
	return json.Marshal(m)
}

// liteMeta는 meta 객체에서 liteMetaKeys만 남긴다. hasText: text가 JSON 문자열(빈 글자 포함)인가.
// ok=false: meta가 없거나 객체가 아니다(그대로 둔다).
func liteMeta(raw json.RawMessage) (out json.RawMessage, hasText, ok bool) {
	if len(raw) == 0 {
		return nil, false, false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, false, false
	}
	for k := range m {
		if !liteMetaKeys[k] {
			delete(m, k)
		}
	}
	if t, has := m["text"]; has {
		t = bytes.TrimSpace(t)
		hasText = len(t) > 0 && t[0] == '"'
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, false, false
	}
	return b, hasText, true
}

// ---------- 큰 목록 로그(필드별 바이트, 내용 없이 합계만) ----------

const sessListLogMin = 64 << 10 // 이보다 큰 목록을 보낼 때만

var (
	sessListLogEvery = time.Minute // 같은 요청자(기기)마다 이 간격에 한 줄
	sessListLogf     = log.Printf
	sessListGate     = &listLogGate{last: map[string]time.Time{}}
)

type listLogGate struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// ok: key가 sessListLogEvery 안에 남긴 적이 없으면 true(남긴 것으로 적는다). 표는 64개를 넘지 않게 지난 것을 지운다.
func (g *listLogGate) ok(key string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if t, has := g.last[key]; has && now.Sub(t) < sessListLogEvery {
		return false
	}
	if len(g.last) >= 64 {
		for k, t := range g.last {
			if now.Sub(t) >= sessListLogEvery {
				delete(g.last, k)
			}
		}
		if len(g.last) >= 64 {
			g.last = map[string]time.Time{}
		}
	}
	g.last[key] = now
	return true
}

// logSessionList는 sent바이트 목록을 보낼 때(64KB 넘음) 필드별 바이트 합계를 남긴다.
// prompt·meta·pending은 전체 모양 기준 어림(JSON 값 길이), 나머지 = 전체 - 셋. 글 내용·주소·토큰은 남기지 않는다.
func logSessionList(r *http.Request, out []Session, sent int, lite bool) {
	if sent <= sessListLogMin || !sessListGate.ok(actorOf(r), time.Now()) {
		return
	}
	var ended, full, prompt, meta, pending int
	for i := range out {
		x := &out[i]
		if x.Exited || x.Ended {
			ended++
		}
		if b, err := json.Marshal(x); err == nil {
			full += len(b)
		}
		if b, err := json.Marshal(x.Prompt); err == nil {
			prompt += len(b)
		}
		meta += len(x.Meta)
		if len(x.Pending) > 0 {
			if b, err := json.Marshal(x.Pending); err == nil {
				pending += len(b)
			}
		}
	}
	rest := full - prompt - meta - pending
	sessListLogf("세션 목록 %s: %dKB 보냄(lite %v) · 세션 %d개(끝남 %d) · 전체 모양 %dKB 중 prompt %dKB · meta %dKB · pending %dKB · 나머지 %dKB",
		actorOf(r), sent>>10, lite, len(out), ended, full>>10, prompt>>10, meta>>10, pending>>10, rest>>10)
}

// litePendingCut: lite 목록의 대기 메시지 본문 미리보기 글자 수. 결과는 개수 한도가 없어 본문 전체를 실으면 목록이 수십 MB가 된다(R-13 5차 감사 ⑥).
const litePendingCut = 200

// litePending: 메시지함에 기록이 있는 대기 메시지(사람이 직접 친 입력이 아닌 것)의 본문을 미리보기로 자르고 textCut을 붙인다.
// 전체 본문은 GET /api/messages/{id}. 사람 입력은 기록이 없고 대기 한도(10개)가 있어 그대로 둔다.
func litePending(raw json.RawMessage) (json.RawMessage, bool) {
	var list []PendingMsg
	if err := json.Unmarshal(raw, &list); err != nil {
		return raw, false
	}
	changed := false
	for i := range list {
		if p := &list[i]; !p.Human && len([]rune(p.Text)) > litePendingCut {
			p.Text, p.TextCut, changed = string([]rune(p.Text)[:litePendingCut])+"…", true, true
		}
	}
	if !changed {
		return raw, false
	}
	b, err := json.Marshal(list)
	if err != nil {
		return raw, false
	}
	return b, true
}
