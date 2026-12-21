//go:build !windows

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// 시험은 사용자 홈의 잠금 파일을 만들지 않는다(이 프로세스 전용 임시 경로).
func init() {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("rp-se-lock-test-%d", os.Getpid()))
	seLockPath = func() (string, error) { return filepath.Join(dir, "se-sign.lock"), nil }
}

func useLockPath(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "sub", "se-sign.lock")
	old := seLockPath
	seLockPath = func() (string, error) { return p, nil }
	t.Cleanup(func() { seLockPath = old })
	return p
}

func isInterruptedErr(err error) bool {
	var e *seError
	return errors.As(err, &e) && e.Code == "interrupted" && seReason(err) == "se-interrupted"
}

// 한 번에 하나: 앞의 잠금이 있으면 기다리다 한도에서 interrupted, 풀리면 다음이 잡는다. 파일은 0600.
func TestSELockQueue(t *testing.T) {
	p := useLockPath(t)
	l1, err := seLockWait(nil, time.Second, nil)
	if err != nil || l1 == nil {
		t.Fatalf("첫 잠금 %v %v", l1, err)
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("잠금 파일 %v %v", fi, err)
	}
	if fi, _ := os.Stat(filepath.Dir(p)); fi.Mode().Perm() != 0o700 {
		t.Fatalf("폴더 권한 %v", fi.Mode().Perm())
	}
	waited := 0
	start := time.Now()
	l2, err := seLockWait(nil, 300*time.Millisecond, func() { waited++ })
	if l2 != nil || !isInterruptedErr(err) || waited != 1 || time.Since(start) < 300*time.Millisecond {
		t.Fatalf("기다림 한도: %v %v waited=%d", l2, err, waited)
	}
	// 기다리는 중 앞이 풀리면 이어 잡는다
	go func() { time.Sleep(300 * time.Millisecond); l1.close() }()
	l3, err := seLockWait(nil, 5*time.Second, nil)
	if err != nil || l3 == nil {
		t.Fatalf("풀린 뒤 %v %v", l3, err)
	}
	// 끄기(stop)는 바로 interrupted
	stop := make(chan struct{})
	close(stop)
	if l4, err := seLockWait(stop, time.Minute, nil); l4 != nil || !isInterruptedErr(err) {
		t.Fatalf("stop %v %v", l4, err)
	}
	l3.close()
	l3.close() // 두 번 불러도 됨
}

// 잡은 프로세스가 죽으면 커널이 푼다(남은 잠금으로 막히지 않음).
func TestSELockReleasedOnDeath(t *testing.T) {
	p := useLockPath(t)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	// 자식 프로세스(이 시험 실행 파일)가 잠그고 신호를 준 뒤 기다린다 → 죽인다
	cmd := exec.Command(os.Args[0], "-test.run=^TestSELockChild$")
	cmd.Env = append(os.Environ(), "RP_SE_LOCK_CHILD="+p)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, _ := out.Read(buf)
	if !strings.Contains(string(buf[:n]), "LOCKED") {
		_ = cmd.Process.Kill()
		t.Fatalf("자식 %q", buf[:n])
	}
	if l, err := seLockWait(nil, 200*time.Millisecond, nil); l != nil || !isInterruptedErr(err) {
		t.Fatalf("자식이 잡은 동안 %v %v", l, err)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	l, err := seLockWait(nil, 2*time.Second, nil)
	if err != nil || l == nil {
		t.Fatalf("자식이 죽은 뒤 %v %v", l, err)
	}
	l.close()
}

func TestSELockChild(t *testing.T) {
	p := os.Getenv("RP_SE_LOCK_CHILD")
	if p == "" {
		t.Skip("자식 프로세스용")
	}
	seLockPath = func() (string, error) { return p, nil }
	l, err := seLockWait(nil, time.Second, nil)
	if err != nil || l == nil {
		os.Exit(3)
	}
	fmt.Println("LOCKED")
	time.Sleep(time.Minute)
	os.Exit(0)
}

// 잠금 파일을 쓸 수 없으면(링크 등) 잠금 없이 이어 간다: 잠금 때문에 접속이 막히지 않는다.
func TestSELockFailOpen(t *testing.T) {
	p := useLockPath(t)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "x"), p); err != nil {
		t.Fatal(err)
	}
	if l, err := seLockWait(nil, time.Second, nil); l != nil || err != nil {
		t.Fatalf("링크 %v %v", l, err)
	}
}

