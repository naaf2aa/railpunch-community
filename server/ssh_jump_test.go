//go:build !windows

package main

// ProxyJump(1.3.0 ①, 설계/1.3.0 점프·그룹) 시험.

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"golang.org/x/crypto/ssh/agent"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

const tJumpID = "0123456789abcdef"

func waitPendHop(t *testing.T, hop string) sshPendView {
	t.Helper()
	for i := 0; i < 500; i++ {
		for _, v := range sshPend.list() {
			if v.Hop == hop {
				return v
			}
		}
		sleepMs(10)
	}
	t.Fatalf("대기 홉 %s 없음 %+v", hop, sshPend.list())
	return sshPendView{}
}

func jumpSpec(t *testing.T, jump, target *tSrv, jauth string) sshSpec {
	sp := tSpec(t, target, "railpunch")
	jh, _, _ := net.SplitHostPort(jump.addr)
	sp.Jump = &sshJump{Remote: tJumpID, Host: jh, Port: jump.port(), User: "jd", Auth: jauth}
	return sp
}

// 두 홉 모두 처음 보는 키: 점프 먼저(via 없음, 점프 원격지 id) → 대상(via=점프 id) 차례로 승인 → 접속.
// 점프 호스트에서는 direct-tcpip 하나만, 세션·exec·전역 요청 없음, 서버 쪽 채널 열기는 거부.
func TestSSHProxyJumpApproveHopsAndSession(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)
	jKey, tKey := newSigner(t), newSigner(t)
	jump := newTSrv(t, jKey, mac.PublicKey())
	jump.relay = true
	target := newTSrv(t, tKey, mac.PublicKey())
	sp := jumpSpec(t, jump, target, "railpunch")
	h := startHold(t, sp, mac, "")

	jv := waitPendHop(t, "jump")
	if jv.FP != ssh.FingerprintSHA256(jKey.PublicKey()) || jv.Via != "" || len(jv.Remotes) != 1 || jv.Remotes[0] != tJumpID {
		t.Fatalf("점프 대기 %+v", jv)
	}
	h.waitOut(t, "점프 호스트의 호스트 키")
	ids, err := sshPend.approveVia(sp.State, jv.Host, jv.Port, "", jv.FP)
	if err != nil || len(ids) != 1 || ids[0] != tJumpID { // 승인 뒤 remoteSetHostKeyFn(s, 점프 id, fp)
		t.Fatalf("점프 승인 %v %v", ids, err)
	}
	tv := waitPendHop(t, "target")
	if tv.FP != ssh.FingerprintSHA256(tKey.PublicKey()) || tv.Via != tJumpID || tv.Remotes[0] != "rm1" {
		t.Fatalf("대상 대기 %+v", tv)
	}
	if _, err := sshPend.approveVia(sp.State, tv.Host, tv.Port, "", tv.FP); !errors.Is(err, errPendNone) {
		t.Fatalf("via 없이 대상 승인이 됨: %v", err)
	}
	if _, err := sshPend.approveVia(sp.State, tv.Host, tv.Port, tJumpID, tv.FP); err != nil {
		t.Fatal(err)
	}
	h.waitOut(t, "READY")

	_, globals, chans, execs, _, back, pw, ki := jump.snap()
	jump.mu.Lock()
	dials := append([]string(nil), jump.tcpDials...)
	jump.mu.Unlock()
	if len(chans) != 1 || chans[0] != "direct-tcpip" || len(execs) != 0 || len(globals) != 0 || pw != 0 || ki != 0 {
		t.Fatalf("점프 호스트에 한 일: 채널 %v exec %v 전역 %v", chans, execs, globals)
	}
	if len(dials) != 1 || dials[0] != target.addr {
		t.Fatalf("점프가 이은 곳 %v", dials)
	}
	for _, k := range []string{"auth-agent@openssh.com", "x11", "forwarded-tcpip"} {
		if back[k] == nil {
			t.Fatalf("점프 호스트가 연 %s 채널이 받아들여짐", k)
		}
	}
	// 대상 키는 rp-via-<점프 id>- 별칭에만(같은 주소로 바로 붙는 것과 섞이지 않음)
	if k, _ := knownHostKeyAt(sp.State, khAddrVia(sp.Host, sp.Port, tJumpID)); k == nil {
		t.Fatal("대상 키가 별칭에 없음")
	}
	if k, _ := knownHostKey(sp.State, sp.Host, sp.Port); k != nil {
		t.Fatal("대상 키가 바로 붙는 주소에도 들어감")
	}
	if k, _ := knownHostKey(sp.State, sp.Jump.Host, sp.Jump.Port); k == nil {
		t.Fatal("점프 키가 없음")
	}
	_, _ = h.term.Write([]byte("bye\n"))
	if c := h.waitCode(t); c != 7 {
		t.Fatalf("종료 코드 %d", c)
	}

	// 두 번째: 둘 다 승인됨(승인이 ②에 넣은 지문과 함께) → 대기 없이 붙음
	sp.Jump.FP, sp.FP = jv.FP, tv.FP
	h = startHold(t, sp, mac, "")
	h.waitOut(t, "READY")
	if len(sshPend.list()) != 0 {
		t.Fatal("승인된 홉인데 대기")
	}
	h.term.Kill()

	// 대상 키 잊기(via) → 다시 대기, 점프 키는 그대로
	old := getSSHState()
	setSSHState(sp.State)
	defer setSSHState(old)
	if err := sshForgetHostKey(sp.Host, sp.Port, tJumpID); err != nil {
		t.Fatal(err)
	}
	if k, _ := knownHostKeyAt(sp.State, khAddrVia(sp.Host, sp.Port, tJumpID)); k != nil {
		t.Fatal("잊기가 안 됨")
	}
	if k, _ := knownHostKey(sp.State, sp.Jump.Host, sp.Jump.Port); k == nil {
		t.Fatal("대상 잊기가 점프 키까지 지움")
	}
}

