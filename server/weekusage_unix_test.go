//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// 6차 감사 ① FIFO는 열기 전에 거절하고 막히지 않는다(weekopen_unix.go O_NONBLOCK, localRegularWith).
func TestWeekUseFIFO(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	fifo := filepath.Join(e.claude, "fifo.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo 안 됨")
	}
	w := freshWeek(now)
	w.addValidPath("claude", fifo, now)
	done := make(chan bool, 1)
	go func() { _, _, p := weekNow(w, now); done <- p }()
	select {
	case p := <-done:
		if !p {
			t.Fatal("FIFO인데 partial 아님")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("FIFO에서 막힘")
	}
}

// 7차 감사 ② 허용 루트가 FIFO(또는 링크)면 열기 전에 거절하고 막히지 않는다(partial).
func TestWeekUseFIFORoot(t *testing.T) {
	now := time.Now()
	for _, agent := range []string{"claude", "codex"} {
		e := newWeekEnv(t)
		root := filepath.Dir(e.claude) // ~/.claude/projects
		if agent == "codex" {
			root = filepath.Join(e.home, ".codex", "sessions")
		}
		os.RemoveAll(root)
		if err := syscall.Mkfifo(root, 0o600); err != nil {
			t.Skip("mkfifo 안 됨")
		}
		w := freshWeek(now)
		if agent == "claude" {
			w.addValidPath("claude", filepath.Join(e.claude, "a.jsonl"), now)
		} else {
			w.addSID(sidA, now)
		}
		done := make(chan bool, 1)
		go func() { _, _, p := weekNow(w, now); done <- p }()
		select {
		case p := <-done:
			if !p {
				t.Fatalf("%s 루트가 FIFO인데 partial 아님", agent)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s 루트 FIFO에서 막힘", agent)
		}
	}
}

// 8차 감사 ② 루트는 폴더 전용으로 먼저 연다: FIFO·링크는 열기 단계에서 바로 errWeekRoot, 없으면 그대로.
func TestWeekOpenRootDirOnly(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo 안 됨")
	}
	link := filepath.Join(dir, "link")
	os.Symlink(dir, link)
	for _, p := range []string{fifo, link} {
		done := make(chan error, 1)
		go func() {
			r, err := weekOpenRoot(p)
			if r != nil {
				r.Close()
			}
			done <- err
		}()
		select {
		case err := <-done:
			if err != errWeekRoot {
				t.Fatalf("%s: %v", filepath.Base(p), err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s에서 막힘", filepath.Base(p))
		}
	}
	if _, err := weekOpenRoot(filepath.Join(dir, "none")); !weekMissing(err) {
		t.Fatalf("없는 루트 %v", err)
	}
	if r, err := weekOpenRoot(dir); err != nil {
		t.Fatal(err)
	} else {
		r.Close()
	}
}
