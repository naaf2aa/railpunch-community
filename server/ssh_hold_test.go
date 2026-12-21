//go:build !windows

package main

// SSH 원격 세션(1.3.0 ①) 끝에서 끝 시험: 같은 프로세스 안 x/crypto/ssh 시험 서버 + sshHold(보관 본체) + attachHeld(서버 쪽).

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// tSrv: 받은 요청을 모두 적는 시험 SSH 서버.
type tSrv struct {
	t        *testing.T
	addr     string
	host     ssh.Signer
	mu       sync.Mutex
	authz    map[string]bool // 허용 공개 키(Marshal 문자열)
	pwOnly   bool
	pwCalls  int
	kiCalls  int
	globals  []string
	chans    []string // 클라이언트가 연 채널 종류
	reqs     []string // 세션 채널 요청 종류
	execs    []string
	sizes    []string
	backErrs map[string]error // 서버가 거꾸로 연 채널의 결과
	ln       net.Listener
	conns    []net.Conn
	relay    bool     // 점프 호스트 흉내: direct-tcpip를 받아 중계
	noKA     bool     // keepalive에 답하지 않음(멈춘 서버 흉내)
	tcpDials []string // 받은 direct-tcpip 대상
	permit   []string // nil이 아니면 sshd permitopen 흉내: 글자 그대로 맞는 대상만, 빈 조각 = no-port-forwarding
}

func newTSrv(t *testing.T, host ssh.Signer, authz ...ssh.PublicKey) *tSrv {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &tSrv{t: t, addr: ln.Addr().String(), host: host, authz: map[string]bool{}, backErrs: map[string]error{}, ln: ln}
	for _, k := range authz {
		s.authz[string(k.Marshal())] = true
	}
	t.Cleanup(func() {
		ln.Close()
		s.mu.Lock()
		for _, c := range s.conns {
			c.Close()
		}
		s.mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns = append(s.conns, c)
			s.mu.Unlock()
			go s.serve(c)
		}
	}()
	return s
}

func (s *tSrv) port() int { _, p, _ := net.SplitHostPort(s.addr); n, _ := strconv.Atoi(p); return n }

func (s *tSrv) config() *ssh.ServerConfig {
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			s.mu.Lock()
			s.pwCalls++
			s.mu.Unlock()
			return nil, io.EOF
		},
		KeyboardInteractiveCallback: func(ssh.ConnMetadata, ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			s.mu.Lock()
			s.kiCalls++
			s.mu.Unlock()
			return nil, io.EOF
		},
	}
	s.mu.Lock()
	pwOnly := s.pwOnly
	s.mu.Unlock()
	if !pwOnly {
		cfg.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			s.mu.Lock()
			ok := s.authz[string(k.Marshal())]
			s.mu.Unlock()
			if ok {
				return &ssh.Permissions{}, nil
			}
			return nil, io.EOF
		}
	}
	cfg.AddHostKey(s.host)
	return cfg
}

func (s *tSrv) serve(c net.Conn) {
	sc, chans, greqs, err := ssh.NewServerConn(c, s.config())
	if err != nil {
		return
	}
	go func() {
		for r := range greqs {
			s.mu.Lock()
			if r.Type == "keepalive@openssh.com" && s.noKA {
				s.mu.Unlock()
				continue // 답하지 않는다
			}
			if r.Type != "keepalive@openssh.com" {
				s.globals = append(s.globals, r.Type)
			}
			s.mu.Unlock()
			if r.WantReply {
				_ = r.Reply(false, nil)
			}
		}
	}()
	for nc := range chans {
		s.mu.Lock()
		s.chans = append(s.chans, nc.ChannelType())
		s.mu.Unlock()
		s.mu.Lock()
		relay := s.relay
		s.mu.Unlock()
		if relay && nc.ChannelType() == "direct-tcpip" {
			go s.relayTCP(sc, nc)
			continue
		}
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		ch, reqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go s.session(sc, ch, reqs)
	}
}

