//go:build !windows

package main

// SSH 보관 프로세스(1.3.0 ①): hatch-server hold-ssh <소켓> <cols> <rows>
//   - 대상은 표준 입력 첫 줄(JSON)로 받고 표준 입력을 닫는다(명령줄에 주소·명령이 보이지 않게).
//   - 서버와의 소켓 조각은 hold와 같다('i' 'r' 'k' / 'o' 'x'). 더한 것: 보관 → 서버 'h'(호스트 키 대기·바뀜, JSON),
//     서버 → 보관 'a'(Mac 화면이 승인함 — 보관은 known_hosts를 다시 읽어 정확히 그 키일 때만 이어 간다).
//   - 환경은 서버가 걸러 준다(PATH·HOME·LANG, agent 원격지만 SSH_AUTH_SOCK). 원격에 Setenv는 하지 않는다.

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

func init() {
	heldHostKeyHook = func(t *heldTerm, b []byte) {
		var ev sshHostKeyEvent
		if json.Unmarshal(b, &ev) == nil {
			sshPend.note(t, ev)
		}
	}
	heldGoneHook = func(t *heldTerm) { sshPend.forget(t) }
}

// approveHostKey: Mac 화면 승인을 보관 프로세스에 알린다(sshWaiter).
func (t *heldTerm) approveHostKey() { _ = t.send('a', nil) }

const sshEarlyMax = 4 << 10

func runSSHHolder(a []string) {
	if len(a) < 3 {
		fmt.Fprintln(os.Stderr, "사용법: hold-ssh <소켓> <cols> <rows> (대상은 표준 입력 한 줄)")
		os.Exit(2)
	}
	sp, err := readSpecLine(os.Stdin)
	_ = os.Stdin.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, "대상을 읽지 못함:", err)
		os.Exit(2)
	}
	cols, _ := strconv.Atoi(a[1])
	rows, _ := strconv.Atoi(a[2])
	os.Exit(sshHold(a[0], sp, cols, rows, sshMacSigner, sshAgentSock()))
}

// sshHold: 보관 본체(시험에서 같은 프로세스로 부른다). 돌려주는 값은 프로세스 종료 코드.
func sshHold(sock string, sp sshSpec, cols, rows int, macKey func() (ssh.Signer, error), agentSock string) int {
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = os.Chmod(sock, 0o600)
	h := &sshHolder{sp: sp, cols: cols, rows: rows, approve: make(chan struct{}, 1), killed: make(chan struct{}), quit: make(chan struct{}), first: make(chan struct{})}
	go h.run(macKey, agentSock)
	go func() { <-h.quit; ln.Close() }()
	for {
		conn, err := ln.Accept()
		if err != nil {
			break
		}
		h.attach(conn)
	}
	_ = os.Remove(sock)
	return 0
}

type sshHolder struct {
	sp      sshSpec
	mu      sync.Mutex
	buf     []byte
	client  net.Conn
	exited  bool
	code    int
	reason  string // 끝 이유('e' 조각): remote-lost | hostkey-wait | hostkey-changed | connect-failed | jump-forward-denied, 원격이 스스로 끝나면 빈 값
	lastH   []byte // 아직 풀리지 않은 'h'(다시 붙은 서버에 다시 보낸다). 바뀐 키는 끝난 뒤에도 남긴다
	early   []byte // 접속 전에 온 입력(최대 sshEarlyMax). 셸이 열리면 한 번에 쓰고, 접속하지 못하면 버린다
	result  []byte // 접속 결과('c' 조각, sshResultFrame). 다시 붙은 서버에 다시 보낸다(시각이 들어 있어 두 번 받아도 같다)
	failKnd string // 접속 실패 갈래(sshFailKinds), 끝날 때 'c'로 보낸다. 비면 끝 이유에서 정한다
	first   chan struct{}
	fonce   sync.Once
	conn    *sshConn
	cols    int
	rows    int
	approve chan struct{}
	killed  chan struct{}
	kill    sync.Once
	quit    chan struct{}
	qonce   sync.Once
}

// resultLocked: 접속 결과를 한 번만 정해 서버에 알린다('c' 조각, mu를 잡은 채로).
func (h *sshHolder) resultLocked(kind string) {
	if h.result != nil {
		return
	}
	h.result = sshResultFrame(kind, time.Now())
	h.sendLocked('c', h.result)
}

// sendLocked: mu를 잡은 채로.
func (h *sshHolder) sendLocked(kind byte, p []byte) {
	if h.client == nil {
		return
	}
	_ = h.client.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if writeFrame(h.client, kind, p) != nil {
		h.client.Close()
		h.client = nil
	}
}

