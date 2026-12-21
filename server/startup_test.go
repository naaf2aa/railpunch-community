package main

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testCfg(home string) serverCfg {
	return serverCfg{Addr: "127.0.0.1:0", Root: filepath.Join(home, "Railpunch"), Origins: "http://localhost:5179",
		Home: home, State: filepath.Join(home, ".hatch"), DefDir: filepath.Join(home, "기본")}
}

// 불변식(S19): 실제 시작과 같은 newServer가 빈 상태 폴더에서 패닉 없이 서고, 다시 만들어도(다시 켜기) 같은 토큰을 쓴다.
// 12/5 켤 때 restorePending이 메시지함을 읽기 전에 불려 패닉이 났다. 각 부분 시험은 그 순서를 잡지 못했다.
func TestNewServerEmptyState(t *testing.T) {
	useKeychain, sealKey = false, nil
	home := t.TempDir()
	s, err := newServer(testCfg(home))
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"msgs": s.msgs, "push": s.push, "pii": s.pii, "wiki": s.wiki, "pins": s.pins, "shelf": s.shelf, "health": s.health, "mux": s.mux, "plans": s.plans} {
		if v == nil || (func() bool { b, _ := json.Marshal(v); return string(b) == "null" })() {
			t.Errorf("%s가 준비되지 않음", name)
		}
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/health", nil))
	if w.Code != 200 {
		t.Fatalf("/api/health %d", w.Code)
	}
	if s.wiki.root != filepath.Join(home, "Railpunch", "위키") {
		t.Fatalf("시험이 실제 위키를 건드림: %s", s.wiki.root)
	}
	s2, err := newServer(testCfg(home))
	if err != nil || s2.token != s.token {
		t.Fatalf("다시 만들 때 토큰이 바뀜 또는 실패: %v", err)
	}
}

// 불변식(S19): 대기 메시지가 남은 상태로 다시 켜면, 살아 있는 세션에는 Pending으로 되살리고 끝난 세션 것은 expired로 바꾼다.
func TestNewServerRestoresPending(t *testing.T) {
	useKeychain, sealKey = false, nil
	home := t.TempDir()
	cfg := testCfg(home)
	_ = os.MkdirAll(filepath.Join(cfg.State, "messages"), 0o700)

	// 살아 있는 세션 흉내: 보관 프로세스 대신 소켓만 열어 둔다(유닉스 소켓 주소 길이 때문에 짧은 /tmp 폴더)
	sd, err := os.MkdirTemp("/tmp", "rpt")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sd)
	sock := filepath.Join(sd, "a.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()

	now := time.Now()
	recs := []sessRec{
		{ID: "R-02", Project: DefaultID, Agent: "claude", Meta: json.RawMessage(`{"id":"R-02"}`), CreatedAt: now, LastOut: now, State: "idle", Sock: sock},
		{ID: "R-03", Project: DefaultID, Agent: "claude", Meta: json.RawMessage(`{"id":"R-03"}`), CreatedAt: now, LastOut: now}, // 소켓 없음 → 끝난 세션
	}
	b, _ := json.Marshal(recs)
	if err := os.WriteFile(filepath.Join(cfg.State, "sessions.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	lines := []Msg{
		{ID: "m1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "치는 중이라 기다린 것", At: now, Status: msgStAuto, Reason: "typing"},
		{ID: "m2", Project: DefaultID, From: "R-01", To: "R-03", ToSession: "R-03", Text: "끝난 세션에 걸린 것", At: now, Status: msgStPend},
		{ID: "m3", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "이미 간 것", At: now, Status: msgStSent},
	}
	var jl []byte
	for _, m := range lines {
		x, _ := json.Marshal(m)
		jl = append(append(jl, x...), '\n')
	}
	if err := os.WriteFile(projFile(filepath.Join(cfg.State, "messages"), DefaultID), jl, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := newServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r2 := s.get("R-02")
	if r2 == nil || r2.snapshot().Exited {
		t.Fatal("살아 있는 세션을 이어받지 못함")
	}
	p := r2.snapshot().Pending
	if len(p) != 1 || p[0].ID != "m1" || !p[0].Auto || p[0].Reason != "typing" {
		t.Fatalf("대기 메시지가 되살아나지 않음: %+v", p)
	}
	if st := s.msgs.byID["m2"].Status; st != msgStExpire {
		t.Fatalf("끝난 세션 대기 메시지: %s", st)
	}
	if len(s.get("R-03").snapshot().Pending) != 0 {
		t.Fatal("끝난 세션에 대기열이 생김")
	}
}
