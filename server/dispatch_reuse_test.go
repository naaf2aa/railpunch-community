package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// 1.1.4: 「알아서」는 사용자가 세션을 고르지 않아도 틀린 세션에 보내지 않는다.
// 디스패처(모델)가 어떤 번호를 reuse로 줘도 서버 뒤거르기가 안전한 쉬는 에이전트 세션만 남긴다.
func TestDispatchReuseOnlySafeSessions(t *testing.T) {
	st := t.TempDir()
	withStateRoot(t, st)
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: st, DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	meta := func(id string) json.RawMessage {
		return json.RawMessage(`{"id":"` + id + `","text":"이전 일 ` + id + `"}`)
	}
	add := func(x *Session) {
		x.Project, x.CreatedAt = DefaultID, now
		if x.LastOut.IsZero() {
			x.LastOut = now
		}
		s.mu.Lock()
		s.sessions[x.ID] = x
		s.mu.Unlock()
	}
	add(&Session{ID: "R-1", Agent: "claude", State: "idle", GateState: "ok", Meta: meta("D-01")})                                       // 쉬는 claude, normal
	add(&Session{ID: "R-2", Agent: "zsh", State: "", Meta: meta("Z-01")})                                                               // 셸(top을 보는 중일 수 있음)
	add(&Session{ID: "R-3", Agent: "bash", State: "", Meta: meta("Z-02")})                                                              // 셸
	add(&Session{ID: "R-4", Agent: "claude", State: "working", Meta: meta("D-04")})                                                     // 일하는 중
	add(&Session{ID: "R-5", Agent: "claude", State: "waiting", Wait: &Wait{Kind: "permission"}, Meta: meta("D-05")})                    // 답 기다림
	add(&Session{ID: "R-6", Agent: "claude", State: "idle", GateState: "ok", Exited: true, Meta: meta("D-06")})                         // 끝난 세션
	add(&Session{ID: "R-7", Agent: "claude", State: "idle", GateState: "ok", typed: true, humanAt: now, Meta: meta("D-07")})            // 사람이 입력 줄에 치는 중
	add(&Session{ID: "R-8", Agent: "claude", State: "idle", GateState: "ok", humanAny: now.Add(-30 * time.Second), Meta: meta("D-08")}) // 사람이 방금 씀
	add(&Session{ID: "R-9", Agent: "claude", State: "idle", GateState: "ok", humanAny: now.Add(-10 * time.Minute), Meta: meta("D-09")}) // 10분 전에 씀: 쉬는 중
	add(&Session{ID: "R-10", Agent: "codex", State: "idle", GateState: "ok", Meta: meta("D-10")})                                       // 쉬는 codex
	add(&Session{ID: "R-11", Agent: "claude", State: "idle", GateState: "ok", Model: &ModelSel{Tier: "deep"}, Meta: meta("D-11")})      // 쉬는 claude, deep
	add(&Session{ID: "R-12", Agent: "", State: "", Meta: meta("D-12")})                                                                 // 옛 빈 종류
	add(&Session{ID: "R-14", Agent: "claude", State: "idle", GateState: "ok", ReplyTo: "R-1", Meta: meta("D-14")})
	add(&Session{ID: "R-15", Agent: "claude", State: "idle", GateState: "ok", Ended: true, Meta: meta("D-15")})
	add(&Session{ID: "R-16", Agent: "claude", State: "idle", GateState: "ok", Meta: json.RawMessage(`{"id":"D-16"}`)})
	s.mu.Lock()
	s.sessions["R-13"] = &Session{ID: "R-13", Project: "other", Agent: "claude", State: "idle", GateState: "ok", CreatedAt: now, LastOut: now, Meta: meta("O-01")} // 다른 프로젝트
	s.mu.Unlock()

	oldHas, oldRun := hasCLI, dispatchRun
	defer func() { hasCLI, dispatchRun = oldHas, oldRun }()
	hasCLI = func(p string) bool { return p == "claude" || p == "codex" }
	var reuse, agent, lastInput string
	dispatchRun = func(_ context.Context, _, _, _, _ string, _, input []byte) (json.RawMessage, error) {
		lastInput = string(input)
		return json.RawMessage(`{"tasks":[{"project":"` + DefaultID + `","text":"고쳐 줘","reuse":"` + reuse + `","sameTask":true,"clear":false,"why":"기본","agent":"` + agent + `","agentWhy":"선호 에이전트"}],"ask":""}`), nil
	}
	try := func(req, reqTier, ag, r string) string {
		t.Helper()
		reuse, agent = r, ag
		out, err := s.decide(context.Background(), "고쳐 줘", req, reqTier)
		if err != nil {
			t.Fatal(err)
		}
		return out.Tasks[0].Reuse
	}

	// 셸은 어떤 요청에서도 reuse 안 함(옛 화면 agent 없음·셸 요청이 서버로 갈 때 포함). 재료에도 넣지 않는다
	for _, req := range []string{"", "auto", "claude"} {
		for _, z := range []string{"Z-01", "Z-02"} {
			if got := try(req, "", "claude", z); got != "" {
				t.Fatalf("셸 %s를 reuse(요청 %q)", z, req)
			}
		}
	}
	if strings.Contains(lastInput, "D-14") || strings.Contains(lastInput, "Z-01") || strings.Contains(lastInput, "Z-02") || strings.Contains(lastInput, `"zsh"`) {
		t.Fatalf("셸 또는 자식 세션이 판단 재료에 들어감: %s", lastInput)
	}
	// 쉬는 에이전트 세션: 같은 프로젝트·같은 에이전트·같은 tier면 그 번호 그대로
	if got := try("auto", "", "claude", "D-01"); got != "D-01" {
		t.Fatalf("쉬는 claude D-01을 버림: %q", got)
	}
	if got := try("auto", "normal", "claude", "D-01"); got != "D-01" {
		t.Fatalf("같은 tier인데 버림: %q", got)
	}
	if got := try("auto", "auto", "codex", "D-10"); got != "D-10" {
		t.Fatalf("쉬는 codex D-10을 버림: %q", got)
	}
	if got := try("auto", "", "claude", "D-09"); got != "D-09" {
		t.Fatalf("10분 전에 쓴 세션은 쉬는 중인데 버림: %q", got)
	}
	// 다른 에이전트·다른 tier → 안 함
	if got := try("auto", "", "claude", "D-10"); got != "" {
		t.Fatal("claude 일을 codex 세션에")
	}
	if got := try("auto", "normal", "claude", "D-11"); got != "" {
		t.Fatal("normal 일을 deep 세션에")
	}
	// 일하는 중·답 기다림·끝난 세션·사람이 쓰는 중 → 안 함
	for _, id := range []string{"D-04", "D-05", "D-06", "D-07", "D-08", "D-12", "D-14", "D-15", "D-16"} {
		if got := try("auto", "", "claude", id); got != "" {
			t.Fatalf("%s를 reuse", id)
		}
	}
	// 없는 번호·다른 프로젝트 번호·다른 Mac 세션처럼 보이는 번호·내부 id → 안 함
	for _, id := range []string{"D-99", "O-01", "M2:D-01", "R-1 ", "d-01"} {
		if got := try("auto", "", "claude", id); got != "" {
			t.Fatalf("%q를 reuse", id)
		}
	}
	// 요청 창·디스패처가 보낸 글(/input → humanSubmitted)은 「사람이 쓰는 중」으로 치지 않는다: 보낸 뒤에도 다시 쓸 수 있다
	s.get("R-1").humanSubmitted()
	if got := try("auto", "", "claude", "D-01"); got != "D-01" {
		t.Fatalf("요청 창에서 보낸 뒤 D-01을 버림: %q", got)
	}
	// reuse는 응답 모양을 바꾸지 않는다(reuse 필드에 화면 번호 그대로, 서버는 새 세션·새 번호를 만들지 않음)
	s.mu.Lock()
	n := len(s.sessions)
	s.mu.Unlock()
	if n != 16 {
		t.Fatalf("판단 중에 세션 수가 바뀜: %d", n)
	}

	// 에이전트가 모두 한도여도 새 과제에 임의의 쉬는 세션을 배정하지 않는다.
	markLimited("claude", time.Now().Add(time.Hour), "시험")
	markLimited("codex", time.Now().Add(time.Hour), "시험")
	var tasks string
	dispatchRun = func(_ context.Context, _, _, _, sys string, schema, _ []byte) (json.RawMessage, error) {
		if !strings.Contains(sys, "sameTask") || !strings.Contains(string(schema), `"sameTask"`) {
			t.Fatal("같은 과제 판단 규칙·스키마가 빠짐")
		}
		return json.RawMessage(`{"tasks":[` + tasks + `],"ask":""}`), nil
	}
	task := func(flags string) string {
		return `{"project":"` + DefaultID + `","text":"후속","reuse":"D-01",` + flags + `}`
	}
	for _, flags := range []string{`"clear":false`, `"sameTask":false,"clear":false`, `"sameTask":true,"clear":true`, `"sameTask":true`, `"sameTask":true,"clear":null`} {
		tasks = task(flags)
		out, err := s.decide(context.Background(), "후속", "claude", "")
		if err != nil {
			t.Fatal(err)
		}
		if got := out.Tasks[0]; got.Reuse != "" || got.Clear || got.SameTask {
			t.Fatalf("불확실하거나 새 과제인데 재사용: %s %+v", flags, got)
		}
	}
	one := task(`"sameTask":true,"clear":false`)
	tasks = one + "," + one
	out, err := s.decide(context.Background(), "후속", "claude", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Tasks) != 2 || !out.Tasks[0].SameTask || out.Tasks[0].Reuse != "D-01" || out.Tasks[1].Reuse != "" || out.Tasks[1].SameTask {
		t.Fatalf("한 세션은 한 과제에만 재사용: %+v", out.Tasks)
	}
}
