package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestFileKeyLifecycle(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	pass := []byte("QA-test-pass")
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", pass)
	if err != nil {
		t.Fatal(err)
	}
	raw := pem.EncodeToMemory(block)
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	plain := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if _, code := parseFileKey(plain, nil); code != "" {
		t.Fatal(code)
	}
	s := newMacTestServer(t)
	if kcAvailable {
		s.remotes.key = make([]byte, 32)
		rand.Read(s.remotes.key)
	}
	upload := func(addr, key, pw, lock string, want int) string {
		body, _ := json.Marshal(map[string]string{"key": key, "pass": pw, "lock": lock})
		r := httptest.NewRequest("POST", "/api/ssh/file-key", strings.NewReader(string(body)))
		r.RemoteAddr = addr
		r.Header.Set("Authorization", "Bearer "+s.token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "PRIVATE KEY") || strings.Contains(w.Body.String(), string(pass)) {
			t.Fatalf("file endpoint %d want %d", w.Code, want)
		}
		var out struct{ Auth string }
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.Auth
	}
	const local = "127.0.0.1:3333"
	req := httptest.NewRequest("POST", "/api/ssh/file-key", strings.NewReader("{}"))
	req.RemoteAddr = local
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.sshFileKey(rec, req.WithContext(context.WithValue(req.Context(), rtcAuthKey{}, "phone")))
	if rec.Code != 403 {
		t.Fatal("remote device could load a private key")
	}
	upload("192.0.2.1:65", string(plain), "", "", 403)
	upload(local, "invalid", "", "", 400)
	upload(local, string(raw), "", "", 400)
	upload(local, string(raw), "bad", "", 400)
	id := upload(local, string(raw), string(pass), "", 200)
	if !fileAuthPattern.MatchString(id) {
		t.Fatal("missing auth reference")
	}
	_, host, _ := ed25519.GenerateKey(rand.Reader)
	hk, _ := ssh.NewSignerFromKey(host)
	config := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() != "qa" || "file:"+ssh.FingerprintSHA256(k) != id {
			return nil, fmt.Errorf("denied")
		}
		return nil, nil
	}}
	config.AddHostKey(hk)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ok := make(chan bool, 3)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				conn, chs, reqs, e := ssh.NewServerConn(c, config)
				if e != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(reqs)
				for ch := range chs {
					stream, rs, e := ch.Accept()
					if e != nil {
						return
					}
					for r := range rs {
						r.Reply(true, nil)
						if r.Type == "exec" || r.Type == "shell" {
							stream.Write([]byte("ok\r\n"))
							stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{0}))
							stream.Close()
							ok <- true
							return
						}
					}
				}
			}()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	api := func(m, p string, b any, want int) string {
		w := do(s, m, "/api/"+p, b)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d %.160s", m, p, w.Code, want, w.Body.String())
		}
		var out struct{ ID string }
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.ID
	}
	rid := api("POST", "remotes", map[string]any{"name": "test", "host": "127.0.0.1", "user": "qa", "port": port, "auth": id, "agent": "shell"}, 200)
	p := "remotes/" + rid
	api("PATCH", p, map[string]string{"auth": "agent"}, 200)
	api("PATCH", p, map[string]string{"auth": id}, 200)
	open := func() { api("POST", p+"/open", map[string]string{}, 200) }
	check := func() {
		select {
		case <-ok:
		case <-time.After(5 * time.Second):
			t.Fatal("SSH session did not run")
		}
	}
	open()
	addr := khAddrVia("127.0.0.1", port, "")
	for i := 0; i < 100; i++ {
		sshPend.mu.Lock()
		pending := sshPend.m[addr] != nil
		sshPend.mu.Unlock()
		if pending {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	api("POST", "ssh/hostkeys/approve", map[string]any{"host": "127.0.0.1", "port": port, "fp": ssh.FingerprintSHA256(hk.PublicKey())}, 200)
	check()
	open()
	check()
	upload(local, "", "", id, 200)
	api("POST", p+"/open", map[string]string{}, 502)
	if upload(local, string(plain), "", "", 200) != id {
		t.Fatal("fingerprint changed")
	}
	open()
	check()
	upload(local, "", "", id, 200)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	changed, _ := ssh.NewSignerFromKey(other)
	sp := sshSpec{State: s.state, Host: "127.0.0.1", Port: port, FP: ssh.FingerprintSHA256(hk.PublicKey())}
	verify := sshHostKeyCheck(sp, func(sshHostKeyEvent) {}, func() bool { return true })
	if !errors.Is(verify(sp.addr(), ln.Addr(), changed.PublicKey()), errHostKeyChanged) {
		t.Fatal("changed host key accepted")
	}
	data, e := os.ReadFile(filepath.Join(s.state, "remotes.json"))
	if e != nil || strings.Contains(string(data), "PRIVATE KEY") || strings.Contains(string(data), string(pass)) {
		t.Fatal("remote storage")
	}
}

func TestFileKeyPEM(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)})
	signer, code := parseFileKey(raw, nil)
	if code != "" || signer.PublicKey().Type() != ssh.KeyAlgoRSA {
		t.Fatal("RSA PEM")
	}
	if _, code := parseFileKey(append(raw, raw...), nil); code == "" {
		t.Fatal("multiple keys accepted")
	}
	var v fileKeyStore
	id := v.put(signer)
	old := v.keys[id]
	v.put(signer)
	v.forget(id, old)
	if v.get(id) == nil {
		t.Fatal("old timer cleared a fresh key")
	}
	v.mu.Lock()
	v.keys[id].until = time.Now().Add(-time.Second)
	v.mu.Unlock()
	if v.get(id) != nil {
		t.Fatal("expired key accepted")
	}
	v.forget(id, nil)
}
