package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// ③ 관문은 시험에서 「Mac만 통과, 휴대폰 등록 없음, 약하게 한 적 없음」으로 둔다.
func gateDefaults(t *testing.T) {
	gp, en, wk, ev := decideGatePass, decideEnrolled, decideWeakenedAt, decideEver
	decideGatePass = func(_ *Server, r *http.Request, kind string, action []byte) error {
		if actorOf(r) == "mac" {
			return nil
		}
		return errGateRequired
	}
	decideEnrolled = func(*Server) bool { return false }
	decideWeakenedAt = func(*Server) time.Time { return time.Time{} }
	decideEver = func(*Server) bool { return false }
	t.Cleanup(func() { decideGatePass, decideEnrolled, decideWeakenedAt, decideEver = gp, en, wk, ev })
}

func setEnrolled(t *testing.T, on bool) {
	decideEnrolled = func(*Server) bool { return on }
}

func newDecideServer(t *testing.T) (*Server, *Session, *fakeTerm) {
	t.Helper()
	gateDefaults(t)
	s, _, to, ft, dir := newMsgServer(t)
	s.state = dir
	to.hookToken = "tok"
	to.Dir = dir
	return s, to, ft
}

// hookPost는 결정 훅을 보낸다. 응답은 채널로(훅은 기다린다).
func hookPost(s *Server, sess *Session, ctx context.Context, body string) chan *httptest.ResponseRecorder {
	out := make(chan *httptest.ResponseRecorder, 1)
	r := httptest.NewRequest("POST", "/api/hook/"+sess.ID+"?decide=1", strings.NewReader(body))
	r.SetPathValue("id", sess.ID)
	r.Header.Set("Authorization", "Bearer "+sess.hookToken)
	r = r.WithContext(ctx)
	go func() {
		w := httptest.NewRecorder()
		s.hook(w, r)
		out <- w
	}()
	return out
}

func waitDecision(t *testing.T, sess *Session) *decision {
	t.Helper()
	for i := 0; i < 200; i++ {
		if d := sess.decideHold.Load(); d != nil {
			return d
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("결정이 생기지 않음")
	return nil
}

func macReq(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	return r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
}

func devReq(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	return r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "phone1"))
}

const rmHook = `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"rm -rf build"},"tool_use_id":"tu1"}`

func TestDecideNoHitIsEmpty(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	w := <-hookPost(s, sess, context.Background(), `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"a"}`)
	if w.Code != 200 || w.Body.Len() != 0 {
		t.Fatalf("안 걸린 호출은 빈 200이어야 함: %d %q", w.Code, w.Body.String())
	}
	if sess.GateState != "ok" {
		t.Fatalf("결정 훅을 받으면 ok: %q", sess.GateState)
	}
}

