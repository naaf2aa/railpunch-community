//go:build !windows

package main

// 1.3.0 ③ 원격 첨부 시험. 같은 프로세스의 SSH 서버(x/crypto/ssh)가 첨부 명령만 진짜 /bin/sh로 돌린다.

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// aSrv: 셸은 받은 글을 그대로 되돌리고, 첨부 명령은 mode에 따라 돈다.
type aSrv struct {
	addr  string
	host  ssh.Signer
	authz ssh.PublicKey
	mu    sync.Mutex
	mode  string   // real | noise | stall | fail
	execs []string // 첨부 명령으로 온 것
	reqs  []string // 첨부 채널에서 받은 요청 종류
}

func newASrv(t *testing.T, host ssh.Signer, authz ssh.PublicKey) *aSrv {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &aSrv{addr: ln.Addr().String(), host: host, authz: authz, mode: "real"}
	var cmu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		cmu.Lock()
		for _, c := range conns {
			c.Close()
		}
		cmu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			cmu.Lock()
			conns = append(conns, c)
			cmu.Unlock()
			go s.serve(c)
		}
	}()
	return s
}

func (s *aSrv) serve(c net.Conn) {
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if bytes.Equal(k.Marshal(), s.authz.Marshal()) {
			return nil, nil
		}
		return nil, io.EOF
	}}
	cfg.AddHostKey(s.host)
	_, chans, greqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(greqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		ch, reqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go s.session(ch, reqs)
	}
}

func (s *aSrv) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	var seen []string
	for r := range reqs {
		seen = append(seen, r.Type)
		switch r.Type {
		case "pty-req", "window-change":
			if r.WantReply {
				_ = r.Reply(true, nil)
			}
		case "shell", "exec":
			cmd := ""
			if r.Type == "exec" && len(r.Payload) >= 4 {
				cmd = string(r.Payload[4:])
			}
			_ = r.Reply(true, nil)
			if cmd == rattachRemoteCmd {
				s.mu.Lock()
				s.execs = append(s.execs, cmd)
				s.reqs = append(s.reqs, seen...)
				mode := s.mode
				s.mu.Unlock()
				go s.attach(ch, cmd, mode)
				continue
			}
			_, _ = ch.Write([]byte("READY\r\n"))
			go func() {
				b := make([]byte, 1024)
				for {
					n, err := ch.Read(b)
					if n > 0 {
						_, _ = ch.Write(b[:n])
					}
					if err != nil {
						return
					}
				}
			}()
		default:
			if r.WantReply {
				_ = r.Reply(false, nil)
			}
		}
	}
}

func (s *aSrv) attach(ch ssh.Channel, cmd, mode string) {
	defer ch.Close()
	status := func(c uint32) { _, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{c})) }
	switch mode {
	case "stall": // 읽지 않는다: SSH 창이 차면 보관의 stdin 쓰기가 막힌다
		time.Sleep(20 * time.Second)
		return
	case "fail":
		_, _ = io.Copy(io.Discard, ch)
		_, _ = ch.Stderr().Write([]byte("tar: not found\n"))
		status(1)
		return
	case "noise": // 로그인 셸 시작 파일이 찍는 글(표식과 비슷한 줄 포함)
		_, _ = ch.Write([]byte("Welcome!\nRPDIR /tmp/elsewhere\nRPDIR /tmp/railpunch.short\n"))
	}
	c := exec.Command("/bin/sh", "-c", cmd)
	c.Stdin, c.Stdout, c.Stderr = ch, ch, ch.Stderr()
	code := uint32(0)
	if err := c.Run(); err != nil {
		code = 1
	}
	status(code)
}

func (s *aSrv) port() int { _, p, _ := net.SplitHostPort(s.addr); n, _ := strconv.Atoi(p); return n }

// aFix: 원격 SSH 세션 하나와 첨부 폴더가 있는 서버.
type aFix struct {
	t    *testing.T
	s    *Server
	srv  *aSrv
	h    *tHold
	sess *Session
	root string
}