// relayTCP: direct-tcpip(RFC 4254 7.2) 하나를 대상에 잇는다. 그 김에 서버 쪽 채널 열기가 거부되는지 본다.
func (s *tSrv) relayTCP(sc *ssh.ServerConn, nc ssh.NewChannel) {
	var p struct {
		Host     string
		Port     uint32
		OrigHost string
		OrigPort uint32
	}
	if err := ssh.Unmarshal(nc.ExtraData(), &p); err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, "bad")
		return
	}
	addr := net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port)))
	s.mu.Lock()
	s.tcpDials = append(s.tcpDials, addr)
	permit := s.permit
	s.mu.Unlock()
	if permit != nil && !slices.Contains(permit, addr) {
		_ = nc.Reject(ssh.Prohibited, "open failed") // OpenSSH와 같은 거절
		return
	}
	c, err := net.Dial("tcp", addr)
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		c.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	for _, kind := range []string{"auth-agent@openssh.com", "x11", "forwarded-tcpip"} {
		bc, _, err := sc.OpenChannel(kind, nil)
		if bc != nil {
			bc.Close()
		}
		s.mu.Lock()
		s.backErrs[kind] = err
		s.mu.Unlock()
	}
	go func() { _, _ = io.Copy(ch, c); ch.CloseWrite() }()
	_, _ = io.Copy(c, ch)
	c.Close()
}

func (s *tSrv) session(sc *ssh.ServerConn, ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for r := range reqs {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.Type)
		s.mu.Unlock()
		switch r.Type {
		case "pty-req":
			_ = r.Reply(true, nil)
		case "window-change":
			if len(r.Payload) >= 8 {
				s.mu.Lock()
				s.sizes = append(s.sizes, fmt.Sprintf("%dx%d", binary.BigEndian.Uint32(r.Payload), binary.BigEndian.Uint32(r.Payload[4:])))
				s.mu.Unlock()
			}
		case "shell", "exec":
			cmd := ""
			if r.Type == "exec" && len(r.Payload) >= 4 {
				cmd = string(r.Payload[4:])
			}
			s.mu.Lock()
			s.execs = append(s.execs, cmd)
			s.mu.Unlock()
			_ = r.Reply(true, nil)
			// 서버가 거꾸로 채널을 열어 본다: 클라이언트가 포워딩을 받지 않았으니 모두 거절돼야 한다
			for _, kind := range []string{"auth-agent@openssh.com", "x11", "forwarded-tcpip"} {
				c, _, err := sc.OpenChannel(kind, nil)
				if c != nil {
					c.Close()
				}
				s.mu.Lock()
				s.backErrs[kind] = err
				s.mu.Unlock()
			}
			_, _ = ch.Write([]byte("READY\r\n"))
			go func() {
				b := make([]byte, 1024)
				var acc []byte
				for {
					n, err := ch.Read(b)
					acc = append(acc, b[:n]...)
					if bytes.Contains(acc, []byte("bye")) {
						_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{7}))
						ch.Close()
						return
					}
					if bytes.Contains(acc, []byte("drop")) {
						sc.Close() // 끊김(종료 코드 없이)
						return
					}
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

func (s *tSrv) snap() (reqs, globals, chans, execs, sizes []string, back map[string]error, pw, ki int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := map[string]error{}
	for k, v := range s.backErrs {
		b[k] = v
	}
	return append([]string(nil), s.reqs...), append([]string(nil), s.globals...), append([]string(nil), s.chans...), append([]string(nil), s.execs...), append([]string(nil), s.sizes...), b, s.pwCalls, s.kiCalls
}

// 보관을 같은 프로세스에서 띄우고 서버 쪽으로 붙는다.
type tHold struct {
	term *heldTerm
	out  *bytes.Buffer
	mu   *sync.Mutex
	code chan int
}

func shortSockDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "rpssh")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(d, 0o700)
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func startHold(t *testing.T, sp sshSpec, mac ssh.Signer, agentSock string) *tHold {
	t.Helper()
	sock := filepath.Join(shortSockDir(t), "h.sock")
	mk := func() (ssh.Signer, error) {
		if mac == nil {
			return nil, errSSHKeyNone
		}
		return mac, nil
	}
	go sshHold(sock, sp, 80, 24, mk, agentSock)
	var term Terminal
	var err error
	for i := 0; i < 200; i++ {
		if term, err = attachHeld(sock); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	h := &tHold{term: term.(*heldTerm), out: &bytes.Buffer{}, mu: &sync.Mutex{}, code: make(chan int, 1)}
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := h.term.Read(b)
			h.mu.Lock()
			h.out.Write(b[:n])
			h.mu.Unlock()
			if err != nil {
				h.code <- h.term.Wait()
				return
			}
		}
	}()
	t.Cleanup(func() { h.term.Kill(); h.term.Close() })
	return h
}

