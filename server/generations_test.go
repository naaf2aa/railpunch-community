package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParentGenerationWithActiveChild(t *testing.T) {
	s, p, c, cmd := handoffPair(t)
	s.push = loadPush(t.TempDir())
	p.handoff.Permission = permAsk
	p.Chrome = true
	p.handoff.Prior.Input = 9000000
	p.Tags = []string{"web"}
	p.Artifacts = []string{"draft.txt"}
	p.Meta = json.RawMessage(`{"id":"R-02","text":"master","request":"original"}`)
	c.requestLife.Once = false
	if msg, bad := s.mcpHandoff(p, json.RawMessage(handoffInput)); bad {
		t.Fatal(msg)
	}
	n := s.get(p.handoff.Next)
	if n == nil || !n.Chrome || !hasChrome(*cmd) || requestOf(n) != "original" || len(n.Artifacts) != 1 {
		t.Fatal("설정·요청·산출물 승계 실패")
	}
	if c.ReplyTo != p.ID || s.ticketSession(p.ID) != p {
		t.Fatal("전달 전에 전환됨")
	}
	if !s.deliverResultID(c, p.ID, "["+c.ID+" 결과]", "first", "during") {
		t.Fatal("결과 등록")
	}
	if ok, err := n.typeInitPrompt(n.Prompt, time.Now()); !ok || err != nil {
		t.Fatal(err)
	}
	p.State = "idle"
	p.TaskLife.Turns++
	s.finishHandoff(p)
	if s.get(p.ID) != nil || s.ticketSession(p.ID) != n || n.TaskLife.Generation != 2 || c.ReplyTo != n.ID || !c.requestLife.ParentAt.Equal(n.CreatedAt) || len(n.Pending) != 1 {
		t.Fatal("부모 전환·결과 이동 실패")
	}
	if s.msgs.byID["during"].ToSession != n.ID {
		t.Fatal("결과함 주소")
	}
	if !s.deliverResultID(c, p.ID, "["+c.ID+" 결과]", "second", "after") || len(n.Pending) != 2 {
		t.Fatal("이전 주소로 출발한 결과 누락")
	}
	if msg, bad := s.mcpCall(c, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"after"}`)); bad || len(n.Pending) != 3 {
		t.Fatal(msg)
	}
	n.mu.Lock()
	n.GateState = "ok"
	n.State = "idle"
	n.mu.Unlock()
	for _, m := range append([]PendingMsg(nil), n.Pending...) {
		if err := s.deliverNow(n, m, false); err != nil {
			t.Fatal(err)
		}
	}
	if !c.requestLife.Delivered {
		t.Fatal("결과 확인 실패")
	}
	c.Replied = true
	c.State = "idle"
	c.requestLife.Unfinished = false
	if msg, bad := s.mcpClose(n, json.RawMessage(closeArchive)); bad {
		t.Fatal(msg)
	}
	if s.get(c.ID) != nil {
		t.Fatal("자식 보관 실패")
	}
	n.mu.Lock()
	n.State = "working"
	n.TaskLife.Turns = 2
	n.mu.Unlock()
	if msg, bad := s.mcpHandoff(n, json.RawMessage(handoffInput)); bad {
		t.Fatal(msg)
	}
	last := s.get(n.handoff.Next)
	if ok, err := last.typeInitPrompt(last.Prompt, time.Now()); !ok || err != nil {
		t.Fatal(err)
	}
	n.TaskLife.Turns++
	n.State = "idle"
	n.humanAt = time.Time{}
	s.finishHandoff(n)
	if s.ticketSession(n.ID) != last || s.ticketSession(p.ID) != last || last.TaskLife.Generation != 3 || last.handoff.Prior.Input != 9000000 {
		t.Fatal("연속 인계 실패")
	}
	if msg, bad := s.mcpAgents(last, "railpunch_request", json.RawMessage(`{"prompt":"check","agent":"claude"}`)); bad || !strings.Contains(msg, "R-02-") {
		t.Fatal(msg)
	}
}
func TestGenerationWarning(t *testing.T) {
	x := &Session{}
	input := tokenCounts{Input: 9000000, Cached: 7000000, Output: 999999}.normalized()
	if x.claimUsageWarning(input) {
		t.Fatal("캐시 중복")
	}
	input.Output++
	if !x.claimUsageWarning(input) || x.claimUsageWarning(input) {
		t.Fatal("경고 횟수")
	}
}

func TestHandoffKeepsTitle(t *testing.T) {
	s, p, _, _ := handoffPair(t)
	p.Name = "개발 총괄"
	p.Meta = json.RawMessage(`{"text":"첫 요청"}`)
	if msg, bad := s.mcpHandoff(p, json.RawMessage(handoffInput)); bad {
		t.Fatal(msg)
	}
	n := s.get(p.handoff.Next)
	if n == nil || n.Name != p.Name || requestOf(n) != "첫 요청" {
		t.Fatal("이름과 요청 분리 실패")
	}
	codexNameHome(t)
	r := resumeSession(sessRec{Agent: "codex", CodexSID: codexNameSID, Handoff: n.handoff, Exited: true})
	index := func(title string) {
		b, _ := json.Marshal(map[string]string{"id": codexNameSID, "thread_name": title})
		f, err := os.OpenFile(codexNameIndex(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		f.Close()
		r.refreshName()
	}
	index(msgHead(PendingMsg{From: p.ID}) + " 같은 과제를 이어서 진행해 주세요.")
	if r.Name != p.Name {
		t.Fatal("자동 제목이 인계 이름을 덮음")
	}
	index("새 이름")
	if r.Name != "새 이름" {
		t.Fatal("직접 바꾼 이름 누락")
	}
}

type handoffEchoTerm struct {
	fakeTerm
	session *Session
}

func (e *handoffEchoTerm) Write(b []byte) (int, error) {
	n, err := e.fakeTerm.Write(b)
	e.session.mu.Lock()
	e.session.noteBurst(b, time.Now())
	e.session.mu.Unlock()
	return n, err
}

func TestHandoffBuildFlagArchivesOriginal(t *testing.T) {
	s, p, c, _ := handoffPair(t)
	s.push = loadPush(t.TempDir())
	p.Agent = "codex"
	c.requestLife.Once = false
	input, _ := json.Marshal(map[string]string{"note": strings.Repeat("가", 1900) + " CODE_SIGNING_ALLOWED=NO " + strings.Repeat("끝", 200)})
	if msg, bad := s.mcpHandoff(p, input); bad {
		t.Fatal(msg)
	}
	n := s.get(p.handoff.Next)
	term := &handoffEchoTerm{session: n}
	n.mu.Lock()
	n.term = term
	n.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
	n.mu.Unlock()
	if ok, err := n.typeInitPrompt(n.Prompt, time.Now()); !ok || err != nil || term.String() != n.Prompt+"\r" {
		t.Fatalf("전문 또는 Enter 누락: %v", err)
	}
	p.State = "idle"
	p.TaskLife.Turns++
	s.finishHandoff(p)
	if _, ok := s.shelf.get(p.ID); !ok || s.get(p.ID) != nil || c.ReplyTo != n.ID {
		t.Fatal("원본 보관 또는 자식 연결 실패")
	}
}
