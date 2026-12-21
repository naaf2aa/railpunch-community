package main

// 1.3.0 원격지 목록(설계 문서, 감사 통과 12/10).
//   - <state>/remotes.json(0600, 임시 파일 rename). 개인 키·비밀번호는 넣지 않는다.
//   - 항목마다 HMAC-SHA256. 열쇠는 키체인 「Railpunch remotes mac」 32바이트. 대상은 id·host·port·user·dir·cmd·agent·auth·hostKeyFP
//     (길이를 uvarint로 붙여 이음). 틀리면 verified:false — 열지 않고 409 remote-recheck, Mac 화면에서 confirm으로만 되살림.
//   - 읽기는 인증된 모두(Mac 화면·짝 휴대폰). 바꾸기(등록·고치기·지우기·confirm·ssh config 가져오기)는 actorOf=="mac"만.
//     MCP 도구는 없음(1.3.0 감사 1). ⑦ 경유 허용 목록에도 넣지 않음.
//   - 열기: Mac 화면은 바로 ① sshOpen, 휴대폰은 ③ gatePass(그 기기·ssh-open 15분 유지) 통과 뒤. 관문이 없으면 휴대폰 열기 꺼짐.
//   - audit에는 id·이름만(시작 명령은 적지 않음).

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	kcRemotesService = "Railpunch remotes mac"
	kcRemotesAcct    = "default"
	kcRemotesLabel   = "Railpunch 원격지 목록 서명 열쇠"
	remotesMax       = 200
	remotesSigTagV1  = "rp-remote-v1" // 읽기만: jump·group이 모두 빈 값일 때만 받는다(⑥ 감사 1)
	remotesSigTag    = "rp-remote-v2" // 늘 이것으로 쓴다(jump·group 포함)
	remoteGroupsMax  = 50
)

// remoteIDRe: 원격지·그룹 id(newRemoteID, 16 hex). jump·group·ref·① via가 모두 이 꼴만 받는다.
var remoteIDRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

var remoteColors = map[string]bool{"": true, "blue": true, "orange": true, "teal": true, "brown": true, "olive": true, "purple": true} // DESIGN 노선 6색(웹 LINE_COLORS 순서), 빈 값 = 첫 색

type remoteEntry struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Host         string   `json:"host"`
	Port         int      `json:"port"`
	User         string   `json:"user"`
	Color        string   `json:"color,omitempty"`
	Tint         string   `json:"tint,omitempty"` // 종이 색(프로젝트 tint와 같은 열쇠, marks.go tintKeys). 노선 color와 따로, 서명 밖. 비면 없음
	Tags         []string `json:"tags,omitempty"`
	Dir          string   `json:"dir,omitempty"`
	Cmd          string   `json:"cmd,omitempty"`
	Agent        string   `json:"agent"`
	Auth         string   `json:"auth"`
	Jump         string   `json:"jump,omitempty"`  // 점프 원격지 id(깊이 1)
	Group        string   `json:"group,omitempty"` // 그룹 id
	HostKeyFP    string   `json:"hostKeyFP,omitempty"`
	NeedsHostKey bool     `json:"needsHostKey,omitempty"`
	Source       string   `json:"source,omitempty"`
	CreatedAt    string   `json:"createdAt,omitempty"`
	LastUsed     string   `json:"lastUsed,omitempty"`
	LastOK       string   `json:"lastOK,omitempty"`       // 마지막 접속 성공 시각(remotes_result.go, 서명 밖)
	LastFail     string   `json:"lastFail,omitempty"`     // 마지막 접속 실패 시각(서명 밖)
	LastFailKind string   `json:"lastFailKind,omitempty"` // 실패 갈래(sshFailKinds 낱말만, 서명 밖)
	ResultFrom   string   `json:"resultFrom,omitempty"`   // 결과를 비운 시각(RFC3339Nano, 서명 밖). 이보다 먼저 만든 세션의 결과는 버린다. 화면에는 내지 않는다
	Mac          string   `json:"mac"`
}

type Remotes struct {
	mu     sync.Mutex
	path   string
	list   []*remoteEntry
	groups []*remoteGroup
	broken bool // 파일을 읽지 못함: 덮어쓰지 않게 바꾸기를 막는다

	keyMu sync.Mutex
	key   []byte
}

// remotesKeyFn: 서명 열쇠. 시험에서 바꾼다.
var remotesKeyFn = remotesKeyKeychain

func remotesKeyKeychain(create bool) ([]byte, error) {
	b, err := kcGetWait(kcRemotesService, kcRemotesAcct)
	if err == nil {
		if len(b) != 32 {
			return nil, errors.New("원격지 서명 열쇠 길이가 맞지 않습니다")
		}
		return b, nil
	}
	if !create || !errors.Is(err, errKCNotFound) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := kcPut(kcRemotesService, kcRemotesAcct, kcRemotesLabel, k); err != nil {
		return nil, err
	}
	if got, err := kcGetWait(kcRemotesService, kcRemotesAcct); err != nil || !bytes.Equal(got, k) {
		return nil, fmt.Errorf("원격지 서명 열쇠를 다시 읽어 맞추지 못했습니다: %v", err)
	}
	log.Printf("원격지 목록: 키체인에 서명 열쇠를 새로 만들었습니다")
	return k, nil
}