// 붙잡은 동안 쓰기는 Esc·Ctrl-C 한 바이트만, /input·answer는 409, 거부는 deny JSON, 끝나면 풀림.
func TestDecideHoldBlocksInputAndDeny(t *testing.T) {
	s, sess, ft := newDecideServer(t)
	resp := hookPost(s, sess, context.Background(), rmHook)
	d := waitDecision(t, sess)
	if sess.snapshot().Wait == nil || sess.snapshot().Wait.Kind != "decide" || sess.snapshot().State != "waiting" {
		t.Fatalf("결정 카드가 아님: %+v", sess.snapshot().Wait)
	}
	if err := sess.write([]byte("y\r")); err != errDecidePending {
		t.Fatalf("쓰기가 막혀야 함: %v", err)
	}
	if err := sess.write([]byte("\x1b[A")); err != errDecidePending {
		t.Fatal("Esc로 시작하는 여러 바이트는 막혀야 함")
	}
	for _, b := range []string{"\x1b", "\x03"} {
		if err := sess.write([]byte(b)); err != nil {
			t.Fatalf("%q는 통과해야 함: %v", b, err)
		}
	}
	w := httptest.NewRecorder()
	r := macReq("POST", "/api/sessions/R-02/input", `{"text":"계속"}`)
	r.SetPathValue("id", "R-02")
	s.input(w, r)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "decide-pending") {
		t.Fatalf("/input: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r = macReq("POST", "/api/sessions/R-02/answer", `{"choice":"allow","reqId":"`+d.ID+`"}`)
	r.SetPathValue("id", "R-02")
	s.answer(w, r)
	if w.Code != 409 {
		t.Fatalf("answer로 결정을 통과시키면 안 됨: %d", w.Code)
	}
	// 병렬 호출의 PostToolUse가 와도 결정 카드는 남는다
	pw := httptest.NewRecorder()
	pr := httptest.NewRequest("POST", "/api/hook/R-02", strings.NewReader(`{"hook_event_name":"PostToolUse","tool_name":"Read","tool_use_id":"tu1"}`))
	pr.SetPathValue("id", "R-02")
	pr.Header.Set("Authorization", "Bearer tok")
	s.hook(pw, pr)
	if sess.snapshot().Wait == nil || sess.snapshot().Wait.Kind != "decide" {
		t.Fatal("PostToolUse가 결정 카드를 지움")
	}
	// 거부
	w = httptest.NewRecorder()
	r = devReq("POST", "/api/decide/"+d.ID+"/deny", "")
	r.SetPathValue("id", d.ID)
	s.decideDeny(w, r)
	if w.Code != 200 {
		t.Fatalf("거부: %d", w.Code)
	}
	out := <-resp
	var j struct {
		H struct{ PermissionDecision string } `json:"hookSpecificOutput"`
	}
	if json.Unmarshal(out.Body.Bytes(), &j) != nil || j.H.PermissionDecision != "deny" {
		t.Fatalf("deny JSON이 아님: %s", out.Body.String())
	}
	if sess.decideHold.Load() != nil || sess.snapshot().Wait != nil {
		t.Fatal("끝난 뒤 결정이 남음")
	}
	ft.mu.Lock()
	ft.buf.Reset()
	ft.mu.Unlock()
	if err := sess.write([]byte("y")); err != nil {
		t.Fatal("끝난 뒤에는 써야 함")
	}
}

func TestDecideTimeoutAndGone(t *testing.T) {
	old := decideWaitMax
	decideWaitMax = 80 * time.Millisecond
	t.Cleanup(func() { decideWaitMax = old })
	s, sess, _ := newDecideServer(t)
	out := <-hookPost(s, sess, context.Background(), rmHook)
	if !strings.Contains(out.Body.String(), `"deny"`) {
		t.Fatalf("시간 초과는 거부: %s", out.Body.String())
	}
	decideWaitMax = 5 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	resp := hookPost(s, sess, ctx, rmHook)
	d := waitDecision(t, sess)
	cancel()
	<-resp
	if s.decideSt().get(d.ID) != nil || sess.decideHold.Load() != nil {
		t.Fatal("훅이 끊기면 결정을 바로 지워야 함")
	}
	// 지운 결정에 늦은 통과는 효과 없음
	s.decidePassed("phone1", d.ID, d.action, func() bool { return true })
}

func TestDecideBusySecondDenied(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := hookPost(s, sess, ctx, rmHook)
	waitDecision(t, sess)
	out := <-hookPost(s, sess, context.Background(), strings.Replace(rmHook, "tu1", "tu2", 1))
	if !strings.Contains(out.Body.String(), `"deny"`) {
		t.Fatalf("두 번째 결정은 바로 거부: %s", out.Body.String())
	}
	cancel()
	<-first
}

// 휴대폰 통과: action 해시가 같고 Still()이 참일 때만. 다른 호출의 action·세대 바뀜은 거부.
func TestDecidePhonePass(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	resp := hookPost(s, sess, context.Background(), rmHook)
	d := waitDecision(t, sess)
	text, action, err := s.decideDescribe(d.ID)
	if err != nil || text == "" || string(action) != string(d.action) {
		t.Fatalf("describe: %v %q", err, text)
	}
	if strings.ContainsAny(text, "\n\x1b") || len([]rune(text)) > decideMaxShow {
		t.Fatalf("화면 문구: %q", text)
	}
	other := decideAction(sess.ID, "claude", "Bash", sess.Dir, "tu9", json.RawMessage(`{"command":"rm -rf build"}`))
	s.decidePassed("phone1", d.ID, other, func() bool { return true })
	s.decidePassed("phone1", d.ID, d.action, func() bool { return false })
	select {
	case <-resp:
		t.Fatal("다른 action·끝난 세대로 통과됨")
	case <-time.After(50 * time.Millisecond):
	}
	if w := sess.snapshot().Wait; w == nil || w.Note == "" || w.Kind != "decide" {
		t.Fatalf("Still=false로 버린 통과는 카드에 한 줄: %+v", w)
	}
	s.decidePassed("phone1", d.ID, d.action, func() bool { return true })
	out := <-resp
	if out.Code != 200 || out.Body.Len() != 0 {
		t.Fatalf("통과는 빈 200: %d %q", out.Code, out.Body.String())
	}
}

func TestDecideActionBinds(t *testing.T) {
	a := decideAction("R-1", "claude", "Bash", "/r", "tu1", json.RawMessage(`{"command":"x","b":1}`))
	b := decideAction("R-1", "claude", "Bash", "/r", "tu1", json.RawMessage(`{ "b":1, "command":"x" }`))
	if string(a) != string(b) {
		t.Fatal("키 순서·공백은 같은 action")
	}
	for _, c := range [][]byte{
		decideAction("R-2", "claude", "Bash", "/r", "tu1", json.RawMessage(`{"command":"x","b":1}`)),
		decideAction("R-1", "claude", "Bash", "/r", "tu2", json.RawMessage(`{"command":"x","b":1}`)),
		decideAction("R-1", "claude", "Bash", "/s", "tu1", json.RawMessage(`{"command":"x","b":1}`)),
		decideAction("R-1", "claude", "Bash", "/r", "tu1", json.RawMessage(`{"command":"y","b":1}`)),
	} {
		if string(c) == string(a) {
			t.Fatal("세션·tool_use_id·cwd·입력이 다르면 다른 action")
		}
	}
}

func newMacKey(t *testing.T) (*ecdsa.PrivateKey, string) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := k.PublicKey.Bytes()
	return k, base64.StdEncoding.EncodeToString(raw)
}

