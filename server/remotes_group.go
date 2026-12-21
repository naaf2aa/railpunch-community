package main

// 1.3.0 점프 호스트·원격지 그룹·열 때 에이전트 바꾸기(설계 문서, ⑥ 감사 통과).
//   - 점프: 원격지의 jump = 서명 맞는 다른 원격지 id(깊이 1). 열 때 둘 다 서명이 맞아야 한다(which: target|jump).
//   - 그룹: {id,name,dir,cmd,agent} 기록마다 HMAC(rp-group-v1). 원격지의 빈 dir·cmd와 agent ""만 물려받는다.
//     그룹 서명이 틀리면 그 그룹에서 무엇이든 물려받는 원격지만 막는다(which: group).
//   - 관문 action은 유효 target 전체(물려받은 값·바꾼 에이전트·점프 포함)의 해시. 문구도 같은 값에서 만든다.
//   - 휴대폰 그룹 모두 접속은 kind ssh-open-group 한 번(③이 유지 없이 매번 새로), 구성원 목록 전체를 문구·action에 묶는다.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	remoteGroupSigTag = "rp-group-v1"
	groupOpenMax      = 10
	gateLabelMax      = 590 // ③ 문구 한도 600자 안
)

type remoteGroup struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Dir   string `json:"dir,omitempty"`
	Cmd   string `json:"cmd,omitempty"`
	Agent string `json:"agent,omitempty"` // "" = 정하지 않음(원격지도 ""면 shell)
	Mac   string `json:"mac"`
}

func groupSigInput(g *remoteGroup) []byte {
	return lenJoin(remoteGroupSigTag, g.ID, g.Dir, g.Cmd, g.Agent)
}

func groupSig(key []byte, g *remoteGroup) string {
	m := hmac.New(sha256.New, key)
	m.Write(groupSigInput(g))
	return hex.EncodeToString(m.Sum(nil))
}

func groupVerified(key []byte, g *remoteGroup) bool {
	if key == nil || g == nil {
		return false
	}
	got, err := hex.DecodeString(g.Mac)
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, key)
	m.Write(groupSigInput(g))
	return hmac.Equal(got, m.Sum(nil))
}

func (rs *Remotes) findGroup(id string) *remoteGroup {
	for _, g := range rs.groups {
		if g.ID == id {
			return g
		}
	}
	return nil
}

// ── 유효 값 ──

type remoteFrom struct {
	Dir   string `json:"dir"`
	Cmd   string `json:"cmd"`
	Agent string `json:"agent"`
}

type remoteEffective struct {
	Dir   string `json:"dir"`
	Cmd   string `json:"cmd"`
	Agent string `json:"agent"`
	Runs  string `json:"runs"` // 접속하면 실행되는 최종 명령(빈 값 = 로그인 셸)
}

func finalRun(cmd, agent string) string {
	if cmd != "" {
		return cmd
	}
	switch agent {
	case "claude", "codex":
		return agent
	}
	return ""
}

// effectiveLocked: 그룹에서 물려받은 값을 채운 dir·cmd·agent와 출처, 물려받았는지. 서명은 보지 않는다(표시용).
func (rs *Remotes) effectiveLocked(e *remoteEntry) (remoteEffective, remoteFrom, bool) {
	ef := remoteEffective{Dir: e.Dir, Cmd: e.Cmd, Agent: e.Agent}
	fr := remoteFrom{Dir: "self", Cmd: "self", Agent: "self"}
	inherits := false
	if e.Group != "" {
		if g := rs.findGroup(e.Group); g != nil {
			if ef.Dir == "" && g.Dir != "" {
				ef.Dir, fr.Dir, inherits = g.Dir, "group", true
			}
			if ef.Cmd == "" && g.Cmd != "" {
				ef.Cmd, fr.Cmd, inherits = g.Cmd, "group", true
			}
			if ef.Agent == "" && g.Agent != "" {
				ef.Agent, fr.Agent, inherits = g.Agent, "group", true
			}
		}
		if e.Dir == "" || e.Cmd == "" || e.Agent == "" { // 그룹에 값이 없어도 물려받는 자리면 그룹 서명을 본다
			inherits = true
		}
	}
	if ef.Agent == "" { // v1 항목·그룹 없음·그룹도 비었음 → 셸
		ef.Agent = "shell"
	}
	ef.Runs = finalRun(ef.Cmd, ef.Agent)
	return ef, fr, inherits
}

