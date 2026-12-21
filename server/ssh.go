package main

// SSH 원격 세션(1.3.0 ①, 설계 문서).
//   - 시스템 ssh를 쓰지 않는다. 보관 프로세스(hatch-server hold-ssh, ssh_hold_unix.go)가 x/crypto/ssh로 직접 붙는다.
//   - 인증은 공개 키만: Mac 키(키체인 ed25519, ssh_key.go)와, 원격지가 고른 경우에만 ssh-agent(SSH_AUTH_SOCK).
//     비밀번호·키보드 대화 인증은 없고, ~/.ssh 파일은 열지 않는다.
//   - 에이전트·포트·X11 포워딩을 요청하지 않고, 환경 변수(Setenv)도 보내지 않는다. 원격이 여는 채널은 x/crypto가 거절한다.
//   - 호스트 키는 Railpunch 전용 known_hosts(ssh_hostkeys.go)만 믿는다. 처음 보는 키는 Mac 화면 승인을 기다리고, 바뀐 키는 막는다.
// 이 파일은 운영체제와 상관없는 부분이다(Windows는 ssh_windows.go에서 끈다).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

var sshApproveWait = 90 * time.Second // sshd LoginGraceTime 기본 120초 안(시험에서 줄인다)

const (
	sshDialTimeout   = 10 * time.Second
	sshKeepAlive     = 30 * time.Second
	sshKeepAliveMiss = 3
	sshSpecMax       = 64 << 10
)

// sshSpec: 서버가 hold-ssh에 표준 입력 한 줄(JSON)로 넘기는 대상. 명령줄(ps)에 보이지 않게 한다.
type sshSpec struct {
	Remote string   `json:"remote"`         // 원격지 id(호스트 키 대기 표시용)
	Name   string   `json:"name,omitempty"` // 원격지 이름(Touch ID 사유 글 꾸밈만, seReasonLabel이 거른다)
	Host   string   `json:"host"`
	Port   int      `json:"port"`
	User   string   `json:"user"`
	Dir    string   `json:"dir,omitempty"`
	Cmd    string   `json:"cmd,omitempty"`
	Auth   string   `json:"auth"`           // railpunch | agent | both | se
	FP     string   `json:"fp,omitempty"`   // ②가 서명해 둔 호스트 키 지문(있으면 이중 묶음)
	State  string   `json:"state"`          // 상태 폴더(known_hosts 위치)
	Jump   *sshJump `json:"jump,omitempty"` // 점프 호스트(ProxyJump, 깊이 1). 있으면 대상 키는 rp-via-<점프 id>- 별칭
}

