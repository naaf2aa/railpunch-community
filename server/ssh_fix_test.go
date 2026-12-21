//go:build !windows

package main

// ⑤ 감사(R-17, 12/10 00:49) 고칠 것 1~5의 회귀 시험.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// 1. @revoked: 검증·승인 모두 거절, 대기도 만들지 않음, 다른 줄을 저장·지워도 폐기 줄은 남는다.
func TestSSHRevokedKeyNeverTrusted(t *testing.T) {
	for _, plain := range []bool{false, true} {
		resetPend(t)
		st := t.TempDir()
		key := newSigner(t).PublicKey()
		_ = os.MkdirAll(sshDir(st), 0o700)
		line := knownhosts.Line([]string{khAddr("host", 22)}, key)
		body := "@revoked " + line + "\n"
		if plain { // 같은 키가 승인 줄로도 있어도 폐기가 이긴다
			body = line + "\n" + body
		}
		_ = os.WriteFile(knownHostsPath(st), []byte(body), 0o600)
		notified := false
		err := sshHostKeyCheck(sshSpec{State: st, Host: "host", Port: 22}, func(sshHostKeyEvent) { notified = true }, func() bool { return true })("", nil, key)
		if !errors.Is(err, errHostKeyRevoked) || notified {
			t.Fatalf("plain=%v: 폐기 키 err=%v 대기=%v", plain, err, notified)
		}
		if _, err := knownHostAdd(st, "other", 22, key); !errors.Is(err, errHostKeyRevoked) {
			t.Fatalf("폐기 키가 다른 주소로 승인됨: %v", err)
		}
		// 승인 경로(대기 → approve)도 거절
		sshPend.note(nil, sshHostKeyEvent{Remote: "r", Host: "h2", Port: 22, Type: key.Type(), FP: ssh.FingerprintSHA256(key), Key: sshPubString(key), Kind: "new"})
		if _, err := sshPend.approve(st, "h2", 22, ssh.FingerprintSHA256(key)); !errors.Is(err, errHostKeyRevoked) {
			t.Fatalf("폐기 키가 approve됨: %v", err)
		}
		// 다른 항목 저장·지우기 뒤에도 폐기 줄 보존
		other := newSigner(t).PublicKey()
		if _, err := knownHostAdd(st, "h3", 22, other); err != nil {
			t.Fatal(err)
		}
		if _, err := knownHostRemove(st, "host", 22); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(knownHostsPath(st))
		if !strings.Contains(string(b), "@revoked ") {
			t.Fatalf("폐기 줄이 사라짐:\n%s", b)
		}
		if err := sshHostKeyCheck(sshSpec{State: st, Host: "host", Port: 22}, func(sshHostKeyEvent) {}, func() bool { return true })("", nil, key); !errors.Is(err, errHostKeyRevoked) {
			t.Fatalf("저장 뒤 폐기 키를 다시 믿음: %v", err)
		}
	}
}

