package main

// 점프용 authorized_keys 줄(1.3.0 ①, 실기 A4 R-09 설계).
// 바로 붙는 원격지는 sshKeyOpts 줄 그대로다. 점프로 쓰이는 원격지는 no-port-forwarding을 빼고, 그 원격지를 거쳐 가는
// 등록된 대상마다 permitopen을 하나씩 둔다. no-port-forwarding을 빼면 원격 포워딩(-R)도 풀리므로 permitlisten을
// 쓸 수 없는 주소 하나로 묶는다. permitlisten="none"과 포트 0은 sshd가 줄 전체를 무효로 보아 키를 거부한다
// (OpenSSH 10.5 실측). 192.0.2.1:1 요청은 permitlisten을 지나도 포트 1이라 root가 아니면 bind에서 실패한다.
// 남는 틈(받아들임, R-09 12/10): root로 붙으면 GatewayPorts no일 때 127.0.0.1:1, yes일 때 0.0.0.0:1에 열 수 있고,
// 유닉스 소켓 원격 포워딩(-R /경로.sock, streamlocal-forward)은 permitlisten이 다루지 않아 허용된다. 이를 막는
// authorized_keys 옵션은 없다(restrict,port-forwarding 조합도 같음, 실측). 같은 키로 셸 로그인이 되므로 새 권한은
// 아니다. 점프 홉 sshd에 AllowStreamLocalForwarding no를 권한다. 유닉스 소켓 -L(direct-streamlocal)은 permitopen이
// 있으면 sshd가 거절한다(실측).
// permitopen 주소는 점프 홉이 direct-tcpip로 받는 대상 주소 그대로다(sshHop.addr과 같은 꼴, 이름 해석은 점프 홉 쪽).
// sshd는 이 값을 글자 그대로 맞추므로(이름 해석·패턴 없음) 대상 주소가 바뀌면 줄도 바뀐다.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// errJumpForwardDenied: 점프 홉이 direct-tcpip를 administratively prohibited로 거절함(끝 이유 jump-forward-denied).
// 바로 붙는 줄(no-port-forwarding)을 그대로 붙였거나, permitopen에 이 대상 주소가 없거나, sshd가 포워딩을 끈 경우.
var errJumpForwardDenied = errors.New("점프 원격지가 대상으로 잇기를 거절했습니다")

const sshJumpDeniedMsg = "점프 원격지가 대상으로 잇기를 거절했습니다. 점프 원격지의 authorized_keys 줄을 점프용 줄로 바꿔 주세요(Mac 화면의 원격지에서 복사)."

const (
	sshJumpOptsHead = "no-agent-forwarding,no-X11-forwarding"
	sshJumpNoListen = `permitlisten="192.0.2.1:1"`
)

// sshPermitOpen: 대상 주소의 permitopen 값. 줄을 깨뜨릴 글자가 있으면 false(원격지 검증을 거친 값이면 나오지 않는다).
func sshPermitOpen(host string, port int) (string, bool) {
	if host == "" || port < 1 || port > 65535 || hasCtl(host) || strings.ContainsAny(host, "\"\\, \t*?![]") {
		return "", false
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), true
}

// sshKeyOptsFor: permit이 비면 바로 붙는 줄의 옵션, 있으면 점프용 옵션.
func sshKeyOptsFor(permit []string) string {
	if len(permit) == 0 {
		return sshKeyOpts
	}
	var b strings.Builder
	b.WriteString(sshJumpOptsHead)
	for _, p := range permit {
		b.WriteString(`,permitopen="` + p + `"`)
	}
	b.WriteString("," + sshJumpNoListen)
	return b.String()
}

// sshLineFor: 바로 붙는 줄(sshKeyOpts로 시작)의 옵션을 permit에 맞춰 바꾼다. 꼴이 다르면 빈 값.
func sshLineFor(line string, permit []string) string {
	rest, ok := strings.CutPrefix(line, sshKeyOpts+" ")
	if !ok || line == "" {
		return ""
	}
	return sshKeyOptsFor(permit) + " " + rest
}

// sshJumpLine: 점프로 쓰이는 원격지 하나의 줄. auth가 railpunch·both면 line(Mac 키), se면 seLine(SE 키가 있을 때).
// agent면 사용자 키라 줄을 내지 않고 permit만 낸다(사용자가 자기 줄에 같은 옵션을 붙이도록).
type sshJumpLine struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Auth     string   `json:"auth"`
	Verified bool     `json:"verified"`          // 점프 원격지 서명이 맞음(틀리면 줄을 내지 않음)
	Permit   []string `json:"permit"`            // 거쳐 가는 대상 주소(서명이 맞는 대상만, 정렬·중복 없음)
	Opts     string   `json:"opts,omitempty"`    // 점프용 옵션 글 전체(auth와 관계없이, agent면 사용자 키 줄 앞에 붙일 글)
	Line     string   `json:"line,omitempty"`    // Mac 키 점프용 줄
	SELine   string   `json:"seLine,omitempty"`  // Secure Enclave 키 점프용 줄
	Recheck  int      `json:"recheck,omitempty"` // 서명이 맞지 않아 permit에서 뺀 대상 수
	BadHost  int      `json:"badHost,omitempty"` // 줄에 넣을 수 없는 주소라 뺀 대상 수
	// 줄이 바뀐 것 알리기(R-09 덧붙임 2): sum은 지금 점프용 옵션의 합(앞 16 hex). 화면이 「넣었음」을 누르면
	// POST /api/ssh/jumplines/ack {id,sum}로 저장한다. pending = 저장한 합이 없거나 지금과 다름,
	// changed = 저장한 합이 있는데 지금과 다름(대상 주소·포트가 바뀌었거나 거쳐 가는 원격지를 더하거나 뺌).
	// 마지막 대상이 빠져 더는 점프가 아니어도 확인한 적이 있으면 남는다: permit 빈 조각, sum·opts·줄 빈 값,
	// pending·changed 켜짐(화면은 바로 붙는 줄로 돌아가 다시 넣기를 안내). 그때 ack {id, sum:""}는 확인 기록을 지운다.
	Sum     string `json:"sum,omitempty"`
	Pending bool   `json:"pending,omitempty"`
	Changed bool   `json:"changed,omitempty"`
}

