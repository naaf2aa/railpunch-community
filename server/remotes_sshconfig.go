package main

// 1.3.0 ssh config 가져오기(설계/1.3.0 원격지 목록, 감사 5).
//   - ~/.ssh/config 한 파일만 연다. 심볼릭 링크는 따라간 끝 파일 이름이 config일 때만(키 파일로 가는 링크 막음). 256KiB까지.
//     ~/.ssh의 다른 파일은 열지 않는다.
//   - Host·HostName·User·Port 네 칸만 받는다. Include는 따라가지 않고, Match 블록은 통째로 건너뛴다.
//     별칭에 * ? !가 있으면 건너뛴다. 그 밖의 지시어(ProxyCommand·LocalCommand·IdentityFile…)는 값을 저장하지도 내보내지도 않고,
//     ssh_config에 알려진 이름만 센다(모르는 첫 낱말은 「기타」 숫자만). 명령은 하나도 실행하지 않는다.
//   - 「-----BEGIN」 줄을 만나면 멈추고 후보 0개(키 파일을 잘못 고른 경우, 내용은 내지 않음).
//   - 가져오기는 한 번 복사. 같은 별칭에서 온 항목이 있으면 네 칸만 덮어쓰는 「다시 가져오기」(주소·포트가 바뀌면 호스트 키 다시 승인).

import (
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const sshConfigMax = 256 << 10

var sshConfigPathFn = func() (string, error) {
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".ssh", "config"), nil
}

var currentUserFn = func() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}

// sshKnownKeywords: ssh_config(5) 키워드(소문자). 「무시한 지시어」는 이 이름만 센다.
var sshKnownKeywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`addkeystoagent addressfamily batchmode bindaddress bindinterface canonicaldomains canonicalizefallbacklocal
	canonicalizehostname canonicalizemaxdots canonicalizepermittedcnames casignaturealgorithms certificatefile channeltimeout
	checkhostip ciphers clearallforwardings compression connectionattempts connecttimeout controlmaster controlpath controlpersist
	dynamicforward enableescapecommandline enablesshkeysign escapechar exitonforwardfailure fingerprinthash forkafterauthentication
	forwardagent forwardx11 forwardx11timeout forwardx11trusted gatewayports globalknownhostsfile gssapiauthentication
	gssapidelegatecredentials hashknownhosts hostbasedacceptedalgorithms hostbasedauthentication hostkeyalgorithms hostkeyalias
	identitiesonly identityagent identityfile ignoreunknown include ipqos kbdinteractiveauthentication kbdinteractivedevices
	kexalgorithms knownhostscommand localcommand localforward loglevel logverbose macs match nohostauthenticationforlocalhost
	numberofpasswordprompts obscurekeystroketiming passwordauthentication permitlocalcommand permitremoteopen pkcs11provider
	preferredauthentications proxycommand proxyjump proxyusefdpass pubkeyacceptedalgorithms pubkeyauthentication rekeylimit
	remotecommand remoteforward requesttty requiredrsasize revokedhostkeys securitykeyprovider sendenv serveralivecountmax
	serveraliveinterval sessiontype setenv stdinnull streamlocalbindmask streamlocalbindunlink stricthostkeychecking
	syslogfacility tag tcpkeepalive tunnel tunneldevice updatehostkeys usekeychain userknownhostsfile verifyhostkeydns
	visualhostkey xauthlocation`) {
		sshKnownKeywords[k] = true
	}
}

type sshCand struct {
	Alias    string `json:"alias"`
	Host     string `json:"host"`
	User     string `json:"user"`
	Port     int    `json:"port"`
	Valid    bool   `json:"valid"`
	Reason   string `json:"reason,omitempty"`
	Imported bool   `json:"imported"`
	// ProxyJump: 값은 내지 않는다. 등록된 원격지와 맞으면 그 이름(jump), 아니면 jumpProblem.
	JumpRaw      string `json:"-"`
	Jump         string `json:"jump,omitempty"`
	JumpProblem  string `json:"jumpProblem,omitempty"`  // unregistered | complex
	JumpInConfig bool   `json:"jumpInConfig,omitempty"` // 점프 별칭이 이 config의 다른 후보(같이 고르면 이어짐)
	ProxyCommand bool   `json:"proxyCommand,omitempty"` // 그 Host에 ProxyCommand가 있었음(가져오지 않음, 바로 접속)
}

