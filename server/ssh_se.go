package main

// Secure Enclave SSH 키(1.3.0 ⑧, 설계 문서).
//   - Mac마다 SE P-256 키 하나. ssh 형식은 ecdsa-sha2-nistp256(보통 서버 모두 받음). 원격지 Auth "se"로만 쓰고,
//     실패하면 다른 키로 넘어가지 않는다(fail-closed).
//   - Go는 SE를 직접 못 쓰므로 Swift 도우미 railpunch-se(mac/Sources/RailpunchSE)를 서명 한 번마다 띄운다.
//     키 덩어리(SE가 감싼 개인 키, 이 Mac의 SE에서만 풀림)는 **도우미만** 다룬다: 도우미 자기 키체인 항목
//     (「Railpunch se key」/「ssh-p256」, ACL = 도우미 코드 서명)에 있고, 서버·hold-ssh는 한 번도 보지 않는다(⑥ 감사 높음).
//     도우미에 넘기는 것은 서명할 데이터와 표시용 host:port뿐(표준 입력, 인자·환경 변수 아님).
//   - 서버 키체인(「Railpunch ssh key」/「se-p256」)에는 판‖깃발(Touch ID)‖공개 키 65B만 둔다: 화면·시간 한도·서명 재검증용.
//   - 도우미는 자기 실행 파일 옆 「railpunch-se」만 찾는다(PATH 안 봄). 보통 파일·주인이 나 또는 root·그룹/다른 사람 쓰기 없음,
//     배포판(팀 서명)이면 같은 팀 + identifier ch.railpun.app.se 서명일 때만(se_codesign_darwin.go).
//   - 받은 서명은 sha256(data)로 다시 검증한다(도우미가 엉뚱한 키로 서명하면 실패).
//   - 서명 데이터·서명 값은 로그·audit·화면에 내지 않는다.

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

const (
	kcSSHSEAccount = "se-p256"
	kcSSHSELabel   = "Railpunch SSH Secure Enclave 키"
	seHelperName   = "railpunch-se"
	seHelperID     = "ch.railpun.app.se"
	seKCVersion    = 1
	seFlagPresence = 1
	seOutMax       = 64 << 10
	seLabelMax     = 600 // 사유 글 전체 검사 한도(user 256 + 주소 253 + 머리)
	seReasonFit    = 80  // 사유 글 목표 길이: 넘으면 이름부터 줄인다(주소·포트는 자르지 않음)
	seReasonHead   = "Railpunch 원격 접속"
)

var (
	seSignTimeout     = 15 * time.Second // Touch ID 없는 키
	seSignTimeoutUser = 60 * time.Second // Touch ID 키(사람이 Mac 앞에서 누를 시간)
	seCreateTimeout   = 15 * time.Second
	seProbeTimeout    = 5 * time.Second

	seHelperPathFn = seHelperPath // 시험에서 가짜 도우미로
	sshSESignerFn  = sshSESigner  // 시험에서 바꿔 끼운다
	seProbeMu      sync.Mutex
	seProbeOK      *bool // 한 번 성공한 probe 결과만 기억(도우미 없음·실패는 매번 다시 본다)
)

// seError: 도우미·키 준비 실패. Code는 세션 끝 이유(endReason)와 API 코드로 그대로 쓴다.
type seError struct{ Code string }

func (e *seError) Error() string { return seMessage(e.Code) }

func seErr(code string) error { return &seError{Code: code} }

// seReason: 끝 이유 여섯 가지로 모은다(도우미의 세부 코드는 화면에 늘어놓지 않는다).
func seReason(err error) string {
	var e *seError
	if !errors.As(err, &e) {
		return "se-key-invalid"
	}
	switch e.Code {
	case "se-unavailable", "se-key-none", "se-helper-missing", "se-denied", "se-interrupted":
		return e.Code
	case "interrupted": // 시스템이 취소함(LAError -4: 다른 확인 창·화면 잠금 등)·차례 기다림 한도 지남 — 사용자가 거부한 것이 아님
		return "se-interrupted"
	case "denied", "keychain-denied":
		return "se-denied"
	case "bad-caller":
		return "se-helper-missing"
	}
	return "se-key-invalid"
}