// sshJump: 점프 홉. 여기서는 direct-tcpip 하나만 연다(세션·exec·pty·포워딩·agent·Setenv 없음).
type sshJump struct {
	Remote string `json:"remote"`
	Name   string `json:"name,omitempty"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	User   string `json:"user"`
	Auth   string `json:"auth"` // 점프 홉 자신의 인증(se면 Secure Enclave 키만)
	FP     string `json:"fp,omitempty"`
}

func (sp sshSpec) addr() string { return net.JoinHostPort(sp.Host, strconv.Itoa(sp.Port)) }

// sshHop: 호스트 키 검사·접속 설정을 홉마다 같은 길로.
type sshHop struct {
	Remote, Host, User, Auth, FP string
	Port                         int
	Via                          string // 대상 홉이 점프를 거치면 점프 원격지 id
	Hop                          string // jump | target
	Name                         string // 원격지 이름(Touch ID 사유 글)
	Step                         string // "" | "1/2" | "2/2": 점프와 대상이 둘 다 se면 Touch ID를 홉마다(점프 먼저)
}

func (h sshHop) addr() string  { return net.JoinHostPort(h.Host, strconv.Itoa(h.Port)) }
func (h sshHop) khKey() string { return khAddrVia(h.Host, h.Port, h.Via) }
func (h sshHop) label() string { return h.User + "@" + h.addr() }

func (sp sshSpec) targetHop() sshHop {
	h := sshHop{Remote: sp.Remote, Host: sp.Host, Port: sp.Port, User: sp.User, Auth: sp.Auth, FP: sp.FP, Hop: "target", Name: sp.Name}
	if sp.Jump != nil {
		h.Via = sp.Jump.Remote
		if sp.bothSE() {
			h.Step = "2/2"
		}
	}
	return h
}

func (sp sshSpec) jumpHop() sshHop {
	j := sp.Jump
	h := sshHop{Remote: j.Remote, Host: j.Host, Port: j.Port, User: j.User, Auth: j.Auth, FP: j.FP, Hop: "jump", Name: j.Name}
	if sp.bothSE() {
		h.Step = "1/2"
	}
	return h
}

// bothSE: 점프와 대상이 둘 다 Secure Enclave 키면 Touch ID 창이 두 번 뜬다(묶지 않음) — 사유 글에 차례를 붙인다.
func (sp sshSpec) bothSE() bool { return sp.Jump != nil && sp.Auth == "se" && sp.Jump.Auth == "se" }

// seLabel: 이 홉의 Touch ID 사유 글(ssh_se.go seReasonLabel).
func (h sshHop) seLabel() string { return seReasonLabel(h.Step, h.Name, h.User, h.addr()) }

// agentAuth: 어느 홉이든 agent를 쓰면 "agent"(hold-ssh 환경에 SSH_AUTH_SOCK을 넣을지), 아니면 "railpunch".
func (sp sshSpec) agentAuth() string {
	if sshUsesAgent(sp.Auth) || (sp.Jump != nil && sshUsesAgent(sp.Jump.Auth)) {
		return "agent"
	}
	return "railpunch"
}

// usesMacKey: 어느 홉이든 Mac 키를 쓰나.
func (sp sshSpec) usesMacKey() bool {
	return sshUsesMacKey(sp.Auth) || (sp.Jump != nil && sshUsesMacKey(sp.Jump.Auth))
}

// sshAuthMode: 빈 값은 기본 "railpunch". 모르는 값은 오류(조용히 agent로 넓히지 않는다).
func sshAuthMode(a string) (string, error) {
	if fileAuthPattern.MatchString(a) {
		return a, nil
	}
	switch a {
	case "":
		return "railpunch", nil
	case "railpunch", "agent", "both", "se": // se: 이 Mac의 Secure Enclave 키만(ssh_se.go, 다른 키로 넘어가지 않음)
		return a, nil
	}
	return "", fmt.Errorf("모르는 인증 방식입니다: %q", a)
}

func sshUsesAgent(auth string) bool  { return auth == "agent" || auth == "both" }
func sshUsesMacKey(auth string) bool { return auth == "railpunch" || auth == "both" }

// hasControl: 줄바꿈을 포함한 제어 문자가 있으면 참(②도 등록 때 막지만 여기서 한 번 더).
func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// sshCheckTarget: 실행 직전 검사. ②가 서명을 확인해 넘긴 값이어도 모양은 다시 본다.
// 점프: 깊이 1, 점프 홉에는 Dir·Cmd 없음, 점프 id는 16자리 hex(rp-via- 별칭이 겹치지 않게).
func sshCheckTarget(t RemoteTarget) (sshSpec, error) {
	auth, host, err := sshCheckHop(t)
	if err != nil {
		return sshSpec{}, err
	}
	if hasControl(t.Dir) || hasControl(t.Cmd) {
		return sshSpec{}, errors.New("원격지 항목에 제어 문자가 있습니다")
	}
	sp := sshSpec{Remote: t.ID, Name: t.Name, Host: host, Port: t.Port, User: t.User, Dir: t.Dir, Cmd: t.Cmd, Auth: auth, FP: t.HostKeyFP}
	if j := t.Jump; j != nil {
		switch {
		case j.Jump != nil:
			return sshSpec{}, errors.New("점프 호스트는 한 단계만 쓸 수 있습니다")
		case j.Dir != "" || j.Cmd != "":
			return sshSpec{}, errors.New("점프 호스트에서는 아무것도 실행하지 않습니다")
		case !viaRe.MatchString(j.ID):
			return sshSpec{}, errBadVia
		case j.ID == t.ID:
			return sshSpec{}, errors.New("자기 자신을 점프 호스트로 쓸 수 없습니다")
		}
		jauth, jhost, err := sshCheckHop(*j)
		if err != nil {
			return sshSpec{}, fmt.Errorf("점프 호스트: %w", err)
		}
		sp.Jump = &sshJump{Remote: j.ID, Name: j.Name, Host: jhost, Port: j.Port, User: j.User, Auth: jauth, FP: j.HostKeyFP}
	}
	return sp, nil
}

func sshCheckHop(t RemoteTarget) (auth, host string, err error) {
	if auth, err = sshAuthMode(t.Auth); err != nil {
		return "", "", err
	}
	host = strings.TrimSpace(t.Host)
	switch {
	case host == "" || strings.ContainsAny(host, " /@,") || strings.HasPrefix(host, "-") || strings.HasPrefix(strings.ToLower(host), "rp-via-"):
		return "", "", errors.New("원격지 주소가 올바르지 않습니다")
	case t.Port < 1 || t.Port > 65535:
		return "", "", errors.New("원격지 포트가 올바르지 않습니다")
	case t.User == "" || strings.ContainsAny(t.User, " @") || hasControl(t.User):
		return "", "", errors.New("원격지 사용자 이름이 올바르지 않습니다")
	case auth == "se" && !seValidUser(t.User): // Touch ID 문구에 들어가므로 열기 전에 막는다(점프 홉도 같음, holder·도우미 검사는 그대로)
		return "", "", errors.New("원격지 사용자 이름이 올바르지 않습니다")
	case hasControl(host):
		return "", "", errors.New("원격지 항목에 제어 문자가 있습니다")
	}
	return auth, host, nil
}

// shellQuote: POSIX 셸 작은따옴표. 안의 ' 는 '\” 로.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// sshRemoteCommand: 원격 로그인 셸이 해석할 한 줄. 빈 값이면 Shell()(로그인 셸).
// Cmd는 ②가 사람 화면에서 받아 서명한 최종 명령(시작 명령, 없으면 claude·codex)이라 그대로 쓴다.
func sshRemoteCommand(dir, cmd string) string {
	switch {
	case cmd != "" && dir != "":
		return "cd -- " + shellQuote(dir) + " && " + cmd
	case cmd != "":
		return cmd
	case dir != "":
		return "cd -- " + shellQuote(dir) + ` && exec "${SHELL:-/bin/sh}" -l`
	}
	return ""
}

// sshHolderEnv: hold-ssh 환경. PATH·HOME·LANG만, 원격지가 agent를 고른 경우에만 SSH_AUTH_SOCK.
// hook 토큰·HATCH_*·RAILPUNCH_*는 넣지 않는다(보내지도 않지만 프로세스에도 두지 않는다).
func sshHolderEnv(base []string, auth string) []string {
	keep := map[string]bool{"PATH": true, "HOME": true, "LANG": true}
	if sshUsesAgent(auth) {
		keep["SSH_AUTH_SOCK"] = true
	}
	var out []string
	for _, kv := range base {
		if k, _, ok := strings.Cut(kv, "="); ok && keep[k] {
			out = append(out, kv)
			delete(keep, k) // 같은 이름이 두 번 있으면 처음 것만
		}
	}
	return out
}

// readSpecLine: 표준 입력에서 정확히 첫 줄만 읽는다(bufio 없이 한 바이트씩 — 줄 뒤의 바이트를 삼키지 않는다).
func readSpecLine(r io.Reader) (sshSpec, error) {
	var b []byte
	one := make([]byte, 1)
	for {
		n, err := r.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				break
			}
			b = append(b, one[0])
			if len(b) > sshSpecMax {
				return sshSpec{}, errors.New("대상이 너무 깁니다")
			}
		}
		if err != nil {
			if err == io.EOF && len(b) > 0 {
				break
			}
			return sshSpec{}, err
		}
	}
	var sp sshSpec
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sp); err != nil {
		return sshSpec{}, err
	}
	return sp, nil
}

// 호스트 키 알고리즘: ssh-rsa(SHA-1)·DSA는 뺀다.
var sshHostKeyAlgos = []string{
	ssh.KeyAlgoED25519,
	ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
}

// sshAlgosFor: 이미 승인된 키가 있으면 그 종류로만 협상한다(다른 종류로 내려가 새 키를 내미는 길을 막는다).
func sshAlgosFor(k ssh.PublicKey) []string {
	if k == nil {
		return sshHostKeyAlgos
	}
	if k.Type() == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{k.Type()}
}

// sshHostKeyEvent: 보관 프로세스가 서버에 알리는 호스트 키 대기('h' 조각).
type sshHostKeyEvent struct {
	Remote string `json:"remote"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Type   string `json:"type"`
	FP     string `json:"fp"`
	Key    string `json:"key"`            // authorized_keys 모양 공개 키(승인 때 이 키만 적는다)
	Via    string `json:"via,omitempty"`  // 대상 홉이 점프를 거치면 점프 원격지 id
	Hop    string `json:"hop,omitempty"`  // jump | target
	Kind   string `json:"kind"`           // new | changed
	Old    string `json:"old,omitempty"`  // changed일 때 승인된 옛 지문
	Note   string `json:"note,omitempty"` // 「서로 다른 키」 등
}