// 점프 호스트의 키가 바뀌면 막는다(hop=jump), 대상에는 잇지 않는다.
func TestSSHProxyJumpChangedJumpKey(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)
	jKey, tKey := newSigner(t), newSigner(t)
	jump := newTSrv(t, jKey, mac.PublicKey())
	jump.relay = true
	target := newTSrv(t, tKey, mac.PublicKey())
	sp := jumpSpec(t, jump, target, "railpunch")
	if _, err := knownHostAdd(sp.State, sp.Jump.Host, sp.Jump.Port, newSigner(t).PublicKey()); err != nil {
		t.Fatal(err)
	}
	h := startHold(t, sp, mac, "")
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "hostkey-changed" {
		t.Fatalf("코드 %d 이유 %q", c, h.term.EndReason())
	}
	h.waitOut(t, "점프 호스트의 호스트 키가 바뀌어")
	jump.mu.Lock()
	n := len(jump.tcpDials)
	jump.mu.Unlock()
	if n != 0 {
		t.Fatal("바뀐 점프 키인데 대상에 이음")
	}
	// ②가 서명한 점프 지문과 다르면 파일에 없어도 막는다
	resetPend(t)
	sp2 := jumpSpec(t, jump, target, "railpunch")
	sp2.Jump.FP = "SHA256:다른지문"
	h = startHold(t, sp2, mac, "")
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "hostkey-changed" {
		t.Fatalf("서명 지문 불일치 코드 %d 이유 %q", c, h.term.EndReason())
	}
}

// 홉마다 인증 방식: 점프는 agent, 대상은 Mac 키.
func TestSSHProxyJumpPerHopAuth(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)
	jKey, tKey := newSigner(t), newSigner(t)
	jump := newTSrv(t, jKey) // 점프는 agent 키만 허용(아래에서)
	jump.relay = true
	target := newTSrv(t, tKey, mac.PublicKey())
	sp := jumpSpec(t, jump, target, "railpunch")
	tApproveJump(t, &sp, jKey.PublicKey(), tKey.PublicKey())
	// 점프가 railpunch인데 Mac 키를 허용하지 않음 → 실패
	h := startHold(t, sp, mac, "")
	if c := h.waitCode(t); c != 255 {
		t.Fatalf("점프 인증 실패인데 붙음 %d", c)
	}
	// 점프에 Mac 키를 허용 → 붙음
	jump.mu.Lock()
	jump.authz[string(mac.PublicKey().Marshal())] = true
	jump.mu.Unlock()
	h = startHold(t, sp, mac, "")
	h.waitOut(t, "READY")
	h.term.Kill()
	if sp.agentAuth() != "railpunch" {
		t.Fatal("agent 안 쓰는데 SSH_AUTH_SOCK")
	}
	sp.Jump.Auth = "agent"
	if sp.agentAuth() != "agent" || !sp.usesMacKey() {
		t.Fatal("점프 agent면 보관 환경에 SSH_AUTH_SOCK, 대상은 여전히 Mac 키")
	}
}

