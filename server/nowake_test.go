package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func sendTo(t *testing.T, s *Server, me *Session, body string) string {
	t.Helper()
	out, bad := s.mcpCall(me, "railpunch_send", json.RawMessage(body))
	if bad {
		t.Fatalf("send 실패: %s", out)
	}
	return out
}

// 깨우지 않음: 쉬는 세션에는 쌓이고(입력·알림 없음), 서버를 다시 켜도 남으며, 다음 메시지가 들어갈 때 그 앞에 붙어 한 입력으로 들어간다.
func TestNoWakeStacksAndMergesAfterRestart(t *testing.T) {
	s, me, to, ft, dir := newMsgServer(t)
	notified := 0
	to.notify = func(string, string) { notified++ }
	if out := sendTo(t, s, me, `{"to":"R-02","message":"참고 A","no_wake":true}`); !strings.Contains(out, "깨우지 않고 쌓아") {
		t.Fatalf("답: %s", out)
	}
	sendTo(t, s, me, `{"to":"R-02","message":"참고 B","no_wake":true}`)
	if ft.String() != "" || len(to.Pending) != 2 || !to.Pending[0].Quiet || !to.Pending[0].Auto {
		t.Fatalf("쌓이지 않음: %q %+v", ft.String(), to.Pending)
	}
	time.Sleep(10 * time.Millisecond)
	if notified != 0 {
		t.Fatal("깨우지 않음인데 알림")
	}
	if m := s.msgs.byID[to.Pending[0].ID]; m.Status != msgStAuto || m.Reason != quietReason {
		t.Fatalf("메시지함 기록: %+v", m)
	}
	s.flushPending(time.Now()) // 쉬는 중이면 그대로
	if ft.String() != "" || len(to.Pending) != 2 {
		t.Fatalf("쉬는 세션에 넣음: %q", ft.String())
	}
	// 다시 켜기
	to2 := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: to.Meta, State: "idle", GateState: "ok", term: ft}
	s2 := &Server{sessions: map[string]*Session{"R-01": me, "R-02": to2}, projects: s.projects, pii: &PII{}, msgs: loadMsgStore(dir)}
	s2.restorePending()
	if len(to2.Pending) != 2 || !to2.Pending[0].Quiet || !to2.Pending[1].Quiet || !to2.Pending[0].Auto || to2.Pending[0].Text != "참고 A" {
		t.Fatalf("다시 켠 뒤 쌓인 것: %+v", to2.Pending)
	}
	if out := sendTo(t, s2, me, `{"to":"R-02","message":"급한 일"}`); !strings.Contains(out, "바로 전달") {
		t.Fatalf("깨우는 send: %s", out)
	}
	want := "[R-01 → 메시지]\n참고 A\n\n[R-01 → 메시지]\n참고 B\n\n[R-01 → 메시지]\n급한 일"
	if got := ft.String(); !strings.Contains(got, want) || strings.Count(got, "\r") != 1 {
		t.Fatalf("한 입력으로 앞에 붙지 않음: %q", got)
	}
	if len(to2.Pending) != 0 {
		t.Fatalf("남은 대기: %+v", to2.Pending)
	}
	for _, m := range s2.msgs.byID {
		if m.Status != msgStSent || m.Reason != "" {
			t.Fatalf("전달 기록: %+v", m)
		}
	}
}

// 맡긴 일 결과로 깨어날 때도 쌓인 것이 결과 앞에 붙는다.
func TestNoWakeMergesBeforeResult(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	child := &Session{ID: "R-03", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-03"}`), State: "idle", GateState: "ok"}
	s.sessions["R-03"] = child
	sendTo(t, s, me, `{"to":"R-02","message":"나중에 볼 소식","no_wake":true}`)
	if !s.deliverResult(child, "R-02", "[R-03 결과]", "결과 본문") {
		t.Fatal("결과 전달 실패")
	}
	if got := ft.String(); !strings.Contains(got, "[R-01 → 메시지]\n나중에 볼 소식\n\n[R-03 결과]\n결과 본문") {
		t.Fatalf("결과 앞에 붙지 않음: %q", got)
	}
	if len(to.Pending) != 0 {
		t.Fatalf("남은 대기: %+v", to.Pending)
	}
}

// 받는 세션이 일하는 중이면 no_wake여도 지금과 같다(다음 차례로 바로 넣음).
func TestNoWakeWorkingTargetUnchanged(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	to.State = "working"
	if out := sendTo(t, s, me, `{"to":"R-02","message":"지금 일 참고","no_wake":true}`); !strings.Contains(out, "바로 전달") {
		t.Fatalf("일하는 중인데 쌓음: %s", out)
	}
	if !strings.Contains(ft.String(), "[R-01 → 메시지]\n지금 일 참고") || len(to.Pending) != 0 {
		t.Fatalf("넣지 않음: %q %+v", ft.String(), to.Pending)
	}
}

// 사람 입력 등 다른 길로 일하기 시작하면 쌓인 것을 한 번에 다음 차례로 넣는다.
func TestNoWakeFlushWhenWorkingElsewhere(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	sendTo(t, s, me, `{"to":"R-02","message":"하나","no_wake":true}`)
	sendTo(t, s, me, `{"to":"R-02","message":"둘","no_wake":true}`)
	to.mu.Lock()
	to.State, to.StateAt = "working", time.Now() // 사람이 터미널에서 일을 시킴
	to.mu.Unlock()
	s.flushPending(time.Now())
	if got := ft.String(); !strings.Contains(got, "[R-01 → 메시지]\n하나\n\n[R-01 → 메시지]\n둘") || strings.Count(got, "\r") != 1 {
		t.Fatalf("한 번에 넣지 않음: %q", got)
	}
	if len(to.Pending) != 0 {
		t.Fatalf("남은 대기: %+v", to.Pending)
	}
}

// 자동 전달이 아닌 프로젝트: 쌓기만 하고(알림 없음) 사람 확인으로 남는다. 서버가 붙여 넣지 않는다.
func TestNoWakeManualProjectStaysForHuman(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	_ = s.projects.SetAutoSend(DefaultID, false)
	if out := sendTo(t, s, me, `{"to":"R-02","message":"참고","no_wake":true}`); !strings.Contains(out, "'보내기'") {
		t.Fatalf("답: %s", out)
	}
	q := to.Pending[0]
	if !q.Quiet || q.Auto {
		t.Fatalf("쌓임 표시: %+v", q)
	}
	if m := s.msgs.byID[q.ID]; m.Status != msgStPend || m.Reason != quietReason {
		t.Fatalf("메시지함: %+v", m)
	}
	to.State = "working"
	s.flushPending(time.Now())
	if ft.String() != "" {
		t.Fatalf("사람 확인 없이 넣음: %q", ft.String())
	}
	to.State = "idle"
	if err := s.deliverNow(to, PendingMsg{ID: "x1", From: "R-01", Text: "사람이 보냄"}, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ft.String(), "참고") || len(to.Pending) != 1 {
		t.Fatalf("확인 안 한 쌓인 것을 붙임: %q", ft.String())
	}
}

// 쌓인 것은 보통 대기 10개 한도에 세지 않고, 따로 10개까지.
func TestNoWakeSeparateLimit(t *testing.T) {
	s, me, to, _, _ := newMsgServer(t)
	_ = s.projects.SetAutoSend(DefaultID, false)
	for i := 0; i < quietMax; i++ {
		sendTo(t, s, me, fmt.Sprintf(`{"to":"R-02","message":"q%d","no_wake":true}`, i))
	}
	if out, bad := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"넘침","no_wake":true}`)); !bad {
		t.Fatalf("한도 넘김: %s", out)
	}
	sendTo(t, s, me, `{"to":"R-02","message":"보통"}`)
	if n, q := to.pendingCountsLocked(); n != 1 || q != quietMax {
		t.Fatalf("수: %d %d", n, q)
	}
}

func TestDupJudge(t *testing.T) {
	long := strings.Repeat("고친 파일은 a.go와 b.go이고 시험은 모두 통과했습니다. ", 3)
	cases := []struct {
		prev, cur string
		same      bool
		tail      string
	}{
		{"끝났습니다", "끝났습니다", true, ""},
		{"끝났습니다.\n\n자세한 것은 위키", "  끝났습니다. 자세한 것은   위키\n", true, ""},
		{"끝났습니다", "끝났습니다" + heldResultNote, true, ""},
		{"끝났습니다", "안 끝났습니다", false, ""},
		{long, long + "\n\n해시: abc123", false, "해시: abc123"},
		{long + " 해시: abc123", long, false, ""}, // 새 결과가 앞 글의 앞부분뿐: 그대로(감사 ⑤)
		{long + " 승인 불가", long + " 승인", false, ""},
		{long, long + "\n\n해시: abc\n둘째 줄", false, "해시: abc\n둘째 줄"}, // 줄바꿈 유지
		{long + " 해시: abc123", long + " 해시: def456", false, ""},
		{"짧은 머리", "짧은 머리 뒤에 다른 결과", false, ""}, // 40자 안 되는 앞부분으로는 줄이지 않는다
		{long + "끝", long + "끝말잇기", false, ""}, // 낱말 중간에서 갈림
	}
	for i, c := range cases {
		same, tail := dupJudge(c.prev, c.cur)
		if same != c.same || tail != c.tail {
			t.Errorf("%d: same=%v tail=%q, 기대 %v %q", i, same, tail, c.same, c.tail)
		}
	}
}

// 맡은 세션이 send로 이미 전달한 글과 같은 자동 결과는 한 줄로 줄이고, 다른 결과는 그대로 보낸다.
func TestDuplicateResultShortened(t *testing.T) {
	s, _, _, ft, _ := newMsgServer(t)
	child := &Session{ID: "R-03", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-03"}`), State: "idle", GateState: "ok"}
	s.sessions["R-03"] = child
	if out := sendTo(t, s, child, `{"to":"R-02","message":"작업 끝. 바꾼 파일: x.go\n시험 통과"}`); !strings.Contains(out, "바로 전달") {
		t.Fatalf("send: %s", out)
	}
	mark := len(ft.String())
	s.deliverResult(child, "R-02", "[R-03 결과]", "작업 끝.  바꾼 파일: x.go\n\n시험 통과\n")
	got := ft.String()[mark:]
	if !strings.Contains(got, "[R-03 결과]\n위에서 보낸 결과와 같음") || strings.Contains(got, "x.go") {
		t.Fatalf("줄이지 않음: %q", got)
	}
	mark = len(ft.String())
	s.deliverResult(child, "R-02", "[R-03 결과]", "다른 결과: y.go도 고침")
	if got := ft.String()[mark:]; !strings.Contains(got, "다른 결과: y.go도 고침") || strings.Contains(got, "같음") {
		t.Fatalf("다른 결과를 줄임: %q", got)
	}
	// 다른 세션이 보낸 같은 글은 견주지 않는다
	other := &Session{ID: "R-04", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-04"}`), State: "idle", GateState: "ok"}
	s.sessions["R-04"] = other
	mark = len(ft.String())
	s.deliverResult(other, "R-02", "[R-04 결과]", "다른 결과: y.go도 고침")
	if got := ft.String()[mark:]; strings.Contains(got, "같음") {
		t.Fatalf("다른 세션 글과 견줌: %q", got)
	}
}

