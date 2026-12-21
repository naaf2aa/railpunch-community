//go:build !windows

package main

// Secure Enclave SSH 키(1.3.0 ⑧) 시험. 진짜 SE 대신 가짜 도우미를 쓴다: 시험 바이너리를 「railpunch-se」 이름 링크로
// 다시 띄우면 init()이 가짜 도우미로 돈다. 가짜 도우미의 「자기 키체인 항목」은 $HOME/fake-se-key
// (모드 1바이트 ‖ 소프트웨어 P-256 개인 키 32바이트) — 서버 쪽은 이 파일을 모른다(덩어리가 도우미 밖으로 안 나감).
//   모드 'o' 정상, 'd' 거부(denied), 'i' 다른 확인 창이 취소(interrupted), 'b' 다른 키로 서명, 's' 느림(시간 지남).

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

func init() {
	if filepath.Base(os.Args[0]) == seHelperName {
		fakeSEHelper()
		os.Exit(0)
	}
}

func fakeOut(v any) {
	b, _ := json.Marshal(v)
	os.Stdout.Write(append(b, '\n'))
}

func fakeSEHelper() {
	// 환경은 PATH·HOME·LANG만이어야 한다. 그 밖이 보이면 그대로 알린다.
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k != "PATH" && k != "HOME" && k != "LANG" {
			fakeOut(map[string]string{"error": "env-leak:" + k})
			return
		}
	}
	args := os.Args[1:]
	switch {
	case len(args) == 1 && args[0] == "probe":
		fakeOut(map[string]bool{"available": true})
	case len(args) >= 1 && args[0] == "create":
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		_ = os.WriteFile(fakeSEPath(), append([]byte{'o'}, k.D.FillBytes(make([]byte, 32))...), 0o600)
		fakeOut(map[string]string{"pub": base64.StdEncoding.EncodeToString(fakeX963(&k.PublicKey))})
	case len(args) == 1 && args[0] == "sign":
		var in struct{ Data, Label string }
		line, _ := readAllLine(os.Stdin)
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields() // 덩어리(key) 같은 다른 칸이 오면 거부
		if dec.Decode(&in) != nil || in.Label == "" {
			fakeOut(map[string]string{"error": "bad-request"})
			return
		}
		data, _ := base64.StdEncoding.DecodeString(in.Data)
		blob, err := os.ReadFile(fakeSEPath())
		if err != nil || len(blob) != 33 {
			fakeOut(map[string]string{"error": "se-key-none"})
			return
		}
		k := fakeSEPrivKey(blob[1:])
		switch blob[0] {
		case 'd':
			fakeOut(map[string]string{"error": "denied"})
			return
		case 'i':
			fakeOut(map[string]string{"error": "interrupted"})
			return
		case 'b':
			k, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		case 's':
			time.Sleep(5 * time.Second)
		}
		h := sha256.Sum256(data)
		r, s, _ := ecdsa.Sign(rand.Reader, k, h[:])
		sig := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
		fakeOut(map[string]string{"sig": base64.StdEncoding.EncodeToString(sig)})
	default:
		fakeOut(map[string]string{"error": "bad-request"})
	}
}

func fakeSEPath() string { return filepath.Join(os.Getenv("HOME"), "fake-se-key") }

func readAllLine(f *os.File) ([]byte, error) {
	var b bytes.Buffer
	_, err := b.ReadFrom(f)
	line, _, _ := bytes.Cut(b.Bytes(), []byte("\n"))
	return line, err
}

func fakeSEPrivKey(d []byte) *ecdsa.PrivateKey {
	k := &ecdsa.PrivateKey{D: new(big.Int).SetBytes(d)}
	k.Curve = elliptic.P256()
	k.X, k.Y = elliptic.P256().ScalarBaseMult(d)
	return k
}

func fakeX963(p *ecdsa.PublicKey) []byte {
	return append([]byte{4}, append(p.X.FillBytes(make([]byte, 32)), p.Y.FillBytes(make([]byte, 32))...)...)
}