func TestSSHJumpTargetChecks(t *testing.T) {
	base := RemoteTarget{ID: "fedcba9876543210", Host: "10.0.0.5", Port: 22, User: "u", Auth: "railpunch"}
	j := RemoteTarget{ID: tJumpID, Host: "bastion", Port: 2222, User: "b", Auth: "agent", HostKeyFP: "SHA256:j"}
	ok := base
	ok.Jump = &j
	sp, err := sshCheckTarget(ok)
	if err != nil || sp.Jump == nil || sp.Jump.Remote != tJumpID || sp.Jump.FP != "SHA256:j" || sp.Jump.Auth != "agent" || sp.targetHop().Via != tJumpID {
		t.Fatalf("정상 점프 %+v %v", sp.Jump, err)
	}
	deep := j
	deep.Jump = &RemoteTarget{ID: "1111111111111111", Host: "x", Port: 22, User: "x"}
	withCmd := j
	withCmd.Cmd = "rm -rf /"
	withDir := j
	withDir.Dir = "/tmp" // Dir만 있어도 막는다(점프에서는 아무것도 실행하지 않음)
	badID := j
	badID.ID = "jump-1"
	self := j
	self.ID = base.ID
	alias := j
	alias.Host = "RP-VIA-0123456789abcdef-h"
	comma := j
	comma.Host = "a,b"
	for name, jj := range map[string]RemoteTarget{"깊이 2": deep, "점프에서 실행": withCmd, "점프 Dir만": withDir, "id 모양": badID, "자기 자신": self, "별칭 주소": alias, "쉼표": comma} {
		x := base
		jc := jj
		x.Jump = &jc
		if _, err := sshCheckTarget(x); err == nil {
			t.Fatalf("%s: 받아들임", name)
		}
	}
	tgt := base
	tgt.Host = "rp-via-0123456789abcdef-10.0.0.5"
	if _, err := sshCheckTarget(tgt); err == nil {
		t.Fatal("대상 주소에 별칭")
	}
}

func TestSSHViaAliasRoundTrip(t *testing.T) {
	for _, c := range []struct {
		h    string
		p    int
		via  string
		want string
	}{
		{"10.0.0.5", 22, "", "10.0.0.5"},
		{"10.0.0.5", 2222, tJumpID, "rp-via-" + tJumpID + "-[10.0.0.5]:2222"},
		{"::1", 22, tJumpID, "rp-via-" + tJumpID + "-::1"},
	} {
		a := khAddrVia(c.h, c.p, c.via)
		if a != c.want {
			t.Fatalf("열쇠 %q, 바람 %q", a, c.want)
		}
		h, p, v := khSplitVia(a)
		if h != c.h || p != c.p || v != c.via {
			t.Fatalf("되풀기 %q → %q %d %q", a, h, p, v)
		}
	}
	if err := checkVia("0123-456789abcde"); err == nil {
		t.Fatal("하이픈 via")
	}
	if _, err := knownHostAdd(t.TempDir(), "h", 22, newSigner(t).PublicKey(), khOpt{Via: "nothex"}); err == nil {
		t.Fatal("잘못된 via로 더함")
	}
	// 별칭 줄은 파일에 그대로 쓰이고 다시 읽힌다
	st := t.TempDir()
	k := newSigner(t).PublicKey()
	if _, err := knownHostAdd(st, "10.0.0.5", 2222, k, khOpt{Via: tJumpID}); err != nil {
		t.Fatal(err)
	}
	lines, err := readKnownHosts(st)
	if err != nil || len(lines) != 1 || !strings.HasPrefix(lines[0].Addr, "rp-via-") {
		t.Fatalf("다시 읽기 %+v %v", lines, err)
	}
}

func sleepMs(n int) { time.Sleep(time.Duration(n) * time.Millisecond) }

// tAgent: 시험 agent 하나(키 하나). 소켓 경로와 그 키의 공개 키.
func tAgent(t *testing.T) (string, ssh.PublicKey) {
	t.Helper()
	kr := agent.NewKeyring()
	_, ak, _ := ed25519.GenerateKey(rand.Reader)
	if err := kr.Add(agent.AddedKey{PrivateKey: ak, Comment: "agent-key"}); err != nil {
		t.Fatal(err)
	}
	pub, _ := ssh.NewPublicKey(ak.Public())
	sock := filepath.Join(shortSockDir(t), "a.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(kr, c)
		}
	}()
	return sock, pub
}