type remoteResolved struct {
	T     RemoteTarget
	E     remoteEntry  // 대상 사본
	J     *remoteEntry // 점프 사본
	Which string       // 다시 확인이 필요한 쪽: target | jump | group
}

// resolveLocked: 열 수 있는 유효 target. code: "" | remote-recheck(Which) | remote-agent-cmd | remote-agent.
func (rs *Remotes) resolveLocked(key []byte, e *remoteEntry, agent string) (remoteResolved, string) {
	res := remoteResolved{E: *e}
	if !remoteVerified(key, e) {
		res.Which = "target"
		return res, "remote-recheck"
	}
	ef, _, inherits := rs.effectiveLocked(e)
	if inherits && !groupVerified(key, rs.findGroup(e.Group)) {
		res.Which = "group"
		return res, "remote-recheck"
	}
	switch agent {
	case "":
	case "claude", "codex", "shell":
		if ef.Cmd != "" {
			return res, "remote-agent-cmd"
		}
		ef.Agent = agent
	default:
		return res, "remote-agent"
	}
	res.T = RemoteTarget{ID: e.ID, Name: e.Name, Host: e.Host, Port: e.Port, User: e.User, Dir: ef.Dir, Cmd: finalRun(ef.Cmd, ef.Agent),
		Agent: ef.Agent, Auth: e.Auth, HostKeyFP: e.HostKeyFP}
	if e.Jump != "" {
		j := rs.find(e.Jump)
		if j == nil || j.Jump != "" || !remoteVerified(key, j) {
			res.Which = "jump"
			return res, "remote-recheck"
		}
		jc := *j
		res.J = &jc
		res.T.Jump = &RemoteTarget{ID: j.ID, Name: j.Name, Host: j.Host, Port: j.Port, User: j.User, Auth: j.Auth, HostKeyFP: j.HostKeyFP}
	}
	return res, ""
}

// approvedWhich: 휴대폰 열기 전 두 홉 모두 호스트 키가 승인됐는지. 안 됐으면 그 홉.
func (res *remoteResolved) approvedWhich() string {
	if res.E.HostKeyFP == "" || res.E.NeedsHostKey {
		return "target"
	}
	if res.J != nil && (res.J.HostKeyFP == "" || res.J.NeedsHostKey) {
		return "jump"
	}
	return ""
}

// ── 관문 action·문구 ──

func targetEncoding(t RemoteTarget) []byte {
	b := lenJoin("rp-target-v1", t.ID, t.Name, t.Host, strconv.Itoa(t.Port), t.User, t.Dir, t.Cmd, t.Agent, t.Auth, t.HostKeyFP)
	if t.Jump != nil {
		j := t.Jump
		b = append(b, lenJoin("jump", j.ID, j.Name, j.Host, strconv.Itoa(j.Port), j.User, j.Auth, j.HostKeyFP)...)
	} else {
		b = append(b, lenJoin("nojump")...)
	}
	return b
}

// targetAction: 유효 target 인코딩과 문구 언어(remotes_lang.go)를 함께 묶는다.
func targetAction(t RemoteTarget, lang string) []byte {
	h := sha256.Sum256(append(targetEncoding(t), lenJoin("lang", lang)...))
	return append([]byte("ssh-open\x00"+t.ID+"\x00"), h[:]...)
}

func hostPort(user, host string, port int) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("%s@%s:%d", user, host, port)
}

func targetWhere(t RemoteTarget, ph gatePhrases) string {
	s := t.Name + " " + hostPort(t.User, t.Host, t.Port)
	if t.Jump != nil {
		s += ph.f(ph.Via, t.Jump.Name, hostPort(t.Jump.User, t.Jump.Host, t.Jump.Port))
	}
	return s
}

func targetRun(t RemoteTarget, ph gatePhrases) string {
	if t.Cmd == "" {
		return ph.Shell
	}
	return t.Cmd
}