func newAFix(t *testing.T) *aFix {
	t.Helper()
	resetPend(t)
	mac, hostKey := newSigner(t), newSigner(t)
	srv := newASrv(t, hostKey, mac.PublicKey())
	host, _, _ := net.SplitHostPort(srv.addr)
	sp := sshSpec{Remote: "rm1", Host: host, Port: srv.port(), User: "qa", Auth: "railpunch", State: t.TempDir()}
	tApprove(t, &sp, hostKey.PublicKey())
	h := startHold(t, sp, mac, "")
	h.waitOut(t, "READY")
	s := testServer()
	home := t.TempDir()
	s.uploads = newUploads(home)
	s.audit = newAudit(t.TempDir())
	sess := &Session{ID: "s1", Agent: sshAgentKind}
	sess.term = h.term
	s.sessions["s1"] = sess
	root := s.uploads.root
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return &aFix{t: t, s: s, srv: srv, h: h, sess: sess, root: root}
}

// put: 첨부 폴더에 파일을 만들고 끝난 업로드로 적는다.
func (f *aFix) put(id, actor, rel string, body []byte, group, gdir string) string {
	f.t.Helper()
	p := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, body, 0o600); err != nil {
		f.t.Fatal(err)
	}
	f.s.uploads.mu.Lock()
	f.s.uploads.done[id] = upDone{actor: actor, path: p, name: filepath.Base(p), group: group, gdir: gdir, size: len(body), at: time.Now()}
	f.s.uploads.mu.Unlock()
	return p
}

