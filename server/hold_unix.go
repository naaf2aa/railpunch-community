//go:build !windows

package main

import (
	"bufio"
	"crypto/sha1"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// 서버를 다시 켜도 세션이 살아 있게, 세션마다 "보관 프로세스"(hatch-server hold …)를 따로 띄운다.
// 보관 프로세스는 서버와 다른 프로세스 그룹(setsid)이라 서버가 죽어도 남는다.
// 가상 터미널과 최근 출력을 쥐고 유닉스 소켓으로 서버를 기다린다. 서버는 붙었다 떨어지기만 한다.
//
// 소켓에서 오가는 조각: [종류 1바이트][길이 4바이트][내용]
//   서버 → 보관: 'i' 입력, 'r' 크기(cols, rows 각 2바이트), 'k' 끝내기
//   보관 → 서버: 'o' 출력(붙자마자 최근 출력 전체를 먼저 보냄), 'x' 끝남(종료 코드 4바이트)
// 프로그램이 끝난 뒤에도 보관 프로세스는 1시간 동안 남아, 서버가 와서 끝남을 받아 가면 사라진다.

func sockPath(dir, id string) string {
	sum := sha1.Sum([]byte(dir + "\x00" + id))
	name := fmt.Sprintf("%x.sock", sum[:8])
	p := filepath.Join(dir, "sock", name)
	if len(p) > 100 { // 유닉스 소켓 주소는 104바이트까지라, 상태 폴더 경로가 길면 짧은 곳에 둔다
		p = filepath.Join("/tmp", fmt.Sprintf("railpunch-%d", os.Getuid()), name)
	}
	return p
}

// safeSockDir는 소켓 폴더를 만들거나 확인한다. /tmp처럼 남도 쓰는 곳에 다른 사용자가 미리 만들어 둔
// 폴더(또는 심볼릭 링크)면 소켓을 가로챌 수 있으니 거절한다: 내 소유, 진짜 폴더, 권한 0700이어야 한다.
func safeSockDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || !ok || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s 폴더가 내 것이 아닙니다. 지우고 다시 켜 주세요", dir)
	}
	if fi.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// runHolder는 보관 프로세스의 본체다. 인자: 소켓 cols rows -- 프로그램 인자…
func runHolder(a []string) {
	if len(a) < 5 || a[3] != "--" {
		fmt.Fprintln(os.Stderr, "사용법: hold <소켓> <cols> <rows> -- <프로그램>…")
		os.Exit(2)
	}
	sock := a[0]
	cols, _ := strconv.Atoi(a[1])
	rows, _ := strconv.Atoi(a[2])
	cmd := exec.Command(a[4], a[5:]...)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = cmd.Process.Kill()
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = os.Chmod(sock, 0o600)
	quit := func() { _ = os.Remove(sock); os.Exit(0) }

	wait := func() int {
		c := 0
		if err := cmd.Wait(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				c = ee.ExitCode()
			} else {
				c = -1
			}
		}
		return c
	}
	kill := func() {
		if cmd.Process != nil {
			pg := -cmd.Process.Pid // pty.Start가 setsid를 해서 프로그램이 자기 그룹의 우두머리다
			_ = syscall.Kill(pg, syscall.SIGHUP)
			time.AfterFunc(2*time.Second, func() { _ = syscall.Kill(pg, syscall.SIGKILL) })
		}
	}
	resize := func(cols, rows uint16) { _ = pty.Setsize(f, &pty.Winsize{Cols: cols, Rows: rows}) }
	serveHolder(ln, f, wait, resize, kill, quit)
}

func attachHeld(sock string) (Terminal, error) {
	if err := safeSockDir(filepath.Dir(sock)); err != nil {
		return nil, err
	}
	c, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return nil, err
	}
	return &heldTerm{c: c, r: bufio.NewReaderSize(c, 64*1024), done: make(chan struct{})}, nil
}

// openTerminal은 보관 프로세스를 띄우고 붙는다. 돌려주는 sock은 다시 켠 서버가 다시 붙을 주소다.
func openTerminal(state, id string, args []string, dir string, env []string, cols, rows uint16) (Terminal, string, error) {
	sock := sockPath(state, id)
	if err := safeSockDir(filepath.Dir(sock)); err != nil {
		return nil, "", err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	hargs := append([]string{"hold", sock, strconv.Itoa(int(cols)), strconv.Itoa(int(rows)), "--"}, args...)
	cmd := exec.Command(self, hargs...)
	cmd.Dir, cmd.Env = dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = os.MkdirAll(filepath.Join(state, "sock"), 0o700)
	logf, _ := os.OpenFile(filepath.Join(state, "sock", "hold.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	cmd.Stdout, cmd.Stderr = logf, logf
	_ = os.Remove(sock)
	if err := cmd.Start(); err != nil {
		return nil, "", err
	}
	go func() {
		_ = cmd.Wait()
		if logf != nil {
			logf.Close()
		}
	}() // 좀비가 남지 않게(서버가 살아 있는 동안)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if t, err := attachHeld(sock); err == nil {
			return t, sock, nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return nil, "", errors.New("세션 보관 프로세스가 뜨지 않았습니다")
}
