//go:build darwin && cgo

package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 시험은 사용자 키체인을 쓰지 않는다. 임시 키체인 파일을 만들어 그 안에서만(검색 목록에도 넣지 않음).
func newTestKC(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "rp-test.keychain-db")
	for _, args := range [][]string{
		{"create-keychain", "-p", "rp-test", p},
		{"unlock-keychain", "-p", "rp-test", p},
		{"set-keychain-settings", p}, // 잠김 시간 없음
	} {
		if out, err := exec.Command("/usr/bin/security", args...).CombinedOutput(); err != nil {
			t.Fatalf("security %s: %v %s", args[0], err, out)
		}
	}
	oldUse, oldPath, oldWait := useKeychain, kcPath, kcWait
	useKeychain, kcPath, sealKey = true, p, nil
	kcState, kcFly = "", map[string]*kcCall{}
	t.Cleanup(func() {
		_ = exec.Command("/usr/bin/security", "delete-keychain", p).Run()
		useKeychain, kcPath, kcWait, sealKey = oldUse, oldPath, oldWait, nil
		kcGet, kcPut, kcDel = kcGetSafe, kcPutSafe, kcDelSafe
		kcState, kcFly = "", map[string]*kcCall{}
	})
	return p
}

// addLegacy: 옛 길(security가 만든 항목, 값 hex)을 흉내 낸다. 시험 값이라 명령줄에 실어도 된다.
func addLegacy(t *testing.T, p, svc, acct string, k []byte) {
	t.Helper()
	if out, err := exec.Command("/usr/bin/security", "add-generic-password", "-s", svc, "-a", acct, "-w", hex.EncodeToString(k), p).CombinedOutput(); err != nil {
		t.Fatalf("옛 항목: %v %s", err, out)
	}
}

// legacyGone: 옛 항목이 없으면 true(security 종료 코드 44). 다른 실패는 시험 실패.
func legacyGone(t *testing.T, svc, acct string) bool {
	t.Helper()
	err := exec.Command("/usr/bin/security", legacyArgs("find-generic-password", "-s", svc, "-a", acct)...).Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 44 {
		return true
	}
	if err != nil {
		t.Fatalf("옛 항목 확인: %v", err)
	}
	return false
}

// readers: 그 항목을 묻지 않고 읽을 수 있는 앱(decrypt 칸). 값은 내지 않는 dump(-d 없음).
func readers(t *testing.T, p, svc string) []string {
	t.Helper()
	out, err := exec.Command("/usr/bin/security", "dump-keychain", "-a", p).Output()
	if err != nil {
		t.Fatal(err)
	}
	var apps []string
	for _, item := range strings.Split(string(out), "keychain: ") {
		if !strings.Contains(item, `"svce"<blob>="`+svc+`"`) {
			continue
		}
		for _, entry := range strings.Split(item, "entry ") {
			if !strings.Contains(entry, "decrypt") {
				continue
			}
			for _, ln := range strings.Split(entry, "\n") {
				ln = strings.TrimSpace(ln)
				if i := strings.Index(ln, ": /"); i > 0 && ln[0] >= '0' && ln[0] <= '9' {
					apps = append(apps, strings.TrimSuffix(ln[i+2:], " (OK)"))
				}
			}
		}
	}
	return apps
}

func TestKeychainMigrateSealKey(t *testing.T) {
	p := newTestKC(t)
	old := bytes.Repeat([]byte{7}, 32)
	addLegacy(t, p, kcService, kcAccount, old)
	k, err := wikiKey()
	if err != nil || !bytes.Equal(k, old) {
		t.Fatalf("옛 열쇠를 그대로 써야 함: %v", err)
	}
	if got, err := kcGetC(kcSealService, kcAccount); err != nil || !bytes.Equal(got, old) {
		t.Fatalf("새 항목: %v", err)
	}
	if !legacyGone(t, kcService, kcAccount) {
		t.Fatal("옮긴 뒤 옛 항목이 남음")
	}
	// 새 항목은 만든 실행 파일(이 시험)만 읽는다. security는 없어야 한다.
	exe, _ := os.Executable()
	apps := readers(t, p, kcSealService)
	if len(apps) == 0 {
		t.Fatal("ACL을 읽지 못함")
	}
	for _, a := range apps {
		if a == "/usr/bin/security" {
			t.Fatalf("새 항목이 security를 믿음: %v", apps)
		}
	}
	if real, _ := filepath.EvalSymlinks(exe); !strings.Contains(strings.Join(apps, "\n"), filepath.Base(real)) {
		t.Fatalf("만든 실행 파일이 ACL에 없음: %v (%s)", apps, exe)
	}
	// 서버를 다시 켜도(기억 비움) 같은 열쇠
	sealKey = nil
	if k2, err := wikiKey(); err != nil || !bytes.Equal(k2, old) {
		t.Fatalf("다시 읽기: %v", err)
	}
}

