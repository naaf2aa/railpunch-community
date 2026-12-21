//go:build !windows

package main

// 보관 프로세스(hold-ssh)의 접속 결과 'c' 조각(remotes_result.go): 갈래, 'x'보다 앞, 다시 붙으면 다시 보냄,
// 옛 보관(‘c’ 없음)·새 보관과 옛 서버(모르는 조각은 건너뜀)가 섞여도 기다리거나 실패로 치지 않음.

import (
	"bufio"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type rawFrame struct {
	k byte
	p string
}

type rawHold struct {
	mu     sync.Mutex
	frames []rawFrame
	conn   net.Conn
}

func (r *rawHold) snap() []rawFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]rawFrame(nil), r.frames...)
}

// kinds: 조각 글자들('o'는 연달아 와도 하나로).
func (r *rawHold) kinds() string {
	var b strings.Builder
	for _, f := range r.snap() {
		if f.k == 'o' && strings.HasSuffix(b.String(), "o") {
			continue
		}
		b.WriteByte(f.k)
	}
	return b.String()
}

func (r *rawHold) waitKind(t *testing.T, k byte) rawFrame {
	t.Helper()
	for i := 0; i < 1000; i++ {
		for _, f := range r.snap() {
			if f.k == k {
				return f
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("조각 %c 없음: %s", k, r.kinds())
	return rawFrame{}
}

func dialRaw(t *testing.T, sock string) *rawHold {
	t.Helper()
	var c net.Conn
	var err error
	for i := 0; i < 200; i++ {
		if c, err = net.Dial("unix", sock); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	r := &rawHold{conn: c}
	go func() {
		br := bufio.NewReader(c)
		for {
			k, p, err := readFrame(br)
			if err != nil {
				return
			}
			r.mu.Lock()
			r.frames = append(r.frames, rawFrame{k, string(p)})
			r.mu.Unlock()
		}
	}()
	t.Cleanup(func() { c.Close() })
	return r
}

func startRawHold(t *testing.T, sp sshSpec, mac ssh.Signer) (string, *rawHold) {
	t.Helper()
	sock := filepath.Join(shortSockDir(t), "h.sock")
	go sshHold(sock, sp, 80, 24, func() (ssh.Signer, error) { return mac, nil }, "")
	return sock, dialRaw(t, sock)
}

func resultOf(t *testing.T, f rawFrame) string {
	t.Helper()
	k, _, ok := sshResultParse([]byte(f.p), time.Now())
	if !ok {
		t.Fatalf("'c' 조각을 읽지 못함: %q", f.p)
	}
	return k
}

func TestSSHHoldResultFrames(t *testing.T) {
	resetPend(t)
	mac := newSigner(t)

	t.Run("ok", func(t *testing.T) {
		hostKey := newSigner(t)
		srv := newTSrv(t, hostKey, mac.PublicKey())
		sp := tSpec(t, srv, "railpunch")
		tApprove(t, &sp, hostKey.PublicKey())
		sock, r := startRawHold(t, sp, mac)
		if k := resultOf(t, r.waitKind(t, 'c')); k != "ok" {
			t.Fatalf("성공인데 %s", k)
		}
		// 서버를 다시 켠 것처럼 다시 붙으면 'c'를 다시 받는다(아직 'x' 없음).
		r2 := dialRaw(t, sock)
		if k := resultOf(t, r2.waitKind(t, 'c')); k != "ok" || strings.Contains(r2.kinds(), "x") {
			t.Fatalf("다시 붙음 %s %s", k, r2.kinds())
		}
		_ = writeFrame(r2.conn, 'k', nil) // 사람이 끝냄: 실패 'c'를 더 보내지 않는다
		r2.waitKind(t, 'x')
		n := 0
		for _, f := range r2.snap() {
			if f.k == 'c' {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("'c'가 %d번: %s", n, r2.kinds())
		}
	})

	t.Run("auth", func(t *testing.T) {
		hostKey := newSigner(t)
		srv := newTSrv(t, hostKey) // 어떤 키도 허락하지 않음
		sp := tSpec(t, srv, "railpunch")
		tApprove(t, &sp, hostKey.PublicKey())
		sock, r := startRawHold(t, sp, mac)
		r.waitKind(t, 'x')
		if k := resultOf(t, r.waitKind(t, 'c')); k != "auth" {
			t.Fatalf("인증 거부인데 %s", k)
		}
		if ks := r.kinds(); !strings.HasSuffix(ks, "cex") {
			t.Fatalf("조각 차례 %s(c → e → x 여야 함)", ks)
		}
		if e := r.waitKind(t, 'e'); e.p != "connect-failed" { // 끝 이유 낱말은 그대로(화면 글 바뀌지 않음)
			t.Fatalf("끝 이유 %q", e.p)
		}
		// 끝난 뒤 다시 붙어도 o → c → e → x(‘x’ 뒤에는 없음).
		r2 := dialRaw(t, sock)
		r2.waitKind(t, 'x')
		if ks := r2.kinds(); ks != "ocex" {
			t.Fatalf("끝난 뒤 다시 붙음 %s", ks)
		}
	})

	t.Run("unreachable", func(t *testing.T) {
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		sp := sshSpec{Remote: "rm1", Host: "127.0.0.1", Port: port, User: "qa", Auth: "railpunch", State: t.TempDir()}
		_, r := startRawHold(t, sp, mac)
		r.waitKind(t, 'x')
		if k := resultOf(t, r.waitKind(t, 'c')); k != "unreachable" {
			t.Fatalf("닫힌 포트인데 %s", k)
		}
	})

	t.Run("killed-while-waiting", func(t *testing.T) { // 승인을 기다리다 사람이 끝냄: 실패로 적지 않는다(검토 nit)
		hostKey := newSigner(t)
		srv := newTSrv(t, hostKey, mac.PublicKey())
		sp := tSpec(t, srv, "railpunch") // 처음 보는 키 → 대기
		_, r := startRawHold(t, sp, mac)
		r.waitKind(t, 'h')
		_ = writeFrame(r.conn, 'k', nil)
		r.waitKind(t, 'x')
		time.Sleep(50 * time.Millisecond)
		if strings.Contains(r.kinds(), "c") {
			t.Fatalf("사람이 끝냈는데 'c': %s", r.kinds())
		}
	})

	t.Run("hostkey", func(t *testing.T) {
		hostKey, oldKey := newSigner(t), newSigner(t)
		srv := newTSrv(t, hostKey, mac.PublicKey())
		sp := tSpec(t, srv, "railpunch")
		tApprove(t, &sp, oldKey.PublicKey())
		_, r := startRawHold(t, sp, mac)
		r.waitKind(t, 'x')
		if k := resultOf(t, r.waitKind(t, 'c')); k != "hostkey" {
			t.Fatalf("바뀐 키인데 %s", k)
		}
	})
}

// 새 서버(heldTerm)가 받는 쪽: 'c'는 출력 없이 넘기고, 모르는 조각은 건너뛴다(옛 서버가 'c'를 건너뛰는 것과 같은 길).
// 옛 보관처럼 'c' 없이 끝나도 결과 없음으로 끝날 뿐 기다리지 않는다.
func TestHeldTermResultMix(t *testing.T) {
	feed := func(t *testing.T, frames []rawFrame) (*heldTerm, string) {
		sock := filepath.Join(shortSockDir(t), "f.sock")
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			for _, f := range frames {
				_ = writeFrame(c, f.k, []byte(f.p))
			}
			time.Sleep(200 * time.Millisecond)
			c.Close()
		}()
		term, err := attachHeld(sock)
		if err != nil {
			t.Fatal(err)
		}
		ht := term.(*heldTerm)
		var out strings.Builder
		var got []string
		done := make(chan struct{})
		go func() {
			defer close(done)
			b := make([]byte, 1024)
			for {
				n, err := ht.Read(b)
				out.Write(b[:n])
				if k, _, ok := ht.TakeResult(); ok {
					got = append(got, k)
				}
				if err != nil {
					return
				}
			}
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("끝나지 않음(결과를 기다림?)")
		}
		return ht, out.String() + "|" + strings.Join(got, ",")
	}
	ok := string(sshResultFrame("ok", time.Now()))
	x := string([]byte{0, 0, 0, 0})

	// 새 보관 + 새 서버
	if _, s := feed(t, []rawFrame{{'o', "hi"}, {'c', ok}, {'o', "$ "}, {'x', x}}); s != "hi$ |ok" {
		t.Fatalf("새·새 %q", s)
	}
	// 옛 보관(‘c’ 없음) + 새 서버: 결과 없음, 끝은 그대로
	ht, s := feed(t, []rawFrame{{'o', "hi"}, {'e', "connect-failed"}, {'x', x}})
	if s != "hi|" || ht.EndReason() != "connect-failed" {
		t.Fatalf("옛 보관 %q %q", s, ht.EndReason())
	}
	// 모르는 조각('Z')과 틀린 'c'는 건너뛴다: 옛 서버의 heldTerm도 switch에 default가 없어 'c'를 이렇게 건너뛴다
	if _, s := feed(t, []rawFrame{{'Z', "?"}, {'c', `{"r":"evil"}`}, {'o', "a"}, {'x', x}}); s != "a|" {
		t.Fatalf("모르는 조각 %q", s)
	}
}

// 서버 세션 pump까지: 진짜 보관의 'c'가 onRemote(→ 원격지 기록)로 넘어간다.
func TestSSHSessionPumpRecordsResult(t *testing.T) {
	resetPend(t)
	mac, hostKey := newSigner(t), newSigner(t)
	srv := newTSrv(t, hostKey, mac.PublicKey())
	sp := tSpec(t, srv, "railpunch")
	tApprove(t, &sp, hostKey.PublicKey())
	sock := filepath.Join(shortSockDir(t), "h.sock")
	go sshHold(sock, sp, 80, 24, func() (ssh.Signer, error) { return mac, nil }, "")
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
	got := make(chan string, 4)
	sess := &Session{ID: "R-1", Agent: sshAgentKind, Remote: "rm1", term: term, subs: map[chan struct{}]struct{}{}, cols: 80, rows: 24}
	sess.setOnRemote(func(k string, _ time.Time) { got <- k })
	go sess.pump()
	t.Cleanup(func() { term.Kill(); term.Close() })
	select {
	case k := <-got:
		if k != "ok" {
			t.Fatalf("결과 %s", k)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("pump가 결과를 넘기지 않음")
	}
}
