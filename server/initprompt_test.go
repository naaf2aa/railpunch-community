package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// S48b: claude·codex 실행 인자에 첫 지시문이 없다(명령줄에 안 보임)
func TestCommandHasNoPrompt(t *testing.T) {
	const p = "vite preview 끄기 — 비밀 지시문"
	for _, ag := range []string{"claude", "codex"} {
		args, err := command(ag, p, "ask", false, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(args, "\x00"), "vite preview") {
			t.Fatalf("%s 인자에 지시문: %q", ag, args)
		}
	}
}

func TestCleanInitPrompt(t *testing.T) {
	for in, want := range map[string]string{"!echo x": " !echo x", "#메모": " #메모", "?": " ?", "/help": " /help", "README 읽기 @server/README.md": "README 읽기 @server/README.md ", "끝 @a\n": "끝 @a\n ", "a!b": "a!b", "할 일\n/help\n!echo x\n#메모": "할 일\n/help\n!echo x\n#메모"} {
		if got := cleanInitPrompt(in); got != want {
			t.Fatalf("%q → %q, 바람 %q", in, got, want)
		}
	}
	got := cleanInitPrompt("가\r\n나\r다\t라\x1b[31m마\x00\u0085끝")
	if got != "가\n나\n다    라[31m마끝" {
		t.Fatalf("%q", got)
	}
}

func readySess(agent string) (*Session, *fakeTerm) {
	ft := &fakeTerm{}
	old := time.Now().Add(-time.Minute)
	return &Session{ID: "R-01", Agent: agent, Prompt: "할 일", term: ft, CreatedAt: old, LastOut: old}, ft
}

// S48b: 준비 판단(시작 직후·출력 중·믿기 창·권한 창·사람 요청으로 일하는 중이면 아님)
func TestPromptReady(t *testing.T) {
	now := time.Now()
	s, _ := readySess("claude")
	s.noteBurst([]byte("\x1b[1m Welcome to Claude Code \x1b[0m ? for shortcuts"), now.Add(-time.Minute))
	if !s.promptReady(now) {
		t.Fatal("준비됐는데 아님")
	}
	s.CreatedAt = now.Add(-time.Second)
	if s.promptReady(now) {
		t.Fatal("시작 2초 안")
	}
	s.CreatedAt, s.LastOut = now.Add(-time.Minute), now.Add(-500*time.Millisecond)
	if s.promptReady(now) {
		t.Fatal("출력 중")
	}
	s.LastOut = now.Add(-time.Minute)
	// 믿기 창: 마지막 화면 묶음에 있으면 넣지 않음, 사람이 답해 새로 그려지면 넣음
	s.State, s.Wait = "waiting", &Wait{Kind: "trust"}
	s.noteBurst([]byte("Do you trust the files in this folder? ❯ 1. Yes, proceed"), now.Add(-30*time.Second))
	if s.promptReady(now) {
		t.Fatal("믿기 창에 넣으려 함")
	}
	s.noteBurst([]byte("Welcome back!"), now.Add(-5*time.Second)) // 1초 넘게 쉬었다 나온 새 묶음
	if !s.promptReady(now) {
		t.Fatal("믿기 창에 답한 뒤에도 안 넣음")
	}
	s.Wait = &Wait{Kind: "permission"}
	if s.promptReady(now) {
		t.Fatal("권한 창")
	}
	s.State, s.Wait = "working", nil
	if s.promptReady(now) {
		t.Fatal("claude가 사람 요청으로 일하는 중")
	}
	c, _ := readySess("codex")
	c.State = "working" // codex는 시작하자마자 working으로 둔다
	if c.promptReady(now) {
		t.Fatal("codex 입력 칸을 못 봤는데 준비로 봄")
	}
	c.noteBurst([]byte("\x1b[2m Ask Codex to do anything\x1b[0m"), now.Add(-time.Minute))
	if !c.promptReady(now) {
		t.Fatal("codex working에서 막힘")
	}
	c.noteBurst([]byte("Hooks need review"), now.Add(-time.Minute))
	if c.promptReady(now) {
		t.Fatal("codex 훅 검토 화면")
	}
	c.Exited = true
	if c.promptReady(now) {
		t.Fatal("끝난 세션")
	}
}

