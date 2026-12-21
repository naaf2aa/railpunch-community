package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 「Codex를 Claude만큼」 ①: 실행 허락을 Claude처럼 단추로(훅 결정 {behavior, message}만)

func TestCodexPermHookArgs(t *testing.T) {
	withCodexMCP(t, true, "")
	for _, b := range []bool{false, true} {
		m := cPairs(codexArgs(b))
		pr := m["hooks.PermissionRequest"]
		if !strings.Contains(pr, "wait=1") || !strings.Contains(pr, "timeout=610") {
			t.Fatalf("경계 %v: 권한 훅이 기다리지 않음: %s", b, pr)
		}
		for _, ev := range []string{"UserPromptSubmit", "PostToolUse", "Stop"} {
			if v := m["hooks."+ev]; strings.Contains(v, "wait=1") || !strings.Contains(v, "timeout=5") {
				t.Fatalf("경계 %v: %s 훅이 바뀜: %s", b, ev, v)
			}
		}
		all := strings.Join(codexArgs(b), "\x00")
		for _, bad := range []string{"dangerously", "approval_policy", "--ask-for-approval", "\x00-a\x00"} {
			if strings.Contains(all, bad) {
				t.Fatalf("경계 %v: 쓰지 않기로 한 옵션 %q", b, bad)
			}
		}
	}
}

func codexPermServer(t *testing.T) (*Server, *Session, func(string) chan []byte) {
	t.Helper()
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{ID: "C-01", Agent: "codex", hookToken: "tok", Meta: json.RawMessage(`{"id":"C-01"}`), subs: map[chan struct{}]struct{}{}}
	s.mu.Lock()
	s.sessions["C-01"] = sess
	s.mu.Unlock()
	hook := func(body string) chan []byte {
		out := make(chan []byte, 1)
		go func() {
			r := httptest.NewRequest("POST", "/api/hook/C-01?wait=1", strings.NewReader(body))
			r.SetPathValue("id", "C-01")
			r.Header.Set("Authorization", "Bearer tok")
			w := httptest.NewRecorder()
			s.hook(w, r)
			out <- w.Body.Bytes()
		}()
		return out
	}
	return s, sess, hook
}

