package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// 정식 호스트에만 빌드 시 고정한다. 세 값이 없으면 외부 요청도 하지 않는다.
var hostUpdateURL, hostUpdateKey, hostUpdateSerial string

type hostUpdater struct {
	base, target, feed string
	key                ed25519.PublicKey
	serial             int64
}
type hostManifest struct {
	Target  string `json:"target"`
	Serial  int64  `json:"serial"`
	Date    string `json:"date"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Expires int64  `json:"expires"`
}

const hostMaxZip = 128 << 20

var errUpdate = errors.New("invalid host update")

func newHostUpdater(exe string) *hostUpdater {
	target := runtime.GOOS + "-" + runtime.GOARCH
	key, err := base64.StdEncoding.DecodeString(hostUpdateKey)
	if !releaseOnlyBuild() || err != nil || len(key) != ed25519.PublicKeySize {
		return nil
	}
	serial, err := strconv.ParseInt(hostUpdateSerial, 10, 64)
	if err != nil || serial <= 0 {
		return nil
	}
	u, err := url.Parse(hostUpdateURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil
	}
	base := filepath.Dir(exe)
	if runtime.GOOS == "windows" {
		base = filepath.Dir(filepath.Dir(base))
	}
	return &hostUpdater{base, target, strings.TrimRight(hostUpdateURL, "/") + "/" + target + "/", key, serial}
}
func (h *hostUpdater) path(name string) string { return filepath.Join(h.base, ".updates", name) }
func (h *hostUpdater) disabled() bool {
	_, err := os.Lstat(filepath.Join(h.base, "disable-auto-update"))
	return !os.IsNotExist(err)
}
func (h *hostUpdater) verify(raw []byte, now time.Time) (hostManifest, error) {
	var envelope struct{ Payload, Signature []byte }
	var m hostManifest
	if len(raw) > 8192 || json.Unmarshal(raw, &envelope) != nil || !ed25519.Verify(h.key, envelope.Payload, envelope.Signature) ||
		json.Unmarshal(envelope.Payload, &m) != nil || m.Target != h.target || m.Serial <= h.serial || m.Size <= 0 || m.Size > hostMaxZip ||
		m.Expires <= now.Unix() || m.Expires > now.Add(31*24*time.Hour).Unix() {
		return m, errUpdate
	}
	if b, e := hex.DecodeString(m.SHA256); e != nil || len(b) != 32 || hex.EncodeToString(b) != m.SHA256 {
		return m, errUpdate
	}
	date, err := time.Parse("2006-01-02", m.Date)
	if err != nil || date.After(now) || m.Date < buildDate {
		return m, errUpdate
	}
	return m, nil
}
func (m hostManifest) permitted(st licenseStatus) bool {
	d, err := time.Parse("2006-01-02", m.Date)
	return err == nil && !st.Blocked && (st.Direct || st.State == "free" || st.State == "trial" || st.State == "licensed" && (st.UpdatesUntil == 0 || d.Add(24*time.Hour-time.Millisecond).UnixMilli() <= st.UpdatesUntil))
}
func (h *hostUpdater) newer(serial int64) bool {
	b, err := os.ReadFile(h.path("applied"))
	if os.IsNotExist(err) {
		return true
	}
	n, e := strconv.ParseInt(string(b), 10, 64)
	return err == nil && e == nil && serial > n
}
func updateFetch(endpoint string, limit int64) ([]byte, error) {
	c := http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := c.Get(endpoint)
	if e != nil {
		return nil, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 || r.ContentLength > limit {
		return nil, errUpdate
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if e != nil || int64(len(b)) > limit {
		return nil, errUpdate
	}
	return b, nil
}
func (m hostManifest) matches(data []byte) bool {
	return int64(len(data)) == m.Size && fmt.Sprintf("%x", sha256.Sum256(data)) == m.SHA256
}
func (h *hostUpdater) check(st licenseStatus, fetch func(string, int64) ([]byte, error)) error {
	if h.disabled() || st.Blocked {
		return nil
	}
	raw, e := fetch(h.feed+"latest.json", 8192)
	if e != nil {
		return e
	}
	m, e := h.verify(raw, time.Now())
	if e != nil {
		if m.Serial > 0 && m.Serial <= h.serial && m.Target == h.target {
			return nil
		}
		return e
	}
	if !m.permitted(st) || !h.newer(m.Serial) {
		return nil
	}
	if e = os.MkdirAll(h.path(""), 0700); e != nil {
		return e
	}
	// 같은 파일은 다시 받지 않는다. 매니페스트만 새 서명·만료 시각으로 바꿀 수 있다.
	if prev, e := os.ReadFile(h.path("pending.json")); e == nil {
		if old, e := h.verify(prev, time.Now()); e == nil {
			if old.Serial > m.Serial {
				return nil
			}
			if old.SHA256 == m.SHA256 {
				if b, e := os.ReadFile(h.path("pending.zip")); e == nil && m.matches(b) {
					return writeFileAtomic(h.path("pending.json"), raw, 0600)
				}
			}
		}
	}
	data, e := fetch(h.feed+m.SHA256+".zip", m.Size)
	if e != nil || !m.matches(data) {
		return errUpdate
	}
	if e = writeFileAtomic(h.path("pending.zip"), data, 0600); e != nil {
		return e
	}
	return writeFileAtomic(h.path("pending.json"), raw, 0600)
}

// 수동 설치나 복귀 직후에는 이전 자동 업데이트가 그 선택을 덮어쓰지 않게 한다.
// 새 서버가 실제로 시작된 뒤에만 표식을 지운다.
func (h *hostUpdater) started() error {
	for _, name := range []string{"starting", "manual"} {
		if err := os.Remove(h.path(name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (h *hostUpdater) watch(s *Server) {
	if err := h.started(); err != nil {
		log.Print("호스트 기동을 기록하지 못해 업데이트 확인을 중단했습니다.")
		return
	}
	for {
		if err := h.check(s.lic.status(), updateFetch); err != nil {
			log.Print("호스트 업데이트를 확인하지 못했습니다. 다음에 다시 시도합니다.")
		}
		time.Sleep(24 * time.Hour)
	}
}

// 실행 파일과 정적 웹만 허용한다. 묶음 안의 설치 스크립트는 실행하지 않는다.
func unpackHostZip(data []byte, dir, exe string) error {
	r, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil || len(r.File) > 5000 {
		return errUpdate
	}
	left := int64(512 << 20)
	for _, f := range r.File {
		n := f.Name
		if (n != exe && !strings.HasPrefix(n, "web/")) || !fs.ValidPath(n) || strings.ContainsAny(n, "\\:") || !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(left) {
			return errUpdate
		}
		rel, e := filepath.Localize(n)
		if e != nil {
			return e
		}
		path := filepath.Join(dir, rel)
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return e
		}
		mode := os.FileMode(0600)
		if n == exe {
			mode = 0700
		}
		out, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if e != nil {
			return e
		}
		in, e := f.Open()
		if e != nil {
			out.Close()
			return e
		}
		wrote, e := io.Copy(out, io.LimitReader(in, left+1))
		in.Close()
		closeErr := out.Close()
		if e != nil || closeErr != nil || wrote > left || uint64(wrote) != f.UncompressedSize64 {
			return errUpdate
		}
		left -= wrote
	}
	for _, n := range []string{exe, "web/index.html", "web/connect.html", "web/connect.js"} {
		if fi, e := os.Stat(filepath.Join(dir, n)); e != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			return errUpdate
		}
	}
	return nil
}

// 시작 스크립트가 이전 서버가 꺼진 뒤에만 호출한다. 켜져 있는 세션과 웹 파일을 바꾸지 않는다.
func (h *hostUpdater) apply() error {
	if _, e := os.Lstat(h.path("manual")); !os.IsNotExist(e) {
		return e
	}
	if _, e := os.Stat(h.path("starting")); e == nil {
		return h.rollback()
	}
	if h.disabled() {
		return nil
	}
	raw, e := os.ReadFile(h.path("pending.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	m, e := h.verify(raw, time.Now())
	if e != nil {
		return e
	}
	if !h.newer(m.Serial) {
		return nil
	}
	data, e := os.ReadFile(h.path("pending.zip"))
	if e != nil || !m.matches(data) {
		return errUpdate
	}
	stage, e := os.MkdirTemp(h.path(""), "stage-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	win := strings.HasPrefix(h.target, "windows-")
	exe := "railpunch"
	if win {
		exe += ".exe"
	}
	if e = unpackHostZip(data, stage, exe); e != nil {
		return e
	}
	if win {
		e = h.installWindows(stage, m.SHA256[:24])
	} else {
		e = h.installLinux(stage)
	}
	if e != nil {
		return e
	}
	// 디스크 오류 등으로 교체 전에 실패한 시도는 순번을 소비하지 않는다.
	if e = writeFileAtomic(h.path("applied"), []byte(strconv.FormatInt(m.Serial, 10)), 0600); e != nil {
		if rollbackErr := h.rollback(); rollbackErr != nil {
			return errors.Join(e, rollbackErr)
		}
		if win {
			// 시작 전 복원한 판의 폴더가 같은 순번의 재시도를 막지 않게 한다.
			return errors.Join(e, os.RemoveAll(filepath.Join(h.base, "versions", m.SHA256[:24])))
		}
		return e
	}
	os.Remove(h.path("pending.json"))
	os.Remove(h.path("pending.zip"))
	return nil
}
func (h *hostUpdater) installWindows(stage, version string) error {
	cur := filepath.Join(h.base, "current.txt")
	old, e := os.ReadFile(cur)
	if e != nil {
		return e
	}
	if b, e := hex.DecodeString(strings.TrimSpace(string(old))); e != nil || len(b) != 12 {
		return errUpdate
	}
	exe, e := os.ReadFile(filepath.Join(stage, "railpunch.exe"))
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(stage, "ready"), []byte(fmt.Sprintf("%x\r\n", sha256.Sum256(exe))), 0600); e != nil {
		return e
	}
	dest := filepath.Join(h.base, "versions", version)
	if e = os.Rename(stage, dest); e != nil {
		return e
	}
	// current.txt가 바뀌기 전에 중단되면 방금 만든 폴더만 치워 재시도를 허용한다.
	defer func() {
		if e != nil {
			os.RemoveAll(dest)
		}
	}()
	if e = writeFileAtomic(filepath.Join(h.base, "previous.txt"), old, 0600); e != nil {
		return e
	}
	if e = writeFileAtomic(h.path("starting"), []byte(version), 0600); e != nil {
		return e
	}
	e = writeFileAtomic(cur, []byte(version+"\r\n"), 0600)
	if e != nil {
		os.Remove(h.path("starting"))
	}
	return e
}
func (h *hostUpdater) installLinux(stage string) error {
	at := func(n string) string { return filepath.Join(h.base, n) }
	// 실행 파일은 항상 존재해야 다음 시작에서 복구할 수 있다.
	if e := os.Link(at("railpunch"), filepath.Join(stage, "old")); e != nil {
		return e
	}
	if e := os.Rename(filepath.Join(stage, "old"), at("railpunch.prev")); e != nil {
		return e
	}
	// 업데이트는 서비스 구성을 바꾸지 않는다. 예전 설치기의 다른 서비스 백업은 쓰지 않는다.
	for _, n := range []string{"web.prev", "unit.prev"} {
		if e := os.RemoveAll(at(n)); e != nil {
			return e
		}
	}
	if e := writeFileAtomic(h.path("starting"), []byte("linux"), 0600); e != nil {
		return e
	}
	for _, p := range [][2]string{{at("web"), at("web.prev")}, {filepath.Join(stage, "web"), at("web")}, {filepath.Join(stage, "railpunch"), at("railpunch")}} {
		if e := os.Rename(p[0], p[1]); e != nil {
			return errors.Join(e, h.rollback())
		}
	}
	return nil
}
func (h *hostUpdater) rollback() error {
	at := func(n string) string { return filepath.Join(h.base, n) }
	if strings.HasPrefix(h.target, "windows-") {
		old, e := os.ReadFile(at("previous.txt"))
		if e != nil {
			return e
		}
		if e = writeFileAtomic(at("current.txt"), old, 0600); e != nil {
			return e
		}
	} else {
		if _, e := os.Stat(at("web.prev")); e == nil {
			if e = os.RemoveAll(at("web")); e != nil {
				return e
			}
			if e = os.Rename(at("web.prev"), at("web")); e != nil {
				return e
			}
		}
		if e := os.Rename(at("railpunch.prev"), at("railpunch")); e != nil {
			return e
		}
	}
	return os.Remove(h.path("starting"))
}