func (h *tHold) waitOut(t *testing.T, sub string) {
	t.Helper()
	for i := 0; i < 500; i++ {
		h.mu.Lock()
		ok := strings.Contains(h.out.String(), sub)
		h.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	t.Fatalf("출력에 %q가 없음:\n%s", sub, h.out.String())
}

func (h *tHold) waitCode(t *testing.T) int {
	t.Helper()
	select {
	case c := <-h.code:
		return c
	case <-time.After(10 * time.Second):
		t.Fatal("끝나지 않음")
	}
	return 0
}

func resetPend(t *testing.T) {
	sshPend.mu.Lock()
	sshPend.m = map[string]*sshPendEntry{}
	sshPend.mu.Unlock()
	t.Cleanup(func() {
		sshPend.mu.Lock()
		sshPend.m = map[string]*sshPendEntry{}
		sshPend.mu.Unlock()
	})
}

func waitPend(t *testing.T, kind string) sshPendView {
	t.Helper()
	for i := 0; i < 500; i++ {
		for _, v := range sshPend.list() {
			if v.Kind == kind {
				return v
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("대기 %s 없음", kind)
	return sshPendView{}
}

func tSpec(t *testing.T, srv *tSrv, auth string) sshSpec {
	host, _, _ := net.SplitHostPort(srv.addr)
	st := t.TempDir()
	return sshSpec{Remote: "rm1", Host: host, Port: srv.port(), User: "qa", Auth: auth, State: st}
}

// 처음 보는 키 → 대기 → 틀린 지문 거부 → 맞는 지문 승인 → 접속. 요청 종류·포워딩·환경·비밀번호·크기·종료 코드까지.
func TestSSHFirstKeyApproveAndSession(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)
	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey, mac.PublicKey())
	sp := tSpec(t, srv, "railpunch")
	sp.Dir, sp.Cmd = "/srv/it's here", "echo hi"
	h := startHold(t, sp, mac, "")

	v := waitPend(t, "new")
	if v.FP != ssh.FingerprintSHA256(hostKey.PublicKey()) || len(v.Remotes) != 1 || v.Remotes[0] != "rm1" {
		t.Fatalf("대기 %+v", v)
	}
	h.waitOut(t, "처음 보는 호스트 키")
	_, _ = h.term.Write([]byte("early-input\n")) // 승인 전 입력: 모았다가 셸이 열리면 쓴다
	_, _ = h.term.Write(bytes.Repeat([]byte("x"), 5000))
	if _, err := sshPend.approve(sp.State, sp.Host, sp.Port, "SHA256:틀림"); err != errPendFP {
		t.Fatalf("틀린 지문 승인: %v", err)
	}
	ids, err := sshPend.approve(sp.State, sp.Host, sp.Port, v.FP)
	if err != nil || len(ids) != 1 || ids[0] != "rm1" {
		t.Fatalf("승인 %v %v", ids, err)
	}
	h.waitOut(t, "READY")
	h.waitOut(t, "early-input")
	h.mu.Lock()
	if n := strings.Count(h.out.String(), "x"); n > 4<<10 {
		h.mu.Unlock()
		t.Fatalf("접속 전 입력이 4KiB를 넘어 들어감: %d", n)
	}
	h.mu.Unlock()
	_ = h.term.Resize(132, 40)
	_, _ = h.term.Write([]byte("ping\n"))
	h.waitOut(t, "ping")
	_, _ = h.term.Write([]byte("bye\n"))
	if c := h.waitCode(t); c != 7 {
		t.Fatalf("종료 코드 %d", c)
	}
	if h.term.EndReason() != "" {
		t.Fatalf("정상 끝인데 이유 %q", h.term.EndReason())
	}
	reqs, globals, chans, execs, sizes, back, pw, ki := srv.snap()
	for _, r := range reqs {
		if r != "pty-req" && r != "exec" && r != "shell" && r != "window-change" {
			t.Fatalf("보내면 안 되는 요청 %q (전체 %v)", r, reqs)
		}
	}
	if len(globals) != 0 || pw != 0 || ki != 0 {
		t.Fatalf("전역 요청 %v, 비밀번호 %d, 키보드 대화 %d", globals, pw, ki)
	}
	for _, c := range chans {
		if c != "session" {
			t.Fatalf("세션 밖 채널 %q", c)
		}
	}
	if want := `cd -- '/srv/it'\''s here' && echo hi`; len(execs) != 1 || execs[0] != want {
		t.Fatalf("원격 명령 %q, 바람 %q", execs, want)
	}
	if len(sizes) == 0 || sizes[len(sizes)-1] != "132x40" {
		t.Fatalf("크기 %v", sizes)
	}
	for _, k := range []string{"auth-agent@openssh.com", "x11", "forwarded-tcpip"} {
		if back[k] == nil {
			t.Fatalf("서버가 연 %s 채널이 받아들여짐", k)
		}
	}
	// 승인된 키가 파일에, 권한 0600·폴더 0700
	if fi, err := os.Stat(knownHostsPath(sp.State)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("known_hosts 권한 %v %v", fi, err)
	}
	if fi, _ := os.Stat(sshDir(sp.State)); fi.Mode().Perm() != 0o700 {
		t.Fatalf("폴더 권한 %v", fi.Mode())
	}
	if len(sshPend.list()) != 0 {
		t.Fatal("승인 뒤에도 대기가 남음")
	}
}

// 승인된 키로 바로 접속, 끊기면 remote-lost.
func TestSSHKnownKeyAndRemoteLost(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)
	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey, mac.PublicKey())
	sp := tSpec(t, srv, "")
	sp.Auth = "railpunch"
	tApprove(t, &sp, hostKey.PublicKey())
	h := startHold(t, sp, mac, "")
	h.waitOut(t, "READY")
	_, _, _, execs, _, _, _, _ := srv.snap()
	if len(execs) != 1 || execs[0] != "" {
		t.Fatalf("명령이 없으면 shell이어야 함: %q", execs)
	}
	_, _ = h.term.Write([]byte("drop\n"))
	h.waitCode(t)
	if h.term.EndReason() != "remote-lost" {
		t.Fatalf("끝 이유 %q", h.term.EndReason())
	}
	h.waitOut(t, "원격 연결이 끊겼습니다")
}

