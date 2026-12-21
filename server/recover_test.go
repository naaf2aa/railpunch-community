package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func recoveryCall(s *Server, x *Session, action, to, revision string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"to": to, "revision": revision})
	r := macReq("POST", "/", string(b))
	r.SetPathValue("id", x.ID)
	r.SetPathValue("action", action)
	w := httptest.NewRecorder()
	s.stoppedAction(w, r)
	return w
}

func TestRecovery(t *testing.T) {
	withStateRoot(t, t.TempDir())
	for _, agent := range []string{"claude", "codex"} {
		t.Run(agent, func(t *testing.T) {
			s, peer, x, term, _ := newMsgServer(t)
			s.push = loadPush(t.TempDir())
			dir := t.TempDir()
			gitT(t, dir, "init", "-q")
			x.Dir, peer.Dir = dir, dir
			x.Agent = agent
			x.CreatedAt = time.Now()
			x.State = "working"
			s.bindRecovery(x)
			write := func(p, v string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, p), []byte(v), 0600); err != nil {
					t.Fatal(err)
				}
			}
			expect := func(p, v string) {
				t.Helper()
				b, e := os.ReadFile(filepath.Join(dir, p))
				if e != nil || string(b) != v {
					t.Fatalf("%s 변경 손실 %q %v", p, b, e)
				}
			}
			write(".env", "old")
			gitT(t, dir, "add", ".env")
			gitT(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init")
			write(".env", "secret")
			write("prod.PEM", "secret")
			write("mine", "start")
			write("other", "start")
			write("both", "start")
			x.Check = takeStart(dir, x.ID)
			if x.Check.Start == "" || x.Check.Secret != 2 {
				t.Fatalf("시작점 %+v", x.Check)
			}
			files := gitT(t, dir, "ls-tree", "-r", "--name-only", x.Check.Start)
			if strings.Contains(files, ".env") || strings.Contains(files, "PEM") {
				t.Fatal(files)
			}
			edit := func(y *Session, p, v string) {
				in := hookIn{ToolName: "Edit", ToolUseID: p, Cwd: dir}
				if y.Agent == "codex" {
					in.ToolName = "apply_patch"
					patch := "*** Update File: " + p + "\n@@\n-start\n+" + v
					if p == "new" {
						patch = "*** Add File: " + p + "\n+" + v
					}
					in.ToolInput, _ = json.Marshal(map[string]string{"input": "*** Begin Patch\n" + patch + "\n*** End Patch"})
					v += "\n"
				} else {
					in.ToolName = "Write"
					in.ToolInput, _ = json.Marshal(map[string]string{"file_path": p, "content": v})
				}
				y.mu.Lock()
				defer y.mu.Unlock()
				s.trackEditLocked(y, in, true, time.Now())
				write(p, v)
				s.trackEditLocked(y, in, false, time.Now())
			}
			for _, p := range []string{"mine", "both", "new"} {
				edit(x, p, "work")
			}
			for _, p := range []string{"other", "both"} {
				edit(peer, p, "peer")
			}
			write("unknown", "shell")
			write(".env", "changed")
			if agent == "codex" {
				x.noteToolUseLocked("update_plan", json.RawMessage(`{"plan":[{"step":"검증","status":"pending"}]}`), time.Now())
				x.mu.Lock()
				x.findArtifacts([]byte("You've hit your usage limit. Try again at 11:58 PM."))
				x.mu.Unlock()
			} else {
				x.noteToolUseLocked("TodoWrite", json.RawMessage(`{"todos":[{"content":"검증","status":"pending"}]}`), time.Now())
				r := httptest.NewRequest("POST", "/", strings.NewReader(`{"hook_event_name":"StopFailure","error":"rate_limit","last_assistant_message":"resets 3am"}`))
				r.SetPathValue("id", x.ID)
				s.hook(httptest.NewRecorder(), r)
			}
			// markStopped는 Git 조회·스냅샷·비교(제한 5+20+10초)를 마친 뒤
			// Stopped를 공개한다. Windows 등 Git 실행이 느린 환경에서도 완료 후에만 미리 본다.
			deadline := time.Now().Add(45 * time.Second)
			for {
				c := x.snapshot().Check
				stopped, limited := c != nil && c.Stopped != nil, isLimited(agent)
				if stopped && limited {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("한도 처리 대기 시간 초과: stopped=%t limited=%t", stopped, limited)
				}
				time.Sleep(20 * time.Millisecond)
			}
			preview := func() *Preview {
				t.Helper()
				v, e := s.buildPreview(x)
				if e != nil {
					t.Fatal(e)
				}
				return v
			}
			v := preview()
			if v.Left != 1 || v.Scope.Mine != 2 || v.Scope.Others != 1 || v.Scope.Conflict != 1 || v.Scope.Unknown != 1 || v.Revert != 2 {
				t.Fatalf("%+v %+v", v, v.Scope)
			}
			for _, a := range []string{"handoff", "resume"} {
				if w := recoveryCall(s, x, a, "", v.Revision); w.Code != 409 {
					t.Fatal(a, w.Code)
				}
			}
			write("other", "peer2")
			if w := recoveryCall(s, x, "revert", "start", v.Revision); w.Code != 409 {
				t.Fatal("수정 뒤 실행됨")
			}
			work := "work"
			if agent == "codex" {
				work += "\n"
			}
			expect("mine", work)
			if w := recoveryCall(s, x, "revert", "start", preview().Revision); w.Code != 200 {
				t.Fatal(w.Body.String())
			}
			expect("mine", "start")
			if _, e := os.Stat(filepath.Join(dir, "new")); !os.IsNotExist(e) {
				t.Fatal("새 파일 남음")
			}
			write("mine", "peer3")
			if w := recoveryCall(s, x, "revert", "undo", preview().Revision); w.Code != 200 {
				t.Fatal(w.Body.String())
			}
			expect("new", work)
			expect("mine", "peer3")
			expect("both", "peer")
			expect("other", "peer2")
			expect("unknown", "shell")
			expect(".env", "changed")
			if term.String() != "" || len(s.sessions) != 2 {
				t.Fatal("동의 없이 실행")
			}
			// 충돌을 사람이 정리한 뒤, 예약부터 가짜 터미널에 정확히 한 번 전달할 때까지.
			write("mine", "start")
			write("both", "start")
			if w := recoveryCall(s, x, "resume", "", preview().Revision); w.Code != 200 {
				t.Fatal(w.Body.String())
			}
			due := x.snapshot().Check.ResumeAt
			if !s.resumeIfDue(x, due) || s.resumeIfDue(x, due) || strings.Count(term.String(), resumeText) != 1 {
				t.Fatalf("재개 실패 %q", term.String())
			}
		})
	}
}

