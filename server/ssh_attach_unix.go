//go:build !windows

package main

// 1.3.0 ③ 원격 첨부 — 보관(hold-ssh) 쪽. 설계 문서(⑥ 감사 반영).
//
//   - 서버 → 보관: 'u' {t, size} 시작 · 'd' t(16) ‖ tar 조각 · 'u' {t, end:true} 끝 · 'u' {t, abort:true} 그만.
//   - 보관 → 서버: 'U' {t, ack:n}(조각 n개를 원격 stdin에 다 씀) · 'U' {t, done:true, ok, dir | err}.
//   - 열린 *ssh.Client에 새 세션 채널(재인증·PTY·Setenv·포워딩 없음)을 열고 rattachRemoteCmd 하나만 실행한다.
//     파일은 표준 입력의 tar로만 가므로 사용자 글이 명령줄에 들어가지 않는다.
//   - 읽기 루프(attach)는 'i'·'k'·'a'를 받는 유일한 길이라 여기서 절대 기다리지 않는다:
//     'd'는 용량 8 채널에 select default로 넣고, 차면 그 전송을 실패로 닫는다(서버는 확인받지 않은 조각을 4개까지만 보냄).
//   - 한 번에 하나(두 번째는 busy). 'k'·원격 끊김(finish)이면 진행 중인 전송을 닫는다.

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

// rattachRemoteCmd: 원격에서 도는 유일한 명령(상수). 로그인 셸이 무엇이든 바깥 '…' 한 겹만 해석되게 안에 '·!를 쓰지 않는다.
// mktemp -d가 0700 폴더를 새로 만들고, umask 077이라 tar가 푼 파일은 0600이다. 결과는 표식 줄로 찾는다(.bashrc 출력과 섞여도).
const rattachRemoteCmd = `/bin/sh -c 'umask 077; d=$(mktemp -d /tmp/railpunch.XXXXXXXXXX) || exit 1; tar -xf - -C "$d" || exit 1; printf "RPDIR %s\n" "$d"'`

var rattachDirLine = regexp.MustCompile(`^RPDIR (/tmp/railpunch\.[A-Za-z0-9]{10})$`)

const (
	rattachIDLen  = 16
	rattachQueue  = 8 // 보관 쪽 채널(서버 창 4의 두 배)
	rattachOutMax = 4 << 10
	rattachErrMax = 200
)

type rattachCtl struct {
	T     string `json:"t"`
	Size  int64  `json:"size,omitempty"`
	End   bool   `json:"end,omitempty"`
	Abort bool   `json:"abort,omitempty"`
}

type rattachReply struct {
	T    string `json:"t"`
	Ack  int    `json:"ack,omitempty"`
	Done bool   `json:"done,omitempty"`
	OK   bool   `json:"ok,omitempty"`
	Dir  string `json:"dir,omitempty"`
	Err  string `json:"err,omitempty"`
}

type holdXfer struct {
	id     string
	ch     chan []byte
	ended  bool // 'u' end를 받음(ch 닫힘). holdX.mu 안에서만
	stopc  chan struct{}
	once   sync.Once
	reason string
}

func (x *holdXfer) stop(reason string) {
	x.once.Do(func() {
		x.reason = reason
		close(x.stopc)
	})
}

// holdX: 보관 프로세스 하나에 전송 하나(보관은 세션마다 따로 뜬다).
var holdX struct {
	mu sync.Mutex
	x  *holdXfer
}

// rattachHolderStop: 'k'·원격 끊김(finish)에서 부른다(ssh_hold_unix.go).
func rattachHolderStop(reason string) {
	holdX.mu.Lock()
	if x := holdX.x; x != nil {
		x.stop(reason)
	}
	holdX.mu.Unlock()
}

func (h *sshHolder) attachReply(r rattachReply) {
	b, _ := json.Marshal(r)
	h.mu.Lock()
	h.sendLocked('U', b)
	h.mu.Unlock()
}

