package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"testing"
)

// ---------- 시험용 CBOR 쓰기·가짜 인증기 ----------

func cHead(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{major<<5 | byte(n)}
	case n < 1<<8:
		return []byte{major<<5 | 24, byte(n)}
	case n < 1<<16:
		return []byte{major<<5 | 25, byte(n >> 8), byte(n)}
	}
	return binary.BigEndian.AppendUint32([]byte{major<<5 | 26}, uint32(n))
}
func cInt(v int64) []byte {
	if v >= 0 {
		return cHead(0, uint64(v))
	}
	return cHead(1, uint64(-1-v))
}
func cBytes(b []byte) []byte { return append(cHead(2, uint64(len(b))), b...) }
func cText(s string) []byte  { return append(cHead(3, uint64(len(s))), s...) }
func cMap(kv ...[]byte) []byte {
	out := cHead(5, uint64(len(kv)/2))
	for _, b := range kv {
		out = append(out, b...)
	}
	return out
}

type fakeKey struct {
	alg    int
	ec     *ecdsa.PrivateKey
	ed     ed25519.PrivateKey
	id     []byte
	count  uint32
	aaguid [16]byte
}

func newFakeKey(t testing.TB, alg int) *fakeKey {
	t.Helper()
	k := &fakeKey{alg: alg, id: make([]byte, 16)}
	_, _ = rand.Read(k.id)
	var err error
	switch alg {
	case coseES256:
		k.ec, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case coseEdDSA:
		_, k.ed, err = ed25519.GenerateKey(rand.Reader)
	}
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (k *fakeKey) cose() []byte {
	if k.alg == coseES256 {
		b, _ := k.ec.PublicKey.Bytes()
		return cMap(cInt(1), cInt(2), cInt(3), cInt(-7), cInt(-1), cInt(1), cInt(-2), cBytes(b[1:33]), cInt(-3), cBytes(b[33:]))
	}
	return cMap(cInt(1), cInt(1), cInt(3), cInt(-8), cInt(-1), cInt(6), cInt(-2), cBytes(k.ed.Public().(ed25519.PublicKey)))
}

func fakeAuthData(rpID string, flags byte, count uint32, tail []byte) []byte {
	h := sha256.Sum256([]byte(rpID))
	out := append(h[:], flags)
	out = binary.BigEndian.AppendUint32(out, count)
	return append(out, tail...)
}

func (k *fakeKey) attested() []byte {
	out := append([]byte(nil), k.aaguid[:]...) // AAGUID
	out = binary.BigEndian.AppendUint16(out, uint16(len(k.id)))
	out = append(out, k.id...)
	return append(out, k.cose()...)
}

func (k *fakeKey) attObj(rpID string, flags byte) []byte {
	ad := fakeAuthData(rpID, flags, k.count, k.attested())
	return cMap(cText("fmt"), cText("none"), cText("attStmt"), cMap(), cText("authData"), cBytes(ad))
}

func fakeClientData(typ string, chal []byte, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": b64uEnc(chal), "origin": origin, "crossOrigin": false})
	return b
}

func (k *fakeKey) sign(ad, cd []byte) []byte {
	ch := sha256.Sum256(cd)
	msg := append(append([]byte(nil), ad...), ch[:]...)
	if k.alg == coseEdDSA {
		return ed25519.Sign(k.ed, msg)
	}
	h := sha256.Sum256(msg)
	s, _ := ecdsa.SignASN1(rand.Reader, k.ec, h[:])
	return s
}

func (k *fakeKey) pub() []byte {
	if k.alg == coseEdDSA {
		return k.ed.Public().(ed25519.PublicKey)
	}
	b, _ := k.ec.PublicKey.Bytes()
	return b
}

const fUPUV = waFlagUP | waFlagUV

// ---------- 등록 ----------

func TestWACreateOK(t *testing.T) {
	for _, alg := range []int{coseES256, coseEdDSA} {
		k := newFakeKey(t, alg)
		chal := []byte("create-challenge-32-bytes-......")
		reg, err := waVerifyCreate(k.attObj(gateRPID, fUPUV|waFlagAT), fakeClientData("webauthn.create", chal, appOrigin), chal, gateRPID, gateOrigins)
		if err != nil {
			t.Fatalf("alg %d: %v", alg, err)
		}
		if reg.alg != alg || !bytes.Equal(reg.credID, k.id) || !bytes.Equal(reg.pub, k.pub()) {
			t.Fatalf("alg %d: 등록 값이 다름", alg)
		}
	}
}

func TestWACreateRejects(t *testing.T) {
	k := newFakeKey(t, coseES256)
	chal := []byte("c1")
	cd := fakeClientData("webauthn.create", chal, appOrigin)
	cases := []struct {
		name string
		att  []byte
		cd   []byte
		want error
	}{
		{"UV 없음", k.attObj(gateRPID, waFlagUP|waFlagAT), cd, errWAUV},
		{"UP 없음", k.attObj(gateRPID, waFlagUV|waFlagAT), cd, errWAUP},
		{"rpIdHash 틀림", k.attObj("evil.example", fUPUV|waFlagAT), cd, errWARPID},
		{"AT 없음", k.attObj(gateRPID, fUPUV), cd, errWAAuthData},
		{"type 틀림", k.attObj(gateRPID, fUPUV|waFlagAT), fakeClientData("webauthn.get", chal, appOrigin), errWAClientData},
		{"origin 틀림", k.attObj(gateRPID, fUPUV|waFlagAT), fakeClientData("webauthn.create", chal, "https://evil.railpun.ch"), errWAOrigin},
		{"도전값 틀림", k.attObj(gateRPID, fUPUV|waFlagAT), fakeClientData("webauthn.create", []byte("c2"), appOrigin), errWAChallenge},
	}
	for _, c := range cases {
		if _, err := waVerifyCreate(c.att, c.cd, chal, gateRPID, gateOrigins); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, 기대 %v", c.name, err, c.want)
		}
	}
	// RS256(-257) 같은 다른 알고리즘은 받지 않는다
	rs := cMap(cInt(1), cInt(3), cInt(3), cInt(-257), cInt(-1), cBytes(make([]byte, 256)), cInt(-2), cBytes([]byte{1, 0, 1}))
	tail := append(binary.BigEndian.AppendUint16(make([]byte, 16), 4), 1, 2, 3, 4)
	att := cMap(cText("fmt"), cText("none"), cText("attStmt"), cMap(), cText("authData"), cBytes(fakeAuthData(gateRPID, fUPUV|waFlagAT, 0, append(tail, rs...))))
	if _, err := waVerifyCreate(att, cd, chal, gateRPID, gateOrigins); !errors.Is(err, errWAKey) {
		t.Errorf("RS256: %v", err)
	}
	// 곡선 위에 없는 점
	bad := cMap(cInt(1), cInt(2), cInt(3), cInt(-7), cInt(-1), cInt(1), cInt(-2), cBytes(bytes.Repeat([]byte{1}, 32)), cInt(-3), cBytes(bytes.Repeat([]byte{2}, 32)))
	att = cMap(cText("fmt"), cText("none"), cText("attStmt"), cMap(), cText("authData"), cBytes(fakeAuthData(gateRPID, fUPUV|waFlagAT, 0, append(append([]byte(nil), tail...), bad...))))
	if _, err := waVerifyCreate(att, cd, chal, gateRPID, gateOrigins); !errors.Is(err, errWAKey) {
		t.Errorf("곡선 밖 점: %v", err)
	}
}