// Enter만 실패하는 터미널(붙여넣기는 됐는데 제출이 보류된 경우, errStaged).
type enterFailTerm struct{ *fakeTerm }

func (e enterFailTerm) Write(p []byte) (int, error) {
	if string(p) == "\r" {
		return 0, errors.New("enter 실패")
	}
	return e.fakeTerm.Write(p)
}

func setState(x *Session, st string) {
	x.mu.Lock()
	x.State, x.StateAt = st, time.Now()
	x.mu.Unlock()
}

// 감사 ①: 쌓인 것을 다른 전달이 먼저 넣었으면, 낡은 사본으로 다시 넣지 않는다.
func TestNoWakeNoDoubleDelivery(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	sendTo(t, s, me, `{"to":"R-02","message":"참고 A","no_wake":true}`)
	sendTo(t, s, me, `{"to":"R-02","message":"참고 B","no_wake":true}`)
	stale := to.Pending[1] // flushQuiet가 들고 있던 사본
	sendTo(t, s, me, `{"to":"R-02","message":"깨움"}`)
	if err := s.deliverNow(to, stale, true); !errors.Is(err, errGone) {
		t.Fatalf("낡은 사본을 넣음: %v", err)
	}
	setState(to, "working")
	s.flushPending(time.Now())
	if n := strings.Count(ft.String(), "참고 B"); n != 1 {
		t.Fatalf("참고 B %d번: %q", n, ft.String())
	}
}

