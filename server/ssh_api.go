package main

// SSH 원격 세션 열기와 Mac 화면 API(1.3.0 ①).
//   - 경로 표는 ②(remotes_hooks.go)가 갖고, 여기서는 init()에서 ②의 자리(remoteOpenFn·remoteForgetHostKeyFn·remoteRouteFns)를 채운다.
//   - 이 파일의 API는 모두 Mac 화면만(actor "mac"). 휴대폰(WebRTC 채널)·hook 토큰·MCP는 403.
//   - 원격 세션: agent "ssh", 상태는 늘 빈 값(훅이 없어 「알 수 없음」). hook 토큰은 만들기만 하고 어디에도 넘기지 않는다
//     (빈 토큰이면 훅 인증이 빈 값끼리 맞을 수 있어서). 「알아서」 reuse(dispatch.go)는 idle만 고르므로 자연히 빠지고,
//     다른 세션의 메시지는 셸처럼 거부한다(mcp.go·peer_send.go).

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func init() {
	remoteOpenFn = func(s *Server, r *http.Request, t RemoteTarget) (string, error) { return s.sshOpen(r, t) }
	remoteForgetHostKeyFn = sshForgetHostKey
	remoteRouteFns = append(remoteRouteFns, (*Server).sshRoutes)
}

// 시험에서 바꿔 끼운다.
var (
	openSSHTermFn  = openSSHTerminal
	sshEnsureKeyFn = sshEnsureKey
)

const sshAgentKind = "ssh"

// sshOpen: ②가 서명을 확인한 원격지로 세션을 연다(Mac 화면, 또는 ③ 관문을 지난 휴대폰).
func (s *Server) sshOpen(r *http.Request, t RemoteTarget) (string, error) {
	sp, err := sshCheckTarget(t)
	if err != nil {
		return "", err
	}
	setSSHState(s.state)
	sp.State = s.state
	if sp.usesMacKey() {
		if _, err := sshEnsureKeyFn(s.state); err != nil {
			if sp.Auth == "railpunch" || (sp.Jump != nil && sp.Jump.Auth == "railpunch") {
				return "", fmt.Errorf("Railpunch SSH 키를 준비하지 못했습니다: %w", err)
			}
			log.Printf("SSH: Railpunch 키 없이 ssh-agent로만 접속합니다(%v)", err)
		}
	}
	project := t.Project
	if project == "" {
		project = DefaultID
	}
	want := ""
	if s.projects != nil {
		if l := s.projects.Letter(project); l != "" {
			want = l + "-01"
		}
	}
	id := s.reserveSessionID(want)
	defer s.unreserve(id)
	var term Terminal
	var sock string
	if fileAuthPattern.MatchString(sp.Auth) || (sp.Jump != nil && fileAuthPattern.MatchString(sp.Jump.Auth)) {
		if sp.Jump != nil || actorOf(r) != "mac" {
			return "", errors.New("키 파일은 호스트 화면에서 직접 접속할 때만 사용할 수 있습니다")
		}
		term, sock, err = openFileTerm(sp, s.fileKeys.get(sp.Auth))
	} else {
		term, sock, err = openSSHTermFn(s.state, id, sp, 100, 30)
	}
	if err != nil {
		return "", fmt.Errorf("SSH 세션을 시작하지 못했습니다: %w", err)
	}
	name := t.Name
	if name == "" {
		name = sp.Host
	}
	label := fmt.Sprintf("SSH %s (%s@%s)", name, sp.User, sp.addr()) // 시작 명령 본문은 싣지 않는다
	meta, _ := json.Marshal(map[string]string{"id": id, "text": label})
	sess := &Session{
		ID: id, Project: project, Agent: sshAgentKind, Prompt: label, Meta: meta, hookToken: newToken(), Remote: t.ID,
		CreatedAt: time.Now(), subs: map[chan struct{}]struct{}{}, cols: 100, rows: 30,
	}
	sess.term, sess.sock = term, sock
	sess.notify = func(title, body string) { s.notify(sess, title, body) }
	sess.onRemote = func(kind string, at time.Time) { s.remotes.noteResult(t.ID, kind, at, sess.CreatedAt) }
	sess.CreatedName = s.ownerName()
	sess.CreatedBy = actorWithVia(r)
	go sess.pump()
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	via := ""
	if j := sp.Jump; j != nil {
		via = fmt.Sprintf(" via=%s %s@%s auth=%s", j.Remote, j.User, net.JoinHostPort(j.Host, strconv.Itoa(j.Port)), j.Auth)
	}
	log.Printf("SSH 세션 시작 %s (%s, 원격지 %s, %s@%s, 인증 %s%s, 만든 쪽 %s)", id, project, t.ID, sp.User, sp.addr(), sp.Auth, via, sess.CreatedBy)
	s.audit.log(sess.CreatedBy, "ssh-open", id, fmt.Sprintf("remote=%s %s@%s auth=%s%s", t.ID, sp.User, sp.addr(), sp.Auth, via))
	return id, nil
}

