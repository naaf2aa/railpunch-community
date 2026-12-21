package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// ⑦ 일꾼 세션 알림(주인 쪽): 받을 휴대폰 고르기(viaMacs·직접 짝·승인·종류), via-off, 모양 검사, 링크당 한도,
// 알림 안 ticket 「<mac>/<sid>」·title 「M3·R-03 · …」, 바깥 평문에 Mac id·세션 id·ticket이 없음.
func TestNoteRelayOwner(t *testing.T) {
	s := newMacTestServer(t)
	const mac = "dc6ccpbkie57er2vvcf5xpu33u"
	const other = "aaaaaaaaaaaaaaaaaaaaaaaaaa"
	s.rtc.mu.Lock()
	s.rtc.devices = append(s.rtc.devices,
		rtcDevice{ID: "p1", Kind: "web", ViaMacs: true},                // direct 안 옴 → 받음
		rtcDevice{ID: "p2", Kind: "app", ViaMacs: true},                // direct에 그 일꾼 → 안 받음
		rtcDevice{ID: "p3", Kind: "app"},                               // viaMacs 꺼짐 → 안 받음
		rtcDevice{ID: "p4", Kind: "web", ViaMacs: true, Pending: true}, // 승인 전 → 안 받음
		rtcDevice{ID: "p5", Kind: "app", ViaMacs: true},                // direct에 다른 Mac만 → 받음
		rtcDevice{ID: "m9", Kind: "mac", ViaMacs: true},                // Mac 기기 → 안 받음
	)
	s.rtc.mu.Unlock()
	s.rtc.setDirect("p2", []byte(`{"t":"direct","macs":["`+mac+`"]}`))
	s.rtc.setDirect("p5", []byte(`{"t":"direct","macs":["`+other+`"]}`))
	s.macs.mu.Lock()
	s.macs.recs = append(s.macs.recs, workerRec{ID: mac, Confirmed: true, Short: "M3"})
	l := newMacLink(s.macs, mac)
	s.macs.links[mac] = l
	s.macs.mu.Unlock()

	frame := func(f noteFrame) []byte { f.T = "notify"; b, _ := json.Marshal(f); return b }
	ask := noteFrame{S: "s1", Ticket: "R-03", Kind: "ask", Title: "R-03 · 확인이 필요합니다", Body: "지워도 될까요?\n1 예 · 2 아니오", AskID: "q-7", Opts: 2}
	now := time.Now()

	m, only, ok := l.noteFor(frame(ask), now)
	if !ok || len(only) != 2 || !only["p1"] || !only["p5"] {
		t.Fatalf("받을 휴대폰: ok=%v %v", ok, only)
	}
	if m.Title != "M3·R-03 · 확인이 필요합니다" || m.ViaKey != mac+"/s1" || m.Ticket != "" || m.AskID != "q-7" || m.Opts != 2 || m.Kind != "ask" {
		t.Fatalf("알림 내용: %+v", m)
	}
	if strings.Contains(m.Tag, mac) || strings.Contains(m.Tag, "s1") || !strings.HasPrefix(m.Tag, "ask-") {
		t.Fatalf("tag에 id가 샘: %q", m.Tag)
	}

	// 감싼 내용·바깥 평문(웹 푸시·APNs)
	s.push.mu.Lock()
	k := s.push.keyFor("p1")
	s.push.mu.Unlock()
	for _, b := range [][]byte{webPushBody(m, "", k), apnsPayload(m, "", k)} {
		var outer map[string]any
		_ = json.Unmarshal(b, &outer)
		delete(outer, "e") // 암호문·nonce(base64)는 우연히 글자가 겹칠 수 있어 뺀다
		delete(outer, "n")
		ob, _ := json.Marshal(outer)
		if strings.Contains(string(ob), mac) || strings.Contains(string(ob), "R-03") || strings.Contains(string(ob), "M3") || strings.Contains(string(ob), "지워도") {
			t.Fatalf("바깥 평문에 샘: %s", ob)
		}
		var w struct{ pushSealed }
		_ = json.Unmarshal(b, &w)
		in, err := openPush(k, m.Tag, &w.pushSealed)
		if err != nil || in.Ticket != mac+"/s1" || in.AskID != "q-7" || in.Title != m.Title || !strings.Contains(in.Body, "지워도") {
			t.Fatalf("감싼 내용: %+v %v", in, err)
		}
	}

	// direct 다시 보내기: 통째로 바뀜(빈 배열이면 직접 짝 없음 → 받음), 틀린 목록은 통째로 버림(앞 목록 그대로)
	s.rtc.setDirect("p2", []byte(`{"t":"direct","macs":[]}`))
	if _, only, _ = l.noteFor(frame(ask), now); !only["p2"] {
		t.Fatalf("빈 direct 뒤 p2가 받아야: %v", only)
	}
	s.rtc.setDirect("p2", []byte(`{"t":"direct","macs":["`+mac+`"]}`))
	bad := []string{`{"macs":["` + strings.ToUpper(mac) + `"]}`, `{"macs":["x"]}`, `{"macs":"` + mac + `"}`, `{"macs":[` + strings.Repeat(`"`+other+`",`, 16) + `"` + other + `"]}`}
	for _, b := range bad {
		s.rtc.setDirect("p2", []byte(b))
		if _, only, _ = l.noteFor(frame(ask), now); only["p2"] {
			t.Fatalf("틀린 direct %s가 앞 목록을 바꿈", b)
		}
	}
	s.rtc.setDirect("p4", []byte(`{"macs":["`+other+`"]}`)) // 승인 전·Mac 기기는 받지 않는다
	s.rtc.setDirect("m9", []byte(`{"macs":["`+other+`"]}`))
	s.rtc.mu.Lock()
	_, p4 := s.rtc.direct["p4"]
	_, m9 := s.rtc.direct["m9"]
	s.rtc.mu.Unlock()
	if p4 || m9 {
		t.Fatal("승인 전·Mac 기기의 direct를 받음")
	}

	// 모양이 틀린 알림은 버림
	for _, f := range []noteFrame{
		{S: "s1", Ticket: "R-03", Kind: "ticket", Title: "R-03 · 새 티켓"},
		{S: "s1/x", Ticket: "R-03", Kind: "ask", Title: "R-03 · 확인"},
		{S: "../s1", Ticket: "R-03", Kind: "ask", Title: "R-03 · 확인"},
		{S: "s1", Ticket: "R-03", Kind: "ask", Title: "R-04 · 확인"},
		{S: "s1", Ticket: "", Kind: "done", Title: " · 끝"},
		{S: "s1", Ticket: "M1·R-03", Kind: "done", Title: "M1·R-03 · 끝"},
	} {
		if _, _, ok := l.noteFor(frame(f), now); ok {
			t.Fatalf("틀린 알림이 지나감: %+v", f)
		}
	}

	// 주인의 휴대폰별 viaMacs를 모두 끄면 보낼 곳이 없다
	s.rtc.mu.Lock()
	for i := range s.rtc.devices {
		s.rtc.devices[i].ViaMacs = false
	}
	s.rtc.mu.Unlock()
	if _, _, ok := l.noteFor(frame(ask), now); ok {
		t.Fatal("viaMacs를 다 껐는데 보냄")
	}
	s.rtc.mu.Lock()
	for i := range s.rtc.devices {
		s.rtc.devices[i].ViaMacs = true
	}
	s.rtc.mu.Unlock()

	// 일꾼 via-off(hello noVia)
	l.noVia.Store(true)
	if _, _, ok := l.noteFor(frame(ask), now); ok {
		t.Fatal("via-off인데 보냄")
	}
	l.noVia.Store(false)

	// 링크당 분당 30건(위에서 이미 쓴 몫을 비우고 잰다)
	l.notes = noteLimit{}
	for i := 0; i < notesPerMin; i++ {
		if _, _, ok := l.noteFor(frame(ask), now); !ok {
			t.Fatalf("%d번째에서 막힘", i+1)
		}
	}
	if _, _, ok := l.noteFor(frame(ask), now); ok {
		t.Fatal("한도를 넘었는데 보냄")
	}
	if _, _, ok := l.noteFor(frame(ask), now.Add(time.Minute)); !ok {
		t.Fatal("1분 뒤에도 막힘")
	}
	other2 := newMacLink(s.macs, other) // 한도는 링크마다 따로
	if !other2.notes.take(now) {
		t.Fatal("다른 링크까지 막힘")
	}
}

