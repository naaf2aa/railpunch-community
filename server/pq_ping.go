package main

// 규약 2 ② rp-ping 채널 암호(설계 문서 ④).
//
//   - 키: rp-pq1과 같은 IKM·salt, HKDF info만 「railpunch-pq1 ping phone->mac」·「… mac->phone」.
//   - 프레임: 0xE2 · seq(8, BE) · AES-256-GCM · tag. nonce = 0⁴ ‖ seq, AAD = 앞 9바이트.
//   - 채널이 순서 없음·재전송 없음이라, 받는 쪽은 「복호에 성공했고 지금까지 받은 가장 큰 seq보다 큰 것」만 받는다.
//     빠진 seq는 괜찮다. 작거나 같은 seq(되풀이·늦게 온 것)는 버리기만 한다(errPingOld).
//   - 형식·복호 오류는 errPingBad: 끊지 않고 세기만 한다(rtc_proto2.go가 3번이면 ping1을 끈다).

import (
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"sync"
)

const (
	pingFrameTag = 0xE2
	pqInfoPingPM = "railpunch-pq1 ping phone->mac"
	pqInfoPingMP = "railpunch-pq1 ping mac->phone"
)

var (
	errPingOld = errors.New("ping seq가 이미 받은 것보다 작거나 같음")
	errPingBad = errors.New("ping 프레임 형식·복호 오류")
	errPingEnd = errors.New("ping seq가 끝에 닿음")
)

// pingChan: rp-ping 한 연결의 암호 상태. 보내기·받기 모두 잠금 하나로(작은 메시지 몇 개라 충분하다).
type pingChan struct {
	mu      sync.Mutex
	send    cipher.AEAD
	recv    cipher.AEAD
	sendSeq uint64
	recvMax uint64
	got     bool // recvMax가 뜻이 있나(seq 0도 받을 수 있게)
}

func newPingChan(sendKey, recvKey []byte) (*pingChan, error) {
	s, err := gcm(sendKey)
	if err != nil {
		return nil, err
	}
	r, err := gcm(recvKey)
	if err != nil {
		return nil, err
	}
	clear(sendKey)
	clear(recvKey)
	return &pingChan{send: s, recv: r}, nil
}

func (c *pingChan) seal(pt []byte) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sendSeq >= pqMaxSeq {
		return nil, errPingEnd
	}
	head := binary.BigEndian.AppendUint64([]byte{pingFrameTag}, c.sendSeq)
	f := c.send.Seal(head, pqNonce(c.sendSeq), pt, head)
	c.sendSeq++
	return f, nil
}

// open: 받을 것이면 평문, 버릴 것이면 errPingOld·errPingBad. 최대 seq는 복호에 성공한 뒤에만 올린다.
func (c *pingChan) open(f []byte) ([]byte, error) {
	if len(f) < pqHeadLen+16 || f[0] != pingFrameTag {
		return nil, errPingBad
	}
	seq := binary.BigEndian.Uint64(f[1:pqHeadLen])
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.got && seq <= c.recvMax {
		return nil, errPingOld
	}
	if seq >= pqMaxSeq {
		return nil, errPingBad
	}
	pt, err := c.recv.Open(nil, pqNonce(seq), f[pqHeadLen:], f[:pqHeadLen])
	if err != nil {
		return nil, errPingBad
	}
	c.recvMax, c.got = seq, true
	return pt, nil
}
