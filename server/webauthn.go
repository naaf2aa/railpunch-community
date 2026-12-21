package main

// 1.3.0 ③ 관문: WebAuthn 등록(create)·검증(get)을 Mac 서버가 직접 한다. 설계 문서.
//
//   - clientDataJSON: type, challenge(정확히 같음), origin(그 RP의 허용 목록), crossOrigin 아님, topOrigin 없음.
//   - authenticatorData: rpIdHash == sha256(rpId), UP·UV 깃발 둘 다(userVerification required), 등록이면 AT.
//   - 공개 키는 COSE ES256(-7, P-256)과 EdDSA(-8, Ed25519)만. attestation은 none을 요청하고 증명서는 보지 않는다.
//   - 서명 대상 = authData ‖ sha256(clientDataJSON). ES256은 DER, EdDSA는 64바이트 그대로.
//   - 카운터: 둘 다 0이면 통과(iCloud 패스키). 그 밖에 새 값 ≤ 저장 값이면 되감김으로 거부.

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
)

const (
	waFlagUP = 0x01
	waFlagUV = 0x04
	waFlagBE = 0x08
	waFlagBS = 0x10
	waFlagAT = 0x40
	waFlagED = 0x80

	coseES256 = -7
	coseEdDSA = -8

	waMaxClientData = 4 << 10
	waMaxAuthData   = 4 << 10
	waMaxAttObj     = 16 << 10
	waMaxCredID     = 1023
)

var (
	errWAClientData = errors.New("clientDataJSON이 맞지 않습니다")
	errWAOrigin     = errors.New("origin이 허용 목록에 없습니다")
	errWAChallenge  = errors.New("도전값이 맞지 않습니다")
	errWARPID       = errors.New("rpIdHash가 맞지 않습니다")
	errWAUP         = errors.New("사용자 확인(UP) 깃발이 없습니다")
	errWAUV         = errors.New("사용자 인증(UV) 깃발이 없습니다")
	errWAAuthData   = errors.New("authenticatorData 형식이 올바르지 않습니다")
	errWAKey        = errors.New("받지 않는 공개 키 형식입니다(ES256·EdDSA만)")
	errWASig        = errors.New("서명이 맞지 않습니다")
	errWACounter    = errors.New("서명 카운터가 되감겼습니다(복제 의심)")
)

// b64u: WebAuthn 값은 base64url(패딩 없음). 휴대폰 쪽이 패딩을 붙여 보내도 받는다.
func b64u(s string) ([]byte, error) {
	for len(s) > 0 && s[len(s)-1] == '=' {
		s = s[:len(s)-1]
	}
	return base64.RawURLEncoding.DecodeString(s)
}

func b64uEnc(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

type waClientData struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
	TopOrigin   string `json:"topOrigin"`
}

// waCheckClientData: type·challenge·origin을 본다.
func waCheckClientData(raw []byte, typ string, challenge []byte, origins []string) error {
	if len(raw) == 0 || len(raw) > waMaxClientData {
		return errWAClientData
	}
	var cd waClientData
	if json.Unmarshal(raw, &cd) != nil || cd.Type != typ {
		return errWAClientData
	}
	if cd.CrossOrigin || cd.TopOrigin != "" {
		return errWAOrigin
	}
	if !slices.Contains(origins, cd.Origin) {
		return errWAOrigin
	}
	got, err := b64u(cd.Challenge)
	if err != nil || len(challenge) == 0 || subtle.ConstantTimeCompare(got, challenge) != 1 {
		return errWAChallenge
	}
	return nil
}

type waAuthData struct {
	flags  byte
	count  uint32
	credID []byte   // 등록(AT)일 때만
	aaguid [16]byte // 등록(AT)일 때만: 인증기 종류(비밀번호 관리자마다 다름, 모두 0일 수 있음)
	cose   map[any]any
}

// waParseAuthData: rpIdHash·UP·UV를 검사하고 나머지를 푼다. wantAT면 자격 데이터가 있어야 한다.
func waParseAuthData(ad []byte, rpID string, wantAT bool) (*waAuthData, error) {
	if len(ad) < 37 || len(ad) > waMaxAuthData {
		return nil, errWAAuthData
	}
	want := sha256.Sum256([]byte(rpID))
	if subtle.ConstantTimeCompare(ad[:32], want[:]) != 1 {
		return nil, errWARPID
	}
	out := &waAuthData{flags: ad[32], count: binary.BigEndian.Uint32(ad[33:37])}
	if out.flags&waFlagUP == 0 {
		return nil, errWAUP
	}
	if out.flags&waFlagUV == 0 {
		return nil, errWAUV
	}
	rest := ad[37:]
	hasAT := out.flags&waFlagAT != 0
	if hasAT != wantAT {
		return nil, errWAAuthData
	}
	if hasAT {
		if len(rest) < 18 {
			return nil, errWAAuthData
		}
		n := int(binary.BigEndian.Uint16(rest[16:18])) // 앞 16바이트는 AAGUID
		copy(out.aaguid[:], rest[:16])
		rest = rest[18:]
		if n == 0 || n > waMaxCredID || len(rest) < n {
			return nil, errWAAuthData
		}
		out.credID = append([]byte(nil), rest[:n]...)
		rest = rest[n:]
		v, r2, err := cborDecode(rest)
		if err != nil {
			return nil, errWAAuthData
		}
		m, ok := v.(map[any]any)
		if !ok {
			return nil, errWAKey
		}
		out.cose, rest = m, r2
	}
	if out.flags&waFlagED != 0 {
		v, r2, err := cborDecode(rest)
		if err != nil {
			return nil, errWAAuthData
		}
		if _, ok := v.(map[any]any); !ok {
			return nil, errWAAuthData
		}
		rest = r2
	}
	if len(rest) != 0 {
		return nil, errWAAuthData
	}
	return out, nil
}

