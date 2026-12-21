package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthParse(t *testing.T) {
	u, tot, ok := parseSwapUsage("total = 13312.00M  used = 12563.94M  free = 748.06M  (encrypted)")
	if !ok || tot != 13312<<20 || u < 12563<<20 || u > 12564<<20 {
		t.Fatalf("스왑: %d %d %v", u, tot, ok)
	}
	if _, _, ok := parseSwapUsage(""); ok {
		t.Fatal("빈 출력을 읽음")
	}
	if v, ok := parseLoadAvg("{ 2.10 2.35 2.50 }\n"); !ok || v != 2.10 {
		t.Fatalf("부하(macOS): %v", v)
	}
	if v, ok := parseLoadAvg("0.50 0.40 0.30 3/900 1234\n"); !ok || v != 0.5 {
		t.Fatalf("부하(Linux): %v", v)
	}
	b := parsePmset("Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t18%; discharging; 1:02 remaining present: true\n")
	if b == nil || b.Pct != 18 || b.OnAC || b.Charging {
		t.Fatalf("배터리(빠짐): %+v", b)
	}
	b = parsePmset("Now drawing from 'AC Power'\n -InternalBattery-0 (id=1)\t85%; charging; 0:40 remaining present: true\n")
	if b == nil || !b.OnAC || !b.Charging {
		t.Fatalf("배터리(충전): %+v", b)
	}
	if parsePmset("Now drawing from 'AC Power'\n") != nil {
		t.Fatal("데스크톱인데 배터리가 생김")
	}
	if parsePSI("some avg10=12.00 avg60=1 avg300=1 total=1\nfull avg10=0.00 avg60=0 avg300=0 total=0\n") != 2 ||
		parsePSI("some avg10=50 a\nfull avg10=20 a\n") != 4 || parsePSI("some avg10=0.10 a\nfull avg10=0 a\n") != 1 {
		t.Fatal("PSI 단계가 틀림")
	}
	if u, tot, ok := parseMeminfoSwap("SwapTotal:  1000 kB\nSwapFree:   250 kB\n"); !ok || tot != 1024000 || u != 768000 {
		t.Fatalf("meminfo: %d %d", u, tot)
	}
	ps := parsePS("  1     0  1000  0.0 /sbin/launchd\n 10     1  2048  1.5 /x/hatch-server hold /s/a.sock 100 30 -- claude\n 11    10 204800 30.0 claude --x\n 12    11  4096  2.0 node mcp\n 20     1  9999  9.0 other\nbad line\n")
	if len(ps) != 5 {
		t.Fatalf("ps 줄 수: %d", len(ps))
	}
	use := sessionUse(ps, map[string][2]string{"/s/a.sock": {"s1", "R-03"}, "/s/gone.sock": {"s2", "R-04"}})
	if len(use) != 1 || use[0].Ticket != "R-03" || use[0].RSSMB != (2048+204800+4096)/1024 || use[0].CPU != 33.5 {
		t.Fatalf("세션 사용량: %+v", use)
	}
}

func TestHealthEvaluate(t *testing.T) {
	c := healthCfg{}.withDefaults()
	x := sysSample{MemPressure: 4, SwapUsed: 85, SwapTotal: 100, HasSwap: true,
		Disks: []diskStat{{Path: "/", Free: 2 << 30, Total: 500 << 30}}, Load1: 20, HasLoad: true, Cores: 8,
		Batt: &battStat{Pct: 19}}
	got := map[string]string{}
	for _, m := range evaluate(c, x, false) {
		got[m.Name] = m.State
	}
	want := map[string]string{"memPressure": "bad", "swap": "ok", "disk:/": "bad", "load": "ok", "battery": "warn"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, 기대 %q", k, got[k], v)
		}
	}
	x.Batt = &battStat{Pct: 19, OnAC: true}
	for _, m := range evaluate(c, x, true) {
		if m.Name == "battery" && m.State != "ok" {
			t.Error("전원이 꽂혀 있으면 배터리는 ok여야 함")
		}
		if m.Name == "load" && m.State != "warn" {
			t.Error("5분 내내 높은 부하는 warn")
		}
	}
}