// useFakeSEHelper: 시험 바이너리를 가리키는 railpunch-se 링크를 도우미 경로로.
func useFakeSEHelper(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), seHelperName)
	if err := os.Symlink(self, p); err != nil {
		t.Fatal(err)
	}
	old := seHelperPathFn
	seHelperPathFn = func() (string, error) { return p, nil }
	t.Cleanup(func() { seHelperPathFn = old })
}

// fakeSEValue: 가짜 도우미 항목($HOME/fake-se-key, 모드 붙음)을 만들고 서버 쪽 키체인 값(공개 키만)과 ssh 공개 키를 돌려준다.
func fakeSEValue(t *testing.T, mode byte, presence bool) (seKCValue, ssh.PublicKey) {
	t.Helper()
	if os.Getenv("HOME") == "" || !strings.HasPrefix(os.Getenv("HOME"), os.TempDir()) {
		t.Setenv("HOME", t.TempDir())
	}
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err := os.WriteFile(fakeSEPath(), append([]byte{mode}, k.D.FillBytes(make([]byte, 32))...), 0o600); err != nil {
		t.Fatal(err)
	}
	v := seKCValue{Presence: presence, Pub: fakeX963(&k.PublicKey)}
	pk, err := ssh.NewPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return v, pk
}

func useSEValue(t *testing.T, v seKCValue, err error) {
	t.Helper()
	old := sshSESignerFn
	sshSESignerFn = func(label string) (ssh.Signer, error) {
		if err != nil {
			return nil, err
		}
		return newSESigner(v, label)
	}
	t.Cleanup(func() { sshSESignerFn = old })
}

// SE 키로 실제 접속: 서버는 SE 공개 키만 허락, Mac 키·에이전트는 쓰지 않는다.
func TestSEConnects(t *testing.T) {
	resetPend(t)
	useFakeSEHelper(t)
	v, pub := fakeSEValue(t, 'o', false)
	useSEValue(t, v, nil)
	mac := newSigner(t) // 서버가 허락하지 않은 Mac 키: se 원격지는 이 키를 내밀지 않는다
	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey, pub)
	sp := tSpec(t, srv, "se")
	sp.Name = "Air\n시험"
	var gotLabel string
	inner := sshSESignerFn
	sshSESignerFn = func(label string) (ssh.Signer, error) { gotLabel = label; return inner(label) }
	tApprove(t, &sp, hostKey.PublicKey())
	h := startHold(t, sp, mac, "")
	h.waitOut(t, "READY")
	if h.term.EndReason() != "" {
		t.Fatalf("끝 이유 %q", h.term.EndReason())
	}
	if want := "Railpunch 원격 접속 · Air 시험 · " + sp.User + "@" + sp.addr(); gotLabel != want {
		t.Fatalf("사유 글 %q, 바람 %q", gotLabel, want)
	}
}

// 실패는 다른 키로 넘어가지 않고 끝 이유로: 키 없음·도우미 없음·거부·다른 키 서명·시간 지남.
func TestSEFailClosed(t *testing.T) {
	cases := []struct {
		name, want string
		mode       byte
		pre        error
		slow       bool
	}{
		{"키 없음", "se-key-none", 'o', seErr("se-key-none"), false},
		{"도우미 없음", "se-helper-missing", 'o', seErr("se-helper-missing"), false},
		{"SE 없음", "se-unavailable", 'o', seErr("se-unavailable"), false},
		{"거부", "se-denied", 'd', nil, false},
		{"다른 확인 창이 취소", "se-interrupted", 'i', nil, false},
		{"다른 키로 서명", "se-key-invalid", 'b', nil, false},
		{"시간 지남", "se-denied", 's', nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resetPend(t)
			useFakeSEHelper(t)
			if c.slow {
				old := seSignTimeout
				seSignTimeout = 300 * time.Millisecond
				t.Cleanup(func() { seSignTimeout = old })
			}
			v, pub := fakeSEValue(t, c.mode, false)
			useSEValue(t, v, c.pre)
			mac := newSigner(t)
			hostKey := newSigner(t)
			srv := newTSrv(t, hostKey, pub, mac.PublicKey()) // Mac 키도 허락돼 있어도 se는 그것으로 넘어가지 않는다
			sp := tSpec(t, srv, "se")
			tApprove(t, &sp, hostKey.PublicKey())
			h := startHold(t, sp, mac, "")
			if code := h.waitCode(t); code != 255 || h.term.EndReason() != c.want {
				t.Fatalf("코드 %d 이유 %q, 원함 %q", code, h.term.EndReason(), c.want)
			}
			_, _, _, execs, _, _, _, _ := srv.snap()
			if len(execs) != 0 {
				t.Fatalf("세션이 열림: %q", execs)
			}
		})
	}
}

