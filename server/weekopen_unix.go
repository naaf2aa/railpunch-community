//go:build !windows

package main

import (
	"errors"
	"os"
	"syscall"
)

// weekOpenFile: 이번 주 토큰 원문의 마지막 이름을 링크를 따라가지 않고, 일반 파일이 아닌 것(FIFO)에 막히지 않게 연다.
// 부르는 쪽(localRegularWith)이 열기 전에 일반 파일인지 보고, 연 뒤 같은 일반 파일인지 다시 본다.
func weekOpenFile(dir *os.Root, name string) (*os.File, error) {
	return dir.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

// weekOpenRoot: 허용 루트를 폴더 전용으로(O_DIRECTORY|O_NOFOLLOW|O_NONBLOCK, localChildDir와 같은 방식) 먼저 연 뒤 그 경로로
// os.OpenRoot를 하고 같은 폴더인지 본다. 사이에 FIFO·링크로 바뀌면 열기 단계에서 실패한다(errWeekRoot, 없으면 그대로).
func weekOpenRoot(p string) (*os.Root, error) {
	fd, err := syscall.Open(p, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
			return nil, errWeekRoot
		}
		return nil, &os.PathError{Op: "open", Path: p, Err: err}
	}
	dir := os.NewFile(uintptr(fd), p)
	defer dir.Close()
	want, err := dir.Stat()
	if err != nil || !want.IsDir() {
		return nil, errWeekRoot
	}
	r, err := os.OpenRoot(p)
	if err != nil {
		return nil, err
	}
	if got, err := r.Stat("."); err != nil || !os.SameFile(want, got) {
		r.Close()
		return nil, errWeekRoot
	}
	return r, nil
}