// 불변식(S7): 2번 연속일 때만 바꾸고, 올라갈 때 한 번 알리고, 같은 지표는 1시간 안에 다시 알리지 않으며(더 나빠지면 알림),
// 회복하면 한 번 알린다. 지표를 못 재면 그 지표만 빠진다.
func TestHealthTick(t *testing.T) {
	var sent []pushMsg
	cur := sysSample{MemPressure: 1, Cores: 8}
	h := &health{cfg: healthCfg{}.withDefaults(), probe: func() sysSample { return cur }, send: func(m pushMsg) { sent = append(sent, m) },
		socks: func() map[string][2]string { return nil }, mem: map[string]*metricMem{}}
	now := time.Now()
	step := func() { h.tick(now); now = now.Add(healthEvery) }
	step()
	step()
	cur.MemPressure = 2
	step()
	if len(sent) != 0 {
		t.Fatal("한 번 나온 경고로 알림")
	}
	step()
	if len(sent) != 1 || sent[0].Kind != "health" || !strings.Contains(sent[0].Body, "메모리 압박 경고") {
		t.Fatalf("경고 알림이 틀림: %+v", sent)
	}
	cur.MemPressure = 1
	step()
	step()
	if len(sent) != 2 || !strings.Contains(sent[1].Title, "회복") {
		t.Fatalf("회복 알림이 없음: %+v", sent)
	}
	cur.MemPressure = 2 // 1시간 안에 다시 경고: 보내지 않음
	step()
	step()
	if len(sent) != 2 {
		t.Fatalf("1시간 안에 같은 경고를 다시 보냄: %d", len(sent))
	}
	cur.MemPressure = 4 // 더 나빠짐: 보냄
	step()
	step()
	if len(sent) != 3 || !strings.Contains(sent[2].Body, "위험") {
		t.Fatalf("더 나빠졌는데 알리지 않음: %+v", sent)
	}
	// 못 재면(0) 그 지표만 빠지고 상태를 바꾸지 않는다
	cur.MemPressure = 0
	step()
	step()
	h.mu.Lock()
	snap := h.snapshotLocked()
	h.mu.Unlock()
	if _, ok := snap["metrics"].(map[string]any)["memPressure"]; ok || len(sent) != 3 {
		t.Fatalf("못 잰 지표가 남거나 알림이 감: %v", snap["metrics"])
	}
	// 회복 알림 끔
	off := false
	h2 := &health{cfg: healthCfg{Recover: &off}.withDefaults(), probe: func() sysSample { return cur }, send: func(m pushMsg) { sent = append(sent, m) },
		socks: func() map[string][2]string { return nil }, mem: map[string]*metricMem{}}
	n := len(sent)
	for _, p := range []int{2, 2, 1, 1} {
		cur.MemPressure = p
		h2.tick(now)
		now = now.Add(healthEvery)
	}
	if len(sent) != n+1 {
		t.Fatalf("회복 알림을 껐는데 보냄: %d", len(sent)-n)
	}
}