// 목록 갱신은 서명 열쇠를 만들지 않는다. 빈 목록은 키체인에 접근할 필요도 없다.
func (rs *Remotes) listKey() ([]byte, error) {
	rs.mu.Lock()
	empty := len(rs.list) == 0 && len(rs.groups) == 0
	rs.mu.Unlock()
	if empty {
		return nil, nil
	}
	return rs.loadKey(false)
}
func (rs *Remotes) signKey() ([]byte, error) { return rs.loadKey(true) }
func (rs *Remotes) loadKey(create bool) ([]byte, error) {
	rs.keyMu.Lock()
	defer rs.keyMu.Unlock()
	if rs.key != nil {
		return rs.key, nil
	}
	k, err := remotesKeyFn(create)
	if !kcAvailable && errors.Is(err, errKCUnavailable) {
		// 목록 위변조 검사 전용. SSH 개인 키와 독립된 호스트별 난수.
		path := filepath.Join(filepath.Dir(rs.path), "remotes.hmac")
		k, err = os.ReadFile(path)
		if create && os.IsNotExist(err) {
			k = make([]byte, 32)
			if _, err = rand.Read(k); err == nil {
				var f *os.File
				f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err == nil {
					if err = restrictSSHFile(path); err == nil {
						_, err = f.Write(k)
					}
					if e := f.Close(); err == nil {
						err = e
					}
				}
			}
		}
		if err == nil && (!sshPrivateFile(path) || len(k) != 32) {
			err = errors.New("invalid remote signing key")
		}
	}
	if err != nil {
		return nil, err
	}
	rs.key = k
	return k, nil
}

