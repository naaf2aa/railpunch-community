package main

// 1.3.0 ③ 관문: 6자리 PIN. scrypt 해시만 저장한다. 비교는 상수 시간, 계산은 한 번에 하나(gate.pinMu).

import (
	"crypto/rand"
	"crypto/subtle"
	"time"

	"golang.org/x/crypto/scrypt"
)

const gatePINMaxFails = 5

// gatePINCost: 새로 만드는 PIN의 scrypt 값(약 32MB·수십 ms). 시험만 낮춘다. 저장된 PIN은 자기 값으로 검사한다.
var gatePINCost = struct{ N, R, P int }{1 << 15, 8, 1}

func gatePINValid(pin string) bool {
	if len(pin) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		if pin[i] < '0' || pin[i] > '9' {
			return false
		}
	}
	return true
}

func gatePINHash(pin string, now time.Time) (*gatePIN, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	c := gatePINCost
	h, err := scrypt.Key([]byte(pin), salt, c.N, c.R, c.P, 32)
	if err != nil {
		return nil, err
	}
	return &gatePIN{Salt: b64uEnc(salt), Hash: b64uEnc(h), N: c.N, R: c.R, P: c.P, Set: now}, nil
}

// gatePINCheck: 저장된 값으로 계산해 비교한다. 값이 망가졌으면 틀린 것으로 본다.
func gatePINCheck(p *gatePIN, pin string) bool {
	if p == nil || !gatePINValid(pin) || p.N < 2 || p.N > 1<<20 || p.R < 1 || p.R > 32 || p.P < 1 || p.P > 4 {
		return false
	}
	salt, err := b64u(p.Salt)
	if err != nil {
		return false
	}
	want, err := b64u(p.Hash)
	if err != nil || len(want) != 32 {
		return false
	}
	got, err := scrypt.Key([]byte(pin), salt, p.N, p.R, p.P, 32)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