var (
	errHostKeyChanged = errors.New("호스트 키가 바뀌었습니다")
	errHostKeyWaiting = errors.New("호스트 키 승인을 기다리다 시간이 지났습니다")
)

// sshHostKeyCheck: 전용 known_hosts와 ②의 지문으로 판단한다.
//   - 승인된 키와 같고(②의 지문이 있으면 그것과도 같으면) 통과.
//   - 승인된 키와 다르거나 ②의 지문과 다르면 「바뀜」 — 막는다.
//   - 승인된 키가 있어도 ②의 지문이 없으면(주인 없는 줄) 「처음」과 같다.
//   - 승인된 키가 없으면 「처음」 — wait가 참을 돌려주고, 다시 읽은 known_hosts에 정확히 이 키가 있을 때만 통과.
func sshHostKeyCheck(sp sshSpec, notify func(sshHostKeyEvent), wait func() bool) ssh.HostKeyCallback {
	return sshHopKeyCheck(sp.State, sp.targetHop(), notify, wait)
}

// sshHopKeyCheck: 홉 하나(점프 또는 대상)의 호스트 키 검사.
func sshHopKeyCheck(state string, sp sshHop, notify func(sshHostKeyEvent), wait func() bool) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		ev := sshHostKeyEvent{Remote: sp.Remote, Host: sp.Host, Port: sp.Port, Via: sp.Via, Hop: sp.Hop, Type: key.Type(), FP: fp, Key: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}
		known, revoked, err := knownHostStateAt(state, sp.khKey(), key)
		if err != nil {
			return err
		}
		if revoked { // 폐기한 키: 대기도 만들지 않고 막는다
			return errHostKeyRevoked
		}
		if known != nil {
			if !bytes.Equal(known.Marshal(), key.Marshal()) {
				ev.Kind, ev.Old = "changed", ssh.FingerprintSHA256(known)
				notify(ev)
				return errHostKeyChanged
			}
			if sp.FP != "" {
				if sp.FP != fp {
					ev.Kind, ev.Old = "changed", sp.FP
					notify(ev)
					return errHostKeyChanged
				}
				return nil
			}
			// 줄은 있는데 ②가 서명한 지문이 없다(주인 없는 줄: 서명 틀린 원격지를 지웠거나 파일이 바뀜).
			// 줄만 믿고 붙지 않고 처음과 같이 ③을 거친다(휴대폰은 지문이 없으면 409, 검토 L1).
		} else if sp.FP != "" && sp.FP != fp { // 파일에는 없지만 ②가 서명한 지문과 다르다: 바뀐 키와 같이 막는다
			ev.Kind, ev.Old = "changed", sp.FP
			notify(ev)
			return errHostKeyChanged
		}
		ev.Kind = "new"
		notify(ev)
		if !wait() {
			return errHostKeyWaiting
		}
		known, err = knownHostKeyAt(state, sp.khKey())
		if err != nil {
			return err
		}
		if known == nil || !bytes.Equal(known.Marshal(), key.Marshal()) {
			return errHostKeyWaiting
		}
		return nil
	}
}