// targetNameBad: 문구에 들어가는 이름(대상·점프)에 제어·양방향 문자. 이름은 서명 밖이라 목록 파일만 고쳐도 생길 수 있다.
func targetNameBad(t RemoteTarget) bool {
	return hasCtl(t.Name) || (t.Jump != nil && hasCtl(t.Jump.Name))
}

const nameBadOpenMsg = "이름에 쓸 수 없는 문자가 있습니다. Mac 화면에서 이름을 고쳐 주세요"

func targetLabel(t RemoteTarget, lang string) string {
	ph := gatePh(lang)
	l := ph.f(ph.Open, ph.lead(targetWhere(t, ph)), targetRun(t, ph))
	if t.Dir != "" {
		l += ph.f(ph.Folder, t.Dir)
	}
	return l
}

// remoteRefRe: ③ begin ref. 문자열 전체가 맞을 때만(⑥ 감사). lang은 서버가 붙인 값이라 목록 밖이면 거절, 없으면 en.
var remoteRefRe = regexp.MustCompile(`^([0-9a-f]{16})(?:/agent=(claude|codex|shell))?(?:/lang=(` + gateLangPat + `))?$`)
var groupRefRe = regexp.MustCompile(`^([0-9a-f]{16})(?:/lang=(` + gateLangPat + `))?$`)

func parseRemoteRef(ref string) (id, agent, lang string, ok bool) {
	m := remoteRefRe.FindStringSubmatch(ref)
	if m == nil {
		return "", "", "", false
	}
	if m[3] == "" {
		m[3] = "en"
	}
	return m[1], m[2], m[3], true
}

// remoteRef: 403 gate-required에 실어 보내는 ref(클라이언트는 받은 그대로 begin에 넘긴다).
func remoteRef(id, agent, lang string) string {
	ref := id
	if agent != "" {
		ref += "/agent=" + agent
	}
	return ref + "/lang=" + lang
}

var errRemoteRef = errors.New("bad-ref")

// remoteActionText: ③ gateDescribers["ssh-open"]. ref = <id> 또는 <id>/agent=<…>. 문구와 action을 같은 유효 target에서.
func (s *Server) remoteActionText(ref string) (string, []byte, error) {
	id, agent, lang, ok := parseRemoteRef(ref)
	if !ok {
		return "", nil, errRemoteRef
	}
	res, code := s.resolveRemote(id, agent)
	if code != "" {
		return "", nil, errors.New(code)
	}
	if targetNameBad(res.T) {
		return "", nil, errors.New("name-bad-char")
	}
	l := targetLabel(res.T, lang)
	if utf8.RuneCountInString(l) > gateLabelMax {
		return "", nil, errors.New("gate-label-too-long")
	}
	return l, targetAction(res.T, lang), nil
}

// resolveRemote: 잠금·열쇠를 잡고 resolveLocked. code에 not-found 더함.
func (s *Server) resolveRemote(id, agent string) (remoteResolved, string) {
	key, err := s.remotes.signKey()
	if err != nil {
		key = nil
	}
	rs := s.remotes
	rs.mu.Lock()
	defer rs.mu.Unlock()
	e := rs.find(id)
	if e == nil {
		return remoteResolved{}, "not-found"
	}
	return rs.resolveLocked(key, e, agent)
}

// ── 그룹 열기 계획 ──

type groupResult struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Result  string `json:"result"` // opened | recheck | hostkey-unapproved | invalid-target | failed
	Which   string `json:"which,omitempty"`
	Session string `json:"session,omitempty"`
}

type groupPlan struct {
	G       remoteGroup
	Open    []remoteResolved
	Skipped []groupResult
	Members int
}

// groupPlanLocked: 등록 순서대로 구성원을 열 것·뺄 것으로 나눈다. phone이면 두 홉 승인 전도 뺀다.
func (rs *Remotes) groupPlanLocked(key []byte, g *remoteGroup, phone bool) groupPlan {
	p := groupPlan{G: *g}
	for _, e := range rs.list {
		if e.Group != g.ID {
			continue
		}
		p.Members++
		res, code := rs.resolveLocked(key, e, "")
		if code != "" {
			p.Skipped = append(p.Skipped, groupResult{ID: e.ID, Name: e.Name, Result: "recheck", Which: res.Which})
			continue
		}
		if _, err := sshCheckTarget(res.T); err != nil { // ① 모양 검사에 걸리면 그 구성원만 뺀다(계획에서 빼므로 관문 문구·action과 같음)
			p.Skipped = append(p.Skipped, groupResult{ID: e.ID, Name: e.Name, Result: "invalid-target"})
			continue
		}
		if phone {
			if w := res.approvedWhich(); w != "" {
				p.Skipped = append(p.Skipped, groupResult{ID: e.ID, Name: e.Name, Result: "hostkey-unapproved", Which: w})
				continue
			}
		}
		p.Open = append(p.Open, res)
	}
	return p
}