// attachFrame: 읽기 루프에서 부른다. 기다리지 않는다.
func (h *sshHolder) attachFrame(kind byte, p []byte) {
	switch kind {
	case 'u':
		var m rattachCtl
		if json.Unmarshal(p, &m) != nil || len(m.T) != rattachIDLen {
			return
		}
		holdX.mu.Lock()
		x := holdX.x
		switch {
		case m.End:
			if x != nil && x.id == m.T && !x.ended {
				x.ended = true
				close(x.ch)
			}
			holdX.mu.Unlock()
		case m.Abort:
			if x != nil && x.id == m.T {
				x.stop("aborted")
			}
			holdX.mu.Unlock()
		default:
			if x != nil {
				holdX.mu.Unlock()
				h.attachReply(rattachReply{T: m.T, Done: true, Err: "busy"})
				return
			}
			h.mu.Lock()
			sc, exited := h.conn, h.exited
			h.mu.Unlock()
			if sc == nil || sc.client == nil || exited {
				holdX.mu.Unlock()
				h.attachReply(rattachReply{T: m.T, Done: true, Err: "not-connected"})
				return
			}
			x = &holdXfer{id: m.T, ch: make(chan []byte, rattachQueue), stopc: make(chan struct{})}
			holdX.x = x
			holdX.mu.Unlock()
			go h.runXfer(x, sc.client)
		}
	case 'd':
		if len(p) < rattachIDLen {
			return
		}
		id := string(p[:rattachIDLen])
		holdX.mu.Lock()
		if x := holdX.x; x != nil && x.id == id && !x.ended {
			select {
			case x.ch <- p[rattachIDLen:]:
			default:
				x.stop("overflow") // 서버가 창을 넘겼거나 원격이 멈춤: 기다리지 않고 끊는다
			}
		}
		holdX.mu.Unlock()
	}
}

// capBuf: 앞 max바이트만 담고 나머지는 버린다(오류를 내지 않아 원격 출력이 많아도 채널이 멈추지 않게).
type capBuf struct {
	mu  sync.Mutex
	max int
	b   bytes.Buffer
}

func (c *capBuf) Write(p []byte) (int, error) {
	c.mu.Lock()
	if room := c.max - c.b.Len(); room > 0 {
		c.b.Write(p[:min(len(p), room)])
	}
	c.mu.Unlock()
	return len(p), nil
}

func (c *capBuf) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.b.String()
}

// rattachFindDir: 표준 출력에서 표식 줄을 딱 하나 찾는다.
func rattachFindDir(out string) (string, bool) {
	dir, n := "", 0
	for _, ln := range strings.Split(out, "\n") {
		if m := rattachDirLine.FindStringSubmatch(strings.TrimRight(ln, "\r")); m != nil {
			dir = m[1]
			n++
		}
	}
	return dir, n == 1
}

func (h *sshHolder) runXfer(x *holdXfer, client *ssh.Client) {
	defer func() {
		holdX.mu.Lock()
		if holdX.x == x {
			holdX.x = nil
		}
		holdX.mu.Unlock()
	}()
	fail := func(e string) { h.attachReply(rattachReply{T: x.id, Done: true, Err: e}) }
	sess, err := client.NewSession()
	if err != nil {
		fail("channel")
		return
	}
	defer sess.Close()
	stdin, err := sess.StdinPipe()
	if err != nil {
		fail("channel")
		return
	}
	out, errb := &capBuf{max: rattachOutMax}, &capBuf{max: rattachErrMax}
	sess.Stdout, sess.Stderr = out, errb
	if err := sess.Start(rattachRemoteCmd); err != nil {
		fail("start")
		return
	}
	done := make(chan struct{})
	defer close(done)
	go func() { // 멈추라는 말이 오면 채널을 닫아 막힌 stdin 쓰기를 푼다
		select {
		case <-x.stopc:
			_ = sess.Close()
		case <-h.killed:
			x.stop("ended")
			_ = sess.Close()
		case <-done:
		}
	}()
	n := 0
recv:
	for {
		select {
		case b, ok := <-x.ch:
			if !ok {
				break recv // 'u' end: 다 받음
			}
			if _, err := stdin.Write(b); err != nil {
				x.stop("write")
				break recv
			}
			n++
			h.attachReply(rattachReply{T: x.id, Ack: n})
		case <-x.stopc:
			break recv
		}
	}
	select {
	case <-x.stopc:
		fail(x.reason)
		return
	default:
	}
	_ = stdin.Close()
	werr := sess.Wait()
	select {
	case <-x.stopc:
		fail(x.reason)
		return
	default:
	}
	if werr != nil {
		fail("remote")
		return
	}
	dir, ok := rattachFindDir(out.String())
	if !ok {
		fail("no-dir")
		return
	}
	h.attachReply(rattachReply{T: x.id, Done: true, OK: true, Dir: dir})
}