// sshSigners: 원격지가 고른 방식대로. Mac 키 먼저, 다음 에이전트 키. 파일 키는 없다.
func sshSigners(auth string, macKey func() (ssh.Signer, error), agentSock string) ([]ssh.Signer, io.Closer, error) {
	var out []ssh.Signer
	var closer io.Closer
	var errs []string
	if sshUsesMacKey(auth) {
		if s, err := macKey(); err == nil {
			out = append(out, s)
		} else {
			errs = append(errs, "Railpunch 키: "+err.Error())
		}
	}
	if sshUsesAgent(auth) {
		if agentSock == "" {
			errs = append(errs, "ssh-agent: SSH_AUTH_SOCK이 없습니다")
		} else if c, err := net.DialTimeout("unix", agentSock, 3*time.Second); err != nil {
			errs = append(errs, "ssh-agent: "+err.Error())
		} else if ss, err := agent.NewClient(c).Signers(); err != nil {
			c.Close()
			errs = append(errs, "ssh-agent: "+err.Error())
		} else {
			out, closer = append(out, ss...), c
		}
	}
	if len(out) == 0 {
		if len(errs) == 0 {
			errs = append(errs, "쓸 키가 없습니다")
		}
		return nil, nil, errors.New(strings.Join(errs, "; "))
	}
	return out, closer, nil
}