// 2. Mac 화면 지우기: ②의 지문 비우기를 먼저, 실패하면 아무것도 지우지 않는다.
func TestSSHForgetClearsRemoteFirst(t *testing.T) {
	resetPend(t)
	s := testServer()
	s.state = t.TempDir()
	key := newSigner(t).PublicKey()
	if _, err := knownHostAdd(s.state, "host", 22, key); err != nil {
		t.Fatal(err)
	}
	old := remoteClearHostKeyFn
	defer func() { remoteClearHostKeyFn = old }()
	var order []string
	remoteClearHostKeyFn = func(_ *Server, h string, p int, _ string) error {
		k, _ := knownHostKey(s.state, h, p)
		order = append(order, "clear(file="+map[bool]string{true: "있음", false: "없음"}[k != nil]+")")
		return errors.New("서명 실패")
	}
	forget := func() int {
		r := httptest.NewRequest("POST", "/api/ssh/hostkeys/forget", strings.NewReader(`{"host":"host","port":22}`))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		w := httptest.NewRecorder()
		s.sshHostKeyForget(w, r)
		return w.Code
	}
	if c := forget(); c != 500 {
		t.Fatalf("② 실패인데 %d", c)
	}
	if k, _ := knownHostKey(s.state, "host", 22); k == nil {
		t.Fatal("② 실패인데 known_hosts를 지움")
	}
	remoteClearHostKeyFn = func(_ *Server, h string, p int, _ string) error {
		k, _ := knownHostKey(s.state, h, p)
		order = append(order, "clear(file="+map[bool]string{true: "있음", false: "없음"}[k != nil]+")")
		return nil
	}
	if c := forget(); c != 200 {
		t.Fatalf("지우기 %d", c)
	}
	if k, _ := knownHostKey(s.state, "host", 22); k != nil {
		t.Fatal("지우지 않음")
	}
	if strings.Join(order, ",") != "clear(file=있음),clear(file=있음)" {
		t.Fatalf("순서 %v", order)
	}
	// ②가 지문을 비운 뒤(FP="") 새 키는 「처음」
	kind := ""
	_ = sshHostKeyCheck(sshSpec{State: s.state, Host: "host", Port: 22}, func(ev sshHostKeyEvent) { kind = ev.Kind }, func() bool { return false })("", nil, newSigner(t).PublicKey())
	if kind != "new" {
		t.Fatalf("지운 뒤 새 키 %q", kind)
	}
}

// 3. 저장하는 사이에 다른 키·바뀐 키·지움이 오면 승인은 실패하고 방금 적은 줄은 되돌린다.
func TestSSHApproveRecheckAfterSave(t *testing.T) {
	cases := map[string]func(k2 ssh.PublicKey){
		"conflict": func(k2 ssh.PublicKey) {
			sshPend.note(nil, sshHostKeyEvent{Remote: "r2", Host: "host", Port: 22, Kind: "new", Type: k2.Type(), Key: sshPubString(k2), FP: ssh.FingerprintSHA256(k2)})
		},
		"changed": func(k2 ssh.PublicKey) {
			sshPend.note(nil, sshHostKeyEvent{Remote: "r2", Host: "host", Port: 22, Kind: "changed", Type: k2.Type(), Key: sshPubString(k2), FP: ssh.FingerprintSHA256(k2)})
		},
		"dropped": func(ssh.PublicKey) { sshPend.drop(khAddr("host", 22)) },
	}
	for name, during := range cases {
		resetPend(t)
		st := t.TempDir()
		k1, k2 := newSigner(t).PublicKey(), newSigner(t).PublicKey()
		sshPend.note(nil, sshHostKeyEvent{Remote: "r", Host: "host", Port: 22, Kind: "new", Type: k1.Type(), Key: sshPubString(k1), FP: ssh.FingerprintSHA256(k1)})
		khMu.Lock()
		done := make(chan error, 1)
		go func() { _, err := sshPend.approve(st, "host", 22, ssh.FingerprintSHA256(k1)); done <- err }()
		buf := make([]byte, 1<<20)
		blocked := false
		for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
			if n := runtime.Stack(buf, true); bytes.Contains(buf[:n], []byte(".knownHostAdd(")) {
				blocked = true
				break
			}
			runtime.Gosched()
		}
		if !blocked {
			khMu.Unlock()
			<-done
			t.Fatalf("%s: 저장 시점을 잡지 못함", name)
		}
		during(k2)
		khMu.Unlock()
		if err := <-done; err == nil {
			t.Fatalf("%s: 저장 중 바뀌었는데 승인됨", name)
		}
		if k, _ := knownHostKey(st, "host", 22); k != nil {
			t.Fatalf("%s: 되돌리지 않음", name)
		}
	}
}

