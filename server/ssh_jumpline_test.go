//go:build !windows

package main

// 점프용 authorized_keys 줄과 jump-forward-denied(1.3.0 ①, 실기 A4) 시험.
// 실제 sshd 동작(OpenSSH 10.5, 사용자 권한 sshd로 잼): permitopen만 둔 줄은 -R을 받아들이고, permitlisten="none"·포트 0은
// 줄 전체가 무효, permitlisten="192.0.2.1:1"이면 -R 42725·-R 192.0.2.1:1·-R 0 모두 거절, permitopen은 글자 그대로 맞춤
// (127.0.0.1:22만 허용하면 localhost:22 거절). 여기서는 그 결과를 옵션 글자와 흉내 점프 서버(tSrv.permit)로 고정한다.

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

const tMacLine = sshKeyOpts + " ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOv9kc2ZLm3Y4DaH1a5W0dGx1n3pYV0b7u8zq6m3m3m3 railpunch@mac-20261210"

func TestSSHJumpLineOptions(t *testing.T) {
	if sshKeyOptsFor(nil) != sshKeyOpts || sshLineFor(tMacLine, nil) != tMacLine {
		t.Fatal("거쳐 가는 대상이 없으면 바로 붙는 줄 그대로")
	}
	permit := []string{"10.0.0.5:22", "[fd00::5]:2222", "inner.lan:22"}
	line := sshLineFor(tMacLine, permit)
	_, comment, opts, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || comment != "railpunch@mac-20261210" {
		t.Fatalf("줄 %q: %v", line, err)
	}
	want := []string{"no-agent-forwarding", "no-X11-forwarding", `permitopen="10.0.0.5:22"`, `permitopen="[fd00::5]:2222"`, `permitopen="inner.lan:22"`, `permitlisten="192.0.2.1:1"`}
	if strings.Join(opts, "|") != strings.Join(want, "|") {
		t.Fatalf("옵션 %q", opts)
	}
	if strings.Contains(line, "no-port-forwarding") || strings.Contains(line, "restrict") {
		t.Fatal("점프 줄에 no-port-forwarding·restrict가 남음(direct-tcpip가 막힘)")
	}
	if sshLineFor("ssh-ed25519 AAAA x", permit) != "" || sshLineFor("", permit) != "" {
		t.Fatal("꼴이 다른 줄을 바꿈")
	}
	// permitopen 값 = 대상 홉이 다이얼하는 주소 그대로(이름은 해석하지 않음, IPv6는 괄호)
	for _, c := range []struct {
		host string
		port int
		want string
	}{{"10.0.0.5", 22, "10.0.0.5:22"}, {"fd00::5", 2222, "[fd00::5]:2222"}, {"Inner.LAN", 22, "Inner.LAN:22"}} {
		got, ok := sshPermitOpen(c.host, c.port)
		hop := sshHop{Host: c.host, Port: c.port}
		if !ok || got != c.want || got != hop.addr() {
			t.Fatalf("%s:%d → %q %v (홉 %q)", c.host, c.port, got, ok, hop.addr())
		}
	}
	for _, h := range []string{"", `a"b`, "a,b", "a b", "a*", "a?", "!a", "a\\b", "a\nb", "[::1]"} {
		if _, ok := sshPermitOpen(h, 22); ok {
			t.Fatalf("줄을 깨뜨릴 주소 %q를 받음", h)
		}
	}
	if _, ok := sshPermitOpen("h", 0); ok {
		t.Fatal("포트 0")
	}
	if sshJumpSum(permit) == sshJumpSum(permit[:2]) || len(sshJumpSum(permit)) != 16 || sshJumpSum(nil) != "" {
		t.Fatal("합이 대상 목록을 따르지 않음")
	}
}