// sshRoutes: ②가 경로 표에 붙인다(②가 s.auth로 감싼다 — 여기서 다시 감싸지 않음. Mac 화면 검사는 핸들러마다 sshMacOnly).
func (s *Server) sshRoutes() []route {
	setSSHState(s.state)
	return []route{
		{"POST /api/ssh/file-key", s.sshFileKey},
		{"GET /api/ssh/key", s.sshKeyGet},
		{"POST /api/ssh/key/regenerate", s.sshKeyRegen},
		{"GET /api/ssh/hostkeys", s.sshHostKeys},
		{"POST /api/ssh/hostkeys/approve", s.sshHostKeyApprove},
		{"POST /api/ssh/hostkeys/forget", s.sshHostKeyForget},
		{"GET /api/ssh/agentkeys", s.sshAgentKeys},
		{"POST /api/ssh/se/create", s.sshSECreateH},         // Secure Enclave 키(1.3.0 ⑧, ssh_se_api.go)
		{"POST /api/ssh/se/regenerate", s.sshSERegenerateH}, // 〃 갈아 끼우기(옛 줄 함께)
		{"POST /api/ssh/jumplines/ack", s.sshJumpAck},       // 점프용 줄을 넣었음(ssh_jumpline.go)
	}
}

func sshMacOnly(w http.ResponseWriter, r *http.Request) bool {
	if actorOf(r) != "mac" {
		writeCode(w, http.StatusForbidden, "mac-only", "SSH 키와 호스트 키는 이 Mac 화면에서만 다룰 수 있습니다", nil)
		return false
	}
	return true
}

type sshKeyOut struct {
	Line    string `json:"line"`   // authorized_keys에 넣을 줄(제한 옵션 포함)
	Public  string `json:"public"` // ssh-ed25519 AAAA…
	FP      string `json:"fp"`
	Created string `json:"created"`
	Mac     string `json:"mac"`
	Remove  string `json:"remove"` // 지우는 법
}

func sshKeyView(k sshKeyInfo) sshKeyOut {
	fp := ""
	if pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.Public)); err == nil {
		fp = ssh.FingerprintSHA256(pk)
	}
	return sshKeyOut{
		Line: k.line(), Public: k.Public, FP: fp, Created: k.Created, Mac: k.Mac,
		Remove: "원격 서버의 ~/.ssh/authorized_keys에서 「" + k.comment() + "」로 끝나는 줄을 지우면 이 Mac의 접속이 끊깁니다.",
	}
}

