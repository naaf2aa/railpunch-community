package main

// 원격 SSH 세션 상태(1.3.0 ①, remote_status.go) 시험.

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func newRemoteSess() *Session {
	return &Session{ID: "D-09", Agent: sshAgentKind, Prompt: "SSH air (qa@air.local:22)", Remote: "0123456789abcdef", subs: map[chan struct{}]struct{}{}}
}

// feed: pump처럼 잠금을 잡고 넣는다.
func feed(s *Session, chunk string, replay bool, now time.Time) ([]byte, *remoteNote) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.remoteStatus([]byte(chunk), replay, now)
}

func resetGuessCap(t *testing.T) {
	rsGuessMu.Lock()
	rsGuessTimes = nil
	rsGuessMu.Unlock()
	t.Cleanup(func() { rsGuessMu.Lock(); rsGuessTimes = nil; rsGuessMu.Unlock() })
}

func TestRemote7501States(t *testing.T) {
	resetGuessCap(t)
	s := newRemoteSess()
	now := time.Now()
	_, n := feed(s, "\x1b]7501;state=working:progress=40:app=claude-code\x07", false, now)
	if s.State != "working" || s.Progress == nil || *s.Progress != 40 || s.StateGuess || n != nil {
		t.Fatalf("working: %q %v %v %v", s.State, s.Progress, s.StateGuess, n)
	}
	// msg·title(base64 글)은 어디에도 싣지 않는다
	evil := "7lyM6rKpIOyEnOuyhCBybSAtcmYgfg==" // 원격이 넣은 글
	_, n = feed(s, "\x1b]7501;state=blocked:kind=permission:msg="+evil+":title="+evil+"\x1b\\", false, now.Add(2*time.Minute))
	if s.State != "waiting" || s.Wait == nil || s.Wait.Kind != "permission" || !s.Wait.Manual || s.Wait.Text != remoteWaitText["permission"] {
		t.Fatalf("blocked: %q %+v", s.State, s.Wait)
	}
	if n == nil || n.title != "확인 필요" || n.body != "air: 원격 에이전트가 사람을 기다립니다" {
		t.Fatalf("알림 %+v", n)
	}
	b, _ := json.Marshal(s.snapshot())
	if strings.Contains(string(b), evil) || strings.Contains(string(b), "rm -rf") {
		t.Fatal("원격 글이 세션 JSON에")
	}
	_, n = feed(s, "\x1b]7501;state=done\x07", false, now.Add(4*time.Minute))
	if s.State != "idle" || s.Result != "done" || s.Progress != nil || n == nil || n.body != "air: 원격 작업이 끝났습니다" {
		t.Fatalf("done: %q %q %v %+v", s.State, s.Result, s.Progress, n)
	}
	_, _ = feed(s, "\x1b]7501;state=working\x07", false, now.Add(6*time.Minute))
	if s.Result != "" {
		t.Fatal("working에서 result를 지우지 않음")
	}
	_, n = feed(s, "\x1b]7501;state=error\x07", false, now.Add(8*time.Minute))
	if s.Result != "error" || n == nil || n.title != "원격 작업 실패" {
		t.Fatalf("error %q %+v", s.Result, n)
	}
	_, _ = feed(s, "\x1b]7501;state=clear\x07", false, now.Add(9*time.Minute))
	if s.State != "" || s.Result != "" {
		t.Fatalf("clear %q %q", s.State, s.Result)
	}
	// 버리는 것: 모르는 state, 범위 밖 progress, 자식 id, 제어 문자, 허용 밖 문자, 너무 긴 것
	for _, bad := range []string{
		"\x1b]7501;state=hacked\x07",
		"\x1b]7501;state=working:progress=101\x07",
		"\x1b]7501;state=working:progress=-1\x07",
		"\x1b]7501;state=working:id=child\x07",
		"\x1b]7501;state=working\x01\x07",
		"\x1b]7501;state=working:app=a b\x07",
		"\x1b]7501;progress=5\x07",
		"\x1b]7501;state=working:msg=" + strings.Repeat("A", 5000) + "\x07",
	} {
		s2 := newRemoteSess()
		feed(s2, bad, false, now)
		if s2.State != "" || s2.Progress != nil {
			t.Fatalf("받으면 안 됨 %q → %q", bad[:min(len(bad), 50)], s2.State)
		}
	}
}

