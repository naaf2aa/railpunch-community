package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

const holdLinger = time.Hour

func writeFrame(w io.Writer, kind byte, p []byte) error {
	h := make([]byte, 5, 5+len(p))
	h[0] = kind
	binary.BigEndian.PutUint32(h[1:], uint32(len(p)))
	_, err := w.Write(append(h, p...))
	return err
}

func readFrame(r *bufio.Reader) (byte, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > 4<<20 {
		return 0, nil, errors.New("조각이 너무 큽니다")
	}
	p := make([]byte, n)
	_, err := io.ReadFull(r, p)
	return h[0], p, err
}

// serveHolder는 운영체제별 터미널과 서버 사이에서 입력, 재접속, 최근 출력과 종료 코드를 관리한다.
func serveHolder(ln net.Listener, f io.ReadWriter, wait func() int, resize func(uint16, uint16), kill, quit func()) {
	var (
		mu     sync.Mutex
		buf    []byte
		client net.Conn
		exited bool
		code   int
	)
	send := func(kind byte, p []byte) { // mu를 잡은 채로 부른다
		if client == nil {
			return
		}
		_ = client.SetWriteDeadline(time.Now().Add(3 * time.Second))
		if writeFrame(client, kind, p) != nil {
			client.Close()
			client = nil
		}
	}
	exitFrame := func() []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, uint32(int32(code))); return b }

	go func() {
		b := make([]byte, 32*1024)
		for {
			n, err := f.Read(b)
			if n > 0 {
				mu.Lock()
				buf = append(buf, b[:n]...)
				if over := len(buf) - scrollbackBytes; over > 0 {
					buf = append([]byte(nil), buf[over:]...)
				}
				send('o', b[:n])
				mu.Unlock()
			}
			if err != nil {
				break
			}
		}
		c := wait()
		mu.Lock()
		exited, code = true, c
		send('x', exitFrame())
		mu.Unlock()
		time.AfterFunc(holdLinger, quit)
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			quit()
		}
		mu.Lock()
		if client != nil {
			client.Close() // 서버는 하나만 붙는다. 새로 붙으면 옛 연결은 끊는다.
		}
		client = conn
		send('o', buf)
		if exited {
			send('x', exitFrame())
		}
		mu.Unlock()
		go func(c net.Conn) {
			r := bufio.NewReader(c)
			for {
				kind, p, err := readFrame(r)
				if err != nil {
					break
				}
				switch kind {
				case 'i':
					_, _ = f.Write(p)
				case 'r':
					if len(p) == 4 {
						resize(binary.BigEndian.Uint16(p), binary.BigEndian.Uint16(p[2:]))
					}
				case 'k':
					kill()
				}
			}
			mu.Lock()
			done := exited && client == c
			if client == c {
				client = nil
			}
			mu.Unlock()
			c.Close()
			if done { // 끝남을 받아 간 서버가 떠났다. 할 일이 없다.
				quit()
			}
		}(conn)
	}
}

// heldTerm은 서버 쪽에서 본 보관 프로세스다.
type heldTerm struct {
	c       net.Conn
	r       *bufio.Reader
	wmu     sync.Mutex
	pending []byte
	code    int
	reason  string // hold-ssh가 'x' 앞에 보낸 끝 이유('e', 1.3.0 ①). 다른 보관은 보내지 않는다
	gotOut  bool   // 첫 'o'(붙자마자 오는 옛 출력)를 받았나
	replayN int    // 첫 'o'에서 아직 읽어 가지 않은 바이트
	replay  bool   // 마지막 Read가 옛 출력에서 나왔나(원격 상태가 옛 질의에 답하지 않게)
	result  []byte // hold-ssh가 보낸 접속 결과('c', remotes_result.go). pump가 TakeResult로 가져간다(같은 고루틴)
	done    chan struct{}
	once    sync.Once
}

func (t *heldTerm) finish(code int) {
	t.once.Do(func() {
		t.code = code
		close(t.done)
		if heldGoneHook != nil {
			heldGoneHook(t)
		}
	})
}

// SSH 갈래(1.3.0 ①, ssh_hold_unix.go가 채운다): hold-ssh가 보낸 'h'(호스트 키 대기)를 받는 곳과, 보관이 사라졌을 때.
var (
	heldHostKeyHook func(t *heldTerm, b []byte)
	heldGoneHook    func(t *heldTerm)
	heldAttachHook  func(t *heldTerm, b []byte) // 1.3.0 ③ 원격 첨부 'U'(rattach_unix.go). 기다리지 않는다
)

func (t *heldTerm) Read(p []byte) (int, error) {
	for len(t.pending) == 0 {
		kind, b, err := readFrame(t.r)
		if err != nil {
			t.finish(-1) // 보관 프로세스가 사라졌다
			return 0, io.EOF
		}
		switch kind {
		case 'o':
			t.pending = b
			if !t.gotOut {
				t.gotOut, t.replayN = true, len(b)
			}
		case 'x':
			c := -1
			if len(b) == 4 {
				c = int(int32(binary.BigEndian.Uint32(b)))
			}
			t.finish(c)
			return 0, io.EOF
		case 'e': // hold-ssh만 보낸다(끝 이유, 'x' 바로 앞)
			t.reason = string(b)
		case 'h': // hold-ssh만 보낸다
			if heldHostKeyHook != nil {
				heldHostKeyHook(t, b)
			}
		case 'U': // hold-ssh만 보낸다(원격 첨부 받음 확인·끝)
			if heldAttachHook != nil {
				heldAttachHook(t, b)
			}
		case 'c': // hold-ssh만 보낸다(접속 결과, 'x'보다 앞). 출력 없이 돌아가 pump가 바로 가져가게 한다
			t.result = b
			t.replay = false
			return 0, nil
		}
	}
	n := copy(p, t.pending)
	t.pending = t.pending[n:]
	t.replay = t.replayN > 0
	if t.replay {
		t.replayN -= n
	}
	return n, nil
}

// TakeResult: 받은 접속 결과를 한 번 넘긴다(pump 고루틴에서만).
func (t *heldTerm) TakeResult() (string, time.Time, bool) {
	b := t.result
	t.result = nil
	if b == nil {
		return "", time.Time{}, false
	}
	return sshResultParse(b, time.Now())
}

// LastReadReplay: 마지막 Read가 다시 붙을 때 받은 옛 출력이었나(Read와 같은 고루틴에서 부른다, session.go pump).
func (t *heldTerm) LastReadReplay() bool { return t.replay }

func (t *heldTerm) send(kind byte, p []byte) error {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	_ = t.c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return writeFrame(t.c, kind, p)
}

func (t *heldTerm) Write(p []byte) (int, error) {
	if err := t.send('i', p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (t *heldTerm) Resize(cols, rows uint16) error {
	b := make([]byte, 4)
	binary.BigEndian.PutUint16(b, cols)
	binary.BigEndian.PutUint16(b[2:], rows)
	return t.send('r', b)
}

// EndReason: Wait 뒤에 읽는다(session.go pump).
func (t *heldTerm) EndReason() string { return t.reason }

func (t *heldTerm) Kill()        { _ = t.send('k', nil) }
func (t *heldTerm) Wait() int    { <-t.done; return t.code }
func (t *heldTerm) Close() error { return t.c.Close() }