// ---------- 검증 ----------

func TestWAGet(t *testing.T) {
	for _, alg := range []int{coseES256, coseEdDSA} {
		k := newFakeKey(t, alg)
		chal := []byte("get-challenge")
		ok := func(flags byte, rp, typ, origin string, c []byte) (uint32, error) {
			ad := fakeAuthData(rp, flags, 7, nil)
			cd := fakeClientData(typ, c, origin)
			n, _, err := waVerifyGet(alg, k.pub(), ad, cd, k.sign(ad, cd), chal, gateRPID, gateOrigins)
			return n, err
		}
		if n, err := ok(fUPUV, gateRPID, "webauthn.get", appOrigin, chal); err != nil || n != 7 {
			t.Fatalf("alg %d 정상: %v %d", alg, err, n)
		}
		if _, err := ok(fUPUV, gateRPID, "webauthn.get", "https://railpun.ch", chal); err != nil {
			t.Fatalf("railpun.ch origin: %v", err)
		}
		checks := []struct {
			name            string
			flags           byte
			rp, typ, origin string
			c               []byte
			want            error
		}{
			{"UV 없음", waFlagUP, gateRPID, "webauthn.get", appOrigin, chal, errWAUV},
			{"UP 없음", waFlagUV, gateRPID, "webauthn.get", appOrigin, chal, errWAUP},
			{"rpIdHash 틀림", fUPUV, "app.railpun.ch", "webauthn.get", appOrigin, chal, errWARPID},
			{"http origin", fUPUV, gateRPID, "webauthn.get", "http://app.railpun.ch", chal, errWAOrigin},
			{"다른 host", fUPUV, gateRPID, "webauthn.get", "https://evil.example", chal, errWAOrigin},
			{"시험 worker(보통 빌드)", fUPUV, gateRPID, "webauthn.get", "https://t1.railpunch-edge.workers.dev", chal, errWAOrigin},
			{"type create", fUPUV, gateRPID, "webauthn.create", appOrigin, chal, errWAClientData},
			{"도전값 틀림", fUPUV, gateRPID, "webauthn.get", appOrigin, []byte("other"), errWAChallenge},
			{"AT 깃발이 붙음", fUPUV | waFlagAT, gateRPID, "webauthn.get", appOrigin, chal, errWAAuthData},
		}
		for _, c := range checks {
			if _, err := ok(c.flags, c.rp, c.typ, c.origin, c.c); !errors.Is(err, c.want) {
				t.Errorf("alg %d %s: %v, 기대 %v", alg, c.name, err, c.want)
			}
		}
		// 서명 1비트 바꿈
		ad := fakeAuthData(gateRPID, fUPUV, 1, nil)
		cd := fakeClientData("webauthn.get", chal, appOrigin)
		sig := k.sign(ad, cd)
		sig[len(sig)-1] ^= 1
		if _, _, err := waVerifyGet(alg, k.pub(), ad, cd, sig, chal, gateRPID, gateOrigins); err == nil {
			t.Errorf("alg %d: 바뀐 서명을 받음", alg)
		}
		// 서명한 뒤 authData를 바꿈(카운터)
		sig = k.sign(ad, cd)
		ad2 := fakeAuthData(gateRPID, fUPUV, 99, nil)
		if _, _, err := waVerifyGet(alg, k.pub(), ad2, cd, sig, chal, gateRPID, gateOrigins); !errors.Is(err, errWASig) {
			t.Errorf("alg %d: 바뀐 authData: %v", alg, err)
		}
		// 뒤에 붙은 바이트
		ad3 := append(fakeAuthData(gateRPID, fUPUV, 1, nil), 0)
		if _, _, err := waVerifyGet(alg, k.pub(), ad3, cd, k.sign(ad3, cd), chal, gateRPID, gateOrigins); !errors.Is(err, errWAAuthData) {
			t.Errorf("alg %d: 꼬리 바이트: %v", alg, err)
		}
	}
	// crossOrigin·topOrigin
	k := newFakeKey(t, coseES256)
	ad := fakeAuthData(gateRPID, fUPUV, 1, nil)
	for _, extra := range []map[string]any{{"crossOrigin": true}, {"topOrigin": "https://evil.example"}} {
		m := map[string]any{"type": "webauthn.get", "challenge": b64uEnc([]byte("x")), "origin": appOrigin}
		for kk, v := range extra {
			m[kk] = v
		}
		cd, _ := json.Marshal(m)
		if _, _, err := waVerifyGet(coseES256, k.pub(), ad, cd, k.sign(ad, cd), []byte("x"), gateRPID, gateOrigins); !errors.Is(err, errWAOrigin) {
			t.Errorf("%v: %v", extra, err)
		}
	}
}