// sshJumpSum: 점프용 옵션(permit 목록에서 정해짐)의 합. 키를 갈아 끼우는 것은 키 화면의 옛 줄 안내가 맡는다.
func sshJumpSum(permit []string) string {
	if len(permit) == 0 {
		return ""
	}
	h := sha256.Sum256([]byte(sshKeyOptsFor(permit)))
	return hex.EncodeToString(h[:8])
}

// 확인 저장: <상태>/ssh/jumplines.json(0600) {원격지 id: sum}. 비밀값 없음.
var sshJumpAckMu sync.Mutex

func sshJumpAckPath(state string) string { return filepath.Join(sshDir(state), "jumplines.json") }

func loadSSHJumpAcks(state string) map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(sshJumpAckPath(state)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// POST /api/ssh/jumplines/ack {id, sum}: Mac 화면만. sum이 지금 줄과 같을 때만 저장(옛 화면의 늦은 확인을 막음).
func (s *Server) sshJumpAck(w http.ResponseWriter, r *http.Request) {
	if !sshMacOnly(w, r) {
		return
	}
	var in struct{ ID, Sum string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil || !remoteIDRe.MatchString(in.ID) {
		writeCode(w, http.StatusBadRequest, "bad-request", "요청 형식이 올바르지 않습니다", nil)
		return
	}
	cur, found, gone := "", false, false
	for _, v := range s.sshJumpLines("", "") {
		if v.ID == in.ID {
			cur, found, gone = v.Sum, true, len(v.Permit) == 0 && v.Recheck == 0 && v.BadHost == 0
		}
	}
	if found && gone && in.Sum == "" { // 더는 점프가 아님: 바로 붙는 줄로 되돌렸음 → 확인 기록을 지운다
		sshJumpAckMu.Lock()
		defer sshJumpAckMu.Unlock()
		m := loadSSHJumpAcks(s.state)
		delete(m, in.ID)
		b, _ := json.MarshalIndent(m, "", "  ")
		if err := writeFile0600(sshJumpAckPath(s.state), b); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "sum": ""})
		return
	}
	if cur == "" || cur != in.Sum {
		writeCode(w, http.StatusConflict, "jumpline-changed", "점프용 줄이 그사이 바뀌었습니다. 새 줄을 다시 확인해 주세요", map[string]any{"sum": cur})
		return
	}
	sshJumpAckMu.Lock()
	defer sshJumpAckMu.Unlock()
	m := loadSSHJumpAcks(s.state)
	m[in.ID] = in.Sum
	if err := os.MkdirAll(sshDir(s.state), 0o700); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := writeFile0600(sshJumpAckPath(s.state), b); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "sum": in.Sum})
}

// sshJumpLines: 등록된 원격지 가운데 다른 원격지의 점프로 쓰이는 것마다 줄. macLine·seLine은 바로 붙는 줄(없으면 빈 값).
func (s *Server) sshJumpLines(macLine, seLine string) []sshJumpLine {
	out := []sshJumpLine{}
	rs := s.remotes
	if rs == nil {
		return out
	}
	key, err := rs.listKey()
	if err != nil {
		key = nil
	}
	sshJumpAckMu.Lock()
	acks := loadSSHJumpAcks(s.state)
	sshJumpAckMu.Unlock()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	for _, j := range rs.list {
		var permit []string
		used, recheck, bad := false, 0, 0
		seen := map[string]bool{}
		for _, e := range rs.list {
			if e.Jump != j.ID || e.ID == j.ID {
				continue
			}
			used = true
			if !remoteVerified(key, e) {
				recheck++
				continue
			}
			p, ok := sshPermitOpen(e.Host, e.Port)
			if !ok {
				bad++
				continue
			}
			if !seen[p] {
				seen[p] = true
				permit = append(permit, p)
			}
		}
		if !used && acks[j.ID] == "" {
			continue
		}
		sort.Strings(permit)
		v := sshJumpLine{ID: j.ID, Name: j.Name, Auth: j.Auth, Verified: remoteVerified(key, j), Permit: permit, Recheck: recheck, BadHost: bad}
		if v.Permit == nil {
			v.Permit = []string{}
		}
		if v.Verified && len(permit) > 0 {
			v.Opts = sshKeyOptsFor(permit)
			v.Sum = sshJumpSum(permit)
			a := acks[j.ID]
			v.Pending, v.Changed = a != v.Sum, a != "" && a != v.Sum
			switch j.Auth {
			case "railpunch", "both":
				v.Line = sshLineFor(macLine, permit)
			case "se":
				v.SELine = sshLineFor(seLine, permit)
			}
		}
		if !used { // 확인했던 점프가 더는 점프가 아님
			v.Pending, v.Changed = true, true
		}
		out = append(out, v)
	}
	return out
}