// 점프 홉이 direct-tcpip를 administratively prohibited로 거절하면 끝 이유 jump-forward-denied와 안내 문구.
// permitopen이 대상 주소와 글자 그대로 맞으면 붙고, 점프 홉이 받은 대상 주소가 줄의 permitopen과 같다.
// 이름이 다르면(localhost ↔ 127.0.0.1) 거절, 대상이 닫혀 있으면(ConnectionFailed) connect-failed로 남는다.
func TestSSHJumpForwardDenied(t *testing.T) {
	mac := newSigner(t)
	jKey, tKey := newSigner(t), newSigner(t)
	jump := newTSrv(t, jKey, mac.PublicKey())
	jump.relay = true
	target := newTSrv(t, tKey, mac.PublicKey())
	sp := jumpSpec(t, jump, target, "railpunch")
	tApproveJump(t, &sp, jKey.PublicKey(), tKey.PublicKey())
	p, ok := sshPermitOpen(sp.Host, sp.Port)
	if !ok {
		t.Fatal(sp.Host)
	}
	run := func(permit []string) *tHold {
		resetPend(t)
		jump.mu.Lock()
		jump.permit, jump.tcpDials = permit, nil
		jump.mu.Unlock()
		return startHold(t, sp, mac, "")
	}
	// 바로 붙는 줄(no-port-forwarding) 그대로
	h := run([]string{})
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "jump-forward-denied" {
		t.Fatalf("코드 %d 이유 %q", c, h.term.EndReason())
	}
	h.waitOut(t, "authorized_keys 줄을 점프용 줄로 바꿔 주세요")
	// 점프용 줄: 붙고, 점프 홉이 받은 주소 = permitopen
	h = run([]string{"192.0.2.9:22", p})
	h.waitOut(t, "READY")
	h.term.Kill()
	jump.mu.Lock()
	dials := append([]string(nil), jump.tcpDials...)
	jump.mu.Unlock()
	if len(dials) != 1 || dials[0] != p {
		t.Fatalf("점프 홉이 받은 대상 %q, 줄 %q", dials, p)
	}
	// 이름 해석 없음: localhost로 허용한 줄은 127.0.0.1 대상을 거절
	h = run([]string{net.JoinHostPort("localhost", strconv.Itoa(sp.Port))})
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "jump-forward-denied" {
		t.Fatalf("이름 다른 permitopen 코드 %d 이유 %q", c, h.term.EndReason())
	}
	// 대상 주소가 바뀌면(포트) 옛 줄은 거절
	h = run([]string{net.JoinHostPort(sp.Host, strconv.Itoa(sp.Port+1))})
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "jump-forward-denied" {
		t.Fatalf("옛 줄 코드 %d 이유 %q", c, h.term.EndReason())
	}
	// 허용됐지만 대상이 닫힘 → 점프 줄 문제가 아니므로 connect-failed
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	sp2 := sp
	sp2.Port = closed
	_, _ = knownHostAdd(sp2.State, sp2.Host, sp2.Port, tKey.PublicKey(), khOpt{Via: tJumpID})
	resetPend(t)
	jump.mu.Lock()
	jump.permit = nil
	jump.mu.Unlock()
	h = startHold(t, sp2, mac, "")
	if c := h.waitCode(t); c != 255 || h.term.EndReason() != "connect-failed" {
		t.Fatalf("닫힌 대상 코드 %d 이유 %q", c, h.term.EndReason())
	}
}