func (h *sshHolder) outLocked(p []byte) {
	h.buf = append(h.buf, p...)
	if over := len(h.buf) - scrollbackBytes; over > 0 {
		h.buf = append([]byte(nil), h.buf[over:]...)
	}
	h.sendLocked('o', p)
}

func (h *sshHolder) say(format string, args ...any) {
	h.mu.Lock()
	h.outLocked([]byte("\r\n\x1b[2m[Railpunch SSH] " + fmt.Sprintf(format, args...) + "\x1b[0m\r\n"))
	h.mu.Unlock()
}

func (h *sshHolder) exitFrame() []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, uint32(int32(h.code)))
	return b
}

func (h *sshHolder) finish(code int, reason string) {
	rattachHolderStop("ended") // 진행 중인 원격 첨부도 닫는다(③, 원격 끊김은 여기만 지나감)
	h.mu.Lock()
	h.exited, h.code, h.reason, h.early = true, code, reason, nil
	if reason != "hostkey-changed" {
		h.lastH = nil
	}
	if h.result == nil && reason != "" && !h.wasKilled() { // 접속하기 전에 끝남: 실패 갈래(사람이 끝낸 것은 적지 않는다 — 승인·Touch ID 차례 기다리다 [끝내기]도, 검토 nit)
		k := h.failKnd
		if k == "" {
			k = sshFailKindOf(reason)
		}
		h.resultLocked(k)
	}
	if reason != "" {
		h.sendLocked('e', []byte(reason))
	}
	h.sendLocked('x', h.exitFrame())
	h.mu.Unlock()
	time.AfterFunc(holdLinger, h.stop)
}

func (h *sshHolder) wasKilled() bool {
	select {
	case <-h.killed:
		return true
	default:
		return false
	}
}

func (h *sshHolder) stop() { h.qonce.Do(func() { close(h.quit) }) }

// hopSigners: 홉 하나의 서명자. se면 Secure Enclave 키 하나만(1.3.0 ⑧, 실패하면 다른 키로 넘어가지 않음,
// Touch ID 사유 글은 그 홉의 이름·user@주소:포트, 두 홉 다 se면 1/2·2/2), 아니면 sshSigners(Mac 키·agent).
func (h *sshHolder) hopSigners(hop sshHop, macKey func() (ssh.Signer, error), agentSock string) ([]ssh.Signer, io.Closer, error) {
	if hop.Auth != "se" {
		return sshSigners(hop.Auth, macKey, agentSock)
	}
	if !seValidUser(hop.User) { // 사용자 이름도 Touch ID 문구에 들어간다(제어·양방향 문자 거부, 도우미도 다시 봄)
		return nil, nil, seErr("bad-request")
	}
	s, err := sshSESignerFn(hop.seLabel()) // 「Railpunch 원격 접속[ 1/2] · 이름 · user@주소:포트」
	if err != nil {
		return nil, nil, err
	}
	return []ssh.Signer{s}, nil, nil
}

// failSigners: 서명자 준비 실패로 끝낸다. SE 실패는 그 끝 이유(seReason), 나머지는 connect-failed.
func (h *sshHolder) failSigners(err error, who string) {
	if errors.As(err, new(*seError)) {
		h.say("%s%s", who, seMessage(seReason(err)))
		h.finish(255, seReason(err))
		return
	}
	h.say("%s키를 준비하지 못했습니다: %v", who, err)
	h.finish(255, "connect-failed")
}

