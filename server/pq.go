package main

// 4.7 ① 데이터 채널 하이브리드 키 교환(rp-pq1). 규약: 설계 문서 v2(2026-12-05 확정).
//
//   - 휴대폰이 offer에 버리는 X25519·ML-KEM-768 공개 키를 싣고(kex.x·kex.k) 기기 열쇠로 T_offer에 서명한다(sig2).
//   - Mac은 캡슐 암호문과 버리는 X25519 공개 키를 answer에 싣고(kex.x·kex.c) Mac 열쇠로 T_answer에 서명한다.
//   - IKM = ss_mlkem ‖ ss_x25519, salt = sha256(T_offer) ‖ sha256(T_answer), HKDF-SHA256으로 방향별 키 두 개.
//   - 프레임: 0xE1 · seq(8, BE) · AES-256-GCM(평문) · tag. nonce = 0⁴ ‖ seq, AAD = 앞 9바이트.
//   - seq는 방향마다 0부터 1씩. 받는 쪽은 정확히 기대한 seq만 받고, 틀리면 연결을 끊는다(채널이 ordered·reliable).
//   - DTLS는 바깥 겹으로 그대로 둔다. 서명(ECDSA P-256)은 바꾸지 않는다(ML-DSA는 9단계).

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/mlkem"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

const (
	pqFrameTag = 0xE1
	pqHeadLen  = 9 // 0xE1 + seq(8)
	pqMaxSeq   = 1 << 32
	pqInfoPM   = "railpunch-pq1 phone->mac"
	pqInfoMP   = "railpunch-pq1 mac->phone"
)

// pqKex: offer·answer JSON의 kex 필드. offer는 X·K, answer는 X·C를 쓴다. 값은 base64 문자열 그대로 서명 문장에 들어간다.
type pqKex struct {
	V int    `json:"v"`
	X string `json:"x"`
	K string `json:"k,omitempty"`
	C string `json:"c,omitempty"`
}

func pqOfferText(ts int64, k *pqKex, sdp string) string {
	return fmt.Sprintf("railpunch-offer2\n%d\n%s\n%s\n%s", ts, k.X, k.K, sdp)
}

func pqAnswerText(offerText string, k *pqKex, sdp string) string {
	oh := sha256.Sum256([]byte(offerText))
	return "railpunch-answer2\n" + base64.StdEncoding.EncodeToString(oh[:]) + "\n" + k.X + "\n" + k.C + "\n" + sdp
}

// pqPending: answer SDP가 나오기 전까지 들고 있는 Mac 쪽 값. finish에서 키를 만들고 공유값을 지운다.
type pqPending struct {
	kex      pqKex // answer에 실을 값(X, C)
	ssK, ssX []byte
}

// pqEncap: 휴대폰 공개 값으로 Mac 쪽 키 교환을 한다. 공유값은 finish 때까지 pqPending이 들고 있다.
func pqEncap(offer *pqKex) (*pqPending, error) {
	if offer == nil || offer.V != 1 {
		return nil, errors.New("모르는 kex 버전")
	}
	px, err := base64.StdEncoding.DecodeString(offer.X)
	if err != nil || len(px) != 32 {
		return nil, errors.New("kex.x가 올바르지 않습니다")
	}
	ekb, err := base64.StdEncoding.DecodeString(offer.K)
	if err != nil || len(ekb) != mlkem.EncapsulationKeySize768 {
		return nil, errors.New("kex.k가 올바르지 않습니다")
	}
	ek, err := mlkem.NewEncapsulationKey768(ekb)
	if err != nil {
		return nil, errors.New("kex.k가 올바르지 않습니다")
	}
	ppub, err := ecdh.X25519().NewPublicKey(px)
	if err != nil {
		return nil, errors.New("kex.x가 올바르지 않습니다")
	}
	mx, err := ecdh.X25519().GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	ssX, err := mx.ECDH(ppub)
	if err != nil || subtle.ConstantTimeCompare(ssX, make([]byte, 32)) == 1 {
		return nil, errors.New("X25519 결과가 올바르지 않습니다")
	}
	ssK, ct := ek.Encapsulate()
	return &pqPending{kex: pqKex{V: 1, X: base64.StdEncoding.EncodeToString(mx.PublicKey().Bytes()), C: base64.StdEncoding.EncodeToString(ct)}, ssK: ssK, ssX: ssX}, nil
}