// sshSafeSigners: 사용자 인증 서명도 SHA-1을 쓰지 않는다. RSA 키(주로 ssh-agent)는 rsa-sha2-512/256만으로 묶고,
// 그렇게 묶을 수 없는 RSA·DSA 키는 뺀다(ssh-rsa만 받는 옛 서버에는 붙지 못한다 — 의도).
func sshSafeSigners(in []ssh.Signer) []ssh.Signer {
	var out []ssh.Signer
	for _, s := range in {
		switch s.PublicKey().Type() {
		case ssh.KeyAlgoRSA:
			as, ok := s.(ssh.AlgorithmSigner)
			if !ok {
				continue
			}
			ms, err := ssh.NewSignerWithAlgorithms(as, []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256})
			if err != nil {
				continue
			}
			out = append(out, ms)
		case ssh.KeyAlgoDSA:
			continue
		default:
			out = append(out, s)
		}
	}
	return out
}

// sshClientConfig: 공개 키 인증 하나, 알고리즘은 x/crypto 기본(mlkem768x25519 먼저)에 호스트 키만 좁힌다.
func sshClientConfig(sp sshSpec, signers []ssh.Signer, hk ssh.HostKeyCallback) (*ssh.ClientConfig, error) {
	return sshHopConfig(sp.State, sp.targetHop(), signers, hk)
}

// sshHopConfig: 홉 하나의 설정. 승인된 키가 있으면 그 종류로만 협상(점프 홉도 같음).
func sshHopConfig(state string, sp sshHop, signers []ssh.Signer, hk ssh.HostKeyCallback) (*ssh.ClientConfig, error) {
	known, err := knownHostKeyAt(state, sp.khKey())
	if err != nil {
		return nil, err
	}
	return &ssh.ClientConfig{
		User:              sp.User,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(sshSafeSigners(signers)...)}, // Password·KeyboardInteractive 없음
		HostKeyCallback:   hk,
		HostKeyAlgorithms: sshAlgosFor(known),
		Timeout:           sshDialTimeout,
		ClientVersion:     "SSH-2.0-Railpunch",
	}, nil
}

// sshConn: 붙은 원격 세션 하나. 터미널 입력·크기·끝내기를 받는다.
type sshConn struct {
	client *ssh.Client // 늘 대상 서버(원격 첨부 등 다른 세션이 쓰는 것)
	jump   *ssh.Client // 점프 호스트(없으면 nil). 여기서는 direct-tcpip 하나만 열었다
	sess   *ssh.Session
	stdin  io.WriteCloser
	out    io.Reader // stdout·stderr를 합친 것(PTY라 보통 stdout만)
	done   chan struct{}
	werr   error // sess.Wait의 결과(done이 닫힌 뒤 읽는다. Wait는 한 번만 부를 수 있다)
}