// nameBad: 문구에 들어가는 그룹·구성원·점프 이름에 제어·양방향 문자.
func (p *groupPlan) nameBad() bool {
	if hasCtl(p.G.Name) {
		return true
	}
	for _, r := range p.Open {
		if targetNameBad(r.T) {
			return true
		}
	}
	return false
}

func (p *groupPlan) action(lang string) []byte {
	b := lenJoin("rp-group-open-v1", p.G.ID, p.G.Name)
	for _, r := range p.Open {
		enc := targetEncoding(r.T)
		b = binary.AppendUvarint(b, uint64(len(enc)))
		b = append(b, enc...)
	}
	b = append(b, lenJoin("lang", lang)...) // 문구 언어(remotes_lang.go)
	h := sha256.Sum256(b)
	return append([]byte("ssh-open-group\x00"+p.G.ID+"\x00"), h[:]...)
}

// label: 구성원마다 「이름 user@host:port 실행 … (폴더 …)」. 열 구성원 전체가 다 들어가야 한다.
// 자르면 보이지 않은 명령이 action에 묶여 함께 승인되므로(⑥ r4b 감사), 넘치면 ok=false → 409 gate-label-too-long.
func (p *groupPlan) label(lang string) (string, bool) {
	ph := gatePh(lang)
	var b strings.Builder
	b.WriteString(ph.f(ph.GHead, p.G.Name, len(p.Open)))
	for i, r := range p.Open {
		if i > 0 {
			b.WriteString(ph.GSep)
		}
		b.WriteString(ph.f(ph.GMember, ph.lead(targetWhere(r.T, ph)), targetRun(r.T, ph)))
		if r.T.Dir != "" {
			b.WriteString(ph.f(ph.Folder, r.T.Dir))
		}
	}
	if len(p.Skipped) > 0 {
		b.WriteString(ph.f(ph.GSkip, len(p.Skipped)))
	}
	l := b.String()
	if utf8.RuneCountInString(l) > gateLabelMax {
		return "", false
	}
	return l, true
}

// remoteGroupActionText: ③ gateDescribers["ssh-open-group"]. ref = 그룹 id. 휴대폰 계획(두 홉 승인된 구성원만).
func (s *Server) remoteGroupActionText(ref string) (string, []byte, error) {
	m := groupRefRe.FindStringSubmatch(ref)
	if m == nil {
		return "", nil, errRemoteRef
	}
	ref, lang := m[1], m[2]
	if lang == "" {
		lang = "en"
	}
	key, err := s.remotes.signKey()
	if err != nil {
		return "", nil, err
	}
	rs := s.remotes
	rs.mu.Lock()
	defer rs.mu.Unlock()
	g := rs.findGroup(ref)
	if g == nil {
		return "", nil, errors.New("not-found")
	}
	p := rs.groupPlanLocked(key, g, true)
	if p.Members > groupOpenMax {
		return "", nil, errors.New("group-too-big")
	}
	if len(p.Open) == 0 {
		return "", nil, errors.New("group-empty")
	}
	if p.nameBad() {
		return "", nil, errors.New("name-bad-char")
	}
	l, ok := p.label(lang)
	if !ok {
		return "", nil, errors.New("gate-label-too-long")
	}
	return l, p.action(lang), nil
}

// ── 그룹 API ──

type groupInput struct {
	Name  *string `json:"name"`
	Dir   *string `json:"dir"`
	Cmd   *string `json:"cmd"`
	Agent *string `json:"agent"`
}

