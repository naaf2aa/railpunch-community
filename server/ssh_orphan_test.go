//go:build !windows

package main

// 검토 L1: 주인 없는 known_hosts 줄(②의 지문 없음)은 Mac 접속에서도 ③(처음 보는 키 승인)을 거친다.

import (
	"errors"
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestSSHOrphanKnownHostsLineNeedsApproval(t *testing.T) {
	const jid = "0123456789abcdef"
	key := newSigner(t).PublicKey()
	fp := ssh.FingerprintSHA256(key)
	other := newSigner(t).PublicKey()
	ofp := ssh.FingerprintSHA256(other)

	type res struct {
		err    error
		evs    []sshHostKeyEvent
		waited bool
	}
	check := func(st string, h sshHop, presented ssh.PublicKey, ok bool) res {
		var r res
		r.err = sshHopKeyCheck(st, h, func(e sshHostKeyEvent) { r.evs = append(r.evs, e) }, func() bool { r.waited = true; return ok })("", nil, presented)
		return r
	}
	hops := map[string]sshHop{
		"direct": {Remote: "r1", Host: "host", Port: 22, Hop: "target"},
		"jump":   {Remote: jid, Host: "jh", Port: 2222, Hop: "jump"},
		"via":    {Remote: "r2", Host: "host", Port: 22, Via: jid, Hop: "target"},
	}
	for name, h := range hops {
		st := t.TempDir()
		if _, err := knownHostAdd(st, h.Host, h.Port, key, khOpt{Via: h.Via}); err != nil {
			t.Fatal(err)
		}

		// 줄이 있고 지문이 없으면: 「처음」으로 알리고 기다린다. 승인이 안 오면 막는다.
		r := check(st, h, key, false)
		if !errors.Is(r.err, errHostKeyWaiting) || !r.waited || len(r.evs) != 1 || r.evs[0].Kind != "new" || r.evs[0].FP != fp || r.evs[0].Via != h.Via || r.evs[0].Old != "" {
			t.Fatalf("%s: 주인 없는 줄이 ③ 없이 통과하거나 알림이 틀림: %+v", name, r)
		}
		// 승인이 오면(줄은 그대로 이 키) 통과.
		if r := check(st, h, key, true); r.err != nil || !r.waited || len(r.evs) != 1 || r.evs[0].Kind != "new" {
			t.Fatalf("%s: 승인 뒤 통과하지 않음: %+v", name, r)
		}

		// ②의 지문이 줄과 같으면 그대로 통과(대기 없음) — 이어받기·승인된 원격지는 바뀌지 않는다.
		h2 := h
		h2.FP = fp
		if r := check(st, h2, key, false); r.err != nil || r.waited || len(r.evs) != 0 {
			t.Fatalf("%s: 지문 있는 원격지가 막힘: %+v", name, r)
		}
		// ②의 지문이 줄과 다르면 「바뀜」(승인 불가).
		h2.FP = ofp
		if r := check(st, h2, key, true); !errors.Is(r.err, errHostKeyChanged) || r.waited || len(r.evs) != 1 || r.evs[0].Kind != "changed" || r.evs[0].Old != ofp {
			t.Fatalf("%s: ②와 다른 지문이 바뀜으로 막히지 않음: %+v", name, r)
		}
		// 줄과 다른 키는 지문이 없어도 「바뀜」.
		if r := check(st, h, other, true); !errors.Is(r.err, errHostKeyChanged) || r.waited || len(r.evs) != 1 || r.evs[0].Old != fp {
			t.Fatalf("%s: 줄과 다른 키가 바뀜으로 막히지 않음: %+v", name, r)
		}
	}
}

// 주인 없는 줄 주소의 대기를 승인하면 줄은 하나 그대로, 원격지 id가 돌아와 ②에 지문이 들어간다.
func TestSSHOrphanLineApproveKeepsOneLine(t *testing.T) {
	resetPend(t)
	st := t.TempDir()
	key := newSigner(t).PublicKey()
	fp := ssh.FingerprintSHA256(key)
	if _, err := knownHostAdd(st, "host", 22, key); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(knownHostsPath(st))
	h := sshHop{Remote: "r1", Host: "host", Port: 22, Hop: "target"}
	_ = sshHopKeyCheck(st, h, func(e sshHostKeyEvent) { sshPend.note(nil, e) }, func() bool { return false })("", nil, key)
	ids, err := sshPend.approve(st, "host", 22, fp)
	if err != nil || len(ids) != 1 || ids[0] != "r1" {
		t.Fatalf("주인 없는 줄 대기 승인 %v %v", ids, err)
	}
	after, _ := os.ReadFile(knownHostsPath(st))
	if string(before) != string(after) || strings.Count(string(after), "\n") != 1 {
		t.Fatalf("승인이 줄을 바꿈:\n%s\n→\n%s", before, after)
	}
}

// tApprove: 승인된 원격지처럼 known_hosts 줄과 ②의 지문을 함께 둔다(검토 L1 뒤로는 줄만으로 ③ 없이 붙지 않는다).
func tApprove(t *testing.T, sp *sshSpec, key ssh.PublicKey) {
	t.Helper()
	if _, err := knownHostAdd(sp.State, sp.Host, sp.Port, key); err != nil {
		t.Fatal(err)
	}
	sp.FP = ssh.FingerprintSHA256(key)
}

// tApproveJump: 점프 홉과 대상 홉(rp-via-<점프 id>- 별칭) 모두 승인된 것처럼.
func tApproveJump(t *testing.T, sp *sshSpec, jKey, tKey ssh.PublicKey) {
	t.Helper()
	if _, err := knownHostAdd(sp.State, sp.Jump.Host, sp.Jump.Port, jKey); err != nil {
		t.Fatal(err)
	}
	if _, err := knownHostAdd(sp.State, sp.Host, sp.Port, tKey, khOpt{Via: sp.Jump.Remote}); err != nil {
		t.Fatal(err)
	}
	sp.Jump.FP, sp.FP = ssh.FingerprintSHA256(jKey), ssh.FingerprintSHA256(tKey)
}