// waCOSEKey: COSE 키를 (alg, 저장할 공개 키 바이트)로. ES256은 비압축 점 65B(곡선 위인지 검사), EdDSA는 32B.
func waCOSEKey(m map[any]any) (int, []byte, error) {
	kty, _ := m[int64(1)].(int64)
	alg, _ := m[int64(3)].(int64)
	crv, _ := m[int64(-1)].(int64)
	x, _ := m[int64(-2)].([]byte)
	switch {
	case alg == coseES256 && kty == 2 && crv == 1:
		y, _ := m[int64(-3)].([]byte)
		if len(x) != 32 || len(y) != 32 {
			return 0, nil, errWAKey
		}
		pt := append(append([]byte{4}, x...), y...)
		if _, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), pt); err != nil {
			return 0, nil, errWAKey
		}
		return coseES256, pt, nil
	case alg == coseEdDSA && kty == 1 && crv == 6:
		if len(x) != ed25519.PublicKeySize {
			return 0, nil, errWAKey
		}
		return coseEdDSA, append([]byte(nil), x...), nil
	}
	return 0, nil, errWAKey
}

// waVerifySig: 저장한 공개 키로 authData ‖ sha256(clientDataJSON) 서명을 검사한다.
func waVerifySig(alg int, pub, authData, clientData, sig []byte) error {
	ch := sha256.Sum256(clientData)
	msg := append(append(make([]byte, 0, len(authData)+32), authData...), ch[:]...)
	switch alg {
	case coseES256:
		k, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), pub)
		if err != nil {
			return errWAKey
		}
		h := sha256.Sum256(msg)
		if !ecdsa.VerifyASN1(k, h[:], sig) {
			return errWASig
		}
		return nil
	case coseEdDSA:
		if len(pub) != ed25519.PublicKeySize || !ed25519.Verify(ed25519.PublicKey(pub), msg, sig) {
			return errWASig
		}
		return nil
	}
	return errWAKey
}

// waCounterOK: 둘 다 0이면 통과(카운터를 쓰지 않는 인증기), 아니면 새 값이 커야 한다.
func waCounterOK(stored, got uint32) bool {
	if stored == 0 && got == 0 {
		return true
	}
	return got > stored
}

// waRegistration: 등록 결과(검사를 마친 값).
type waRegistration struct {
	credID []byte
	alg    int
	pub    []byte
	count  uint32
	flags  byte
	aaguid [16]byte
}

// waAAGUID: 16바이트 AAGUID를 8-4-4-4-12 모양 글로(로그·기록용).
func waAAGUID(b [16]byte) string {
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// waVerifyCreate: navigator.credentials.create 응답을 검사한다.
func waVerifyCreate(attObj, clientData, challenge []byte, rpID string, origins []string) (*waRegistration, error) {
	if err := waCheckClientData(clientData, "webauthn.create", challenge, origins); err != nil {
		return nil, err
	}
	if len(attObj) == 0 || len(attObj) > waMaxAttObj {
		return nil, errWAAuthData
	}
	v, err := cborDecodeAll(attObj)
	if err != nil {
		return nil, errWAAuthData
	}
	m, ok := v.(map[any]any)
	if !ok {
		return nil, errWAAuthData
	}
	if _, ok := m["fmt"].(string); !ok {
		return nil, errWAAuthData
	}
	ad, ok := m["authData"].([]byte)
	if !ok {
		return nil, errWAAuthData
	}
	pa, err := waParseAuthData(ad, rpID, true)
	if err != nil {
		return nil, err
	}
	alg, pub, err := waCOSEKey(pa.cose)
	if err != nil {
		return nil, err
	}
	return &waRegistration{credID: pa.credID, alg: alg, pub: pub, count: pa.count, flags: pa.flags, aaguid: pa.aaguid}, nil
}

// waVerifyGet: navigator.credentials.get 응답을 검사하고 새 카운터·깃발을 돌려준다(카운터 비교는 부르는 쪽).
func waVerifyGet(alg int, pub, authData, clientData, sig, challenge []byte, rpID string, origins []string) (uint32, byte, error) {
	if err := waCheckClientData(clientData, "webauthn.get", challenge, origins); err != nil {
		return 0, 0, err
	}
	pa, err := waParseAuthData(authData, rpID, false)
	if err != nil {
		return 0, 0, err
	}
	if err := waVerifySig(alg, pub, authData, clientData, sig); err != nil {
		return 0, 0, err
	}
	return pa.count, pa.flags, nil
}