func (in *groupInput) apply(g *remoteGroup) (string, string) {
	if in.Name != nil && hasCtl(*in.Name) {
		return "name-bad-char", "이름에 쓸 수 없는 문자가 있습니다"
	}
	for _, f := range []*string{in.Dir, in.Cmd, in.Agent} {
		if f != nil && hasCtl(*f) {
			return "group-bad", "그룹 칸에 줄바꿈·제어 문자를 쓸 수 없습니다"
		}
	}
	if in.Name != nil {
		g.Name = strings.TrimSpace(*in.Name)
	}
	if in.Dir != nil {
		g.Dir = strings.TrimSpace(*in.Dir)
	}
	if in.Cmd != nil {
		g.Cmd = strings.TrimSpace(*in.Cmd)
	}
	if in.Agent != nil {
		g.Agent = *in.Agent
	}
	switch {
	case g.Name == "" || utf8.RuneCountInString(g.Name) > 40:
		return "group-name", "그룹 이름은 1~40자로 적어 주세요"
	case len(g.Dir) > 1024:
		return "remote-dir", "시작 폴더는 한 줄 1024바이트까지입니다"
	case len(g.Cmd) > 2000:
		return "remote-cmd", "시작 명령은 한 줄 2000바이트까지입니다"
	case g.Agent != "" && g.Agent != "claude" && g.Agent != "codex" && g.Agent != "shell":
		return "remote-agent", "에이전트는 claude·codex·셸 가운데 하나입니다"
	}
	return "", ""
}

func groupView(key []byte, g *remoteGroup) map[string]any {
	return map[string]any{"id": g.ID, "name": g.Name, "dir": g.Dir, "cmd": g.Cmd, "agent": g.Agent, "verified": groupVerified(key, g)}
}

