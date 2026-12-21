package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// 웹 live.ts toTicket이 meta에서 읽는 19키, iOS Models.swift Meta가 읽는 9키(1.2.1 설계 「휴대폰 세션 목록 줄이기」)
var (
	webMetaKeys = []string{"projectId", "text", "request", "createdAt", "agent", "permission", "attachments", "route",
		"dispatched", "dispatch", "tierMark", "handoffFrom", "handoffReq", "why", "parentId", "reopenOf", "group", "planId", "planSide"}
	iosMetaKeys = []string{"text", "request", "projectId", "agent", "planId", "planSide", "parentId", "reopenOf", "permission"}
)

// fullMeta: 웹 rawMeta처럼 티켓 전체를 담은 meta(화면이 읽는 키 + 낡은 사본들)
func fullMeta() json.RawMessage {
	m := map[string]any{
		"id": "R-01", "projectId": "railpunch", "text": "첫 요청 글", "request": "원 요청", "createdAt": 1765400000000,
		"agent": "claude", "permission": "auto-edit", "attachments": []string{"a.png"}, "route": map[string]any{"kind": "new"},
		"dispatched": true, "dispatch": map[string]any{"by": "auto", "why": "까닭"}, "tierMark": map[string]any{"tier": "fast"},
		"handoffFrom": "R-00", "handoffReq": "요청", "why": "넘김 까닭", "parentId": "R-00", "reopenOf": "R-00x",
		"group": "g1", "planId": "p1", "planSide": "a",
		// 화면이 meta에서 읽지 않는 낡은 사본
		"pending": []map[string]any{{"id": "m1", "text": strings.Repeat("긴 메시지 ", 200)}},
		"links":   []map[string]any{{"to": "R-02", "note": "n"}}, "outputs": []any{map[string]any{"kind": "file"}},
		"artifacts": []string{"https://x"}, "subagents": map[string]any{"total": 3}, "status": "running", "liveId": "R-01",
		"output": []string{}, "msgUnread": 2, "sessionName": "이름", "tags": []string{"t"},
	}
	b, _ := json.Marshal(m)
	return b
}

func liteServer(ss ...*Session) *Server {
	m := map[string]*Session{}
	for _, x := range ss {
		if x.subs == nil {
			x.subs = map[chan struct{}]struct{}{}
		}
		m[x.ID] = x
	}
	return &Server{msgs: &msgStore{byID: map[string]*Msg{}, order: map[string][]*Msg{}, readAt: map[string]time.Time{}}, sessions: m}
}

func getList(t *testing.T, s *Server, q string) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	s.listSessions(w, httptest.NewRequest("GET", "/api/sessions"+q, nil))
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
	}
	return w.Body.Bytes()
}

type liteResp struct {
	Same     bool                         `json:"same"`
	V        string                       `json:"v"`
	Sessions []map[string]json.RawMessage `json:"sessions"`
}