// 감사 ②: 쌓인 send는 부모에게 들어간 것이 아니므로 자동 회신 생략(askBack)을 풀지 않는다.
func TestNoWakeKeepsAskBack(t *testing.T) {
	s, _, parent, _, _ := newMsgServer(t)
	child := &Session{ID: "R-03", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-03"}`), State: "working", GateState: "ok", ReplyTo: parent.ID, askBack: askTurn}
	s.sessions["R-03"] = child
	sendTo(t, s, child, `{"to":"R-02","message":"중간 소식","no_wake":true}`)
	if child.askBack != askTurn || len(parent.Pending) != 1 || !parent.Pending[0].Quiet {
		t.Fatalf("askBack=%v pending=%+v", child.askBack, parent.Pending)
	}
	sendTo(t, s, child, `{"to":"R-02","message":"직접 보낸 답"}`) // 실제로 들어가는 send는 지금처럼 센다
	if child.askBack != askNone {
		t.Fatalf("들어간 send인데 askBack=%v", child.askBack)
	}
}

// 감사 ③: 붙여 넣은 뒤 Enter가 보류돼도 쌓인 것은 쌓인 칸에 남고, 보통 대기가 찼어도 결과는 버리지 않는다. 재시작 뒤도 같다.
func TestNoWakeStagedKeepsResult(t *testing.T) {
	s, me, to, ft, dir := newMsgServer(t)
	for i := 0; i < pendingMax; i++ {
		id := fmt.Sprintf("n%d", i)
		to.Pending = append(to.Pending, PendingMsg{ID: id, From: "R-09", Text: "확인 대기"})
		s.msgs.add(Msg{ID: id, Project: DefaultID, From: "R-09", To: "R-02", ToSession: "R-02", Text: "확인 대기", At: time.Now()})
	}
	sendTo(t, s, me, `{"to":"R-02","message":"쌓인 소식","no_wake":true}`)
	child := &Session{ID: "R-03", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-03"}`), State: "idle", GateState: "ok"}
	s.sessions["R-03"] = child
	to.term = enterFailTerm{ft}
	s.deliverResult(child, "R-02", "[R-03 결과]", "결과 본문")
	check := func(x *Session) {
		t.Helper()
		x.mu.Lock()
		defer x.mu.Unlock()
		var result, quiet *PendingMsg
		for i := range x.Pending {
			switch x.Pending[i].Text {
			case "결과 본문":
				result = &x.Pending[i]
			case "쌓인 소식":
				quiet = &x.Pending[i]
			}
		}
		if result == nil || quiet == nil || !quiet.Quiet || quiet.Reason != quietStaged || quiet.Auto {
			t.Fatalf("결과=%v 쌓인=%+v (%d개)", result != nil, quiet, len(x.Pending))
		}
		if n, q := x.pendingCountsLocked(); n != pendingMax || q != 1 { // 결과는 보통 칸에 세지 않는다
			t.Fatalf("칸: %d %d", n, q)
		}
	}
	check(to)
	to2 := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: to.Meta, State: "idle", GateState: "ok", term: ft}
	s2 := &Server{sessions: map[string]*Session{"R-01": me, "R-02": to2, "R-03": child}, projects: s.projects, pii: &PII{}, msgs: loadMsgStore(dir)}
	s2.restorePending()
	check(to2)
	// 사람 확인으로 넘긴 것은 서버가 다시 넣지 않는다
	setState(to2, "working")
	s2.flushPending(time.Now())
	if strings.Count(ft.String(), "쌓인 소식") != 1 {
		t.Fatalf("보류된 것을 다시 넣음: %q", ft.String())
	}
}

// 감사 ④: 넣는 순간 자동 전달 여부를 다시 판정한다(보낸 세션이 다른 프로젝트로 옮김, 자동 전달을 끔).
func TestNoWakeRejudgeAtDelivery(t *testing.T) {
	for _, change := range []string{"move", "autosend-off"} {
		t.Run(change, func(t *testing.T) {
			s, me, to, ft, _ := newMsgServer(t)
			third := &Session{ID: "R-05", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-05"}`), State: "idle", GateState: "ok"}
			s.sessions["R-05"] = third
			sendTo(t, s, me, `{"to":"R-02","message":"쌓인 소식","no_wake":true}`)
			id := to.Pending[0].ID
			switch change {
			case "move":
				me.mu.Lock()
				me.Project = "다른 프로젝트"
				me.mu.Unlock()
				sendTo(t, s, third, `{"to":"R-02","message":"깨움"}`)
			case "autosend-off":
				_ = s.projects.SetAutoSend(DefaultID, false)
				if err := s.deliverNow(to, PendingMsg{ID: "h1", From: "R-05", FromSession: "R-05", Text: "깨움"}, false); err != nil {
					t.Fatal(err)
				}
			}
			if strings.Contains(ft.String(), "쌓인 소식") {
				t.Fatalf("사람 확인 없이 넣음: %q", ft.String())
			}
			if len(to.Pending) != 1 || to.Pending[0].ID != id || to.Pending[0].Auto || s.msgs.byID[id].Status != msgStPend {
				t.Fatalf("사람 확인 대기로 바뀌지 않음: %+v %+v", to.Pending, s.msgs.byID[id])
			}
		})
	}
}

// 감사 ⑥: 자식이 쌓아 둔 send와 그 자식의 자동 결과가 같으면 한 번만 넣는다.
func TestNoWakeSameTextOnce(t *testing.T) {
	s, _, parent, ft, _ := newMsgServer(t)
	child := &Session{ID: "R-03", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-03"}`), State: "working", GateState: "ok", ReplyTo: "R-02"}
	s.sessions["R-03"] = child
	sendTo(t, s, child, `{"to":"R-02","message":"다 끝났습니다. 바꾼 파일 a.go","no_wake":true}`)
	qid := parent.Pending[0].ID
	s.deliverResult(child, "R-02", "[R-03 결과]", "다 끝났습니다.\n바꾼 파일 a.go")
	if n := strings.Count(ft.String(), "바꾼 파일 a.go"); n != 1 {
		t.Fatalf("같은 글 %d번: %q", n, ft.String())
	}
	if len(parent.Pending) != 0 || s.msgs.byID[qid].Status != msgStSent {
		t.Fatalf("쌓인 것 처리: %+v %+v", parent.Pending, s.msgs.byID[qid])
	}
}

// ⑧을 뺀 뒤의 한계(R-13 재감사 결정): 쉬는 중에는 넣지 않고, 1초 검사에서 일하는 중으로 보일 때만 넣는다.
// 짧은 차례(사람 키 5초 안에 끝남)를 놓치면 다음에 깨어날 때까지 남는다.
func TestNoWakeShortTurnWaitsForNextWake(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	sendTo(t, s, me, `{"to":"R-02","message":"쌓인 소식","no_wake":true}`)
	to.mu.Lock()
	to.humanAt = time.Now()
	to.mu.Unlock()
	setState(to, "working")
	s.flushPending(time.Now()) // 사람 키 5초 안: 막힘
	setState(to, "idle")       // 짧은 일이 끝남
	to.mu.Lock()
	to.humanAt = time.Now().Add(-time.Minute)
	to.mu.Unlock()
	s.flushPending(time.Now())
	if ft.String() != "" || len(to.Pending) != 1 {
		t.Fatalf("쉬는 중에 넣음: %q", ft.String())
	}
	setState(to, "working") // 다음에 깨어남
	s.flushPending(time.Now())
	if !strings.Contains(ft.String(), "쌓인 소식") || len(to.Pending) != 0 {
		t.Fatalf("깨어났는데 남음: %q %+v", ft.String(), to.Pending)
	}
}

// 재감사 ①: 쌓인 메시지가 있어도 넘기기가 끝나고, 쌓인 것은 새 세대로 옮겨진다.
func TestNoWakeHandoffCarriesQuiet(t *testing.T) {
	s, p, c, _ := handoffPair(t)
	s.push = loadPush(t.TempDir())
	p.handoff.Permission = permAsk
	p.Meta = json.RawMessage(`{"id":"R-02","text":"master","request":"original"}`)
	c.requestLife.Once = false
	p.Pending = []PendingMsg{{ID: "q1", From: "R-05", Text: "쌓인 소식", At: time.Now(), Quiet: true, Reason: quietReason}}
	if msg, bad := s.mcpHandoff(p, json.RawMessage(handoffInput)); bad {
		t.Fatal(msg)
	}
	n := s.get(p.handoff.Next)
	if ok, err := n.typeInitPrompt(n.Prompt, time.Now()); !ok || err != nil {
		t.Fatal(err)
	}
	p.State = "idle"
	p.TaskLife.Turns++
	s.finishHandoff(p)
	if s.get(p.ID) != nil || len(n.Pending) != 1 || !n.Pending[0].Quiet || n.Pending[0].ID != "q1" {
		t.Fatalf("넘기기 미완료 또는 쌓인 것 누락: 원본 남음=%v %+v", s.get(p.ID) != nil, n.Pending)
	}
}

// 재감사 ②: 받지 못한 결과가 20개 이상이면 새로 맡기지 않는다.
func TestResultBacklogBlocksRequest(t *testing.T) {
	s, me, _, _, _ := newMsgServer(t)
	for i := 0; i < resultBacklogMax; i++ {
		s.msgs.add(Msg{ID: fmt.Sprintf("r%d", i), Project: DefaultID, From: "R-09", To: "R-01", ToSession: "R-01", Head: "[R-09 결과]", Text: "[R-09 결과]\n본문", At: time.Now(), Via: "result"})
	}
	out, bad := s.mcpCall(me, "railpunch_request", json.RawMessage(`{"prompt":"일"}`))
	if !bad || !strings.Contains(out, "받지 못한 결과") {
		t.Fatalf("거절하지 않음: %v %s", bad, out)
	}
}

// 재감사 ②·⑦: 재시작 복원은 결과를 수와 상관없이 모두 되살리고, 결과를 보통 칸에 세지 않아 순서와 상관없이 같다.
func TestRestoreResultsSeparateFromNormal(t *testing.T) {
	for _, resultsFirst := range []bool{true, false} {
		s, me, _, ft, dir := newMsgServer(t)
		addResults := func() {
			for i := 0; i < 25; i++ {
				s.msgs.add(Msg{ID: fmt.Sprintf("r%02d", i), Project: DefaultID, From: "R-09", To: "R-02", ToSession: "R-02", Head: "[R-09 결과]", Text: "[R-09 결과]\n본문", At: time.Now(), Via: "result"})
			}
		}
		addNormal := func() {
			for i := 0; i < pendingMax; i++ {
				s.msgs.add(Msg{ID: fmt.Sprintf("n%02d", i), Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "확인 대기", At: time.Now()})
			}
		}
		if resultsFirst {
			addResults()
			addNormal()
		} else {
			addNormal()
			addResults()
		}
		to2 := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", term: ft}
		s2 := &Server{sessions: map[string]*Session{"R-01": me, "R-02": to2}, projects: s.projects, pii: &PII{}, msgs: loadMsgStore(dir)}
		s2.restorePending()
		results := 0
		for _, p := range to2.Pending {
			if p.isResult() {
				results++
			}
		}
		if n, _ := to2.pendingCountsLocked(); n != pendingMax || results != 25 {
			t.Fatalf("결과 먼저=%v: 보통 %d 결과 %d", resultsFirst, n, results)
		}
	}
}

// 붙여넣기는 됐는데 Enter 전에 대기열에서 빠지는 터미널(버리기와 겹친 경우를 흉내).
type dropOnPasteTerm struct {
	*fakeTerm
	sess *Session
	id   string
}

func (d dropOnPasteTerm) Write(p []byte) (int, error) {
	if string(p) != "\r" {
		d.sess.mu.Lock()
		keep := d.sess.Pending[:0]
		for _, m := range d.sess.Pending {
			if m.ID != d.id {
				keep = append(keep, m)
			}
		}
		d.sess.Pending = keep
		d.sess.mu.Unlock()
	}
	return d.fakeTerm.Write(p)
}

// 재감사 ③: 사람이 버린 메시지는 넣지 않고, 전달됨으로 덮지 않는다(쌓인 것·보통 대기 둘 다).
func TestDroppedMessageNotDelivered(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	_ = s.projects.SetAutoSend(DefaultID, false)
	sendTo(t, s, me, `{"to":"R-02","message":"버릴 글"}`)
	stale := to.Pending[0]
	w := httptest.NewRecorder()
	s.deliverPending(w, httptest.NewRequest("POST", "/", nil), to, stale.ID, false)
	if w.Code != 200 || s.msgs.byID[stale.ID].Status != msgStDrop {
		t.Fatalf("버리기: %d %+v", w.Code, s.msgs.byID[stale.ID])
	}
	if err := s.deliverNow(to, stale, true); !errors.Is(err, errGone) || ft.String() != "" {
		t.Fatalf("버린 글을 넣음: %v %q", err, ft.String())
	}
	if _, to2 := s.msgs.delivered(stale.ID, true); s.msgs.byID[stale.ID].Status != msgStDrop || to2 != "R-02" {
		t.Fatalf("버림을 전달됨으로 덮음: %+v", s.msgs.byID[stale.ID])
	}
	// Enter 직전에 빠졌으면 Enter를 누르지 않는다
	sendTo(t, s, me, `{"to":"R-02","message":"두 번째"}`)
	m := to.Pending[0]
	to.term = dropOnPasteTerm{ft, to, m.ID}
	if err := s.deliverNow(to, m, false); !errors.Is(err, errGone) || strings.Contains(ft.String(), "\r") {
		t.Fatalf("Enter 직전 확인 없음: %v %q", err, ft.String())
	}
}

// 재감사 ④: 보낸 세션 번호가 다른 세션에 다시 쓰이면 「보낸 세션」으로 보지 않고 사람 확인으로 돌린다.
func TestNoWakeReusedSenderNumber(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	me.CreatedAt = time.Now().Add(-time.Hour)
	sendTo(t, s, me, `{"to":"R-02","message":"쌓인 소식","no_wake":true}`)
	id := to.Pending[0].ID
	other := &Session{ID: "R-01", Agent: "claude", Project: DefaultID, GateState: "ok", Meta: json.RawMessage(`{"id":"R-01"}`), CreatedAt: time.Now()}
	s.mu.Lock()
	s.sessions["R-01"] = other // 같은 번호의 다른 세션
	s.mu.Unlock()
	setState(to, "working")
	s.flushPending(time.Now())
	if strings.Contains(ft.String(), "쌓인 소식") || to.Pending[0].Auto || s.msgs.byID[id].Status != msgStPend {
		t.Fatalf("다른 세션을 보낸 세션으로 봄: %q %+v", ft.String(), to.Pending)
	}
}

// 3차 감사 ①: 자동 전달이 실패한 뒤 늦게 도는 hold가 사람이 버린 것을 대기로 되살리지 않는다(재시작 복원도).
func TestHoldDoesNotReviveDropped(t *testing.T) {
	s, _, _, _, dir := newMsgServer(t)
	s.msgs.add(Msg{ID: "h1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "버릴 글", At: time.Now()})
	s.msgs.setStatus("h1", msgStDrop)
	s.msgs.hold("h1", "typing")
	if m := s.msgs.byID["h1"]; m.Status != msgStDrop {
		t.Fatalf("버림을 대기로 덮음: %+v", m)
	}
	if m := loadMsgStore(dir).byID["h1"]; m == nil || m.Status != msgStDrop {
		t.Fatalf("다시 켠 뒤: %+v", m)
	}
}

// 3차 감사 ②: flushPending이 고른 사람 입력을 그사이 사람이 버렸으면 /clear·붙여넣기·Enter를 하지 않는다.
func TestFlushHumanSkipsDropped(t *testing.T) {
	s, _, to, ft, _ := newMsgServer(t)
	if err := to.holdHuman("버린 사람 입력", "init"); err != nil {
		t.Fatal(err)
	}
	to.mu.Lock()
	copyMsg := to.Pending[0]
	copyMsg.Clear = true
	to.Pending = nil // 버리기가 먼저 지움
	to.mu.Unlock()
	s.flushHuman(to, copyMsg)
	if ft.String() != "" {
		t.Fatalf("버린 입력을 넣음: %q", ft.String())
	}
}

// 3차 감사 ③: 세대를 넘기는 중(원본이 Ended로 표시됨) 메시지함을 봐도 그 세션에 온 대기 메시지를 만료시키지 않는다.
func TestExpireSkipsGenerationHandoff(t *testing.T) {
	s, _, to, _, _ := newMsgServer(t)
	s.msgs.add(Msg{ID: "g1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "옮겨질 글", At: time.Now()})
	to.mu.Lock()
	to.handoffPending, to.handoff.Next, to.handoff.NextAt, to.Ended, to.shelving = true, "R-02-next", time.Now(), true, true
	to.mu.Unlock()
	s.msgs.mu.Lock()
	s.expireGone(s.msgs.byID["g1"])
	s.msgs.mu.Unlock()
	if m := s.msgs.byID["g1"]; m.Status != msgStPend {
		t.Fatalf("넘기는 중에 만료: %+v", m)
	}
	to.mu.Lock()
	to.handoffPending, to.handoff.Next = false, "" // 넘김 없이 끝난 세션은 그대로 만료
	to.mu.Unlock()
	s.msgs.mu.Lock()
	s.expireGone(s.msgs.byID["g1"])
	s.msgs.mu.Unlock()
	if m := s.msgs.byID["g1"]; m.Status != msgStExpire {
		t.Fatalf("끝난 세션인데 만료하지 않음: %+v", m)
	}
}

// 3차 감사 ④: 부모가 세대를 넘긴 뒤 들어가는(쌓였던) 후속 요청도 부모가 보낸 것으로 본다(원본 고유값).
func TestFromParentAcrossGeneration(t *testing.T) {
	s, _, _, _, _ := newMsgServer(t)
	oldParent := &Session{ID: "P-01", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"P-01"}`), CreatedAt: time.Now().Add(-time.Hour)}
	origin := originKey(oldParent)
	next := &Session{ID: "P-01-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"P-01-R2"}`), CreatedAt: time.Now(), TaskLife: TaskLifeView{Ticket: "P-01", Origin: origin}}
	child := &Session{ID: "C-01", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"C-01"}`), ReplyTo: next.ID}
	s.sessions = map[string]*Session{next.ID: next, child.ID: child}
	s.msgs.add(Msg{ID: "f1", Project: DefaultID, From: "P-01", To: "C-01", FromSession: oldParent.ID, FromOrigin: origin, ToSession: child.ID, Text: "후속 요청", At: time.Now()})
	csn := child.snapshot()
	if !s.fromParent(&csn, PendingMsg{ID: "f1", From: "P-01", Text: "후속 요청"}) {
		t.Fatal("세대를 넘긴 부모의 후속 요청을 부모 것으로 보지 않음")
	}
	s.msgs.add(Msg{ID: "f2", Project: DefaultID, From: "P-01", To: "C-01", FromSession: "X-99", FromOrigin: "다른 과제", ToSession: child.ID, Text: "남의 글", At: time.Now()})
	if s.fromParent(&csn, PendingMsg{ID: "f2", From: "P-01", Text: "남의 글"}) {
		t.Fatal("다른 과제의 글을 부모 것으로 봄")
	}
}

// 4차 감사 ③: 세대 넘김으로 합쳐 쌓인 칸이 10개를 넘으면 오래된 것부터 보통 대기로 바꾸고 메시지함도 맞춘다. 재시작 복원도 같다.
func TestQuietOverflowOnMergeAndRestore(t *testing.T) {
	s, _, to, ft, dir := newMsgServer(t)
	next := &Session{ID: "R-02-R7", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", term: ft}
	s.sessions[next.ID] = next
	base := time.Now().Add(-time.Hour)
	add := func(x *Session, id string, at time.Time) {
		x.Pending = append(x.Pending, PendingMsg{ID: id, From: "R-01", Text: id, At: at, Quiet: true, Auto: true, Reason: quietReason})
		s.msgs.add(Msg{ID: id, Project: DefaultID, From: "R-01", To: "R-02", ToSession: x.ID, Text: id, At: at, Status: msgStAuto, Reason: quietReason})
	}
	for i := 0; i < 6; i++ {
		add(to, fmt.Sprintf("old%d", i), base.Add(time.Duration(i)*time.Minute))
		add(next, fmt.Sprintf("new%d", i), base.Add(time.Duration(30+i)*time.Minute))
	}
	s.movePending(to, next, "R-02")
	if m := s.msgs.byID["old0"]; m.ToOrigin != originKey(next) || m.ToSession != next.ID { // 옛 메시지도 새 세대 열쇠로 찾게
		t.Fatalf("옮긴 메시지 주소: %+v", m)
	}
	check := func(x *Session, st *msgStore) {
		t.Helper()
		n, q := x.pendingCountsLocked()
		if q != quietMax || n != 2 || len(x.Pending) != 12 {
			t.Fatalf("칸: 보통 %d 쌓임 %d 전체 %d", n, q, len(x.Pending))
		}
		for _, p := range x.Pending {
			m := st.byID[p.ID]
			if !p.Quiet && (p.ID != "old0" && p.ID != "old1" || m.Status != msgStPend || m.Reason != "") {
				t.Fatalf("오래된 것부터 바꾸지 않았거나 메시지함이 어긋남: %+v %+v", p, m)
			}
		}
	}
	check(next, s.msgs)
	next2 := &Session{ID: "R-02-R7", Agent: "claude", Project: DefaultID, Meta: next.Meta, State: "idle", GateState: "ok", term: ft}
	s2 := &Server{sessions: map[string]*Session{next2.ID: next2}, projects: s.projects, pii: &PII{}, msgs: loadMsgStore(dir)}
	s2.restorePending()
	check(next2, s2.msgs)
}

// 4차 감사 ④: 메시지함에서 만료된 쌓인 메시지는 되살아나지 않고, 깨울 때 붙지 않으며, 사람이 다시 보낼 수도 없다.
func TestExpiredQuietNotRevived(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	sendTo(t, s, me, `{"to":"R-02","message":"만료될 소식","no_wake":true}`)
	q := to.Pending[0]
	s.msgs.setStatus(q.ID, msgStExpire)
	sendTo(t, s, me, `{"to":"R-02","message":"깨움"}`)
	if strings.Contains(ft.String(), "만료될 소식") || len(to.Pending) != 0 || s.msgs.byID[q.ID].Status != msgStExpire {
		t.Fatalf("만료된 것을 붙이거나 되살림: %q %+v %+v", ft.String(), to.Pending, s.msgs.byID[q.ID])
	}
	to.Pending = []PendingMsg{q} // 화면에 남아 있던 사본으로 사람이 보내기
	w := httptest.NewRecorder()
	s.deliverPending(w, httptest.NewRequest("POST", "/", nil), to, q.ID, true)
	if w.Code == 200 || strings.Contains(ft.String(), "만료될 소식") || len(to.Pending) != 0 {
		t.Fatalf("만료된 것을 사람이 보냄: %d %q", w.Code, ft.String())
	}
}

// 4차 감사 ⑤: 세대 넘김 중 표시는 원본이 끝나거나 30분이 지나면 풀려, 원본에 온 메시지는 지금처럼 만료된다.
func TestHandoffInFlightBounded(t *testing.T) {
	now := time.Now()
	x := &Session{handoffPending: true, handoff: taskHandoff{Next: "N", NextAt: now.Add(-time.Minute)}}
	if !x.handoffInFlight(now) {
		t.Fatal("막 시작한 넘김")
	}
	x.handoff.NextAt = now.Add(-handoffMovingMax - time.Second)
	if x.handoffInFlight(now) {
		t.Fatal("30분 넘긴 넘김")
	}
	x.handoff.NextAt, x.Exited = now, true
	if x.handoffInFlight(now) {
		t.Fatal("원본이 끝났는데 넘김 중")
	}
}

// 4차 감사 ⑦: 세대를 넘긴 세션(실행 ID ≠ 티켓)도 세션 목록 숫자와 메시지함 조회에 옮긴 메시지가 보인다.
func TestMovedMessagesVisibleByRunID(t *testing.T) {
	s, _, _, _, _ := newMsgServer(t)
	next := &Session{ID: "R-02-R7", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R7"}`), State: "idle", GateState: "ok", TaskLife: TaskLifeView{Ticket: "R-02"}}
	s.sessions = map[string]*Session{next.ID: next}
	s.msgs.add(Msg{ID: "m1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: next.ID, ToOrigin: originKey(next), Text: "옮긴 글", At: time.Now()})
	w := httptest.NewRecorder()
	s.listSessions(w, httptest.NewRequest("GET", "/api/sessions", nil))
	var list []Session
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].MsgPending != 1 || list[0].MsgWaiting != 1 {
		t.Fatalf("세션 목록 숫자: %v %s", err, w.Body.String())
	}
	lw := httptest.NewRecorder()
	s.listMessages(lw, httptest.NewRequest("GET", "/api/messages?session=R-02-R7", nil))
	if !strings.Contains(lw.Body.String(), `"id":"m1"`) {
		t.Fatalf("메시지함 조회: %s", lw.Body.String())
	}
	pw := httptest.NewRecorder()
	s.messagePeers(pw, httptest.NewRequest("GET", "/api/messages/peers?session=R-02-R7", nil))
	if !strings.Contains(pw.Body.String(), `"pending":1`) {
		t.Fatalf("상대 목록: %s", pw.Body.String())
	}
}

// 4차 감사 ③(복원): 메시지함에 쌓인 기록이 10개를 넘게 남아 있으면 되살릴 때 모두 대기열에 올리고, 넘치는 오래된 것은 보통 대기로 바꾼다.
func TestQuietOverflowOnRestoreOnly(t *testing.T) {
	s, me, _, ft, dir := newMsgServer(t)
	base := time.Now().Add(-time.Hour)
	for i := 0; i < quietMax+2; i++ {
		s.msgs.add(Msg{ID: fmt.Sprintf("q%02d", i), Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "쌓임", At: base.Add(time.Duration(i) * time.Minute), Status: msgStAuto, Reason: quietReason})
	}
	to2 := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", term: ft}
	s2 := &Server{sessions: map[string]*Session{"R-01": me, "R-02": to2}, projects: s.projects, pii: &PII{}, msgs: loadMsgStore(dir)}
	s2.restorePending()
	n, q := to2.pendingCountsLocked()
	if len(to2.Pending) != quietMax+2 || q != quietMax || n != 2 {
		t.Fatalf("복원: 전체 %d 쌓임 %d 보통 %d", len(to2.Pending), q, n)
	}
	for _, id := range []string{"q00", "q01"} {
		if m := s2.msgs.byID[id]; m.Status != msgStPend || m.Reason != "" {
			t.Fatalf("메시지함이 어긋남: %+v", m)
		}
	}
}

// 7667 ①: 세대 넘김에서 대기분을 옮긴 뒤 자식의 부모 연결을 바꾸기 전에 사람이 결과를 보내도, 결과 전달 확인이 남지 않는다(한 번에 묶음).
func TestPromoteDeliverSerialized(t *testing.T) {
	s, _, old, _, _ := newMsgServer(t)
	old.CreatedAt = time.Now().Add(-time.Hour)
	child := &Session{ID: "C-01", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"C-01"}`), ReplyTo: old.ID, Depth: 1,
		requestLife: requestLife{Request: true, ParentAt: old.CreatedAt, PendingResults: []string{"res1"}}}
	nft := &fakeTerm{}
	next := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", CreatedAt: time.Now(), term: nft}
	s.sessions[child.ID], s.sessions[next.ID] = child, next
	old.Pending = []PendingMsg{{ID: "res1", From: "C-01", FromSession: child.ID, Head: "[C-01 결과]", Text: "결과 본문", At: time.Now()}}
	s.msgs.add(Msg{ID: "res1", Project: DefaultID, From: "C-01", To: "R-02", FromSession: child.ID, ToSession: old.ID, Head: "[C-01 결과]", Text: "[C-01 결과]\n결과 본문", At: time.Now(), Via: "result"})
	done := make(chan int, 1)
	promoteMovedHook = func() {
		go func() {
			w := httptest.NewRecorder()
			s.deliverPending(w, httptest.NewRequest("POST", "/", nil), next, "res1", true)
			done <- w.Code
		}()
		select { // 고친 뒤에는 넘김이 끝날 때까지 기다리므로 여기서 끝나지 않는다
		case <-done:
			done <- 0
		case <-time.After(300 * time.Millisecond):
		}
	}
	t.Cleanup(func() { promoteMovedHook = nil })
	s.generationMu.Lock()
	s.promoteGeneration(old, next)
	s.generationMu.Unlock()
	<-done
	csn := child.snapshot()
	if len(csn.requestLife.PendingResults) != 0 || !csn.requestLife.Delivered || !strings.Contains(nft.String(), "결과 본문") {
		t.Fatalf("결과 전달 확인이 남음: %+v %q", csn.requestLife, nft.String())
	}
}

// 5차 감사 ②: 세대 넘김과 버리기·넣기가 함께 돌아도 경쟁이 없다(-race로 본다).
func TestPromoteConcurrentDrops(t *testing.T) {
	for round := 0; round < 20; round++ {
		s, _, old, _, _ := newMsgServer(t)
		next := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", term: &fakeTerm{}}
		s.sessions[next.ID] = next
		old.Pending = make([]PendingMsg, 0, 32) // 여유 칸: 예전에는 합칠 때 옛 배열에 덧써서 경쟁했다
		for i := 0; i < 8; i++ {
			id := fmt.Sprintf("q%d", i)
			x := old
			if i%2 == 1 {
				x = next
			}
			x.Pending = append(x.Pending, PendingMsg{ID: id, From: "R-01", Text: id, At: time.Now(), Quiet: true, Reason: quietReason})
			s.msgs.add(Msg{ID: id, Project: DefaultID, From: "R-01", To: "R-02", ToSession: x.ID, Text: id, At: time.Now(), Reason: quietReason})
		}
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				for _, x := range []*Session{old, next} {
					s.deliverPending(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), x, id, false)
				}
			}(fmt.Sprintf("q%d", i))
		}
		s.generationMu.Lock()
		s.promoteGeneration(old, next)
		s.generationMu.Unlock()
		wg.Wait()
		for _, p := range append(old.snapshot().Pending, next.snapshot().Pending...) {
			if st := s.msgs.byID[p.ID].Status; st == msgStDrop {
				t.Fatalf("버린 것이 대기열에 남음: %s", p.ID)
			}
		}
	}
}

// 5차 감사 ③: 옛 세대를 완전히 지워도, 같은 티켓을 쓰는 살아 있는 세대의 메시지는 지우지도 만료시키지도 않는다.
func TestForgetKeepsLiveGeneration(t *testing.T) {
	s, _, old, _, _ := newMsgServer(t)
	delete(s.sessions, old.ID)
	next := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R2"}`), State: "idle", TaskLife: TaskLifeView{Ticket: "R-02"}}
	s.sessions[next.ID] = next
	next.Pending = []PendingMsg{{ID: "live", From: "R-01", Text: "산 세대 대기", At: time.Now()}}
	s.msgs.add(Msg{ID: "live", Project: DefaultID, From: "R-01", To: "R-02", ToSession: next.ID, Text: "산 세대 대기", At: time.Now()})
	s.msgs.add(Msg{ID: "gone", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "옛 세대 받음", At: time.Now(), Status: msgStSent})
	s.forgetMessages(ShelfItem{ID: "R-02", Ticket: "R-02"})
	if m := s.msgs.byID["live"]; m.Text == "" || m.Status != msgStPend || len(next.Pending) != 1 {
		t.Fatalf("산 세대 메시지를 지움: %+v %v", m, next.Pending)
	}
	if m := s.msgs.byID["gone"]; m.Text != "" {
		t.Fatalf("옛 세대 실행 ID 메시지가 남음: %+v", m)
	}
	delete(s.sessions, next.ID) // 산 세대도 없으면 예전처럼 티켓으로 지운다
	me := s.sessions["R-01"]
	me.Pending = []PendingMsg{{ID: "toMe", From: "R-02", Text: "지운 세션이 보낸 글", At: time.Now()}}
	s.msgs.add(Msg{ID: "toMe", Project: DefaultID, From: "R-02", To: "R-01", ToSession: "R-01", Text: "지운 세션이 보낸 글", At: time.Now()})
	s.forgetMessages(ShelfItem{ID: "R-02", Ticket: "R-02"})
	if m := s.msgs.byID["live"]; m.Text != "" || m.Status != msgStExpire {
		t.Fatalf("티켓으로 지우지 않음: %+v", m)
	}
	if p := me.snapshot().Pending; len(p) != 0 || s.msgs.byID["toMe"].Status != msgStExpire { // 만료한 것은 대기열에서도 뺀다(7667 ③)
		t.Fatalf("만료한 글이 대기열에 남음: %+v", p)
	}
}

// 5차 감사 ④·7667 ⑤: 티켓 열쇠는 받는 쪽 원본 고유값이 지금 세션과 같을 때만, 값이 없는 옛 메시지는 실행 ID로만 찾는다. 읽음은 두 열쇠에 적고 하나라도 읽었으면 읽음.
func TestMsgKeysMatchOrigin(t *testing.T) {
	s, _, _, _, _ := newMsgServer(t)
	cur := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R2"}`), State: "idle", GateState: "ok", CreatedAt: time.Now(), TaskLife: TaskLifeView{Ticket: "R-02", Origin: "지금 과제"}}
	s.sessions = map[string]*Session{cur.ID: cur}
	add := func(id, to, origin string) {
		s.msgs.add(Msg{ID: id, Project: DefaultID, From: "R-01", To: to, ToOrigin: origin, ToSession: cur.ID, Text: id, At: time.Now()})
	}
	add("mine", "R-02", "지금 과제")    // 티켓 + 같은 원본: 잡는다
	add("reused", "R-02", "지난 과제")  // 번호가 다시 쓰인 지난 과제: 안 잡는다
	add("legacy", "R-02", "")       // 원본 없는 옛 메시지, 티켓 열쇠: 안 잡는다
	add("legacyRun", "R-02-R2", "") // 원본 없는 옛 메시지, 실행 ID: 잡는다
	w := httptest.NewRecorder()
	s.listSessions(w, httptest.NewRequest("GET", "/api/sessions", nil))
	var list []Session
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].MsgPending != 2 {
		t.Fatalf("목록 숫자(2여야 함): %v %s", err, w.Body.String())
	}
	lw := httptest.NewRecorder()
	s.listMessages(lw, httptest.NewRequest("GET", "/api/messages?session=R-02-R2", nil))
	b := lw.Body.String()
	if !strings.Contains(b, `"id":"mine"`) || !strings.Contains(b, `"id":"legacyRun"`) || strings.Contains(b, `"id":"reused"`) || strings.Contains(b, `"id":"legacy"`) {
		t.Fatalf("메시지함 조회: %s", b)
	}
	rw := httptest.NewRecorder()
	s.readMessages(rw, httptest.NewRequest("POST", "/", strings.NewReader(`{"session":"R-02-R2","peer":"R-01"}`)))
	if _, a := s.msgs.readAt["R-02-R2\x00R-01"]; !a {
		t.Fatal("실행 ID 열쇠에 읽음이 없음")
	}
	if _, b := s.msgs.readAt["R-02\x00R-01"]; !b {
		t.Fatal("티켓 열쇠에 읽음이 없음")
	}
	delete(s.msgs.readAt, "R-02-R2\x00R-01") // 한 열쇠만 읽어도 읽은 것
	pw := httptest.NewRecorder()
	s.messagePeers(pw, httptest.NewRequest("GET", "/api/messages/peers?session=R-02-R2", nil))
	if !strings.Contains(pw.Body.String(), `"unread":0`) || !strings.Contains(pw.Body.String(), `"pending":2`) {
		t.Fatalf("상대 목록: %s", pw.Body.String())
	}
}

// 7667 ②: 받는 세션 번호가 다시 쓰이면 지난 과제에 쌓인 메시지는 새 과제에 들어가지 않고 만료된다(재시작 복원·전달 둘 다).
func TestReusedNumberQuietExpired(t *testing.T) {
	s, me, to, ft, dir := newMsgServer(t)
	to.CreatedAt = time.Now().Add(-time.Hour)
	sendTo(t, s, me, `{"to":"R-02","message":"지난 과제에 쌓인 글","no_wake":true}`)
	q := to.Pending[0]
	reborn := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", CreatedAt: time.Now(), term: ft}
	s2 := &Server{sessions: map[string]*Session{"R-01": me, "R-02": reborn}, projects: s.projects, pii: &PII{}, msgs: loadMsgStore(dir)}
	s2.restorePending()
	if len(reborn.Pending) != 0 || s2.msgs.byID[q.ID].Status != msgStExpire {
		t.Fatalf("복원: 새 과제에 되살림 %+v %+v", reborn.Pending, s2.msgs.byID[q.ID])
	}
	// 메모리에 남은 사본이 새 과제 대기열에 있어도 깨울 때 넣지 않는다
	s.sessions["R-02"] = reborn
	reborn.Pending = []PendingMsg{q}
	s.msgs.setStatus(q.ID, msgStAuto)
	sendTo(t, s, me, `{"to":"R-02","message":"새 과제에 깨움"}`)
	if strings.Contains(ft.String(), "지난 과제에 쌓인 글") || s.msgs.byID[q.ID].Status != msgStExpire {
		t.Fatalf("전달: 지난 과제 글을 넣음 %q %+v", ft.String(), s.msgs.byID[q.ID])
	}
}

// forgetOnPasteTerm: 붙여넣기를 받으면 보낸 세션을 완전 삭제한 것처럼 메시지를 만료시킨다(대기열에서 빼기는 다른 고루틴, purgeLoop처럼).
type forgetOnPasteTerm struct {
	*fakeTerm
	s      *Server
	ticket string
	bg     *sync.WaitGroup
}

func (d forgetOnPasteTerm) Write(p []byte) (int, error) {
	if string(p) != "\r" {
		if ids := d.s.msgs.forgetKeys(d.ticket, d.ticket, false, "", ""); len(ids) > 0 {
			d.bg.Add(1)
			go func() { defer d.bg.Done(); d.s.dropPendingIDs(ids) }()
		}
	}
	return d.fakeTerm.Write(p)
}

// 7667 ③: 붙여 넣은 뒤 Enter 전에 완전 삭제로 만료되면 Enter를 치지 않고, 만료가 전달됨으로 바뀌지 않으며, 대기열에서도 빠진다.
func TestForgetDuringPasteNoEnter(t *testing.T) {
	s, me, to, ft, _ := newMsgServer(t)
	_ = s.projects.SetAutoSend(DefaultID, false)
	sendTo(t, s, me, `{"to":"R-02","message":"지울 세션의 글"}`)
	sendTo(t, s, me, `{"to":"R-02","message":"아직 안 보낸 둘째 글"}`)
	m := to.Pending[0]
	var bg sync.WaitGroup
	to.term = forgetOnPasteTerm{ft, s, "R-01", &bg}
	w := httptest.NewRecorder()
	s.deliverPending(w, httptest.NewRequest("POST", "/", nil), to, m.ID, true)
	bg.Wait()
	if strings.Contains(ft.String(), "\r") || s.msgs.byID[m.ID].Status != msgStExpire || len(to.snapshot().Pending) != 0 { // 둘째 글도 만료되어 대기열에서 빠진다
		t.Fatalf("만료 뒤 Enter: %q %+v %+v", ft.String(), s.msgs.byID[m.ID], to.snapshot().Pending)
	}
	s.msgs.delivered(m.ID, true) // 늦게 온 전달 표시도 만료를 덮지 않는다
	if s.msgs.byID[m.ID].Status != msgStExpire {
		t.Fatalf("전달됨이 만료를 덮음: %+v", s.msgs.byID[m.ID])
	}
}

// 5차 감사 ⑤: 끝난 기록을 보관 기간으로 지운 뒤 대기열에 남은 낡은 사본은 끝난 것으로 보고 넣지 않는다. 사람 입력은 그대로.
func TestPurgedRecordPendingCopy(t *testing.T) {
	s, _, to, ft, _ := newMsgServer(t)
	old := time.Now().Add(-msgKeep - time.Hour)
	to.Pending = []PendingMsg{{ID: "old1", From: "R-01", Text: "지난달 글", At: old}, {ID: "h1", From: "사람", Text: "사람 입력", At: time.Now(), Human: true}}
	s.msgs.add(Msg{ID: "old1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", Text: "지난달 글", At: old, Status: msgStSent})
	s.msgs.mu.Lock()
	s.msgs.gcLocked(time.Now())
	s.msgs.mu.Unlock()
	if s.msgs.byID["old1"] != nil {
		t.Fatal("GC가 지우지 않음")
	}
	w := httptest.NewRecorder()
	s.deliverPending(w, httptest.NewRequest("POST", "/", nil), to, "old1", true)
	if w.Code == 200 || strings.Contains(ft.String(), "지난달 글") {
		t.Fatalf("지운 기록의 사본을 넣음: %d %q", w.Code, ft.String())
	}
	if p := to.snapshot().Pending; len(p) != 1 || p[0].ID != "h1" {
		t.Fatalf("대기열: %+v", p)
	}
}

// 7667 ⑥: 맡은 세션 번호가 다시 쓰였으면 지난 과제가 보낸 글과 견주어 결과를 줄이지 않는다.
func TestDedupIgnoresReusedSender(t *testing.T) {
	s, _, _, _, _ := newMsgServer(t)
	child := &Session{ID: "C-01", Agent: "claude", Project: DefaultID, CreatedAt: time.Now()}
	body := strings.Repeat("같은 결과 문장 ", 20)
	now := time.Now()
	s.msgs.add(Msg{ID: "d1", Project: DefaultID, From: "C-01", To: "R-02", FromSession: "C-01", FromOrigin: "지난 과제", ToSession: "R-02", Text: body, At: now, Status: msgStSent, DeliveredAt: &now})
	if got := s.dedupResult(child, "R-02", "C-01", body); got != body {
		t.Fatalf("다른 과제의 글과 견줘 줄임: %q", got)
	}
	s.msgs.update("d1", func(m *Msg) { m.FromOrigin = originKey(child) })
	if got := s.dedupResult(child, "R-02", "C-01", body); got == body {
		t.Fatal("같은 과제인데 줄이지 않음")
	}
}

// 5차 감사 ⑥·7667 ④: 결과가 많이 쌓여도 lite 목록은 대기 본문을 미리보기로 잘라 32MiB를 넘지 않는다. 사람 입력은 자르지 않는다.
func TestLitePendingPreview(t *testing.T) {
	x := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle"}
	long := strings.Repeat("가", resultMax+1024)
	for i := 0; i < 700; i++ {
		x.Pending = append(x.Pending, PendingMsg{ID: fmt.Sprintf("r%03d", i), From: "C-01", Head: "[C-01 결과]", Text: long, At: time.Now()})
	}
	human := strings.Repeat("나", 300)
	x.Pending = append(x.Pending, PendingMsg{ID: "h", From: "사람", Text: human, At: time.Now(), Human: true})
	b, err := encodeSessions([]Session{x.snapshot()}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) >= 32<<20 || len(b) > 2<<20 {
		t.Fatalf("lite 목록 크기 %d바이트", len(b))
	}
	var out []struct {
		Pending []PendingMsg `json:"pending"`
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out[0].Pending) != 701 {
		t.Fatalf("모양: %v", err)
	}
	if p := out[0].Pending[0]; !p.TextCut || len([]rune(p.Text)) != litePendingCut+1 {
		t.Fatalf("미리보기: %d %v", len([]rune(p.Text)), p.TextCut)
	}
	if p := out[0].Pending[700]; p.TextCut || p.Text != human {
		t.Fatal("사람 입력을 자름")
	}
}

// 6차 감사 ①: 승격 전에 새 세션이 받은 메시지(자신의 생성 시각 값을 적음)는 승격 뒤에도 같은 과제의 글로 보고 넣는다.
func TestPrePromotionMessageSurvives(t *testing.T) {
	s, _, old, _, _ := newMsgServer(t)
	old.CreatedAt = time.Now().Add(-time.Hour)
	nft := &fakeTerm{}
	next := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R2"}`), State: "idle", GateState: "ok", CreatedAt: time.Now(), term: nft}
	s.sessions[next.ID] = next
	own := originKey(next) // 승격 전: 자신의 생성 시각
	next.Pending = []PendingMsg{{ID: "early", From: "R-01", Text: "승격 전에 온 글", At: time.Now(), ToOrigin: own}}
	s.msgs.add(Msg{ID: "early", Project: DefaultID, From: "R-01", To: "R-02-R2", ToSession: next.ID, ToOrigin: own, Text: "승격 전에 온 글", At: time.Now()})
	s.generationMu.Lock()
	s.promoteGeneration(old, next)
	s.generationMu.Unlock()
	if originKey(next) == own {
		t.Fatal("원본을 이어받지 않음(시험 준비)")
	}
	if m := s.msgs.byID["early"]; m.ToOrigin != originKey(next) || next.snapshot().Pending[0].ToOrigin != originKey(next) { // 승격 때 메시지함·대기열 둘 다 이어받은 원본으로(7차 ①)
		t.Fatalf("승격 때 원본을 맞추지 않음: %+v", m)
	}
	lw := httptest.NewRecorder()
	s.listMessages(lw, httptest.NewRequest("GET", "/api/messages?session=R-02-R2", nil))
	if !strings.Contains(lw.Body.String(), `"id":"early"`) {
		t.Fatalf("메시지함에서 사라짐: %s", lw.Body.String())
	}
	w := httptest.NewRecorder()
	s.deliverPending(w, httptest.NewRequest("POST", "/", nil), next, "early", true)
	if !strings.Contains(nft.String(), "승격 전에 온 글") || s.msgs.byID["early"].Status != msgStSent {
		t.Fatalf("승격 뒤 넣지 않음: %d %q %+v", w.Code, nft.String(), s.msgs.byID["early"])
	}
}

// 6차 감사 ②: 승격하면 메시지 주소를 옮기기 전에 세션 목록(이어받은 원본·부모 연결)을 바로 파일에 쓴다.
func TestPromoteSavesBeforeMove(t *testing.T) {
	s, _, old, _, _ := newMsgServer(t)
	s.state = t.TempDir()
	old.CreatedAt = time.Now().Add(-time.Hour)
	child := &Session{ID: "C-01", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"C-01"}`), ReplyTo: old.ID, Depth: 1,
		requestLife: requestLife{Request: true, ParentAt: old.CreatedAt}}
	next := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R2"}`), State: "idle", CreatedAt: time.Now(), term: &fakeTerm{}}
	s.sessions[child.ID], s.sessions[next.ID] = child, next
	old.Pending = []PendingMsg{{ID: "res1", From: "C-01", Head: "[C-01 결과]", Text: "결과", At: time.Now()}}
	s.msgs.add(Msg{ID: "res1", Project: DefaultID, From: "C-01", To: "R-02", ToSession: old.ID, Text: "결과", At: time.Now(), Via: "result"})
	origin := originKey(old)
	var seen []byte
	promoteMovedHook = func() { seen, _ = os.ReadFile(s.storePath()) } // 메시지를 옮긴 바로 그때 파일
	t.Cleanup(func() { promoteMovedHook = nil })
	s.generationMu.Lock()
	s.promoteGeneration(old, next)
	s.generationMu.Unlock()
	var recs []sessRec
	if err := json.Unmarshal(seen, &recs); err != nil {
		t.Fatalf("옮길 때 세션 목록 파일이 없음: %v", err)
	}
	ok := 0
	for _, r := range recs {
		if r.ID == next.ID && r.TaskLife.Origin == origin {
			ok++
		}
		if r.ID == child.ID && r.ReplyTo == next.ID {
			ok++
		}
	}
	if ok != 2 {
		t.Fatalf("파일에 승격 상태가 없음: %s", seen)
	}
}