func seMessage(code string) string {
	switch code {
	case "se-unavailable":
		return "이 Mac에는 Secure Enclave가 없어 이 원격지에 접속할 수 없습니다"
	case "se-key-none":
		return "Secure Enclave 키가 아직 없습니다. Mac 설정의 SSH 키에서 만드세요"
	case "se-helper-missing", "bad-caller":
		return "Secure Enclave 도우미를 쓸 수 없습니다. Railpunch를 다시 설치하세요"
	case "se-denied", "denied", "keychain-denied":
		return "Mac에서 서명을 승인하지 않았습니다(Touch ID·키체인 접근 취소 또는 시간 지남)"
	case "se-interrupted", "interrupted":
		return "Mac 확인이 중간에 취소되었습니다(다른 확인 창·화면 잠금 등). 다시 열어 주세요"
	case "se-exists":
		return "Secure Enclave 키가 이미 있습니다. 바꾸려면 다시 만들기를 쓰세요"
	}
	return "Secure Enclave 키를 쓸 수 없습니다. 키를 다시 만들고 원격에 새 줄을 넣으세요"
}

// MARK: 도우미 찾기·실행

// seHelperPath: 이 실행 파일 옆 railpunch-se. 심볼릭 링크를 따라간 실제 위치 옆을 본다(개발판 server/ 옆, 배포판 Contents/Helpers/).
func seHelperPath() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", seErr("se-helper-missing")
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	p := filepath.Join(filepath.Dir(self), seHelperName)
	if err := seCheckHelperFile(p); err != nil {
		return "", err
	}
	if err := seCheckHelperSig(p); err != nil {
		return "", seErr("se-helper-missing")
	}
	return p, nil
}

// seCheckHelperFile: 보통 파일(링크 아님), 실행 가능, 주인이 나 또는 root, 그룹·다른 사람 쓰기 없음.
func seCheckHelperFile(p string) error {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 || fi.Mode().Perm()&0o022 != 0 {
		return seErr("se-helper-missing")
	}
	if !seOwnerOK(fi) {
		return seErr("se-helper-missing")
	}
	return nil
}

// seRun: 도우미를 한 번 띄워 JSON 한 줄을 받는다. 환경은 PATH·HOME·LANG만, 시간이 지나면 그 프로세스만 끈다.
func seRun(arg []string, in []byte, timeout time.Duration) (map[string]string, error) {
	p, err := seHelperPathFn()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, arg...)
	cmd.Env = sshHolderEnv(os.Environ(), "railpunch") // PATH·HOME·LANG만
	cmd.Stdin = bytes.NewReader(in)
	var out bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &out, n: seOutMax}
	cmd.Stderr = io.Discard
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, seErr("se-denied") // 시간 지남: Touch ID 창에 답이 없었던 것과 같게
	}
	line, _, _ := strings.Cut(out.String(), "\n")
	var res map[string]any
	if json.Unmarshal([]byte(line), &res) != nil {
		if runErr != nil {
			return nil, seErr("se-helper-missing")
		}
		return nil, seErr("bad-output")
	}
	if code, ok := res["error"].(string); ok {
		return nil, seErr(code)
	}
	if runErr != nil {
		return nil, seErr("bad-output")
	}
	m := map[string]string{}
	for k, v := range res {
		switch x := v.(type) {
		case string:
			m[k] = x
		case bool:
			m[k] = fmt.Sprint(x)
		}
	}
	return m, nil
}

type limitedWriter struct {
	w io.Writer
	n int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if len(p) > l.n {
		_, _ = l.w.Write(p[:l.n])
		l.n = 0
		return len(p), nil
	}
	l.n -= len(p)
	return l.w.Write(p)
}

// seAvailable: 이 Mac에 SE가 있는가(도우미 probe). 도우미가 없으면 false와 그 이유.
func seAvailable() (bool, error) {
	seProbeMu.Lock()
	defer seProbeMu.Unlock()
	if seProbeOK != nil {
		return *seProbeOK, nil
	}
	m, err := seRun([]string{"probe"}, nil, seProbeTimeout)
	if err != nil {
		return false, err
	}
	ok := m["available"] == "true"
	seProbeOK = &ok
	return ok, nil
}

// MARK: 키체인 값

// seKCValue: 판(1) ‖ 깃발(1, Touch ID) ‖ 공개 키 x9.63(65). 키 덩어리는 없다(도우미 자기 항목에만).
// 공개 키·깃발은 상태 파일이 아니라 키체인에서 읽는다(돌려받은 서명을 이 키로 검증).
type seKCValue struct {
	Presence bool
	Pub      []byte // 65바이트
}

func (v seKCValue) marshal() []byte {
	flags := byte(0)
	if v.Presence {
		flags |= seFlagPresence
	}
	return append([]byte{seKCVersion, flags}, v.Pub...)
}

