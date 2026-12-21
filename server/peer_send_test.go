package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// peerPost: 일꾼 쪽 경로를 주체 actor로 부른다(device:… 는 링크로 들어온 요청과 같다).
func peerPost(s *Server, sid, dev, actor string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", "/api/peer/sessions/"+sid+"/message", bytes.NewReader(b))
	if dev != "" {
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, dev))
	} else {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	r.SetPathValue("id", sid)
	w := httptest.NewRecorder()
	s.rtc.peerSessionMessage(w, r)
	return w
}

func peerTestWorker(t *testing.T) *Server {
	s := newMacTestServer(t)
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "dm", Kind: "mac", Name: "Pro"}, rtcDevice{ID: "dp", Kind: "web", Name: "iPhone"})
	s.rtc.mu.Unlock()
	_ = s.projects.SetAutoSend(DefaultID, true) // 받는 Mac이 자동 전달을 켜 두어도 다른 Mac 글은 타지 않아야 한다
	s.mu.Lock()
	s.sessions["s1"] = &Session{ID: "s1", Agent: "claude", Project: DefaultID, State: "idle", Meta: json.RawMessage(`{"id":"S-17"}`)}
	s.sessions["sh"] = &Session{ID: "sh", Agent: "shell", Project: DefaultID, Meta: json.RawMessage(`{"id":"S-18"}`)}
	s.mu.Unlock()
	t.Cleanup(func() {
		peerRate.mu.Lock()
		peerRate.m = map[string][]time.Time{}
		peerRate.mu.Unlock()
	})
	return s
}

func TestPeerSessionMessageWorker(t *testing.T) {
	s := peerTestWorker(t)
	ok := map[string]string{"short": "m1", "from": "R-09", "text": "안녕"}
	// 다루는 Mac 링크만: 이 Mac 화면·휴대폰·hook은 403 peer-only
	for _, c := range []struct{ dev, actor string }{{"", "mac"}, {"dp", ""}, {"", "hook:s1"}} {
		if r := peerPost(s, "S-17", c.dev, c.actor, ok); r.Code != 403 || !strings.Contains(r.Body.String(), `"peer-only"`) {
			t.Fatalf("%+v: %d %s", c, r.Code, r.Body)
		}
	}
	// 받기: 티켓 번호로 찾고, 머리글자는 대문자, 늘 확인 대기(Auto 없음)
	r := peerPost(s, "S-17", "dm", "", ok)
	if r.Code != 200 {
		t.Fatalf("보내기: %d %s", r.Code, r.Body)
	}
	sess := s.get("s1")
	sess.mu.Lock()
	if len(sess.Pending) != 1 {
		sess.mu.Unlock()
		t.Fatalf("걸리지 않음: %+v", sess.Pending)
	}
	p := sess.Pending[0]
	sess.mu.Unlock()
	if p.From != "M1·R-09" || p.PeerMac != "M1" || p.PeerFrom != "R-09" || p.Auto || p.Human || p.Text != "안녕" {
		t.Fatalf("걸린 글: %+v", p)
	}
	// human=false는 deliverNow를 절대 타지 않음: 자동 전달이 켜진 프로젝트에서 대기 반복을 돌려도 그대로
	s.flushPending(time.Now().Add(time.Minute))
	sess.mu.Lock()
	n, delivered := len(sess.Pending), !sess.deliveredAt.IsZero()
	sess.mu.Unlock()
	if n != 1 || delivered {
		t.Fatalf("다른 Mac 글이 자동으로 들어감: pending %d delivered %v", n, delivered)
	}
	// 한글 번호(기본 프로젝트 「기-01」)에서 보낸 것도 받는다(세션 id 규칙 한 곳, session_id.go)
	if r := peerPost(s, "S-17", "dm", "", map[string]string{"short": "M1", "from": "기-01", "text": "x"}); r.Code != 200 {
		t.Fatalf("한글 번호: %d %s", r.Code, r.Body)
	}
	// 셸 거절, 4000자 넘으면 자르지 않고 거절, 없는 세션, 형식
	if r := peerPost(s, "S-18", "dm", "", ok); r.Code != 409 || !strings.Contains(r.Body.String(), `"shell"`) {
		t.Fatalf("셸: %d %s", r.Code, r.Body)
	}
	if r := peerPost(s, "S-17", "dm", "", map[string]string{"short": "M1", "from": "R-09", "text": strings.Repeat("가", 4001)}); r.Code != 413 {
		t.Fatalf("4000자: %d", r.Code)
	}
	if r := peerPost(s, "Z-99", "dm", "", ok); r.Code != 404 {
		t.Fatalf("없는 세션: %d", r.Code)
	}
	for _, bad := range []map[string]string{{"short": "M1·X", "from": "R-09", "text": "x"}, {"short": "M1", "from": "R 09\n", "text": "x"}, {"short": "M1", "from": "R/09", "text": "x"}, {"short": "M1", "from": "R-09", "text": "  "}} {
		if r := peerPost(s, "S-17", "dm", "", bad); r.Code != 400 {
			t.Fatalf("형식 %v: %d", bad, r.Code)
		}
	}
	// 대기 10개(지금 2개 + 8개 = 10, 다음은 full)
	for i := 0; i < 8; i++ {
		if r := peerPost(s, "S-17", "dm", "", ok); r.Code != 200 {
			t.Fatalf("%d번째: %d", i, r.Code)
		}
	}
	if r := peerPost(s, "S-17", "dm", "", ok); r.Code != 429 || !strings.Contains(r.Body.String(), `"full"`) {
		t.Fatalf("대기 10개: %d %s", r.Code, r.Body)
	}
}