func macSign(t *testing.T, k *ecdsa.PrivateKey, id, nonce, hashHex string) string {
	m := macSigMsg(id, nonce, hashHex)
	h := sha256.Sum256(m[:])
	sig, err := ecdsa.SignASN1(rand.Reader, k, h[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(sig)
}

func postJSON(t *testing.T, h http.HandlerFunc, r *http.Request, vals ...string) (int, map[string]any) {
	t.Helper()
	for i := 0; i+1 < len(vals); i += 2 {
		r.SetPathValue(vals[i], vals[i+1])
	}
	w := httptest.NewRecorder()
	h(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// Mac 키: 주 토큰만으로 등록하면 pending(10분 또는 휴대폰 통과), pending 키로는 결정 통과 불가.
func TestDecideMacKeyTOFUWaits(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	setEnrolled(t, false)
	k, pub := newMacKey(t)
	c, out := postJSON(t, s.macKeyPost, macReq("POST", "/api/decide/mackey", `{"pub":"`+pub+`"}`))
	if c != 200 || out["state"] != "pending" || out["until"] == nil {
		t.Fatalf("첫 등록은 pending: %d %v", c, out)
	}
	// 두 번째 신청은 409(취소 먼저)
	_, pub2 := newMacKey(t)
	if c, _ := postJSON(t, s.macKeyPost, macReq("POST", "/api/decide/mackey", `{"pub":"`+pub2+`"}`)); c != 409 {
		t.Fatalf("겹친 신청: %d", c)
	}
	// pending 키로 결정 통과 시도 → 403
	resp := hookPost(s, sess, context.Background(), rmHook)
	d := waitDecision(t, sess)
	var pend []map[string]any
	w := httptest.NewRecorder()
	s.decidePending(w, macReq("GET", "/api/decide/pending", ""))
	_ = json.Unmarshal(w.Body.Bytes(), &pend)
	if len(pend) != 1 {
		t.Fatalf("pending 목록: %s", w.Body.String())
	}
	nonce := pend[0]["nonce"].(string)
	sig := macSign(t, k, d.ID, nonce, hex.EncodeToString(d.hash[:]))
	if c, _ := postJSON(t, s.decideMac, macReq("POST", "/", `{"nonce":"`+nonce+`","sig":"`+sig+`"}`), "id", d.ID); c != 403 {
		t.Fatalf("pending 키로 통과됨: %d", c)
	}
	// 10분 지남 → active
	st := s.decideSt()
	st.mu.Lock()
	st.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	st.mu.Unlock()
	if _, out := postJSON(t, s.macKeyGet, macReq("GET", "/api/decide/mackey", "")); out["state"] != "active" {
		t.Fatalf("10분 뒤 active: %v", out)
	}
	st.mu.Lock()
	st.now = time.Now
	st.mu.Unlock()
	// 다른 결정 hash로 서명 → 403, 틀린 서명은 nonce를 태우지 않는다(⑥ nit)
	bad := macSign(t, k, d.ID, nonce, strings.Repeat("0", 64)) // 앞의 pending 키 시도가 이미 1번
	for i := 0; i < 4; i++ {
		if c, out := postJSON(t, s.decideMac, macReq("POST", "/", `{"nonce":"`+nonce+`","sig":"`+bad+`"}`), "id", d.ID); c != 403 || out["fails"] != float64(i+2) {
			t.Fatalf("다른 hash 서명: %d %v", c, out)
		}
	}
	w = httptest.NewRecorder()
	s.decidePending(w, macReq("GET", "/api/decide/pending", ""))
	_ = json.Unmarshal(w.Body.Bytes(), &pend)
	if pend[0]["nonce"].(string) != nonce {
		t.Fatal("틀린 서명이 nonce를 바꿈")
	}
	// 휴대폰(device)은 Mac 서명 길을 못 씀
	if c, _ := postJSON(t, s.decideMac, devReq("POST", "/", `{"nonce":"`+nonce+`","sig":"`+sig+`"}`), "id", d.ID); c != 403 {
		t.Fatalf("휴대폰이 mac 길: %d", c)
	}
	if c, _ := postJSON(t, s.decideMac, macReq("POST", "/", `{"nonce":"`+nonce+`","sig":"`+sig+`"}`), "id", d.ID); c != 200 {
		t.Fatalf("active 키 서명: %d", c)
	}
	// 맞은 서명 뒤 같은 nonce는 다시 못 씀
	if c, _ := postJSON(t, s.decideMac, macReq("POST", "/", `{"nonce":"`+nonce+`","sig":"`+sig+`"}`), "id", d.ID); c != 404 && c != 403 {
		t.Fatalf("nonce 재사용: %d", c)
	}
	if out := <-resp; out.Body.Len() != 0 {
		t.Fatalf("Mac 서명 통과는 빈 답: %s", out.Body.String())
	}
	// 파일 권한 0600, 다시 읽어도 active
	if st, err := os.Stat(filepath.Join(s.state, "decide.json")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("decide.json 권한: %v", err)
	}
	decideGlobalMu.Lock()
	delete(decideGlobal, s)
	decideGlobalMu.Unlock()
	if s.decideSt().f.MacKey == nil || !s.decideSt().f.Ever {
		t.Fatal("다시 켠 뒤 키가 남아야 함")
	}
}

// 휴대폰 관문 등록이 있으면 기다림 길이 없다(휴대폰 통과만). 취소는 누구나.
func TestDecideMacKeyPhoneOnly(t *testing.T) {
	s, _, _ := newDecideServer(t)
	setEnrolled(t, true)
	_, pub := newMacKey(t)
	_, out := postJSON(t, s.macKeyPost, macReq("POST", "/api/decide/mackey", `{"pub":"`+pub+`"}`))
	ref, _ := out["ref"].(string)
	st := s.decideSt()
	st.mu.Lock()
	st.now = func() time.Time { return time.Now().Add(time.Hour) }
	st.mu.Unlock()
	s.applyDueReqs()
	if st.f.MacKey != nil {
		t.Fatal("휴대폰 관문이 있으면 시간이 지나도 효력 없음")
	}
	_, action, err := s.decideDescribe(ref)
	if err != nil {
		t.Fatal(err)
	}
	s.decidePassed("phone1", ref, action, func() bool { return false })
	if st.f.MacKey != nil {
		t.Fatal("끝난 세대로 효력")
	}
	s.decidePassed("phone1", ref, action, func() bool { return true })
	if st.f.MacKey == nil {
		t.Fatal("휴대폰 통과로 active가 되어야 함")
	}
	// 이미 키가 있으면 새 신청은 휴대폰 통과만(Ever)
	setEnrolled(t, false)
	_, pub2 := newMacKey(t)
	_, out = postJSON(t, s.macKeyPost, macReq("POST", "/api/decide/mackey", `{"pub":"`+pub2+`"}`))
	if out["until"] != "0001-01-01T00:00:00Z" {
		t.Fatalf("키가 있었으면 기다림 길 없음: %v", out)
	}
	if c, out := postJSON(t, s.macKeyCancel, devReq("POST", "/api/decide/mackey/cancel", "")); c != 200 || out["cancelled"] != float64(1) {
		t.Fatalf("휴대폰 취소: %d %v", c, out)
	}
	// ③ gateWeakenedAt: 지운 지 24시간 안이면 PhoneEver 없이도 닫힘
	st.mu.Lock()
	st.f.PhoneEver = false
	weak := time.Now().Add(-time.Hour)
	decideWeakenedAt = func(*Server) time.Time { return weak }
	closed := st.phoneEverLocked(s)
	weak = time.Time{}
	open := !st.phoneEverLocked(s)
	st.f.PhoneEver = true
	st.mu.Unlock()
	if !closed || !open {
		t.Fatalf("약하게 한 뒤 24시간: closed=%v open=%v", closed, open)
	}
	// ③ Ever(짝을 지워도 남는 「한 번이라도 등록」)만 있어도 닫힘, 내 phoneEver가 없어도
	st.mu.Lock()
	st.f.PhoneEver = false
	decideEver = func(*Server) bool { return true }
	everClosed := st.phoneEverLocked(s)
	decideEver = func(*Server) bool { return false }
	st.f.PhoneEver = true
	st.mu.Unlock()
	if !everClosed {
		t.Fatal("③ Ever가 있으면 10분 길이 닫혀야 함")
	}
	// 휴대폰 등록을 한 번 봤으면, 지운 뒤(gateEnrolledAny=false)에도 10분 길은 닫혀 있다
	if !st.f.PhoneEver {
		t.Fatal("PhoneEver가 남아야 함")
	}
	_ = s.projects.SetPhoneGate(DefaultID, true)
	st.mu.Lock()
	st.f.MacKey = nil
	st.mu.Unlock()
	if _, out := postJSON(t, s.setPhoneGate, macReq("POST", "/", `{"on":false}`), "id", DefaultID); out["until"] != "0001-01-01T00:00:00Z" {
		t.Fatalf("등록을 지워도 10분 길이 열리면 안 됨: %v", out)
	}
}

// phonegate: 켜기는 누구나, 휴대폰 끄기는 403, Mac 끄기는 신청, 자료 경계를 켜면 함께 켜지고 경계를 꺼도 남는다.
func TestPhoneGateOnOff(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	_ = s.projects.SetBoundary(DefaultID, true)
	if !s.projects.PhoneGate(DefaultID) {
		t.Fatal("자료 경계를 켜면 함께 켜짐")
	}
	_ = s.projects.SetBoundary(DefaultID, false)
	if !s.projects.PhoneGate(DefaultID) {
		t.Fatal("자료 경계를 꺼도 PhoneGate는 남아야 함")
	}
	if c, out := postJSON(t, s.setPhoneGate, devReq("POST", "/", `{"on":false}`), "id", DefaultID); c != 403 || out["code"] != "phonegate-mac-only" {
		t.Fatalf("휴대폰 끄기: %d %v", c, out)
	}
	c, out := postJSON(t, s.setPhoneGate, macReq("POST", "/", `{"on":false}`), "id", DefaultID)
	if c != 202 || out["state"] != "pending" || !s.projects.PhoneGate(DefaultID) {
		t.Fatalf("Mac 끄기는 신청: %d %v", c, out)
	}
	if out["phone"] != false || out["macKey"] != false {
		t.Fatalf("202에 phone·macKey: %v", out)
	}
	var list []map[string]any
	lw := httptest.NewRecorder()
	s.pgOffList(lw, macReq("GET", "/api/decide/pgoff", ""))
	_ = json.Unmarshal(lw.Body.Bytes(), &list)
	if len(list) != 1 || list[0]["project"] != DefaultID || list[0]["nonce"] != "" || len(list[0]["hash"].(string)) != 64 || list[0]["until"] == nil || list[0]["name"] == "" {
		t.Fatalf("pgoff 목록: %s", lw.Body.String())
	}
	if c, _ := postJSON(t, s.pgOffList, devReq("GET", "/api/decide/pgoff", "")); c != 403 {
		t.Fatal("pgoff 목록은 Mac만")
	}
	var reqs []map[string]any
	rw := httptest.NewRecorder()
	s.decideReqList(rw, devReq("GET", "/api/decide/requests", ""))
	_ = json.Unmarshal(rw.Body.Bytes(), &reqs)
	if len(reqs) != 1 || reqs[0]["ref"] != "phonegate-off:"+DefaultID || reqs[0]["kind"] != "phonegate-off" || reqs[0]["nonce"] != nil || reqs[0]["hash"] != nil || reqs[0]["mac"] == nil {
		t.Fatalf("휴대폰 신청 목록: %s", rw.Body.String())
	}
	// 켜진 동안: 휴대폰 /input은 403 {code, kind, ref}, Mac은 통과
	w := httptest.NewRecorder()
	r := devReq("POST", "/", `{"text":"x"}`)
	r.SetPathValue("id", sess.ID)
	s.input(w, r)
	var e map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	if w.Code != 403 || e["code"] != "gate-required" || e["kind"] != "input" || e["ref"] != sess.ID {
		t.Fatalf("휴대폰 입력: %d %v", w.Code, e)
	}
	// 휴대폰 거절(deny)은 관문 밖, 허용은 answer 관문
	if err := s.phoneGateErr(devReq("POST", "/", ""), sess, "answer"); err == nil {
		t.Fatal("answer도 관문")
	}
	if s.phoneGateErr(macReq("POST", "/", ""), sess, "input") != nil {
		t.Fatal("Mac은 관문 밖")
	}
	// 휴대폰 관문 통과 유지(③ stub)면 지나감
	old := decideGatePass
	decideGatePass = func(_ *Server, r *http.Request, kind string, action []byte) error {
		if kind == "input" && string(action) == "input\n"+sess.ID {
			return nil
		}
		return errGateRequired
	}
	t.Cleanup(func() { decideGatePass = old })
	if s.phoneGateErr(devReq("POST", "/", ""), sess, "input") != nil {
		t.Fatal("유지가 있으면 지나가야 함")
	}
	if s.phoneGateErr(devReq("POST", "/", ""), sess, "answer") == nil {
		t.Fatal("input 유지가 answer로 번짐")
	}
	// 10분 지나면 꺼짐(휴대폰 관문·Mac 키 없음)
	st := s.decideSt()
	st.mu.Lock()
	st.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	st.mu.Unlock()
	s.applyDueReqs()
	if s.projects.PhoneGate(DefaultID) {
		t.Fatal("10분 뒤 꺼져야 함")
	}
}

// 알림: 관문 프로젝트 세션·결정 알림은 OPEN(동작 단추 없음).
func TestDecideOpenCategory(t *testing.T) {
	b := apnsPayload(pushMsg{Title: "x", Kind: "ask", Ans: "perm", Open: true}, "ko", nil)
	if !strings.Contains(string(b), `"category":"OPEN"`) {
		t.Fatalf("OPEN이 아님: %s", b)
	}
	b = apnsPayload(pushMsg{Title: "x", Kind: "ask"}, "ko", nil)
	if strings.Contains(string(b), `"OPEN"`) {
		t.Fatal("관문 밖 알림은 그대로")
	}
}

// 서명 없는 허용 길이 없다: decide 경로는 pending·mac·deny·mackey·cancel·phonegate, 그리고 Touch ID 창 요청 touch(허용 아님, decide_touch.go)뿐.
func TestDecideNoUnsignedAllowRoute(t *testing.T) {
	s, _, _ := newDecideServer(t)
	s.token = strings.Repeat("a", 48)
	mux := http.NewServeMux()
	s.decideRoutes(mux)
	for _, p := range []string{"/api/decide/x/allow", "/api/decide/x/pass", "/api/decide/x/approve", "/api/decide/x/ok"} {
		r := httptest.NewRequest("POST", p, nil)
		r.Header.Set("Authorization", "Bearer "+s.token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 404 && w.Code != 405 {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
}

// 세션 pty에 닿는 쓰기는 Session.write 한 곳뿐(⑥ 보통 5).
func TestOnlyWriteTouchesTerm(t *testing.T) {
	fs := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range af.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Write" {
					return true
				}
				if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "term" {
					if fd.Name.Name != "write" || fd.Recv == nil {
						t.Errorf("%s: %s가 term.Write를 직접 부름", fs.Position(sel.Pos()), fd.Name.Name)
					}
				}
				return true
			})
		}
	}
}

// 생존 확인: 기본은 「확인 안 됨」, 결정 훅을 받으면 ok, 결정 훅 없이 PostToolUse면 dead(되돌아가지 않음).
func TestDecideLiveness(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	sess.GateState, sess.CreatedAt = "", time.Now() // 이 서버에서 연 세션(재시작 전 세션은 턴 경계 뒤에만 판정, TestGateNoDeadForToolAcrossRestart)
	post := func(body string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/hook/R-02", strings.NewReader(body))
		r.SetPathValue("id", "R-02")
		r.Header.Set("Authorization", "Bearer tok")
		s.hook(w, r)
	}
	if sess.gateTrusted() {
		t.Fatal("기본은 확인 안 됨")
	}
	<-hookPost(s, sess, context.Background(), `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":"/r/a.go"},"tool_use_id":"t1"}`)
	post(`{"hook_event_name":"PostToolUse","tool_name":"Read","tool_use_id":"t1"}`)
	if !sess.gateTrusted() {
		t.Fatal("결정 훅을 받은 도구는 ok")
	}
	post(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"t2"}`)
	if sess.snapshot().GateState != "dead" {
		t.Fatal("결정 훅 없이 돈 도구 → dead")
	}
	<-hookPost(s, sess, context.Background(), `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{},"tool_use_id":"t3"}`)
	if sess.snapshot().GateState != "dead" {
		t.Fatal("dead는 그 세션 안에서 풀리지 않음")
	}
	// SessionStart·UserPromptSubmit은 「확인됨」 근거가 아니다(개발총괄 결정, ⑥ 높음): 그 뒤 결정 훅 없는 PostToolUse는 dead
	for _, agent := range []string{"claude", "codex"} {
		for _, withID := range []bool{true, false} {
			s2, sess2, _ := newDecideServer(t)
			sess2.GateState, sess2.Agent, sess2.CreatedAt = "", agent, time.Now()
			send := func(body string) {
				w := httptest.NewRecorder()
				r := httptest.NewRequest("POST", "/api/hook/R-02", strings.NewReader(body))
				r.SetPathValue("id", "R-02")
				r.Header.Set("Authorization", "Bearer tok")
				s2.hook(w, r)
			}
			send(`{"hook_event_name":"SessionStart"}`)
			send(`{"hook_event_name":"UserPromptSubmit"}`)
			if sess2.gateTrusted() {
				t.Fatalf("%s: SessionStart·UPS로 확인됨이 되면 안 됨", agent)
			}
			id := ""
			if withID {
				id = `,"tool_use_id":"x1"`
			}
			send(`{"hook_event_name":"PostToolUse","tool_name":"Bash"` + id + `}`)
			if sess2.snapshot().GateState != "dead" {
				t.Fatalf("%s id=%v: 결정 훅 없는 PostToolUse는 dead", agent, withID)
			}
		}
	}
	// 서버를 다시 켜기 전에 연 세션은 이 서버에서 결정 훅을 받기 전까지 dead로 바꾸지 않는다(상태가 ok든 빈 값이든)
	s3, sess3, _ := newDecideServer(t)
	sess3.GateState, sess3.CreatedAt = "ok", decideBoot.Add(-time.Hour)
	if sess3.decideCheckPostLocked("old1") {
		t.Fatal("재시작 전 ok 세션의 진행 중 호출은 넘어가야 함")
	}
	sess3.CreatedAt = time.Now()
	if !sess3.decideCheckPostLocked("new1") {
		t.Fatal("이 서버에서 연 세션에는 재시작 예외가 없다")
	}
	_ = s3
	// 훅이 통째로 없는 세션(Codex 훅을 믿지 않음): 확인 안 됨으로 남아 자동 대상에서 빠진다
	fresh := &Session{ID: "R-03", Agent: "codex"}
	if fresh.gateTrusted() {
		t.Fatal("훅을 한 번도 받지 않은 세션은 확인 안 됨")
	}
}

func TestDecideHookSettings(t *testing.T) {
	st := claudeSettings("")
	if !strings.Contains(st, `"disableAllHooks":false`) || !strings.Contains(st, "decide=1") || !strings.Contains(st, `"timeout":340`) {
		t.Fatalf("Claude 설정: %s", st)
	}
	args := strings.Join(codexArgs(false), " ")
	if !strings.Contains(args, "hooks.PreToolUse=") || !strings.Contains(args, "timeout=340") {
		t.Fatalf("Codex 인자: %s", args)
	}
	env := strings.Join((&Server{addr: "127.0.0.1:1"}).sessionEnv("R-1", "tok", false), " ")
	if !strings.Contains(env, "HATCH_GATE=1") {
		t.Fatal("HATCH_GATE")
	}
	if !strings.Contains(preToolHookCmd, `[ "$HATCH_GATE" = 1 ] || exit 0`) || !strings.Contains(preToolHookCmd, "exit 2") {
		t.Fatal("공용 명령 글")
	}
}

func TestDecideWaitFields(t *testing.T) {
	if got := decideToolLine("Write", json.RawMessage(`{"file_path":".claude/settings.json","content":"x"}`)); got != "Write · .claude/settings.json" {
		t.Fatalf("도구 줄: %q", got)
	}
	if got := decideToolLine("Bash", json.RawMessage(`{"command":"rm -rf x"}`)); got != "Bash" {
		t.Fatalf("도구 줄: %q", got)
	}
	if got := decideToolLine("Write", json.RawMessage(`{"file_path":"a\u202eb"}`)); strings.ContainsRune(got, '\u202e') {
		t.Fatalf("방향 문자는 보이게: %q", got)
	}
	sh := decideSheet([]decideHit{{ID: "del"}, {ID: "force"}}, "Bash", json.RawMessage(`{"command":"a\nb\u202e\nc\nd"}`))
	if sh != "중대 결정 · del,force ⏎ a ⏎ b⟪U+202E⟫ ⏎ c (전체는 화면에서)" || !gateTextOK(sh) {
		t.Fatalf("시트 문구: %q", sh)
	}
	if sh := decideSheet(nil, "Bash", json.RawMessage(`{"command":"rm -rf x"}`)); strings.Contains(sh, "전체는") {
		t.Fatalf("짧으면 표시 없음: %q", sh)
	}
	long := strings.Repeat("a", 300)
	if r := decideReason("Bash", json.RawMessage(`{"command":"`+long+`"}`)); utf8.RuneCountInString(r) != 160 || !strings.HasSuffix(r, "(전체는 화면에서)") {
		t.Fatalf("사유 글: %q", r)
	}
	if got := clipBytes("가나", 4); got != "가" {
		t.Fatalf("clipBytes: %q", got)
	}
	if got := safeShowLines("rm -rf a\n\techo \u202e\x1b"); got != "rm -rf a\n\techo ⟪U+202E⟫⟪U+001B⟫" {
		t.Fatalf("명령 원문: %q", got)
	}
}

// codexArgs: hooks.<이벤트>= 는 이벤트마다 한 번만(같은 -c 키가 둘이면 정의가 달라져 다시 믿기·덮어쓰기, 검토 권고)
func TestCodexHookKeysOnce(t *testing.T) {
	for _, b := range []bool{false, true} {
		seen := map[string]int{}
		for _, a := range codexArgs(b) {
			if strings.HasPrefix(a, "hooks.") {
				seen[strings.SplitN(a, "=", 2)[0]]++
			}
		}
		for k, n := range seen {
			if n != 1 {
				t.Fatalf("%s가 %d번", k, n)
			}
		}
		if seen["hooks.PreToolUse"] != 1 {
			t.Fatal("PreToolUse 줄이 없음")
		}
	}
}

// Codex 훅을 믿지 않은 세션: 턴 끝(notify)만 오고 훅은 한 번도 없음 → nohook, 자동 전달에서 빠짐. 훅이 오면 풀림
func TestDecideCodexNoHook(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	sess.Agent, sess.GateState, sess.CreatedAt = "codex", "", time.Now()
	send := func(body string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/hook/R-02", strings.NewReader(body))
		r.SetPathValue("id", "R-02")
		r.Header.Set("Authorization", "Bearer tok")
		s.hook(w, r)
	}
	turnEnd := func() { // notify(턴 끝)가 hook에서 하는 일(알림은 이 시험 서버에 없어 직접 부른다)
		sess.mu.Lock()
		sess.markHookLocked(true)
		sess.mu.Unlock()
	}
	snap := sess.snapshot()
	if snap.gateAutoOK() {
		t.Fatal("결정 훅을 확인하기 전에는 자동 전달을 보류해야 함")
	}
	turnEnd()
	snap = sess.snapshot()
	if st := snap.GateState; st != "nohook" || snap.gateAutoOK() {
		t.Fatalf("훅 없이 턴 끝: %q", st)
	}
	send(`{"hook_event_name":"UserPromptSubmit"}`)
	if st := sess.snapshot().GateState; st != "" {
		t.Fatalf("훅이 오면 다시 확인 안 됨: %q", st)
	}
	turnEnd()
	if st := sess.snapshot().GateState; st != "" {
		t.Fatalf("훅을 받은 세션은 nohook이 아님: %q", st)
	}
	// 서버가 켜지기 전에 연 세션은 보지 않는다
	_, old, _ := newDecideServer(t)
	old.Agent, old.CreatedAt = "codex", decideBoot.Add(-time.Hour)
	old.mu.Lock()
	old.markHookLocked(true)
	old.mu.Unlock()
	if old.GateState == "nohook" {
		t.Fatal("켜지기 전 세션")
	}
}

// 끝난 까닭: 답한 쪽에는 pass·deny, 다른 기기에는 elsewhere, timeout·gone은 그대로. 붙기 전 것은 다시 보내지 않음
func TestDecideEndEvent(t *testing.T) {
	_, sess, _ := newDecideServer(t)
	v0 := sess.decideEndVer()
	if ev, _ := sess.decideEndFor("device:a", v0); ev != nil {
		t.Fatal("끝난 결정 없음")
	}
	sess.mu.Lock()
	sess.decideEnd = decideEndEv{ver: v0 + 1, id: "d1", why: "allowed", via: "mac-se", at: time.Now()}
	sess.mu.Unlock()
	if ev, v := sess.decideEndFor("mac", v0); ev["why"] != "allowed" || ev["id"] != "d1" || v != v0+1 {
		t.Fatalf("Mac: %v", ev)
	}
	if ev, _ := sess.decideEndFor("device:a", v0); ev["why"] != "elsewhere" {
		t.Fatalf("다른 기기: %v", ev)
	}
	if ev, _ := sess.decideEndFor("device:a", v0+1); ev != nil {
		t.Fatal("이미 보낸 것")
	}
	sess.mu.Lock()
	sess.decideEnd = decideEndEv{ver: v0 + 2, id: "d2", why: "expired", at: time.Now()}
	sess.mu.Unlock()
	if ev, _ := sess.decideEndFor("device:a", v0+1); ev["why"] != "expired" {
		t.Fatalf("시간: %v", ev)
	}
	if e := sess.snapshot().DecideEnd; e == nil || e.ID != "d2" || e.Why != "expired" {
		t.Fatalf("세션 JSON: %+v", e)
	}
	sess.mu.Lock()
	sess.decideEnd.at = time.Now().Add(-2 * time.Minute)
	sess.mu.Unlock()
	if sess.snapshot().DecideEnd != nil {
		t.Fatal("1분 뒤에는 빠짐")
	}
}

// 8192바이트를 넘는 명령: 카드는 뜨되 허용 불가(Mac 서명 409, 휴대폰 describe 오류), 거부만. 끝난 까닭 too-long
func TestDecideTooLong(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	long := "rm -rf build && echo " + strings.Repeat("x", decideMaxCmd)
	b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_use_id": "tl1", "tool_input": map[string]any{"command": long}})
	resp := hookPost(s, sess, context.Background(), string(b))
	d := waitDecision(t, sess)
	wt := sess.snapshot().Wait
	if wt == nil || !wt.TooLong || len(wt.Cmd) > decideMaxCmd || wt.Exp == 0 {
		t.Fatalf("Wait: %+v", wt)
	}
	if _, _, err := s.decideDescribe(d.ID); err == nil {
		t.Fatal("휴대폰 허용 길이 열려 있음")
	}
	w := httptest.NewRecorder()
	r := macReq("POST", "/api/decide/"+d.ID+"/mac", `{"nonce":"x","sig":"x"}`)
	r.SetPathValue("id", d.ID)
	s.decideMac(w, r)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "too-long") {
		t.Fatalf("Mac 허용: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r = devReq("POST", "/api/decide/"+d.ID+"/deny", "")
	r.SetPathValue("id", d.ID)
	s.decideDeny(w, r)
	out := <-resp
	if !strings.Contains(out.Body.String(), "너무 길어") {
		t.Fatalf("거부 이유: %s", out.Body.String())
	}
	if e := sess.snapshot().DecideEnd; e == nil || e.Why != "too-long" || e.ID != d.ID {
		t.Fatalf("끝난 까닭: %+v", e)
	}
}

// 셸이 아닌 도구: 카드 cmd에 승인이 걸리는 내용 전체, tooLong도 전체로(⑥ 보통2, 개발총괄 결정)
func TestDecideBodyNonShell(t *testing.T) {
	w := json.RawMessage(`{"file_path":".claude/settings.local.json","content":"{\"disableAllHooks\":true}"}`)
	if b := decideBody("Write", w); b != ".claude/settings.local.json\n{\"disableAllHooks\":true}" {
		t.Fatalf("Write: %q", b)
	}
	e := json.RawMessage(`{"file_path":"a.go","old_string":"x","new_string":"y"}`)
	if b := decideBody("Edit", e); b != "a.go\n--- old\nx\n+++ new\ny" {
		t.Fatalf("Edit: %q", b)
	}
	m := json.RawMessage(`{"to":"a@example.com","body":"비밀","subject":"s"}`)
	if b := decideBody("mcp__gmail__send_email", m); !strings.Contains(b, "비밀") || !strings.HasPrefix(b, "mcp__gmail__send_email\n") {
		t.Fatalf("MCP: %q", b)
	}
	if r := decideReason("mcp__gmail__send_email", m); !strings.HasPrefix(r, "mcp__gmail__send_email · a@example.com") || strings.Contains(r, "비밀") || !strings.HasSuffix(r, "(전체는 화면에서)") {
		t.Fatalf("사유: %q", r)
	}
	if b := decideBody("exec_command", json.RawMessage(`{"command":["bash","-lc","rm -rf 'a b'"]}`)); b != `bash -lc 'rm -rf '\''a b'\'''` {
		t.Fatalf("argv: %q", b)
	}
	big := json.RawMessage(`{"file_path":"a","content":"` + strings.Repeat("x", decideMaxCmd) + `"}`)
	if len(decideBody("Write", big)) <= decideMaxCmd {
		t.Fatal("내용 전체로 길이를 재야 함")
	}
}