func parseSEKCValue(b []byte) (seKCValue, error) {
	if len(b) != 2+65 || b[0] != seKCVersion || b[1]&^seFlagPresence != 0 {
		return seKCValue{}, seErr("se-key-invalid")
	}
	v := seKCValue{Presence: b[1]&seFlagPresence != 0, Pub: append([]byte(nil), b[2:67]...)}
	if _, err := sePublicKey(v.Pub); err != nil {
		return seKCValue{}, err
	}
	return v, nil
}

// sePublicKey: x9.63 비압축 65바이트 → 곡선 위 점인지 확인한 ecdsa 공개 키.
func sePublicKey(x963 []byte) (*ecdsa.PublicKey, error) {
	if _, err := ecdh.P256().NewPublicKey(x963); err != nil { // 곡선 위·무한원점 아님 검사
		return nil, seErr("se-key-invalid")
	}
	x, y := new(big.Int).SetBytes(x963[1:33]), new(big.Int).SetBytes(x963[33:65])
	return &ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, nil
}

func seLoadKC() (seKCValue, error) {
	b, err := kcGet(kcSSHService, kcSSHSEAccount)
	if errors.Is(err, errKCNotFound) {
		return seKCValue{}, seErr("se-key-none")
	}
	if err != nil {
		return seKCValue{}, err
	}
	return parseSEKCValue(b)
}

// MARK: 서명자

// seSigner: ssh.Signer. 서명은 도우미가 SE로 하고, 돌려받은 서명은 여기서 다시 검증한다.
type seSigner struct {
	pub   ssh.PublicKey
	ec    *ecdsa.PublicKey
	v     seKCValue
	label string // Touch ID 사유 글 전체(seReasonLabel). 도우미는 끝 「user@」가 서명 데이터의 user와 같은지 본다
}

func (s *seSigner) PublicKey() ssh.PublicKey { return s.pub }

func (s *seSigner) Sign(_ io.Reader, data []byte) (*ssh.Signature, error) {
	in, _ := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(data), "label": s.label})
	to := seSignTimeout
	if s.v.Presence {
		to = seSignTimeoutUser
	}
	m, err := seRun([]string{"sign"}, append(in, '\n'), to)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(m["sig"])
	if err != nil || len(raw) != 64 {
		return nil, seErr("bad-output")
	}
	r, sv := new(big.Int).SetBytes(raw[:32]), new(big.Int).SetBytes(raw[32:])
	h := sha256.Sum256(data)
	if !ecdsa.Verify(s.ec, h[:], r, sv) {
		return nil, seErr("bad-signature")
	}
	return &ssh.Signature{Format: ssh.KeyAlgoECDSA256, Blob: ssh.Marshal(struct{ R, S *big.Int }{r, sv})}, nil
}

// sshSESigner: 보관 프로세스(hold-ssh)가 원격지 Auth "se"일 때 부른다. 키가 없거나 도우미가 없으면 그 이유로 실패.
func sshSESigner(label string) (ssh.Signer, error) {
	v, err := seLoadKC()
	if err != nil {
		return nil, err
	}
	if _, err := seHelperPathFn(); err != nil {
		return nil, err
	}
	return newSESigner(v, label)
}

func newSESigner(v seKCValue, label string) (*seSigner, error) {
	if !seValidLabel(label) {
		return nil, seErr("bad-request")
	}
	ec, err := sePublicKey(v.Pub)
	if err != nil {
		return nil, err
	}
	pk, err := ssh.NewPublicKey(ec)
	if err != nil {
		return nil, seErr("se-key-invalid")
	}
	return &seSigner{pub: pk, ec: ec, v: v, label: label}, nil
}

// MARK: 공개 정보·만들기

// sshSEInfo: <상태>/ssh/se.json(0600). 화면 표시용 만든 날·Mac 이름. 공개 키·Touch ID 여부는 키체인 값이 기준.
type sshSEInfo struct {
	Public   string `json:"public"`
	Created  string `json:"created"`
	Mac      string `json:"mac"`
	Presence bool   `json:"presence"`
}

func (k sshSEInfo) comment() string { return "railpunch-se@" + k.Mac + "-" + k.Created }
func (k sshSEInfo) line() string    { return sshKeyOpts + " " + k.Public + " " + k.comment() }

func sshSEInfoPath(state string) string { return filepath.Join(sshDir(state), "se.json") }

func loadSSHSEInfo(state string) (sshSEInfo, bool) {
	b, err := os.ReadFile(sshSEInfoPath(state))
	if err != nil {
		return sshSEInfo{}, false
	}
	var k sshSEInfo
	if json.Unmarshal(b, &k) != nil || k.Public == "" {
		return sshSEInfo{}, false
	}
	return k, true
}

