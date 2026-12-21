package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func updateFixture(t *testing.T, target string) (*hostUpdater, hostManifest, []byte, func(hostManifest) []byte) {
	t.Helper()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	h := &hostUpdater{t.TempDir(), target, "https://example.invalid/" + target + "/", pub, 1}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	exe := "railpunch"
	if strings.HasPrefix(target, "windows") {
		exe += ".exe"
	}
	for _, n := range []string{exe, "web/index.html", "web/connect.html", "web/connect.js"} {
		w, e := z.Create(n)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte("new")); e != nil {
			t.Fatal(e)
		}
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	m := hostManifest{target, 2, time.Now().UTC().Format("2006-01-02"), fmt.Sprintf("%x", sha256.Sum256(b.Bytes())), int64(b.Len()), time.Now().Unix() + 600}
	return h, m, b.Bytes(), func(m hostManifest) []byte {
		payload, _ := json.Marshal(m)
		raw, _ := json.Marshal(map[string][]byte{"payload": payload, "signature": ed25519.Sign(priv, payload)})
		return raw
	}
}

func TestHostUpdateTrust(t *testing.T) {
	h, m, data, sign := updateFixture(t, "linux-amd64")
	now := time.Now()
	for _, change := range []func(*hostManifest){
		func(x *hostManifest) { x.Serial = 1 }, func(x *hostManifest) { x.Target = "windows-amd64" }, func(x *hostManifest) { x.Expires = now.Unix() },
		func(x *hostManifest) { x.Size = hostMaxZip + 1 }, func(x *hostManifest) { x.Date = "not-a-date" }, func(x *hostManifest) { x.SHA256 = "../path" },
	} {
		bad := m
		change(&bad)
		if _, e := h.verify(sign(bad), now); e == nil {
			t.Fatal(bad)
		}
	}
	other, _, _, _ := updateFixture(t, "linux-amd64")
	if _, e := other.verify(sign(m), now); e == nil {
		t.Fatal("wrong key")
	}
	downloads := 0
	fetch := func(u string, _ int64) ([]byte, error) {
		if strings.HasSuffix(u, "latest.json") {
			return sign(m), nil
		}
		downloads++
		return append(data, 0), nil
	}
	if h.check(licenseStatus{State: "licensed", UpdatesUntil: 1}, fetch) != nil || downloads != 0 {
		t.Fatal("license")
	}
	if h.check(licenseStatus{State: "trial"}, fetch) == nil || downloads != 1 {
		t.Fatal("hash")
	}
	if e := os.WriteFile(filepath.Join(h.base, "disable-auto-update"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	if h.check(licenseStatus{State: "trial"}, fetch) != nil || downloads != 1 {
		t.Fatal("opt out")
	}
}

func TestHostUpdateLifecycle(t *testing.T) {
	for _, target := range []string{"linux-arm64", "linux-amd64", "windows-amd64"} {
		t.Run(target, func(t *testing.T) {
			h, m, data, sign := updateFixture(t, target)
			win := strings.HasPrefix(target, "windows")
			old := "1234567890abcdef12345678"
			write := func(n, s string) {
				p := filepath.Join(h.base, n)
				if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(p, []byte(s), 0600); e != nil {
					t.Fatal(e)
				}
			}
			if win {
				write("current.txt", old+"\r\n")
				write("versions/"+old+"/ready", "ok")
			} else {
				write("railpunch", "old")
				write("web/index.html", "old")
			}
			verify := func(newVersion bool) {
				want := "old"
				if newVersion {
					want = "new"
				}
				read := func(name string) string {
					b, e := os.ReadFile(filepath.Join(h.base, name))
					if e != nil {
						t.Fatal(e)
					}
					return strings.TrimSpace(string(b))
				}
				if win {
					cur := read("current.txt")
					if !newVersion && cur != old || newVersion && (cur != m.SHA256[:24] || read("versions/"+cur+"/web/index.html") != want || read("versions/"+cur+"/railpunch.exe") != want) {
						t.Fatal("version")
					}
				} else if read("railpunch") != want || read("web/index.html") != want {
					t.Fatal("mismatch")
				}
			}
			fetch := func(u string, _ int64) ([]byte, error) {
				if strings.HasSuffix(u, "latest.json") {
					return sign(m), nil
				}
				return data, nil
			}
			check := func() {
				if e := h.check(licenseStatus{State: "trial"}, fetch); e != nil {
					t.Fatal(e)
				}
			}
			check()
			verify(false)
			write(".updates/pending.zip", "broken")
			if h.apply() == nil {
				t.Fatal("tampering")
			}
			check()
			if e := h.apply(); e != nil {
				t.Fatal(e)
			}
			verify(true)
			// 기동 확인을 받지 못한 채 재시작한 경우 복구하고 같은 판을 다시 적용하지 않는다.
			if e := h.apply(); e != nil {
				t.Fatal(e)
			}
			verify(false)
			check()
			if e := h.apply(); e != nil {
				t.Fatal(e)
			}
			verify(false)
		})
	}
}

func TestHostUpdateRejectsUnexpectedFiles(t *testing.T) {
	for _, n := range []string{"web/../outside", "web/../../outside", "web/duplicate", "web/link", "install.sh", "web/x:y", "web/..\\file"} {
		t.Run(n, func(t *testing.T) {
			var data bytes.Buffer
			z := zip.NewWriter(&data)
			for _, name := range []string{"railpunch", "web/index.html", "web/connect.html", "web/connect.js", "web/duplicate", n} {
				f := &zip.FileHeader{Name: name}
				if name == "web/link" {
					f.SetMode(os.ModeSymlink | 0777)
				}
				w, e := z.CreateHeader(f)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = w.Write([]byte("file")); e != nil {
					t.Fatal(e)
				}
			}
			if e := z.Close(); e != nil {
				t.Fatal(e)
			}
			if e := unpackHostZip(data.Bytes(), t.TempDir(), "railpunch"); e == nil {
				t.Fatal("허용할 수 없는 항목", n)
			}
		})
	}
}

func TestHostUpdateManualSelectionAndRetry(t *testing.T) {
	for _, target := range []string{"linux-arm64", "windows-amd64"} {
		t.Run(target, func(t *testing.T) {
			h, m, data, sign := updateFixture(t, target)
			at := func(name string) string { return filepath.Join(h.base, name) }
			write := func(name, value string) {
				if err := os.WriteFile(at(name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			mkdir := func(name string) {
				if err := os.MkdirAll(at(name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			win := strings.HasPrefix(target, "windows")
			if win {
				mkdir("versions")
				write("current.txt", "1234567890abcdef12345678\r\n")
			} else {
				mkdir("web")
				write("railpunch", "old")
				write("web/index.html", "old")
			}
			if err := h.check(licenseStatus{State: "trial"}, func(url string, _ int64) ([]byte, error) {
				if strings.HasSuffix(url, ".json") {
					return sign(m), nil
				}
				return data, nil
			}); err != nil {
				t.Fatal(err)
			}
			// 수동으로 바꾼 판의 첫 시작에서는 이전 기동 실패나 대기 중인 판을 적용하지 않는다.
			write(".updates/manual", "")
			write(".updates/starting", "failed")
			if err := h.apply(); err != nil {
				t.Fatal(err)
			}
			if err := h.started(); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"manual", "starting", "applied"} {
				if _, err := os.Stat(h.path(name)); !os.IsNotExist(err) {
					t.Fatal(name, err)
				}
			}
			// 파일 교체 도중 쓰기 실패를 유도한 뒤 같은 순번으로 재시도한다.
			obstacle := ".updates/starting.tmp"
			if win {
				obstacle = "current.txt.tmp"
			}
			for _, path := range []string{obstacle, ".updates/applied.tmp"} {
				mkdir(path)
				if err := h.apply(); err == nil {
					t.Fatal("write failure ignored", path)
				}
				if !h.newer(m.Serial) {
					t.Fatal("failed attempt consumed serial", path)
				}
				if err := os.Remove(at(path)); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.apply(); err != nil {
				t.Fatal(err)
			}
			if h.newer(m.Serial) {
				t.Fatal("serial missing")
			}
			if err := h.started(); err != nil {
				t.Fatal(err)
			}
			if err := h.apply(); err != nil {
				t.Fatal(err)
			}
			name := "web/index.html"
			if win {
				name = "versions/" + m.SHA256[:24] + "/" + name
			}
			if b, err := os.ReadFile(at(name)); err != nil || string(b) != "new" {
				t.Fatal("not installed", err)
			}
		})
	}
}