func TestKeychainNewSealKey(t *testing.T) {
	newTestKC(t)
	k, err := wikiKey()
	if err != nil || len(k) != 32 {
		t.Fatalf("새 열쇠: %v", err)
	}
	sealKey = nil
	if k2, _ := wikiKey(); !bytes.Equal(k, k2) {
		t.Fatal("두 번째에 다른 열쇠")
	}
	doc, _ := sealDoc("---\ntitle: a\n---\n비밀", "internal")
	if got, ok, err := openDoc(doc); err != nil || !ok || !strings.Contains(got, "비밀") {
		t.Fatalf("봉인 왕복: %v", err)
	}
}

// 일꾼이 받은 주인 열쇠: 옛 항목 옮기기, 새로 받기, 짝 끊기 때 새 API로 지우기(옛 것도).
func TestKeychainPeerKey(t *testing.T) {
	p := newTestKC(t)
	state := t.TempDir()
	k1, k2 := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	addLegacy(t, p, kcPeerService, peerKCAccount("m1"), k1)
	if got := loadPeerKey(state, "m1"); !bytes.Equal(got, k1) {
		t.Fatal("옛 주인 열쇠를 옮겨 읽어야 함")
	}
	if !legacyGone(t, kcPeerService, peerKCAccount("m1")) {
		t.Fatal("옮긴 뒤 옛 주인 열쇠가 남음")
	}
	// 옛 항목이 남은 채 새로 받으면 옛 것은 지운다
	addLegacy(t, p, kcPeerService, peerKCAccount("m2"), k1)
	if err := storePeerKey(state, "m2", k2); err != nil {
		t.Fatal(err)
	}
	if got := loadPeerKey(state, "m2"); !bytes.Equal(got, k2) {
		t.Fatal("새로 받은 열쇠")
	}
	if !legacyGone(t, kcPeerService, peerKCAccount("m2")) {
		t.Fatal("새로 받은 뒤 옛 항목이 남음")
	}
	for _, m := range []string{"m1", "m2"} {
		dropPeerKey(state, m)
		if _, err := kcGetC(kcPeerSealService, peerKCAccount(m)); !errors.Is(err, errKCNotFound) {
			t.Fatalf("%s 짝 끊은 뒤 새 항목: %v", m, err)
		}
		if loadPeerKey(state, m) != nil {
			t.Fatalf("%s 짝 끊은 뒤 읽힘", m)
		}
	}
	// 이 Mac 열쇠는 건드리지 않음
	if _, err := wikiKey(); err != nil {
		t.Fatal(err)
	}
	dropPeerKey(state, "m1")
	if _, err := kcGetC(kcSealService, kcAccount); err != nil {
		t.Fatalf("주인 열쇠 지우기가 이 Mac 열쇠를 지움: %v", err)
	}
}

// 「거부」: 새 열쇠를 만들지 않고, 옛 항목을 지우지 않고, 10분 동안 다시 묻지 않고, 사람 화면에 한 줄.
func TestKeychainDenied(t *testing.T) {
	p := newTestKC(t)
	old := bytes.Repeat([]byte{9}, 32)
	addLegacy(t, p, kcService, kcAccount, old)
	var asks, puts atomic.Int32
	kcGet = func(svc, acct string) ([]byte, error) { asks.Add(1); return nil, errKCDenied }
	kcPut = func(svc, acct, label string, data []byte) error { puts.Add(1); return nil }
	for i := 0; i < 3; i++ {
		if _, err := wikiKey(); !errors.Is(err, errKCDenied) {
			t.Fatalf("거부여야 함: %v", err)
		}
	}
	if asks.Load() != 1 || puts.Load() != 0 {
		t.Fatalf("물은 수 %d(1이어야), 쓴 수 %d(0이어야)", asks.Load(), puts.Load())
	}
	if legacyGone(t, kcService, kcAccount) {
		t.Fatal("거부인데 옛 항목을 지움")
	}
	if st, msg := wikiKeyState(); st != "denied" || !strings.Contains(msg, "키체인 접근을 허락해야") {
		t.Fatalf("상태: %q %q", st, msg)
	}
	if loadPeerKey(t.TempDir(), "m1") != nil {
		t.Fatal("거부 중 주인 열쇠가 읽힘")
	}
}