// 바뀐 키는 막고, 승인할 수 없다. 옛 키를 지운 뒤에만 「처음」으로.
func TestSSHChangedKeyBlocked(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)
	hostKey, oldKey := newSigner(t), newSigner(t)
	srv := newTSrv(t, hostKey, mac.PublicKey())
	sp := tSpec(t, srv, "railpunch")
	if _, err := knownHostAdd(sp.State, sp.Host, sp.Port, oldKey.PublicKey()); err != nil {
		t.Fatal(err)
	}
	h := startHold(t, sp, mac, "")
	v := waitPend(t, "changed")
	if v.Old != ssh.FingerprintSHA256(oldKey.PublicKey()) || v.FP != ssh.FingerprintSHA256(hostKey.PublicKey()) {
		t.Fatalf("바뀜 %+v", v)
	}
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "hostkey-changed" {
		t.Fatalf("코드 %d 이유 %q", c, h.term.EndReason())
	}
	if _, err := sshPend.approve(sp.State, sp.Host, sp.Port, v.FP); err != errPendChanged {
		t.Fatalf("바뀐 키가 승인됨: %v", err)
	}
	if _, _, _, execs, _, _, _, _ := srv.snap(); len(execs) != 0 {
		t.Fatal("막았는데 명령이 갔다")
	}
	// 승인 경로로 바로 덧씌울 수도 없다
	if _, err := knownHostAdd(sp.State, sp.Host, sp.Port, hostKey.PublicKey()); err != errHostKeyExists {
		t.Fatalf("옛 키 위에 덧씀: %v", err)
	}
	setSSHState(sp.State)
	if err := sshForgetHostKey(sp.Host, sp.Port, ""); err != nil {
		t.Fatal(err)
	}
	if k, _ := knownHostKey(sp.State, sp.Host, sp.Port); k != nil {
		t.Fatal("지운 뒤에도 키가 남음")
	}
}

// ②가 서명한 지문과 다르면(파일에 키가 없어도) 막는다.
func TestSSHSignedFPMismatchBlocked(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)
	srv := newTSrv(t, newSigner(t), mac.PublicKey())
	sp := tSpec(t, srv, "railpunch")
	sp.FP = ssh.FingerprintSHA256(newSigner(t).PublicKey())
	h := startHold(t, sp, mac, "")
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "hostkey-changed" {
		t.Fatalf("코드 %d 이유 %q", c, h.term.EndReason())
	}
}

