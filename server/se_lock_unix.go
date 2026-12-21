//go:build !windows

package main

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Secure Enclave 서명 차례(실기 C1 12/10): macOS는 동시에 뜬 사용자 확인 가운데 앞의 것을
// 「Canceled by another authentication」(LAError -4)로 취소한다. 그룹 열기·[모두 접속]으로 se 원격지를 여러 개
// 같이 열면 하나만 살아남았다. 보관 프로세스(hold-ssh)는 원격지마다 따로 뜨므로 프로세스 사이 잠금(flock)으로
// SE 서명을 한 번에 하나씩 한다. 4317과 시험 서버가 같은 키체인 항목·같은 확인 창을 쓰므로 잠금도 사용자에 하나.
// flock은 프로세스가 죽으면 커널이 풀어 준다(남은 잠금으로 막히지 않음). 파일 내용은 비어 있다.

var (
	seQueueWait = 10 * time.Minute       // 차례 기다림 한도: 점프 원격지 5개(확인 10번, 한 번 60초까지)도 덮는다
	seQueuePoll = 200 * time.Millisecond // LOCK_NB를 다시 시도하는 간격
	seLockPath  = seDefaultLockPath      // 시험에서 바꾼다
)

// seDefaultLockPath: ~/Library/Application Support/Railpunch/se-sign.lock(HOME이 없으면 계정 정보의 홈).
func seDefaultLockPath() (string, error) {
	home := os.Getenv("HOME")
	if home == "" {
		u, err := user.Current()
		if err != nil || u.HomeDir == "" {
			return "", errors.New("no home")
		}
		home = u.HomeDir
	}
	return filepath.Join(home, "Library", "Application Support", "Railpunch", "se-sign.lock"), nil
}

// seLock: f는 mu로 지킨다. 점프 접속에서 dial이 먼저 끝나 close한 뒤에도 승인 대기 goroutine이 relock할 수 있어,
// 닫힌 fd(번호가 다시 쓰였을 수 있음)에 flock하지 않게 한다(⑥ 감사 12/10 nit 1).
type seLock struct {
	mu sync.Mutex
	f  *os.File
}

// errSELockBroken: flock 자체가 안 되는 파일(ENOTSUP·ENOLCK 등). 처음이면 잠금 없이 이어 간다.
var errSELockBroken = errors.New("se lock broken")

// seLockWait: 차례가 올 때까지 기다려 잠근다. 바로 못 잠그면 onWait를 한 번 부른다.
// stop이 닫히거나 한도가 지나면 seErr("interrupted"). 잠금 파일을 쓸 수 없으면(홈 없음·링크·남의 파일)
// 잠금 없이 (nil, nil) — 예전처럼 동시에 확인이 뜰 수는 있어도, 잠금 때문에 접속이 막히지는 않게.
func seLockWait(stop <-chan struct{}, wait time.Duration, onWait func()) (*seLock, error) {
	p, err := seLockPath()
	if err != nil {
		return nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, nil
	}
	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, nil
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !seOwnerOK(fi) {
		f.Close()
		return nil, nil
	}
	if fi.Mode().Perm() != 0o600 {
		_ = f.Chmod(0o600)
	}
	l := &seLock{f: f}
	switch err := l.try(); {
	case err == nil:
		return l, nil
	case errors.Is(err, errSELockBroken): // 처음부터 flock이 안 되면 잠금 없이(⑥ nit 2)
		l.close()
		return nil, nil
	}
	if onWait != nil {
		onWait()
	}
	if err := l.lock(stop, wait); err != nil {
		l.close()
		if errors.Is(err, errSELockBroken) {
			return nil, nil
		}
		return nil, err
	}
	return l, nil
}

// try: LOCK_NB 한 번. 잡았으면 nil, 남이 쥐고 있으면 EWOULDBLOCK, 닫혔으면 interrupted, flock이 안 되면 errSELockBroken.
func (l *seLock) try() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return seErr("interrupted")
	}
	err := syscall.Flock(int(l.f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, syscall.EWOULDBLOCK), errors.Is(err, syscall.EINTR):
		return syscall.EWOULDBLOCK
	}
	return errSELockBroken
}

func (l *seLock) lock(stop <-chan struct{}, wait time.Duration) error {
	if l == nil {
		return nil
	}
	deadline := time.Now().Add(wait)
	for {
		err := l.try()
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err // nil(잡음)·interrupted(닫힘)·errSELockBroken
		}
		if !time.Now().Before(deadline) {
			return seErr("interrupted")
		}
		select {
		case <-stop:
			return seErr("interrupted")
		case <-time.After(seQueuePoll):
		}
	}
}

func (l *seLock) unlock() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	}
}

// close: 풀고 닫는다(여러 번 불러도 되고, 다른 goroutine의 lock·unlock과 겹쳐도 된다).
func (l *seLock) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	l.f.Close()
	l.f = nil
}