func getLite(t *testing.T, s *Server, v string) liteResp {
	t.Helper()
	var r liteResp
	if err := json.Unmarshal(getList(t, s, "?lite=1&v="+v), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLiteKeepsScreenMetaKeys(t *testing.T) {
	s := liteServer(&Session{ID: "R-01", Project: DefaultID, Prompt: "첫 요청 글", Meta: fullMeta(), CreatedAt: time.Now()})
	r := getLite(t, s, "")
	if len(r.Sessions) != 1 {
		t.Fatalf("세션 %d개", len(r.Sessions))
	}
	var got, want map[string]json.RawMessage
	if err := json.Unmarshal(r.Sessions[0]["meta"], &got); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(fullMeta(), &want)
	for _, set := range [][]string{webMetaKeys, iosMetaKeys} {
		for _, k := range set {
			if !bytes.Equal(got[k], want[k]) {
				t.Errorf("meta.%s: %s, 원래 %s", k, got[k], want[k])
			}
		}
	}
	for _, k := range []string{"pending", "links", "outputs", "artifacts", "subagents", "status", "liveId", "output", "msgUnread", "sessionName", "tags"} {
		if _, has := got[k]; has {
			t.Errorf("meta.%s가 남음(화면이 읽지 않는 낡은 사본)", k)
		}
	}
	if len(got) != len(webMetaKeys)+1 { // + rtc.ts 고르기의 id
		t.Errorf("meta 키 %d개: %v", len(got), got)
	}
	if !bytes.Equal(got["id"], want["id"]) {
		t.Errorf("meta.id: %s", got["id"])
	}
	// iOS 9키는 웹 19키 안에 든다(서버 표 하나로 둘 다 지킨다)
	for _, k := range iosMetaKeys {
		if !liteMetaKeys[k] {
			t.Errorf("iOS 키 %s가 liteMetaKeys에 없음", k)
		}
	}
	for _, k := range webMetaKeys {
		if !liteMetaKeys[k] {
			t.Errorf("웹 키 %s가 liteMetaKeys에 없음", k)
		}
	}
}

func TestLitePromptAndOutputFields(t *testing.T) {
	now := time.Now()
	s := liteServer(
		&Session{ID: "A-01", Prompt: "지시문", Meta: json.RawMessage(`{"text":"지시문"}`), CreatedAt: now, LastOut: now},
		&Session{ID: "A-02", Prompt: "지시문", CreatedAt: now.Add(-time.Second)},                                             // meta 없음
		&Session{ID: "A-03", Prompt: "지시문", Meta: json.RawMessage(`{"text":null}`), CreatedAt: now.Add(-2 * time.Second)}, // ??가 prompt로 넘어감
		&Session{ID: "A-04", Prompt: "지시문", Meta: json.RawMessage(`{"agent":"claude"}`), CreatedAt: now.Add(-3 * time.Second)},
		&Session{ID: "A-05", Prompt: "지시문", Meta: json.RawMessage(`{"text":""}`), CreatedAt: now.Add(-4 * time.Second)}, // 빈 글자도 화면은 text를 쓴다
		&Session{ID: "A-06", Prompt: "지시문", Meta: json.RawMessage(`[1,2]`), CreatedAt: now.Add(-5 * time.Second)},       // 객체가 아니면 그대로
		&Session{ID: "A-07", Prompt: "지시문", Meta: json.RawMessage(`{"text":"x"}`), CreatedAt: now.Add(-6 * time.Second), Exited: true, LastOut: now, buf: []byte("abc")},
		&Session{ID: "A-08", Prompt: "지시문", CreatedAt: now.Add(-7 * time.Second), Ended: true, LastOut: now}, // 사람이 「끝」으로 정함, 프로세스는 아직
	)
	r := getLite(t, s, "")
	by := map[string]map[string]json.RawMessage{}
	for _, x := range r.Sessions {
		var id string
		_ = json.Unmarshal(x["id"], &id)
		by[id] = x
	}
	wantPrompt := map[string]bool{"A-01": false, "A-02": true, "A-03": true, "A-04": true, "A-05": false, "A-06": true, "A-07": false, "A-08": true}
	for id, want := range wantPrompt {
		if _, has := by[id]["prompt"]; has != want {
			t.Errorf("%s: prompt 있음 %v, 바람 %v", id, has, want)
		}
	}
	if string(by["A-06"]["meta"]) != `[1,2]` {
		t.Errorf("객체 아닌 meta: %s", by["A-06"]["meta"])
	}
	for id, x := range by {
		_, lo := x["lastOutput"]
		_, ob := x["outBytes"]
		if want := id == "A-07" || id == "A-08"; lo != want || ob != want {
			t.Errorf("%s: lastOutput %v outBytes %v, 끝난(exited·ended) 세션만 바람", id, lo, ob)
		}
	}
	if string(by["A-07"]["outBytes"]) != "3" {
		t.Errorf("끝난 세션 outBytes: %s", by["A-07"]["outBytes"])
	}
	// 화면이 읽는 다른 칸은 그대로(몇 개만 표본으로)
	for _, k := range []string{"id", "project", "agent", "createdAt", "exited", "msgUnread", "typing", "exitCode"} {
		if _, has := by["A-01"][k]; !has {
			t.Errorf("A-01: %s가 빠짐", k)
		}
	}
}

func TestLiteVersion(t *testing.T) {
	x := &Session{ID: "R-01", Prompt: "p", Meta: fullMeta(), CreatedAt: time.Now(), State: "working"}
	s := liteServer(x)
	r1 := getLite(t, s, "")
	if r1.V == "" || r1.Same || len(r1.Sessions) != 1 {
		t.Fatalf("첫 응답: %+v", r1)
	}
	// 출력만 나옴: 판이 같다
	x.mu.Lock()
	x.LastOut = time.Now().Add(time.Hour)
	x.buf = append(x.buf, "출력"...)
	x.mu.Unlock()
	r2 := getLite(t, s, r1.V)
	if !r2.Same || r2.V != r1.V || r2.Sessions != nil {
		t.Fatalf("출력만 바뀌었는데 판이 바뀜: %+v", r2)
	}
	// 전체 모양 ?v=는 출력에도 바뀐다(예전 그대로, 여러 Mac 주인용)
	var f1 liteResp
	_ = json.Unmarshal(getList(t, s, "?v=x"), &f1)
	x.mu.Lock()
	x.buf = append(x.buf, "더"...)
	x.mu.Unlock()
	var f2 liteResp
	_ = json.Unmarshal(getList(t, s, "?v="+f1.V), &f2)
	if f2.Same {
		t.Fatal("전체 모양 판은 출력에도 바뀌어야 함(outBytes)")
	}
	// 상태가 바뀜: 판이 다르다
	x.mu.Lock()
	x.State = "idle"
	x.mu.Unlock()
	r3 := getLite(t, s, r1.V)
	if r3.Same || r3.V == r1.V || len(r3.Sessions) != 1 {
		t.Fatalf("상태가 바뀌었는데 같은 판: %+v", r3)
	}
	// 같은 상태를 다시 물으면 판이 같다(키 순서가 늘 같음)
	for i := 0; i < 5; i++ {
		if r := getLite(t, s, r3.V); !r.Same {
			t.Fatalf("%d번째: 같은 목록인데 판이 다름", i)
		}
	}
}

// lite 없는 모양은 예전과 바이트까지 같다
func TestListUnchangedWithoutLite(t *testing.T) {
	now := time.Now()
	s := liteServer(
		&Session{ID: "R-01", Prompt: "<a&b>", Meta: fullMeta(), CreatedAt: now, LastOut: now},
		&Session{ID: "R-02", Prompt: "p", CreatedAt: now.Add(-time.Minute), Exited: true},
	)
	s.mu.Lock()
	out := make([]Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		out = append(out, x.snapshot())
	}
	s.mu.Unlock()
	lang := "ko"
	for i := range out {
		trSnap(lang, &out[i])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	var want bytes.Buffer
	_ = json.NewEncoder(&want).Encode(out)
	if got := getList(t, s, ""); !bytes.Equal(got, want.Bytes()) {
		t.Fatalf("전체 모양이 바뀜\n got %s\nwant %s", got, want.Bytes())
	}
	b, _ := json.Marshal(out)
	var wantV bytes.Buffer
	_ = json.NewEncoder(&wantV).Encode(map[string]any{"v": sessionsVersion(b), "sessions": json.RawMessage(b)})
	if got := getList(t, s, "?v=old"); !bytes.Equal(got, wantV.Bytes()) {
		t.Fatalf("?v= 모양이 바뀜\n got %s\nwant %s", got, wantV.Bytes())
	}
	// lite=1이 아닌 값은 lite가 아니다
	if got := getList(t, s, "?lite=0"); !bytes.Equal(got, want.Bytes()) {
		t.Fatal("lite=0이 전체 모양이 아님")
	}
}

// lite가 줄이는 정도: 웹이 저장한 meta·긴 지시문을 가진 세션 30개
func TestLiteShrinks(t *testing.T) {
	var ss []*Session
	now := time.Now()
	long := strings.Repeat("세션에 맡긴 긴 지시문입니다. ", 100)
	for i := 0; i < 30; i++ {
		var m map[string]any
		_ = json.Unmarshal(fullMeta(), &m)
		m["text"] = long
		mb, _ := json.Marshal(m)
		ss = append(ss, &Session{ID: fmt.Sprintf("R-%02d", i), Prompt: long, Meta: mb, CreatedAt: now.Add(-time.Duration(i) * time.Second), LastOut: now})
	}
	s := liteServer(ss...)
	full := len(getList(t, s, ""))
	lite := len(getList(t, s, "?lite=1"))
	t.Logf("전체 %dKB → lite %dKB", full>>10, lite>>10)
	if lite*2 > full {
		t.Fatalf("lite가 절반도 줄지 않음: %d → %d", full, lite)
	}
}

func TestSessionListLog(t *testing.T) {
	var lines []string
	oldF, oldG := sessListLogf, sessListGate
	sessListLogf = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	sessListGate = &listLogGate{last: map[string]time.Time{}}
	defer func() { sessListLogf, sessListGate = oldF, oldG }()

	secret := "비밀스러운-지시문-내용"
	var ss []*Session
	for i := 0; i < 20; i++ {
		ss = append(ss, &Session{ID: fmt.Sprintf("R-%02d", i), Prompt: secret + strings.Repeat("가", 2000), Meta: json.RawMessage(`{"agent":"claude"}`), CreatedAt: time.Now().Add(-time.Duration(i) * time.Second), Exited: i < 3})
	}
	s := liteServer(ss...)
	getList(t, s, "?lite=1")
	getList(t, s, "?lite=1") // 1분 안 두 번째: 남기지 않음
	getList(t, s, "")
	if len(lines) != 1 {
		t.Fatalf("로그 %d줄: %q", len(lines), lines)
	}
	l := lines[0]
	for _, want := range []string{"세션 목록 unknown:", "lite true", "세션 20개(끝남 3)", "prompt ", "meta ", "pending ", "나머지 "} {
		if !strings.Contains(l, want) {
			t.Errorf("로그에 %q 없음: %s", want, l)
		}
	}
	if strings.Contains(l, secret) || strings.Contains(l, "긴 메시지") {
		t.Errorf("로그에 내용이 실림: %s", l)
	}
	// 다른 기기는 따로 센다
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	req = req.WithContext(context.WithValue(req.Context(), rtcAuthKey{}, "dev-abc"))
	s.listSessions(w, req)
	if len(lines) != 2 || !strings.Contains(lines[1], "device:dev-abc") || !strings.Contains(lines[1], "lite false") {
		t.Fatalf("다른 기기 줄: %q", lines)
	}
	// 64KB 이하 목록은 남기지 않는다
	sessListGate = &listLogGate{last: map[string]time.Time{}}
	lines = nil
	getList(t, liteServer(&Session{ID: "S-01", Prompt: "짧음", CreatedAt: time.Now()}), "?lite=1")
	if len(lines) != 0 {
		t.Fatalf("작은 목록인데 남김: %q", lines)
	}
	// same(판 같음)일 때도 남기지 않는다
	sessListGate = &listLogGate{last: map[string]time.Time{}}
	r := getLite(t, s, "")
	lines = nil
	sessListGate = &listLogGate{last: map[string]time.Time{}}
	getLite(t, s, r.V)
	if len(lines) != 0 {
		t.Fatalf("same인데 남김: %q", lines)
	}
}

func TestListLogGate(t *testing.T) {
	g := &listLogGate{last: map[string]time.Time{}}
	now := time.Now()
	if !g.ok("a", now) || g.ok("a", now.Add(59*time.Second)) || !g.ok("a", now.Add(61*time.Second)) {
		t.Fatal("1분 간격이 아님")
	}
	for i := 0; i < 200; i++ {
		g.ok(fmt.Sprint(i), now)
	}
	if len(g.last) > 64 {
		t.Fatalf("표가 %d개로 자람", len(g.last))
	}
	// 오래된 것만 지우고 최근 것은 남긴다
	g = &listLogGate{last: map[string]time.Time{}}
	g.ok("recent", now.Add(2*time.Minute))
	for i := 0; i < 63; i++ {
		g.ok(fmt.Sprint(i), now)
	}
	g.ok("new", now.Add(2*time.Minute))
	if _, has := g.last["recent"]; !has || len(g.last) != 2 {
		t.Fatalf("지우기: %d개, recent 남음 %v", len(g.last), g.last["recent"] != time.Time{})
	}
}

// 웹·iOS 디코드 시험용 표본(UPDATE_VECTORS=1이면 다시 만든다). 시각은 고정
func TestLiteSample(t *testing.T) {
	at := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	s := liteServer(
		&Session{ID: "R-01", Project: "railpunch", Agent: "claude", Prompt: "첫 요청 글", Meta: fullMeta(), CreatedAt: at, LastOut: at, State: "working", StateAt: at,
			Pending: []PendingMsg{{ID: "m1", From: "R-02", Text: "보낼 메시지", At: at}}, Tags: []string{"t"}},
		&Session{ID: "R-02", Project: "railpunch", Agent: "shell", Prompt: "zsh", CreatedAt: at.Add(-time.Minute)},
		&Session{ID: "R-03", Project: "railpunch", Agent: "codex", Prompt: "끝난 일", Meta: json.RawMessage(`{"text":"끝난 일","agent":"codex","status":"done"}`),
			CreatedAt: at.Add(-2 * time.Minute), LastOut: at, Exited: true, Ended: true, buf: []byte("12345")},
		// 사람이 「끝」으로 정했지만 프로세스는 아직 삶(ended만 참): lastOutput·outBytes가 남는다(웹 doneAt 규칙 exited||ended)
		&Session{ID: "R-04", Project: "railpunch", Agent: "claude", Prompt: "끝으로 정한 일", Meta: json.RawMessage(`{"text":"끝으로 정한 일","agent":"claude"}`),
			CreatedAt: at.Add(-3 * time.Minute), LastOut: at.Add(-time.Minute), Ended: true, buf: []byte("123")},
	)
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, getList(t, s, "?lite=1"), "", "  "); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..", "testdata", "sessions-lite-sample.json")
	if os.Getenv("UPDATE_VECTORS") == "1" {
		if err := os.WriteFile(path, pretty.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("표본 없음(UPDATE_VECTORS=1로 만들기): %v", err)
	}
	if !bytes.Equal(old, pretty.Bytes()) {
		t.Fatalf("표본이 지금 모양과 다름(UPDATE_VECTORS=1로 다시 만들고 웹·iOS에 알리기)\n%s", pretty.Bytes())
	}
}