// POST /api/remote-groups
func (s *Server) remoteGroupsCreate(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	var in groupInput
	if !decodeRemoteInput(w, r, &in) {
		return
	}
	key := s.remoteKeyOr503(w)
	if key == nil {
		return
	}
	g := &remoteGroup{ID: newRemoteID()}
	if code, msg := in.apply(g); code != "" {
		writeCode(w, 400, code, msg, nil)
		return
	}
	rs := s.remotes
	rs.mu.Lock()
	if len(rs.groups) >= remoteGroupsMax {
		rs.mu.Unlock()
		writeCode(w, 409, "groups-full", "그룹은 50개까지 둘 수 있습니다", nil)
		return
	}
	g.Mac = groupSig(key, g)
	rs.groups = append(rs.groups, g)
	err := rs.saveLocked()
	if err != nil {
		rs.groups = rs.groups[:len(rs.groups)-1]
	}
	rs.mu.Unlock()
	if err != nil {
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	s.audit.log(actorOf(r), "remote-group-add", g.ID, clip(g.Name, 40))
	writeJSON(w, groupView(key, g))
}

// PATCH /api/remote-groups/{id}: 서명이 틀린 그룹은 고치지 않는다(confirm 먼저).
func (s *Server) remoteGroupsEdit(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	var in groupInput
	if !decodeRemoteInput(w, r, &in) {
		return
	}
	key := s.remoteKeyOr503(w)
	if key == nil {
		return
	}
	rs := s.remotes
	rs.mu.Lock()
	g := rs.findGroup(r.PathValue("id"))
	if g == nil {
		rs.mu.Unlock()
		writeCode(w, 404, "not-found", "없는 그룹입니다", nil)
		return
	}
	if !groupVerified(key, g) {
		rs.mu.Unlock()
		writeCode(w, 409, "remote-recheck", "이 그룹은 목록 파일이 바뀌어 서명이 맞지 않습니다. Mac 화면에서 다시 확인해 주세요", map[string]any{"which": "group"})
		return
	}
	old, n := *g, *g
	if code, msg := in.apply(&n); code != "" {
		rs.mu.Unlock()
		writeCode(w, 400, code, msg, nil)
		return
	}
	n.Mac = groupSig(key, &n)
	*g = n
	err := rs.saveLocked()
	if err != nil {
		*g = old
	}
	rs.mu.Unlock()
	if err != nil {
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	s.audit.log(actorOf(r), "remote-group-edit", n.ID, clip(n.Name, 40))
	writeJSON(w, groupView(key, &n))
}

// DELETE /api/remote-groups/{id}: 구성원은 group=""(agent ""면 shell)로 다시 서명. 서명 틀린 구성원이 있으면 409.
func (s *Server) remoteGroupsDelete(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	key := s.remoteKeyOr503(w)
	if key == nil {
		return
	}
	rs := s.remotes
	rs.mu.Lock()
	id := r.PathValue("id")
	gi := -1
	for i, g := range rs.groups {
		if g.ID == id {
			gi = i
		}
	}
	if gi < 0 {
		rs.mu.Unlock()
		writeCode(w, 404, "not-found", "없는 그룹입니다", nil)
		return
	}
	var members []*remoteEntry
	var bad []string
	for _, e := range rs.list {
		if e.Group == id {
			if !remoteVerified(key, e) {
				bad = append(bad, e.Name)
			}
			members = append(members, e)
		}
	}
	if len(bad) > 0 {
		rs.mu.Unlock()
		writeCode(w, 409, "remote-recheck", "서명이 맞지 않는 구성원이 있어 그룹을 지울 수 없습니다. 먼저 다시 확인해 주세요", map[string]any{"which": "target", "names": bad})
		return
	}
	backup := make([]remoteEntry, len(members))
	for i, e := range members {
		backup[i] = *e
		e.Group = ""
		if e.Agent == "" {
			e.Agent = "shell"
		}
		e.Mac = remoteSig(key, e)
	}
	oldGroups := rs.groups
	g := rs.groups[gi]
	rs.groups = append(append([]*remoteGroup{}, oldGroups[:gi]...), oldGroups[gi+1:]...)
	err := rs.saveLocked()
	if err != nil {
		rs.groups = oldGroups
		for i, e := range members {
			*e = backup[i]
		}
	}
	rs.mu.Unlock()
	if err != nil {
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	s.audit.log(actorOf(r), "remote-group-delete", g.ID, clip(g.Name, 40))
	writeJSON(w, map[string]any{"ok": true, "members": len(members)})
}

// POST /api/remote-groups/{id}/confirm {dir,cmd,agent}: 화면에 보인 값이 파일 값과 같을 때만 다시 서명.
func (s *Server) remoteGroupsConfirm(w http.ResponseWriter, r *http.Request) {
	if !remoteMacOnly(w, r) || s.remotesBroken(w) {
		return
	}
	var in struct {
		Dir   string `json:"dir"`
		Cmd   string `json:"cmd"`
		Agent string `json:"agent"`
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
	g := rs.findGroup(r.PathValue("id"))
	if g == nil {
		rs.mu.Unlock()
		writeCode(w, 404, "not-found", "없는 그룹입니다", nil)
		return
	}
	if groupVerified(key, g) {
		v := groupView(key, g)
		rs.mu.Unlock()
		writeJSON(w, map[string]any{"group": v, "changed": false})
		return
	}
	if in.Dir != g.Dir || in.Cmd != g.Cmd || in.Agent != g.Agent {
		rs.mu.Unlock()
		writeCode(w, 409, "remote-changed", "화면에 보인 값과 목록 파일 값이 다릅니다. 목록을 새로 받아 다시 확인해 주세요", nil)
		return
	}
	n := *g
	n.Name = "x" // 이름은 서명 대상이 아니다: 저장된 이름의 문자로 다시 확인을 막지 않는다
	if code, msg := (&groupInput{}).apply(&n); code != "" || hasCtl(n.Dir) || hasCtl(n.Cmd) {
		rs.mu.Unlock()
		if code == "" {
			code, msg = "group-bad", "그룹 칸에 제어 문자가 있습니다"
		}
		writeCode(w, 400, code, msg+"(고친 뒤 다시 만들어 주세요)", nil)
		return
	}
	old := *g
	g.Mac = groupSig(key, g)
	err := rs.saveLocked()
	if err != nil {
		*g = old
	}
	v := groupView(key, g)
	rs.mu.Unlock()
	if err != nil {
		writeCode(w, 500, "remotes-save", "원격지 목록을 저장하지 못했습니다", nil)
		return
	}
	s.audit.log(actorOf(r), "remote-group-confirm", g.ID, clip(g.Name, 40))
	writeJSON(w, map[string]any{"group": v, "changed": true})
}

// POST /api/remote-groups/{id}/open {project}: 10곳까지. Mac 화면은 바로, 휴대폰은 ssh-open-group 관문 한 번(구성원 목록 전체에 묶음).
func (s *Server) remoteGroupsOpen(w http.ResponseWriter, r *http.Request) {
	a := actorOf(r)
	isMac := a == "mac"
	if !isMac && !strings.HasPrefix(a, "device:") {
		writeCode(w, 403, "remotes-forbidden", "원격지를 열 수 없습니다", nil)
		return
	}
	var in struct {
		Project string `json:"project"`
		Lang    string `json:"lang"` // 휴대폰 관문 문구 언어(remotes_lang.go), 모르는 값은 en
	}
	if r.ContentLength != 0 && !decodeRemoteInput(w, r, &in) {
		return
	}
	lang := normGateLang(in.Lang)
	if in.Project != "" && !s.projectExists(in.Project) {
		writeCode(w, 400, "bad-project", "없는 프로젝트입니다", nil)
		return
	}
	if !isMac && remoteGatePassFn == nil {
		writeCode(w, 403, "phone-ssh-off", "휴대폰에서 원격지를 열려면 먼저 Mac 화면에서 관문(패스키·6자리)을 켜 주세요", nil)
		return
	}
	key, kerr := s.remotes.signKey()
	if kerr != nil {
		key = nil
	}
	rs := s.remotes
	rs.mu.Lock()
	g := rs.findGroup(r.PathValue("id"))
	if g == nil {
		rs.mu.Unlock()
		writeCode(w, 404, "not-found", "없는 그룹입니다", nil)
		return
	}
	p := rs.groupPlanLocked(key, g, !isMac)
	rs.mu.Unlock()
	if p.Members > groupOpenMax {
		writeCode(w, 409, "group-too-big", fmt.Sprintf("그룹 모두 접속은 %d곳까지입니다", groupOpenMax), map[string]any{"members": p.Members})
		return
	}
	if len(p.Open) == 0 {
		writeCode(w, 409, "group-empty", "열 수 있는 구성원이 없습니다", map[string]any{"results": p.Skipped})
		return
	}
	if remoteOpenFn == nil {
		writeCode(w, 501, "ssh-unavailable", "이 판에는 SSH 접속이 아직 없습니다", nil)
		return
	}
	if !isMac {
		if p.nameBad() { // ③ 문구 검사가 gate-changed로만 막기 전에 분명한 code로
			writeCode(w, 409, "name-bad-char", nameBadOpenMsg, nil)
			return
		}
		if _, ok := p.label(lang); !ok {
			writeCode(w, 409, "gate-label-too-long", "시작 명령이 길어 휴대폰 관문에 다 보일 수 없습니다. Mac 화면에서 열어 주세요", nil)
			return
		}
		if err := remoteGatePassFn(s, r, "ssh-open-group", p.action(lang)); err != nil {
			if remoteGateIsOff != nil && remoteGateIsOff(err) {
				writeCode(w, 403, "phone-ssh-off", "휴대폰에서 원격지를 열려면 먼저 Mac 화면에서 관문(패스키·6자리)을 켜 주세요", nil)
			} else {
				writeCode(w, 403, "gate-required", "관문을 먼저 통과해 주세요", map[string]any{"kind": "ssh-open-group", "ref": p.G.ID + "/lang=" + lang, "members": len(p.Open)})
			}
			return
		}
	}
	results := append([]groupResult{}, p.Skipped...)
	for _, res := range p.Open {
		t := res.T
		t.Project = in.Project
		sid, err := remoteOpenFn(s, r, t)
		if err != nil {
			log.Printf("그룹 %s: 원격지 %s 열기 실패: %v", p.G.ID, t.ID, err)
			results = append(results, groupResult{ID: t.ID, Name: t.Name, Result: "failed"})
			continue
		}
		s.remotes.touch(t.ID)
		s.audit.log(a, "remote-open", t.ID, clip(t.Name, 60)+" → "+sid+" (그룹 "+p.G.ID+")")
		results = append(results, groupResult{ID: t.ID, Name: t.Name, Result: "opened", Session: sid})
	}
	writeJSON(w, map[string]any{"results": results, "at": time.Now().Format(time.RFC3339)})
}