// GET /api/ssh/key의 jumps: 점프로 쓰이는 원격지마다 서명이 맞는 대상만 permit(정렬·중복 없음), auth에 맞는 줄,
// 바로 붙는 원격지·점프 아닌 원격지는 없음. 확인(ack) 뒤 대상 주소가 바뀌거나 대상을 더하면 changed.
func TestSSHJumpLinesAPI(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	oldEnsure, oldAv := sshEnsureKeyFn, sshSEAvailableFn
	t.Cleanup(func() { sshEnsureKeyFn, sshSEAvailableFn = oldEnsure, oldAv })
	sshEnsureKeyFn = func(string) (sshKeyInfo, error) {
		return sshKeyInfo{Public: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOv9kc2ZLm3Y4DaH1a5W0dGx1n3pYV0b7u8zq6m3m3m3", Created: "20261210", Mac: "mac"}, nil
	}
	sshSEAvailableFn = func() (bool, error) { return false, nil }
	bastion := remotesAdd(t, h, s, `{"name":"bastion","host":"b.example","port":2222,"user":"jb"}`).ID
	agentJ := remotesAdd(t, h, s, `{"name":"aj","host":"aj.example","user":"jb","auth":"agent"}`).ID
	a := remotesAdd(t, h, s, `{"name":"a","host":"10.0.0.5","user":"qa","jump":"`+bastion+`"}`).ID
	_ = remotesAdd(t, h, s, `{"name":"b","host":"inner.lan","port":2200,"user":"qa","jump":"`+bastion+`"}`)
	_ = remotesAdd(t, h, s, `{"name":"a2","host":"10.0.0.5","user":"other","jump":"`+bastion+`"}`) // 같은 주소 = 한 번
	_ = remotesAdd(t, h, s, `{"name":"c","host":"c.example","user":"qa"}`)
	_ = remotesAdd(t, h, s, `{"name":"d","host":"10.0.0.7","user":"qa","jump":"`+agentJ+`"}`)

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
	get := func() map[string]sshJumpLine {
		w := call("GET", "/api/ssh/key", "")
		var out struct {
			Line  string
			Jumps []sshJumpLine
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Line != tMacLineFrom(out.Line) {
			t.Fatalf("키 %d %s", w.Code, w.Body)
		}
		m := map[string]sshJumpLine{}
		for _, j := range out.Jumps {
			m[j.ID] = j
		}
		if len(m) != 2 {
			t.Fatalf("점프로 쓰이는 원격지는 둘 %+v", out.Jumps)
		}
		return m
	}
	m := get()
	j := m[bastion]
	if strings.Join(j.Permit, ",") != "10.0.0.5:22,inner.lan:2200" || !j.Verified || j.Recheck != 0 || j.SELine != "" {
		t.Fatalf("bastion %+v", j)
	}
	_, _, opts, _, err := ssh.ParseAuthorizedKey([]byte(j.Line))
	if err != nil || strings.Join(opts, ",") != `no-agent-forwarding,no-X11-forwarding,permitopen="10.0.0.5:22",permitopen="inner.lan:2200",permitlisten="192.0.2.1:1"` {
		t.Fatalf("줄 %q %v", j.Line, err)
	}
	if !j.Pending || j.Changed || j.Sum == "" {
		t.Fatalf("확인 전 %+v", j)
	}
	if !strings.HasPrefix(j.Line, j.Opts+" ssh-ed25519 ") {
		t.Fatalf("opts와 줄이 어긋남 %q / %q", j.Opts, j.Line)
	}
	if aj := m[agentJ]; aj.Line != "" || aj.SELine != "" || strings.Join(aj.Permit, ",") != "10.0.0.7:22" || aj.Opts != `no-agent-forwarding,no-X11-forwarding,permitopen="10.0.0.7:22",permitlisten="192.0.2.1:1"` {
		t.Fatalf("agent 점프는 줄 없이 permit만 %+v", aj)
	}
	// 확인: 옛 합은 409, 맞는 합은 저장 → pending 꺼짐
	if w := call("POST", "/api/ssh/jumplines/ack", `{"id":"`+bastion+`","sum":"0000000000000000"}`); w.Code != 409 {
		t.Fatalf("옛 합 확인 %d", w.Code)
	}
	if w := call("POST", "/api/ssh/jumplines/ack", `{"id":"`+bastion+`","sum":"`+j.Sum+`"}`); w.Code != 200 {
		t.Fatalf("확인 %d %s", w.Code, w.Body)
	}
	if j = get()[bastion]; j.Pending || j.Changed {
		t.Fatalf("확인 뒤 %+v", j)
	}
	// 대상 주소가 바뀜 → 줄·합이 바뀌고 changed
	remotesPatch(t, h, s, a, `{"host":"10.0.0.6"}`, 200)
	j2 := get()[bastion]
	if strings.Join(j2.Permit, ",") != "10.0.0.5:22,10.0.0.6:22,inner.lan:2200" || !j2.Changed || !j2.Pending || j2.Sum == j.Sum || j2.Line == j.Line {
		t.Fatalf("주소 바뀜 %+v", j2) // a2가 여전히 10.0.0.5
	}
	call("POST", "/api/ssh/jumplines/ack", `{"id":"`+bastion+`","sum":"`+j2.Sum+`"}`)
	// 대상을 더함 → changed
	_ = remotesAdd(t, h, s, `{"name":"e","host":"10.0.0.8","user":"qa","jump":"`+bastion+`"}`)
	if j3 := get()[bastion]; !j3.Changed || len(j3.Permit) != 4 {
		t.Fatalf("대상 더함 %+v", j3)
	}
	// 목록 파일을 고쳐 서명이 깨진 대상은 permit에서 빠지고 recheck로 센다
	s.remotes.mu.Lock()
	for _, e := range s.remotes.list {
		if e.Name == "e" {
			e.Host = "evil.example"
		}
	}
	s.remotes.mu.Unlock()
	if j4 := get()[bastion]; j4.Recheck != 1 || strings.Contains(j4.Line, "evil") || len(j4.Permit) != 3 {
		t.Fatalf("깨진 대상 %+v", j4)
	}
	// 점프 원격지 서명이 깨지면 줄을 내지 않는다
	s.remotes.mu.Lock()
	for _, e := range s.remotes.list {
		if e.ID == bastion {
			e.Port = 2223
		}
	}
	s.remotes.mu.Unlock()
	if j5 := get()[bastion]; j5.Verified || j5.Line != "" || j5.Sum != "" || j5.Opts != "" {
		t.Fatalf("깨진 점프 %+v", j5)
	}
	// SE 점프: seLine만, Mac 키 줄 없음
	s.remotes.mu.Lock()
	for _, e := range s.remotes.list {
		if e.ID == bastion {
			e.Port = 2222
			e.Auth = "se"
			key, _ := s.remotes.signKey()
			e.Mac = remoteSig(key, e)
		}
	}
	s.remotes.mu.Unlock()
	seBase := sshKeyOpts + " ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBExample railpunch-se@mac-20261210"
	for _, v := range s.sshJumpLines(tMacLine, seBase) {
		if v.ID == bastion && (v.Line != "" || !strings.HasPrefix(v.SELine, sshJumpOptsHead+`,permitopen="10.0.0.5:22",`) || !strings.HasSuffix(v.SELine, `,permitlisten="192.0.2.1:1" ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBExample railpunch-se@mac-20261210`)) {
			t.Fatalf("SE 점프 %+v", v)
		}
	}
	// 확인 파일에는 합만(0600)
	if fi, err := os.Stat(sshJumpAckPath(s.state)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("확인 파일 %v %v", fi, err)
	}
}

func tMacLineFrom(l string) string { // 바로 붙는 줄은 바뀌지 않는다
	if !strings.HasPrefix(l, sshKeyOpts+" ") {
		return "?"
	}
	return l
}

// 마지막 대상이 빠져 더는 점프가 아니게 된 원격지: 확인한 적이 있으면 changed로 남고(줄·합 없음), ack {sum:""}로 기록을 지운다.
// 확인한 적이 없으면 목록에서 바로 빠진다.
func TestSSHJumpLineGone(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	j := remotesAdd(t, h, s, `{"name":"bastion","host":"b.example","user":"jb"}`).ID
	j2 := remotesAdd(t, h, s, `{"name":"b2","host":"b2.example","user":"jb"}`).ID
	t1 := remotesAdd(t, h, s, `{"name":"t1","host":"10.0.0.5","user":"qa","jump":"`+j+`"}`).ID
	t2 := remotesAdd(t, h, s, `{"name":"t2","host":"10.0.0.6","user":"qa","jump":"`+j2+`"}`).ID
	lines := func() map[string]sshJumpLine {
		m := map[string]sshJumpLine{}
		for _, v := range s.sshJumpLines(tMacLine, "") {
			m[v.ID] = v
		}
		return m
	}
	ack := func(id, sum string) int {
		r := httptest.NewRequest("POST", "/api/ssh/jumplines/ack", strings.NewReader(`{"id":"`+id+`","sum":"`+sum+`"}`))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		w := httptest.NewRecorder()
		s.sshJumpAck(w, r)
		return w.Code
	}
	if ack(j, "") != 409 {
		t.Fatal("쓰이는 점프에 빈 합 확인")
	}
	if c := ack(j, lines()[j].Sum); c != 200 {
		t.Fatalf("확인 %d", c)
	}
	for _, id := range []string{t1, t2} {
		if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+id, ""); w.Code != 200 {
			t.Fatalf("지우기 %d %s", w.Code, w.Body)
		}
	}
	m := lines()
	if _, ok := m[j2]; ok {
		t.Fatal("확인한 적 없는 옛 점프가 남음")
	}
	v, ok := m[j]
	if !ok || !v.Changed || !v.Pending || len(v.Permit) != 0 || v.Line != "" || v.Opts != "" || v.Sum != "" {
		t.Fatalf("더는 점프 아님 %+v %v", v, ok)
	}
	if ack(j, "0000000000000000") != 409 || ack(j2, "") != 409 {
		t.Fatal("틀린 합·목록에 없는 원격지 확인을 받음")
	}
	if ack(j, "") != 200 {
		t.Fatal("되돌림 확인")
	}
	if _, ok := lines()[j]; ok {
		t.Fatal("되돌림 확인 뒤에도 남음")
	}
}