// 승인 없이 시간이 지나면 끝(hostkey-wait), 대기는 남아 나중에 승인할 수 있다.
func TestSSHApproveTimeout(t *testing.T) {
	resetPend(t)
	old := sshApproveWait
	sshApproveWait = 200 * time.Millisecond
	defer func() { sshApproveWait = old }()
	mac := newSigner(t)
	srv := newTSrv(t, newSigner(t), mac.PublicKey())
	sp := tSpec(t, srv, "railpunch")
	h := startHold(t, sp, mac, "")
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "hostkey-wait" {
		t.Fatalf("코드 %d 이유 %q", c, h.term.EndReason())
	}
	v := waitPend(t, "new")
	if _, err := sshPend.approve(sp.State, sp.Host, sp.Port, v.FP); err != nil {
		t.Fatalf("시간이 지난 뒤 승인: %v", err)
	}
}

// 비밀번호만 받는 서버: 붙지 못하고, 비밀번호·키보드 대화 콜백은 한 번도 불리지 않는다.
func TestSSHNoPasswordAuth(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)
	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey)
	srv.mu.Lock()
	srv.pwOnly = true
	srv.mu.Unlock()
	sp := tSpec(t, srv, "railpunch")
	tApprove(t, &sp, hostKey.PublicKey())
	h := startHold(t, sp, mac, "")
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "connect-failed" {
		t.Fatalf("코드 %d 이유 %q", c, h.term.EndReason())
	}
	if _, _, _, _, _, _, pw, ki := srv.snap(); pw != 0 || ki != 0 {
		t.Fatalf("비밀번호 %d 키보드 대화 %d", pw, ki)
	}
}

// ssh-agent는 원격지가 agent·both일 때만. ~/.ssh에 허용된 키가 있어도 읽지 않는다.
func TestSSHAgentOnlyWhenChosenAndNoDotSSH(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)    // 서버가 허용하지 않는 Mac 키
	agentK := newSigner(t) // 에이전트 키
	_, filePriv, _ := ed25519.GenerateKey(rand.Reader)
	fileSigner, _ := ssh.NewSignerFromKey(filePriv)
	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey, agentK.PublicKey(), fileSigner.PublicKey())

	// 미끼: HOME/.ssh/id_ed25519(서버가 허용하는 키)
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	blk, err := ssh.MarshalPrivateKey(filePriv, "bait")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(home, ".ssh", "id_ed25519"), pem.EncodeToMemory(blk), 0o600)
	t.Setenv("HOME", home)

	// 시험 agent
	kr := agent.NewKeyring()
	_, ak, _ := ed25519.GenerateKey(rand.Reader)
	agentK, _ = ssh.NewSignerFromKey(ak)
	srv.mu.Lock()
	srv.authz = map[string]bool{string(agentK.PublicKey().Marshal()): true, string(fileSigner.PublicKey().Marshal()): true}
	srv.mu.Unlock()
	if err := kr.Add(agent.AddedKey{PrivateKey: ak, Comment: "agent-key"}); err != nil {
		t.Fatal(err)
	}
	asock := filepath.Join(shortSockDir(t), "a.sock")
	aln, err := net.Listen("unix", asock)
	if err != nil {
		t.Fatal(err)
	}
	defer aln.Close()
	go func() {
		for {
			c, err := aln.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(kr, c)
		}
	}()

	// railpunch: Mac 키만 → 실패(agent 소켓이 있어도, ~/.ssh가 있어도 쓰지 않음)
	sp := tSpec(t, srv, "railpunch")
	tApprove(t, &sp, hostKey.PublicKey())
	h := startHold(t, sp, mac, asock)
	if c := h.waitCode(t); c != 255 {
		t.Fatalf("railpunch 방식이 Mac 키 밖으로 붙음: %d", c)
	}
	// agent: 붙음
	sp.Auth = "agent"
	h = startHold(t, sp, mac, asock)
	h.waitOut(t, "READY")
	// both: Mac 키 실패 뒤 agent로
	sp.Auth = "both"
	h = startHold(t, sp, mac, asock)
	h.waitOut(t, "READY")
}