// 12/11 운영: 1.2.0 훅 설정(결정 훅 없음)으로 연 세션 + 1.3.0 서버로 재시작 + 결정 훅 없는 PostToolUse → dead 아님.
// 「확인 안 됨」으로 남아 「알아서」 후보에서는 빠지고 자동 전달은 된다. 이 서버에서 결정 훅을 한 번 받으면 그 뒤로는 판정한다.
func TestDecideOldHookSessionAfterRestart(t *testing.T) {
	for _, agent := range []string{"claude", "codex"} {
		for _, withID := range []bool{true, false} {
			s, sess, _ := newDecideServer(t)
			sess.GateState, sess.Agent, sess.CreatedAt = "", agent, decideBoot.Add(-2*time.Hour)
			send := func(body string) {
				w := httptest.NewRecorder()
				r := httptest.NewRequest("POST", "/api/hook/R-02", strings.NewReader(body))
				r.SetPathValue("id", "R-02")
				r.Header.Set("Authorization", "Bearer tok")
				s.hook(w, r)
			}
			id := func(n string) string {
				if !withID {
					return ""
				}
				return `,"tool_use_id":"` + n + `"`
			}
			send(`{"hook_event_name":"UserPromptSubmit"}`)
			for _, n := range []string{"a1", "a2", "a3"} {
				send(`{"hook_event_name":"PostToolUse","tool_name":"Bash"` + id(n) + `}`)
			}
			snap := sess.snapshot()
			if snap.GateState != "" {
				t.Fatalf("%s id=%v: 옛 훅 세션이 %q가 됨(확인 안 됨이어야 함)", agent, withID, snap.GateState)
			}
			if snap.gateAutoOK() {
				t.Fatalf("%s id=%v: 결정 훅을 확인하기 전에 자동 전달을 허용함", agent, withID)
			}
			if sess.gateTrusted() {
				t.Fatalf("%s id=%v: 결정 훅 없이 「확인됨」이 되면 안 됨", agent, withID)
			}
			// 이 서버에서 결정 훅을 한 번 받으면(1.3.0 훅 세션) 그 뒤 훅 없는 도구는 dead
			<-hookPost(s, sess, context.Background(), `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{},"tool_use_id":"b1"}`)
			send(`{"hook_event_name":"PostToolUse","tool_name":"Read","tool_use_id":"b1"}`)
			if !sess.gateTrusted() {
				t.Fatalf("%s id=%v: 결정 훅을 받은 뒤엔 ok", agent, withID)
			}
			send(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"b2"}`)
			if sess.snapshot().GateState != "dead" {
				t.Fatalf("%s id=%v: 결정 훅을 받은 세션의 훅 없는 도구는 dead", agent, withID)
			}
		}
	}
}

// 큰 카드 작업 폴더(12/11): 훅 cwd를 Wait.cwd로(제어·방향 문자는 ⟪U+XXXX⟫). 훅 cwd가 없으면 세션 폴더
func TestDecideWaitCwd(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_use_id": "cw1", "cwd": "/tmp/pro‮j", "tool_input": map[string]any{"command": "rm -rf build"}})
	resp := hookPost(s, sess, context.Background(), string(b))
	d := waitDecision(t, sess)
	if wt := sess.snapshot().Wait; wt == nil || wt.Cwd != "/tmp/pro⟪U+202E⟫j" {
		t.Fatalf("Wait.cwd: %+v", wt)
	}
	w := httptest.NewRecorder()
	r := devReq("POST", "/api/decide/"+d.ID+"/deny", "")
	r.SetPathValue("id", d.ID)
	s.decideDeny(w, r)
	<-resp
	for i := 0; i < 200 && sess.decideHold.Load() != nil; i++ {
		time.Sleep(5 * time.Millisecond)
	}

	b, _ = json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_use_id": "cw2", "tool_input": map[string]any{"command": "rm -rf build"}})
	resp = hookPost(s, sess, context.Background(), string(b))
	d = waitDecision(t, sess)
	if wt := sess.snapshot().Wait; wt == nil || wt.Cwd == "" || wt.Cwd != decideClip(safeShow(sess.snapshot().Dir), 512) {
		t.Fatalf("세션 폴더: %+v", wt)
	}
	w = httptest.NewRecorder()
	r = devReq("POST", "/api/decide/"+d.ID+"/deny", "")
	r.SetPathValue("id", d.ID)
	s.decideDeny(w, r)
	<-resp
}

// 12/18 검토: 오래 도는 Bash 뒤로 64개 넘는 다른 호출이 끝나도 그 Bash의 PostToolUse는 dead가 아니다.
// 짝이 맞은 id는 한 번만 통과하고(중복 PostToolUse는 dead), 본 적 없는 id·빈 id는 그대로 dead, 미완료 기억은 상한을 넘지 않는다.
func TestDecideLongRunningNotEvicted(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	sess.GateState, sess.CreatedAt = "", time.Now()
	post := func(body string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/hook/R-02", strings.NewReader(body))
		r.SetPathValue("id", "R-02")
		r.Header.Set("Authorization", "Bearer tok")
		s.hook(w, r)
	}
	pre := func(id string) {
		<-hookPost(s, sess, context.Background(), `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":"/r/a.go"},"tool_use_id":"`+id+`"}`)
	}
	pre("long")
	for i := range 200 { // 오래 도는 Bash가 끝나기 전에 짧은 호출 200개가 시작해 끝남
		id := fmt.Sprintf("s%d", i)
		pre(id)
		post(`{"hook_event_name":"PostToolUse","tool_name":"Read","tool_use_id":"` + id + `"}`)
	}
	post(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"long"}`)
	if st := sess.snapshot().GateState; st != "ok" {
		t.Fatalf("오래 도는 Bash의 PostToolUse가 밀려 %q", st)
	}
	sess.mu.Lock()
	left := sess.decidePendN + len(sess.decidePend)
	sess.mu.Unlock()
	if left != 0 {
		t.Fatalf("짝이 맞은 id가 남음: %d", left)
	}
	post(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"long"}`) // 같은 id의 두 번째 PostToolUse
	if st := sess.snapshot().GateState; st != "dead" {
		t.Fatalf("중복 PostToolUse는 dead: %q", st)
	}

	// 본 적 없는 id·빈 id는 dead(fail closed 유지)
	for _, id := range []string{`,"tool_use_id":"never"`, ``} {
		s2, sess2, _ := newDecideServer(t)
		sess2.GateState, sess2.CreatedAt = "", time.Now()
		<-hookPost(s2, sess2, context.Background(), `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{},"tool_use_id":"a"}`)
		sess2.mu.Lock()
		sess2.decideGot = false // 빈 id 경우: 결정 훅을 받은 적 없는 세션
		got := sess2.decideCheckPostLocked(strings.TrimSuffix(strings.TrimPrefix(id, `,"tool_use_id":"`), `"`))
		sess2.mu.Unlock()
		if !got {
			t.Fatalf("미확인 호출 %q는 dead여야 함", id)
		}
	}

	// 유한 메모리: PostToolUse가 오지 않는 호출이 쌓여도 상한을 넘지 않고, 가장 오래된 것부터 버린다
	sess3 := &Session{ID: "R-04", Agent: "claude", CreatedAt: time.Now()}
	sess3.mu.Lock()
	for i := range decidePendingMax*5 + 7 {
		sess3.decidePendAddLocked(fmt.Sprintf("x%d", i))
		if i%2 == 0 && i > 0 {
			sess3.decidePendTakeLocked(fmt.Sprintf("x%d", i-1)) // 짝 맞은 것도 섞어 순서 목록 다시 만들기를 탄다
		}
	}
	n, m, o := sess3.decidePendN, len(sess3.decidePend), len(sess3.decideOrder)
	oldGone := sess3.decidePend["x0"] == 0
	newKept := sess3.decidePend[fmt.Sprintf("x%d", decidePendingMax*5+6)] == 1
	sess3.mu.Unlock()
	if n > decidePendingMax || m > decidePendingMax || o > 4*decidePendingMax+1 || !oldGone || !newKept {
		t.Fatalf("상한: n=%d map=%d order=%d oldGone=%v newKept=%v", n, m, o, oldGone, newKept)
	}
}