func TestWACounter(t *testing.T) {
	cases := []struct {
		stored, got uint32
		ok          bool
	}{{0, 0, true}, {0, 1, true}, {5, 6, true}, {5, 5, false}, {5, 4, false}, {5, 0, false}}
	for _, c := range cases {
		if waCounterOK(c.stored, c.got) != c.ok {
			t.Errorf("저장 %d 받음 %d: 기대 %v", c.stored, c.got, c.ok)
		}
	}
}

// ---------- CBOR ----------

func TestCBORRejects(t *testing.T) {
	deep := []byte{}
	for i := 0; i < cborMaxDepth+2; i++ {
		deep = append(deep, 0x81) // 배열 1개
	}
	deep = append(deep, 0x00)
	cases := map[string][]byte{
		"무한 길이 배열": {0x9f, 0x00, 0xff},
		"실수":       {0xf9, 0x3c, 0x00},
		"태그":       {0xc0, 0x00},
		"깊이":       deep,
		"겹친 키":     cMap(cInt(1), cInt(1), cInt(1), cInt(2)),
		"긴 길이":     {0x5a, 0xff, 0xff, 0xff, 0xff, 0x00},
		"긴 배열":     {0x9a, 0xff, 0xff, 0xff, 0xff},
		"바이트 키":    cMap(cBytes([]byte{1}), cInt(1)),
		"깨진 UTF-8": {0x62, 0xff, 0xfe},
		"예약":       {0x1c},
		"빈 입력":     {},
		"큰 정수":     {0x1b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
	}
	for name, b := range cases {
		if _, err := cborDecodeAll(b); err == nil {
			t.Errorf("%s: 받음", name)
		}
	}
	v, err := cborDecodeAll(cMap(cText("a"), cBytes([]byte{1, 2}), cInt(-3), cInt(-300), cInt(1), []byte{0xf5}))
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[any]any)
	if !bytes.Equal(m["a"].([]byte), []byte{1, 2}) || m[int64(-3)].(int64) != -300 || m[int64(1)] != true {
		t.Fatalf("값이 다름: %#v", m)
	}
}

func FuzzCBOR(f *testing.F) {
	k := newFakeKey(f, coseES256)
	f.Add(k.attObj(gateRPID, fUPUV|waFlagAT))
	f.Add(k.cose())
	f.Add([]byte{0x9f, 0x00, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = cborDecodeAll(b)
		_, _ = waParseAuthData(b, gateRPID, true)
		_, _ = waParseAuthData(b, gateRPID, false)
		_, _ = waVerifyCreate(b, fakeClientData("webauthn.create", []byte("c"), appOrigin), []byte("c"), gateRPID, gateOrigins)
	})
}