func TestSSHHolderEnvAndSpecLine(t *testing.T) {
	base := []string{"PATH=/bin", "HOME=/h", "LANG=ko", "SSH_AUTH_SOCK=/a", "HATCH_HOOK_TOKEN=x", "RAILPUNCH_HOOK_TOKEN=y", "RAILPUNCH_ADDR=z", "TERM=xterm", "PATH=/evil"}
	got := strings.Join(sshHolderEnv(base, "railpunch"), " ")
	if got != "PATH=/bin HOME=/h LANG=ko" {
		t.Fatalf("railpunch 환경 %q", got)
	}
	got = strings.Join(sshHolderEnv(base, "agent"), " ")
	if got != "PATH=/bin HOME=/h LANG=ko SSH_AUTH_SOCK=/a" {
		t.Fatalf("agent 환경 %q", got)
	}
	// 표준 입력: 첫 줄만 읽고 뒤 바이트는 남긴다
	r := bytes.NewReader([]byte(`{"remote":"r","host":"h","port":22,"user":"u","auth":"agent","state":"/s"}` + "\nNEXT"))
	sp, err := readSpecLine(r)
	if err != nil || sp.Host != "h" || sp.Auth != "agent" {
		t.Fatalf("%+v %v", sp, err)
	}
	rest, _ := io.ReadAll(r)
	if string(rest) != "NEXT" {
		t.Fatalf("줄 뒤를 삼킴: %q", rest)
	}
	if _, err := readSpecLine(strings.NewReader(`{"host":"h","evil":1}` + "\n")); err == nil {
		t.Fatal("모르는 칸을 받음")
	}
}

func TestSSHTargetCheckAndCommand(t *testing.T) {
	ok := RemoteTarget{ID: "r", Host: "air.local", Port: 22, User: "qa"}
	if sp, err := sshCheckTarget(ok); err != nil || sp.Auth != "railpunch" {
		t.Fatalf("%+v %v", sp, err)
	}
	for _, bad := range []RemoteTarget{
		{Host: "a", Port: 22, User: "u", Dir: "x\ny"},
		{Host: "a", Port: 22, User: "u", Cmd: "ls\r"},
		{Host: "a", Port: 22, User: "u", Cmd: "ls\x1b[2J"},
		{Host: "-oProxyCommand=x", Port: 22, User: "u"},
		{Host: "a", Port: 0, User: "u"},
		{Host: "a", Port: 22, User: ""},
		{Host: "a", Port: 22, User: "u", Auth: "password"},
	} {
		if _, err := sshCheckTarget(bad); err == nil {
			t.Fatalf("받으면 안 됨: %+v", bad)
		}
	}
	cases := map[[2]string]string{
		{"", ""}:          "",
		{"", "claude"}:    "claude",
		{"/a b", ""}:      `cd -- '/a b' && exec "${SHELL:-/bin/sh}" -l`,
		{"it's", "codex"}: `cd -- 'it'\''s' && codex`,
		{"'$(rm)'", "x"}:  `cd -- ''\''$(rm)'\''' && x`,
	}
	for in, want := range cases {
		if got := sshRemoteCommand(in[0], in[1]); got != want {
			t.Fatalf("%q → %q, 바람 %q", in, got, want)
		}
	}
	// 승인된 키 종류로 좁힘
	ed := newSigner(t).PublicKey()
	if a := sshAlgosFor(ed); len(a) != 1 || a[0] != ssh.KeyAlgoED25519 {
		t.Fatalf("%v", a)
	}
	for _, a := range sshAlgosFor(nil) {
		if a == ssh.KeyAlgoRSA || a == ssh.KeyAlgoDSA {
			t.Fatalf("SHA-1 RSA·DSA가 들어 있음: %v", a)
		}
	}
}

// 같은 주소 대기: 같은 지문은 합치고, 다른 지문이면 둘 다 막는다.
func TestSSHPendingMergeAndConflict(t *testing.T) {
	resetPend(t)
	st := t.TempDir()
	k1, k2 := newSigner(t).PublicKey(), newSigner(t).PublicKey()
	ev := func(remote string, k ssh.PublicKey) sshHostKeyEvent {
		return sshHostKeyEvent{Remote: remote, Host: "h", Port: 2222, Type: k.Type(), FP: ssh.FingerprintSHA256(k), Key: sshPubString(k), Kind: "new"}
	}
	sshPend.note(nil, ev("a", k1))
	sshPend.note(nil, ev("b", k1))
	l := sshPend.list()
	if len(l) != 1 || len(l[0].Remotes) != 2 || len(l[0].Conflict) != 0 {
		t.Fatalf("합치기 %+v", l)
	}
	sshPend.note(nil, ev("c", k2))
	l = sshPend.list()
	if len(l) != 1 || len(l[0].Conflict) != 2 {
		t.Fatalf("충돌 %+v", l)
	}
	for _, k := range []ssh.PublicKey{k1, k2} {
		if _, err := sshPend.approve(st, "h", 2222, ssh.FingerprintSHA256(k)); err != errPendConflict {
			t.Fatalf("충돌인데 승인: %v", err)
		}
	}
	// 지문과 맞지 않는 공개 키를 실은 알림은 버린다
	resetPend(t)
	bad := ev("a", k1)
	bad.Key = sshPubString(k2)
	sshPend.note(nil, bad)
	if len(sshPend.list()) != 0 {
		t.Fatal("지문과 키가 다른 알림을 받음")
	}
}