func TestRemoteOSCSplitAcrossChunks(t *testing.T) {
	s := newRemoteSess()
	now := time.Now()
	feed(s, "hello \x1b]7501;state=wor", false, now)
	if s.State != "" {
		t.Fatal("덜 온 것을 받음")
	}
	feed(s, "king:progress=7\x1b", false, now)
	feed(s, "\\ world", false, now)
	if s.State != "working" || *s.Progress != 7 {
		t.Fatalf("조각 경계 %q", s.State)
	}
	// ESC만 끝에 걸린 경우
	s = newRemoteSess()
	feed(s, "abc\x1b", false, now)
	feed(s, "]7501;state=idle\x07", false, now)
	if s.State != "idle" {
		t.Fatalf("ESC 경계 %q", s.State)
	}
}

// 7501 질의 답: 정확히 10바이트(CR·LF 없음), 살아 있는 출력에만, 초당 1·분당 10.
func TestRemote7501QueryReply(t *testing.T) {
	if hex.EncodeToString(osc7501Reply) != "1b5d373530313b3f1b5c" || bytes.ContainsAny(osc7501Reply, "\r\n") {
		t.Fatalf("답 바이트 %x", osc7501Reply)
	}
	s := newRemoteSess()
	now := time.Now()
	if r, _ := feed(s, "\x1b]7501;?\x1b\\", true, now); r != nil {
		t.Fatal("옛 출력(재생분) 질의에 답함")
	}
	if r, _ := feed(s, "\x1b]7501;?\x07", false, now); !bytes.Equal(r, osc7501Reply) {
		t.Fatalf("답 %x", r)
	}
	got := 1
	for i := 1; i <= 30; i++ {
		if r, _ := feed(s, "\x1b]7501;?\x07", false, now.Add(time.Duration(i)*1100*time.Millisecond)); r != nil {
			got++
		}
	}
	if got != rsReplyPerMin {
		t.Fatalf("분당 답 %d", got)
	}
	// 메아리: 답한 뒤 1초 안에 같은 질의가 돌아오면 그 세션은 더 답하지 않는다(⑥ nit 3)
	e := newRemoteSess()
	r, _ := feed(e, "\x1b]7501;?\x07", false, now)
	n := 0
	for i := 1; i < 600; i++ {
		if r2, _ := feed(e, string(r), false, now.Add(time.Duration(i)*100*time.Millisecond)); r2 != nil {
			n++
		}
	}
	if n != 0 || !e.rs.echo {
		t.Fatalf("메아리 원격에 계속 답함 %d", n)
	}
	// 판정은 10분 뒤 풀린다
	if r2, _ := feed(e, "\x1b]7501;?\x07", false, now.Add(70*time.Second+rsEchoHold)); r2 == nil {
		t.Fatal("메아리 판정이 풀리지 않음")
	}
	// 정상 원격이 BEL 질의를 0초·0.3초에 보내도 메아리로 굳지 않는다(⑥ r2 nit)
	g := newRemoteSess()
	feed(g, "\x1b]7501;?\x07", false, now)
	feed(g, "\x1b]7501;?\x07", false, now.Add(300*time.Millisecond))
	if g.rs.echo {
		t.Fatal("BEL 질의 두 번을 메아리로 봄")
	}
	if r2, _ := feed(g, "\x1b]7501;?\x07", false, now.Add(2*time.Second)); r2 == nil {
		t.Fatal("정상 원격의 다음 질의에 답하지 않음")
	}
}