// 도우미에 넘기는 것: 인자는 하위 명령만, 환경은 PATH·HOME·LANG만(가짜 도우미가 env-leak으로 알린다), 덩어리는 표준 입력.
func TestSEHelperEnvAndArgs(t *testing.T) {
	useFakeSEHelper(t)
	t.Setenv("HATCH_HOOK_TOKEN", "x")
	t.Setenv("RAILPUNCH_HOOK_TOKEN", "y")
	t.Setenv("SSH_AUTH_SOCK", "/tmp/a")
	v, _ := fakeSEValue(t, 'o', false)
	s, err := newSESigner(v, "h:22")
	if err != nil {
		t.Fatal(err)
	}
	sig, err := s.Sign(rand.Reader, []byte("data"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PublicKey().Verify([]byte("data"), sig); err != nil {
		t.Fatalf("ssh 서명 검증 실패: %v", err)
	}
	if sig.Format != ssh.KeyAlgoECDSA256 {
		t.Fatalf("형식 %q", sig.Format)
	}
}

// 키체인 값 모양: 판·깃발·곡선 위 점·길이.
func TestSEKCValue(t *testing.T) {
	v, _ := fakeSEValue(t, 'o', true)
	got, err := parseSEKCValue(v.marshal())
	if err != nil || !got.Presence || !bytes.Equal(got.Pub, v.Pub) || len(v.marshal()) != 67 {
		t.Fatalf("되읽기 %v %+v", err, got)
	}
	bad := [][]byte{nil, {1}, append([]byte{2, 0}, v.marshal()[2:]...), append([]byte{1, 2}, v.marshal()[2:]...)}
	off := v.marshal()
	off[10] ^= 0xff                                // 곡선 밖 점
	bad = append(bad, off, append(v.marshal(), 0)) // 꼬리(옛 덩어리 자리)도 거부
	for i, b := range bad {
		if _, err := parseSEKCValue(b); err == nil {
			t.Fatalf("%d번 값을 받음", i)
		}
	}
}

// 도우미 파일 검사: 링크·쓰기 가능·실행 불가는 거부.
func TestSEHelperFileCheck(t *testing.T) {
	d := t.TempDir()
	good := filepath.Join(d, "good")
	_ = os.WriteFile(good, []byte("x"), 0o755)
	if err := seCheckHelperFile(good); err != nil {
		t.Fatalf("보통 파일 거부: %v", err)
	}
	ww := filepath.Join(d, "ww")
	_ = os.WriteFile(ww, []byte("x"), 0o755)
	_ = os.Chmod(ww, 0o777)
	noexec := filepath.Join(d, "noexec")
	_ = os.WriteFile(noexec, []byte("x"), 0o644)
	link := filepath.Join(d, "link")
	_ = os.Symlink(good, link)
	for _, p := range []string{ww, noexec, link, filepath.Join(d, "none")} {
		if err := seCheckHelperFile(p); err == nil {
			t.Fatalf("%s를 받음", p)
		}
	}
	if !seTeamRe.MatchString("TEST123456") || seTeamRe.MatchString(`X" or anchor`) {
		t.Fatal("팀 ID 모양")
	}
	if r := seHelperReq("TEST123456"); !strings.Contains(r, `identifier "ch.railpun.app.se"`) || !strings.Contains(r, `subject.OU] = "TEST123456"`) {
		t.Fatal(r)
	}
}

// API: create(없을 때만)·regenerate(옛 줄)·GET se 칸, 키 덩어리는 답에 없다.
func TestSEAPI(t *testing.T) {
	s := testServer()
	s.state = t.TempDir()
	setSSHState(s.state)
	t.Setenv("HOME", t.TempDir())
	useFakeSEHelper(t)
	var stored []byte
	oldGet, oldPut, oldAv := kcGet, kcPut, sshSEAvailableFn
	kcGet = func(svc, acct string) ([]byte, error) {
		if acct == kcSSHSEAccount && stored != nil {
			return stored, nil
		}
		return nil, errKCNotFound
	}
	kcPut = func(svc, acct, label string, b []byte) error {
		if acct != kcSSHSEAccount || svc != kcSSHService {
			return fmt.Errorf("다른 항목 %s/%s", svc, acct)
		}
		stored = append([]byte(nil), b...)
		return nil
	}
	sshSEAvailableFn = func() (bool, error) { return true, nil }
	t.Cleanup(func() { kcGet, kcPut, sshSEAvailableFn = oldGet, oldPut, oldAv })

	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		w := httptest.NewRecorder()
		for _, rt := range s.sshRoutes() {
			if rt.Pattern == method+" "+path {
				rt.H(w, r)
				return w
			}
		}
		t.Fatalf("경로 없음 %s", path)
		return nil
	}
	w := call("POST", "/api/ssh/se/create", `{"presence":true}`)
	if w.Code != 200 {
		t.Fatalf("create %d %s", w.Code, w.Body)
	}
	var out struct{ SE, Old sshSEView }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if !out.SE.Presence || !strings.HasPrefix(out.SE.Line, sshKeyOpts+" ecdsa-sha2-nistp256 ") || !strings.Contains(out.SE.Line, " railpunch-se@") {
		t.Fatalf("줄 %+v", out.SE)
	}
	if v, err := parseSEKCValue(stored); err != nil || !v.Presence || len(stored) != 67 {
		t.Fatalf("서버 키체인 값은 공개 키만이어야 함 %v %d", err, len(stored))
	}
	if b, _ := os.ReadFile(fakeSEPath()); len(b) != 33 || strings.Contains(w.Body.String(), base64.StdEncoding.EncodeToString(b[1:])) {
		t.Fatal("도우미 항목이 없거나 답에 키")
	}
	if w := call("POST", "/api/ssh/se/create", `{}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "se-exists") {
		t.Fatalf("두 번째 create %d %s", w.Code, w.Body)
	}
	first := out.SE.Line
	w = call("POST", "/api/ssh/se/regenerate", `{"presence":false}`)
	out = struct{ SE, Old sshSEView }{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || out.Old.Line != first || out.SE.Line == first || out.SE.Presence {
		t.Fatalf("regenerate %d %+v", w.Code, out)
	}
	if w := call("POST", "/api/ssh/se/create", `{"presence":1,"x":2}`); w.Code != http.StatusBadRequest {
		t.Fatalf("이상한 몸 %d", w.Code)
	}
	v := sshSEViewNow(s.state)
	if !v.Available || v.Line != out.SE.Line {
		t.Fatalf("GET se %+v", v)
	}
	sshSEAvailableFn = func() (bool, error) { return false, nil }
	if v := sshSEViewNow(s.state); v.Available || v.Reason != "se-unavailable" || v.Line != "" {
		t.Fatalf("SE 없는 Mac %+v", v)
	}
	if w := call("POST", "/api/ssh/se/create", `{}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "se-unavailable") {
		t.Fatalf("SE 없는 Mac create %d", w.Code)
	}
	sshSEAvailableFn = func() (bool, error) { return false, seErr("se-helper-missing") }
	if v := sshSEViewNow(s.state); v.Available || v.Reason != "se-helper-missing" {
		t.Fatalf("도우미 없음 %+v", v)
	}
}

// 끝 이유는 여섯 가지로 모인다.
func TestSEReason(t *testing.T) {
	for in, want := range map[string]string{
		"denied": "se-denied", "interrupted": "se-interrupted", "bad-caller": "se-helper-missing", "not-userauth": "se-key-invalid", "key-mismatch": "se-key-invalid",
		"key-invalid": "se-key-invalid", "bad-signature": "se-key-invalid", "se-unavailable": "se-unavailable", "se-key-none": "se-key-none",
	} {
		if got := seReason(seErr(in)); got != want {
			t.Errorf("%s → %s, 원함 %s", in, got, want)
		}
	}
	if seReason(errors.New("x")) != "se-key-invalid" {
		t.Error("모르는 오류")
	}
}

// user: Touch ID 문구에 들어가니 label과 같은 규칙(⑥ 감사 보통 2). 접속 전에 막고 세션을 열지 않는다.
func TestSEUserRejected(t *testing.T) {
	for _, u := range []string{"qa\u202eevil", "qa\u2066x", "qa\u0085", "qa\u200f", strings.Repeat("a", 257)} {
		if seValidUser(u) {
			t.Errorf("%q 받음", u)
		}
	}
	if !seValidUser("deploy-user.1") {
		t.Fatal("보통 이름 거부")
	}
	resetPend(t)
	useFakeSEHelper(t)
	v, pub := fakeSEValue(t, 'o', false)
	useSEValue(t, v, nil)
	hostKey := newSigner(t)
	srv := newTSrv(t, hostKey, pub)
	sp := tSpec(t, srv, "se")
	sp.User = "qa\u202eevil"
	tApprove(t, &sp, hostKey.PublicKey())
	h := startHold(t, sp, newSigner(t), "")
	if code := h.waitCode(t); code != 255 || h.term.EndReason() != "se-key-invalid" {
		t.Fatalf("코드 %d 이유 %q", code, h.term.EndReason())
	}
}

// label: Go가 먼저 거른다(도우미도 같은 규칙).
func TestSELabel(t *testing.T) {
	for _, ok := range []string{"web1.example.com:22", "[::1]:2222", "서버:22"} {
		if !seValidLabel(ok) {
			t.Errorf("%q 거부", ok)
		}
	}
	for _, bad := range []string{"", "a\nb", "a\x1b[31m", "x\u202ey", "x\u2066", "\u0085", "\u200f", strings.Repeat("a", 601), "\xff"} {
		if seValidLabel(bad) {
			t.Errorf("%q 받음", bad)
		}
		v, _ := fakeSEValue(t, 'o', false)
		if _, err := newSESigner(v, bad); err == nil {
			t.Errorf("서명자가 %q 받음", bad)
		}
	}
}

// 인증 se면 사용자 이름을 SSH 열기 전에 막는다(holder에서 se-key-invalid로 끝나 키가 망가진 것처럼 보이지 않게).
func TestSECheckTargetUser(t *testing.T) {
	if _, err := sshCheckTarget(RemoteTarget{Host: "air.local", Port: 22, User: "qa", Auth: "se"}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"qa‮evil", "qa⁦x", "a\u0085b", strings.Repeat("a", 257)} {
		if _, err := sshCheckTarget(RemoteTarget{Host: "air.local", Port: 22, User: u, Auth: "se"}); err == nil {
			t.Fatalf("받으면 안 됨: %q", u)
		}
	}
}

// Touch ID 사유 글: 「Railpunch 원격 접속[ 1/2] · 이름 · user@주소:포트」, 80자 넘으면 이름부터 줄이고 주소는 끝까지.
func TestSEReasonLabel(t *testing.T) {
	cases := []struct{ step, name, user, addr, want string }{
		{"", "Air", "qa", "air.local:22", "Railpunch 원격 접속 · Air · qa@air.local:22"},
		{"1/2", "점프", "j", "10.0.0.1:2222", "Railpunch 원격 접속 1/2 · 점프 · j@10.0.0.1:2222"},
		{"2/2", "대상", "qa", "[::1]:22", "Railpunch 원격 접속 2/2 · 대상 · qa@[::1]:22"},
		{"", "a\nb\x1b[31m\u202ec\t d", "qa", "h:22", "Railpunch 원격 접속 · a b [31m c d · qa@h:22"},
		{"", "\u202e\n", "qa", "h:22", "Railpunch 원격 접속 · qa@h:22"},
		// ⑥ nit 1: 양방향 표시·폭 없는 문자·줄 구분도 빈칸
		{"", "서버\u061cevil", "qa", "h:22", "Railpunch 원격 접속 · 서버 evil · qa@h:22"},
		{"", "서\u200b버\u200d\u2060\u2064\ufeffx\u2028y", "qa", "h:22", "Railpunch 원격 접속 · 서 버 x y · qa@h:22"},
		// ⑥ nit 2: 이름 안의 칸 나눔·@ 닮은 문자는 빈칸 — 가짜 user@host가 앞쪽에 보이지 않게
		{"", "a · b · qa@evil:22", "qa", "h:22", "Railpunch 원격 접속 · a b qa evil:22 · qa@h:22"},
		{"", "a\u30fbb\u2022c\uff20d", "qa", "h:22", "Railpunch 원격 접속 · a b c d · qa@h:22"},
		// ⑥ 낮은 nit: 안 보이는·빈칸 같은 문자와 남은 칸 나눔 닮은 문자
		{"", "a\u00adb\u034fc\u180ed\u3164e\u2800f\ufe0fg\U000e0041h\u115fi", "qa", "h:22", "Railpunch 원격 접속 · a b c d e f g h i · qa@h:22"},
		{"", "a\u318db\u2024c\u2981d", "qa", "h:22", "Railpunch 원격 접속 · a b c d · qa@h:22"},
	}
	for _, c := range cases {
		if got := seReasonLabel(c.step, c.name, c.user, c.addr); got != c.want {
			t.Errorf("%q → %q, 바람 %q", c.name, got, c.want)
		}
	}
	for _, r := range []rune{0x061c, 0x200b, 0x200d, 0x2060, 0x2064, 0xfeff, 0x2028, 0x2029} {
		if seValidLabel("Railpunch 원격 접속 · a" + string(r) + " · qa@h:22") {
			t.Errorf("U+%04X가 든 label을 받음", r)
		}
	}
	// 넘침: 긴 이름은 줄이고 주소·포트·1/2는 남긴다
	long := strings.Repeat("가", 100)
	got := seReasonLabel("1/2", long, "deploy", "build-server-01.internal.example.com:2222")
	if utf8.RuneCountInString(got) != seReasonFit || !strings.HasPrefix(got, "Railpunch 원격 접속 1/2 · 가") ||
		!strings.HasSuffix(got, "… · deploy@build-server-01.internal.example.com:2222") {
		t.Errorf("넘침 %q (%d자)", got, utf8.RuneCountInString(got))
	}
	// 주소만으로도 넘치면 이름 칸을 빼고 주소는 자르지 않는다
	host := strings.Repeat("h", 120) + ":22"
	if got := seReasonLabel("2/2", "Air", "qa", host); got != "Railpunch 원격 접속 2/2 · qa@"+host || !seValidLabel(got) {
		t.Errorf("긴 주소 %q", got)
	}
}

// 점프와 대상이 둘 다 se면 사유 글에 1/2(점프)·2/2(대상), 한 홉만 se면 차례 없음.
func TestSEReasonHops(t *testing.T) {
	sp := sshSpec{Name: "대상", Host: "10.0.0.2", Port: 22, User: "qa", Auth: "se",
		Jump: &sshJump{Name: "점프", Host: "bastion.example", Port: 2222, User: "j", Auth: "se"}}
	if got, want := sp.jumpHop().seLabel(), "Railpunch 원격 접속 1/2 · 점프 · j@bastion.example:2222"; got != want {
		t.Errorf("점프 %q", got)
	}
	if got, want := sp.targetHop().seLabel(), "Railpunch 원격 접속 2/2 · 대상 · qa@10.0.0.2:22"; got != want {
		t.Errorf("대상 %q", got)
	}
	sp.Jump.Auth = "railpunch"
	if got, want := sp.targetHop().seLabel(), "Railpunch 원격 접속 · 대상 · qa@10.0.0.2:22"; got != want {
		t.Errorf("한 홉만 se %q", got)
	}
	sp.Jump.Auth, sp.Auth = "se", "agent"
	if got, want := sp.jumpHop().seLabel(), "Railpunch 원격 접속 · 점프 · j@bastion.example:2222"; got != want {
		t.Errorf("점프만 se %q", got)
	}
	if got := (sshSpec{Name: "x"}).targetHop().Step; got != "" {
		t.Errorf("바로 붙을 때 차례 %q", got)
	}
}