// 창에 답이 없으면 기다리는 중으로 돌려주고, 늦게 온 답은 다음 번에 쓴다(창을 다시 띄우지 않음).
func TestKeychainWaiting(t *testing.T) {
	newTestKC(t)
	kcWait = 50 * time.Millisecond
	want := bytes.Repeat([]byte{5}, 32)
	release := make(chan struct{})
	var asks atomic.Int32
	kcGet = func(svc, acct string) ([]byte, error) { asks.Add(1); <-release; return want, nil }
	if _, err := wikiKey(); !errors.Is(err, errKCWaiting) {
		t.Fatalf("기다리는 중이어야 함: %v", err)
	}
	if st, _ := wikiKeyState(); st != "waiting" {
		t.Fatalf("상태 %q", st)
	}
	close(release)
	time.Sleep(20 * time.Millisecond)
	k, err := wikiKey()
	if err != nil || !bytes.Equal(k, want) || asks.Load() != 1 {
		t.Fatalf("늦은 답: %v, 물은 수 %d", err, asks.Load())
	}
	if st, _ := wikiKeyState(); st != "" {
		t.Fatalf("풀린 뒤 상태 %q", st)
	}
}

// go test 안에서 시험용 키체인 파일이 없으면 사용자 키체인을 건드리지 않는다.
func TestKeychainTestGuard(t *testing.T) {
	if kcPath != "" {
		t.Skip()
	}
	if _, err := kcGet(kcSealService, kcAccount); !errors.Is(err, errKCUnavailable) {
		t.Fatalf("사용자 키체인을 읽으려 함: %v", err)
	}
	if err := kcPut("Railpunch test guard", "x", "x", []byte{1}); !errors.Is(err, errKCUnavailable) {
		t.Fatalf("사용자 키체인에 쓰려 함: %v", err)
	}
	if _, err := legacyGet(kcService, kcAccount); !errors.Is(err, errKCUnavailable) {
		t.Fatalf("옛 항목을 읽으려 함: %v", err)
	}
}

// 옛 항목은 있는데 값이 깨졌으면(hex 아님·길이 틀림): 새 열쇠를 만들지 않고 옛 항목도 남긴다. 주인 열쇠도 같다.
func TestKeychainLegacyBroken(t *testing.T) {
	p := newTestKC(t)
	for _, bad := range []string{"zz-not-hex", hex.EncodeToString([]byte{1, 2, 3})} {
		for _, it := range [][2]string{{kcService, kcAccount}, {kcPeerService, peerKCAccount("m1")}} {
			_ = exec.Command("/usr/bin/security", "delete-generic-password", "-s", it[0], "-a", it[1], p).Run()
			if out, err := exec.Command("/usr/bin/security", "add-generic-password", "-s", it[0], "-a", it[1], "-w", bad, p).CombinedOutput(); err != nil {
				t.Fatalf("깨진 옛 항목: %v %s", err, out)
			}
		}
		sealKey = nil
		kcState = ""
		if k, err := wikiKey(); err == nil || k != nil || errors.Is(err, errKCNotFound) {
			t.Fatalf("%q: 새 열쇠를 만들면 안 됨: %v", bad, err)
		}
		if _, err := kcGetC(kcSealService, kcAccount); !errors.Is(err, errKCNotFound) {
			t.Fatalf("%q: 새 항목이 생김: %v", bad, err)
		}
		if legacyGone(t, kcService, kcAccount) {
			t.Fatalf("%q: 옛 항목이 지워짐", bad)
		}
		if st, _ := wikiKeyState(); st != "error" {
			t.Fatalf("%q: 상태 %q", bad, st)
		}
		if loadPeerKey(t.TempDir(), "m1") != nil {
			t.Fatalf("%q: 깨진 주인 열쇠가 읽힘", bad)
		}
		if _, err := kcGetC(kcPeerSealService, peerKCAccount("m1")); !errors.Is(err, errKCNotFound) || legacyGone(t, kcPeerService, peerKCAccount("m1")) {
			t.Fatalf("%q: 주인 열쇠 항목이 바뀜", bad)
		}
	}
}