func saveSSHSEInfo(state string, k sshSEInfo) error {
	if err := os.MkdirAll(sshDir(state), 0o700); err != nil {
		return err
	}
	_ = os.Chmod(sshDir(state), 0o700)
	b, _ := json.MarshalIndent(k, "", "  ")
	return writeFile0600(sshSEInfoPath(state), b)
}

// seInfoFromKC: 키체인 값으로 공개 정보를 맞춘다(파일이 없거나 다르면 오늘 날짜로 다시 적음).
func seInfoFromKC(state string, v seKCValue) (sshSEInfo, error) {
	ec, err := sePublicKey(v.Pub)
	if err != nil {
		return sshSEInfo{}, err
	}
	pk, err := ssh.NewPublicKey(ec)
	if err != nil {
		return sshSEInfo{}, seErr("se-key-invalid")
	}
	pub := sshPubString(pk)
	if k, ok := loadSSHSEInfo(state); ok && k.Public == pub && k.Presence == v.Presence {
		return k, nil
	}
	k := sshSEInfo{Public: pub, Created: sshNow().Format("20060102"), Mac: sshMacName(), Presence: v.Presence}
	return k, saveSSHSEInfo(state, k)
}

// sshSEGet: 지금 키(없으면 ok=false). 키체인 오류는 그대로.
func sshSEGet(state string) (sshSEInfo, bool, error) {
	sshKeyMu.Lock()
	defer sshKeyMu.Unlock()
	v, err := seLoadKC()
	var se *seError
	if errors.As(err, &se) && se.Code == "se-key-none" {
		return sshSEInfo{}, false, nil
	}
	if err != nil {
		return sshSEInfo{}, false, err
	}
	k, err := seInfoFromKC(state, v)
	return k, err == nil, err
}

// sshSECreate: 새 SE 키. replace=false면 이미 있을 때 se-exists. 옛 정보(있으면)를 함께 돌려준다.
func sshSECreate(state string, presence, replace bool) (sshSEInfo, *sshSEInfo, error) {
	sshKeyMu.Lock()
	defer sshKeyMu.Unlock()
	var old *sshSEInfo
	if v, err := seLoadKC(); err == nil {
		if !replace {
			return sshSEInfo{}, nil, seErr("se-exists")
		}
		if k, err := seInfoFromKC(state, v); err == nil {
			old = &k
		}
	} else if se := (*seError)(nil); !errors.As(err, &se) { // 키체인 거부·대기: 만들지 않는다
		return sshSEInfo{}, nil, err
	}
	arg := []string{"create"}
	if presence {
		arg = append(arg, "--presence")
	}
	m, err := seRun(arg, nil, seCreateTimeout)
	if err != nil {
		return sshSEInfo{}, nil, err
	}
	pub, err := base64.StdEncoding.DecodeString(m["pub"])
	if err != nil || len(pub) != 65 {
		return sshSEInfo{}, nil, seErr("bad-output")
	}
	v := seKCValue{Presence: presence, Pub: pub}
	if _, err := sePublicKey(pub); err != nil {
		return sshSEInfo{}, nil, err
	}
	if err := kcPut(kcSSHService, kcSSHSEAccount, kcSSHSELabel, v.marshal()); err != nil {
		return sshSEInfo{}, nil, err
	}
	got, err := kcGet(kcSSHService, kcSSHSEAccount)
	if err != nil {
		return sshSEInfo{}, nil, err
	}
	if !bytes.Equal(got, v.marshal()) {
		return sshSEInfo{}, nil, errors.New("키체인에 쓴 Secure Enclave 키를 다시 읽지 못했습니다")
	}
	_ = os.Remove(sshSEInfoPath(state)) // 날짜를 새로
	k, err := seInfoFromKC(state, v)
	return k, old, err
}

var seTeamRe = regexp.MustCompile(`^[A-Z0-9]{10}$`)

// seHelperReq: 배포판 도우미 서명 요구 사항(release-mac.sh가 --identifier ch.railpun.app.se로 서명).
func seHelperReq(team string) string {
	return `anchor apple generic and identifier "` + seHelperID + `" and certificate leaf[subject.OU] = "` + team + `"`
}

// seValidLabel: 도우미 Touch ID 사유 글. 1–600자, 제어·C1·양방향 제어 문자 없음(도우미 SEAuth.validLabel과 같은 규칙).
func seValidLabel(s string) bool { return seSafeText(s, seLabelMax) }

