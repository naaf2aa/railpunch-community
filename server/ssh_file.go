package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Only the public fingerprint is included in the signed remote entry.
// Signers belong to this server and are never sent to a holder process.
var fileAuthPattern = regexp.MustCompile("^file:SHA256:[A-Za-z0-9+/]{43}$")

type fileKeyStore struct {
	mu   sync.Mutex
	keys map[string]*fileKey
}
type fileKey struct {
	signer ssh.Signer
	until  time.Time
	timer  *time.Timer
}

func (v *fileKeyStore) forget(id string, expected *fileKey) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if e := v.keys[id]; e != nil && (expected == nil || expected == e) {
		e.timer.Stop()
		delete(v.keys, id)
	}
}
func (v *fileKeyStore) get(id string) ssh.Signer {
	v.mu.Lock()
	defer v.mu.Unlock()
	if e := v.keys[id]; e != nil && time.Now().Before(e.until) {
		return e.signer
	}
	return nil
}
func (v *fileKeyStore) put(k ssh.Signer) string {
	id := "file:" + ssh.FingerprintSHA256(k.PublicKey())
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.keys == nil {
		v.keys = make(map[string]*fileKey)
	}
	if old := v.keys[id]; old != nil {
		old.timer.Stop()
	}
	e := &fileKey{signer: k, until: time.Now().Add(30 * time.Minute)}
	e.timer = time.AfterFunc(30*time.Minute, func() { v.forget(id, e) })
	v.keys[id] = e
	return id
}
func parseFileKey(raw, pass []byte) (ssh.Signer, string) {
	block, rest := pem.Decode(raw)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("-----BEGIN ")) {
		return nil, "file-format"
	}
	defer clear(block.Bytes)
	k, err := ssh.ParsePrivateKey(raw)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if len(pass) == 0 {
			return nil, "file-locked"
		}
		k, err = ssh.ParsePrivateKeyWithPassphrase(raw, pass)
		if err != nil {
			return nil, "file-password"
		}
	}
	if err != nil || len(sshSafeSigners([]ssh.Signer{k})) != 1 {
		return nil, "file-format"
	}
	return k, ""
}
func (s *Server) sshFileKey(w http.ResponseWriter, r *http.Request) {
	if !sshMacOnly(w, r) {
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(ip).IsLoopback() || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "local only", 403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var in struct{ Key, Pass, Lock string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 160<<10)).Decode(&in) != nil {
		http.Error(w, "file-format", 400)
		return
	}
	if in.Lock != "" {
		s.fileKeys.forget(in.Lock, nil)
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	raw, pass := []byte(in.Key), []byte(in.Pass)
	defer clear(raw)
	defer clear(pass)
	k, code := parseFileKey(raw, pass)
	if code != "" {
		writeCode(w, 400, code, "SSH 개인 키를 열 수 없습니다", nil)
		return
	}
	writeJSON(w, map[string]string{"auth": s.fileKeys.put(k)})
}

type fileTerm struct {
	mu                   sync.Mutex
	conn                 *sshConn
	approved, stop, done chan struct{}
	reader               *io.PipeReader
	code                 int
}

func (t *fileTerm) approveHostKey() {
	select {
	case t.approved <- struct{}{}:
	default:
	}
}
func (t *fileTerm) Read(b []byte) (int, error) { return t.reader.Read(b) }
func (t *fileTerm) Write(b []byte) (int, error) {
	t.mu.Lock()
	c := t.conn
	t.mu.Unlock()
	if c == nil {
		return 0, io.ErrClosedPipe
	}
	return c.stdin.Write(b)
}
func (t *fileTerm) Resize(x, y uint16) error {
	t.mu.Lock()
	c := t.conn
	t.mu.Unlock()
	if c != nil {
		c.resize(int(x), int(y))
	}
	return nil
}
func (t *fileTerm) Wait() int { <-t.done; return t.code }
func (t *fileTerm) Kill()     { _ = t.Close() }
func (t *fileTerm) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	select {
	case <-t.stop:
		return nil
	default:
		close(t.stop)
	}
	if t.conn != nil {
		t.conn.close()
	}
	return t.reader.Close()
}
func openFileTerm(sp sshSpec, k ssh.Signer) (Terminal, string, error) {
	if k == nil {
		return nil, "", errors.New("원격지 편집에서 SSH 개인 키 파일을 다시 선택해 주세요")
	}
	r, w := io.Pipe()
	t := &fileTerm{approved: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), reader: r, code: 255}
	notify := func(ev sshHostKeyEvent) { sshPend.note(t, ev) }
	wait := func() bool {
		select {
		case <-t.approved:
			return true
		case <-t.stop:
		case <-time.After(sshApproveWait):
		}
		return false
	}
	cfg, err := sshClientConfig(sp, []ssh.Signer{k}, sshHostKeyCheck(sp, notify, wait))
	if err != nil {
		return nil, "", err
	}
	go func() {
		defer close(t.done)
		defer w.Close()
		defer sshPend.forget(t)
		c, err := sshDial(sp, cfg, nil, 100, 30)
		if err != nil {
			io.WriteString(w, "SSH 연결 실패. 호스트 지문, 사용자 이름과 등록한 공개 키를 확인하세요.\r\n")
			return
		}
		defer c.close()
		t.mu.Lock()
		select {
		case <-t.stop:
			t.mu.Unlock()
			return
		default:
			t.conn = c
		}
		t.mu.Unlock()
		go c.keepAlive(30*time.Second, t.done)
		io.Copy(w, c.out)
		t.code, _ = c.wait()
	}()
	return t, "", nil
}