// S48b: 글자로 넣기(괄호 붙여넣기 없이, 줄바꿈 LF, 끝에 CR), 긴 한글도 그대로, 치는 중이면 기다림
func TestTypeInitPrompt(t *testing.T) {
	s, ft := readySess("claude")
	long := strings.Repeat("가나다 abc\n```go\nfunc x() {}\n```\n", 300) // 10KB 넘음
	s.mu.Lock()
	s.typed, s.humanAt = true, time.Now() // 방금 친 글(1.1.5: 오래된 「치던 글」은 풀림)
	s.mu.Unlock()
	if ok, _ := s.typeInitPrompt(long, time.Now()); ok || ft.String() != "" {
		t.Fatal("치는 중에 넣음")
	}
	s.mu.Lock()
	s.typed, s.initPending, s.humanAt = false, true, time.Time{}
	s.mu.Unlock()
	if ok, err := s.typeInitPrompt(long, time.Now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := ft.String(); got != long+"\r" || strings.Contains(got, "\x1b[200~") {
		t.Fatalf("넣은 글이 다름(%d바이트)", len(got))
	}
	if s.initPending {
		t.Fatal("initPending이 남음")
	}
}

// S48b: feedPrompt는 준비될 때까지 기다렸다 한 번만 넣는다
func TestFeedPrompt(t *testing.T) {
	fastFeed(t)
	s := &Server{sessions: map[string]*Session{}}
	sess, ft := readySess("claude")
	sess.Prompt = "판매 페이지\n다듬기"
	sess.State, sess.Wait = "waiting", &Wait{Kind: "trust"}
	sess.noteBurst([]byte("Do you trust the files in this folder?"), time.Now().Add(-time.Minute))
	s.startFeed(sess)
	time.Sleep(200 * time.Millisecond)
	if ft.String() != "" {
		t.Fatal("믿기 창에 넣음")
	}
	sess.mu.Lock()
	sess.noteBurst([]byte("Welcome"), time.Now().Add(-2*time.Second))
	sess.mu.Unlock()
	for i := 0; i < 100 && ft.String() == ""; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	if ft.String() != "판매 페이지\n다듬기\r" {
		t.Fatalf("넣은 글: %q", ft.String())
	}
	// 지시문 없는 세션·셸은 넣지 않음
	sh, ft2 := readySess("zsh")
	s.startFeed(sh)
	e, ft3 := readySess("claude")
	e.Prompt = "  "
	s.startFeed(e)
	time.Sleep(100 * time.Millisecond)
	if ft2.String() != "" || ft3.String() != "" || sh.initPending || e.initPending {
		t.Fatal("넣을 것이 없는데 넣음")
	}
}

// S48b: 서버를 다시 켜도 아직 못 넣은 지시문은 이어서(저장·복원)
func TestInitPendingPersist(t *testing.T) {
	s := &Server{sessions: map[string]*Session{"R-01": {ID: "R-01", initPending: true}}}
	if recs := s.records(); !recs[0].InitPending {
		t.Fatal("저장 안 됨")
	}
	if r := resumeSession(sessRec{ID: "R-01", Exited: true, InitPending: true}); !r.initPending {
		t.Fatal("복원 안 됨")
	}
}

// S48b: codex exec 지시문 파일(0700 폴더·0600 파일), 셸이 표준 입력으로 넘기고 지운다
func TestPromptFileStdin(t *testing.T) {
	state := t.TempDir()
	p := "계획 지시문\n둘째 줄 `코드` $HOME \"따옴표\""
	f, err := writePromptFile(state, "P1-B", p)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(filepath.Dir(f)); st.Mode().Perm() != 0o700 {
		t.Fatalf("폴더 권한 %v", st.Mode())
	}
	if st, _ := os.Stat(f); st.Mode().Perm() != 0o600 {
		t.Fatalf("파일 권한 %v", st.Mode())
	}
	args := runInShellStdin("cat", f, "-")
	if strings.Contains(strings.Join(args, " "), "계획 지시문") {
		t.Fatal("인자에 지시문")
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != p {
		t.Fatalf("표준 입력: %q", out)
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatal("파일이 안 지워짐")
	}
	// 남은 파일 정리: 10분 넘은 것만
	old, _ := writePromptFile(state, "x", "y")
	fresh, _ := writePromptFile(state, "z", "w")
	_ = os.Chtimes(old, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
	prunePromptFiles(state)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("오래된 파일이 남음")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("새 파일을 지움")
	}
}

// S48b: 첫 지시문을 넣기 전에는 다른 세션 메시지가 먼저 들어가지 않는다(대기)
func TestDeliverWaitsInitPrompt(t *testing.T) {
	s, _, to, ft, _ := newMsgServer(t)
	to.mu.Lock()
	to.initPending = true
	to.mu.Unlock()
	err := s.deliverNow(to, PendingMsg{ID: "m1", From: "R-01", Text: "먼저 끼어들기"}, true)
	if !errors.Is(err, errInitPrompt) || ft.String() != "" || holdReason(err) != "waiting" {
		t.Fatalf("끼어듦: %v %q", err, ft.String())
	}
}

// 12/12 검토: Codex는 빈 입력 칸 표지가 보이고 그 뒤로 선택 창이 없을 때만 준비. 합성 화면(업데이트 창·정상)을 조각 크기를 바꿔 넣어 본다
func TestCodexInputMarks(t *testing.T) {
	now := time.Now()
	feed := func(file string, size int) *Session {
		b, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		c, _ := readySess("codex")
		c.State = "working"
		for i := 0; i < len(b); i += size {
			c.noteBurst(b[i:min(i+size, len(b))], now.Add(-time.Minute))
		}
		return c
	}
	for _, size := range []int{1, 7, 64, 512, 1 << 20} {
		if c := feed("codex-update-popup.bin", size); c.promptReady(now) || !c.blockedNow(now) {
			t.Fatalf("업데이트 선택 창 위에 넣으려 함(조각 %d, 입력 %d 창 %d)", size, c.inputPos, c.blockPos)
		}
		if c := feed("codex-composer-ready.bin", size); !c.promptReady(now) || c.blockedNow(now) {
			t.Fatalf("빈 입력 칸인데 준비 아님(조각 %d, 입력 %d 창 %d)", size, c.inputPos, c.blockPos)
		}
	}
	c, _ := readySess("codex")
	for _, step := range []struct {
		out   string
		ready bool
	}{
		{"\x1b[1m>_ OpenAI Codex\x1b[0m loading", false},                               // 아직 입력 칸 없음
		{"› Ask Codex to do anything  ? for shortcuts", true},                          // 빈 입력 칸
		{"Update available! › 1. Update now  2. Skip  Press enter to continue", false}, // 그 위에 선택 창
		{"\x1b[2KAsk Codex to do anything", true},                                      // 사람이 답해 입력 칸이 다시 그려짐
		{"Do you trust the contents of this directory?", false},
		{"Ask Codex to do \x1b[1Canything", true},                                          // 칸 이동으로 끊긴 표지
		{"esc to interrupt · 12s", true},                                                   // 일하는 중 바닥글은 선택 창이 아님
		{"\x1b]7501;state=blocked:app=codex:kind=question:id=startup/update\x1b\\", false}, // Codex 상태 신호
		{"\x1b]7501;state=clear:id=startup/update\x1b\\", false},                           // 풀림만으로는 아직(입력 칸을 기다림)
		{"› Ask Codex to do anything", true},
	} {
		c.noteBurst([]byte(step.out), now.Add(-time.Minute))
		c.burst = c.burst[:0] // 확인 화면 낱말(confirmRe)과 상관없이 표지 순서만 본다
		if got := c.promptReady(now); got != step.ready {
			t.Fatalf("%q 뒤 준비 %v, 바람 %v", step.out, got, step.ready)
		}
	}
	// Claude는 표지와 상관없음
	cl, _ := readySess("claude")
	cl.noteBurst([]byte("› 1. Update now"), now.Add(-time.Minute))
	if cl.blockPos != 0 || cl.blockedNow(now) {
		t.Fatal("claude에 Codex 표지를 적용함")
	}
}

// 12/12 검토: Codex 선택 창이면 2분을 기다리지 않고 곧바로 한 번 「확인 필요」로 알리고, 글자는 넣지 않는다
func TestFeedPromptCodexBlockedNotifies(t *testing.T) {
	fastFeed(t)
	s := &Server{sessions: map[string]*Session{}}
	sess, ft := readySess("codex")
	sess.State = "working"
	var mu sync.Mutex
	var got []string
	sess.notify = func(title, body string) { mu.Lock(); got = append(got, title+": "+body); mu.Unlock() }
	sess.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
	sess.noteBurst([]byte("› 1. Update now (runs `brew upgrade --cask codex`)  enter to continue"), time.Now().Add(-time.Minute))
	s.startFeed(sess)
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	n := len(got)
	mu.Unlock()
	if ft.String() != "" || n != 1 || !strings.Contains(got[0], "선택 창") {
		t.Fatalf("넣은 글 %q, 알림 %q", ft.String(), got)
	}
	sess.mu.Lock()
	sess.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-2*time.Second)) // 사람이 고른 뒤 입력 칸
	sess.mu.Unlock()
	for i := 0; i < 100 && ft.String() == ""; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	if ft.String() != "할 일\r" {
		t.Fatalf("입력 칸이 돌아온 뒤 넣은 글: %q", ft.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("알림이 %d번", len(got))
	}
}

// 12/12 검토: Railpunch가 여는 Codex에는 paste burst를 끈다(경계 켜짐·꺼짐, 새 세션·이어 열기 모두 codexArgs). Claude 인자에는 없다
func TestCodexArgsDisablePasteBurst(t *testing.T) {
	withCodexMCP(t, false, "")
	for _, b := range []bool{false, true} {
		if v := cPairs(codexArgs(b))["tui.disable_paste_burst"]; v != "true" {
			t.Fatalf("경계 %v: tui.disable_paste_burst=%q", b, v)
		}
	}
	args, err := command("claude", "", "ask", false, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(args, " "), "paste_burst") {
		t.Fatal("claude 인자에 paste burst 설정")
	}
}

// popupTerm: n번째 쓰기 뒤에 Codex 선택 창이 뜬 것처럼 화면 묶음을 넣는다(넣는 도중 선택 창, 감사 검토 권고)
type popupTerm struct {
	fakeTerm
	s     *Session
	after int
	n     int
}

func (p *popupTerm) Write(b []byte) (int, error) {
	n, err := p.fakeTerm.Write(b)
	if p.n++; p.n == p.after {
		p.s.mu.Lock()
		p.s.noteBurst([]byte("\x1b]7501;state=blocked:app=codex:kind=question:id=startup/update\x1b\\"), time.Now())
		p.s.mu.Unlock()
	}
	return n, err
}

func TestTypeInitPromptCodexPopupMidway(t *testing.T) {
	long := strings.Repeat("가나다 1. 2. 3.\n", 200) // 512바이트 조각이 여럿
	for _, after := range []int{1, 8} {           // 첫 조각 뒤, 마지막(8번째) 조각 뒤 = Enter 직전 확인
		c, _ := readySess("codex")
		pt := &popupTerm{after: after}
		pt.s, c.term = c, pt
		c.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
		c.initPending = true
		pieces := (len(long) + 511) / 512
		if after > pieces {
			t.Fatalf("조각 %d개뿐", pieces)
		}
		ok, err := c.typeInitPrompt(long, time.Now())
		got := pt.String()
		if ok || !errors.Is(err, errEnterHeld) || strings.Contains(got, "\r") || c.initPending {
			t.Fatalf("after %d: ok %v err %v CR %v pending %v", after, ok, err, strings.Contains(got, "\r"), c.initPending)
		}
		if after == 1 && len(got) >= len(long) {
			t.Fatalf("선택 창이 뜬 뒤에도 나머지 글자를 넣음(%d/%d)", len(got), len(long))
		}
	}
	// 선택 창이 안 뜨면 그대로 Enter까지
	c, ft := readySess("codex")
	c.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
	if ok, err := c.typeInitPrompt(long, time.Now()); !ok || err != nil || ft.String() != long+"\r" {
		t.Fatal(ok, err)
	}
}

// fastFeed: 이 시험 동안 첫 지시문 고리를 빠르게(간격 20ms, 시작 대기 없음). 끝나면 되돌린다.
func fastFeed(t *testing.T) {
	t.Helper()
	oldTick, oldStart := feedTickNs.Load(), feedStartWaitNs.Load()
	feedTickNs.Store(int64(20 * time.Millisecond))
	feedStartWaitNs.Store(0)
	t.Cleanup(func() { feedTickNs.Store(oldTick); feedStartWaitNs.Store(oldStart) })
}

func TestCodexBuildFlagEcho(t *testing.T) {
	const flag = "CODE_SIGNING_ALLOWED=NO"
	for i := 0; i <= len(flag); i++ {
		s := &Session{Agent: "codex"}
		s.codexMarks([]byte("Ask Codex to do anything"))
		s.codexMarks([]byte(flag[:i]))
		s.codexMarks([]byte(flag[i:]))
		if s.codexBlocked() {
			t.Fatalf("build flag at split %d", i)
		}
	}
	for _, prompt := range []string{"Allow access?", "Sign in", "Login"} {
		s := &Session{}
		s.codexMarks([]byte(prompt))
		if !s.codexBlocked() {
			t.Fatal(prompt)
		}
	}
}

func TestClaudeFirstRunWait(t *testing.T) {
	now := time.Now()
	s, _ := readySess("claude")
	s.initPending = true
	s.claudeStartupBlocked = true
	s.noteBurst([]byte("\x1b[?25l"), now.Add(-25*time.Second))
	if s.promptReady(now) {
		t.Fatal("ConPTY control bytes are not a prompt")
	}
	for i, line := range []string{"Security notes: Press Enter to continue", "Quick safety check: Yes, I trust this folder", "No, exit", "Loading…"} {
		s.noteBurst([]byte(line), now.Add(time.Duration(2*i-20)*time.Second))
		if s.promptReady(now) {
			t.Fatalf("early prompt after %q", line)
		}
	}
	s.noteBurst([]byte("❯ T\x1b[0mry \"create a util\""), now.Add(-5*time.Second))
	if !s.promptReady(now) {
		t.Fatal("input did not reopen")
	}
	s.noteBurst([]byte("Quick safety check: enter to confirm"), now.Add(-4*time.Second))
	if s.promptReady(now) {
		t.Fatal("stale prompt")
	}
	s.noteBurst([]byte("❯ Try \"a task\""), now.Add(-4*time.Second))
	if !s.promptReady(now) {
		t.Fatal("trust and input in one burst")
	}
}

// 교차 검토의 참고 자료 표지가 입력 칸에 다시 그려져도 실제 선택 창과 구별한다.
func TestCodexReviewPromptEcho(t *testing.T) {
	prompt := fmt.Sprintf(reviewPrompt, "Claude", strings.Repeat("가", 100), strings.Repeat("나", 500))
	for _, size := range []int{1, 7, 96, 512} {
		s := &Session{Agent: "codex"}
		s.codexMarks([]byte("Ask Codex to do anything"))
		for i := 0; i < len(prompt); i += size {
			s.codexMarks([]byte(prompt[i:min(i+size, len(prompt))]))
			if s.codexBlocked() {
				t.Fatalf("review echo at chunk size %d, offset %d", size, i)
			}
		}
	}
	for _, prompt := range []string{"Trust this folder?", "Do you trust the contents of this directory?", "Untrusted project"} {
		s := &Session{Agent: "codex"}
		s.codexMarks([]byte("Ask Codex to do anything\r\n"))
		s.codexMarks([]byte(prompt))
		if !s.codexBlocked() {
			t.Fatal(prompt)
		}
	}
}

type reviewEchoTerm struct {
	fakeTerm
	s *Session
}

func (t *reviewEchoTerm) Write(p []byte) (int, error) {
	n, err := t.fakeTerm.Write(p)
	t.s.mu.Lock()
	t.s.noteBurst(p[:n], time.Now())
	t.s.mu.Unlock()
	return n, err
}

func TestCodexReviewSubmitOnce(t *testing.T) {
	s, _ := readySess("codex")
	term := &reviewEchoTerm{s: s}
	s.term = term
	s.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
	prompt := fmt.Sprintf(reviewPrompt, "Claude", strings.Repeat("가", 100), strings.Repeat("나", 500))
	ok, err := s.typeInitPrompt(prompt, time.Now())
	if !ok || err != nil || term.String() != prompt+"\r" {
		t.Fatalf("ok=%v err=%v bytes=%d want=%d", ok, err, len(term.String()), len(prompt)+1)
	}
}