func sshKCError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errKCDenied):
		writeCode(w, http.StatusForbidden, "keychain-denied", "키체인 접근을 허락해야 Railpunch SSH 키를 쓸 수 있습니다", nil)
	case errors.Is(err, errKCWaiting):
		writeCode(w, http.StatusAccepted, "keychain-waiting", errKCWaiting.Error(), nil)
	case errors.Is(err, errKCUnavailable):
		writeCode(w, http.StatusNotImplemented, "keychain-unavailable", "이 컴퓨터에는 키체인이 없어 Railpunch SSH 키를 만들 수 없습니다(ssh-agent 원격지만 쓸 수 있습니다)", nil)
	default:
		http.Error(w, "Railpunch SSH 키 오류: "+err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) sshKeyGet(w http.ResponseWriter, r *http.Request) {
	if !sshMacOnly(w, r) {
		return
	}
	k, err := sshEnsureKeyFn(s.state)
	if err != nil {
		sshKCError(w, err)
		return
	}
	kv, sv := sshKeyView(k), sshSEViewNow(s.state)
	writeJSON(w, struct {
		sshKeyOut
		SE    sshSEView     `json:"se"`    // Secure Enclave 키(1.3.0 ⑧)
		Jumps []sshJumpLine `json:"jumps"` // 점프로 쓰이는 원격지의 점프용 줄(ssh_jumpline.go)
	}{kv, sv, s.sshJumpLines(kv.Line, sv.Line)})
}

func (s *Server) sshKeyRegen(w http.ResponseWriter, r *http.Request) {
	if !sshMacOnly(w, r) {
		return
	}
	k, old, err := sshRegenKeyFn(s.state)
	if err != nil {
		sshKCError(w, err)
		return
	}
	out := map[string]any{"key": sshKeyView(k)}
	if old != nil && old.Public != k.Public {
		out["old"] = sshKeyView(*old)
	}
	s.audit.log(actorOf(r), "ssh-key-regenerate", "", "")
	writeJSON(w, out)
}

var sshRegenKeyFn = sshRegenKey

type sshKnownView struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	Via  string `json:"via,omitempty"` // 점프를 거친 대상이면 점프 원격지 id
	Type string `json:"type"`
	FP   string `json:"fp"`
}

func (s *Server) sshHostKeys(w http.ResponseWriter, r *http.Request) {
	if !sshMacOnly(w, r) {
		return
	}
	khMu.Lock()
	lines, err := readKnownHosts(s.state)
	khMu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	known := []sshKnownView{}
	for _, l := range lines {
		if l.Revoked || l.Raw != "" {
			continue
		}
		h, p, via := khSplitVia(l.Addr)
		known = append(known, sshKnownView{Host: h, Port: p, Via: via, Type: l.Key.Type(), FP: ssh.FingerprintSHA256(l.Key)})
	}
	writeJSON(w, map[string]any{"approved": known, "pending": sshPend.list()})
}

type sshHostReq struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	Via  string `json:"via,omitempty"` // 점프를 거친 대상이면 점프 원격지 id(16자리 hex)
	FP   string `json:"fp"`
}

func readSSHHostReq(w http.ResponseWriter, r *http.Request) (sshHostReq, bool) {
	var in sshHostReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil || strings.TrimSpace(in.Host) == "" || in.Port < 1 || in.Port > 65535 || hasControl(in.Host) || checkVia(in.Via) != nil || strings.HasPrefix(strings.ToLower(strings.TrimSpace(in.Host)), "rp-via-") {
		http.Error(w, "요청 형식이 올바르지 않습니다", http.StatusBadRequest)
		return in, false
	}
	in.Host = strings.TrimSpace(in.Host)
	return in, true
}

