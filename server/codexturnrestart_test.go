package main

import (
	"encoding/json"
	"testing"
	"time"
)

// 12/13 검토: 턴 끝 표시(turnEnded)가 메모리에만 있어, 서버를 다시 켜면 늦은 앞 턴 훅이 끝난 세션을 다시
// 「일하는 중」으로 돌리거나, 다시 켜기 전에 갇힌 세션이 새 턴까지 갇혀 있었다. 저장하고, 정말 일하는 중은 내리지 않는다.

// restartSess: 서버를 다시 켠 것처럼 저장 레코드로 세션을 다시 만든다(보관 프로세스 대신 Exited만 되돌림).
func restartSess(t *testing.T, s *Server, edit func(*sessRec)) *Session {
	t.Helper()
	var rec *sessRec
	for _, r := range s.records() {
		if r.ID == "C-01" {
			r := r
			rec = &r
		}
	}
	if rec == nil {
		t.Fatal("레코드 없음")
	}
	b, err := json.Marshal(rec) // 파일에 쓰고 읽는 길 그대로
	if err != nil {
		t.Fatal(err)
	}
	var back sessRec
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(&back)
	}
	back.Sock = ""
	n := resumeSession(back)
	n.mu.Lock()
	n.Exited, n.ExitCode = false, 0
	n.mu.Unlock()
	s.mu.Lock()
	s.sessions["C-01"] = n
	s.mu.Unlock()
	return n
}

func teState(x *Session) (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.State, x.turnEnded
}

func waitReq(t *testing.T, x *Session) string {
	t.Helper()
	for i := 0; i < 400; i++ {
		if w := x.snapshot().Wait; w != nil && w.ReqID != "" {
			return w.ReqID
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("권한 요청 카드가 안 생김")
	return ""
}

// 끝난 턴: 다시 켠 뒤에도 늦은 앞 턴 훅(권한 요청·답·PostToolUse)이 일하는 중으로 돌리지 않는다
func TestCodexTurnEndedSurvivesRestart(t *testing.T) {
	s, _, hook := codexPermServer(t)
	<-hook(`{"hook_event_name":"UserPromptSubmit"}`)
	<-hook(`{"hook_event_name":"Stop","last_assistant_message":"끝"}`)
	n := restartSess(t, s, nil)
	if st, te := teState(n); st != "idle" || !te {
		t.Fatalf("다시 켠 뒤 state %s turnEnded %v", st, te)
	}
	ch := hook(`{"hook_event_name":"PermissionRequest","tool_name":"mcp__railpunch__railpunch_wiki_read","tool_input":{"title":"x"}}`)
	id := waitReq(t, n)
	if w := answerReq(s, "C-01", `{"choice":"allow","reqId":"`+id+`"}`); w.Code != 200 {
		t.Fatalf("허락 %d", w.Code)
	}
	<-ch
	<-hook(`{"hook_event_name":"PostToolUse","tool_name":"mcp__railpunch__railpunch_wiki_read"}`)
	if st, _ := teState(n); st != "idle" {
		t.Fatalf("다시 켠 뒤 턴 밖 훅에 %s", st)
	}
	// 다음 턴은 평소대로
	<-hook(`{"hook_event_name":"UserPromptSubmit"}`)
	<-hook(`{"hook_event_name":"PostToolUse","tool_name":"shell"}`)
	if st, te := teState(n); st != "working" || te {
		t.Fatalf("다음 턴 state %s turnEnded %v", st, te)
	}
}

// 다시 켜기 전에 갇힌 세션(본 턴이 끝났는데 working으로 저장됨)은 다시 붙을 때 쉬는 중으로
func TestCodexStuckWorkingFixedOnRestart(t *testing.T) {
	s, _, hook := codexPermServer(t)
	<-hook(`{"hook_event_name":"UserPromptSubmit"}`)
	<-hook(`{"hook_event_name":"Stop"}`)
	n := restartSess(t, s, func(r *sessRec) { r.State = "working" }) // 옛 빌드가 남긴 갇힌 상태
	if st, te := teState(n); st != "idle" || !te {
		t.Fatalf("갇힌 세션 state %s turnEnded %v", st, te)
	}
}

// 정말 일하는 중인 세션은 다시 켜도 일하는 중
func TestCodexRestartKeepsRealWork(t *testing.T) {
	cases := []struct {
		name string
		run  func(t *testing.T, s *Server, x *Session, hook func(string) chan []byte)
	}{
		{"훅으로 시작한 턴", func(t *testing.T, s *Server, x *Session, hook func(string) chan []byte) {
			<-hook(`{"hook_event_name":"Stop"}`)
			<-hook(`{"hook_event_name":"UserPromptSubmit"}`)
			<-hook(`{"hook_event_name":"PostToolUse","tool_name":"shell"}`)
		}},
		{"서버가 입력을 넣었고 UserPromptSubmit 훅은 아직", func(t *testing.T, s *Server, x *Session, hook func(string) chan []byte) {
			<-hook(`{"hook_event_name":"Stop"}`)
			x.setState("working") // typing.go·mcp_agents.go 등 새 턴 시작
		}},
		{"훅을 믿기 전(notify만)", func(t *testing.T, s *Server, x *Session, hook func(string) chan []byte) {
			<-hook(`{"type":"agent-turn-complete","thread-id":"019b0000-0000-7000-8000-0000000000a1","last-assistant-message":"끝"}`)
			x.setState("working")
		}},
		{"턴 안 권한 답 뒤", func(t *testing.T, s *Server, x *Session, hook func(string) chan []byte) {
			<-hook(`{"hook_event_name":"Stop"}`)
			<-hook(`{"hook_event_name":"UserPromptSubmit"}`)
			ch := hook(`{"hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":["ls"]}}`)
			id := waitReq(t, x)
			answerReq(s, "C-01", `{"choice":"allow","reqId":"`+id+`"}`)
			<-ch
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, sess, hook := codexPermServer(t)
			c.run(t, s, sess, hook)
			if st, te := teState(sess); st != "working" || te {
				t.Fatalf("다시 켜기 전 state %s turnEnded %v", st, te)
			}
			n := restartSess(t, s, nil)
			if st, te := teState(n); st != "working" || te {
				t.Fatalf("다시 켠 뒤 state %s turnEnded %v(일하는 중을 내리면 안 됨)", st, te)
			}
			<-hook(`{"hook_event_name":"PostToolUse","tool_name":"shell"}`)
			if st, _ := teState(n); st != "working" {
				t.Fatalf("다시 켠 뒤 도구 끝에 %s", st)
			}
		})
	}
}

// turnEnded 칸이 없는 옛 저장값·Claude 세션은 건드리지 않는다
func TestCodexRestartLeavesOldAndClaude(t *testing.T) {
	var old sessRec
	if err := json.Unmarshal([]byte(`{"id":"C-01","agent":"codex","state":"working"}`), &old); err != nil {
		t.Fatal(err)
	}
	if n := resumeSession(old); n.State != "working" || n.turnEnded {
		t.Fatalf("옛 저장값 state %s turnEnded %v", n.State, n.turnEnded)
	}
	cl := resumeSession(sessRec{ID: "C-02", Agent: "claude", State: "working", TurnEnded: true})
	if cl.State != "working" {
		t.Fatalf("Claude 세션 state %s", cl.State)
	}
}