func attachReq(s *Server, sid, actor, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/sessions/"+sid+"/remote-attach", strings.NewReader(body))
	r.SetPathValue("id", sid)
	switch {
	case strings.HasPrefix(actor, "device:"):
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
	case actor != "":
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	s.remoteAttach(w, r)
	return w
}

func attachCode(w *httptest.ResponseRecorder) string {
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	c, _ := m["code"].(string)
	return c
}

func attachPaths(t *testing.T, w *httptest.ResponseRecorder) []string {
	t.Helper()
	var m struct{ Paths []string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &m) != nil {
		t.Fatalf("첨부 실패 %d %s", w.Code, w.Body.String())
	}
	for _, p := range m.Paths {
		d := p[:len("/tmp/railpunch.XXXXXXXXXX")]
		t.Cleanup(func() { os.RemoveAll(d) })
	}
	return m.Paths
}

// 끝에서 끝까지: 낱개 둘 + 묶음 하나가 원격 /tmp의 새 0700 폴더에 0600으로, 이름은 서버가 정함. 명령은 상수 그대로.
func TestRemoteAttachEndToEnd(t *testing.T) {
	f := newAFix(t)
	big := bytes.Repeat([]byte("0123456789abcdef"), 70<<10) // 1.1MB: 창 4를 여러 번 돈다
	f.put("u1", "device:ph1", "사진 $(rm -rf ~).PNG", []byte("png-bytes"), "", "")
	f.put("u2", "device:ph1", "big.bin", big, "", "")
	gdir := filepath.Join(f.root, "g", "abc")
	f.put("g1a", "device:ph1", "g/abc/proj/src/-a.go", []byte("package a"), "grp1", gdir)
	f.put("g1b", "device:ph1", "g/abc/proj/readme.md", []byte("# r"), "grp1", gdir)
	w := attachReq(f.s, "s1", "device:ph1", `{"uploads":["u1","u2"],"groups":["grp1"]}`)
	paths := attachPaths(t, w)
	if len(paths) != 3 {
		t.Fatalf("경로 %v", paths)
	}
	dir := filepath.Dir(paths[0])
	if !rattachDirRe.MatchString(dir) {
		t.Fatalf("원격 폴더 %q", dir)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("폴더 권한 %v %v", fi, err)
	}
	if b := filepath.Base(paths[0]); len(b) != 16+4 || !strings.HasSuffix(b, ".png") {
		t.Fatalf("낱개 이름은 16hex+확장자여야 함: %q", b)
	}
	got, err := os.ReadFile(paths[0])
	if err != nil || string(got) != "png-bytes" {
		t.Fatalf("내용 %q %v", got, err)
	}
	if fi, _ := os.Stat(paths[0]); fi.Mode().Perm() != 0o600 {
		t.Fatalf("파일 권한 %v", fi.Mode())
	}
	if got, _ := os.ReadFile(paths[1]); !bytes.Equal(got, big) {
		t.Fatal("큰 파일 내용이 다름")
	}
	if filepath.Base(paths[2]) != "proj" {
		t.Fatalf("묶음 경로 %q", paths[2])
	}
	if got, _ := os.ReadFile(filepath.Join(paths[2], "src", "_a.go")); string(got) != "package a" {
		t.Fatalf("묶음 안 파일(앞 - → _) %q", got)
	}
	if fi, _ := os.Stat(filepath.Join(paths[2], "src")); fi.Mode().Perm() != 0o700 {
		t.Fatalf("묶음 폴더 권한 %v", fi.Mode())
	}
	f.srv.mu.Lock()
	execs, reqs := append([]string(nil), f.srv.execs...), append([]string(nil), f.srv.reqs...)
	f.srv.mu.Unlock()
	if len(execs) != 1 || execs[0] != rattachRemoteCmd {
		t.Fatalf("원격 명령 %q", execs)
	}
	for _, r := range reqs {
		if r != "exec" {
			t.Fatalf("첨부 채널에 다른 요청 %q(PTY·env 없음)", r)
		}
	}
	// 같은 세션 입력은 그대로 돈다
	_, _ = f.h.term.Write([]byte("after-attach\n"))
	f.h.waitOut(t, "after-attach")
	// audit: 이름·경로 없이 수·바이트·폴더만
	b, _ := os.ReadFile(f.s.audit.path)
	if !strings.Contains(string(b), `"remote-attach"`) || strings.Contains(string(b), "사진") || strings.Contains(string(b), "big.bin") || strings.Contains(string(b), f.root) {
		t.Fatalf("audit %s", b)
	}
}

// 로그인 셸이 비슷한 줄을 찍어도 정확한 표식만 고른다. 원격 명령 실패는 502.
func TestRemoteAttachNoiseAndFail(t *testing.T) {
	f := newAFix(t)
	f.put("u1", "mac", "a.txt", []byte("hi"), "", "")
	f.srv.mu.Lock()
	f.srv.mode = "noise"
	f.srv.mu.Unlock()
	paths := attachPaths(t, attachReq(f.s, "s1", "mac", `{"uploads":["u1"]}`))
	if got, _ := os.ReadFile(paths[0]); string(got) != "hi" {
		t.Fatalf("잡음 속 표식: %v", paths)
	}
	f.srv.mu.Lock()
	f.srv.mode = "fail"
	f.srv.mu.Unlock()
	if w := attachReq(f.s, "s1", "mac", `{"uploads":["u1"]}`); w.Code != 502 || attachCode(w) != "remote-attach-failed" {
		t.Fatalf("실패 %d %s", w.Code, w.Body.String())
	}
}

// 원격이 읽지 않으면 30초(시험 0.5초) 진척 없음으로 504. 그동안에도 세션 입력이 막히지 않고, 끝난 뒤 다음 첨부가 된다.
func TestRemoteAttachStallTimeoutKeepsInput(t *testing.T) {
	old := rattachIdle
	rattachIdle = 500 * time.Millisecond
	t.Cleanup(func() { rattachIdle = old })
	f := newAFix(t)
	f.put("u1", "mac", "big.bin", bytes.Repeat([]byte("x"), 12<<20), "", "")
	f.put("u2", "mac", "b.txt", []byte("ok"), "", "")
	f.srv.mu.Lock()
	f.srv.mode = "stall"
	f.srv.mu.Unlock()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- attachReq(f.s, "s1", "mac", `{"uploads":["u1"]}`) }()
	time.Sleep(200 * time.Millisecond)
	_, _ = f.h.term.Write([]byte("during-stall\n"))
	f.h.waitOut(t, "during-stall")
	select {
	case w := <-done:
		if w.Code != 504 || attachCode(w) != "remote-attach-timeout" {
			t.Fatalf("멈춤 %d %s", w.Code, w.Body.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("멈춘 원격에서 끝나지 않음")
	}
	f.srv.mu.Lock()
	f.srv.mode = "real"
	f.srv.mu.Unlock()
	var w *httptest.ResponseRecorder
	for i := 0; i < 50; i++ { // 보관이 앞 전송을 닫을 때까지 busy일 수 있다
		if w = attachReq(f.s, "s1", "mac", `{"uploads":["u2"]}`); attachCode(w) != "remote-attach-busy" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	attachPaths(t, w)
}

// 거부: actor·다른 사람 업로드·원격 아님·링크·폴더 밖·크기·바쁨·형식.
func TestRemoteAttachRejects(t *testing.T) {
	s := testServer()
	s.uploads = newUploads(t.TempDir())
	root := s.uploads.root
	_ = os.MkdirAll(filepath.Join(root, "g", "x"), 0o700)
	put := func(id, actor, p string, size int, group, gdir string) {
		s.uploads.done[id] = upDone{actor: actor, path: p, name: filepath.Base(p), size: size, group: group, gdir: gdir, at: time.Now()}
	}
	real := filepath.Join(root, "ok.txt")
	_ = os.WriteFile(real, []byte("ok"), 0o600)
	put("mine", "device:ph1", real, 2, "", "")
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("s"), 0o600)
	link := filepath.Join(root, "link.txt")
	_ = os.Symlink(outside, link)
	put("link", "device:ph1", link, 1, "", "")
	linkDir := filepath.Join(root, "ld")
	_ = os.Symlink(filepath.Dir(outside), linkDir)
	put("linkdir", "device:ph1", filepath.Join(linkDir, "secret"), 1, "", "")
	put("dots", "device:ph1", real, 2, "gdots", filepath.Join(root, "g", "x"))
	put("huge", "device:ph1", real, uploadMax+1, "", "")
	put("sized", "device:ph1", real, 3, "", "") // 기록과 실제 크기가 다름

	held := &heldTerm{done: make(chan struct{})}
	s.sessions["ssh"] = &Session{ID: "ssh", Agent: sshAgentKind, term: held}
	s.sessions["cl"] = &Session{ID: "cl", Agent: "claude"}

	cases := []struct{ sid, actor, body, code string }{
		{"ssh", "hook:abc", `{"uploads":["mine"]}`, "attach-forbidden"},
		{"ssh", "mcp", `{"uploads":["mine"]}`, "attach-forbidden"},
		{"ssh", "", `{"uploads":["mine"]}`, "attach-forbidden"},
		{"ssh", "device:ph2", `{"uploads":["mine"]}`, "attach-not-found"},
		{"ssh", "device:ph1", `{"uploads":["nope"]}`, "attach-not-found"},
		{"cl", "device:ph1", `{"uploads":["mine"]}`, "not-remote"},
		{"ssh", "device:ph1", `{"uploads":["link"]}`, "attach-bad-path"},
		{"ssh", "device:ph1", `{"uploads":["linkdir"]}`, "attach-bad-path"},
		{"ssh", "device:ph1", `{"groups":["gdots"]}`, "attach-bad-path"},
		{"ssh", "device:ph1", `{"uploads":["huge"]}`, "attach-too-big"},
		{"ssh", "device:ph1", `{"uploads":["sized"]}`, "attach-bad-path"},
		{"ssh", "device:ph1", `{"uploads":["dots"]}`, "attach-not-found"}, // 묶음 파일은 낱개 id로 못 고름
		{"ssh", "device:ph1", `{}`, "attach-bad-path"},
		{"ssh", "device:ph1", `not json`, "attach-bad-path"},
	}
	for _, c := range cases {
		if w := attachReq(s, c.sid, c.actor, c.body); attachCode(w) != c.code || w.Code != rattachStatus[c.code] {
			t.Errorf("%s %s %s → %d %s, 바람 %s", c.sid, c.actor, c.body, w.Code, w.Body.String(), c.code)
		}
	}
	rattachBusy.Store("ssh", true)
	if w := attachReq(s, "ssh", "device:ph1", `{"uploads":["mine"]}`); attachCode(w) != "remote-attach-busy" || w.Code != 429 {
		t.Errorf("바쁨 %d %s", w.Code, w.Body.String())
	}
	rattachBusy.Delete("ssh")
}

// 묶음 경로 조각: 다시 검사해 맞지 않으면 거부(고쳐 쓰지 않음), 앞 '-'만 '_'.
func TestRemoteAttachComponent(t *testing.T) {
	for in, want := range map[string]string{"a.go": "a.go", "-rf": "_rf", "사진": "사진"} {
		if got, ok := rattachComp(in); !ok || got != want {
			t.Errorf("%q → %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", ".", "..", ".ssh", "a b", "a;b", "$(x)", "a\x00b"} {
		if _, ok := rattachComp(bad); ok {
			t.Errorf("%q 받아들임", bad)
		}
	}
	if rattachExt("x.TAR.GZ") != ".gz" || rattachExt("x.$(id)") != "" || rattachExt("noext") != "" || rattachExt("a.toolongext") != "" {
		t.Error("확장자")
	}
}

// fakeLink: 보관 대신 조각을 받아 늦게 확인하고, 확인 안 된 조각 수의 최대를 잰다.
type fakeLink struct {
	mu      sync.Mutex
	tid     string
	buf     bytes.Buffer
	sent    int
	acked   int
	maxOut  int
	ctl     []rattachCtl
	noAck   bool
	ackStep chan struct{}
}

func (l *fakeLink) send(kind byte, p []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch kind {
	case 'u':
		var c rattachCtl
		_ = json.Unmarshal(p, &c)
		l.ctl = append(l.ctl, c)
		l.tid = c.T
		if c.End && !l.noAck {
			go func(t string) {
				time.Sleep(20 * time.Millisecond)
				b, _ := json.Marshal(rattachReply{T: t, Done: true, OK: true, Dir: "/tmp/railpunch.AbCdEfGhIj"})
				rattachDeliver(b)
			}(c.T)
		}
	case 'd':
		l.buf.Write(p[rattachIDLen:])
		l.sent++
		if out := l.sent - l.acked; out > l.maxOut {
			l.maxOut = out
		}
		if !l.noAck {
			n, t := l.sent, string(p[:rattachIDLen])
			go func() {
				time.Sleep(time.Millisecond)
				l.mu.Lock()
				l.acked = max(l.acked, n)
				l.mu.Unlock()
				b, _ := json.Marshal(rattachReply{T: t, Ack: n})
				rattachDeliver(b)
			}()
		}
	}
	return nil
}

// 창: 확인받지 않은 조각은 4개를 넘지 않고, 받은 바이트는 보낸 그대로.
func TestRemoteAttachWindow(t *testing.T) {
	l := &fakeLink{}
	src := bytes.Repeat([]byte("abcdefgh"), 3<<20/8+17)
	dir, code, err := rattachSend(l, "0123456789abcdef", bytes.NewReader(src), int64(len(src)))
	if err != nil || dir != "/tmp/railpunch.AbCdEfGhIj" || code != "" {
		t.Fatalf("%q %q %v", dir, code, err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.maxOut > rattachWindow || l.maxOut == 0 {
		t.Fatalf("확인 안 된 조각 최대 %d", l.maxOut)
	}
	if !bytes.Equal(l.buf.Bytes(), src) {
		t.Fatal("보낸 내용이 다름")
	}
	if len(l.ctl) != 2 || l.ctl[0].Size != int64(len(src)) || !l.ctl[1].End {
		t.Fatalf("제어 %+v", l.ctl)
	}
}

// 확인이 오지 않으면 창 4에서 멈추고, 진척 없음 시간이 지나면 abort를 보내고 504.
func TestRemoteAttachIdleAbort(t *testing.T) {
	old := rattachIdle
	rattachIdle = 150 * time.Millisecond
	t.Cleanup(func() { rattachIdle = old })
	l := &fakeLink{noAck: true}
	_, code, err := rattachSend(l, "0123456789abcdef", bytes.NewReader(make([]byte, 5<<20)), 5<<20)
	if err == nil || code != "remote-attach-timeout" {
		t.Fatalf("%q %v", code, err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sent != rattachWindow || !l.ctl[len(l.ctl)-1].Abort {
		t.Fatalf("보낸 조각 %d, 제어 %+v", l.sent, l.ctl)
	}
	if _, ok := rattachWait.Load("0123456789abcdef"); ok {
		t.Fatal("받는 곳이 남음")
	}
}

// 원격 폴더 답은 정해진 모양만, 원격 오류 글은 잘라서.
func TestRemoteAttachBadDirReply(t *testing.T) {
	for _, dir := range []string{"/tmp/railpunch.short", "/etc", "/tmp/railpunch.AbCdEfGhIj/../x"} {
		l := &badDirLink{dir: dir}
		if _, code, _ := rattachSend(l, "0123456789abcdef", bytes.NewReader([]byte("x")), 1); code != "remote-attach-failed" {
			t.Errorf("%q → %q", dir, code)
		}
	}
}

type badDirLink struct{ dir string }

func (l *badDirLink) send(kind byte, p []byte) error {
	if kind == 'u' {
		var c rattachCtl
		_ = json.Unmarshal(p, &c)
		if c.End {
			go func() {
				b, _ := json.Marshal(rattachReply{T: c.T, Done: true, OK: true, Dir: l.dir})
				rattachDeliver(b)
			}()
		}
	}
	return nil
}

// 보관 쪽: 'd'가 넘쳐도 읽기 루프가 기다리지 않고 그 전송을 닫는다. 다른 id·끝난 뒤 조각은 버린다.
func TestRemoteAttachHolderNeverBlocks(t *testing.T) {
	x := &holdXfer{id: "0123456789abcdef", ch: make(chan []byte, rattachQueue), stopc: make(chan struct{})}
	holdX.mu.Lock()
	holdX.x = x
	holdX.mu.Unlock()
	t.Cleanup(func() { holdX.mu.Lock(); holdX.x = nil; holdX.mu.Unlock() })
	h := &sshHolder{killed: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		for i := 0; i < 50; i++ {
			h.attachFrame('d', append([]byte(x.id), 'z'))
			h.attachFrame('d', append([]byte("fedcba9876543210"), 'z'))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("attachFrame이 기다림")
	}
	select {
	case <-x.stopc:
		if x.reason != "overflow" {
			t.Fatalf("이유 %q", x.reason)
		}
	default:
		t.Fatal("넘쳤는데 전송이 닫히지 않음")
	}
	if len(x.ch) != rattachQueue {
		t.Fatalf("채널 %d", len(x.ch))
	}
	// 끊김(finish·'k')은 진행 중 전송을 닫는다
	y := &holdXfer{id: "1111111111111111", ch: make(chan []byte, 1), stopc: make(chan struct{})}
	holdX.mu.Lock()
	holdX.x = y
	holdX.mu.Unlock()
	rattachHolderStop("ended")
	select {
	case <-y.stopc:
	default:
		t.Fatal("끊김에 닫히지 않음")
	}
}

// 보관 쪽: 연결 없으면 바로 not-connected, 두 번째 시작은 busy(읽기 루프에서 기다리지 않음).
func TestRemoteAttachHolderStartReplies(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	h := &sshHolder{client: a, killed: make(chan struct{})}
	got := make(chan rattachReply, 4)
	go func() {
		r := bufio.NewReader(b)
		for {
			k, p, err := readFrame(r)
			if err != nil {
				return
			}
			if k == 'U' {
				var m rattachReply
				_ = json.Unmarshal(p, &m)
				got <- m
			}
		}
	}()
	h.attachFrame('u', []byte(`{"t":"0123456789abcdef","size":1}`))
	if m := <-got; !m.Done || m.Err != "not-connected" {
		t.Fatalf("%+v", m)
	}
	holdX.mu.Lock()
	holdX.x = &holdXfer{id: "aaaaaaaaaaaaaaaa", ch: make(chan []byte, 1), stopc: make(chan struct{})}
	holdX.mu.Unlock()
	t.Cleanup(func() { holdX.mu.Lock(); holdX.x = nil; holdX.mu.Unlock() })
	h.attachFrame('u', []byte(`{"t":"0123456789abcdef","size":1}`))
	if m := <-got; !m.Done || m.Err != "busy" {
		t.Fatalf("%+v", m)
	}
}

// tar: 보통 파일 0600·폴더 0700만, 소유자 0, 이름은 계획 그대로.
func TestRemoteAttachTarShape(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a")
	_ = os.WriteFile(p, []byte("abc"), 0o644)
	fh, _ := os.Open(p)
	defer fh.Close()
	plan := &rattachPlan{dirs: []string{"top", "top/sub"}, items: []rattachItem{{src: p, name: "top/sub/a", size: 3}}}
	var buf bytes.Buffer
	if err := rattachTar(&buf, plan, []*os.File{fh}, time.Now()); err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(&buf)
	var names []string
	for {
		hd, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, hd.Name)
		want := int64(0o600)
		if hd.Typeflag == tar.TypeDir {
			want = 0o700
		} else if hd.Typeflag != tar.TypeReg {
			t.Fatalf("종류 %c", hd.Typeflag)
		}
		if hd.Mode != want || hd.Uid != 0 || hd.Gid != 0 || hd.Uname != "" || hd.Gname != "" || hd.Linkname != "" {
			t.Fatalf("머리 %+v", hd)
		}
	}
	if strings.Join(names, ",") != "top/,top/sub/,top/sub/a" {
		t.Fatalf("이름 %v", names)
	}
}

// 감사 검토 nit: 「-a」→「_a」가 원래 「_a」와 겹칠 수 없음을 못 박는다. 업로드 이름은 앞 '_'가 잘리고, 첨부는 '_'로 시작하는 조각을 거부한다.
func TestRemoteAttachDashNoCollision(t *testing.T) {
	for _, n := range []string{"_a", "__a.go", "._a", "_"} {
		if strings.HasPrefix(safeUploadName(n), "_") {
			t.Errorf("업로드 이름 %q → %q: 앞 '_'가 남음", n, safeUploadName(n))
		}
		if _, ok := rattachComp(n); ok {
			t.Errorf("첨부가 %q를 받아들임", n)
		}
	}
	dirs, name, err := safeRel("_src/_a.go")
	if err != nil || strings.HasPrefix(name, "_") || strings.HasPrefix(dirs[0], "_") {
		t.Errorf("묶음 업로드 경로에 앞 '_'가 남음: %v %q %v", dirs, name, err)
	}
	if got, ok := rattachComp("-a"); !ok || got != "_a" {
		t.Errorf("-a → %q %v", got, ok)
	}
}