// sshJumpAliasRe: ProxyJump 값은 낱말 하나일 때만(여러 홉·user@host:port 꼴은 complex).
var sshJumpAliasRe = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]{0,59}$`)

type sshParse struct {
	Cands   []sshCand      `json:"candidates"`
	Ignored map[string]int `json:"ignored"`
	Other   int            `json:"other"`
	KeyLike bool           `json:"keyLike,omitempty"`
	Missing bool           `json:"missing,omitempty"`
}

var errSSHConfigLink = errors.New("sshconfig-link")
var errSSHConfigBig = errors.New("sshconfig-big")
var errSSHConfigNotFile = errors.New("sshconfig-not-file")

// readSSHConfig: 그 한 파일만. 없으면 (nil, nil).
func readSSHConfig(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	real := path
	if fi.Mode()&os.ModeSymlink != 0 {
		if real, err = filepath.EvalSymlinks(path); err != nil {
			return nil, err
		}
		if filepath.Base(real) != "config" {
			return nil, errSSHConfigLink
		}
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errSSHConfigNotFile
	}
	b, err := io.ReadAll(io.LimitReader(f, sshConfigMax+1))
	if err != nil {
		return nil, err
	}
	if len(b) > sshConfigMax {
		return nil, errSSHConfigBig
	}
	return b, nil
}

func sshFirstArg(rest string) string {
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, `"`) {
		if i := strings.Index(rest[1:], `"`); i >= 0 {
			return rest[1 : i+1]
		}
		return ""
	}
	if f := strings.Fields(rest); len(f) > 0 {
		return f[0]
	}
	return ""
}

// parseSSHConfig: 네 칸만 뽑는다. 실행·Include 따라가기 없음.
func parseSSHConfig(b []byte) sshParse {
	out := sshParse{Ignored: map[string]int{}}
	type block struct {
		aliases          []string
		host, user, port string
		hasHost, hasUser bool
		hasPort          bool
		jump             string
		hasJump          bool
		jumpComplex      bool
		proxyCmd         bool
	}
	var blocks []*block
	var cur *block
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "-----BEGIN") {
			return sshParse{Ignored: map[string]int{}, KeyLike: true}
		}
		i := strings.IndexAny(line, " \t=")
		kw, rest := line, ""
		if i >= 0 {
			kw, rest = line[:i], line[i:]
		}
		kw = strings.ToLower(kw)
		rest = strings.TrimLeft(rest, " \t")
		rest = strings.TrimPrefix(rest, "=")
		switch kw {
		case "host":
			cur = &block{}
			for _, a := range strings.Fields(rest) {
				if strings.ContainsAny(a, "*?!\"") || hasCtl(a) || len(a) > 60 {
					continue
				}
				cur.aliases = append(cur.aliases, a)
			}
			blocks = append(blocks, cur)
		case "match":
			out.Ignored["match"]++
			cur = nil // 다음 Host까지 건너뜀
		case "hostname":
			if cur != nil && !cur.hasHost {
				cur.host, cur.hasHost = sshFirstArg(rest), true
			}
		case "user":
			if cur != nil && !cur.hasUser {
				cur.user, cur.hasUser = sshFirstArg(rest), true
			}
		case "port":
			if cur != nil && !cur.hasPort {
				cur.port, cur.hasPort = sshFirstArg(rest), true
			}
		case "proxyjump":
			if cur != nil && !cur.hasJump {
				cur.hasJump = true
				v := strings.TrimSpace(rest)
				switch {
				case strings.EqualFold(v, "none"):
				case sshJumpAliasRe.MatchString(v):
					cur.jump = v
				default:
					cur.jumpComplex = true
				}
			}
		case "proxycommand":
			out.Ignored[kw]++
			if cur != nil {
				cur.proxyCmd = true
			}
		default:
			if sshKnownKeywords[kw] {
				out.Ignored[kw]++
			} else {
				out.Other++
			}
		}
	}
	seen := map[string]bool{}
	def := currentUserFn()
	for _, bl := range blocks {
		for _, a := range bl.aliases {
			if seen[a] {
				continue
			}
			seen[a] = true
			c := sshCand{Alias: a, Host: a, User: def, Port: 22, JumpRaw: bl.jump, ProxyCommand: bl.proxyCmd}
			if bl.jumpComplex {
				c.JumpProblem = "complex"
			}
			if bl.hasHost {
				c.Host = bl.host
			}
			if bl.hasUser {
				c.User = bl.user
			}
			portOK := true
			if bl.hasPort {
				p, err := strconv.Atoi(bl.port)
				c.Port, portOK = p, err == nil
			}
			e := remoteEntry{Name: a, Host: c.Host, Port: c.Port, User: c.User, Agent: "shell", Auth: "railpunch"}
			code, _ := validateRemote(&e)
			if !portOK {
				code = "remote-port"
			}
			if code != "" {
				c.Reason = code
				c.Host, c.User = clip(c.Host, 80), clip(c.User, 64) // 이상한 값은 짧게만
			}
			c.Valid = code == ""
			out.Cands = append(out.Cands, c)
		}
	}
	return out
}

