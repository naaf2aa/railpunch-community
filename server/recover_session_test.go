package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type recFake struct{ fakeTerm }

func (f *recFake) Read(p []byte) (int, error) { time.Sleep(time.Hour); return 0, nil }

func recoverServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir, home := t.TempDir(), t.TempDir()
	reg, err := loadRegistry(dir, home, home, home)
	if err != nil {
		t.Fatal(err)
	}
	return &Server{state: dir, sessions: map[string]*Session{}, projects: reg, addr: "127.0.0.1:1"}, home
}

func doRecover(s *Server, id, actor string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/sessions/"+id+"/recover", nil)
	r.SetPathValue("id", id)
	if actor != "" {
		r = asActor(r, actor)
	}
	w := httptest.NewRecorder()
	s.recoverSession(w, r)
	return w
}

func lostSession(t *testing.T, s *Session) *Session {
	s.Exited, s.ExitCode, s.lost, s.sock = true, -1, true, testGoneSock(t, s.ID)
	s.subs = map[chan struct{}]struct{}{}
	s.markRecoverable()
	return s
}

func TestHolderGoneClassification(t *testing.T) {
	if !holderGone(syscall.ENOENT) || !holderGone(syscall.ECONNREFUSED) {
		t.Fatal("없음·거부는 프로세스 없음")
	}
	if holderGone(os.ErrDeadlineExceeded) || holderGone(os.ErrPermission) || holderGone(os.ErrInvalid) {
		t.Fatal("일시·권한 오류는 프로세스 없음이 아니다")
	}
}

func TestRecoverShellNoReplay(t *testing.T) {
	s, home := recoverServer(t)
	var gotArgs []string
	var gotDir string
	n := 0
	recoverOpenFn = func(state, id string, args []string, dir string, env []string, c, r uint16) (Terminal, string, error) {
		n++
		gotArgs, gotDir = args, dir
		return &recFake{}, "/new.sock", nil
	}
	defer func() { recoverOpenFn = openTerminal }()
	sess := lostSession(t, &Session{ID: "R-01", Project: DefaultID, Agent: "shell", Dir: filepath.Join(home, "gone-dir"), typed: true, stagedInput: true, initPending: true, Prompt: "rm -rf x",
		Pending: []PendingMsg{{ID: "p", Auto: true}}, Wait: &Wait{Kind: "permission", Text: "승인"}, State: "waiting"})
	s.sessions["R-01"] = sess
	if w := doRecover(s, "R-01", "device:phone"); w.Code != 403 {
		t.Fatalf("로컬 소유자만: %d", w.Code)
	}
	if n != 0 {
		t.Fatal("권한 없는 요청이 프로세스를 띄움")
	}
	w := doRecover(s, "R-01", "mac")
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var out Session
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.Exited || out.ID != "R-01" || out.Recover != "" {
		t.Fatalf("복구 뒤 상태 exited=%v recover=%q", out.Exited, out.Recover)
	}
	if gotDir != home {
		t.Fatalf("없어진 폴더는 프로젝트·홈 폴더로: %q", gotDir)
	}
	for _, a := range gotArgs {
		if a == "rm -rf x" {
			t.Fatal("옛 지시문이 실행 인자에 들어감")
		}
	}
	if sess.initPending || sess.typed || sess.stagedInput || sess.Wait != nil || sess.State != "" || sess.Pending[0].Auto {
		t.Fatal("옛 입력·승인·대기 메시지 상태가 남음")
	}
	if got := sess.term.(*recFake).String(); got != "" {
		t.Fatalf("터미널에 아무것도 쓰면 안 됨: %q", got)
	}
	if w := doRecover(s, "R-01", "mac"); w.Code != 409 || n != 1 {
		t.Fatalf("두 번째 복구는 막힘: %d, 프로세스 %d개", w.Code, n)
	}
}

func TestRecoverAgentResumeAndRefusals(t *testing.T) {
	s, home := recoverServer(t)
	var gotArgs []string
	recoverOpenFn = func(state, id string, args []string, dir string, env []string, c, r uint16) (Terminal, string, error) {
		gotArgs = args
		return &recFake{}, "/new.sock", nil
	}
	defer func() { recoverOpenFn = openTerminal }()
	sid := "123e4567-e89b-12d3-a456-426614174000"
	s.sessions["R-02"] = lostSession(t, &Session{ID: "R-02", Project: DefaultID, Agent: "codex", CodexSID: sid, Dir: home, Prompt: "첫 지시문 비밀문장"})
	s.sessions["R-03"] = lostSession(t, &Session{ID: "R-03", Project: DefaultID, Agent: "claude", Dir: home})                  // 대화 번호 없음
	s.sessions["R-04"] = lostSession(t, &Session{ID: "R-04", Project: DefaultID, Agent: sshAgentKind, Remote: "x", Dir: home}) // 원격
	s.sessions["R-05"] = lostSession(t, &Session{ID: "R-05", Project: DefaultID, Agent: "codex", CodexSID: sid, Dir: filepath.Join(home, "nope")})
	for id, want := range map[string]int{"R-03": 409, "R-04": 409, "R-05": 400, "R-99": 404} {
		if w := doRecover(s, id, "mac"); w.Code != want {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body)
		}
	}
	if gotArgs != nil {
		t.Fatal("복구 불가인데 프로세스를 띄움")
	}
	if w := doRecover(s, "R-02", "mac"); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	joined := ""
	for _, a := range gotArgs {
		joined += a + " "
	}
	if !containsAll(joined, "resume", sid) || containsAll(joined, "비밀문장") {
		t.Fatalf("이어 열기 인자 %q", joined)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, x := range subs {
		if !strings.Contains(s, x) {
			return false
		}
	}
	return true
}