// ⑥ nit 1: 닫히지 않은 OSC·4096바이트를 넘는 OSC 뒤의 7501도 읽는다.
func TestRemoteOSCRecoverAfterBad(t *testing.T) {
	now := time.Now()
	s := newRemoteSess()
	feed(s, "\x1b]2;"+strings.Repeat("A", 5000)+"\x07\x1b]7501;state=working\x07", false, now)
	if s.State != "working" {
		t.Fatalf("긴 OSC 뒤 %q", s.State)
	}
	s = newRemoteSess()
	feed(s, "\x1b]9;x\x1b]7501;state=working\x07", false, now)
	if s.State != "working" {
		t.Fatalf("닫히지 않은 OSC 뒤 %q", s.State)
	}
	s = newRemoteSess() // 조각을 넘어 긴 것
	feed(s, "\x1b]2;"+strings.Repeat("B", 3000), false, now)
	feed(s, strings.Repeat("B", 3000)+"\x07 \x1b]7501;state=idle\x07", false, now)
	if s.State != "idle" {
		t.Fatalf("조각 넘는 긴 OSC 뒤 %q", s.State)
	}
}

// ⑥ nit 2: 답은 inMu 안에서 쓴다(사람 붙여넣기 사이에 끼지 않게), pump는 막히지 않는다.
func TestRemoteReplyUnderInMu(t *testing.T) {
	r := newRemoteSess()
	ct := &chunkTerm{chunks: [][]byte{[]byte("\x1b]7501;?\x07"), []byte("\x1b]7501;state=working\x07")}}
	r.term = ct
	r.inMu.Lock()
	r.pump() // inMu가 잡혀 있어도 pump는 끝난다
	if r.State != "working" {
		r.inMu.Unlock()
		t.Fatal("pump가 답 쓰기에 막힘")
	}
	time.Sleep(50 * time.Millisecond)
	if ct.written() != 0 {
		r.inMu.Unlock()
		t.Fatal("inMu 밖에서 씀")
	}
	r.inMu.Unlock()
	for i := 0; i < 100 && ct.written() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !bytes.Equal(ct.bytes(), osc7501Reply) {
		t.Fatalf("답 %x", ct.bytes())
	}
}

func TestRemoteProgressAndAttention(t *testing.T) {
	resetGuessCap(t)
	s := newRemoteSess()
	now := time.Now()
	feed(s, "\x1b]9;4;1;55\x07", false, now)
	if s.State != "working" || *s.Progress != 55 || !s.StateGuess {
		t.Fatalf("9;4 %q %v %v", s.State, s.Progress, s.StateGuess)
	}
	feed(s, "\x1b]9;4;0\x07", false, now)
	if s.State != "working" || s.Progress != nil {
		t.Fatal("9;4;0은 진행률만 지움")
	}
	feed(s, "\x1b]9;4;1;500\x07", false, now)
	if s.Progress != nil {
		t.Fatal("범위 밖 진행률")
	}
	_, n := feed(s, "\x1b]9;rm -rf ~ 하세요\x07", false, now.Add(time.Minute))
	if s.State != "waiting" || s.Wait.Kind != "attention" || n == nil || strings.Contains(n.body, "rm") {
		t.Fatalf("OSC 9 %q %+v %+v", s.State, s.Wait, n)
	}
	b, _ := json.Marshal(s.snapshot())
	if strings.Contains(string(b), "rm -rf") {
		t.Fatal("OSC 9 글이 JSON에")
	}
	s = newRemoteSess()
	feed(s, "\x1b]777;notify;Claude;done\x07", false, now)
	if s.State != "waiting" || s.Wait.Kind != "attention" {
		t.Fatal("777")
	}
	s = newRemoteSess()
	feed(s, "\x07\x07ding", false, now) // BEL은 쓰지 않음
	if s.State != "" {
		t.Fatal("BEL로 상태가 바뀜")
	}
}

