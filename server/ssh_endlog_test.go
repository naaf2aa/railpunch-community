//go:build !windows

package main

// 원격 세션 끝 로그와 SE 서명 실패 끝 이유(실기 C1: 동시 서명 둘 가운데 하나를 취소, 그 세션 로그에 흔적이 없었음).

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"io"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// c1Signer: 다른 접속도 서명에 들어올 때까지 1초까지 기다렸다 답한다(동시 서명). 한도를 두는 까닭: ⑧ 판이
// SE 접속을 프로세스 사이 잠금으로 하나씩 하게 되면 두 번째는 첫 번째가 끝난 뒤에야 들어온다(그때도 결과는 같아야 함).
// deny면 도우미가 취소("denied")를 돌려준 것처럼 seError.
type c1Signer struct {
	ssh.Signer
	deny bool
	bar  *c1Barrier
}

type c1Barrier struct {
	mu   sync.Mutex
	n    int
	both chan struct{}
}

func (b *c1Barrier) arrive() {
	b.mu.Lock()
	b.n++
	if b.n == 2 {
		close(b.both)
	}
	b.mu.Unlock()
	select {
	case <-b.both:
	case <-time.After(time.Second):
	}
}

func (c c1Signer) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	c.bar.arrive()
	if c.deny {
		return nil, seErr("denied")
	}
	return c.Signer.Sign(r, data)
}

// holdSession: 보관 프로세스를 띄워 붙인 heldTerm을 원격 세션(Session)으로 감싸 pump를 돌린다.
func holdSession(t *testing.T, id, remote string, sp sshSpec) (*Session, chan struct{}) {
	t.Helper()
	sock := filepath.Join(shortSockDir(t), "h.sock")
	go sshHold(sock, sp, 80, 24, func() (ssh.Signer, error) { return nil, errSSHKeyNone }, "")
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
	s := &Session{ID: id, Agent: "ssh", Remote: remote, subs: map[chan struct{}]struct{}{}}
	s.term = term
	done := make(chan struct{})
	go func() { s.pump(); close(done) }()
	t.Cleanup(func() { term.Kill(); term.Close(); <-done })
	return s, done
}

func TestSSHEndLogAndSEConcurrentCancel(t *testing.T) {
	resetPend(t)
	var logBuf bytes.Buffer
	var logMu sync.Mutex
	oldOut, oldFlags := log.Writer(), log.Flags()
	log.SetOutput(writerFunc(func(p []byte) (int, error) { logMu.Lock(); defer logMu.Unlock(); return logBuf.Write(p) }))
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(oldOut); log.SetFlags(oldFlags) })

	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	inner, _ := ssh.NewSignerFromKey(k)
	bar := &c1Barrier{both: make(chan struct{})}
	old := sshSESignerFn
	sshSESignerFn = func(label string) (ssh.Signer, error) {
		return c1Signer{Signer: inner, deny: strings.Contains(label, "취소"), bar: bar}, nil
	}
	t.Cleanup(func() { sshSESignerFn = old })

	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey, inner.PublicKey())
	spOK := tSpec(t, srv, "se")
	spOK.Name = "그대로"
	spNo := tSpec(t, srv, "se")
	spNo.Name = "취소"
	tApprove(t, &spOK, hostKey.PublicKey())
	tApprove(t, &spNo, hostKey.PublicKey())
	sOK, doneOK := holdSession(t, "R-1", "0123456789abcdef", spOK)
	sNo, doneNo := holdSession(t, "R-2", "fedcba9876543210", spNo)

	select {
	case <-doneNo:
	case <-time.After(10 * time.Second):
		t.Fatal("취소한 세션이 끝나지 않음")
	}
	sNo.mu.Lock()
	reason, code, exited := sNo.EndReason, sNo.ExitCode, sNo.Exited
	sNo.mu.Unlock()
	if !exited || reason != "se-denied" || code != 255 {
		t.Fatalf("취소한 세션 끝 %v 이유 %q 코드 %d", exited, reason, code)
	}
	// 다른 세션은 그대로 붙어 있다(취소가 옮지 않음)
	for i := 0; ; i++ {
		sOK.mu.Lock()
		ok, ex := bytes.Contains(sOK.buf, []byte("READY")), sOK.Exited
		sOK.mu.Unlock()
		if ok {
			break
		}
		if ex || i > 500 {
			t.Fatalf("함께 서명한 세션이 붙지 않음 (끝 %v, 이유 %q)", ex, sOK.EndReason)
		}
		time.Sleep(10 * time.Millisecond)
	}
	sOK.term.Kill()
	<-doneOK

	logMu.Lock()
	out := logBuf.String()
	logMu.Unlock()
	if !strings.Contains(out, "SSH 세션 끝 R-2 (원격지 fedcba9876543210, 끝 이유 se-denied, 종료 코드 255)\n") {
		t.Fatalf("취소한 세션 로그 없음:\n%s", out)
	}
	if !strings.Contains(out, "SSH 세션 끝 R-1 (원격지 0123456789abcdef, 끝 이유 ") {
		t.Fatalf("붙었던 세션 끝 로그 없음:\n%s", out)
	}
	for _, leak := range []string{"취소", "그대로", spOK.Host + ":", spOK.User + "@"} {
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "SSH 세션 끝") && strings.Contains(l, leak) {
				t.Fatalf("끝 로그에 이름·주소 원문 %q: %s", leak, l)
			}
		}
	}
}

// 원격이 스스로 끝나 이유가 비면 「-」, 코드 꼴이 아닌 이유는 따옴표로 감싼다, 원격 세션이 아니면 끝 로그를 남기지 않는다.
func TestSSHEndLogDashAndLocal(t *testing.T) {
	var logBuf bytes.Buffer
	var logMu sync.Mutex
	oldOut, oldFlags := log.Writer(), log.Flags()
	log.SetOutput(writerFunc(func(p []byte) (int, error) { logMu.Lock(); defer logMu.Unlock(); return logBuf.Write(p) }))
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(oldOut); log.SetFlags(oldFlags) })
	for _, s := range []*Session{
		{ID: "R-3", Agent: "ssh", Remote: "0123456789abcdef", subs: map[chan struct{}]struct{}{}},
		{ID: "D-4", Agent: "zsh", subs: map[chan struct{}]struct{}{}},
		{ID: "R-5", Agent: "ssh", Remote: "0123456789abcdef", subs: map[chan struct{}]struct{}{}},
	} {
		ft := &fakeEndTerm{done: make(chan struct{})}
		s.term = ft
		if s.ID == "R-5" {
			s.term = reasonTerm{ft, "x\n가 끝"}
		}
		close(ft.done)
		s.pump()
	}
	logMu.Lock()
	got := logBuf.String()
	logMu.Unlock()
	if got != "SSH 세션 끝 R-3 (원격지 0123456789abcdef, 끝 이유 -, 종료 코드 0)\n"+`SSH 세션 끝 R-5 (원격지 0123456789abcdef, 끝 이유 "x\n가 끝", 종료 코드 0)`+"\n" {
		t.Fatalf("로그 %q", got)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

type reasonTerm struct {
	*fakeEndTerm
	reason string
}

func (r reasonTerm) EndReason() string { return r.reason }