func TestRecoverRefusesLiveOrEnded(t *testing.T) {
	s, home := recoverServer(t)
	called := false
	recoverOpenFn = func(string, string, []string, string, []string, uint16, uint16) (Terminal, string, error) {
		called = true
		return &recFake{}, "x", nil
	}
	defer func() { recoverOpenFn = openTerminal }()
	live := &Session{ID: "R-06", Project: DefaultID, Agent: "shell", Dir: home, term: &recFake{}, subs: map[chan struct{}]struct{}{}}
	ended := lostSession(t, &Session{ID: "R-07", Project: DefaultID, Agent: "shell", Dir: home})
	ended.Ended = true
	plain := &Session{ID: "R-08", Project: DefaultID, Agent: "shell", Dir: home, Exited: true, sock: "/x"}
	s.sessions["R-06"], s.sessions["R-07"], s.sessions["R-08"] = live, ended, plain
	for _, id := range []string{"R-06", "R-07", "R-08"} {
		if w := doRecover(s, id, "mac"); w.Code != 409 {
			t.Fatalf("%s: %d", id, w.Code)
		}
	}
	if called {
		t.Fatal("복구할 수 없는 세션에 프로세스를 띄움")
	}
}

// 일시 오류로 붙지 못한 세션은 새로 띄우지 않는다(소켓이 있지만 연결 거부가 아닌 오류 → 여기서는 소켓 없음=gone이므로 reconnecting 상태를 직접 만든다).
func TestRecoverTransientDoesNotSpawn(t *testing.T) {
	s, home := recoverServer(t)
	called := false
	recoverOpenFn = func(string, string, []string, string, []string, uint16, uint16) (Terminal, string, error) {
		called = true
		return &recFake{}, "x", nil
	}
	defer func() { recoverOpenFn = openTerminal }()
	sess := &Session{ID: "R-09", Project: DefaultID, Agent: "shell", Dir: home, Exited: true, Recover: recoverReconnecting, sock: testTransientSock(home), subs: map[chan struct{}]struct{}{}}
	s.sessions["R-09"] = sess
	if _, err := attachHeld(sess.sock); err == nil || holderGone(err) {
		t.Skipf("이 플랫폼에서 일시 오류를 만들 수 없음: %v", err)
	}
	if w := doRecover(s, "R-09", "mac"); w.Code != 409 || called {
		t.Fatalf("일시 오류에 새 프로세스: %d called=%v", w.Code, called)
	}
}

// 동시에 복구를 눌러도 프로세스는 하나만 뜨고, 그 사이 write·resize·kill을 불러도 race가 없다(go test -race).
func TestRecoverConcurrent(t *testing.T) {
	s, home := recoverServer(t)
	var opens atomic.Int32
	recoverOpenFn = func(string, string, []string, string, []string, uint16, uint16) (Terminal, string, error) {
		opens.Add(1)
		time.Sleep(20 * time.Millisecond)
		return &recFake{}, "/new.sock", nil
	}
	defer func() { recoverOpenFn = openTerminal }()
	sess := lostSession(t, &Session{ID: "R-10", Project: DefaultID, Agent: "shell", Dir: home})
	s.sessions["R-10"] = sess
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = doRecover(s, "R-10", "mac").Code
			_ = sess.write([]byte(""))
			sess.resize(80, 24, false)
			_ = sess.snapshot()
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 200 {
			ok++
		}
	}
	if opens.Load() != 1 || ok != 1 {
		t.Fatalf("프로세스 %d개, 성공 %d번 %v", opens.Load(), ok, codes)
	}
	sess.kill()
}

// 복구하는 동안 끝내기가 먼저 오면 새 프로세스를 남기지 않는다.
func TestRecoverVsEnd(t *testing.T) {
	s, home := recoverServer(t)
	killed := make(chan struct{}, 1)
	recoverOpenFn = func(string, string, []string, string, []string, uint16, uint16) (Terminal, string, error) {
		sess := s.get("R-11")
		sess.mu.Lock()
		sess.Ended = true // 프로세스를 띄우는 사이 끝내기
		sess.mu.Unlock()
		return &killTerm{killed: killed}, "/n", nil
	}
	defer func() { recoverOpenFn = openTerminal }()
	s.sessions["R-11"] = lostSession(t, &Session{ID: "R-11", Project: DefaultID, Agent: "shell", Dir: home})
	if w := doRecover(s, "R-11", "mac"); w.Code != 409 {
		t.Fatalf("%d", w.Code)
	}
	select {
	case <-killed:
	default:
		t.Fatal("끝난 세션에 띄운 프로세스가 남음")
	}
	if !s.get("R-11").Exited {
		t.Fatal("끝난 세션이 다시 살아남")
	}
}

