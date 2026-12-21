package main

// 휴대폰 입력 관문(1.3.0 ⑦ B, 설계 문서).
// 프로젝트별 PhoneGate(전역 설정 없음). 자료 경계를 켜면 함께 켜지고(projects.go SetBoundary), 켜기는 누구나,
// 끄기는 신청 → 휴대폰 관문 통과·Mac Touch ID 서명·(둘 다 없을 때만) 10분 기다림 가운데 하나로 효력(decide.go).
// 켜진 프로젝트 세션에 Mac 화면·hook이 아닌 쪽이 글을 넣거나(input) 허용 답하기(answer)를 하면 ③ 관문 유지(15분, 그 기기·그 연결·그 종류)를 본다.

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// SetPhoneGate: 프로젝트의 휴대폰 입력 관문을 켜고 끈다(끄기는 decide.go가 효력을 넣을 때만 부른다).
func (r *Registry) SetPhoneGate(id string, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	if p == nil {
		return fmt.Errorf("없는 프로젝트입니다: %s", id)
	}
	p.PhoneGate = on
	return r.save()
}

// PhoneGate: 그 프로젝트에 휴대폰 입력 관문이 켜져 있는가. 없는 프로젝트·빈 id는 꺼짐.
func (r *Registry) PhoneGate(id string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.find(id)
	return p != nil && p.PhoneGate
}

// Name: 프로젝트 이름(없으면 id).
func (r *Registry) Name(id string) string {
	if r == nil {
		return id
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.find(id); p != nil && p.Name != "" {
		return p.Name
	}
	return id
}

// setPhoneGate: on=true는 Mac·짝 기기 누구나 바로. on=false는 신청(Mac 화면만), 효력은 decide.go.
// Mac Touch ID 키가 있으면 {nonce, sig}로 바로 끌 수 있다(서명 메시지: macSigMsg("pg:"+id, nonce, sha256("phonegate-off\n"+id))).
func (s *Server) setPhoneGate(w http.ResponseWriter, r *http.Request) {
	a := actorOf(r)
	if a != "mac" && !strings.HasPrefix(a, "device:") {
		http.Error(w, "짝 맺은 기기나 이 Mac에서만 바꿀 수 있습니다", 403)
		return
	}
	var in struct {
		On         bool
		Nonce, Sig string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	pid := r.PathValue("id")
	if in.On {
		if err := s.projects.SetPhoneGate(pid, true); err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		// 켜면 남은 끄기 신청은 지운다
		st := s.decideSt()
		st.mu.Lock()
		delete(st.f.Reqs, "phonegate-off:"+pid)
		_ = st.saveLocked()
		st.mu.Unlock()
		s.audit.log(a, "phonegate-on", pid, "")
		writeJSON(w, map[string]any{"ok": true, "on": true})
		return
	}
	if a != "mac" {
		writeJSONStatus(w, 403, map[string]string{"code": "phonegate-mac-only", "error": "끄기는 이 Mac 화면에서만 신청할 수 있습니다"})
		return
	}
	if !s.projects.PhoneGate(pid) {
		writeJSON(w, map[string]any{"ok": true, "on": false})
		return
	}
	st := s.decideSt()
	st.mu.Lock()
	if in.Sig != "" { // Mac Touch ID 서명: 바로 효력
		h := pgOffHash(pid)
		ok, fails := st.macSigOKLocked("pg:"+pid, in.Nonce, macSigMsg("pg:"+pid, in.Nonce, h), in.Sig)
		st.mu.Unlock()
		if !ok {
			s.macBad("pg:"+pid, fails)
			http.Error(w, "Touch ID 서명이 맞지 않습니다", 403)
			return
		}
		if err := s.projects.SetPhoneGate(pid, false); err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		s.audit.log("mac-se", "phonegate-off", pid, "")
		s.notifyOwner("휴대폰 입력 본인 확인 꺼짐", s.projects.Name(pid))
		writeJSON(w, map[string]any{"ok": true, "on": false})
		return
	}
	key := "phonegate-off:" + pid
	q := st.f.Reqs[key]
	if q == nil {
		q = &decideReq{Kind: "phonegate-off", ID: pid, At: st.now(), By: "mac"}
		if !st.phoneEverLocked(s) && st.f.MacKey == nil {
			q.Until = q.At.Add(decideMacWait)
		}
		st.f.Reqs[key] = q
		if err := st.saveLocked(); err != nil {
			delete(st.f.Reqs, key)
			st.mu.Unlock()
			http.Error(w, "저장하지 못했습니다", 500)
			return
		}
	}
	var nonce string
	if st.f.MacKey != nil {
		nonce = st.nonceLocked("pg:" + pid)
	}
	until := q.Until
	phone := st.phoneEverLocked(s) && decideEnrolled(s) // 지금 휴대폰 관문으로 끌 수 있는가(화면 안내용)
	st.mu.Unlock()
	s.audit.log("mac", "phonegate-off-req", pid, map[bool]string{true: "phone-or-mac", false: "wait-10m"}[until.IsZero()])
	s.notifyOwner("휴대폰 입력 본인 확인 끄기 신청", s.projects.Name(pid)+" — 내가 한 일이 아니면 취소하세요")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"state": "pending", "until": until, "ref": key, "nonce": nonce, "hash": pgOffHash(pid), "phone": phone, "macKey": nonce != ""})
}