// ⑦ 일꾼 세션 알림(일꾼 쪽): 승인된 주인 연결이 있을 때만 질문·끝남을 올린다. 연결 끊김·via-off·승인 전·다른 종류는 올리지 않는다.
func TestNoteWorkerSends(t *testing.T) {
	s := newMacTestServer(t)
	r := s.rtc
	var mu sync.Mutex
	var got []noteFrame
	pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{})
	t.Cleanup(func() { _ = pc.Close() })
	conn := &rtcConn{r: r, device: "m1", pc: pc, sink: func(b []byte) {
		var f noteFrame
		_ = json.Unmarshal(b, &f)
		mu.Lock()
		got = append(got, f)
		mu.Unlock()
	}}
	take := func() []noteFrame {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
	m := pushMsg{Title: "R-03 · 확인이 필요합니다", Body: "질문", Ticket: "R-03", Kind: "ask", AskID: "q-1", Opts: 3}

	r.notifyMaster("s1", m) // 주인 없음
	r.mu.Lock()
	r.devices = append(r.devices, rtcDevice{ID: "m1", Kind: "mac", Pending: true})
	r.conns["m1"] = conn
	r.mu.Unlock()
	r.notifyMaster("s1", m) // 승인 전
	if n := len(take()); n != 0 {
		t.Fatalf("주인 없음·승인 전에 %d건 보냄", n)
	}
	r.mu.Lock()
	r.devices[len(r.devices)-1].Pending = false
	r.mu.Unlock()
	r.notifyMaster("s1", m)
	r.notifyMaster("s1", pushMsg{Title: "R-03 · 새 티켓 발권", Ticket: "R-03", Kind: "ticket"}) // 다른 종류
	f := take()
	if len(f) != 1 || f[0].T != "notify" || f[0].S != "s1" || f[0].Ticket != "R-03" || f[0].Kind != "ask" || f[0].AskID != "q-1" || f[0].Opts != 3 || f[0].Body != "질문" {
		t.Fatalf("올린 알림: %+v", f)
	}
	r.mu.Lock()
	r.devices[len(r.devices)-1].NoVia = true
	r.mu.Unlock()
	r.notifyMaster("s1", m) // via-off
	r.mu.Lock()
	r.devices[len(r.devices)-1].NoVia = false
	delete(r.conns, "m1") // 링크 끊김
	r.mu.Unlock()
	r.notifyMaster("s1", m)
	if n := len(take()); n != 0 {
		t.Fatalf("via-off·끊김에 %d건 보냄", n)
	}
}

// ⑦ 일꾼 세션 알림(실제 짝): 일꾼이 올린 notify가 주인 링크에 닿아 조건을 지나는지(한도 칸이 1 오름). via-off면 닿아도 버린다.
func TestNoteOverLink(t *testing.T) {
	owner, w, id, _ := pairOnline(t)
	owner.rtc.mu.Lock()
	owner.rtc.devices = append(owner.rtc.devices, rtcDevice{ID: "p1", Kind: "web", ViaMacs: true})
	owner.rtc.mu.Unlock()
	l := owner.macs.link(id)
	count := func() int { l.notes.mu.Lock(); defer l.notes.mu.Unlock(); return l.notes.cnt }
	m := pushMsg{Title: "R-03 · 답을 마쳤습니다", Body: "끝", Ticket: "R-03", Kind: "done"}
	w.rtc.notifyMaster("s1", m)
	deadline := time.Now().Add(3 * time.Second)
	for count() != 1 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if count() != 1 {
		t.Fatalf("주인에 닿지 않음: %d", count())
	}
}