// 단추가 생기고(reqId·Manual 아님·제안 없음), 답은 {behavior, message}만
func TestCodexPermButtons(t *testing.T) {
	s, sess, hook := codexPermServer(t)
	permBody := `{"hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":["rm","-rf","build"]},"session_id":"019a2b3c-0000-7000-8000-000000000001","turn_id":"t1"}`
	waitReq := func() *Wait {
		t.Helper()
		for i := 0; i < 200; i++ {
			if wt := sess.snapshot().Wait; wt != nil && wt.ReqID != "" {
				return wt
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("권한 요청이 기다림으로 바뀌지 않음")
		return nil
	}
	decision := func(b []byte) map[string]any {
		t.Helper()
		var out struct {
			H struct {
				Event    string         `json:"hookEventName"`
				Decision map[string]any `json:"decision"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal(b, &out); err != nil || out.H.Event != "PermissionRequest" {
			t.Fatalf("훅 답 꼴: %s", b)
		}
		for _, k := range []string{"updatedPermissions", "updatedInput", "interrupt"} {
			if _, ok := out.H.Decision[k]; ok || strings.Contains(string(b), k) {
				t.Fatalf("Codex가 fail closed하는 키 %s가 들어감: %s", k, b)
			}
		}
		return out.H.Decision
	}

	// 허락
	ch := hook(permBody)
	wt := waitReq()
	if wt.Manual || len(wt.Suggest) != 0 || wt.Kind != "permission" {
		t.Fatalf("단추가 없거나 「앞으로 묻지 않기」가 있음: %+v", wt)
	}
	if w := answerReq(s, "C-01", `{"choice":"always","index":0,"reqId":"`+wt.ReqID+`"}`); w.Code != 400 {
		t.Fatalf("Codex에 「앞으로 묻지 않기」가 받아들여짐: %d", w.Code)
	}
	if w := answerReq(s, "C-01", `{"choice":"allow","reqId":"`+wt.ReqID+`"}`); w.Code != 200 {
		t.Fatalf("허락 %d %s", w.Code, w.Body)
	}
	if d := decision(<-ch); d["behavior"] != "allow" || len(d) != 1 {
		t.Fatalf("허락 결정: %v", d)
	}

	// 다음 Codex가 제안(permission_suggestions)을 실어 보내도 「앞으로 묻지 않기」는 없다(fail closed 막기)
	ch = hook(`{"hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":["ls"]},"permission_suggestions":[{"type":"addRules","rules":[{"toolName":"shell"}],"behavior":"allow","destination":"session"}]}`)
	wt = waitReq()
	if len(wt.Suggest) != 0 {
		t.Fatalf("Codex에 제안 단추가 생김: %+v", wt.Suggest)
	}
	if w := answerReq(s, "C-01", `{"choice":"always","index":0,"reqId":"`+wt.ReqID+`"}`); w.Code != 400 {
		t.Fatalf("제안이 실린 Codex 입력에 always가 받아들여짐: %d", w.Code)
	}
	if w := answerReq(s, "C-01", `{"choice":"allow","reqId":"`+wt.ReqID+`"}`); w.Code != 200 {
		t.Fatalf("허락 %d", w.Code)
	}
	if d := decision(<-ch); d["behavior"] != "allow" || len(d) != 1 {
		t.Fatalf("제안이 실린 입력의 허락 결정: %v", d)
	}

	// 거절(이유)
	ch = hook(permBody)
	wt = waitReq()
	if w := answerReq(s, "C-01", `{"choice":"deny","reqId":"`+wt.ReqID+`","message":"빌드 폴더는 두세요"}`); w.Code != 200 {
		t.Fatalf("거절 %d %s", w.Code, w.Body)
	}
	if d := decision(<-ch); d["behavior"] != "deny" || len(d) != 2 || !strings.Contains(d["message"].(string), "빌드 폴더") {
		t.Fatalf("거절 결정: %v", d)
	}
	if sess.snapshot().CodexSID != "019a2b3c-0000-7000-8000-000000000001" {
		t.Fatal("Codex 세션 번호를 저장하지 않음")
	}
}

// 시간 초과: 아무 결정도 내지 않아 Codex 자체 승인 화면으로 돌아가고, 단추는 「터미널에서 직접」으로
func TestCodexPermTimeout(t *testing.T) {
	old := permWaitMax
	permWaitMax = 30 * time.Millisecond
	defer func() { permWaitMax = old }()
	_, sess, hook := codexPermServer(t)
	out := <-hook(`{"hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":["ls"]}}`)
	if len(out) != 0 {
		t.Fatalf("시간 초과인데 결정을 냄: %s", out)
	}
	if wt := sess.snapshot().Wait; wt == nil || !wt.Manual || wt.ReqID != "" || !strings.Contains(wt.Text, "터미널에서 직접") {
		t.Fatalf("시간 초과 뒤 단추가 남음: %+v", wt)
	}
}

// 답은 사람(이 Mac 화면·짝 기기)만: 훅 토큰(세션·MCP가 쥔 것)으로는 답하지 못하고, MCP 도구에 답하기가 없다
func TestCodexPermHumanOnly(t *testing.T) {
	s, sess, hook := codexPermServer(t)
	ch := hook(`{"hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":["ls"]}}`)
	var wt *Wait
	for i := 0; i < 200 && (wt == nil || wt.ReqID == ""); i++ {
		time.Sleep(5 * time.Millisecond)
		wt = sess.snapshot().Wait
	}
	r := httptest.NewRequest("POST", "/api/sessions/C-01/answer", strings.NewReader(`{"choice":"allow","reqId":"`+wt.ReqID+`"}`))
	r.SetPathValue("id", "C-01")
	r.Header.Set("Authorization", "Bearer tok")
	w := httptest.NewRecorder()
	s.auth(s.answer)(w, r)
	if w.Code == http.StatusOK {
		t.Fatal("세션 훅 토큰으로 권한 창에 답함")
	}
	r = httptest.NewRequest("POST", "/api/mcp/C-01", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	r.SetPathValue("id", "C-01")
	r.Header.Set("Authorization", "Bearer tok")
	w = httptest.NewRecorder()
	s.mcp(w, r)
	var tl struct {
		Result struct{ Tools []struct{ Name string } } `json:"result"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &tl)
	if len(tl.Result.Tools) == 0 {
		t.Fatalf("도구 목록을 읽지 못함: %s", w.Body)
	}
	for _, tool := range tl.Result.Tools {
		if strings.Contains(tool.Name, "answer") || strings.Contains(tool.Name, "permission") || strings.Contains(tool.Name, "approve") {
			t.Fatalf("MCP로 권한 창을 넘길 도구: %s", tool.Name)
		}
	}
	// 권한 창이 떠 있으면 다른 세션 메시지는 줄에 서고 터미널로 가지 않는다(queueHuman과 같은 waiting 기준)
	if q, _, _ := sess.queueHuman("y", false); !q {
		t.Fatal("권한 창이 떠 있는데 입력이 줄에 서지 않음")
	}
	if wt := sess.snapshot().Wait; wt == nil || wt.ReqID == "" {
		t.Fatal("입력이 권한 창을 넘김")
	}
	_ = answerReq(s, "C-01", `{"choice":"deny","reqId":"`+wt.ReqID+`"}`)
	<-ch
}

// Codex 세션 번호·원문 위치: Codex sessions 아래 .jsonl만, Claude 세션에는 붙지 않음
func TestCodexSIDAndTranscript(t *testing.T) {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("CODEX_HOME", home)
	good := filepath.Join(home, "sessions", "2026", "12", "10", "rollout-x.jsonl")
	_ = os.MkdirAll(filepath.Dir(good), 0o700)
	_ = os.WriteFile(good, nil, 0o600)
	link := filepath.Join(home, "sessions", "link.jsonl")
	_ = os.Symlink("/etc/hosts", link)
	for p, want := range map[string]bool{
		good: true, link: false, filepath.Join(home, "x.jsonl"): false,
		filepath.Join(home, "sessions", "..", "auth.jsonl"): false, filepath.Join(home, "sessions", "a.json"): false, "sessions/a.jsonl": false, "": false,
	} {
		if validCodexTranscript(p) != want {
			t.Errorf("%s: %v 기대", p, want)
		}
	}
	// CODEX_HOME 자체가 링크(dotfiles 등): 링크 쪽·푼 쪽 경로 모두 받고, sessions 밖을 가리키는 링크는 여전히 거절
	lh := filepath.Join(t.TempDir(), "codex-link")
	_ = os.Symlink(home, lh)
	t.Setenv("CODEX_HOME", lh)
	inLink := filepath.Join(lh, "sessions", "2026", "12", "10", "rollout-x.jsonl")
	inner := filepath.Join(home, "sessions", "inner.jsonl")
	_ = os.Symlink(good, inner)
	for p, want := range map[string]bool{inLink: true, good: true, inner: true, filepath.Join(lh, "sessions", "link.jsonl"): false, link: false} {
		if validCodexTranscript(p) != want {
			t.Errorf("링크 CODEX_HOME %s: %v 기대", p, want)
		}
	}
	t.Setenv("CODEX_HOME", home)
	s, sess, _ := codexPermServer(t)
	send := func(id, body string) {
		r := httptest.NewRequest("POST", "/api/hook/"+id, strings.NewReader(body))
		r.SetPathValue("id", id)
		r.Header.Set("Authorization", "Bearer tok")
		s.hook(httptest.NewRecorder(), r)
	}
	send("C-01", `{"hook_event_name":"Stop","session_id":"019a2b3c-0000-7000-8000-000000000002","transcript_path":"`+good+`"}`)
	if sn := sess.snapshot(); sn.CodexSID != "019a2b3c-0000-7000-8000-000000000002" || sn.Transcript != good {
		t.Fatalf("저장 안 됨: %q %q", sn.CodexSID, sn.Transcript)
	}
	send("C-01", `{"hook_event_name":"Stop","session_id":"not-a-uuid","transcript_path":"/etc/passwd.jsonl"}`)
	if sn := sess.snapshot(); sn.CodexSID != "019a2b3c-0000-7000-8000-000000000002" || sn.Transcript != good {
		t.Fatal("틀린 값으로 덮음")
	}
	cl := &Session{ID: "K-01", Agent: "claude", hookToken: "tok", Meta: json.RawMessage(`{"id":"K-01"}`), subs: map[chan struct{}]struct{}{}}
	s.mu.Lock()
	s.sessions["K-01"] = cl
	s.mu.Unlock()
	send("K-01", `{"hook_event_name":"Stop","session_id":"019a2b3c-0000-7000-8000-000000000003","transcript_path":"`+good+`"}`)
	if sn := cl.snapshot(); sn.CodexSID != "" {
		t.Fatal("Claude 세션에 Codex 번호가 붙음")
	}
}

// 11번: Codex 훅 다시 믿기 화면은 waiting(입력이 그 화면에 들어가지 않게)이고, 알림은 보내지 않는다
func TestCodexHooksTrustNoNotify(t *testing.T) {
	sent := 0
	sess := &Session{ID: "C-02", Agent: "codex", State: "idle", subs: map[chan struct{}]struct{}{}, notify: func(string, string) { sent++ }}
	sess.mu.Lock()
	sess.findArtifacts([]byte("\x1b[1m3 hooks need review\x1b[0m before they can run"))
	sess.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	sn := sess.snapshot()
	if sn.State != "waiting" || sn.Wait == nil || sn.Wait.Kind != "hooks" || !sn.Wait.Manual || sn.Wait.ReqID != "" {
		t.Fatalf("훅 믿기 상태: %s %+v", sn.State, sn.Wait)
	}
	if sent != 0 {
		t.Fatal("훅 믿기 화면에 알림을 보냄")
	}
	if q, _, _ := sess.queueHuman("y", false); !q {
		t.Fatal("훅 믿기 화면에 입력이 줄 서지 않고 들어감")
	}
}

// 12/12 검토: Codex 턴이 Stop으로 끝난 뒤 앞 턴에 남은 도구 호출이 권한을 묻고 끝나도 「일하는 중」으로 남지 않는다.
// 사람의 답은 그대로 받고(waiting → 답), 답 뒤와 PostToolUse 뒤에는 idle. 다음 UserPromptSubmit부터는 평소대로. Claude는 그대로
func TestCodexToolAfterStopStaysIdle(t *testing.T) {
	s, sess, hook := codexPermServer(t)
	state := func() string { return sess.snapshot().State }
	<-hook(`{"hook_event_name":"UserPromptSubmit"}`)
	<-hook(`{"hook_event_name":"Stop","last_assistant_message":"통과"}`)
	if state() != "idle" {
		t.Fatal("Stop 뒤 idle 아님")
	}
	ch := hook(`{"hook_event_name":"PermissionRequest","tool_name":"mcp__railpunch__railpunch_wiki_read","tool_input":{"title":"x"}}`)
	var wt *Wait
	for i := 0; i < 200 && wt == nil; i++ {
		if w := sess.snapshot().Wait; w != nil && w.ReqID != "" {
			wt = w
		}
		time.Sleep(5 * time.Millisecond)
	}
	if wt == nil || state() != "waiting" {
		t.Fatal("턴 밖 권한 요청도 사람에게 물어야 함")
	}
	if w := answerReq(s, "C-01", `{"choice":"allow","reqId":"`+wt.ReqID+`"}`); w.Code != 200 {
		t.Fatalf("허락 %d", w.Code)
	}
	<-ch
	if state() != "idle" {
		t.Fatalf("턴 밖 권한 답 뒤 %s", state())
	}
	<-hook(`{"hook_event_name":"PostToolUse","tool_name":"mcp__railpunch__railpunch_wiki_read"}`)
	if state() != "idle" {
		t.Fatalf("턴 밖 PostToolUse 뒤 %s", state())
	}
	// 본 Stop 뒤 서브에이전트 Stop이 늦게 와도 턴 밖은 그대로(감사 검토 고칠 것 1)
	<-hook(`{"hook_event_name":"Stop","agent_id":"late-sub"}`)
	<-hook(`{"hook_event_name":"PostToolUse","tool_name":"mcp__railpunch__railpunch_wiki_read"}`)
	if state() != "idle" {
		t.Fatalf("늦은 서브에이전트 Stop 뒤 PostToolUse에 %s", state())
	}
	// 다음 턴은 평소대로
	<-hook(`{"hook_event_name":"UserPromptSubmit"}`)
	ch = hook(`{"hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":["ls"]}}`)
	wt = nil
	for i := 0; i < 200 && wt == nil; i++ {
		if w := sess.snapshot().Wait; w != nil && w.ReqID != "" {
			wt = w
		}
		time.Sleep(5 * time.Millisecond)
	}
	if wt == nil {
		t.Fatal("다음 턴 권한 요청")
	}
	answerReq(s, "C-01", `{"choice":"allow","reqId":"`+wt.ReqID+`"}`)
	<-ch
	if state() != "working" {
		t.Fatalf("턴 안 권한 답 뒤 %s", state())
	}
	// 서브에이전트의 Stop(agent_id)은 본 턴을 끝내지 않는다
	<-hook(`{"hook_event_name":"Stop","agent_id":"a1"}`)
	<-hook(`{"hook_event_name":"PostToolUse","tool_name":"shell"}`)
	sess.mu.Lock()
	ended := sess.turnEnded
	sess.mu.Unlock()
	if ended {
		t.Fatal("서브에이전트 Stop이 본 턴을 끝냄")
	}
	// Claude는 그대로(턴 밖이라도 working)
	sess.mu.Lock()
	sess.Agent, sess.turnEnded, sess.State = "claude", true, "waiting"
	got := sess.busyStateLocked()
	sess.mu.Unlock()
	if got != "working" {
		t.Fatal("claude 동작이 바뀜")
	}
}

// 감사 검토 고칠 것 2: 턴 밖의 버려진 Codex 호출이 중대 결정 관문에 걸려도, 끝난 뒤 working에 갇히지 않는다
func TestDecideEndAfterStopStaysIdle(t *testing.T) {
	for _, ended := range []bool{true, false} {
		s, sess, _ := newDecideServer(t)
		sess.mu.Lock()
		sess.Agent, sess.turnEnded, sess.State = "codex", ended, "idle"
		sess.mu.Unlock()
		resp := hookPost(s, sess, context.Background(), rmHook)
		d := waitDecision(t, sess)
		w := httptest.NewRecorder()
		r := devReq("POST", "/api/decide/"+d.ID+"/deny", "")
		r.SetPathValue("id", d.ID)
		s.decideDeny(w, r)
		<-resp
		want := "working"
		if ended {
			want = "idle"
		}
		if got := sess.snapshot().State; got != want {
			t.Fatalf("turnEnded %v: 결정 끝 뒤 %s, 바람 %s", ended, got, want)
		}
	}
}