// 실제 agent를 섞어 붙기: 점프=agent·대상=railpunch, 그리고 반대. 서버마다 상대 홉의 키는 받지 않게 해서
// 홉마다 자기 인증 방식의 키만 내민다는 것을 접속으로 확인한다(R-17 인계: 반대 조합만 있었음).
func TestSSHProxyJumpMixedAgentAuth(t *testing.T) {
	for _, c := range []struct{ jauth, tauth string }{{"agent", "railpunch"}, {"railpunch", "agent"}} {
		t.Run(c.jauth+"→"+c.tauth, func(t *testing.T) {
			resetPend(t)
			mac := newSigner(t)
			asock, apub := tAgent(t)
			keyFor := map[string]ssh.PublicKey{"agent": apub, "railpunch": mac.PublicKey()}
			jKey, tKey := newSigner(t), newSigner(t)
			jump := newTSrv(t, jKey, keyFor[c.jauth]) // 점프는 점프 방식의 키만
			jump.relay = true
			target := newTSrv(t, tKey, keyFor[c.tauth]) // 대상은 대상 방식의 키만
			sp := jumpSpec(t, jump, target, c.jauth)
			sp.Auth = c.tauth
			tApproveJump(t, &sp, jKey.PublicKey(), tKey.PublicKey())
			h := startHold(t, sp, mac, asock)
			h.waitOut(t, "READY")
			h.term.Kill()
			if sp.agentAuth() != "agent" {
				t.Fatal("한 홉이 agent인데 보관 환경에 SSH_AUTH_SOCK을 넣지 않음")
			}
			// 같은 조합에서 agent 소켓이 없으면 agent 홉이 실패해야 한다(railpunch 홉이 agent 키를 대신 쓰지 않음)
			h = startHold(t, sp, mac, "")
			if code := h.waitCode(t); code != 255 {
				t.Fatalf("agent 없이 붙음 %d", code)
			}
		})
	}
}