type killTerm struct {
	recFake
	killed chan struct{}
}

func (k *killTerm) Kill() { k.killed <- struct{}{} }

// 서버를 다시 켜면: 프로세스 없음 → 복구 가능 표시, 그 표시는 저장돼 한 번 더 다시 켜도 남는다. 번호·프로젝트·폴더·SID 유지.
func TestRestoreMarksRecoverableAndPersists(t *testing.T) {
	dir := t.TempDir()
	sid := "123e4567-e89b-12d3-a456-426614174000"
	recs := []sessRec{{ID: "R-01", Project: "p1", Agent: "claude", ClaudeSID: sid, Dir: "/work/x", Sock: testGoneSock(t, "R-01"), CreatedAt: time.Now(), LastOut: time.Now()}}
	b, _ := json.Marshal(recs)
	_ = os.WriteFile(filepath.Join(dir, "sessions.json"), b, 0o600)
	s1 := &Server{state: dir, sessions: map[string]*Session{}}
	s1.restoreSessions()
	x := s1.sessions["R-01"]
	if x == nil || !x.Exited || x.Recover != recoverGone || x.RecoverMode != "agent" || x.Project != "p1" || x.Dir != "/work/x" || x.ClaudeSID != sid {
		t.Fatalf("복구 표시 실패")
	}
	b2, _ := json.Marshal(s1.recordsLocked())
	_ = os.WriteFile(filepath.Join(dir, "sessions.json"), b2, 0o600)
	s2 := &Server{state: dir, sessions: map[string]*Session{}}
	s2.restoreSessions()
	if y := s2.sessions["R-01"]; y == nil || y.Recover != recoverGone || y.RecoverMode != "agent" {
		t.Fatal("두 번째 재시작에서 복구 표시를 잃음")
	}
}

// 복구가 프로세스를 띄우는 사이 실제 DELETE가 오면: 새 프로세스는 닫히고 세션은 목록에서 빠진다(고아 없음).
func TestRecoverVsDelete(t *testing.T) {
	s, home := recoverServer(t)
	killed := make(chan struct{}, 1)
	spawning, release := make(chan struct{}), make(chan struct{})
	recoverOpenFn = func(string, string, []string, string, []string, uint16, uint16) (Terminal, string, error) {
		close(spawning)
		<-release
		return &killTerm{killed: killed}, "/n", nil
	}
	defer func() { recoverOpenFn = openTerminal }()
	sess := lostSession(t, &Session{ID: "R-12", Project: DefaultID, Agent: "shell", Dir: home})
	s.sessions["R-12"] = sess
	done := make(chan int, 1)
	go func() { done <- doRecover(s, "R-12", "mac").Code }()
	<-spawning
	r := httptest.NewRequest("DELETE", "/api/sessions/R-12", nil)
	r.SetPathValue("id", "R-12")
	w := httptest.NewRecorder()
	s.deleteSession(w, r)
	if w.Code != 200 {
		t.Fatalf("delete %d", w.Code)
	}
	close(release)
	if code := <-done; code != 409 {
		t.Fatalf("복구가 삭제 뒤에도 성공함: %d", code)
	}
	select {
	case <-killed:
	default:
		t.Fatal("삭제된 세션에 띄운 프로세스가 남음")
	}
	if s.get("R-12") != nil {
		t.Fatal("삭제된 세션이 남음")
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if !sess.Exited || sess.term != nil && sess.getTerm() != nil && !sess.Exited {
		t.Fatal("삭제된 세션이 다시 살아남")
	}
	if sess.Recover != "" || !sess.Ended {
		t.Fatalf("복구 표시가 남음: %q", sess.Recover)
	}
}

// 명시 종료된 세션은 저장돼도 재시작 뒤 복구 상태로 되살아나지 않고, 재접속 루프도 멈춘다.
func TestEndedNotRevivedAfterRestart(t *testing.T) {
	dir := t.TempDir()
	recs := []sessRec{{ID: "R-02", Project: "p1", Agent: "shell", Dir: "/work/x", Sock: testGoneSock(t, "R-02"), Exited: true, Ended: true, Recover: recoverGone, CreatedAt: time.Now(), LastOut: time.Now()}}
	b, _ := json.Marshal(recs)
	_ = os.WriteFile(filepath.Join(dir, "sessions.json"), b, 0o600)
	s := &Server{state: dir, sessions: map[string]*Session{}}
	s.restoreSessions()
	x := s.sessions["R-02"]
	if x == nil || !x.Exited || x.Recover != "" || x.RecoverMode != "" {
		t.Fatalf("끝난 세션이 복구 상태로 되살아남")
	}
}