func TestPeerSessionMessageRate(t *testing.T) {
	now := time.Now()
	t.Cleanup(func() {
		peerRate.mu.Lock()
		peerRate.m = map[string][]time.Time{}
		peerRate.mu.Unlock()
	})
	for i := 0; i < peerMsgPerMin; i++ {
		if !peerRateOK("dx", now) {
			t.Fatalf("%d번째가 막힘", i)
		}
	}
	if peerRateOK("dx", now) {
		t.Fatal("분당 30건을 넘겨도 됨")
	}
	if !peerRateOK("dy", now) || !peerRateOK("dx", now.Add(61*time.Second)) {
		t.Fatal("다른 Mac·1분 뒤가 막힘")
	}
}

func TestSendOtherMacOwner(t *testing.T) {
	s := newMacTestServer(t)
	me := &Session{ID: "a", Agent: "claude", Meta: json.RawMessage(`{"id":"R-09"}`)}
	s.macs.mu.Lock()
	s.macs.recs = append(s.macs.recs, workerRec{ID: "w1", Name: "Air", Short: "M2"}, workerRec{ID: "w2", Name: "Old", Short: "M3", Revoked: true})
	s.macs.lists["w1"] = json.RawMessage(`{"v":"1","sessions":[{"id":"x1","agent":"claude","state":"idle","prompt":"비밀 요청문","project":"/Users/x/secret","meta":{"id":"S-17","text":"요약"}},{"id":"x2","agent":"shell","meta":{"id":"S-18"}},{"id":"x3","agent":"codex","exited":true}]}`)
	s.macs.mu.Unlock()
	cases := map[string]string{"M9·R-01": "없습니다", "M3·R-01": "끊겼습니다", "M2·S-17": "끊겨 보내지 못했습니다"}
	for to, want := range cases {
		if out, isErr := s.sendOtherMac(me, "R-09", to, "x"); !isErr || !strings.Contains(out, want) {
			t.Fatalf("%s: %v %s", to, isErr, out)
		}
	}
	// 등급 자료를 본 세션은 못 보냄
	seen := &Session{ID: "b", Seen: []string{"pm-1"}}
	if out, isErr := s.sendOtherMac(seen, "R-10", "M2·S-17", "x"); !isErr || !strings.Contains(out, "등급") {
		t.Fatalf("Seen: %s", out)
	}
	// 일꾼(이 Mac을 다루는 Mac이 있음)은 주인 세션에 못 보냄
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices, rtcDevice{ID: "dm", Kind: "mac", Name: "Pro"})
	s.rtc.mu.Unlock()
	if out, isErr := s.sendOtherMac(me, "R-09", "M1·R-01", "x"); !isErr || !strings.Contains(out, "일꾼") {
		t.Fatalf("일꾼 → 주인: %s", out)
	}
	// 세션 목록: 번호·종류·상태만(요청문·요약·경로 없음), 끝난 세션·끊긴 Mac 없음
	lines := s.otherMacSessionLines()
	for _, bad := range []string{"비밀", "요약", "/Users", "x3", "M3"} {
		if strings.Contains(lines, bad) {
			t.Fatalf("목록에 %q: %s", bad, lines)
		}
	}
	if !strings.Contains(lines, "M2·S-17 · 다른 Mac(Air) · claude · 쉬는 중") || !strings.Contains(lines, "M2·S-18") || !strings.Contains(lines, "셸(보낼 수 없음)") {
		t.Fatalf("목록: %s", lines)
	}
	if p, r := splitMacTicket("M2·R-09-R25"); p != "M2" || r != "R-09-R25" {
		t.Fatalf("split: %s %s", p, r)
	}
}

