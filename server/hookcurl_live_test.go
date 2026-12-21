//go:build darwin || linux

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// 서버가 만든 명령 글 그대로를 /bin/sh로 실제 curl에 돌려, 진짜 훅 처리(s.hook)가 받는지 본다(새 꼴은 /usr/bin/curl 8.3+일 때만).
func TestHookCmdsLive(t *testing.T) {
	usageTestIsolate(t)
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("sh 없음")
	}
	forms := []bool{false}
	if sysCurlNew() {
		forms = append(forms, true)
	}
	for _, nw := range forms {
		c := buildHookCmds(nw)
		sess := &Session{ID: "s1", Agent: "claude", hookToken: "tok-live-7f3a", Meta: json.RawMessage(`{"id":"R-03"}`), subs: map[chan struct{}]struct{}{}}
		s := &Server{sessions: map[string]*Session{"s1": sess}, push: loadPush(t.TempDir()), pii: &PII{}, plans: loadPlans(t.TempDir())}
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/hook/{id}", s.hook)
		srv := httptest.NewServer(mux)
		run := func(cmd, stdin string, args ...string) {
			t.Helper()
			x := exec.Command("/bin/sh", append([]string{"-c", cmd, "railpunch"}, args...)...)
			x.Env = append(os.Environ(), "HATCH_HOOK_TOKEN=tok-live-7f3a", "HATCH_HOOK_URL="+srv.URL+"/api/hook/s1")
			x.Stdin = strings.NewReader(stdin)
			out, err := x.CombinedOutput()
			if err != nil {
				t.Fatalf("new=%v %v: %s", nw, err, out)
			}
			if cmd == c.status && len(out) != 0 {
				t.Fatalf("new=%v statusLine이 화면에 글을 냄: %q", nw, out)
			}
		}
		state := func() string { sess.mu.Lock(); defer sess.mu.Unlock(); return sess.State }
		run(c.hook, `{"hook_event_name":"UserPromptSubmit","session_id":"x"}`)
		if state() != "working" {
			t.Fatalf("new=%v 훅이 닿지 않음: %q", nw, state())
		}
		run(c.notify, "", `{"type":"agent-turn-complete"}`) // Claude 세션이라 notify는 Stop으로 처리
		if state() != "idle" {
			t.Fatalf("new=%v notify가 닿지 않음: %q", nw, state())
		}
		r5 := time.Now().Add(time.Hour).Unix()
		run(c.status, `{"rate_limits":{"five_hour":{"used_percentage":12,"resets_at":`+jsonNum(float64(r5))+`}}}`)
		if g := usageNow(time.Now()); len(g) != 1 || g[0].Windows[0].UsedPct != 12 {
			t.Fatalf("new=%v statusLine이 닿지 않음: %+v", nw, g)
		}
		// 틀린 토큰이면 서버가 401 → 훅은 조용히 끝나고 상태는 그대로
		bad := exec.Command("/bin/sh", "-c", c.hook)
		bad.Env = append(os.Environ(), "HATCH_HOOK_TOKEN=wrong", "HATCH_HOOK_URL="+srv.URL+"/api/hook/s1")
		bad.Stdin = strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`)
		if out, err := bad.CombinedOutput(); err != nil || len(out) != 0 || state() != "idle" {
			t.Fatalf("new=%v 틀린 토큰: %v %q %q", nw, err, out, state())
		}
		srv.Close()
		usageStore.Lock()
		usageStore.m = nil
		usageStore.Unlock()
	}
}