func (h *sshHolder) run(macKey func() (ssh.Signer, error), agentSock string) {
	sp := h.sp
	select { // 서버가 처음 붙을 때까지(최대 5초) 기다린다: 'h'·출력을 놓치지 않게
	case <-h.first:
	case <-time.After(5 * time.Second):
	}
	if j := sp.Jump; j != nil {
		h.say("%s@%s 에 접속하는 중… (점프 호스트 %s@%s 경유)", sp.User, sp.addr(), j.User, sp.jumpHop().addr())
	} else {
		h.say("%s@%s 에 접속하는 중…", sp.User, sp.addr())
	}
	signers, closer, err := h.hopSigners(sp.targetHop(), macKey, agentSock)
	if err != nil {
		h.failSigners(err, "")
		return
	}
	if closer != nil {
		defer closer.Close()
	}
	var jsigners []ssh.Signer
	if sp.Jump != nil { // 점프 홉은 그 원격지의 인증 방식대로(홉마다 따로, se면 Secure Enclave 키만)
		var jcloser io.Closer
		jsigners, jcloser, err = h.hopSigners(sp.jumpHop(), macKey, agentSock)
		if err != nil {
			h.failSigners(err, "점프 호스트: ")
			return
		}
		if jcloser != nil {
			defer jcloser.Close()
		}
	}
	notify := func(ev sshHostKeyEvent) {
		select { // 앞 홉 승인의 남은 신호를 비운다(이번 홉은 이번 승인을 기다리게)
		case <-h.approve:
		default:
		}
		b, _ := json.Marshal(ev)
		h.mu.Lock()
		h.lastH = b
		h.sendLocked('h', b)
		h.mu.Unlock()
		who := ""
		if ev.Hop == "jump" {
			who = "점프 호스트의 "
		}
		if ev.Kind == "new" {
			h.say("처음 보는 %s호스트 키입니다: %s %s — Mac 화면에서 지문을 확인하고 승인하면 이어집니다(%d초).", who, ev.Type, ev.FP, int(sshApproveWait/time.Second))
		} else {
			h.say("%s호스트 키가 바뀌어 연결을 막았습니다. 승인된 키 %s, 받은 키 %s. 맞는 변경이면 Mac 화면에서 옛 키를 지운 뒤 다시 연결하세요.", who, ev.Old, ev.FP)
		}
	}
	// SE 서명 차례(se_lock_unix.go): se 홉이 있으면 접속 전에 잠그고 접속이 끝나면 푼다. 1/2·2/2가 붙어서 뜨고,
	// 다른 원격지의 확인 창이 이 창을 취소하지 않는다. 호스트 키 승인을 기다리는 동안은 풀어 다른 원격지를 막지 않는다.
	var lk *seLock
	var relockFailed atomic.Bool // 승인 뒤 차례를 다시 못 잡음 → 끝 이유 se-interrupted(hostkey-wait 아님, ⑥ nit 3)
	relock := func() bool {
		if lk.lock(h.killed, seQueueWait) != nil {
			relockFailed.Store(true)
			return false
		}
		return true
	}
	wait := func() bool {
		lk.unlock()
		ok := false
		select {
		case <-h.approve:
			ok = true
		case <-h.killed:
		case <-time.After(sshApproveWait):
		}
		return ok && relock()
	}
	cfg, err := sshClientConfig(sp, signers, sshHostKeyCheck(sp, notify, wait))
	if err != nil {
		h.say("접속 설정 오류: %v", err)
		h.finish(255, "connect-failed")
		return
	}
	var jcfg *ssh.ClientConfig
	if sp.Jump != nil {
		jh := sp.jumpHop()
		if jcfg, err = sshHopConfig(sp.State, jh, jsigners, sshHopKeyCheck(sp.State, jh, notify, wait)); err != nil {
			h.say("점프 호스트 접속 설정 오류: %v", err)
			h.finish(255, "connect-failed")
			return
		}
	}
	h.mu.Lock()
	cols, rows := h.cols, h.rows
	h.mu.Unlock()
	if sp.targetHop().Auth == "se" || (sp.Jump != nil && sp.jumpHop().Auth == "se") {
		lk, err = seLockWait(h.killed, seQueueWait, func() {
			h.say("다른 원격지의 Mac 확인이 끝나기를 기다리는 중…")
		})
		if err != nil {
			reason := seReason(err)
			h.say("%s", seMessage(reason))
			h.finish(255, reason)
			return
		}
	}
	c, err := sshDial(sp, cfg, jcfg, cols, rows)
	lk.close()
	if !errors.Is(err, errHostKeyChanged) {
		h.mu.Lock()
		h.lastH = nil
		h.mu.Unlock()
	}
	if err != nil {
		reason := "connect-failed"
		switch {
		case relockFailed.Load():
			reason = "se-interrupted"
			h.say("%s", seMessage(reason))
		case errors.Is(err, errHostKeyWaiting):
			reason = "hostkey-wait"
			h.say("승인을 기다리다 시간이 지났습니다. Mac 화면에서 승인한 뒤 다시 연결하세요.")
		case errors.Is(err, errHostKeyChanged):
			reason = "hostkey-changed"
		case errors.Is(err, errHostKeyRevoked):
			reason = "hostkey-revoked"
			h.say("폐기(@revoked)한 호스트 키라 연결을 막았습니다.")
		case errors.Is(err, errJumpForwardDenied):
			reason = "jump-forward-denied"
			h.say("%s", sshJumpDeniedMsg)
		case errors.As(err, new(*seError)): // Secure Enclave 서명 실패(거부·시간 지남·키 못 씀)
			reason = seReason(err)
			h.say("%s", seMessage(reason))
		default:
			h.say("접속하지 못했습니다: %v", err)
			h.mu.Lock()
			h.failKnd = sshDialFailKind(err)
			h.mu.Unlock()
		}
		h.finish(255, reason)
		return
	}
	select {
	case <-h.killed:
		c.close()
		h.finish(-1, "")
		return
	default:
	}
	h.mu.Lock()
	h.conn = c
	h.resultLocked("ok")
	if h.cols != cols || h.rows != rows { // 접속하는 동안 크기가 바뀌었다
		c.resize(h.cols, h.rows)
	}
	if len(h.early) > 0 { // 잠금 안에서: 뒤에 오는 입력이 앞질러 가지 않게
		_, _ = c.stdin.Write(h.early)
		h.early = nil
	}
	h.mu.Unlock()
	stop := make(chan struct{})
	go c.keepAlive(sshKeepAlive, stop)
	b := make([]byte, 32*1024)
	for {
		n, err := c.out.Read(b)
		if n > 0 {
			h.mu.Lock()
			h.outLocked(b[:n])
			h.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	close(stop)
	code, werr := c.wait()
	c.close()
	reason := ""
	if !h.wasKilled() && (werr != nil || code == -1) { // 사람이 끝낸 것('k')은 끊김이 아니다
		reason = "remote-lost"
		h.say("원격 연결이 끊겼습니다.")
	} else {
		h.say("원격 세션이 끝났습니다(코드 %d).", code)
	}
	h.finish(code, reason)
}

func (h *sshHolder) attach(conn net.Conn) {
	h.mu.Lock()
	if h.client != nil {
		h.client.Close() // 서버는 하나만 붙는다
	}
	h.client = conn
	h.sendLocked('o', h.buf)
	if h.lastH != nil {
		h.sendLocked('h', h.lastH)
	}
	if h.result != nil {
		h.sendLocked('c', h.result)
	}
	if h.exited {
		if h.reason != "" {
			h.sendLocked('e', []byte(h.reason))
		}
		h.sendLocked('x', h.exitFrame())
	}
	h.mu.Unlock()
	h.fonce.Do(func() { close(h.first) })
	go func(c net.Conn) {
		r := bufio.NewReader(c)
		for {
			kind, p, err := readFrame(r)
			if err != nil {
				break
			}
			h.mu.Lock()
			sc := h.conn
			h.mu.Unlock()
			switch kind {
			case 'i':
				if sc == nil {
					h.mu.Lock()
					if h.conn == nil && !h.exited {
						if room := sshEarlyMax - len(h.early); room > 0 {
							h.early = append(h.early, p[:min(len(p), room)]...)
						}
						h.mu.Unlock()
						break
					}
					sc = h.conn
					h.mu.Unlock()
				}
				if sc != nil {
					_, _ = sc.stdin.Write(p)
				}
			case 'r':
				if len(p) == 4 {
					cols, rows := int(binary.BigEndian.Uint16(p)), int(binary.BigEndian.Uint16(p[2:]))
					h.mu.Lock()
					h.cols, h.rows = cols, rows
					h.mu.Unlock()
					if sc != nil {
						sc.resize(cols, rows)
					}
				}
			case 'a':
				select {
				case h.approve <- struct{}{}:
				default:
				}
			case 'u', 'd': // 원격 첨부(③ ssh_attach_unix.go). 기다리지 않는다
				h.attachFrame(kind, p)
			case 'k':
				h.kill.Do(func() { close(h.killed) })
				rattachHolderStop("ended")
				if sc != nil {
					sc.close()
				}
			}
		}
		h.mu.Lock()
		done := h.exited && h.client == c
		if h.client == c {
			h.client = nil
		}
		h.mu.Unlock()
		c.Close()
		if done {
			h.stop()
		}
	}(conn)
}

// openSSHTerminal: hold-ssh를 띄우고 붙는다. 대상은 표준 입력으로만.
func openSSHTerminal(state, id string, sp sshSpec, cols, rows uint16) (Terminal, string, error) {
	sock := sockPath(state, id)
	if err := safeSockDir(filepath.Dir(sock)); err != nil {
		return nil, "", err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	spec, err := json.Marshal(sp)
	if err != nil {
		return nil, "", err
	}
	cmd := exec.Command(self, "hold-ssh", sock, strconv.Itoa(int(cols)), strconv.Itoa(int(rows)))
	cmd.Env = sshHolderEnv(os.Environ(), sp.agentAuth()) // 어느 홉이든 agent를 쓰면 SSH_AUTH_SOCK
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	cmd.Stdin = bytes.NewReader(append(spec, '\n'))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = os.MkdirAll(filepath.Join(state, "sock"), 0o700)
	logf, _ := os.OpenFile(filepath.Join(state, "sock", "hold.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	cmd.Stdout, cmd.Stderr = logf, logf
	_ = os.Remove(sock)
	if err := cmd.Start(); err != nil {
		return nil, "", err
	}
	go func() {
		_ = cmd.Wait()
		if logf != nil {
			logf.Close()
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if t, err := attachHeld(sock); err == nil {
			return t, sock, nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return nil, "", errors.New("SSH 보관 프로세스가 뜨지 않았습니다")
}