// 4. 남은 임시 파일이 0644여도 known_hosts·key.json은 0600.
func TestSSHFilesAlways0600(t *testing.T) {
	st := t.TempDir()
	_ = os.MkdirAll(sshDir(st), 0o755)
	_ = os.WriteFile(knownHostsPath(st)+".tmp", []byte("old"), 0o644)
	_ = os.WriteFile(sshKeyInfoPath(st)+".tmp", []byte("old"), 0o644)
	if err := writeKnownHosts(st, []khLine{{Addr: khAddr("host", 22), Key: newSigner(t).PublicKey()}}); err != nil {
		t.Fatal(err)
	}
	if err := saveSSHKeyInfo(st, sshKeyInfo{Public: "ssh-ed25519 AAAA", Created: "20261210", Mac: "m"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{knownHostsPath(st), sshKeyInfoPath(st)} {
		if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s 권한 %04o", p, fi.Mode().Perm())
		}
	}
	if fi, _ := os.Stat(sshDir(st)); fi.Mode().Perm() != 0o700 {
		t.Fatalf("폴더 권한 %04o", fi.Mode().Perm())
	}
	// 읽을 때: 다른 사람 읽기만 열려 있으면 좁히고, 쓰기가 열려 있으면 믿지 않는다
	_ = os.Chmod(knownHostsPath(st), 0o644)
	if _, err := knownHostKey(st, "host", 22); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(knownHostsPath(st)); fi.Mode().Perm() != 0o600 {
		t.Fatalf("읽은 뒤 권한 %04o", fi.Mode().Perm())
	}
	_ = os.Chmod(knownHostsPath(st), 0o666)
	if _, err := knownHostKey(st, "host", 22); !errors.Is(err, errKHPerm) {
		t.Fatalf("쓰기 열린 파일을 믿음: %v", err)
	}
}

// 5. 사용자 인증에 ssh-rsa(SHA-1)를 쓰지 않는다: SHA-1만 받는 서버는 실패, rsa-sha2만 받는 서버는 성공.
func TestSSHRSAUserAuthNoSHA1(t *testing.T) {
	host := newSigner(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := ssh.NewSignerFromKey(key)
	try := func(algos []string) error {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		done := make(chan struct{})
		go func() {
			defer close(done)
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			cfg := &ssh.ServerConfig{PublicKeyAuthAlgorithms: algos, PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil }}
			cfg.AddHostKey(host)
			if sc, _, _, err := ssh.NewServerConn(c, cfg); err == nil {
				sc.Close()
			}
		}()
		cfg, err := sshClientConfig(sshSpec{State: t.TempDir(), User: "u"}, []ssh.Signer{signer}, ssh.FixedHostKey(host.PublicKey()))
		if err != nil {
			t.Fatal(err)
		}
		cl, err := ssh.Dial("tcp", ln.Addr().String(), cfg)
		if cl != nil {
			cl.Close()
		}
		<-done
		return err
	}
	if err := try([]string{ssh.KeyAlgoRSA}); err == nil {
		t.Fatal("ssh-rsa(SHA-1)만 받는 서버에 인증됨")
	}
	if err := try([]string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}); err != nil {
		t.Fatalf("rsa-sha2 서버에 실패: %v", err)
	}
}

// SSH 보관(hold-ssh)도 Railpunch 사용량의 보관 프로세스로 센다(health.go holderSock).
func TestSSHHolderCountedInHealth(t *testing.T) {
	exe := "/Applications/Railpunch.app/Contents/MacOS/hatch-server"
	cases := map[string]string{
		exe + " hold /s/a.sock 100 30 -- zsh": "/s/a.sock",
		exe + " hold-ssh /s/b.sock 100 30":    "/s/b.sock",
		exe + " hold-sshx /s/c.sock 100 30":   "",
		"/usr/bin/ssh hold-ssh /s/d.sock":     "",
	}
	for cmd, want := range cases {
		if got := holderSock(cmd, exe); got != want {
			t.Fatalf("%q → %q, 바람 %q", cmd, got, want)
		}
	}
}