func loadRemotes(state string) *Remotes {
	rs := &Remotes{path: filepath.Join(state, "remotes.json")}
	fi, err := os.Stat(rs.path)
	if errors.Is(err, os.ErrNotExist) {
		return rs
	}
	if err == nil && fi.Mode().Perm() != 0o600 {
		if os.Chmod(rs.path, 0o600) == nil {
			log.Printf("원격지 목록: 파일 권한을 0600으로 고쳤습니다(%o였음)", fi.Mode().Perm())
		}
	}
	b, err := os.ReadFile(rs.path)
	if err != nil {
		log.Printf("원격지 목록을 읽지 못했습니다: %v", err)
		rs.broken = true
		return rs
	}
	var f struct {
		Remotes []*remoteEntry `json:"remotes"`
		Groups  []*remoteGroup `json:"groups"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		log.Printf("원격지 목록 파일이 깨졌습니다(바꾸기를 막습니다): %v", err)
		rs.broken = true
		return rs
	}
	for _, e := range f.Remotes {
		if e != nil {
			rs.list = append(rs.list, e)
		}
	}
	for _, g := range f.Groups {
		if g != nil {
			rs.groups = append(rs.groups, g)
		}
	}
	return rs
}

// saveLocked: rs.mu를 쥐고 부른다.
func (rs *Remotes) saveLocked() error {
	b, err := json.MarshalIndent(map[string]any{"version": 2, "remotes": rs.list, "groups": rs.groups}, "", "  ")
	if err != nil {
		return err
	}
	tmp := rs.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil { // 남은 임시 파일의 권한이 넓었어도
		_ = f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, rs.path)
}

// ── 서명 ──

func lenJoin(fs ...string) []byte {
	var b []byte
	for _, f := range fs {
		b = binary.AppendUvarint(b, uint64(len(f)))
		b = append(b, f...)
	}
	return b
}

func remoteSigInput(e *remoteEntry) []byte {
	return lenJoin(remotesSigTag, e.ID, e.Host, strconv.Itoa(e.Port), e.User, e.Dir, e.Cmd, e.Agent, e.Auth, e.HostKeyFP, e.Jump, e.Group)
}

// remoteSigInputV1: 1.3.0 처음 꼴(jump·group 없음). 검증에만.
func remoteSigInputV1(e *remoteEntry) []byte {
	return lenJoin(remotesSigTagV1, e.ID, e.Host, strconv.Itoa(e.Port), e.User, e.Dir, e.Cmd, e.Agent, e.Auth, e.HostKeyFP)
}

func remoteSig(key []byte, e *remoteEntry) string {
	m := hmac.New(sha256.New, key)
	m.Write(remoteSigInput(e))
	return hex.EncodeToString(m.Sum(nil))
}

func remoteVerified(key []byte, e *remoteEntry) bool {
	if key == nil {
		return false
	}
	got, err := hex.DecodeString(e.Mac)
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, key)
	m.Write(remoteSigInput(e))
	if hmac.Equal(got, m.Sum(nil)) {
		return true
	}
	if e.Jump != "" || e.Group != "" { // v1 되받기는 새 칸이 모두 빈 값일 때만(⑥ 감사 1)
		return false
	}
	m = hmac.New(sha256.New, key)
	m.Write(remoteSigInputV1(e))
	return hmac.Equal(got, m.Sum(nil))
}

// finalCmd: ①에 넘기는 최종 명령. 시작 명령이 있으면 그것, 없으면 claude·codex, 셸이면 빈 값(로그인 셸).
func (e *remoteEntry) finalCmd() string {
	if e.Cmd != "" {
		return e.Cmd
	}
	switch e.Agent {
	case "claude", "codex":
		return e.Agent
	}
	return ""
}

// ── 입력 검사 ──

var (
	remoteHostRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,252}$`)
	remoteUserRe = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]{0,63}$`)
)

func hasCtl(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || isBidiCtl(r) {
			return true
		}
	}
	return false
}

// isBidiCtl: 양방향 제어 문자(휴대폰 관문 문구 위장 막기, ③ 감사).
func isBidiCtl(r rune) bool {
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x200e || r == 0x200f || r == 0x061c
}

func validRemoteHost(h string) bool {
	if strings.HasPrefix(strings.ToLower(h), "rp-via-") { // ① 경유 known_hosts 별칭과 겹치지 않게(⑥ 감사 3)
		return false
	}
	if remoteHostRe.MatchString(h) {
		return true
	}
	if strings.Contains(h, ":") { // IPv6(괄호 없이)
		ip := net.ParseIP(h)
		return ip != nil && ip.To4() == nil
	}
	return false
}

type remoteInput struct {
	Name  *string   `json:"name"`
	Host  *string   `json:"host"`
	Port  *int      `json:"port"`
	User  *string   `json:"user"`
	Color *string   `json:"color"`
	Tint  *string   `json:"tint"`
	Tags  *[]string `json:"tags"`
	Dir   *string   `json:"dir"`
	Cmd   *string   `json:"cmd"`
	Agent *string   `json:"agent"`
	Auth  *string   `json:"auth"`
	Jump  *string   `json:"jump"`
	Group *string   `json:"group"`
}

// apply: in의 칸을 e에 넣고 검사한다. 오류면 (code, 문장).
func (in *remoteInput) apply(e *remoteEntry) (string, string) {
	if code, msg := in.rawCtl(); code != "" { // 다듬기 전 원문에서(양 끝 LF·TAB·U+0085도, 감사 ⑤-3)
		return code, msg
	}
	if in.Name != nil {
		e.Name = strings.TrimSpace(*in.Name)
	}
	if in.Host != nil {
		h, ok := unbracketHost(strings.TrimSpace(*in.Host))
		if !ok {
			return "remote-host", "주소의 [ ]는 IPv6 주소를 감쌀 때만 쓸 수 있습니다"
		}
		e.Host = h
	}
	if in.Port != nil {
		e.Port = *in.Port
	}
	if in.User != nil {
		e.User = strings.TrimSpace(*in.User)
	}
	if in.Color != nil {
		e.Color = *in.Color
	}
	if in.Tint != nil {
		e.Tint = *in.Tint
	}
	if in.Tags != nil {
		e.Tags = nil
		for _, t := range *in.Tags {
			if t = strings.TrimSpace(t); t != "" {
				e.Tags = append(e.Tags, t)
			}
		}
	}
	if in.Dir != nil {
		e.Dir = strings.TrimSpace(*in.Dir)
	}
	if in.Cmd != nil {
		e.Cmd = strings.TrimSpace(*in.Cmd)
	}
	if in.Agent != nil {
		e.Agent = *in.Agent
	}
	if in.Auth != nil {
		e.Auth = *in.Auth
	}
	if e.Port == 0 {
		e.Port = 22
	}
	if in.Jump != nil {
		e.Jump = *in.Jump
	}
	if in.Group != nil {
		e.Group = *in.Group
	}
	if e.Agent == "" && e.Group == "" { // 그룹이 없으면 물려받을 곳이 없다
		e.Agent = "shell"
	}
	if e.Auth == "" {
		e.Auth = "railpunch"
	}
	return validateRemote(e)
}

// rawCtl: 들어온 글 원문에 제어 문자·양방향 제어 문자가 있으면 오류.
func (in *remoteInput) rawCtl() (string, string) {
	for _, f := range []struct {
		v         *string
		code, msg string
	}{
		{in.Name, "name-bad-char", "이름에 쓸 수 없는 문자가 있습니다"},
		{in.Host, "remote-host", "주소에 줄바꿈·제어 문자를 쓸 수 없습니다"},
		{in.User, "remote-user", "사용자 이름에 줄바꿈·제어 문자를 쓸 수 없습니다"},
		{in.Color, "remote-color", "고를 수 없는 색입니다"},
		{in.Tint, "remote-tint", "고를 수 없는 종이 색입니다"},
		{in.Dir, "remote-dir", "시작 폴더에 줄바꿈·제어 문자를 쓸 수 없습니다"},
		{in.Cmd, "remote-cmd", "시작 명령에 줄바꿈·제어 문자를 쓸 수 없습니다"},
		{in.Agent, "remote-agent", "에이전트는 claude·codex·셸 가운데 하나입니다"},
		{in.Auth, "remote-auth", "인증 방식이 올바르지 않습니다"},
		{in.Jump, "remote-jump", "점프 호스트는 등록된 원격지에서 골라 주세요"},
		{in.Group, "remote-group", "그룹은 있는 그룹에서 골라 주세요"},
	} {
		if f.v != nil && hasCtl(*f.v) {
			return f.code, f.msg
		}
	}
	if in.Tags != nil {
		for _, t := range *in.Tags {
			if hasCtl(t) {
				return "remote-tags", "태그에 줄바꿈·제어 문자를 쓸 수 없습니다"
			}
		}
	}
	return "", ""
}

// unbracketHost: 「[…]」는 양쪽 괄호가 맞고 안이 IPv6일 때만 벗긴다. 한쪽만 있거나 안이 IPv6가 아니면 false.
func unbracketHost(h string) (string, bool) {
	open, close := strings.HasPrefix(h, "["), strings.HasSuffix(h, "]")
	if !open && !close {
		return h, true
	}
	if !open || !close || len(h) < 3 {
		return "", false
	}
	in := h[1 : len(h)-1]
	if ip := net.ParseIP(in); ip == nil || ip.To4() != nil || !strings.Contains(in, ":") {
		return "", false
	}
	return in, true
}

func validateRemote(e *remoteEntry) (string, string) {
	switch {
	case hasCtl(e.Name): // 제어·양방향 문자(목록·관문 문구에서 이름이 뒤집혀 보이지 않게)
		return "name-bad-char", "이름에 쓸 수 없는 문자가 있습니다"
	case e.Name == "" || utf8.RuneCountInString(e.Name) > 60:
		return "remote-name", "이름은 1~60자로 적어 주세요"
	case !validRemoteHost(e.Host):
		return "remote-host", "주소는 호스트 이름이나 IP로 적어 주세요(-로 시작할 수 없습니다)"
	case e.Port < 1 || e.Port > 65535:
		return "remote-port", "포트는 1~65535입니다"
	case !remoteUserRe.MatchString(e.User):
		return "remote-user", "사용자 이름은 영문·숫자·. _ -만 쓸 수 있습니다(-로 시작할 수 없습니다)"
	case !remoteColors[e.Color]:
		return "remote-color", "고를 수 없는 색입니다"
	case e.Tint != "" && !slices.Contains(tintKeys, e.Tint):
		return "remote-tint", "고를 수 없는 종이 색입니다"
	case len(e.Tags) > 8:
		return "remote-tags", "태그는 8개까지입니다"
	case len(e.Dir) > 1024 || hasCtl(e.Dir):
		return "remote-dir", "시작 폴더는 한 줄 1024바이트까지입니다"
	case len(e.Cmd) > 2000 || hasCtl(e.Cmd):
		return "remote-cmd", "시작 명령은 한 줄 2000바이트까지입니다(줄바꿈·제어 문자 없이)"
	case e.Agent != "claude" && e.Agent != "codex" && e.Agent != "shell" && !(e.Agent == "" && e.Group != ""):
		return "remote-agent", "에이전트는 claude·codex·셸 가운데 하나입니다(그룹이 있으면 비워서 물려받기)"
	case e.Jump != "" && (!remoteIDRe.MatchString(e.Jump) || e.Jump == e.ID):
		return "remote-jump", "점프 호스트는 자기 자신이 아닌 등록된 원격지에서 골라 주세요"
	case e.Group != "" && !remoteIDRe.MatchString(e.Group):
		return "remote-group", "그룹은 있는 그룹에서 골라 주세요"
	case e.Auth != "railpunch" && e.Auth != "agent" && e.Auth != "both" && e.Auth != "se" && !fileAuthPattern.MatchString(e.Auth): // se = 이 Mac의 Secure Enclave 키만(설계/1.3.0 Secure Enclave 키)
		return "remote-auth", "인증 방식이 올바르지 않습니다"
	}
	for _, t := range e.Tags {
		if utf8.RuneCountInString(t) > 24 || hasCtl(t) {
			return "remote-tags", "태그는 24자까지입니다"
		}
	}
	return "", ""
}

func newRemoteID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ── 화면에 내는 값 ──

type remoteView struct {
	*remoteEntry
	Verified  bool            `json:"verified"`
	Which     string          `json:"which,omitempty"` // 다시 확인이 필요한 쪽: target | jump | group
	Runs      string          `json:"runs"`            // 접속하면 실행되는 최종 명령(그룹에서 물려받은 값 포함, 빈 값 = 로그인 셸)
	Effective remoteEffective `json:"effective"`
	From      remoteFrom      `json:"from"`
	JumpName  string          `json:"jumpName,omitempty"`
	Mac       string          `json:"mac,omitempty"` // 서명 값은 내지 않는다
	JL        *remoteJL       `json:"jl,omitempty"`  // 점프용 줄 요약(점프로 쓰이거나 쓰였던 원격지, Mac 화면만, remotes_result.go)
}

func (rs *Remotes) viewLocked(key []byte, e *remoteEntry) remoteView {
	c := *e
	remoteResultClean(&c)
	ef, fr, _ := rs.effectiveLocked(e)
	v := remoteView{remoteEntry: &c, Runs: ef.Runs, Effective: ef, From: fr}
	if res, code := rs.resolveLocked(key, e, ""); code == "" {
		v.Verified = true
	} else {
		v.Which = res.Which
	}
	if e.Jump != "" {
		if j := rs.find(e.Jump); j != nil {
			v.JumpName = j.Name
		}
	}
	return v
}

func (rs *Remotes) find(id string) *remoteEntry {
	for _, e := range rs.list {
		if e.ID == id {
			return e
		}
	}
	return nil
}

func remoteMacOnly(w http.ResponseWriter, r *http.Request) bool {
	if actorOf(r) != "mac" {
		writeCode(w, 403, "remotes-mac-only", "원격지 등록·고치기·지우기는 이 Mac 화면에서만 할 수 있습니다", nil)
		return false
	}
	return true
}

// remoteKeyOr503: 바꾸기에 쓸 서명 열쇠. 없으면 503을 쓰고 nil.
func (s *Server) remoteKeyOr503(w http.ResponseWriter) []byte {
	k, err := s.remotes.signKey()
	if err != nil {
		log.Printf("원격지 목록: 서명 열쇠를 얻지 못했습니다: %v", err)
		writeCode(w, 503, "remotes-key", "키체인에서 원격지 서명 열쇠를 얻지 못했습니다. 키체인 접근을 허락한 뒤 다시 해 주세요", nil)
		return nil
	}
	return k
}

func (s *Server) remotesBroken(w http.ResponseWriter) bool {
	if s.remotes.broken {
		writeCode(w, 500, "remotes-file-broken", "원격지 목록 파일을 읽지 못해 바꿀 수 없습니다(서버 로그를 보세요)", nil)
		return true
	}
	return false
}

func writeRecheck(w http.ResponseWriter, which string) {
	writeCode(w, 409, "remote-recheck", "이 원격지(또는 점프·그룹)는 목록 파일이 바뀌어 서명이 맞지 않습니다. Mac 화면에서 다시 확인해 주세요", map[string]any{"which": which})
}

// GET /api/remotes
func (s *Server) remotesList(w http.ResponseWriter, r *http.Request) {
	key, kerr := s.remotes.listKey()
	if kerr != nil {
		key = nil
	}
	rs := s.remotes
	var jl map[string]*remoteJL
	if actorOf(r) == "mac" { // 휴대폰에는 내지 않는다(점프용 줄은 Mac 화면에서만 다룬다)
		jl = s.remoteJLs()
	}
	rs.mu.Lock()
	out := make([]remoteView, 0, len(rs.list))
	for _, e := range rs.list {
		v := rs.viewLocked(key, e)
		v.JL = jl[e.ID]
		out = append(out, v)
	}
	groups := make([]map[string]any, 0, len(rs.groups))
	for _, g := range rs.groups {
		groups = append(groups, groupView(key, g))
	}
	rs.mu.Unlock()
	writeJSON(w, map[string]any{
		"remotes":   out,
		"groups":    groups,
		"keyOK":     kerr == nil,
		"broken":    rs.broken,
		"phoneOpen": remoteGatePassFn != nil,
		"sshReady":  remoteOpenFn != nil,
	})
}

func decodeRemoteInput(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(v); err != nil {
		writeCode(w, 400, "bad-request", "요청 형식이 올바르지 않습니다", nil)
		return false
	}
	return true
}

// linkCheckLocked: 점프·그룹 이음 검사(바뀐 칸만). 점프는 서명 맞고 점프 없는 다른 원격지, 깊이 1.
func (rs *Remotes) linkCheckLocked(key []byte, n *remoteEntry, old *remoteEntry) (string, string) {
	jumpChanged := old == nil || old.Jump != n.Jump
	if n.Jump != "" && jumpChanged {
		j := rs.find(n.Jump)
		if j == nil || j.ID == n.ID || j.Jump != "" || !remoteVerified(key, j) {
			return "remote-jump", "점프 호스트는 서명이 맞고 스스로는 점프를 쓰지 않는 다른 원격지만 고를 수 있습니다"
		}
	}
	if n.Jump != "" && old != nil {
		for _, e := range rs.list {
			if e.Jump == n.ID {
				return "remote-jump", "다른 원격지가 이 원격지를 점프로 쓰고 있어 점프를 달 수 없습니다(한 번만 거칠 수 있습니다)"
			}
		}
	}
	if n.Group != "" && (old == nil || old.Group != n.Group) {
		if g := rs.findGroup(n.Group); g == nil || !groupVerified(key, g) {
			return "remote-group", "그룹은 서명이 맞는 있는 그룹에서 골라 주세요"
		}
	}
	return "", ""
}

// POST /api/remotes
func (s *Server) remotesCreate(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	var in remoteInput
	if !decodeRemoteInput(w, r, &in) {
		return
	}
	key := s.remoteKeyOr503(w)
	if key == nil {
		return
	}
	e := &remoteEntry{ID: newRemoteID(), Source: "manual", CreatedAt: time.Now().Format(time.RFC3339), NeedsHostKey: true}
	if code, msg := in.apply(e); code != "" {
		writeCode(w, 400, code, msg, nil)
		return
	}
	rs := s.remotes
	rs.mu.Lock()
	if len(rs.list) >= remotesMax {
		rs.mu.Unlock()
		writeCode(w, 409, "remotes-full", "원격지는 200개까지 둘 수 있습니다", nil)
		return
	}
	if code, msg := rs.linkCheckLocked(key, e, nil); code != "" {
		rs.mu.Unlock()
		writeCode(w, 400, code, msg, nil)
		return
	}
	e.Mac = remoteSig(key, e)
	rs.list = append(rs.list, e)
	err := rs.saveLocked()
	if err != nil {
		rs.list = rs.list[:len(rs.list)-1]
	}
	v := rs.viewLocked(key, e)
	rs.mu.Unlock()
	if err != nil {
		log.Printf("원격지 목록을 저장하지 못했습니다: %v", err)
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	if s.inheritHostKey(e.ID) { // 같은 열쇠의 승인된 원격지 지문 = known_hosts 줄이면 이어받기(remotes_hostkey.go)
		if nv, ok := s.remoteViewOf(e.ID); ok {
			v = nv
		}
	}
	s.audit.log(actorOf(r), "remote-add", e.ID, clip(e.Name, 60))
	writeJSON(w, v)
}

// PATCH /api/remotes/{id}: 서명이 틀린 항목은 고치지 않는다(보지 못한 값을 다시 서명하지 않게).
// 주소·포트·점프가 바뀌면 호스트 키 다시 승인(옛 줄은 옛 경유로 지움).
func (s *Server) remotesEdit(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	var in remoteInput
	if !decodeRemoteInput(w, r, &in) {
		return
	}
	key := s.remoteKeyOr503(w)
	if key == nil {
		return
	}
	rs := s.remotes
	rs.mu.Lock()
	e := rs.find(r.PathValue("id"))
	if e == nil {
		rs.mu.Unlock()
		writeCode(w, 404, "not-found", "없는 원격지입니다", nil)
		return
	}
	if !remoteVerified(key, e) {
		rs.mu.Unlock()
		writeRecheck(w, "target")
		return
	}
	old := *e
	n := *e
	if code, msg := in.apply(&n); code != "" {
		rs.mu.Unlock()
		writeCode(w, 400, code, msg, nil)
		return
	}
	if code, msg := rs.linkCheckLocked(key, &n, &old); code != "" {
		rs.mu.Unlock()
		writeCode(w, 400, code, msg, nil)
		return
	}
	remoteResultReset(&old, &n)
	reapprove := n.Host != old.Host || n.Port != old.Port || n.Jump != old.Jump
	if reapprove {
		n.HostKeyFP, n.NeedsHostKey = "", true
	}
	n.Mac = remoteSig(key, &n)
	*e = n
	err := rs.saveLocked()
	if err != nil {
		*e = old
	}
	v := rs.viewLocked(key, e)
	shared := rs.khSharedLocked(key, entryKH(&old), old.ID) // 옛 줄을 다른 원격지도 쓰면 지우지 않는다
	rs.mu.Unlock()
	if err != nil {
		log.Printf("원격지 목록을 저장하지 못했습니다: %v", err)
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	if reapprove && old.HostKeyFP != "" && !shared && remoteForgetHostKeyFn != nil {
		if err := remoteForgetHostKeyFn(old.Host, old.Port, old.Jump); err != nil {
			log.Printf("원격지 %s: 옛 호스트 키 줄을 지우지 못했습니다: %v", old.ID, err)
		}
	}
	if reapprove && s.inheritHostKey(n.ID) { // 옛 줄을 지운 뒤 새 주소로(remotes_hostkey.go)
		if nv, ok := s.remoteViewOf(n.ID); ok {
			v = nv
		}
	}
	s.audit.log(actorOf(r), "remote-edit", n.ID, clip(n.Name, 60))
	writeJSON(w, map[string]any{"remote": v, "hostKeyReapprove": reapprove})
}

// DELETE /api/remotes/{id} {"forgetHostKey":bool}
// 열쇠가 없으면 503(목록·known_hosts 그대로). 다른 원격지가 점프로 쓰면 409 remote-in-use.
// 서명이 틀린 항목은 목록에서만 지우고 그 host·port로 known_hosts에 손대지 않는다(감사 ⑤-1).
func (s *Server) remotesDelete(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	var in struct {
		ForgetHostKey bool `json:"forgetHostKey"`
	}
	if r.ContentLength != 0 {
		if !decodeRemoteInput(w, r, &in) {
			return
		}
	}
	key := s.remoteKeyOr503(w)
	if key == nil {
		return
	}
	rs := s.remotes
	rs.mu.Lock()
	id := r.PathValue("id")
	idx := -1
	var usedBy []string
	for i, e := range rs.list {
		if e.ID == id {
			idx = i
		}
		if e.Jump == id {
			usedBy = append(usedBy, e.Name)
		}
	}
	if idx < 0 {
		rs.mu.Unlock()
		writeCode(w, 404, "not-found", "없는 원격지입니다", nil)
		return
	}
	if len(usedBy) > 0 {
		rs.mu.Unlock()
		writeCode(w, 409, "remote-in-use", "다른 원격지가 이 원격지를 점프 호스트로 쓰고 있습니다. 그쪽 점프를 먼저 바꿔 주세요", map[string]any{"usedBy": usedBy})
		return
	}
	old := rs.list
	e := rs.list[idx]
	verified := remoteVerified(key, e)
	rs.list = append(append([]*remoteEntry{}, old[:idx]...), old[idx+1:]...)
	err := rs.saveLocked()
	if err != nil {
		rs.list = old
	}
	shared := rs.khSharedLocked(key, entryKH(e), e.ID) // 같은 줄을 다른 원격지가 쓰면 지우지 않는다(remotes_hostkey.go)
	rs.mu.Unlock()
	if err != nil {
		log.Printf("원격지 목록을 저장하지 못했습니다: %v", err)
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	forgot := false
	if in.ForgetHostKey && verified && !shared && remoteForgetHostKeyFn != nil {
		if err := remoteForgetHostKeyFn(e.Host, e.Port, e.Jump); err != nil {
			log.Printf("원격지 %s: 호스트 키 줄을 지우지 못했습니다: %v", e.ID, err)
		} else {
			forgot = true
		}
	}
	if in.ForgetHostKey && !verified {
		log.Printf("원격지 %s: 서명이 맞지 않아 known_hosts 줄은 지우지 않았습니다", e.ID)
	}
	s.audit.log(actorOf(r), "remote-delete", e.ID, clip(e.Name, 60))
	out := map[string]any{"ok": true, "forgotHostKey": forgot, "verified": verified}
	if in.ForgetHostKey && verified && shared {
		out["hostKeyShared"] = true
	}
	writeJSON(w, out)
}

// POST /api/remotes/{id}/confirm {host,port,user,dir,cmd,agent,auth,jump,group}: 화면에 보인 값이 지금 파일 값과 모두 같을 때만 다시 서명한다.
// 호스트 키는 믿지 않고 다시 승인받는다.
func (s *Server) remotesConfirm(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	var in struct {
		Host  string `json:"host"`
		Port  int    `json:"port"`
		User  string `json:"user"`
		Dir   string `json:"dir"`
		Cmd   string `json:"cmd"`
		Agent string `json:"agent"`
		Auth  string `json:"auth"`
		Jump  string `json:"jump"`
		Group string `json:"group"`
	}
	if !decodeRemoteInput(w, r, &in) {
		return
	}
	key := s.remoteKeyOr503(w)
	if key == nil {
		return
	}
	rs := s.remotes
	rs.mu.Lock()
	e := rs.find(r.PathValue("id"))
	if e == nil {
		rs.mu.Unlock()
		writeCode(w, 404, "not-found", "없는 원격지입니다", nil)
		return
	}
	if remoteVerified(key, e) {
		v := rs.viewLocked(key, e)
		rs.mu.Unlock()
		writeJSON(w, map[string]any{"remote": v, "changed": false})
		return
	}
	if in.Host != e.Host || in.Port != e.Port || in.User != e.User || in.Dir != e.Dir || in.Cmd != e.Cmd || in.Agent != e.Agent || in.Auth != e.Auth || in.Jump != e.Jump || in.Group != e.Group {
		rs.mu.Unlock()
		writeCode(w, 409, "remote-changed", "화면에 보인 값과 목록 파일 값이 다릅니다. 목록을 새로 받아 다시 확인해 주세요", nil)
		return
	}
	chk := *e
	chk.Name = "x" // 이름은 서명 대상이 아니다: 저장된 이름의 문자로 다시 확인을 막지 않는다(고칠 때만 막음)
	if code, msg := validateRemote(&chk); code != "" {
		rs.mu.Unlock()
		writeCode(w, 400, code, msg+"(고친 뒤 다시 등록해 주세요)", nil)
		return
	}
	if code, msg := rs.linkCheckLocked(key, e, nil); code != "" {
		rs.mu.Unlock()
		writeCode(w, 400, code, msg+"(점프·그룹을 먼저 다시 확인해 주세요)", nil)
		return
	}
	old := *e
	e.HostKeyFP, e.NeedsHostKey = "", true
	e.Mac = remoteSig(key, e)
	err := rs.saveLocked()
	if err != nil {
		*e = old
	}
	v := rs.viewLocked(key, e)
	shared := rs.khSharedLocked(key, entryKH(&old), old.ID)
	rs.mu.Unlock()
	if err != nil {
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	if old.HostKeyFP != "" && !shared && remoteForgetHostKeyFn != nil {
		_ = remoteForgetHostKeyFn(old.Host, old.Port, old.Jump)
	}
	if s.inheritHostKey(e.ID) { // 서명 맞는 다른 원격지가 같은 지문으로 승인했을 때만(remotes_hostkey.go)
		if nv, ok := s.remoteViewOf(e.ID); ok {
			v = nv
		}
	}
	s.audit.log(actorOf(r), "remote-confirm", e.ID, clip(e.Name, 60))
	writeJSON(w, map[string]any{"remote": v, "changed": true})
}

// POST /api/remotes/{id}/open {"project":…, "agent":…}
// agent는 유효 시작 명령이 비었을 때만(저장하지 않음). 휴대폰은 같은 유효 target의 action으로 관문(ref <id>/agent=<…>).
func (s *Server) remotesOpen(w http.ResponseWriter, r *http.Request) {
	a := actorOf(r)
	isMac := a == "mac"
	if !isMac && !strings.HasPrefix(a, "device:") {
		writeCode(w, 403, "remotes-forbidden", "원격지를 열 수 없습니다", nil)
		return
	}
	var in struct {
		Project string `json:"project"`
		Agent   string `json:"agent"`
		Lang    string `json:"lang"` // 휴대폰 관문 문구 언어(remotes_lang.go), 모르는 값은 en
	}
	if r.ContentLength != 0 {
		if !decodeRemoteInput(w, r, &in) {
			return
		}
	}
	res, code := s.resolveRemote(r.PathValue("id"), in.Agent)
	switch code {
	case "":
	case "not-found":
		writeCode(w, 404, code, "없는 원격지입니다", nil)
		return
	case "remote-recheck":
		writeRecheck(w, res.Which)
		return
	case "remote-agent-cmd":
		writeCode(w, 400, code, "시작 명령이 있는 원격지는 에이전트를 바꿔 열 수 없습니다", nil)
		return
	default:
		writeCode(w, 400, "remote-agent", "에이전트는 claude·codex·셸 가운데 하나입니다", nil)
		return
	}
	t := res.T
	lang := normGateLang(in.Lang)
	if _, err := sshCheckTarget(t); err != nil { // ① 실행 전 모양 검사를 관문보다 먼저(se 사용자 이름 등, 검토)
		writeCode(w, 400, "remote-target", err.Error(), nil)
		return
	}
	if !isMac {
		if remoteGatePassFn == nil {
			writeCode(w, 403, "phone-ssh-off", "휴대폰에서 원격지를 열려면 먼저 Mac 화면에서 관문(패스키·6자리)을 켜 주세요", nil)
			return
		}
		if which := res.approvedWhich(); which != "" {
			writeCode(w, 409, "hostkey-unapproved", "이 원격지의 호스트 키를 Mac 화면에서 먼저 승인해 주세요", map[string]any{"which": which})
			return
		}
		if targetNameBad(t) { // ③ 문구 검사가 gate-changed로만 막기 전에 분명한 code로(⑥ nit)
			writeCode(w, 409, "name-bad-char", nameBadOpenMsg, nil)
			return
		}
		if utf8.RuneCountInString(targetLabel(t, lang)) > gateLabelMax { // 명령을 숨긴 채 통과시키지 않는다: 자르지 않고 Mac 화면으로
			writeCode(w, 409, "gate-label-too-long", "시작 명령이 길어 휴대폰 관문에 다 보일 수 없습니다. Mac 화면에서 열어 주세요", nil)
			return
		}
		if err := remoteGatePassFn(s, r, "ssh-open", targetAction(t, lang)); err != nil {
			if remoteGateIsOff != nil && remoteGateIsOff(err) {
				writeCode(w, 403, "phone-ssh-off", "휴대폰에서 원격지를 열려면 먼저 Mac 화면에서 관문(패스키·6자리)을 켜 주세요", nil)
			} else {
				writeCode(w, 403, "gate-required", "관문을 먼저 통과해 주세요", map[string]any{"kind": "ssh-open", "ref": remoteRef(t.ID, in.Agent, lang)})
			}
			return
		}
	}
	if in.Project != "" && !s.projectExists(in.Project) {
		writeCode(w, 400, "bad-project", "없는 프로젝트입니다", nil)
		return
	}
	if remoteOpenFn == nil {
		writeCode(w, 501, "ssh-unavailable", "이 판에는 SSH 접속이 아직 없습니다", nil)
		return
	}
	t.Project = in.Project
	sid, err := remoteOpenFn(s, r, t)
	if err != nil {
		log.Printf("원격지 %s 열기 실패: %v", t.ID, err)
		writeCode(w, 502, "ssh-open-failed", "원격지에 접속하지 못했습니다: "+clip(err.Error(), 200), nil)
		return
	}
	s.remotes.touch(t.ID)
	s.audit.log(a, "remote-open", t.ID, clip(t.Name, 60)+" → "+sid)
	writeJSON(w, map[string]any{"id": sid})
}

// verifiedRemote: 열 수 있는(대상·점프·그룹 서명이 맞는) 항목의 사본. (nil, code)면 없거나 다시 확인.
func (s *Server) verifiedRemote(id string) (*remoteEntry, string) {
	res, code := s.resolveRemote(id, "")
	if code != "" {
		return nil, code
	}
	return &res.E, ""
}

func (s *Server) projectExists(id string) bool {
	if s.projects == nil {
		return false
	}
	s.projects.mu.Lock()
	defer s.projects.mu.Unlock()
	return s.projects.find(id) != nil
}

// touch: 마지막 접속(서명 대상 아님).
func (rs *Remotes) touch(id string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.broken {
		return
	}
	if e := rs.find(id); e != nil {
		e.LastUsed = time.Now().Format(time.RFC3339)
		if err := rs.saveLocked(); err != nil {
			log.Printf("원격지 목록을 저장하지 못했습니다: %v", err)
		}
	}
}

func init() {
	remoteSetHostKeyFn = func(s *Server, id, fp string) error { return s.remotes.setHostKey(id, fp) }
	remoteClearHostKeyFn = func(s *Server, host string, port int, via string) error {
		_, err := s.remotes.clearHostKey(host, port, via)
		return err
	}
}

// clearHostKey: ①이 Mac 화면 「저장한 서버 키 지우기」 뒤 부른다. 같은 host·port·경유(via = 점프 id)를 쓰는 서명 맞는 항목의
// 지문을 비우고 다시 승인받게 다시 서명한다. 서명이 틀린 항목은 건드리지 않는다(어차피 열리지 않음). 바꾼 개수를 돌려준다.
func (rs *Remotes) clearHostKey(host string, port int, via string) (int, error) {
	key, err := rs.signKey()
	if err != nil {
		return 0, err
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.broken {
		return 0, errors.New("원격지 목록 파일을 읽지 못했습니다")
	}
	var backup []remoteEntry
	var changed []*remoteEntry
	for _, e := range rs.list {
		if e.Host != host || e.Port != port || e.Jump != via || !remoteVerified(key, e) || (e.HostKeyFP == "" && e.NeedsHostKey) {
			continue
		}
		backup = append(backup, *e)
		changed = append(changed, e)
		e.HostKeyFP, e.NeedsHostKey = "", true
		e.Mac = remoteSig(key, e)
	}
	if len(changed) == 0 {
		return 0, nil
	}
	if err := rs.saveLocked(); err != nil {
		for i, e := range changed {
			*e = backup[i]
		}
		return 0, err
	}
	return len(changed), nil
}

// setHostKey: ①이 Mac 화면 승인 뒤 부른다(점프 홉이면 점프 원격지 id로). 서명이 맞는 항목에만 지문을 넣고 다시 서명한다.
func (rs *Remotes) setHostKey(id, fp string) error {
	if !strings.HasPrefix(fp, "SHA256:") || len(fp) > 100 || hasCtl(fp) {
		return errors.New("호스트 키 지문 형식이 올바르지 않습니다")
	}
	key, err := rs.signKey()
	if err != nil {
		return err
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.broken {
		return errors.New("원격지 목록 파일을 읽지 못했습니다")
	}
	e := rs.find(id)
	if e == nil {
		return errors.New("없는 원격지입니다")
	}
	if !remoteVerified(key, e) {
		return errors.New("remote-recheck")
	}
	old := *e
	e.HostKeyFP, e.NeedsHostKey = fp, false
	e.Mac = remoteSig(key, e)
	if err := rs.saveLocked(); err != nil {
		*e = old
		return err
	}
	return nil
}
