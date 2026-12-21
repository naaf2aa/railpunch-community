package main

// SSH Mac 키(1.3.0 ①): Mac마다 ed25519 하나. 개인 키(씨앗 32바이트)는 키체인에만 둔다.
//   - 키체인 서비스 「Railpunch ssh key」, 계정 「ed25519」. Security 프레임워크로 쓰므로 만든 실행 파일(서버와 hold-ssh는 같은
//     실행 파일)만 묻지 않고 읽는다(keychain_darwin.go).
//   - 공개 정보(공개 키·만든 날·Mac 이름)는 <상태 폴더>/ssh/key.json(0600). 개인 키는 파일에 없다.
//   - authorized_keys 줄은 제한 옵션을 붙여 낸다: no-agent-forwarding,no-port-forwarding,no-X11-forwarding.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	kcSSHService = "Railpunch ssh key"
	kcSSHAccount = "ed25519"
	kcSSHLabel   = "Railpunch SSH 키"
	sshKeyOpts   = "no-agent-forwarding,no-port-forwarding,no-X11-forwarding"
)

var (
	sshKeyMu        sync.Mutex
	errSSHKeyNone   = errors.New("Railpunch SSH 키가 아직 없습니다. Mac 화면의 SSH 키에서 만드세요")
	sshHostnameFn   = os.Hostname
	sshNow          = time.Now
	nonNameRe       = regexp.MustCompile(`[^A-Za-z0-9-]+`)
	sshKeyComment   = func(mac, day string) string { return "railpunch@" + mac + "-" + day }
	errSSHKeyBadLen = errors.New("키체인의 Railpunch SSH 키 길이가 맞지 않습니다")
)

// sshKeyInfo: Mac 화면에 보이는 공개 정보.
type sshKeyInfo struct {
	Public  string `json:"public"`  // ssh-ed25519 AAAA…
	Created string `json:"created"` // YYYYMMDD
	Mac     string `json:"mac"`
}

func (k sshKeyInfo) comment() string { return sshKeyComment(k.Mac, k.Created) }

// line: authorized_keys에 넣을 줄(제한 옵션 포함).
func (k sshKeyInfo) line() string { return sshKeyOpts + " " + k.Public + " " + k.comment() }

func sshKeyInfoPath(state string) string { return filepath.Join(sshDir(state), "key.json") }

// sshMacName: 호스트 이름에서 .local을 떼고 영숫자·-만.
func sshMacName() string {
	h, _ := sshHostnameFn()
	h = strings.TrimSuffix(strings.TrimSuffix(h, "."), ".local")
	if i := strings.IndexByte(h, '.'); i > 0 {
		h = h[:i]
	}
	h = strings.Trim(nonNameRe.ReplaceAllString(h, "-"), "-")
	if h == "" {
		return "mac"
	}
	if len(h) > 40 {
		h = h[:40]
	}
	return h
}

func loadSSHKeyInfo(state string) (sshKeyInfo, bool) {
	b, err := os.ReadFile(sshKeyInfoPath(state))
	if err != nil {
		return sshKeyInfo{}, false
	}
	var k sshKeyInfo
	if json.Unmarshal(b, &k) != nil || k.Public == "" {
		return sshKeyInfo{}, false
	}
	return k, true
}

func saveSSHKeyInfo(state string, k sshKeyInfo) error {
	if err := os.MkdirAll(sshDir(state), 0o700); err != nil {
		return err
	}
	_ = os.Chmod(sshDir(state), 0o700)
	b, _ := json.MarshalIndent(k, "", "  ")
	return writeFile0600(sshKeyInfoPath(state), b)
}

// sshMacSigner: 키체인 씨앗으로 서명자. 보관 프로세스가 부른다(없으면 만들지 않는다).
func sshMacSigner() (ssh.Signer, error) {
	seed, err := kcGet(kcSSHService, kcSSHAccount)
	if errors.Is(err, errKCNotFound) {
		return nil, errSSHKeyNone
	}
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, errSSHKeyBadLen
	}
	return ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(seed))
}

// sshEnsureKey: 키가 없으면 만든다. 키체인이 거부·대기·없음이면 만들지 않고 오류(그때는 ssh-agent 원격지만 쓸 수 있다).
// 공개 정보 파일이 지워졌거나 키와 다르면 키체인 키로 다시 적는다(만든 날은 오늘).
func sshEnsureKey(state string) (sshKeyInfo, error) {
	sshKeyMu.Lock()
	defer sshKeyMu.Unlock()
	s, err := sshMacSigner()
	if errors.Is(err, errSSHKeyNone) {
		return sshNewKeyLocked(state)
	}
	if err != nil {
		return sshKeyInfo{}, err
	}
	pub := sshPubString(s.PublicKey())
	if k, ok := loadSSHKeyInfo(state); ok && k.Public == pub {
		return k, nil
	}
	k := sshKeyInfo{Public: pub, Created: sshNow().Format("20060102"), Mac: sshMacName()}
	return k, saveSSHKeyInfo(state, k)
}

// sshRegenKey: 새 키로 갈아 끼운다. 옛 정보(있으면)를 함께 돌려줘 화면이 「옛 줄 지우기」를 안내하게 한다.
func sshRegenKey(state string) (sshKeyInfo, *sshKeyInfo, error) {
	sshKeyMu.Lock()
	defer sshKeyMu.Unlock()
	var old *sshKeyInfo
	if k, ok := loadSSHKeyInfo(state); ok {
		old = &k
	}
	k, err := sshNewKeyLocked(state)
	return k, old, err
}

func sshNewKeyLocked(state string) (sshKeyInfo, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return sshKeyInfo{}, err
	}
	if err := kcPut(kcSSHService, kcSSHAccount, kcSSHLabel, seed); err != nil {
		return sshKeyInfo{}, err
	}
	// 다시 읽어 같은지 본다(쓰기는 됐는데 읽기가 막히면 접속 때 알게 되는 것을 미리)
	got, err := kcGet(kcSSHService, kcSSHAccount)
	if err != nil {
		return sshKeyInfo{}, err
	}
	if string(got) != string(seed) {
		return sshKeyInfo{}, errors.New("키체인에 쓴 Railpunch SSH 키를 다시 읽지 못했습니다")
	}
	s, err := ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(seed))
	if err != nil {
		return sshKeyInfo{}, err
	}
	k := sshKeyInfo{Public: sshPubString(s.PublicKey()), Created: sshNow().Format("20060102"), Mac: sshMacName()}
	return k, saveSSHKeyInfo(state, k)
}

func sshPubString(k ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}