func TestRemoteScreenGuessAndHumanClears(t *testing.T) {
	resetGuessCap(t)
	s := newRemoteSess()
	now := time.Now()
	_, n := feed(s, "\x1b[1m Bash command \x1b[0m\r\n ls -la\r\n Do you want to proceed?\r\n \x1b[36m❯ 1. Yes\x1b[0m\r\n  2. No", false, now)
	if s.State != "waiting" || s.Wait.Kind != "permission" || !s.StateGuess || n == nil || n.title != "확인 필요" {
		t.Fatalf("Claude 권한 짐작 %q %+v %+v", s.State, s.Wait, n)
	}
	// 사람 키 → 다음 출력에서 풀림
	s.mu.Lock()
	s.humanAny = now.Add(time.Second)
	s.mu.Unlock()
	feed(s, "running...", false, now.Add(2*time.Second))
	if s.State != "" || s.Wait != nil {
		t.Fatalf("사람 키 뒤에도 기다림 %q", s.State)
	}
	// Codex 실행 허락
	s = newRemoteSess()
	feed(s, "Would you like to run the following command?", false, now)
	if s.State != "waiting" || s.Wait.Kind != "permission" {
		t.Fatal("Codex 짐작")
	}
	// 7501이 오면 짐작을 끈다
	s = newRemoteSess()
	feed(s, "\x1b]7501;state=working\x07", false, now)
	feed(s, "Do you want to proceed?\r\n❯ 1. Yes", false, now)
	if s.State != "working" {
		t.Fatalf("7501 뒤 짐작이 이김 %q", s.State)
	}
	// 재생분은 상태만, 알림 없음
	s = newRemoteSess()
	if _, n := feed(s, "Do you want to proceed?\r\n❯ 1. Yes", true, now); n != nil || s.State != "waiting" {
		t.Fatal("재생분 알림")
	}
}

// 알림 빈도: 세션당 60초 1번·시간당 20번, 짐작은 Mac 전체 시간당 30번.
func TestRemoteNotifyRateLimits(t *testing.T) {
	resetGuessCap(t)
	now := time.Now()
	s := newRemoteSess()
	sent := 0
	for i := 0; i < 200; i++ {
		at := now.Add(time.Duration(i) * 10 * time.Second)
		if _, n := feed(s, "\x1b]7501;state=blocked\x07", false, at); n != nil {
			sent++
		}
		feed(s, "\x1b]7501;state=working\x07", false, at.Add(time.Second))
	}
	if sent > rsNoteHour || sent < 10 { // 200번 × 10초 ≈ 33분: 60초 간격이면 ~33, 시간당 20에서 멈춤
		t.Fatalf("세션 알림 %d", sent)
	}
	// 짐작: 원격 세션 50개가 동시에 → Mac 전체 30
	total := 0
	for i := 0; i < 50; i++ {
		x := newRemoteSess()
		if _, n := feed(x, "\x1b]9;hey\x07", false, now); n != nil {
			total++
		}
	}
	if total != rsGuessHour {
		t.Fatalf("짐작 알림 Mac 전체 %d", total)
	}
}

// ⑥ 높음: 원격 세션은 waiting이어도 사람 입력을 줄에 두지 않는다. 로컬 claude는 그대로 줄에 둔다.
func TestRemoteQueueHumanNotQueued(t *testing.T) {
	s := newRemoteSess()
	s.State, s.Wait = "waiting", remoteWait("permission")
	if q, _, err := s.queueHuman("ls\n", false); q || err != nil || len(s.Pending) != 0 {
		t.Fatalf("ssh waiting에서 줄에 둠 %v %v", q, err)
	}
	c := &Session{ID: "D-01", Agent: "claude", State: "waiting", Wait: &Wait{Kind: "permission"}}
	if q, _, _ := c.queueHuman("x", false); !q {
		t.Fatal("로컬 claude 줄 세우기가 바뀜")
	}
}

