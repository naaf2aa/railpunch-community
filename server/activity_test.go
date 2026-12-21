package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Live Activity: 0→1이면 start 토큰으로 켜고, 바뀌면 update, 0이 되면 end 뒤 토큰을 지운다. 서버를 막 켰을 때는 보내지 않는다.
func TestActivityTick(t *testing.T) {
	dir := t.TempDir()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	_ = os.WriteFile(filepath.Join(dir, "AuthKey_TEST.p8"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600)
	cfg, _ := json.Marshal(apnsConfig{KeyID: "KEY123", TeamID: "TEAM456", KeyFile: "AuthKey_TEST.p8"})
	_ = os.WriteFile(filepath.Join(dir, "apns.json"), cfg, 0o600)

	type hit struct {
		tok string
		aps map[string]any
	}
	var mu sync.Mutex
	var hits []hit
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apns-push-type") != "liveactivity" || r.Header.Get("apns-topic") != "ch.railpun.app.push-type.liveactivity" {
			t.Errorf("머리글이 틀림: %v", r.Header)
		}
		var body struct {
			Aps map[string]any `json:"aps"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		hits = append(hits, hit{strings.TrimPrefix(r.URL.Path, "/3/device/"), body.Aps})
		mu.Unlock()
	})
	take := func() []hit {
		mu.Lock()
		defer mu.Unlock()
		out := hits
		hits = nil
		return out
	}

	s := &Server{push: loadPush(dir), sessions: map[string]*Session{}}
	p := s.push
	p.apns.hosts = map[string]string{"sandbox": "https://apns.test", "production": "https://apns.test"}
	p.apns.client.Transport = handlerTransport{h}
	start, upd := strings.Repeat("aa", 32), strings.Repeat("bb", 32)
	p.Acts = []actToken{{Token: start, Env: "sandbox", Kind: "start", Member: ownerID}}

	now := time.Now()
	s.activityTick(now) // 처음: 기억만
	if n := len(take()); n != 0 {
		t.Fatalf("처음 본 상태에 보냄: %d", n)
	}

	sess := &Session{ID: "s1", State: "waiting", StateAt: now, Wait: &Wait{Kind: "permission", Text: "Bash 실행 허락"}, Meta: json.RawMessage(`{"id":"R-03","text":"위젯 만들기"}`)}

	// 12/7: 데스크톱 화면을 쓰는 중이면 시작하지 않는다(보통 알림과 같은 규칙)
	p.desk[ownerID] = time.Now()
	s.sessions["s1"] = sess
	s.activityTick(now.Add(500 * time.Millisecond))
	if n := len(take()); n != 0 {
		t.Fatalf("데스크톱을 쓰는 중인데 시작함: %d", n)
	}
	delete(p.desk, ownerID)
	delete(s.sessions, "s1")
	s.activityTick(now.Add(time.Second)) // 답할 것 0으로 돌아감(update 토큰이 없어 보낼 것 없음)
	if n := len(take()); n != 0 {
		t.Fatalf("0으로 돌아갈 때 보냄: %d", n)
	}

	s.sessions["s1"] = sess
	s.activityTick(now.Add(2 * time.Second))
	got := take()
	if len(got) != 1 || got[0].tok != start || got[0].aps["event"] != "start" || got[0].aps["attributes-type"] != "AskAttributes" {
		t.Fatalf("start가 틀림: %+v", got)
	}
	if got[0].aps["input-push-token"] != float64(1) {
		t.Errorf("start에 input-push-token이 없음: %v", got[0].aps)
	}
	cs, _ := got[0].aps["content-state"].(map[string]any)
	// B-1(12/5): 개수와 티켓 번호만. 제목·질문·종류는 빈 값(앱이 키를 읽으므로 키는 남김)
	if cs["count"] != float64(1) || cs["ticket"] != "R-03" || cs["title"] != "" || cs["text"] != "" || cs["kind"] != "" {
		t.Errorf("content-state가 틀림: %v", cs)
	}
	if al, _ := got[0].aps["alert"].(map[string]any); al["body"] != "" {
		t.Errorf("start alert에 질문이 실림: %v", al)
	}

	// 앱이 켜진 활동의 토큰을 올렸다. 같은 상태면 다시 보내지 않는다.
	p.Acts = append(p.Acts, actToken{Token: upd, Env: "sandbox", Kind: "update", Member: ownerID})
	s.activityTick(now.Add(4 * time.Second))
	if n := len(take()); n != 0 {
		t.Fatalf("바뀐 것이 없는데 보냄: %d", n)
	}

	// 질문만 바뀌면 보낼 것이 없다(질문을 싣지 않으므로)
	sess.Wait = &Wait{Kind: "question", Text: "어느 쪽으로 할까요"}
	s.activityTick(now.Add(5 * time.Second))
	if n := len(take()); n != 0 {
		t.Fatalf("질문만 바뀌었는데 보냄: %d", n)
	}
	// 개수가 바뀌면 update
	s.sessions["s2"] = &Session{ID: "s2", State: "waiting", StateAt: now.Add(5 * time.Second), Wait: &Wait{Kind: "permission", Text: "x"}, Meta: json.RawMessage(`{"id":"R-04"}`)}
	s.activityTick(now.Add(6 * time.Second))
	got = take()
	if len(got) != 1 || got[0].tok != upd || got[0].aps["event"] != "update" {
		t.Fatalf("update가 틀림: %+v", got)
	}

	// 0이 되면 바로 끝내지 않고 "답할 것 0"으로 고친다(actGrace 동안 새 요청이 오면 같은 활동을 고쳐 쓴다).
	sess.State, sess.Wait = "idle", nil
	delete(s.sessions, "s2")
	s.activityTick(now.Add(8 * time.Second))
	got = take()
	if len(got) != 1 || got[0].tok != upd || got[0].aps["event"] != "update" {
		t.Fatalf("0이 됐을 때 update가 틀림: %+v", got)
	}
	if cs, _ := got[0].aps["content-state"].(map[string]any); cs["count"] != float64(0) {
		t.Errorf("0이 됐는데 count가 %v", cs["count"])
	}

	// 유예 안에 새 요청이 오면 start가 아니라 같은 활동을 update로 고친다.
	sess.State, sess.Wait = "waiting", &Wait{Kind: "permission", Text: "또 허락"}
	s.activityTick(now.Add(10 * time.Second))
	got = take()
	if len(got) != 1 || got[0].tok != upd || got[0].aps["event"] != "update" {
		t.Fatalf("유예 안 새 요청이 update가 아님: %+v", got)
	}

	// 다시 0이 되고 유예가 지나면 끝낸다.
	sess.State, sess.Wait = "idle", nil
	s.activityTick(now.Add(12 * time.Second))
	if got = take(); len(got) != 1 || got[0].aps["event"] != "update" {
		t.Fatalf("두 번째 0이 update가 아님: %+v", got)
	}
	s.activityTick(now.Add(12*time.Second + actGrace - time.Second))
	if n := len(take()); n != 0 {
		t.Fatalf("유예 전에 보냄: %d", n)
	}
	s.activityTick(now.Add(12*time.Second + actGrace))
	got = take()
	if len(got) != 1 || got[0].aps["event"] != "end" || got[0].aps["dismissal-date"] == nil {
		t.Fatalf("end가 틀림: %+v", got)
	}
	for _, a := range p.Acts {
		if a.Token == upd {
			t.Error("끝난 활동의 토큰을 지우지 않음")
		}
	}

	// '확인 필요' 알림을 끈 구성원에게는 보내지 않는다.
	p.Prefs = map[string]*PushPrefs{ownerID: {Off: map[string]bool{"ask": true}}}
	sess.State, sess.Wait = "waiting", &Wait{Kind: "permission", Text: "다시"}
	s.activityTick(now.Add(20*time.Second + actGrace))
	if n := len(take()); n != 0 {
		t.Fatalf("알림을 껐는데 보냄: %d", n)
	}

	if got := take(); len(got) != 0 {
		t.Fatalf("알림을 껐는데 보냄(2): %d", len(got))
	}
}

func TestActStartLimit(t *testing.T) {
	p := &Push{}
	now := time.Now()
	for i := 0; i < actStartMax; i++ {
		if !p.startAllowed(now.Add(time.Duration(i) * time.Minute)) {
			t.Fatalf("%d번째 시작을 막음", i+1)
		}
	}
	if p.startAllowed(now.Add(10 * time.Minute)) {
		t.Fatal("한도를 넘었는데 허락함")
	}
	if !p.startAllowed(now.Add(actStartWindow + time.Minute)) {
		t.Fatal("한 시간이 지났는데 막음")
	}
}

// 12/13 실기 B7: railpunch_ask 질문만 열린 세션(state working, wait 없음)도 답할 것으로 센다. 맨 앞은 먼저 기다린 쪽(권한은 StateAt, 질문은 Ask.At)
func TestAskSummaryCountsSessionAsk(t *testing.T) {
	srv := testServer()
	now := time.Now()
	q := &Session{ID: "A-01", State: "working", StateAt: now.Add(-time.Hour), Ask: &SessionAsk{ID: "q1", Question: "어느 쪽?", At: now.Add(-2 * time.Minute)}, subs: map[chan struct{}]struct{}{}}
	w := &Session{ID: "A-02", State: "waiting", Wait: &Wait{Kind: "permission"}, StateAt: now.Add(-time.Minute), subs: map[chan struct{}]struct{}{}}
	gone := &Session{ID: "A-03", State: "working", Ended: true, Ask: &SessionAsk{ID: "q2", Question: "끝난 세션", At: now.Add(-time.Hour)}, subs: map[chan struct{}]struct{}{}}
	idle := &Session{ID: "A-04", State: "working", subs: map[chan struct{}]struct{}{}}
	srv.sessions[q.ID], srv.sessions[w.ID], srv.sessions[gone.ID], srv.sessions[idle.ID] = q, w, gone, idle
	st := srv.askSummary()
	if st.Count != 2 {
		t.Fatalf("askSummary %d, 질문 세션과 권한 세션 둘이어야 함(끝난 세션·일만 하는 세션은 뺌)", st.Count)
	}
	if st.Ticket != "A-01" {
		t.Fatalf("맨 앞 %q, 질문이 2분 전·권한이 1분 전이니 A-01이어야 함(질문 세션의 옛 StateAt 1시간 전으로 줄 세우지 않음)", st.Ticket)
	}
	// 질문과 권한 창이 함께 있어도 한 번만
	q.Wait, q.State = &Wait{Kind: "permission"}, "waiting"
	if st := srv.askSummary(); st.Count != 2 {
		t.Fatalf("질문+권한 한 세션을 두 번 셈: %d", st.Count)
	}
}

// 12/13 R-20: Codex 「훅 다시 믿기」(wait kind hooks)는 답할 것으로 세지 않는다(iOS·웹과 같게, DESIGN 12/10). 그 세션에 질문이 열려 있으면 질문으로는 센다
func TestAskSummarySkipsHooksTrust(t *testing.T) {
	srv := testServer()
	now := time.Now()
	h := &Session{ID: "C-01", Agent: "codex", State: "waiting", Wait: &Wait{Kind: "hooks", Manual: true}, StateAt: now.Add(-time.Minute), subs: map[chan struct{}]struct{}{}}
	srv.sessions[h.ID] = h
	if st := srv.askSummary(); st.Count != 0 {
		t.Fatalf("훅 다시 믿기를 셈: %d", st.Count)
	}
	h.Ask = &SessionAsk{ID: "q1", Question: "어느 쪽?", At: now}
	if st := srv.askSummary(); st.Count != 1 || st.Ticket != "C-01" {
		t.Fatalf("훅 믿기 중 열린 질문을 세지 않음: %d %q", st.Count, st.Ticket)
	}
}

// 12/13 R-959 nit ②: 이지 비서 세션의 권한 창·질문은 답할 것으로 세지 않는다(iOS LiveAsk와 같게)
func TestAskSummarySkipsAssistant(t *testing.T) {
	srv := testServer()
	now := time.Now()
	a := &Session{ID: "E-01", Kind: easyKind, State: "waiting", Wait: &Wait{Kind: "permission"}, StateAt: now, Ask: &SessionAsk{ID: "q1", Question: "비서 질문", At: now}, subs: map[chan struct{}]struct{}{}}
	srv.sessions[a.ID] = a
	if st := srv.askSummary(); st.Count != 0 {
		t.Fatalf("이지 비서를 셈: %d", st.Count)
	}
}