// 6차 감사 ③: 실행 ID를 다시 쓴 새 과제는 지난 과제의 받지 못한 결과로 막히지 않는다.
func TestBacklogIgnoresReusedID(t *testing.T) {
	s, me, _, _, _ := newMsgServer(t)
	me.CreatedAt = time.Now()
	for i := 0; i < resultBacklogMax; i++ {
		s.msgs.add(Msg{ID: fmt.Sprintf("r%d", i), Project: DefaultID, From: "C-01", To: "R-01", ToSession: me.ID, ToOrigin: "지난 과제", Text: "결과", At: time.Now(), Via: "result"})
	}
	if out, bad := s.mcpCall(me, "railpunch_request", json.RawMessage(`{"task":"새 일"}`)); bad && strings.Contains(out, "받지 못한 결과가 많습니다") {
		t.Fatalf("지난 과제 결과로 막음: %s", out)
	}
	o, own := originKeys(me)
	for i := 0; i < resultBacklogMax; i++ {
		s.msgs.add(Msg{ID: fmt.Sprintf("n%d", i), Project: DefaultID, From: "C-01", To: "R-01", ToSession: me.ID, ToOrigin: o, Text: "결과", At: time.Now(), Via: "result"})
	}
	if n := s.msgs.undeliveredResults(me.ID, o, own); n != resultBacklogMax {
		t.Fatalf("지금 과제 결과 수: %d", n)
	}
}