func (s *Server) loadSSHConfig(w http.ResponseWriter) (sshParse, bool) {
	p, err := sshConfigPathFn()
	if err != nil {
		writeCode(w, 500, "sshconfig-read", "홈 폴더를 찾지 못했습니다", nil)
		return sshParse{}, false
	}
	b, err := readSSHConfig(p)
	switch {
	case errors.Is(err, errSSHConfigLink):
		writeCode(w, 422, "sshconfig-link", "~/.ssh/config 링크가 config라는 이름의 파일을 가리키지 않아 읽지 않았습니다", nil)
		return sshParse{}, false
	case errors.Is(err, errSSHConfigBig):
		writeCode(w, 413, "sshconfig-big", "~/.ssh/config가 256KiB보다 커서 읽지 않았습니다", nil)
		return sshParse{}, false
	case err != nil:
		log.Printf("ssh config를 읽지 못했습니다: %v", err)
		writeCode(w, 500, "sshconfig-read", "~/.ssh/config를 읽지 못했습니다", nil)
		return sshParse{}, false
	case b == nil:
		return sshParse{Ignored: map[string]int{}, Missing: true}, true
	}
	return parseSSHConfig(b), true
}

// jumpByAliasLocked: ProxyJump 별칭과 맞는 등록된 원격지(source ssh-config:<별칭>, 없으면 이름이 같은 것).
// 서명이 맞고 스스로 점프가 없어야 한다. self는 빼고 본다.
func (rs *Remotes) jumpByAliasLocked(key []byte, alias, self string) *remoteEntry {
	pick := func(match func(e *remoteEntry) bool) *remoteEntry {
		for _, e := range rs.list {
			if e.ID != self && match(e) && e.Jump == "" && remoteVerified(key, e) {
				return e
			}
		}
		return nil
	}
	if j := pick(func(e *remoteEntry) bool { return e.Source == "ssh-config:"+alias }); j != nil {
		return j
	}
	return pick(func(e *remoteEntry) bool { return e.Name == alias })
}

// GET /api/remotes/sshconfig: 후보(네 칸 + 점프 이음)와 무시한 지시어 숫자. Mac 화면만.
func (s *Server) remotesSSHConfig(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) {
		return
	}
	out, ok := s.loadSSHConfig(w)
	if !ok {
		return
	}
	key, kerr := s.remotes.listKey()
	if kerr != nil {
		key = nil
	}
	aliases := map[string]bool{}
	for _, c := range out.Cands {
		aliases[c.Alias] = true
	}
	rs := s.remotes
	rs.mu.Lock()
	for i := range out.Cands {
		c := &out.Cands[i]
		self := ""
		for _, e := range rs.list {
			if e.Source == "ssh-config:"+c.Alias {
				c.Imported, self = true, e.ID
			}
		}
		if c.JumpRaw != "" {
			if j := rs.jumpByAliasLocked(key, c.JumpRaw, self); j != nil {
				c.Jump = j.Name
			} else {
				c.JumpProblem = "unregistered"
				c.JumpInConfig = aliases[c.JumpRaw] && c.JumpRaw != c.Alias
			}
		}
	}
	rs.mu.Unlock()
	if out.Cands == nil {
		out.Cands = []sshCand{}
	}
	writeJSON(w, out)
}