func pgOffHash(pid string) string {
	return hex.EncodeToString(sha256Sum([]byte("phonegate-off\n" + pid)))
}

// cancelPhoneGateOff: 끄기 신청 취소(누구나: 세게 하는 쪽).
func (s *Server) cancelPhoneGateOff(w http.ResponseWriter, r *http.Request) {
	a := actorOf(r)
	if a != "mac" && !strings.HasPrefix(a, "device:") {
		http.Error(w, "취소할 수 없는 요청입니다", 403)
		return
	}
	st := s.decideSt()
	st.mu.Lock()
	_, had := st.f.Reqs["phonegate-off:"+r.PathValue("id")]
	delete(st.f.Reqs, "phonegate-off:"+r.PathValue("id"))
	err := st.saveLocked()
	st.mu.Unlock()
	if err != nil {
		http.Error(w, "저장하지 못했습니다", 500)
		return
	}
	if had {
		s.audit.log(a, "phonegate-off-cancel", r.PathValue("id"), "")
	}
	writeJSON(w, map[string]any{"ok": true, "cancelled": had})
}

// phoneGateErr: 그 요청이 그 세션에 kind(input|answer)를 해도 되는가. nil이면 된다.
// Mac 화면·hook(세션 자신)·관문이 꺼진 프로젝트는 관문 밖. 그 밖(짝 휴대폰·Cloudflare 로그인·경유)은 ③ gatePass.
func (s *Server) phoneGateErr(r *http.Request, sess *Session, kind string) error {
	a := actorOf(r)
	if a == "mac" || a == "hook" || sess == nil {
		return nil
	}
	s.applyDueReqs()
	if sess.kind() == easyKind { // 이지 비서 세션의 입력·답하기는 이지 말하기와 같은 판정(관문 켠 프로젝트가 하나라도 있으면, ref easy, easy.go)
		sess = s.easyGateSess()
	}
	if !s.projects.PhoneGate(sess.Project) {
		return nil
	}
	return decideGatePass(s, r, kind, []byte(kind+"\n"+sess.ID))
}

// phoneGateCode: 관문 오류를 화면이 쓰는 code로.
func phoneGateCode(err error) string {
	switch {
	case errors.Is(err, errGateOff):
		return "gate-none"
	case errors.Is(err, errGateLocked):
		return "gate-locked"
	}
	return "gate-required"
}

// phoneGateOK: HTTP 처리기 앞에서 부른다. 막히면 403 {code, kind, ref}를 쓰고 false.
func (s *Server) phoneGateOK(w http.ResponseWriter, r *http.Request, sess *Session, kind string) bool {
	err := s.phoneGateErr(r, sess, kind)
	if err == nil {
		return true
	}
	s.audit.log(actorOf(r), "phonegate-block", sess.ID, kind+" "+phoneGateCode(err))
	writeJSONStatus(w, 403, map[string]string{"code": phoneGateCode(err), "kind": kind, "ref": gateRef(sess), "error": "휴대폰 입력 본인 확인이 필요합니다"})
	return false
}

// decidePendingOK: 결정이 대기 중이면 409 decide-pending을 쓰고 false(입력·답하기 앞에서, 알리려고. 실제 막기는 Session.write).
func decidePendingOK(w http.ResponseWriter, sess *Session) bool {
	if sess == nil || sess.decideHold.Load() == nil {
		return true
	}
	writeJSONStatus(w, http.StatusConflict, map[string]string{"code": "decide-pending", "error": errDecidePending.Error()})
	return false
}

