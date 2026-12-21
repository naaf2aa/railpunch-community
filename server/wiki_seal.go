package main

// 4.6 위키 등급 암호화(봉인). 등급(내부·제한·개인정보)이 붙은 노트는 디스크에 암호문으로 둔다.
//   - 열쇠: 32바이트 AES-256-GCM. macOS 키체인(서비스 "Railpunch wiki seal", 계정 railpunch)에 두고 서버만 꺼내 쓴다.
//     키체인이 없는 곳(Linux)은 ~/.hatch/wiki.key(0600). 열쇠는 화면·기록·로그에 내지 않는다.
//   - 파일: 머리말(title·author·level·sealed)은 평문, 본문(원래 문서 전체)은 "RPSEAL1:" + base64(nonce‖암호문).
//     Finder·편집기·Git·백업으로 봐도 내용이 보이지 않는다. 서버는 읽을 때 풀고, 권한은 pii.go가 본다.
//   - 막는 것: 같은 Mac 사용자로 도는 에이전트·셸이 파일을 바로 읽기, 위키 폴더를 Git에 올리거나 백업할 때 평문이 나가기.
//   - 못 막는 것: 이 Mac 주인(열쇠를 가진 사람), 같은 OS 사용자 프로세스가 일부러 키체인을 꺼내는 것
//     (1.2.0 ⑨부터 항목을 만든 서버 실행 파일만 묻지 않고 읽는다. security 명령으로 꺼내려 하면 macOS가 사용자에게 묻는다.
//     그래도 이 서버 프로세스를 조종하는 것까지는 못 막는다. 완전한 분리는 별도 OS 사용자가 필요하다).

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const sealMark = "RPSEAL1:"

var (
	sealMu  sync.Mutex
	sealKey []byte
	// sealKeyFile: 키체인이 없을 때 쓰는 열쇠 파일(시험은 여기에 임시 폴더를 넣는다)
	sealKeyFile = func() string { return filepath.Join(curStateDir(), "wiki.key") }
	useKeychain = runtime.GOOS == "darwin" && kcAvailable
)

// kcService: 옛 항목(security가 만든 것). 새 항목은 kcSealService(keychain.go)이고, 옛 것은 옮긴 뒤 지운다.
const kcService, kcAccount = "Railpunch wiki", "railpunch"

// wikiKey: 열쇠를 꺼낸다(없으면 만든다). 한 번 꺼내면 기억한다.
func wikiKey() ([]byte, error) {
	sealMu.Lock()
	defer sealMu.Unlock()
	if sealKey != nil {
		return sealKey, nil
	}
	if useKeychain {
		// 1.2.0 ⑨: Security 프레임워크(keychain.go). 「거부」·「기다리는 중」이면 새 열쇠를 만들지 않는다.
		k, err := kcLoad(kcSealService, kcService, kcAccount, kcSealLabel)
		if err == nil {
			sealKey = k
			return k, nil
		}
		if !errors.Is(err, errKCNotFound) {
			return nil, err
		}
		k = make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			return nil, err
		}
		if err := kcPut(kcSealService, kcAccount, kcSealLabel, k); err != nil {
			kcNote(err)
			return nil, err
		}
		sealKey = k
		return k, nil
	}
	p := sealKeyFile()
	if b, err := os.ReadFile(p); err == nil {
		if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) == 32 {
			sealKey = k
			return k, nil
		}
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(hex.EncodeToString(k)), 0o600); err != nil {
		return nil, err
	}
	sealKey = k
	return k, nil
}

// sealDoc: 문서 전체를 봉인한다. 머리말에서 title·author만 평문으로 남긴다.
func sealDoc(doc, level string) (string, error) {
	k, err := wikiKey()
	if err != nil {
		return "", err
	}
	blk, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(blk)
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, []byte(doc), []byte(sealMark))
	head := "---\n"
	for _, key := range []string{"title", "author"} {
		if v := frontValue(doc, key); v != "" {
			head += key + ": " + v + "\n"
		}
	}
	head += "level: " + level + "\nsealed: true\n---\n"
	return head + "(Railpunch 등급 자료라 암호화되어 있습니다. Railpunch 화면에서 권한이 있는 사람만 볼 수 있습니다.)\n\n" + sealMark + base64.StdEncoding.EncodeToString(ct) + "\n", nil
}