// 두 서버 끝까지: 주인 세션 MCP → 일꾼 세션 확인 대기, 주인 화면 사람 → 일꾼 /input
func TestSendOtherMacEndToEnd(t *testing.T) {
	w := newMacTestServer(t)
	owner := newMacTestServer(t)
	wire(owner, w)
	r := do(owner, "POST", "/api/macs/pair", map[string]string{"code": workerCode(t, w, "worker")})
	var p struct{ ID string }
	_ = json.Unmarshal(r.Body.Bytes(), &p)
	waitState(t, owner, linkConfirm, time.Second)
	do(owner, "POST", "/api/macs/"+p.ID+"/confirm", nil)
	waitState(t, owner, linkPending, 5*time.Second)
	do(w, "POST", "/api/rtc/devices/"+w.rtc.devices[0].ID+"/approve", nil)
	waitState(t, owner, linkOnline, 20*time.Second)
	owner.macs.mu.Lock()
	short := owner.macs.recs[0].Short
	owner.macs.mu.Unlock()

	w.mu.Lock()
	w.sessions["s1"] = &Session{ID: "s1", Agent: "claude", Project: DefaultID, State: "idle", Meta: json.RawMessage(`{"id":"S-17"}`)}
	w.mu.Unlock()
	me := &Session{ID: "a", Agent: "claude", Meta: json.RawMessage(`{"id":"R-09"}`)}
	out, isErr := owner.sendOtherMac(me, "R-09", short+"·S-17", "다른 Mac에서 안녕")
	if isErr {
		t.Fatalf("보내기: %s", out)
	}
	sess := w.get("s1")
	sess.mu.Lock()
	got := append([]PendingMsg(nil), sess.Pending...)
	sess.mu.Unlock()
	if len(got) != 1 || got[0].PeerMac != owner.gitShort() || got[0].PeerFrom != "R-09" || got[0].Auto || got[0].Text != "다른 Mac에서 안녕" {
		t.Fatalf("일꾼에 걸린 글: %+v", got)
	}
	// 주인 화면의 사람: 일꾼 /input 그대로(없는 세션이면 일꾼의 404가 그대로)
	if r := do(owner, "POST", "/api/macs/"+p.ID+"/sessions/Z-99/message", map[string]string{"text": "x"}); r.Code != 404 {
		t.Fatalf("없는 세션(사람): %d %s", r.Code, r.Body)
	}
	if r := do(owner, "POST", "/api/macs/"+p.ID+"/sessions/s1/message", map[string]string{"text": strings.Repeat("a", 4001)}); r.Code != 413 {
		t.Fatalf("4000자(사람): %d", r.Code)
	}
}