func (s *Server) sshHostKeyApprove(w http.ResponseWriter, r *http.Request) {
	if !sshMacOnly(w, r) {
		return
	}
	in, ok := readSSHHostReq(w, r)
	if !ok {
		return
	}
	if !strings.HasPrefix(in.FP, "SHA256:") || len(in.FP) > 100 {
		http.Error(w, "지문이 올바르지 않습니다", http.StatusBadRequest)
		return
	}
	ids, err := sshPend.approveVia(s.state, in.Host, in.Port, in.Via, in.FP)
	switch {
	case errors.Is(err, errPendNone):
		writeCode(w, http.StatusNotFound, "no-pending", err.Error(), nil)
		return
	case errors.Is(err, errPendChanged):
		writeCode(w, http.StatusConflict, "hostkey-changed", err.Error(), nil)
		return
	case errors.Is(err, errPendConflict):
		writeCode(w, http.StatusConflict, "hostkey-conflict", err.Error(), nil)
		return
	case errors.Is(err, errPendFP):
		writeCode(w, http.StatusConflict, "fp-mismatch", err.Error(), nil)
		return
	case errors.Is(err, errHostKeyExists):
		writeCode(w, http.StatusConflict, "hostkey-exists", err.Error(), nil)
		return
	case errors.Is(err, errHostKeyRevoked):
		writeCode(w, http.StatusConflict, "hostkey-revoked", err.Error(), nil)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var failed []string
	if remoteSetHostKeyFn != nil {
		for _, id := range ids {
			if err := remoteSetHostKeyFn(s, id, in.FP); err != nil {
				failed = append(failed, id)
				log.Printf("SSH: 원격지 %s에 호스트 키 지문을 넣지 못함: %v", id, err)
			}
		}
	}
	s.audit.log(actorOf(r), "ssh-hostkey-approve", "", fmt.Sprintf("%s %s", khAddrVia(in.Host, in.Port, in.Via), in.FP))
	writeJSON(w, map[string]any{"ok": true, "remotes": ids, "failed": failed})
}

func (s *Server) sshHostKeyForget(w http.ResponseWriter, r *http.Request) {
	if !sshMacOnly(w, r) {
		return
	}
	in, ok := readSSHHostReq(w, r)
	if !ok {
		return
	}
	// ②의 서명된 지문을 먼저 비운다(안 비우면 새 키가 「바뀜」으로 막힌다). 실패하면 아무것도 지우지 않는다:
	// 그때는 옛 키로만 붙고 새 키는 막혀 안전한 쪽에 남는다.
	if remoteClearHostKeyFn != nil {
		if err := remoteClearHostKeyFn(s, in.Host, in.Port, in.Via); err != nil {
			log.Printf("SSH: %s:%d 원격지 지문을 비우지 못해 호스트 키를 지우지 않음: %v", in.Host, in.Port, err)
			writeCode(w, http.StatusInternalServerError, "remote-clear-failed", "원격지 목록의 지문을 비우지 못해 호스트 키를 지우지 않았습니다", nil)
			return
		}
	}
	a := khAddrVia(in.Host, in.Port, in.Via)
	sshPend.drop(a)
	removed, err := knownHostRemoveAt(s.state, a)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.audit.log(actorOf(r), "ssh-hostkey-forget", "", a)
	writeJSON(w, map[string]any{"ok": true, "removed": removed})
}

// sshAgentKeys: 이 Mac의 ssh-agent에 올라간 키의 공개 정보만(주석·종류·지문). Mac 화면만.
// 서버 프로세스의 SSH_AUTH_SOCK을 본다(보관 프로세스가 agent 원격지에서 쓰는 것과 같은 소켓).
func (s *Server) sshAgentKeys(w http.ResponseWriter, r *http.Request) {
	if !sshMacOnly(w, r) {
		return
	}
	type key struct {
		Comment string `json:"comment"`
		Type    string `json:"type"`
		FP      string `json:"fp"`
	}
	out := struct {
		Sock bool   `json:"sock"`
		Keys []key  `json:"keys"`
		Err  string `json:"error,omitempty"`
	}{Keys: []key{}}
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		writeJSON(w, out)
		return
	}
	out.Sock = true
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		out.Err = "ssh-agent에 붙지 못했습니다"
		writeJSON(w, out)
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	list, err := agent.NewClient(c).List()
	if err != nil {
		out.Err = "ssh-agent 키 목록을 읽지 못했습니다"
	}
	for _, k := range list {
		out.Keys = append(out.Keys, key{Comment: k.Comment, Type: k.Type(), FP: ssh.FingerprintSHA256(k)})
	}
	writeJSON(w, out)
}
