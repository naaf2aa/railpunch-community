package main

import (
	"bytes"
	"io"
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "hold" {
		runHolder(os.Args[2:])
		return
	}
	os.Exit(m.Run())
}

func TestWindowsConPTY(t *testing.T) {
	for _, kill := range []bool{false, true} {
		term, _, err := openTerminal(t.TempDir(), "preview", []string{"powershell.exe", "-NoLogo", "-NoProfile", "-Command", psUTF8 + " [Console]::WriteLine(('RP-' + $env:RP_PROBE)); $line=[Console]::ReadLine(); if ($line -eq $env:RP_PROBE) {exit 7}; exit 8"}, t.TempDir(), append(os.Environ(), "RP_PROBE=한글"), 100, 30)
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		if err = term.Resize(110, 31); err != nil {
			t.Fatal(err)
		}
		ready := make(chan struct{})
		done := make(chan int, 1)
		go func() {
			var out bytes.Buffer
			buf := make([]byte, 4096)
			for {
				n, err := term.Read(buf)
				out.Write(buf[:n])
				if bytes.Contains(out.Bytes(), []byte("RP-한글")) {
					close(ready)
					break
				}
				if err != nil {
					return
				}
			}
			io.Copy(io.Discard, term)
			done <- term.Wait()
		}()
		select {
		case <-ready:
		case <-time.After(20 * time.Second):
			t.Fatal("PowerShell output timeout")
		}
		if kill {
			term.Kill()
		} else if _, err = term.Write([]byte("한글\r")); err != nil {
			t.Fatal(err)
		}
		select {
		case code := <-done:
			if !kill && code != 7 {
				t.Fatalf("exit %d", code)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("exit timeout")
		}
	}
}

func TestWindowsReconnect(t *testing.T) {
	if _, err := attachHeld(`\\other\pipe\malicious`); err == nil {
		t.Fatal("accepted nonlocal address")
	}
	dir := t.TempDir()
	first, sock, err := openTerminal(dir, "reconnect", []string{"powershell.exe", "-NoLogo", "-NoProfile", "-Command", psUTF8 + " [Console]::WriteLine('before-detach'); $v=[Console]::ReadLine(); if ($v -eq '재접속') {exit 13}; exit 9"}, dir, os.Environ(), 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	if sock == "" {
		t.Fatal("missing endpoint")
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := attachHeld(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	defer next.Kill()
	done := make(chan int, 1)
	go func() {
		var transcript bytes.Buffer
		b := make([]byte, 4096)
		for {
			n, e := next.Read(b)
			transcript.Write(b[:n])
			if bytes.Contains(transcript.Bytes(), []byte("before-detach")) {
				break
			}
			if e != nil {
				done <- -2
				return
			}
		}
		if _, e := next.Write([]byte("재접속\r")); e != nil {
			done <- -3
			return
		}
		io.Copy(io.Discard, next)
		done <- next.Wait()
	}()
	select {
	case code := <-done:
		if code != 13 {
			t.Fatalf("reconnect code=%d", code)
		}
	case <-time.After(50 * time.Second):
		t.Fatal("reconnect timeout")
	}
}