// rtc 원시 입력(in·take): HTTP 응답이 없으니 막히면 {t:"gate",op:"need",kind,ref,s} 프레임을 세션마다 5초에 한 번 보낸다.
var phoneNeedMu sync.Mutex
var phoneNeedAt = map[string]time.Time{}

func (c *rtcConn) phoneGateIn(sess *Session, kind string, via *viaTag) bool {
	req, _ := http.NewRequest("POST", "/rtc/"+kind, nil)
	ctx := context.WithValue(req.Context(), rtcAuthKey{}, c.device)
	ctx = context.WithValue(ctx, rtcPQKey{}, c.pq.Load() != nil)
	if via != nil {
		ctx = context.WithValue(ctx, viaCtxKey{}, via)
	}
	req = req.WithContext(ctx)
	err := c.r.s.phoneGateErr(req, sess, kind)
	if err == nil {
		return true
	}
	k := c.device + "/" + sess.ID + "/" + kind
	phoneNeedMu.Lock()
	send := time.Since(phoneNeedAt[k]) > 5*time.Second
	if send {
		phoneNeedAt[k] = time.Now()
	}
	phoneNeedMu.Unlock()
	if send {
		c.r.s.audit.log("device:"+c.device, "phonegate-block", sess.ID, kind+" "+phoneGateCode(err))
		c.sendJSON(map[string]any{"t": "gate", "op": "need", "kind": kind, "ref": gateRef(sess), "s": sess.ID, "code": phoneGateCode(err)})
	}
	return false
}

// pgOffList: 메뉴바가 보는 끄기 신청 목록(Mac 화면만). nonce는 Mac 키가 있을 때만.
func (s *Server) pgOffList(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac에서만 볼 수 있습니다", 403)
		return
	}
	s.applyDueReqs()
	st := s.decideSt()
	st.mu.Lock()
	var ids []string
	for _, q := range st.f.Reqs {
		if q.Kind == "phonegate-off" {
			ids = append(ids, q.ID)
		}
	}
	sort.Strings(ids)
	out := []map[string]any{}
	for _, pid := range ids {
		q := st.f.Reqs["phonegate-off:"+pid]
		e := map[string]any{"project": pid, "hash": pgOffHash(pid), "nonce": ""}
		if st.f.MacKey != nil && !st.bad {
			e["nonce"] = st.nonceLocked("pg:" + pid)
		}
		if !q.Until.IsZero() {
			e["until"] = q.Until
		}
		out = append(out, e)
	}
	st.mu.Unlock()
	for _, e := range out { // 이름은 잠금 밖에서(projects 잠금과 엮지 않게)
		e["name"] = s.projects.Name(e["project"].(string))
	}
	writeJSON(w, out)
}

// decideReqList: 대기 중인 신청(phonegate-off·mackey) 목록. 휴대폰이 보고 본인 확인 뒤 승인하거나 취소한다(nonce·hash 없음).
func (s *Server) decideReqList(w http.ResponseWriter, r *http.Request) {
	a := actorOf(r)
	if a != "mac" && !strings.HasPrefix(a, "device:") {
		http.Error(w, "볼 수 없는 요청입니다", 403)
		return
	}
	s.applyDueReqs()
	st := s.decideSt()
	st.mu.Lock()
	var out []map[string]any
	for k, q := range st.f.Reqs {
		e := map[string]any{"ref": k, "kind": q.Kind, "at": q.At, "id": q.ID}
		if !q.Until.IsZero() {
			e["until"] = q.Until
		}
		out = append(out, e)
	}
	st.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i]["ref"].(string) < out[j]["ref"].(string) })
	for _, e := range out {
		id := e["id"].(string)
		e["mac"] = macName() // 신청한 Mac(이 서버가 도는 Mac)
		if e["kind"] == "phonegate-off" {
			e["name"] = s.projects.Name(id)
		} else {
			e["name"] = id[:min(12, len(id))]
			e["fp"] = id[:min(16, len(id))] // 등록하려는 Mac 키 지문 앞 16자
		}
		delete(e, "id")
	}
	if out == nil {
		out = []map[string]any{}
	}
	writeJSON(w, out)
}

// gateRef: 휴대폰 확인 묶음(ref). 이지 비서 세션은 번호가 바뀌어도 같은 「easy」(phoneGateErr가 easyGateSess로 판정, easy.go).
func gateRef(sess *Session) string {
	if sess.kind() == easyKind {
		return "easy"
	}
	return sess.ID
}