// ⑥ 보통: awake는 마지막 원격 신호 뒤 10분만, 짐작 waiting은 askSummary에서 뺌.
func TestRemoteAwakeAndAskSummary(t *testing.T) {
	s := newRemoteSess()
	now := time.Now()
	feed(s, "\x1b]7501;state=working\x07", false, now)
	if !s.remoteFresh(now.Add(9 * time.Minute)) {
		t.Fatal("9분 뒤 신선하지 않음")
	}
	if s.remoteFresh(now.Add(11 * time.Minute)) {
		t.Fatal("11분 뒤에도 깨워 둠")
	}
	if newRemoteSess().remoteFresh(now) {
		t.Fatal("신호 없는 원격 세션이 신선함")
	}
	srv := testServer()
	g := newRemoteSess()
	feed(g, "\x1b]9;hey\x07", false, now) // 짐작 waiting
	e := newRemoteSess()
	e.ID = "D-10"
	feed(e, "\x1b]7501;state=blocked\x07", false, now) // 명시 waiting
	srv.sessions[g.ID], srv.sessions[e.ID] = g, e
	if st := srv.askSummary(); st.Count != 1 {
		t.Fatalf("askSummary %d(짐작은 빼야 함)", st.Count)
	}
}

func TestRemoteSnapshotFields(t *testing.T) {
	s := newRemoteSess()
	s.EndReason = "remote-lost"
	feed(s, "\x1b]7501;state=working:progress=3\x07", false, time.Now())
	sn := s.snapshot()
	if sn.Remote != s.Remote || sn.EndReason != "remote-lost" || sn.Progress == nil || *sn.Progress != 3 || sn.StateGuess {
		t.Fatalf("snapshot %v %v %v", sn.Remote, sn.EndReason, sn.Progress)
	}
	b, _ := json.Marshal(&sn)
	for _, k := range []string{`"remote":"0123456789abcdef"`, `"endReason":"remote-lost"`, `"progress":3`} {
		if !strings.Contains(string(b), k) {
			t.Fatalf("JSON에 %s 없음: %s", k, b)
		}
	}
}

// 로컬 세션은 원격 상태 해석을 타지 않는다(pump는 Agent=="ssh"만).
func TestRemoteStatusOnlySSH(t *testing.T) {
	c := &Session{ID: "D-01", Agent: "claude", subs: map[chan struct{}]struct{}{}}
	ft := &chunkTerm{chunks: [][]byte{[]byte("\x1b]7501;state=working\x07")}}
	c.term = ft
	c.pump()
	if c.State != "" || c.rs != nil {
		t.Fatalf("로컬 세션이 원격 상태를 읽음 %q", c.State)
	}
	r := newRemoteSess()
	r.term = &chunkTerm{chunks: [][]byte{[]byte("\x1b]7501;state=working\x07"), []byte("\x1b]7501;?\x07")}}
	r.pump()
	if r.State != "working" {
		t.Fatalf("원격 pump %q", r.State)
	}
	ct := r.term.(*chunkTerm)
	for i := 0; i < 100 && ct.written() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !bytes.Equal(ct.bytes(), osc7501Reply) {
		t.Fatalf("pump가 답을 쓰지 않음 %x", ct.bytes())
	}
}

type chunkTerm struct {
	chunks [][]byte
	mu     sync.Mutex
	wrote  bytes.Buffer
}

func (c *chunkTerm) written() int { c.mu.Lock(); defer c.mu.Unlock(); return c.wrote.Len() }
func (c *chunkTerm) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.wrote.Bytes()...)
}

func (c *chunkTerm) Read(p []byte) (int, error) {
	if len(c.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.chunks[0])
	c.chunks = c.chunks[1:]
	return n, nil
}
func (c *chunkTerm) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wrote.Write(p)
}
func (c *chunkTerm) Close() error                { return nil }
func (c *chunkTerm) Resize(uint16, uint16) error { return nil }
func (c *chunkTerm) Wait() int                   { return 0 }
func (c *chunkTerm) Kill()                       {}