// 양방향 인계: 사용자가 고른 뒤 한 번만 열고 앞 세션의 예약은 해제한다.
func TestRecoveryHandoff(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	withStateRoot(t, t.TempDir())
	oldCLI := hasCLI
	hasCLI = func(string) bool { return true }
	t.Cleanup(func() { hasCLI = oldCLI })
	for from, to := range map[string]string{"claude": "codex", "codex": "claude"} {
		t.Run(from, func(t *testing.T) {
			s, _, calls := chromeSrv(t)
			x := &Session{ID: "T-99", Project: DefaultID, Agent: from, Prompt: "원래 요청문", State: "idle", Check: &Checkpoint{None: true}, Todos: []Todo{{"남은 검증", "pending"}}}
			x.Dir, _ = s.projects.Dir(x.Project)
			x.Seen = []string{"자료1"}
			x.handoff.Permission = permAsk
			x.Meta = json.RawMessage(`{"permission":"auto-edit"}`)
			s.mu.Lock()
			s.sessions[x.ID] = x
			s.mu.Unlock()
			s.markStopped(x, time.Now().Add(time.Hour), "설계 완료")
			pv, err := s.buildPreview(x)
			if err != nil {
				t.Fatal(err)
			}
			if w := recoveryCall(s, x, "resume", "", pv.Revision); w.Code != 200 {
				t.Fatal(w.Body.String())
			}
			if len(*calls) != 0 {
				t.Fatal("자동 인계")
			}
			if w := recoveryCall(s, x, "handoff", "", pv.Revision); w.Code != 200 {
				t.Fatal(w.Body.String())
			}
			if w := recoveryCall(s, x, "handoff", "", pv.Revision); w.Code != 409 {
				t.Fatal("중복 인계 허용")
			}
			sn := x.snapshot()
			if len(*calls) != 1 || (*calls)[0].agent != to || !sn.Check.ResumeAt.IsZero() || sn.Check.HandedTo != "" {
				t.Fatal("인계 대상이나 예약 상태 불일치")
			}
			y := s.get((*calls)[0].id)
			y.mu.Lock()
			linked := y.handoff.Source == x.ID && y.handoff.Permission == permAsk && y.initPending && strings.Join(y.Seen, ",") == "자료1"
			y.mu.Unlock()
			if !linked || strings.Contains(strings.Join((*calls)[0].args, " "), "approve-for-me") {
				t.Fatal("인계 전 권한·자료 등급·연결 누락")
			}
			if ok, err := y.typeInitPrompt(y.Prompt, time.Now()); !ok || err != nil {
				t.Fatal(err)
			}
			s.finishHandoff(x)
			if x.snapshot().Check.HandedTo != y.ID {
				t.Fatal("첫 입력 후에도 인계 미확정")
			}
			for _, part := range []string{"원래 요청문", "설계 완료", "남은 검증"} {
				if !strings.Contains(y.Prompt, part) {
					t.Fatal("인계 누락", part)
				}
			}
		})
	}
}