// ⑤ r2 경합: 최종 재검사 전에는 승인 중인 키가 known_hosts에도 검증자에게도 보이지 않는다
// (⑤ 재현 TestAudit130SSHNoTrustBeforeFinalRecheck를 옮김).
func TestSSHNoTrustBeforeFinalRecheck(t *testing.T) {
	resetPend(t)
	state := t.TempDir()
	k1, k2 := newSigner(t).PublicKey(), newSigner(t).PublicKey()
	ev := sshHostKeyEvent{Remote: "r", Host: "host", Port: 22, Kind: "new", Type: k1.Type(), Key: sshPubString(k1), FP: ssh.FingerprintSHA256(k1)}
	sshPend.note(nil, ev)
	khMu.Lock()
	done := make(chan error, 1)
	go func() { _, err := sshPend.approve(state, "host", 22, ev.FP); done <- err }()
	buf := make([]byte, 1<<20)
	blocked := false
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		if n := runtime.Stack(buf, true); bytes.Contains(buf[:n], []byte(".knownHostAdd(")) {
			blocked = true
			break
		}
		runtime.Gosched()
	}
	if !blocked {
		khMu.Unlock()
		<-done
		t.Fatal("자리 잡기 시점을 잡지 못함")
	}
	sshPend.mu.Lock() // 최종 재검사를 붙잡아 둔다
	sshPend.m[khAddr("host", 22)].Conflict = []string{ev.FP, ssh.FingerprintSHA256(k2)}
	khMu.Unlock()
	for until := time.Now().Add(300 * time.Millisecond); time.Now().Before(until); runtime.Gosched() {
		if k, _ := knownHostKey(state, "host", 22); k != nil {
			sshPend.mu.Unlock()
			t.Fatal("최종 재검사 전에 known_hosts에 공개됨")
		}
	}
	var got []sshHostKeyEvent
	err := sshHostKeyCheck(sshSpec{State: state, Host: "host", Port: 22}, func(e sshHostKeyEvent) { got = append(got, e) }, func() bool { return false })("", nil, k1)
	sshPend.mu.Unlock()
	if err == nil {
		t.Fatal("승인 중인 키로 새 연결이 통과함")
	}
	if e := <-done; e == nil {
		t.Fatal("충돌 승인이 성공함")
	}
	if k, _ := knownHostKey(state, "host", 22); k != nil {
		t.Fatal("실패한 승인이 파일에 남음")
	}
	khMu.Lock()
	n := len(khReserved)
	khMu.Unlock()
	if n != 0 {
		t.Fatalf("자리가 풀리지 않음 %d", n)
	}
}

// 승인 중인 주소에 두 번째 승인·직접 더하기가 오면 막고, 첫 승인이 끝나면 파일에 한 줄만 남는다.
func TestSSHApproveReservedBlocksSecond(t *testing.T) {
	resetPend(t)
	state := t.TempDir()
	k1 := newSigner(t).PublicKey()
	ev := sshHostKeyEvent{Remote: "r", Host: "host", Port: 22, Kind: "new", Type: k1.Type(), Key: sshPubString(k1), FP: ssh.FingerprintSHA256(k1)}
	sshPend.note(nil, ev)
	if added, err := knownHostAdd(state, "host", 22, k1, khReserveOnly); !added || err != nil {
		t.Fatalf("자리 잡기 %v %v", added, err)
	}
	if _, err := sshPend.approve(state, "host", 22, ev.FP); !errors.Is(err, errPendConflict) {
		t.Fatalf("승인 중인데 두 번째 승인: %v", err)
	}
	if _, err := knownHostAdd(state, "host", 22, k1); !errors.Is(err, errPendConflict) {
		t.Fatalf("승인 중인데 직접 더하기: %v", err)
	}
	if k, _ := knownHostKey(state, "host", 22); k != nil {
		t.Fatal("자리만 잡았는데 파일에 있음")
	}
	knownHostRelease(khAddr("host", 22))
	if _, err := sshPend.approve(state, "host", 22, ev.FP); err != nil {
		t.Fatal(err)
	}
	lines, _ := readKnownHosts(state)
	if len(lines) != 1 {
		t.Fatalf("줄 %d", len(lines))
	}
}

// 빈 known_hosts에 첫 키를 더하면 실제로 적힌다(nil 조각을 「이미 있음」으로 읽지 않게).
func TestSSHAddToEmptyKnownHosts(t *testing.T) {
	st := t.TempDir()
	k := newSigner(t).PublicKey()
	if added, err := knownHostAdd(st, "h", 22, k); !added || err != nil {
		t.Fatalf("빈 파일에 더하기 %v %v", added, err)
	}
	if got, _ := knownHostKey(st, "h", 22); got == nil {
		t.Fatal("적히지 않음")
	}
}
