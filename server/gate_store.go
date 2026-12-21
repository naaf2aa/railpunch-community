package main

// 1.3.0 ③ 관문: ~/.hatch/gate.json(0600). 기기마다 패스키·PIN 해시·틀린 횟수·잠금을 둔다.
// 쓰기는 임시 파일 → fsync → 바꿔 끼우기 → 폴더 fsync(PIN 틀린 횟수가 꺼짐에도 남게).
// 읽기에 실패하면(깨진 파일) 관문 전체를 「꺼짐」으로 둔다(fail-closed). 지우거나 고치는 것은 Mac에서.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type gateCred struct {
	ID       string    `json:"id"`   // credential id, base64url
	RPID     string    `json:"rpId"` // 등록한 RP(railpun.ch, 시험 worker면 그 host)
	Alg      int       `json:"alg"`  // -7 ES256 | -8 EdDSA
	Pub      string    `json:"pub"`  // base64url: ES256 비압축 점 65B, EdDSA 32B
	Count    uint32    `json:"count"`
	BE       bool      `json:"be,omitempty"` // 백업 가능(iCloud 키체인 등)
	BS       bool      `json:"bs,omitempty"` // 지금 백업됨
	Cloned   bool      `json:"cloned,omitempty"`
	AAGUID   string    `json:"aaguid,omitempty"` // 등록한 인증기 종류(어느 비밀번호 관리자인지 가리는 데, 1.3.1 w10 재실패 조사)
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
}

type gatePIN struct {
	Salt string    `json:"salt"` // base64url 16B
	Hash string    `json:"hash"` // base64url 32B
	N    int       `json:"n"`
	R    int       `json:"r"`
	P    int       `json:"p"`
	Set  time.Time `json:"set"`
}

type gateDev struct {
	User     string     `json:"user"` // 1.3.0 처음 판의 기기별 WebAuthn user.id(이제 등록에는 gateFile.User를 쓴다. 옛 값을 이어받을 때만 읽음)
	Creds    []gateCred `json:"creds,omitempty"`
	PIN      *gatePIN   `json:"pin,omitempty"`
	NoPIN    bool       `json:"noPin,omitempty"` // PIN 대안 끔(휴대폰에서 켤 수 있고 끄기(다시 허용)는 Mac만)
	Fails    int        `json:"fails,omitempty"` // PIN 틀린 횟수(맞으면 0)
	Locked   bool       `json:"locked,omitempty"`
	LockedAt time.Time  `json:"lockedAt,omitzero"`
}

// lockedNow: 잠겼나. 다섯 번째 비교 도중 꺼져 Fails=5·Locked=false가 남아도 잠금으로 본다(감사 R-17 ①).
func (d *gateDev) lockedNow() bool {
	return d != nil && (d.Locked || d.Fails >= gatePINMaxFails)
}

// usable: 관문을 열 수단이 하나라도 있나.
func (d *gateDev) usable() bool {
	return d != nil && (len(d.Creds) > 0 || (d.PIN != nil && !d.NoPIN))
}

type gateFile struct {
	V       int                 `json:"v"`
	Devices map[string]*gateDev `json:"devices"`
	// Weakened: Mac에서 관문을 마지막으로 지우거나 약하게 한 때(패스키·PIN 지우기, noPin, 잊기, 초기화).
	// 주 토큰으로 등록을 지워 ⑦의 10분 기다림 길을 여는 것을 막는 데 쓴다(⑥ 감사, gateWeakenedAt)
	Weakened time.Time `json:"weakened,omitzero"`
	// Ever: 이 Mac에서 휴대폰 관문 등록이 처음 성공한 때. 지워도 남는다(⑦: 한 번이라도 있었으면 10분 길을 열지 않는 근거, 감사 검토)
	Ever time.Time `json:"ever,omitzero"`
	// User: 이 Mac의 WebAuthn user.id(base64url 16B). Mac 하나에 사람 하나(개인용 Only)라 모든 기기 등록에 같은 값을 쓴다.
	// 같은 rpId·user.id면 키체인이 새 항목을 만들지 않고 바꿔 끼운다(w10 패스키 중복, 12/12). 검증은 자격 id·공개키로 해서 바꿔도 옛 패스키는 그대로 통한다.
	// 초기화해도 남긴다(다시 등록하면 키체인의 옛 항목을 바꿔 끼우게).
	User string `json:"user,omitempty"`
}

var errGateStore = errors.New("관문 파일을 읽지 못했습니다(Mac에서 확인)")

func loadGateFile(path string) (gateFile, error) {
	st := gateFile{V: 1, Devices: map[string]*gateDev{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, errGateStore
	}
	if json.Unmarshal(b, &st) != nil || st.V != 1 {
		return gateFile{V: 1, Devices: map[string]*gateDev{}}, errGateStore
	}
	if st.Devices == nil {
		st.Devices = map[string]*gateDev{}
	}
	for id, d := range st.Devices {
		if d == nil {
			delete(st.Devices, id)
			continue
		}
		if d.Fails >= gatePINMaxFails && !d.Locked {
			d.Locked = true // 비교 도중 꺼진 다섯 번째: 잠금으로 바로잡는다(다음 저장 때 남음)
		}
		if st.Ever.IsZero() && (len(d.Creds) > 0 || d.PIN != nil) {
			st.Ever = time.Now() // Ever가 생기기 전 파일: 등록이 있으면 있었던 것으로(다음 저장 때 남음)
		}
	}
	if fi, err := os.Stat(path); err == nil && fi.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(path, 0o600) // 넓은 권한이면 좁힌다
	}
	return st, nil
}

// gateWriteFile: 꺼져도 반쪽 파일이 남지 않고, 돌아온 뒤에도 쓴 내용이 남게(fsync) 쓴다.
// 임시 파일은 매번 새 이름(CreateTemp, 0600)이라 남은 옛 임시 파일의 권한을 물려받지 않는다(감사 R-17 ④).
func gateWriteFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".gate-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if err = f.Chmod(0o600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		_ = d.Sync() // Windows에서는 실패할 수 있다(무시)
		_ = d.Close()
	}
	return nil
}