// purgeOnPasteTerm: 붙여넣기를 받으면 그 메시지의 끝난 기록을 GC로 지운 것처럼 만든다(대기열 사본은 그대로).
type purgeOnPasteTerm struct {
	*fakeTerm
	st *msgStore
	id string
}

func (d purgeOnPasteTerm) Write(p []byte) (int, error) {
	if string(p) != "\r" {
		d.st.mu.Lock()
		delete(d.st.byID, d.id)
		d.st.purged = map[string]time.Time{d.id: time.Now()}
		d.st.mu.Unlock()
	}
	return d.fakeTerm.Write(p)
}

// 6차 감사 ④: 쌓인 메시지 한 건만 넣을 때도 Enter 직전에 대기열·메시지함(GC로 지운 것 포함)을 다시 본다.
func TestQuietSingleFlushChecksBeforeEnter(t *testing.T) {
	for _, tc := range []string{"drop", "purge"} {
		s, me, to, ft, _ := newMsgServer(t)
		sendTo(t, s, me, `{"to":"R-02","message":"한 건","no_wake":true}`)
		id := to.Pending[0].ID
		if tc == "drop" {
			to.term = dropOnPasteTerm{ft, to, id}
		} else {
			to.term = purgeOnPasteTerm{ft, s.msgs, id}
		}
		setState(to, "working")
		s.flushPending(time.Now())
		if !strings.Contains(ft.String(), "한 건") || strings.Contains(ft.String(), "\r") {
			t.Fatalf("%s: Enter를 침 %q", tc, ft.String())
		}
	}
}