func isSealed(raw string) bool { return strings.Contains(raw, "\n"+sealMark) }

// openDoc: 봉인된 문서면 풀고, 아니면 그대로.
func openDoc(raw string) (string, bool, error) {
	i := strings.Index(raw, "\n"+sealMark)
	if i < 0 {
		return raw, false, nil
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw[i+1+len(sealMark):]))
	if err != nil {
		return "", true, errors.New("등급 노트를 읽지 못했습니다")
	}
	k, err := wikiKey()
	if err != nil {
		return "", true, err
	}
	blk, _ := aes.NewCipher(k)
	gcm, _ := cipher.NewGCM(blk)
	if len(data) < gcm.NonceSize() {
		return "", true, errors.New("등급 노트가 망가졌습니다")
	}
	pt, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], []byte(sealMark))
	if err != nil && sealExtraKeys != nil { // 일꾼 Mac: 주인이 봉인한 사본은 받은 주인 열쇠로(wikisync_key.go)
		for _, xk := range sealExtraKeys() {
			b2, _ := aes.NewCipher(xk)
			g2, _ := cipher.NewGCM(b2)
			if pt, err = g2.Open(nil, data[:g2.NonceSize()], data[g2.NonceSize():], []byte(sealMark)); err == nil {
				break
			}
		}
	}
	if err != nil {
		return "", true, fmt.Errorf("등급 노트를 풀지 못했습니다(열쇠가 다름)")
	}
	return string(pt), true, nil
}

// sealExtraKeys: 이 Mac 열쇠로 못 풀 때 써 볼 열쇠(여러 Mac 일꾼이 받은 주인 열쇠). 짝이 없으면 nil
var sealExtraKeys func() [][]byte

// load·store: 위키 파일을 읽고 쓰는 유일한 길(봉인을 풀고 다시 봉인한다).
func (wk *Wiki) load(p string) (doc string, sealed bool, err error) {
	b, err := wk.tree().read(p)
	if err != nil {
		return "", false, err
	}
	return openDoc(string(b))
}

func (wk *Wiki) store(p, doc string, sealed bool, level string) error {
	out := doc
	if sealed {
		s, err := sealDoc(doc, level)
		if err != nil {
			return err
		}
		out = s
	}
	if err := wk.tree().write(p, []byte(out)); err != nil {
		return err
	}
	wk.touched(p)
	return nil
}

// seal·unseal: 등급을 붙이거나 뗄 때 파일을 바꾼다.
func (wk *Wiki) seal(project, title, level string) error {
	if wk.divert != nil {
		if _, err, ok := wk.divert(&wikiOp{Op: "seal", Project: project, Title: title, Level: level}); ok {
			return err
		}
	}
	return wk.sealNow(project, title, level)
}

func (wk *Wiki) sealNow(project, title, level string) error {
	wk.mu.Lock()
	defer wk.mu.Unlock()
	p := wk.path(project, title)
	doc, _, err := wk.load(p)
	if err != nil {
		return err
	}
	return wk.store(p, doc, true, level)
}

func (wk *Wiki) unseal(project, title string) error {
	if wk.divert != nil {
		if _, err, ok := wk.divert(&wikiOp{Op: "unseal", Project: project, Title: title}); ok {
			return err
		}
	}
	return wk.unsealNow(project, title)
}

func (wk *Wiki) unsealNow(project, title string) error {
	wk.mu.Lock()
	defer wk.mu.Unlock()
	p := wk.path(project, title)
	doc, sealed, err := wk.load(p)
	if err != nil || !sealed {
		return err
	}
	return wk.store(p, doc, false, "")
}