// seReasonLabel: Touch ID 사유 글(개발총괄 결정 12/10, DESIGN ⑨).
// 「Railpunch 원격 접속[ 1/2] · <이름> · <user>@<host:port>」. 이름은 사용자가 붙인 글이라 믿을 근거가 아니고,
// 서명하는 순간 실제 목적지가 보여야 하므로 user@주소:포트는 끝까지 남긴다. 80자를 넘으면 이름부터 줄이고(…),
// 그래도 넘으면 이름 칸을 뺀다. 이름의 제어·줄바꿈·양방향 문자는 빼고 공백은 하나로.
// step: "" | "1/2" | "2/2"(점프와 대상이 둘 다 se일 때, 점프 먼저).
func seReasonLabel(step, name, user, addr string) string {
	head := seReasonHead
	if step != "" {
		head += " " + step
	}
	tail := user + "@" + addr
	name = seCleanName(name)
	if name == "" {
		return head + " · " + tail
	}
	full := head + " · " + name + " · " + tail
	if utf8.RuneCountInString(full) <= seReasonFit {
		return full
	}
	room := seReasonFit - utf8.RuneCountInString(head+" ·  · "+tail) - 1 // … 한 자
	if room < 1 {
		return head + " · " + tail
	}
	r := []rune(name)
	return head + " · " + strings.TrimSpace(string(r[:room])) + "… · " + tail
}

// seCleanName: 사유 글에 넣을 이름 — 안 보이는 문자(seHiddenRune)와 칸 나눔·@ 닮은 문자(seLookalike)를 빈칸으로, 공백은 하나로.
func seCleanName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == utf8.RuneError || seHiddenRune(r) || seLookalike(r) || seBlankRune(r) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// seValidUser: 원격 사용자 이름도 Touch ID 문구에 들어간다(도우미가 userauth 데이터에서 읽음) — 같은 규칙, 256바이트까지.
func seValidUser(s string) bool { return len(s) <= 256 && seSafeText(s, 256) }

func seSafeText(s string, max int) bool {
	if s == "" || utf8.RuneCountInString(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if seHiddenRune(r) {
			return false
		}
	}
	return true
}

// seHiddenRune: 화면에서 안 보이거나 글 방향·줄을 바꾸는 문자 — 제어·C1, 양방향 표시·제어(U+061C, U+200E/F,
// U+202A–202E, U+2066–2069), 폭 없는 문자(U+200B–200D, U+2060–2064, U+FEFF), 줄·문단 구분(U+2028/9).
// 도우미 SEAuth.safeText와 같은 목록이다(⑥ 감사 12/10 nit 1).
func seHiddenRune(r rune) bool {
	switch {
	case r < 0x20, r == 0x7f, r >= 0x80 && r < 0xa0:
		return true
	case r == 0x061c, r == 0x200e, r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	case r >= 0x200b && r <= 0x200d, r >= 0x2060 && r <= 0x2064, r == 0xfeff, r == 0x2028, r == 0x2029:
		return true
	}
	return false
}

// seBlankRune: 이름에서만 빼는 안 보이거나 빈칸처럼 보이는 문자(⑥ 감사 12/10 낮은 nit) — 소프트 하이픈 U+00AD,
// U+034F, U+180E, 한글 채움 U+115F·U+1160·U+3164·U+FFA0, 점자 빈칸 U+2800, 이형 선택자 U+FE00–FE0F·U+E0100–E01EF,
// 태그 U+E0000–E007F. label 검사(seHiddenRune·도우미 safeText)에는 넣지 않는다: 서버가 만든 사유 글에는 이름을 거른 뒤라 오지 않는다.
func seBlankRune(r rune) bool {
	switch {
	case r == 0x00ad, r == 0x034f, r == 0x180e, r == 0x115f, r == 0x1160, r == 0x3164, r == 0xffa0, r == 0x2800:
		return true
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef, r >= 0xe0000 && r <= 0xe007f:
		return true
	}
	return false
}

// seLookalike: 이름 안에서 사유 글의 칸 나눔(「 · 」)이나 user@host처럼 보일 수 있는 문자 — 빈칸으로 바꾼다
// (이름 「a · b · qa@evil:22」가 창 앞쪽에 가짜 목적지를 보이지 않게, ⑥ 감사 12/10 nit 2).
func seLookalike(r rune) bool {
	switch r {
	case '@', 0xff20, 0xfe6b, // @ ＠ ﹫
		0x00b7, 0x2027, 0x2022, 0x2219, 0x22c5, 0x30fb, 0xff65, 0x0387, 0x16eb, 0x2e31, // · ‧ • ∙ ⋅ ・ ･ · ᛫ ⸱
		0x318d, 0x2024, 0x2981: // ㆍ ․ ⦁
		return true
	}
	return false
}