func TestSystemAPI(t *testing.T) {
	cur := sysSample{MemPressure: 2, SwapUsed: 50, SwapTotal: 100, HasSwap: true, Cores: 4, Load1: 1, HasLoad: true,
		Disks: []diskStat{{Path: "/", Free: 100 << 30, Total: 500 << 30}},
		Procs: parsePS(" 10 1 1048576 5.0 x hold /s/a.sock 1 1 -- claude\n")}
	h := &health{cfg: healthCfg{}.withDefaults(), probe: func() sysSample { return cur }, send: func(pushMsg) {},
		socks: func() map[string][2]string { return map[string][2]string{"/s/a.sock": {"s1", "R-03"}} }, mem: map[string]*metricMem{}}
	now := time.Now()
	h.tick(now)
	h.tick(now.Add(healthEvery))
	s := &Server{health: h}
	w := httptest.NewRecorder()
	s.systemStatus(w, httptest.NewRequest("GET", "/api/system", nil))
	var out struct {
		State   string                     `json:"state"`
		Metrics map[string]json.RawMessage `json:"metrics"`
		Sess    []sessUse                  `json:"sessions"`
		Hist    []map[string]any           `json:"history"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.State != "warn" || out.Metrics["memPressure"] == nil || out.Metrics["disk"] == nil || len(out.Hist) != 2 || len(out.Sess) != 1 || out.Sess[0].RSSMB != 1024 {
		t.Fatalf("응답이 틀림: %s", w.Body.String())
	}
}

// 열쇠 없는 구독에는 건강 알림도 일반 문구만 간다(S5).
func TestHealthPushGeneric(t *testing.T) {
	m := pushMsg{Title: "Mac · 상태 확인 필요", Body: "메모리 압박 위험 · 큰 세션 R-03 2.1GB", Tag: "health", Kind: "health"}
	b := string(webPushBody(m, "", nil))
	if strings.Contains(b, "R-03") || strings.Contains(b, "메모리") || !strings.Contains(b, "Mac 상태 확인이 필요합니다") {
		t.Fatalf("열쇠 없는 건강 알림이 틀림: %s", b)
	}
	if got := trParts("en", m.Body); strings.Contains(got, "메모리") || strings.Contains(got, "큰 세션") {
		t.Fatalf("영어 번역이 빠짐: %s", got)
	}
}

// 1.2.1 서버 상태 화면: Railpunch 자신·주인 없는 보관 프로세스(아는 소켓만), 세션 추이, 사람 화면에만 이름·상태
func TestHealthRailpunchUse(t *testing.T) {
	procs := []procStat{
		{PID: 10, PPID: 1, RSSKB: 200 << 10, Cmd: "/x/hatch-server -addr 127.0.0.1:4317"},
		{PID: 20, PPID: 1, RSSKB: 10 << 10, Cmd: "/x/hatch-server hold /s/sock/live.sock 100 30 -- claude 비밀 지시문"},
		{PID: 21, PPID: 20, RSSKB: 300 << 10, Cmd: "claude"},
		{PID: 30, PPID: 1, RSSKB: 5 << 10, Cmd: "/x/hatch-server hold /s/sock/old.sock 100 30 -- codex"},
		{PID: 31, PPID: 30, RSSKB: 95 << 10, Cmd: "codex"},
		{PID: 40, PPID: 1, RSSKB: 50 << 10, Cmd: "/y/hatch-server hold /other/sock/z.sock 100 30 -- claude"}, // 다른 서버의 것
		{PID: 50, PPID: 1, RSSKB: 1 << 10, Cmd: "grep hold /s/sock/old.sock"},                                // 「hold」가 둘째 낱말이 아님
	}
	live := map[string][2]string{"/s/sock/live.sock": {"R-1", "R-1"}}
	use := sessionUse(procs, live)
	if len(use) != 1 || use[0].RSSMB != 310 {
		t.Fatalf("세션 사용: %+v", use)
	}
	known := map[string]string{"/s/sock/live.sock": "R-1", "/s/sock/old.sock": "R-7"}
	r := railpunchUse(procs, 10, "/x/hatch-server", live, known, use)
	if r.ServerMB != 200 || r.SessionsMB != 310 || len(r.Orphans) != 1 || r.Orphans[0] != (orphanUse{PID: 30, RSSMB: 100, ID: "R-7"}) {
		t.Fatalf("railpunch: %+v", r)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "sock") || strings.Contains(string(b), "지시문") || strings.Contains(string(b), "hatch-server") {
		t.Fatalf("명령줄이 실림: %s", b)
	}

	// 추이: 5분 전에는 grow 없음, 10분 뒤 늘어난 만큼
	h := &health{}
	t0 := time.Now()
	for i := 0; i <= 25; i++ {
		h.recordUseLocked(t0.Add(time.Duration(i)*healthEvery), []sessUse{{ID: "R-1", RSSMB: int64(100 + 10*i)}, {ID: "R-2", RSSMB: 5}})
	}
	if g, sp := growOf(h.useHis["R-1"][:5], t0.Add(4*healthEvery)); g != nil || len(sp) != 5 {
		t.Fatalf("짧은 기록 grow: %v %v", g, sp)
	}
	now := t0.Add(25 * healthEvery)
	g, sp := growOf(h.useHis["R-1"], now)
	if g == nil || *g != 200 || len(sp) != 21 || sp[len(sp)-1] != 350 {
		t.Fatalf("grow: %v %v", g, sp)
	}
	h.recordUseLocked(now.Add(healthEvery), []sessUse{{ID: "R-1", RSSMB: 1}})
	if _, ok := h.useHis["R-2"]; ok {
		t.Fatal("사라진 세션 기록이 남음")
	}
	if parseMeminfoTotal("MemTotal:       16384000 kB\nMemFree: 1 kB\n") != 16384000*1024 {
		t.Fatal("MemTotal")
	}
}

func TestSystemStatusScreenOnly(t *testing.T) {
	s, _, to, _, _ := newMsgServer(t)
	to.State = "working"
	s.rtc = &RTC{devices: []rtcDevice{{ID: "phone1", Kind: "app"}, {ID: "boss", Kind: "mac"}, {ID: "old1"}}}
	s.health = &health{use: []sessUse{{ID: "R-02", Ticket: "R-02", RSSMB: 900}}, rail: railUse{ServerMB: 80, Orphans: []orphanUse{{PID: 7, RSSMB: 3, ID: "R-9"}}}, mem: map[string]*metricMem{}}
	get := func(actor string) string {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/system", nil)
		if strings.HasPrefix(actor, "device:") {
			r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
		} else {
			r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		}
		s.systemStatus(rec, r)
		return rec.Body.String()
	}
	kcMu.Lock()
	kcState, kcDeniedAt = "denied", time.Now() // ⑨ 위키 열쇠 거부 한 줄도 사람 화면에만
	kcMu.Unlock()
	t.Cleanup(func() { kcMu.Lock(); kcState = ""; kcMu.Unlock() })
	for _, a := range []string{"mac", "device:phone1"} {
		b := get(a)
		if !strings.Contains(b, `"state":"working"`) || !strings.Contains(b, `"agent":"claude"`) || !strings.Contains(b, `"serverMB":80`) || !strings.Contains(b, `"pid":7`) || !strings.Contains(b, `"wikiKey":{"msg":"키체인 접근을 허락해야`) {
			t.Fatalf("%s: %s", a, b)
		}
	}
	for _, a := range []string{"device:boss", "device:old1", "unknown"} {
		b := get(a)
		if strings.Contains(b, `"agent"`) || strings.Contains(b, "railpunch") || strings.Contains(b, "wikiKey") || !strings.Contains(b, `"rssMB":900`) {
			t.Fatalf("%s에 새 칸이 실림: %s", a, b)
		}
	}
}

// 스왑은 판정하지 않는다(12/10): 주의·위험은 메모리 압박으로만, 스왑은 숫자만
func TestHealthSwapNotJudged(t *testing.T) {
	c := healthCfg{}.withDefaults()
	worst := func(x sysSample) (string, string) {
		top, swap := stOK, ""
		for _, m := range evaluate(c, x, false) {
			if stRank(m.State) > stRank(top) {
				top = m.State
			}
			if m.Name == "swap" {
				swap = m.State
			}
		}
		return top, swap
	}
	for _, tc := range []struct {
		name     string
		pressure int
		used     int64
		want     string
	}{
		{"스왑 78%·압박 정상", 1, 78, stOK},
		{"스왑 99%·압박 정상", 1, 99, stOK},
		{"압박 2", 2, 10, stWarn},
		{"압박 4", 4, 10, stBad},
	} {
		x := sysSample{MemPressure: tc.pressure, SwapUsed: tc.used, SwapTotal: 100, HasSwap: true}
		top, swap := worst(x)
		if top != tc.want || swap != stOK {
			t.Errorf("%s: 전체 %q 스왑 %q, 기대 %q·ok", tc.name, top, swap, tc.want)
		}
	}
}