// finish: 두 서명 문장으로 방향별 키를 만든다(Mac 쪽: 보내기 mac->phone, 받기 phone->mac).
func (p *pqPending) finish(offerText, answerText string) (*pqChan, error) {
	pm, mp, err := pqDerive(p.ssK, p.ssX, offerText, answerText)
	var ppm, pmp []byte
	if err == nil { // 규약 2 ② rp-ping 키(pq_ping.go). 같은 IKM·salt에서 info만 다르다
		ppm, pmp, err = pqDeriveInfo(p.ssK, p.ssX, offerText, answerText, pqInfoPingPM, pqInfoPingMP)
	}
	clear(p.ssK)
	clear(p.ssX)
	if err != nil {
		return nil, err
	}
	pc, err := newPQChan(mp, pm)
	if err != nil {
		return nil, err
	}
	if pc.ping, err = newPingChan(pmp, ppm); err != nil {
		return nil, err
	}
	return pc, nil
}

func pqDerive(ssK, ssX []byte, offerText, answerText string) (pm, mp []byte, err error) {
	return pqDeriveInfo(ssK, ssX, offerText, answerText, pqInfoPM, pqInfoMP)
}

// pqDeriveInfo: IKM = ssK ‖ ssX, salt = sha256(T_offer) ‖ sha256(T_answer), info 두 개로 32바이트 키 두 개.
func pqDeriveInfo(ssK, ssX []byte, offerText, answerText, infoPM, infoMP string) (pm, mp []byte, err error) {
	ikm := append(append(make([]byte, 0, 64), ssK...), ssX...)
	defer clear(ikm)
	oh, ah := sha256.Sum256([]byte(offerText)), sha256.Sum256([]byte(answerText))
	salt := append(oh[:], ah[:]...)
	if pm, err = hkdf.Key(sha256.New, ikm, salt, infoPM, 32); err != nil {
		return nil, nil, err
	}
	if mp, err = hkdf.Key(sha256.New, ikm, salt, infoMP, 32); err != nil {
		return nil, nil, err
	}
	return pm, mp, nil
}

// pqChan: 한 연결의 암호 상태. 보내기·받기는 각각 한 줄로(잠금) 처리해 seq 순서가 보내는 순서와 같게 한다.
type pqChan struct {
	sendMu  sync.Mutex
	send    cipher.AEAD
	sendSeq uint64
	recvMu  sync.Mutex
	recv    cipher.AEAD
	recvSeq uint64
	ping    *pingChan // 규약 2 rp-ping 키(휴대폰 연결만, Mac 사이는 nil)
}

func newPQChan(sendKey, recvKey []byte) (*pqChan, error) {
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
	return &pqChan{send: s, recv: r}, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func pqNonce(seq uint64) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[4:], seq)
	return n
}

var errPQSeqExhausted = errors.New("pq seq가 끝에 닿았습니다(다시 붙어야 함)")

// sealLocked: 다음 seq로 프레임을 만든다. sendMu를 잡은 채로 부르고, 만든 프레임을 같은 잠금 안에서 보낸다.
func (c *pqChan) sealLocked(pt []byte) ([]byte, error) {
	if c.sendSeq >= pqMaxSeq {
		return nil, errPQSeqExhausted
	}
	head := binary.BigEndian.AppendUint64([]byte{pqFrameTag}, c.sendSeq)
	f := c.send.Seal(head, pqNonce(c.sendSeq), pt, head)
	c.sendSeq++
	return f, nil
}

// open: 받은 프레임을 연다. 형식·seq·복호 중 하나라도 틀리면 오류(연결을 끊을 이유)를 돌려준다.
// 첫 프레임이 열렸는지(first)도 알려 준다(고정 pq를 거는 때).
func (c *pqChan) open(f []byte) (pt []byte, first bool, err error) {
	c.recvMu.Lock()
	defer c.recvMu.Unlock()
	if len(f) < pqHeadLen+16 || f[0] != pqFrameTag {
		return nil, false, errors.New("pq 평문 프레임 거절")
	}
	seq := binary.BigEndian.Uint64(f[1:pqHeadLen])
	if seq != c.recvSeq {
		return nil, false, fmt.Errorf("pq seq 어긋남(기대 %d, 받음 %d)", c.recvSeq, seq)
	}
	pt, err = c.recv.Open(nil, pqNonce(seq), f[pqHeadLen:], f[:pqHeadLen])
	if err != nil {
		if seq == 0 {
			return nil, false, errors.New("pq 첫 프레임 복호 실패")
		}
		return nil, false, fmt.Errorf("pq 복호 실패(seq %d)", seq)
	}
	c.recvSeq++
	if c.recvSeq >= pqMaxSeq {
		return nil, false, errPQSeqExhausted
	}
	return pt, seq == 0, nil
}