// 6차 감사 ⑤: GC로 지운 id 기억은 상한을 넘으면 오래된 것부터 잊는다.
func TestPurgedBounded(t *testing.T) {
	st := &msgStore{purged: map[string]time.Time{}}
	base := time.Now()
	for i := 0; i < purgedMax+10; i++ {
		st.purged[fmt.Sprintf("p%05d", i)] = base.Add(time.Duration(i) * time.Second)
	}
	st.trimPurgedLocked()
	if _, old := st.purged["p00000"]; len(st.purged) != purgedMax || old {
		t.Fatalf("상한: %d, 가장 오래된 것 남음 %v", len(st.purged), old)
	}
}

// promote: 시험용 승격(generationMu 안).
func promote(s *Server, old, next *Session) {
	s.generationMu.Lock()
	s.promoteGeneration(old, next)
	s.generationMu.Unlock()
}

// 7차 감사 ①: 두 번째 승격(A→B→C)에서도 B가 승격 전에 받은 메시지는 같은 과제의 글로 넣는다.
func TestSecondPromotionKeepsEarlyMessage(t *testing.T) {
	s, _, a, _, _ := newMsgServer(t)
	a.CreatedAt = time.Now().Add(-2 * time.Hour)
	b := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R2"}`), State: "idle", GateState: "ok", CreatedAt: time.Now().Add(-time.Hour), term: &fakeTerm{}}
	cft := &fakeTerm{}
	c := &Session{ID: "R-02-R3", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R3"}`), State: "idle", GateState: "ok", CreatedAt: time.Now(), term: cft}
	s.sessions[b.ID], s.sessions[c.ID] = b, c
	ownB := originKey(b)
	b.Pending = []PendingMsg{{ID: "early", From: "R-01", Text: "B가 승격 전에 받은 글", At: time.Now(), ToOrigin: ownB}}
	s.msgs.add(Msg{ID: "early", Project: DefaultID, From: "R-01", To: "R-02-R2", ToSession: b.ID, ToOrigin: ownB, Text: "B가 승격 전에 받은 글", At: time.Now()})
	promote(s, a, b)
	promote(s, b, c)
	if m := s.msgs.byID["early"]; m.ToOrigin != originKey(c) || m.ToSession != c.ID {
		t.Fatalf("원본을 맞추지 않음: %+v", m)
	}
	w := httptest.NewRecorder()
	s.deliverPending(w, httptest.NewRequest("POST", "/", nil), c, "early", true)
	if !strings.Contains(cft.String(), "B가 승격 전에 받은 글") {
		t.Fatalf("두 번째 승격 뒤 넣지 않음: %d %q %+v", w.Code, cft.String(), s.msgs.byID["early"])
	}
}

// 7차 감사 ②: 세션 목록은 승격된 채 저장됐는데 메시지 주소를 다 옮기기 전에 꺼졌으면, 다시 켤 때 남은 것을 후계로 옮긴다(몇 번 해도 같음).
// 앞 세대 번호를 다른 과제가 다시 쓰고 있으면 그 과제의 메시지는 옮기지 않는다.
func TestRestartFinishesMove(t *testing.T) {
	s, _, _, _, dir := newMsgServer(t)
	origin := "2026-12-17T00:00:00Z"
	next := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R2"}`), State: "idle", GateState: "ok", CreatedAt: time.Now(),
		TaskLife: TaskLifeView{Ticket: "R-02", Origin: origin, History: []string{"R-02"}}}
	reused := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02"}`), State: "idle", GateState: "ok", CreatedAt: time.Now()} // 같은 번호를 다시 쓴 새 과제
	now := time.Now()
	s.msgs.add(Msg{ID: "left", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", ToOrigin: origin, Text: "옮기다 남은 글", At: now})
	s.msgs.add(Msg{ID: "res", Project: DefaultID, From: "C-01", To: "R-02", ToSession: "R-02", ToOrigin: origin, Text: "결과", At: now, Via: "result", Status: msgStSent, DeliveredAt: &now})
	s.msgs.add(Msg{ID: "theirs", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", ToOrigin: originKey(reused), Text: "새 과제의 글", At: now})
	for i := 0; i < 2; i++ {
		n2 := &Session{ID: next.ID, Agent: "claude", Project: DefaultID, Meta: next.Meta, State: "idle", GateState: "ok", CreatedAt: next.CreatedAt, TaskLife: next.TaskLife}
		r2 := &Session{ID: "R-02", Agent: "claude", Project: DefaultID, Meta: reused.Meta, State: "idle", GateState: "ok", CreatedAt: reused.CreatedAt}
		s2 := &Server{sessions: map[string]*Session{n2.ID: n2, r2.ID: r2}, projects: s.projects, pii: &PII{}, msgs: loadMsgStore(dir)}
		s2.restorePending()
		if m := s2.msgs.byID["left"]; m.ToSession != n2.ID || len(n2.Pending) != 1 || n2.Pending[0].ID != "left" {
			t.Fatalf("%d번째: 남은 글을 옮기지 않음 %+v %+v", i, m, n2.Pending)
		}
		if m := s2.msgs.byID["res"]; m.ToSession != n2.ID {
			t.Fatalf("%d번째: 결과 주소 %+v", i, m)
		}
		if m := s2.msgs.byID["theirs"]; m.ToSession != "R-02" || len(r2.Pending) != 1 {
			t.Fatalf("%d번째: 새 과제의 글을 옮김 %+v %+v", i, m, r2.Pending)
		}
	}
}

// 7차 감사 ③: 검토 세션의 결과는 부모 번호가 다시 쓰인 새 과제에 들어가지 않는다. 같은 과제(세대를 넘긴 부모 포함)면 들어간다.
func TestReviewResultChecksParentOrigin(t *testing.T) {
	s, _, parent, _, _ := newMsgServer(t)
	parent.CreatedAt = time.Now()
	child := &Session{ID: "C-01", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"C-01"}`), requestLife: requestLife{ParentOrigin: "지난 과제"}}
	s.sessions[child.ID] = child
	if s.deliverResult(child, parent.ID, "[C-01 결과]", "검토 판정") || len(parent.Pending) != 0 {
		t.Fatalf("다른 과제에 넣음: %+v", parent.Pending)
	}
	child.requestLife.ParentOrigin = originKey(parent)
	if !s.deliverResult(child, parent.ID, "[C-01 결과]", "검토 판정") {
		t.Fatal("같은 과제인데 넣지 않음")
	}
}

// 7차 감사 ④: 승격 즉시 저장이 실패하면 메시지 주소를 옮기지 않고, 저장이 성공한 뒤 옮긴다.
func TestPromoteSaveFailDefersMove(t *testing.T) {
	s, _, old, _, _ := newMsgServer(t)
	s.state = filepath.Join(t.TempDir(), "없는 폴더", "아래")
	old.CreatedAt = time.Now().Add(-time.Hour)
	next := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R2"}`), State: "idle", CreatedAt: time.Now(), term: &fakeTerm{}}
	s.sessions[next.ID] = next
	old.Pending = []PendingMsg{{ID: "m1", From: "R-01", Text: "대기", At: time.Now()}}
	s.msgs.add(Msg{ID: "m1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: old.ID, Text: "대기", At: time.Now()})
	promote(s, old, next)
	if len(old.Pending) != 1 || s.msgs.byID["m1"].ToSession != old.ID || len(s.deferredMoves) != 1 {
		t.Fatalf("저장 실패인데 옮김: %+v %+v", old.Pending, s.msgs.byID["m1"])
	}
	s.state = t.TempDir()
	s.runDeferredMoves()
	if len(next.Pending) != 1 || s.msgs.byID["m1"].ToSession != next.ID || len(s.deferredMoves) != 0 {
		t.Fatalf("미룬 이동을 하지 않음: %+v %+v", next.Pending, s.msgs.byID["m1"])
	}
}

// 7차 감사 ⑤: 휴지통 정리 중 같은 번호가 다시 쓰였어도, 지우는 과제의 원본이 아닌 새 과제의 메시지는 지우지 않는다.
func TestForgetSkipsReissuedSession(t *testing.T) {
	s, _, reissued, _, _ := newMsgServer(t)
	reissued.CreatedAt = time.Now()
	oldAt := time.Now().Add(-48 * time.Hour)
	s.msgs.add(Msg{ID: "new", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", ToOrigin: originKey(reissued), Text: "새 과제의 글", At: time.Now()})
	s.msgs.add(Msg{ID: "old", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", ToOrigin: oldAt.UTC().Format(time.RFC3339Nano), Text: "지운 과제의 글", At: oldAt, Status: msgStSent})
	s.forgetMessages(ShelfItem{ID: "R-02", Ticket: "R-02", CreatedAt: oldAt, Origin: oldAt.UTC().Format(time.RFC3339Nano)})
	if m := s.msgs.byID["new"]; m.Text == "" || m.Status != msgStPend {
		t.Fatalf("새 과제의 글을 지움: %+v", m)
	}
	if m := s.msgs.byID["old"]; m.Text != "" {
		t.Fatalf("지운 과제의 글이 남음: %+v", m)
	}
}

// 7차 감사 ⑥: 번호를 다시 쓴 보낸 세션에는 지난 과제가 보낸 글의 전달 기록(Links)을 붙이지 않는다.
func TestLinksSkipReusedSender(t *testing.T) {
	s, me, to, _, _ := newMsgServer(t)
	me.CreatedAt = time.Now()
	_ = s.projects.SetAutoSend(DefaultID, false)
	to.Pending = []PendingMsg{{ID: "x1", From: "R-01", FromSession: "R-01", FromOrigin: "지난 과제", Text: "지난 과제의 글", At: time.Now()}}
	s.msgs.add(Msg{ID: "x1", Project: DefaultID, From: "R-01", To: "R-02", ToSession: "R-02", FromOrigin: "지난 과제", Text: "지난 과제의 글", At: time.Now()})
	s.deliverPending(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), to, "x1", true)
	if l := me.snapshot().Links; len(l) != 0 {
		t.Fatalf("지난 과제 글의 기록이 붙음: %+v", l)
	}
	sendTo(t, s, me, `{"to":"R-02","message":"지금 과제의 글"}`)
	s.deliverPending(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), to, to.Pending[0].ID, true)
	if l := me.snapshot().Links; len(l) != 1 {
		t.Fatalf("지금 과제 글의 기록이 없음: %+v", l)
	}
}

// 7차 감사 ①(옮기는 쪽): 이미 승격된 세션에 자신의 생성 시각 값으로 남은 글(재시작·미룬 이동 등)도 다음 승격 때 이어받은 원본으로 맞춘다.
func TestMoveNormalizesOldOwnOrigin(t *testing.T) {
	s, _, _, _, _ := newMsgServer(t)
	b := &Session{ID: "R-02-R2", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R2"}`), State: "idle", GateState: "ok", CreatedAt: time.Now().Add(-time.Hour), TaskLife: TaskLifeView{Ticket: "R-02", Origin: "처음 과제"}}
	cft := &fakeTerm{}
	c := &Session{ID: "R-02-R3", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-02-R3"}`), State: "idle", GateState: "ok", CreatedAt: time.Now(), term: cft}
	s.sessions[b.ID], s.sessions[c.ID] = b, c
	ownB := b.CreatedAt.UTC().Format(time.RFC3339Nano)
	b.Pending = []PendingMsg{{ID: "e", From: "R-01", Text: "남은 글", At: time.Now(), ToOrigin: ownB}}
	s.msgs.add(Msg{ID: "e", Project: DefaultID, From: "R-01", To: "R-02", ToSession: b.ID, ToOrigin: ownB, Text: "남은 글", At: time.Now()})
	promote(s, b, c)
	s.deliverPending(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), c, "e", true)
	if !strings.Contains(cft.String(), "남은 글") || s.msgs.byID["e"].ToOrigin != "처음 과제" {
		t.Fatalf("옮긴 글의 원본을 맞추지 않음: %q %+v", cft.String(), s.msgs.byID["e"])
	}
}

// 병합 감사 검토 ①: 깨우지 않음 메시지만 쌓인 쉬는 세션도 디스패처 재사용 후보다. 보통 대기가 있으면 아니다.
func TestReuseIgnoresQuietOnly(t *testing.T) {
	x := &Session{ID: "R-05", State: "idle", GateState: "ok", Meta: json.RawMessage(`{"request":"일"}`)}
	if _, ok := reuseState(x, nil, true); !ok {
		t.Fatal("빈 세션이 재사용 후보가 아님")
	}
	x.Pending = []PendingMsg{{ID: "q1", Quiet: true}}
	if _, ok := reuseState(x, nil, true); !ok {
		t.Fatal("깨우지 않음만 쌓인 세션이 재사용 후보에서 빠짐")
	}
	x.Pending = append(x.Pending, PendingMsg{ID: "n1"})
	if _, ok := reuseState(x, nil, true); ok {
		t.Fatal("보통 대기가 있는 세션을 재사용함")
	}
}
