package main

// SSH 호스트 키(1.3.0 ①): Railpunch 전용 known_hosts와 승인 대기 목록.
//   - 파일: <상태 폴더>/ssh/known_hosts(0600, 폴더 0700). 사용자 ~/.ssh/known_hosts는 읽지도 쓰지도 않는다.
//   - 한 주소(host:port)에 키 하나. 쓰는 곳은 Mac 화면 승인(ssh_api.go)뿐, 지우는 곳은 Mac 화면·②의 원격지 고침·지움.
//   - 대기: 보관 프로세스가 처음 보는 키를 'h' 조각으로 알리면 주소별로 하나만 둔다. 같은 지문이면 합치고,
//     다른 지문이 오면 「서로 다른 키」로 둘 다 막는다(승인 409). 바뀐 키는 대기에 보이기만 하고 승인할 수 없다.

import (
	"bufio"
	"bytes"
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const sshPendTTL = 10 * time.Minute

var (
	sshStateMu sync.Mutex
	sshState   string     // 서버 상태 폴더(sshRoutes·sshOpen이 정한다)
	khMu       sync.Mutex // known_hosts 읽고 쓰기
)

func setSSHState(dir string) {
	sshStateMu.Lock()
	sshState = dir
	sshStateMu.Unlock()
}

func getSSHState() string {
	sshStateMu.Lock()
	defer sshStateMu.Unlock()
	return sshState
}

func sshDir(state string) string         { return filepath.Join(state, "ssh") }
func knownHostsPath(state string) string { return filepath.Join(sshDir(state), "known_hosts") }

func khAddr(host string, port int) string {
	return knownhosts.Normalize(net.JoinHostPort(host, strconv.Itoa(port)))
}

// viaRe: 점프 원격지 id(② newRemoteID, 16자리 hex). 하이픈이 들어가면 rp-via- 별칭이 겹칠 수 있어 이 꼴만 받는다(⑥ 감사).
var viaRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

var errBadVia = errors.New("점프 원격지 id가 올바르지 않습니다")

// khAddrVia: known_hosts 주소 열쇠. 점프를 거친 대상은 「rp-via-<점프 id>-」+정규화 주소(다른 망의 같은 내부 주소와 겹치지 않게).
func khAddrVia(host string, port int, via string) string {
	if via == "" {
		return khAddr(host, port)
	}
	return "rp-via-" + via + "-" + khAddr(host, port)
}

func checkVia(via string) error {
	if via != "" && !viaRe.MatchString(via) {
		return errBadVia
	}
	return nil
}

// khSplitVia: 열쇠를 다시 host·port·via로.
func khSplitVia(a string) (host string, port int, via string) {
	if strings.HasPrefix(a, "rp-via-") && len(a) > len("rp-via-")+17 && a[len("rp-via-")+16] == '-' {
		via, a = a[len("rp-via-"):len("rp-via-")+16], a[len("rp-via-")+17:]
	}
	host, port = a, 22
	if strings.HasPrefix(a, "[") {
		if h, p, err := net.SplitHostPort(a); err == nil {
			if n, err := strconv.Atoi(p); err == nil {
				host, port = strings.Trim(h, "[]"), n
			}
		}
	}
	return host, port, via
}

type khLine struct {
	Addr    string
	Key     ssh.PublicKey
	Revoked bool   // @revoked: 어느 주소에서든 이 키는 믿지 않는다(지우지 않고 보존)
	Raw     string // 우리가 쓰지 않는 표식 줄(@cert-authority 등)은 믿지 않고 그대로 보존
}

var (
	errHostKeyExists  = errors.New("이 주소에는 이미 승인된 호스트 키가 있습니다(먼저 지우세요)")
	errHostKeyRevoked = errors.New("폐기(@revoked)한 호스트 키입니다")
	errKHPerm         = errors.New("Railpunch known_hosts를 다른 사용자가 고칠 수 있게 되어 있어 믿지 않습니다(Mac 화면에서 확인하세요)")
)

// readKnownHosts: 우리 파일만. 없으면 빈 목록. 깨진 줄은 오류(조용히 넘기면 승인 상태를 잘못 볼 수 있다).
// 권한: 그룹·다른 사람 쓰기가 있으면 믿지 않고, 읽기만 열려 있으면 0600으로 좁힌다.
func readKnownHosts(state string) ([]khLine, error) {
	p := knownHostsPath(state)
	fi, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errKHPerm
	}
	if runtime.GOOS == "windows" {
		if !sshPrivateFile(p) {
			return nil, errKHPerm
		}
	} else if fi.Mode().Perm()&0o022 != 0 {
		return nil, errKHPerm
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o044 != 0 {
		_ = os.Chmod(p, 0o600)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var out []khLine
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		marker, hosts, key, _, _, err := ssh.ParseKnownHosts(line)
		if err != nil {
			return nil, errors.New("Railpunch known_hosts에 읽을 수 없는 줄이 있습니다")
		}
		switch marker {
		case "":
			for _, h := range hosts {
				out = append(out, khLine{Addr: h, Key: key})
			}
		case "revoked":
			for _, h := range hosts {
				out = append(out, khLine{Addr: h, Key: key, Revoked: true})
			}
		default:
			out = append(out, khLine{Raw: string(line)})
		}
	}
	return out, sc.Err()
}

// writeKnownHosts: 새 임시 파일(0600)에 쓰고 바꿔 넣는다. 남은 옛 임시 파일의 권한을 물려받지 않는다.
func writeKnownHosts(state string, lines []khLine) error {
	if err := os.MkdirAll(sshDir(state), 0o700); err != nil {
		return err
	}
	_ = os.Chmod(sshDir(state), 0o700)
	var b bytes.Buffer
	for _, l := range lines {
		switch {
		case l.Raw != "":
			b.WriteString(l.Raw)
		case l.Revoked:
			b.WriteString("@revoked " + l.Addr + " " + sshPubString(l.Key))
		default:
			b.WriteString(l.Addr + " " + sshPubString(l.Key)) // 열쇠는 이미 정규화됨(rp-via- 별칭은 Normalize를 거치지 않게 직접 씀)
		}
		b.WriteByte('\n')
	}
	return writeFile0600(knownHostsPath(state), b.Bytes())
}

// writeFile0600: 같은 폴더의 새 임시 파일 → 0600 → 쓰기·Sync → 바꿔 넣기.
func writeFile0600(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := restrictSSHFile(tmp); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func khRevokedIn(lines []khLine, key ssh.PublicKey) bool {
	for _, l := range lines {
		if l.Revoked && bytes.Equal(l.Key.Marshal(), key.Marshal()) {
			return true
		}
	}
	return false
}

func khFind(lines []khLine, a string) ssh.PublicKey {
	for _, l := range lines {
		if l.Raw == "" && !l.Revoked && l.Addr == a {
			return l.Key
		}
	}
	return nil
}

// knownHostKey: 바로 붙는 주소의 승인된 키. 없으면 nil. 점프를 거친 대상은 knownHostKeyAt(khAddrVia).
func knownHostKey(state, host string, port int) (ssh.PublicKey, error) {
	return knownHostKeyAt(state, khAddr(host, port))
}

// knownHostKeyAt: 주소 열쇠(khAddrVia)의 승인된 키.
func knownHostKeyAt(state, a string) (ssh.PublicKey, error) {
	khMu.Lock()
	defer khMu.Unlock()
	lines, err := readKnownHosts(state)
	if err != nil {
		return nil, err
	}
	return khFind(lines, a), nil
}

// knownHostStateAt: 받은 키를 볼 때 한 번에(승인된 키, 받은 키가 폐기됐나).
func knownHostStateAt(state, a string, presented ssh.PublicKey) (ssh.PublicKey, bool, error) {
	khMu.Lock()
	defer khMu.Unlock()
	lines, err := readKnownHosts(state)
	if err != nil {
		return nil, false, err
	}
	return khFind(lines, a), khRevokedIn(lines, presented), nil
}

// khReserved: 승인 중인 주소(khMu 아래). 승인은 최종 재검사를 통과하기 전에는 known_hosts에 쓰지 않고
// 여기에 자리만 잡는다 — 확정 전에는 어떤 검증자(sshHostKeyCheck)에게도 그 키가 보이지 않는다(⑤ r2 경합).
var khReserved = map[string]bool{}

// khOpt: knownHostAdd 선택. Reserve = 「자리만 잡기」(승인 첫 단계, 쓰기는 knownHostCommit), Via = 점프 원격지 id.
type khOpt struct {
	Reserve bool
	Via     string
}

var khReserveOnly = khOpt{Reserve: true}

// knownHostAdd: 새로 적었으면(자리만 잡기면 잡았으면) added가 참, 이미 같은 키가 있었으면 거짓.
// 폐기한 키·다른 키가 있으면 오류, 다른 승인이 그 주소를 잡고 있으면 errPendConflict.
func knownHostAdd(state, host string, port int, key ssh.PublicKey, opt ...khOpt) (added bool, err error) {
	khMu.Lock()
	defer khMu.Unlock()
	var o khOpt
	if len(opt) > 0 {
		o = opt[0]
	}
	if err := checkVia(o.Via); err != nil {
		return false, err
	}
	a := khAddrVia(host, port, o.Via)
	lines, same, err := khCheckAddLocked(state, a, key)
	if err != nil || same {
		return false, err
	}
	if o.Reserve {
		khReserved[a] = true
		return true, nil
	}
	return true, writeKnownHosts(state, append(lines, khLine{Addr: a, Key: key}))
}

// khCheckAddLocked: 더해도 되면 지금 줄들(빈 파일이면 빈 조각), 이미 같은 키가 있으면 same.
func khCheckAddLocked(state, a string, key ssh.PublicKey) (lines []khLine, same bool, err error) {
	if khReserved[a] {
		return nil, false, errPendConflict
	}
	if lines, err = readKnownHosts(state); err != nil {
		return nil, false, err
	}
	if khRevokedIn(lines, key) {
		return nil, false, errHostKeyRevoked
	}
	if k := khFind(lines, a); k != nil {
		if bytes.Equal(k.Marshal(), key.Marshal()) {
			return nil, true, nil
		}
		return nil, false, errHostKeyExists
	}
	return lines, false, nil
}

// knownHostCommit: 잡아 둔 자리를 풀고 그때 다시 검사해 known_hosts에 쓴다(승인 마지막, sshPend.mu 아래에서 부른다).
func knownHostCommit(state, a string, key ssh.PublicKey) error {
	khMu.Lock()
	defer khMu.Unlock()
	delete(khReserved, a)
	lines, same, err := khCheckAddLocked(state, a, key)
	if err != nil || same {
		return err
	}
	return writeKnownHosts(state, append(lines, khLine{Addr: a, Key: key}))
}

// knownHostRelease: 승인이 실패하면 잡아 둔 자리를 푼다(파일에는 쓴 것이 없다).
func knownHostRelease(a string) {
	khMu.Lock()
	delete(khReserved, a)
	khMu.Unlock()
}

// knownHostRemove: 그 주소의 승인 줄을 지운다(폐기 줄은 남긴다). 지운 것이 있으면 참.
func knownHostRemove(state, host string, port int) (bool, error) {
	return knownHostRemoveAt(state, khAddr(host, port))
}

// knownHostRemoveAt: 주소 열쇠(khAddrVia)로.
func knownHostRemoveAt(state, a string) (bool, error) {
	khMu.Lock()
	defer khMu.Unlock()
	lines, err := readKnownHosts(state)
	if err != nil {
		return false, err
	}
	keep := lines[:0]
	n := 0
	for _, l := range lines {
		if l.Raw == "" && !l.Revoked && l.Addr == a {
			n++
			continue
		}
		keep = append(keep, l)
	}
	if n == 0 {
		return false, nil
	}
	return true, writeKnownHosts(state, keep)
}

// sshForgetHostKey: ②가 원격지 주소·포트를 고치거나 지울 때. 대기 항목도 함께 지운다.
func sshForgetHostKey(host string, port int, via string) error {
	state := getSSHState()
	if state == "" {
		return errors.New("SSH 상태 폴더가 아직 정해지지 않았습니다")
	}
	if err := checkVia(via); err != nil {
		return err
	}
	a := khAddrVia(host, port, via)
	sshPend.drop(a)
	_, err := knownHostRemoveAt(state, a)
	return err
}

// sshHostKeyFP: 그 주소의 승인된 지문(②가 원격지 목록에 보일 때).
func sshHostKeyFP(host string, port int, via string) (string, bool) {
	if checkVia(via) != nil {
		return "", false
	}
	k, err := knownHostKeyAt(getSSHState(), khAddrVia(host, port, via))
	if err != nil || k == nil {
		return "", false
	}
	return ssh.FingerprintSHA256(k), true
}

// ── 승인 대기 ──

// sshWaiter: 승인을 기다리는 보관 프로세스(서버 쪽에서 본 것). 승인되면 'a'를 보낸다.
type sshWaiter interface{ approveHostKey() }

type sshPendEntry struct {
	Ev       sshHostKeyEvent
	Remotes  map[string]bool
	Conflict []string // 서로 다른 지문(둘 이상이면 승인 불가)
	At       time.Time
	waiters  map[sshWaiter]bool
	key      ssh.PublicKey
}

type sshPendStore struct {
	mu sync.Mutex
	m  map[string]*sshPendEntry
}

var sshPend = &sshPendStore{m: map[string]*sshPendEntry{}}

func (p *sshPendStore) gcLocked(now time.Time) {
	for a, e := range p.m {
		if now.Sub(e.At) > sshPendTTL {
			delete(p.m, a)
		}
	}
}

// note: 보관 프로세스가 알린 것. 공개 키가 지문과 맞지 않으면 버린다(서버가 적을 키는 이 키다).
func (p *sshPendStore) note(w sshWaiter, ev sshHostKeyEvent) {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(ev.Key))
	if err != nil || ssh.FingerprintSHA256(key) != ev.FP || ev.Port < 1 || ev.Host == "" || checkVia(ev.Via) != nil {
		return
	}
	now := time.Now()
	a := khAddrVia(ev.Host, ev.Port, ev.Via)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gcLocked(now)
	e := p.m[a]
	if ev.Kind == "changed" { // 바뀐 키: 보이기만(승인 불가). 같은 주소의 처음 대기는 덮는다
		p.m[a] = &sshPendEntry{Ev: ev, Remotes: map[string]bool{ev.Remote: true}, At: now, waiters: map[sshWaiter]bool{}, key: key}
		return
	}
	if ev.Kind != "new" {
		return
	}
	if e == nil || e.Ev.Kind != "new" {
		e = &sshPendEntry{Ev: ev, Remotes: map[string]bool{}, At: now, waiters: map[sshWaiter]bool{}, key: key}
		p.m[a] = e
	}
	if e.Ev.FP != ev.FP && !contains(e.Conflict, ev.FP) {
		if len(e.Conflict) == 0 {
			e.Conflict = []string{e.Ev.FP}
		}
		e.Conflict = append(e.Conflict, ev.FP)
	}
	if ev.Remote != "" {
		e.Remotes[ev.Remote] = true
	}
	if w != nil {
		e.waiters[w] = true
	}
	e.At = now
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func (p *sshPendStore) drop(addr string) {
	p.mu.Lock()
	delete(p.m, addr)
	p.mu.Unlock()
}

// forget: 끊긴 보관 프로세스는 기다리는 목록에서 뺀다.
func (p *sshPendStore) forget(w sshWaiter) {
	p.mu.Lock()
	for _, e := range p.m {
		delete(e.waiters, w)
	}
	p.mu.Unlock()
}

var (
	errPendNone     = errors.New("승인을 기다리는 호스트 키가 없습니다")
	errPendChanged  = errors.New("호스트 키가 바뀌어 막았습니다. 옛 키를 지운 뒤 다시 연결하세요")
	errPendConflict = errors.New("같은 주소에서 서로 다른 호스트 키가 왔습니다. 승인하지 않습니다")
	errPendFP       = errors.New("지문이 기다리는 키와 맞지 않습니다")
)

// approve: Mac 화면이 본 지문과 같을 때만 known_hosts에 적고, 기다리던 보관 프로세스에 알린다.
// 저장하는 동안(known_hosts 잠금을 기다리는 동안 포함) 같은 주소에 다른 키·바뀐 키가 오거나 대기가 지워지면,
// 저장 뒤 다시 보고 방금 적은 줄을 되돌린 뒤 거절한다(대기 확인·저장·깨우기를 한 절차로).
// 돌려주는 것: 이 주소를 쓰는 원격지 id들(②에 지문을 넣게).
func (p *sshPendStore) approve(state, host string, port int, fp string) ([]string, error) {
	return p.approveVia(state, host, port, "", fp)
}

// approveVia: via = 대상 홉이 거치는 점프 원격지 id(점프 홉 자신·바로 붙는 대상은 "").
func (p *sshPendStore) approveVia(state, host string, port int, via, fp string) ([]string, error) {
	if err := checkVia(via); err != nil {
		return nil, err
	}
	a := khAddrVia(host, port, via)
	p.mu.Lock()
	p.gcLocked(time.Now())
	e := p.m[a]
	if err := e.approvable(fp); err != nil {
		p.mu.Unlock()
		return nil, err
	}
	key := e.key
	p.mu.Unlock()

	// 1) 자리만 잡는다(파일에는 아직 쓰지 않음 → 다른 연결의 검증자에게 보이지 않는다)
	reserved, err := knownHostAdd(state, host, port, key, khOpt{Reserve: true, Via: via})
	if err != nil {
		return nil, err
	}

	// 2) 최종 재검사와 공개를 sshPend.mu 안에서 한 번에(잠금 순서 p.mu → khMu, 반대 순서는 없다)
	p.mu.Lock()
	cur := p.m[a]
	if cur != e || e.approvable(fp) != nil { // 자리 잡는 사이에 충돌·바뀜·지움
		err := errPendConflict
		switch {
		case cur == nil:
			err = errPendNone
		case cur.Ev.Kind == "changed":
			err = errPendChanged
		}
		p.mu.Unlock()
		if reserved {
			knownHostRelease(a)
		}
		return nil, err
	}
	if reserved {
		if err := knownHostCommit(state, a, key); err != nil {
			p.mu.Unlock()
			return nil, err
		}
	}
	delete(p.m, a)
	var ids []string
	for id := range e.Remotes {
		if id != "" {
			ids = append(ids, id)
		}
	}
	ws := make([]sshWaiter, 0, len(e.waiters))
	for w := range e.waiters {
		ws = append(ws, w)
	}
	p.mu.Unlock()
	for _, w := range ws {
		w.approveHostKey()
	}
	sort.Strings(ids)
	return ids, nil
}

// approvable: p.mu를 잡은 채로.
func (e *sshPendEntry) approvable(fp string) error {
	switch {
	case e == nil:
		return errPendNone
	case e.Ev.Kind == "changed":
		return errPendChanged
	case len(e.Conflict) > 0:
		return errPendConflict
	case e.Ev.FP != fp:
		return errPendFP
	}
	return nil
}

// sshPendView: Mac 화면용(공개 정보만).
type sshPendView struct {
	Host     string    `json:"host"`
	Port     int       `json:"port"`
	Via      string    `json:"via,omitempty"` // 대상 홉일 때 점프 원격지 id
	Hop      string    `json:"hop"`           // jump | target
	Type     string    `json:"type"`
	FP       string    `json:"fp"`
	Kind     string    `json:"kind"`
	Old      string    `json:"old,omitempty"`
	Conflict []string  `json:"conflict,omitempty"`
	Remotes  []string  `json:"remotes"`
	At       time.Time `json:"at"`
}

func (p *sshPendStore) list() []sshPendView {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gcLocked(time.Now())
	out := []sshPendView{}
	for _, e := range p.m {
		v := sshPendView{Host: e.Ev.Host, Port: e.Ev.Port, Via: e.Ev.Via, Hop: e.Ev.Hop, Type: e.Ev.Type, FP: e.Ev.FP, Kind: e.Ev.Kind, Old: e.Ev.Old, Conflict: append([]string(nil), e.Conflict...), At: e.At, Remotes: []string{}}
		for id := range e.Remotes {
			if id != "" {
				v.Remotes = append(v.Remotes, id)
			}
		}
		sort.Strings(v.Remotes)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