// Mac 키: 키체인(바꿔 끼운 메모리)에 씨앗, 줄 모양, 다시 만들기.
func TestSSHMacKeyLine(t *testing.T) {
	mem := map[string][]byte{}
	oldG, oldP, oldH, oldN := kcGet, kcPut, sshHostnameFn, sshNow
	defer func() { kcGet, kcPut, sshHostnameFn, sshNow = oldG, oldP, oldH, oldN }()
	kcGet = func(svc, acct string) ([]byte, error) {
		if b, ok := mem[svc+"/"+acct]; ok {
			return b, nil
		}
		return nil, errKCNotFound
	}
	kcPut = func(svc, acct, _ string, d []byte) error { mem[svc+"/"+acct] = append([]byte(nil), d...); return nil }
	sshHostnameFn = func() (string, error) { return "DG's MacBook Pro.local", nil }
	sshNow = func() time.Time { return time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local) }
	st := t.TempDir()
	k, err := sshEnsureKey(st)
	if err != nil {
		t.Fatal(err)
	}
	pk, comment, opts, _, err := ssh.ParseAuthorizedKey([]byte(k.line()))
	if err != nil || pk.Type() != ssh.KeyAlgoED25519 || comment != "railpunch@DG-s-MacBook-Pro-20261210" {
		t.Fatalf("줄 %q: %v %q", k.line(), err, comment)
	}
	if strings.Join(opts, ",") != "no-agent-forwarding,no-port-forwarding,no-X11-forwarding" {
		t.Fatalf("옵션 %v", opts)
	}
	if len(mem[kcSSHService+"/"+kcSSHAccount]) != ed25519.SeedSize {
		t.Fatal("키체인에 씨앗이 없음")
	}
	b, _ := os.ReadFile(sshKeyInfoPath(st))
	if bytes.Contains(b, mem[kcSSHService+"/"+kcSSHAccount]) || strings.Contains(string(b), "PRIVATE") {
		t.Fatal("공개 정보 파일에 개인 키")
	}
	s, _ := sshMacSigner()
	if string(s.PublicKey().Marshal()) != string(pk.Marshal()) {
		t.Fatal("서명자와 공개 키가 다름")
	}
	k2, _ := sshEnsureKey(st)
	if k2.Public != k.Public {
		t.Fatal("두 번째 부름에 키가 바뀜")
	}
	nk, old, err := sshRegenKey(st)
	if err != nil || old == nil || old.Public != k.Public || nk.Public == k.Public {
		t.Fatalf("다시 만들기 %v %+v", err, old)
	}
}

// API는 Mac 화면만. 휴대폰(WebRTC 채널)은 403.
func TestSSHAPIMacOnly(t *testing.T) {
	s := testServer()
	s.state = t.TempDir()
	for _, rt := range s.sshRoutes() {
		parts := strings.SplitN(rt.Pattern, " ", 2)
		r := httptest.NewRequest(parts[0], parts[1], strings.NewReader(`{"host":"h","port":22,"fp":"SHA256:x"}`))
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "phone1"))
		w := httptest.NewRecorder()
		rt.H(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("휴대폰이 %s에 %d", rt.Pattern, w.Code)
		}
	}
}

// 원격 세션은 「알아서」 reuse 후보가 아니다(상태가 늘 비어 있음).
func TestSSHSessionNotReuseCandidate(t *testing.T) {
	if isAgentKind(sshAgentKind) {
		t.Fatal("ssh가 에이전트 종류로 잡힘")
	}
}