// 홉별 keepalive: 점프만 멈춰도, 대상만 멈춰도 연결을 닫는다. 둘 다 답하면 열려 있다.
func TestSSHProxyJumpKeepAlivePerHop(t *testing.T) {
	for _, stuck := range []string{"none", "jump", "target"} {
		t.Run(stuck, func(t *testing.T) {
			mac := newSigner(t)
			jump := newTSrv(t, newSigner(t), mac.PublicKey())
			jump.relay = true
			target := newTSrv(t, newSigner(t), mac.PublicKey())
			sp := jumpSpec(t, jump, target, "railpunch")
			cfg := func() *ssh.ClientConfig {
				return &ssh.ClientConfig{User: "qa", Auth: []ssh.AuthMethod{ssh.PublicKeys(mac)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: sshDialTimeout}
			}
			c, err := sshDial(sp, cfg(), cfg(), 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			defer c.close()
			go func() { _, _ = io.Copy(io.Discard, c.out) }() // 보관 프로세스처럼 출력을 읽어 준다(안 읽으면 sess.Wait가 복사에서 멈춤)
			switch stuck {
			case "jump":
				jump.mu.Lock()
				jump.noKA = true
				jump.mu.Unlock()
			case "target":
				target.mu.Lock()
				target.noKA = true
				target.mu.Unlock()
			}
			stop := make(chan struct{})
			defer close(stop)
			kaDone := make(chan struct{})
			go func() { c.keepAlive(40*time.Millisecond, stop); close(kaDone) }()
			closed := make(chan struct{})
			go func() { _, _ = c.wait(); close(closed) }()
			select {
			case <-closed:
				if stuck == "none" {
					t.Fatal("둘 다 답하는데 닫힘")
				}
			case <-time.After(2 * time.Second):
				if stuck != "none" {
					t.Fatalf("%s가 keepalive에 답하지 않는데 닫히지 않음", stuck)
				}
			}
			if stuck != "none" {
				select {
				case <-kaDone:
				case <-time.After(time.Second):
					t.Fatal("keepalive 고루틴이 끝나지 않음")
				}
			}
		})
	}
}

// useSELabels: SE 서명자가 서명할 때(Touch ID 차례대로) 그 사유 글을 기록한다.
func useSELabels(t *testing.T) *[]string {
	var mu sync.Mutex
	labels := &[]string{}
	inner := sshSESignerFn
	sshSESignerFn = func(label string) (ssh.Signer, error) {
		sg, err := inner(label)
		if err != nil {
			return nil, err
		}
		return &labelSigner{Signer: sg, rec: func() { mu.Lock(); *labels = append(*labels, label); mu.Unlock() }}, nil
	}
	t.Cleanup(func() { sshSESignerFn = inner })
	return labels
}

// labelSigner: 서명하는 순간(= Touch ID 창이 뜨는 차례) 사유 글을 기록한다.
type labelSigner struct {
	ssh.Signer
	rec func()
}

func (l *labelSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	l.rec()
	return l.Signer.Sign(r, data)
}

// 점프 홉의 Auth가 se면 그 홉만 Secure Enclave 키로(Touch ID 사유 글은 그 홉의 user@주소:포트, 둘 다 se면 1/2·2/2), 아니면 그대로.
func TestSSHProxyJumpSEHops(t *testing.T) {
	for _, c := range []struct{ jauth, tauth string }{{"se", "railpunch"}, {"railpunch", "se"}, {"se", "se"}} {
		t.Run(c.jauth+"→"+c.tauth, func(t *testing.T) {
			resetPend(t)
			useFakeSEHelper(t)
			v, sePub := fakeSEValue(t, 'o', false)
			useSEValue(t, v, nil)
			labels := useSELabels(t)
			mac := newSigner(t)
			keyFor := map[string]ssh.PublicKey{"se": sePub, "railpunch": mac.PublicKey()}
			jKey, tKey := newSigner(t), newSigner(t)
			jump := newTSrv(t, jKey, keyFor[c.jauth])
			jump.relay = true
			target := newTSrv(t, tKey, keyFor[c.tauth])
			sp := jumpSpec(t, jump, target, c.jauth)
			sp.Auth = c.tauth
			tApproveJump(t, &sp, jKey.PublicKey(), tKey.PublicKey())
			h := startHold(t, sp, mac, "")
			h.waitOut(t, "READY")
			h.term.Kill()
			var want []string // 점프 먼저, 둘 다 se면 1/2·2/2(사유 글은 그 홉의 user@주소:포트)
			if c.jauth == "se" {
				want = append(want, sp.jumpHop().seLabel())
			}
			if c.tauth == "se" {
				want = append(want, sp.targetHop().seLabel())
			}
			if fmt.Sprint(*labels) != fmt.Sprint(want) {
				t.Fatalf("SE 문구 %q, 원함 %q", *labels, want)
			}
			if c.jauth == "se" && c.tauth == "se" && (!strings.Contains(want[0], " 1/2 · ") || !strings.Contains(want[1], " 2/2 · ")) {
				t.Fatalf("차례 %q", want)
			}
		})
	}
}

// 점프 홉의 SE가 실패하면 다른 키로 넘어가지 않고 그 이유로 끝난다. 점프에도 대상에도 잇지 않는다.
func TestSSHProxyJumpSEFailClosed(t *testing.T) {
	resetPend(t)
	useFakeSEHelper(t)
	v, sePub := fakeSEValue(t, 'o', false)
	useSEValue(t, v, seErr("se-key-none"))
	mac := newSigner(t)
	jKey, tKey := newSigner(t), newSigner(t)
	jump := newTSrv(t, jKey, sePub, mac.PublicKey()) // Mac 키를 허락해도 se 점프는 그것으로 넘어가지 않는다
	jump.relay = true
	target := newTSrv(t, tKey, mac.PublicKey())
	sp := jumpSpec(t, jump, target, "se")
	tApproveJump(t, &sp, jKey.PublicKey(), tKey.PublicKey())
	h := startHold(t, sp, mac, "")
	if code := h.waitCode(t); code != 255 || h.term.EndReason() != "se-key-none" {
		t.Fatalf("코드 %d 이유 %q", code, h.term.EndReason())
	}
	h.waitOut(t, "점프 호스트: ")
	_, _, chans, _, _, _, _, _ := jump.snap()
	_, _, tchans, _, _, _, _, _ := target.snap()
	if len(chans) != 0 || len(tchans) != 0 {
		t.Fatalf("SE 실패인데 채널이 열림: 점프 %v 대상 %v", chans, tchans)
	}
}

// 점프 홉이 se면 사용자 이름도 Touch ID 문구 검사를 받는다(대상과 같은 규칙).
func TestSSHJumpSEUserChecked(t *testing.T) {
	base := RemoteTarget{ID: "fedcba9876543210", Host: "10.0.0.5", Port: 22, User: "u", Auth: "railpunch"}
	j := RemoteTarget{ID: tJumpID, Host: "bastion", Port: 22, User: "b", Auth: "se"}
	ok := base
	ok.Jump = &j
	if sp, err := sshCheckTarget(ok); err != nil || sp.Jump.Auth != "se" {
		t.Fatalf("정상 se 점프 %v", err)
	}
	for _, u := range []string{"b‮evil", "b⁦x", "a\u0085b"} {
		jj := j
		jj.User = u
		x := base
		x.Jump = &jj
		if _, err := sshCheckTarget(x); err == nil {
			t.Fatalf("se 점프 사용자 %q를 받음", u)
		}
	}
	if sp, _ := sshCheckTarget(ok); sp.agentAuth() != "railpunch" || sp.usesMacKey() != true {
		t.Fatal("se 점프 + railpunch 대상: agent 없음, Mac 키 씀")
	}
}