// 보관 프로세스는 접속(서명) 동안 잠금을 쥐고, 끝나면 푼다. 다른 쪽이 쥐고 있으면 기다렸다가 「다시 열어 주세요」로 끝난다.
func TestSEHoldUsesLock(t *testing.T) {
	useLockPath(t)
	resetPend(t)
	useFakeSEHelper(t)
	v, pub := fakeSEValue(t, 'o', false)
	useSEValue(t, v, nil)
	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey, pub)
	sp := tSpec(t, srv, "se")
	tApprove(t, &sp, hostKey.PublicKey())
	held := make(chan bool, 1)
	inner := sshSESignerFn
	sshSESignerFn = func(label string) (ssh.Signer, error) {
		s, err := inner(label)
		if err != nil {
			return nil, err
		}
		return lockProbeSigner{s, held}, nil
	}
	h := startHold(t, sp, newSigner(t), "")
	h.waitOut(t, "READY")
	if !<-held {
		t.Fatal("서명하는 동안 잠금이 없었음")
	}
	// 접속 뒤에는 풀려 있다
	l, err := seLockWait(nil, time.Second, nil)
	if err != nil || l == nil {
		t.Fatalf("접속 뒤 잠금 %v %v", l, err)
	}
	// 쥐고 있는 동안 연 다른 se 세션은 기다리다 se-interrupted
	old := seQueueWait
	seQueueWait = 300 * time.Millisecond
	t.Cleanup(func() { seQueueWait = old })
	sp2 := tSpec(t, srv, "se")
	tApprove(t, &sp2, hostKey.PublicKey())
	h2 := startHold(t, sp2, newSigner(t), "")
	if code := h2.waitCode(t); code != 255 || h2.term.EndReason() != "se-interrupted" {
		t.Fatalf("코드 %d 이유 %q", code, h2.term.EndReason())
	}
	h2.waitOut(t, "다른 원격지의 Mac 확인이 끝나기를 기다리는 중")
	h2.waitOut(t, "다시 열어 주세요")
	l.close()
}

// lockProbeSigner: 서명하는 순간 잠금이 쥐여 있는지(같은 파일을 LOCK_NB로 못 잡는지) 기록한다.
type lockProbeSigner struct {
	ssh.Signer
	held chan bool
}

func (s lockProbeSigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	l, err := seLockWait(nil, 0, nil)
	busy := l == nil && isInterruptedErr(err)
	l.close()
	select {
	case s.held <- busy:
	default:
	}
	return s.Signer.Sign(r, data)
}

// close와 다른 goroutine의 lock이 겹쳐도 race가 없고, 닫힌 뒤의 lock은 잡지 않고 interrupted(⑥ nit 1).
func TestSELockCloseWhileRelock(t *testing.T) {
	useLockPath(t)
	other, err := seLockWait(nil, time.Second, nil)
	if err != nil || other == nil {
		t.Fatal(err)
	}
	l, err := seLockWait(nil, 0, nil) // 바로 못 잡음
	if l != nil || !isInterruptedErr(err) {
		t.Fatalf("%v %v", l, err)
	}
	// 직접 만든 잠금을 하나 더 열어 relock을 흉내 낸다
	mine, err := seLockWaitFile(t)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- mine.lock(nil, 2*time.Second) }()
	time.Sleep(50 * time.Millisecond)
	mine.close()
	other.close()
	if err := <-done; !isInterruptedErr(err) {
		t.Fatalf("닫힌 뒤 lock %v", err)
	}
	// 닫힌 잠금이 아무것도 쥐고 있지 않다
	l2, err := seLockWait(nil, time.Second, nil)
	if err != nil || l2 == nil {
		t.Fatalf("뒤 %v %v", l2, err)
	}
	l2.close()
}

// seLockWaitFile: 잠그지 않은 seLock(파일만 연 것).
func seLockWaitFile(t *testing.T) (*seLock, error) {
	p, _ := seLockPath()
	f, err := os.OpenFile(p, os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	return &seLock{f: f}, nil
}

// 호스트 키 승인을 기다리는 동안은 잠금을 풀고, 승인 뒤 차례를 다시 못 잡으면 끝 이유는 se-interrupted(⑥ nit 3).
func TestSEHoldRelockAfterApprove(t *testing.T) {
	useLockPath(t)
	resetPend(t)
	useFakeSEHelper(t)
	v, pub := fakeSEValue(t, 'o', false)
	useSEValue(t, v, nil)
	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey, pub)
	sp := tSpec(t, srv, "se")
	h := startHold(t, sp, newSigner(t), "")
	pv := waitPend(t, "new")
	h.waitOut(t, "처음 보는 호스트 키")
	// 승인을 기다리는 동안 풀려 있다: 다른 쪽이 잡을 수 있다
	other, err := seLockWait(nil, 2*time.Second, nil)
	if err != nil || other == nil {
		t.Fatalf("승인 대기 중 잠금 %v %v", other, err)
	}
	defer other.close()
	old := seQueueWait
	seQueueWait = 300 * time.Millisecond
	t.Cleanup(func() { seQueueWait = old })
	if _, err := sshPend.approve(sp.State, sp.Host, sp.Port, pv.FP); err != nil {
		t.Fatal(err)
	}
	if code := h.waitCode(t); code != 255 || h.term.EndReason() != "se-interrupted" {
		t.Fatalf("코드 %d 이유 %q", code, h.term.EndReason())
	}
	h.waitOut(t, "다시 열어 주세요")
}