// endReason은 SSH 보관만: 일반 보관(hold)·가짜 터미널 세션은 비어 있다. resume 뒤에도 remote·endReason이 남는다.
func TestSSHEndReasonAndResume(t *testing.T) {
	sess := &Session{ID: "D-01", Agent: "zsh", subs: map[chan struct{}]struct{}{}}
	ft := &fakeEndTerm{done: make(chan struct{})}
	sess.term = ft
	close(ft.done)
	sess.pump()
	if sess.EndReason != "" {
		t.Fatalf("셸 세션 endReason %q", sess.EndReason)
	}
	rec := sessRec{ID: "D-02", Agent: "ssh", Exited: true, Remote: "rm1", EndReason: "remote-lost"}
	r := resumeSession(rec)
	if r.Remote != "rm1" || r.EndReason != "remote-lost" {
		t.Fatalf("resume %+v", r)
	}
	s := testServer()
	s.sessions["D-02"] = r
	recs := s.records()
	if len(recs) != 1 || recs[0].Remote != "rm1" || recs[0].EndReason != "remote-lost" {
		t.Fatalf("records %+v", recs)
	}
}

type fakeEndTerm struct{ done chan struct{} }

func (f *fakeEndTerm) Read([]byte) (int, error)    { <-f.done; return 0, io.EOF }
func (f *fakeEndTerm) Write(p []byte) (int, error) { return len(p), nil }
func (f *fakeEndTerm) Close() error                { return nil }
func (f *fakeEndTerm) Resize(uint16, uint16) error { return nil }
func (f *fakeEndTerm) Wait() int                   { return 0 }
func (f *fakeEndTerm) Kill()                       {}

// 다른 세션은 원격 SSH 세션에 railpunch_send를 할 수 없다(받은 글이 곧 원격 명령이 된다).
func TestSSHSendRefused(t *testing.T) {
	s := testServer()
	me := &Session{ID: "D-01", Agent: "claude", Meta: json.RawMessage(`{"id":"D-01"}`), subs: map[chan struct{}]struct{}{}}
	rm := &Session{ID: "D-02", Agent: sshAgentKind, Remote: "rm1", Meta: json.RawMessage(`{"id":"D-02"}`), subs: map[chan struct{}]struct{}{}}
	s.sessions["D-01"], s.sessions["D-02"] = me, rm
	msg, isErr := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"D-02","message":"rm -rf ~"}`))
	if !isErr || !strings.Contains(msg, "보낼 수 없습니다") || len(rm.snapshot().Pending) != 0 {
		t.Fatalf("원격 세션에 send가 걸림: %q %v", msg, isErr)
	}
}

// 시스템 ssh를 실행하지 않고, ~/.ssh를 열지 않으며, 원격에 환경 변수·포워딩을 요청하는 코드가 없다(소스 검사).
func TestSSHSourceRules(t *testing.T) {
	files, _ := filepath.Glob("ssh*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, bad := range []string{`exec.Command("ssh"`, `"/usr/bin/ssh"`, `".ssh"`, "Setenv(", "RequestAgentForwarding", "ForwardToAgent", "ForwardToRemoteAgent", "client.Listen", "client.Dial(", "x11-req", "PasswordCallback", "ssh.Password(", "KeyboardInteractive(", "InsecureIgnoreHostKey"} {
			if strings.Contains(src, bad) {
				t.Errorf("%s에 %q", f, bad)
			}
		}
	}
}

// 다시 붙을 때 보관이 처음 보내는 옛 출력('o' 첫 조각)은 재생분으로 표시된다(원격 상태가 옛 질의에 답하지 않게).
func TestHeldTermReplayFlag(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	ht := &heldTerm{c: b, r: bufio.NewReaderSize(b, 64*1024), done: make(chan struct{})}
	go func() {
		_ = writeFrame(a, 'o', []byte("OLD-OUTPUT-0123456789"))
		_ = writeFrame(a, 'o', []byte("live"))
	}()
	p := make([]byte, 8)
	var replay, live []byte
	for len(replay)+len(live) < len("OLD-OUTPUT-0123456789")+4 {
		n, err := ht.Read(p)
		if err != nil {
			t.Fatal(err)
		}
		if ht.LastReadReplay() {
			replay = append(replay, p[:n]...)
		} else {
			live = append(live, p[:n]...)
		}
	}
	if string(replay) != "OLD-OUTPUT-0123456789" || string(live) != "live" {
		t.Fatalf("재생분 %q, 살아 있는 출력 %q", replay, live)
	}
}