// sshDial: 접속 → 인증 → PTY → 명령(또는 로그인 셸). Setenv·포워딩 요청은 하지 않는다.
func sshDial(sp sshSpec, cfg *ssh.ClientConfig, jcfg *ssh.ClientConfig, cols, rows int) (*sshConn, error) {
	var jump *ssh.Client
	var client *ssh.Client
	var err error
	if sp.Jump != nil {
		jump, err = ssh.Dial("tcp", sp.jumpHop().addr(), jcfg)
		if err != nil {
			return nil, fmt.Errorf("점프 호스트: %w", err)
		}
		client, err = sshDialVia(jump, sp.addr(), cfg)
		if err != nil {
			jump.Close()
			return nil, err
		}
	} else if client, err = ssh.Dial("tcp", sp.addr(), cfg); err != nil {
		return nil, err
	}
	fail := func() {
		client.Close()
		if jump != nil {
			jump.Close()
		}
	}
	sess, err := client.NewSession()
	if err != nil {
		fail()
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		fail()
		return nil, err
	}
	pr, pw := io.Pipe()
	sess.Stdout, sess.Stderr = pw, pw
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}
	if err := sess.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		fail()
		return nil, err
	}
	if c := sshRemoteCommand(sp.Dir, sp.Cmd); c != "" {
		err = sess.Start(c)
	} else {
		err = sess.Shell()
	}
	if err != nil {
		fail()
		return nil, err
	}
	sc := &sshConn{client: client, jump: jump, sess: sess, stdin: stdin, out: pr, done: make(chan struct{})}
	go func() { // 출력 끝 = 원격이 끝났거나 끊김
		sc.werr = sess.Wait()
		close(sc.done)
		pw.Close()
	}()
	return sc, nil
}

// wait: 원격 명령의 종료 코드. 신호·끊김으로 코드가 없으면 -1.
func (c *sshConn) wait() (int, error) {
	<-c.done
	err := c.werr
	var ee *ssh.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &ee):
		return ee.ExitStatus(), nil
	}
	return -1, err
}

func (c *sshConn) resize(cols, rows int) { _ = c.sess.WindowChange(rows, cols) }
func (c *sshConn) close() {
	_ = c.client.Close()
	if c.jump != nil {
		_ = c.jump.Close()
	}
}

// sshDialVia: 점프 client에서 direct-tcpip 하나로 대상에 잇고, 그 위에서 대상과 SSH를 맺는다(제한 시간 안에).
func sshDialVia(jump *ssh.Client, addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	type res struct {
		cl  *ssh.Client
		err error
	}
	ch := make(chan res, 1)
	gone := make(chan struct{})
	go func() {
		conn, err := jump.Dial("tcp", addr) // 점프 호스트에 direct-tcpip 하나
		if err != nil {
			var oe *ssh.OpenChannelError
			if errors.As(err, &oe) && oe.Reason == ssh.Prohibited { // authorized_keys no-port-forwarding·permitopen 밖·AllowTcpForwarding no
				err = fmt.Errorf("%w: %w", errJumpForwardDenied, err)
			}
			ch <- res{nil, fmt.Errorf("점프 호스트에서 대상으로 잇지 못함: %w", err)}
			return
		}
		c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
		if err != nil {
			conn.Close()
			ch <- res{nil, err}
			return
		}
		cl := ssh.NewClient(c, chans, reqs)
		select {
		case ch <- res{cl, nil}:
		case <-gone: // 이미 시간 초과로 돌아갔다
			cl.Close()
		}
	}()
	select {
	case r := <-ch:
		return r.cl, r.err
	case <-time.After(sshDialTimeout + sshApproveWait): // 대상 호스트 키 승인 대기를 포함
		close(gone)
		jump.Close() // 걸린 채널·악수를 함께 끊는다
		return nil, errors.New("대상과 SSH를 맺지 못했습니다(시간 초과)")
	}
}

// keepAlive: 답이 sshKeepAliveMiss번 연속 없으면 끊는다(Mac이 잠들었다 깨는 경우 등).
func (c *sshConn) keepAlive(every time.Duration, stop <-chan struct{}) {
	miss := 0
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		res := make(chan error, 1)
		go func() {
			if c.jump != nil { // 점프 홉도 살아 있는지
				if _, _, err := c.jump.SendRequest("keepalive@openssh.com", true, nil); err != nil {
					res <- err
					return
				}
			}
			_, _, err := c.client.SendRequest("keepalive@openssh.com", true, nil)
			res <- err
		}()
		select {
		case err := <-res:
			if err != nil {
				c.close()
				return
			}
			miss = 0
		case <-time.After(every):
			if miss++; miss >= sshKeepAliveMiss {
				c.close()
				return
			}
		}
	}
}

// sshAgentSock: 보관 프로세스 환경의 SSH_AUTH_SOCK(서버가 agent 원격지에만 넣어 준다).
func sshAgentSock() string { return os.Getenv("SSH_AUTH_SOCK") }