// POST /api/remotes/import {"hosts":[별칭…]}: 한 번 복사(또는 다시 가져오기). Mac 화면만.
// 점프 없는 Host를 먼저, 점프 있는 Host를 뒤에(같이 고른 점프 호스트도 잡히게). 점프를 잇지 못하면 그 Host는 가져오지 않는다.
func (s *Server) remotesImport(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	var in struct {
		Hosts []string `json:"hosts"`
	}
	if !decodeRemoteInput(w, r, &in) {
		return
	}
	if len(in.Hosts) == 0 || len(in.Hosts) > remotesMax {
		writeCode(w, 400, "bad-request", "가져올 Host를 골라 주세요", nil)
		return
	}
	parsed, ok := s.loadSSHConfig(w)
	if !ok {
		return
	}
	if parsed.KeyLike {
		writeCode(w, 422, "sshconfig-keylike", "~/.ssh/config에 키 파일처럼 보이는 줄이 있어 가져오지 않았습니다", nil)
		return
	}
	cands := map[string]sshCand{}
	for _, c := range parsed.Cands {
		cands[c.Alias] = c
	}
	key := s.remoteKeyOr503(w)
	if key == nil {
		return
	}
	type result struct {
		Alias  string `json:"alias"`
		Result string `json:"result"` // added | updated | same | recheck | invalid | missing | full | jump-unregistered | jump-complex | jump-depth
		ID     string `json:"id,omitempty"`
	}
	type forget struct {
		host string
		port int
		via  string
	}
	// 순서: 점프 없는 것 먼저
	order := make([]string, 0, len(in.Hosts))
	for _, pass := range []bool{false, true} {
		for _, a := range in.Hosts {
			c, ok := cands[a]
			if (ok && (c.JumpRaw != "" || c.JumpProblem != "")) == pass {
				order = append(order, a)
			}
		}
	}
	var results []result
	var forgets []forget
	rs := s.remotes
	rs.mu.Lock()
	backup := make([]remoteEntry, len(rs.list))
	for i, e := range rs.list {
		backup[i] = *e
	}
	n0 := len(rs.list)
	changed, reapprove := false, false
	now := time.Now().Format(time.RFC3339)
	for _, a := range order {
		c, ok := cands[a]
		switch {
		case !ok:
			results = append(results, result{a, "missing", ""})
			continue
		case !c.Valid:
			results = append(results, result{a, "invalid", ""})
			continue
		case c.JumpProblem == "complex":
			results = append(results, result{a, "jump-complex", ""})
			continue
		}
		var ex *remoteEntry
		for _, e := range rs.list {
			if e.Source == "ssh-config:"+a {
				ex = e
				break
			}
		}
		self := ""
		if ex != nil {
			self = ex.ID
		}
		jump := ""
		if c.JumpRaw != "" {
			j := rs.jumpByAliasLocked(key, c.JumpRaw, self)
			if j == nil {
				results = append(results, result{a, "jump-unregistered", self})
				continue
			}
			jump = j.ID
			if self != "" {
				for _, e := range rs.list {
					if e.Jump == self { // 이 Host가 다른 원격지의 점프면 스스로 점프를 달 수 없다(깊이 1)
						jump = "-"
					}
				}
			}
			if jump == "-" {
				results = append(results, result{a, "jump-depth", self})
				continue
			}
		}
		if ex != nil {
			if !remoteVerified(key, ex) {
				results = append(results, result{a, "recheck", ex.ID})
				continue
			}
			if ex.Host == c.Host && ex.Port == c.Port && ex.User == c.User && ex.Jump == jump {
				results = append(results, result{a, "same", ex.ID})
				continue
			}
			moved := ex.Host != c.Host || ex.Port != c.Port || ex.Jump != jump
			if moved {
				if ex.HostKeyFP != "" {
					forgets = append(forgets, forget{ex.Host, ex.Port, ex.Jump})
				}
				ex.HostKeyFP, ex.NeedsHostKey = "", true
				reapprove = true
			}
			prev := *ex
			ex.Host, ex.Port, ex.User, ex.Jump = c.Host, c.Port, c.User, jump
			remoteResultReset(&prev, ex)
			ex.Mac = remoteSig(key, ex)
			changed = true
			results = append(results, result{a, "updated", ex.ID})
			continue
		}
		if len(rs.list) >= remotesMax {
			results = append(results, result{a, "full", ""})
			continue
		}
		e := &remoteEntry{ID: newRemoteID(), Name: a, Host: c.Host, Port: c.Port, User: c.User, Agent: "shell", Auth: "railpunch",
			Jump: jump, NeedsHostKey: true, Source: "ssh-config:" + a, CreatedAt: now}
		e.Mac = remoteSig(key, e)
		rs.list = append(rs.list, e)
		changed = true
		results = append(results, result{a, "added", e.ID})
	}
	var err error
	if changed {
		if err = rs.saveLocked(); err != nil {
			rs.list = rs.list[:n0]
			for i := range backup {
				*rs.list[i] = backup[i]
			}
		}
	}
	keep := forgets[:0] // 같은 줄을 다른 원격지가 아직 쓰면 지우지 않는다(remotes_hostkey.go)
	for _, f := range forgets {
		if !rs.khSharedLocked(key, khAddrVia(f.host, f.port, f.via), "") {
			keep = append(keep, f)
		}
	}
	forgets = keep
	rs.mu.Unlock()
	if err != nil {
		log.Printf("원격지 목록을 저장하지 못했습니다: %v", err)
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	if remoteForgetHostKeyFn != nil {
		for _, f := range forgets {
			if err := remoteForgetHostKeyFn(f.host, f.port, f.via); err != nil {
				log.Printf("옛 호스트 키 줄을 지우지 못했습니다: %v", err)
			}
		}
	}
	for _, x := range results {
		if x.Result == "added" || x.Result == "updated" {
			s.inheritHostKey(x.ID) // 새로 만들었거나 주소가 바뀌어 확인을 기다리는 것만 이어받는다
			s.audit.log(actorOf(r), "remote-import", x.ID, clip(x.Alias, 60))
		}
	}
	writeJSON(w, map[string]any{"results": results, "hostKeyReapprove": reapprove})
}
