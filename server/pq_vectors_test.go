package main

// rp-pq1 하이브리드 키 교환·pushseal 공용 시험 벡터(설계 문서 「시험 벡터」).
// 파일: 저장소 testdata/pq/vectors.json. 서버(여기)가 만들고 검사하며, 웹(web/scripts/pqVectors.test.ts)·
// iOS(ios/scripts/pq-shared-vectors)·Android(:core JUnit)가 같은 파일을 읽어 바이트를 대조한다.
// 다시 만들기: UPDATE_VECTORS=1 go test -run TestPQSharedVectors .
//
// 값은 모두 시험용 고정 바이트다(비밀값 아님). ML-KEM 캡슐 무작위값 m은 crypto/mlkem/mlkemtest로 고정한다.
// 첫 줄 "legacy"는 pq_test.go TestPQVectors(규약 위키 9절)와 같은 입력이라 두 시험이 서로를 묶는다.
// 제품 코드(pqOfferText·pqAnswerText·pqDeriveInfo·newPQChan·pushAAD·pushInner)로 만들고, 고치지 않는다.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/mlkem/mlkemtest"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const pqVectorsPath = "../testdata/pq/vectors.json"

type pqvFrame struct {
	Dir   string // "mac->phone" | "phone->mac"
	Seq   int
	Plain string // hex
	Frame string // hex: 0xE1 · seq(8 BE) · 암호문 · tag
}

type pqvCase struct {
	Name string
	// ① ML-KEM-768: seed(d‖z 64B) → 캡슐 열쇠(ek 1184B)
	Seed     string
	EK       string
	EKSha256 string
	// ② 고정 m(32B)으로 넣은 암호문(1088B)과 공유값
	M   string
	CT  string
	SsK string
	// ③ X25519 고정 열쇠 쌍과 공유값
	PhoneXPriv string
	PhoneXPub  string
	MacXPriv   string
	MacXPub    string
	SsX        string
	// ④ offer·answer kex 값(JSON에 싣는 base64 문자열 그대로)과 서명 문장
	OfferKex         pqKex
	AnswerKex        pqKex
	TS               int64
	OfferSDP         string
	AnswerSDP        string
	OfferText        string
	AnswerText       string
	OfferTextSha256  string // answer2 둘째 줄은 이 값의 base64
	AnswerTextSha256 string
	// ⑤ HKDF-SHA256(IKM = ssK‖ssX, salt = sha256(T_offer)‖sha256(T_answer)) 방향별 키
	IKM    string
	Salt   string
	PM     string // info "railpunch-pq1 phone->mac"
	MP     string // info "railpunch-pq1 mac->phone"
	PingPM string // info "railpunch-pq1 ping phone->mac"(규약 2)
	PingMP string // info "railpunch-pq1 ping mac->phone"
	// ⑥ seq 0·1·2 프레임(방향마다). phone->mac은 PM 키, mac->phone은 MP 키
	Frames []pqvFrame
}

type pqvPush struct {
	Name  string
	Key   string // base64 32B(Mac이 {"t":"pushkey","k"}로 보내는 모양 그대로)
	Kid   int64
	Tag   string
	AAD   string // UTF-8 그대로: "railpunch-push1\n<kid>\n<tag>"
	Nonce string // base64 12B(실제로는 무작위, 시험만 고정)
	Inner string // 감싸기 전 평문 JSON(Go json.Marshal 바이트 그대로, UTF-8)
	E     string // base64 암호문 ‖ tag(바깥 "e")
	Want  pushInner
}

type pqVectors struct {
	Note  string
	Cases []pqvCase
	Push  []pqvPush
}

func ramp(start byte, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = start + byte(i)
	}
	return b
}

func genPQCase(t *testing.T, name string, seed, px, mx, m []byte, ts int64, offerSDP, answerSDP string, mac, phone [3][]byte) pqvCase {
	t.Helper()
	b64 := base64.StdEncoding.EncodeToString
	hx := hex.EncodeToString
	dk, err := mlkem.NewDecapsulationKey768(seed)
	if err != nil {
		t.Fatal(err)
	}
	ek := dk.EncapsulationKey().Bytes()
	ssK, ct, err := mlkemtest.Encapsulate768(dk.EncapsulationKey(), m)
	if err != nil {
		t.Fatal(err)
	}
	if back, err := dk.Decapsulate(ct); err != nil || !bytes.Equal(back, ssK) {
		t.Fatalf("%s: 캡슐 풀기가 맞지 않음", name)
	}
	pk, err := ecdh.X25519().NewPrivateKey(px)
	if err != nil {
		t.Fatal(err)
	}
	mk, err := ecdh.X25519().NewPrivateKey(mx)
	if err != nil {
		t.Fatal(err)
	}
	ssX, _ := mk.ECDH(pk.PublicKey())
	if back, _ := pk.ECDH(mk.PublicKey()); !bytes.Equal(back, ssX) {
		t.Fatalf("%s: X25519 양쪽 값이 다름", name)
	}
	offer := pqKex{V: 1, X: b64(pk.PublicKey().Bytes()), K: b64(ek)}
	answer := pqKex{V: 1, X: b64(mk.PublicKey().Bytes()), C: b64(ct)}
	ot := pqOfferText(ts, &offer, offerSDP)
	at := pqAnswerText(ot, &answer, answerSDP)
	pm, mp, err := pqDeriveInfo(ssK, ssX, ot, at, pqInfoPM, pqInfoMP)
	if err != nil {
		t.Fatal(err)
	}
	ppm, pmp, err := pqDeriveInfo(ssK, ssX, ot, at, pqInfoPingPM, pqInfoPingMP)
	if err != nil {
		t.Fatal(err)
	}
	c := pqvCase{
		Name: name, Seed: hx(seed), EK: hx(ek), EKSha256: sha256hex(string(ek)),
		M: hx(m), CT: hx(ct), SsK: hx(ssK),
		PhoneXPriv: hx(px), PhoneXPub: hx(pk.PublicKey().Bytes()), MacXPriv: hx(mx), MacXPub: hx(mk.PublicKey().Bytes()), SsX: hx(ssX),
		OfferKex: offer, AnswerKex: answer, TS: ts, OfferSDP: offerSDP, AnswerSDP: answerSDP,
		OfferText: ot, AnswerText: at, OfferTextSha256: sha256hex(ot), AnswerTextSha256: sha256hex(at),
		IKM: hx(append(append([]byte{}, ssK...), ssX...)), Salt: sha256hex(ot) + sha256hex(at),
		PM: hx(pm), MP: hx(mp), PingPM: hx(ppm), PingMP: hx(pmp),
	}
	// 제품 pqChan으로 양쪽을 만든다: Mac은 mp로 보내고 pm으로 받는다, 휴대폰은 반대
	macCh, err := newPQChan(append([]byte(nil), mp...), append([]byte(nil), pm...))
	if err != nil {
		t.Fatal(err)
	}
	phoneCh, err := newPQChan(append([]byte(nil), pm...), append([]byte(nil), mp...))
	if err != nil {
		t.Fatal(err)
	}
	for seq := 0; seq < 3; seq++ {
		f, err := macCh.sealLocked(mac[seq])
		if err != nil {
			t.Fatal(err)
		}
		if pt, first, err := phoneCh.open(f); err != nil || first != (seq == 0) || !bytes.Equal(pt, mac[seq]) {
			t.Fatalf("%s: 휴대폰이 Mac seq %d를 열지 못함: %v", name, seq, err)
		}
		c.Frames = append(c.Frames, pqvFrame{Dir: "mac->phone", Seq: seq, Plain: hx(mac[seq]), Frame: hx(f)})
	}
	for seq := 0; seq < 3; seq++ {
		f, err := phoneCh.sealLocked(phone[seq])
		if err != nil {
			t.Fatal(err)
		}
		if pt, first, err := macCh.open(f); err != nil || first != (seq == 0) || !bytes.Equal(pt, phone[seq]) {
			t.Fatalf("%s: Mac이 휴대폰 seq %d를 열지 못함: %v", name, seq, err)
		}
		c.Frames = append(c.Frames, pqvFrame{Dir: "phone->mac", Seq: seq, Plain: hx(phone[seq]), Frame: hx(f)})
	}
	return c
}

// genPQPush: sealPush와 같은 감싸기(pushAAD, json.Marshal(pushInner), AES-256-GCM)를 nonce만 고정해 만든다.
// 제품 sealPush는 제목·본문을 자르고 nonce를 무작위로 뽑으므로, 자를 일 없는 길이로 두고 openPush로 되푼다.
func genPQPush(t *testing.T, name string, key []byte, kid int64, tag string, nonce []byte, in pushInner) pqvPush {
	t.Helper()
	pt, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := cipher.NewGCM(blk)
	e := g.Seal(nil, nonce, pt, pushAAD(kid, tag))
	b64 := base64.StdEncoding.EncodeToString
	pk := &pushKey{K: b64(key), ID: kid}
	got, err := openPush(pk, tag, &pushSealed{V: 1, Kid: kid, N: b64(nonce), E: b64(e)})
	if err != nil || got != in {
		t.Fatalf("%s: openPush로 되풀지 못함: %v", name, err)
	}
	// 제품 sealPush 출력도 같은 열쇠로 풀리는지(무작위 nonce라 바이트는 비교하지 않음)
	if s := sealPush(pk, tag, in); s == nil {
		t.Fatalf("%s: sealPush 실패", name)
	} else if back, err := openPush(pk, tag, s); err != nil || back != in {
		t.Fatalf("%s: sealPush 출력을 풀지 못함: %v", name, err)
	}
	return pqvPush{Name: name, Key: b64(key), Kid: kid, Tag: tag, AAD: string(pushAAD(kid, tag)), Nonce: b64(nonce), Inner: string(pt), E: b64(e), Want: in}
}

func macOut(ticket string, n uint64, s string) []byte {
	out := append([]byte{'o', byte(len(ticket))}, ticket...)
	out = binary.BigEndian.AppendUint64(out, n)
	return append(out, s...)
}

func genPQVectors(t *testing.T) pqVectors {
	t.Helper()
	v := pqVectors{Note: "rp-pq1 하이브리드 키 교환·pushseal 공용 벡터. " +
		"server/pq_vectors_test.go가 만든다: UPDATE_VECTORS=1 go test -run TestPQSharedVectors . 바이트 값은 hex, 이름에 B64·Kex·Key·Nonce·E가 붙은 것은 base64(표준, 채움 있음), Text·SDP·AAD·Inner·Tag는 UTF-8 문자열 그대로. 시험용 고정 값이며 비밀값이 아니다."}
	legacyMac := [3][]byte{macOut("R-01", 3, "hi\n"), []byte(`{"t":"ping","ts":1}`), []byte(`{"t":"res","id":1,"status":200,"body":"{}"}`)}
	legacyPhone := [3][]byte{[]byte(`{"t":"ping","ts":1}`), []byte(`{"t":"req","id":1,"method":"GET","path":"/api/sessions"}`), []byte(`{"t":"in","id":"R-01","data":"ls\r"}`)}
	v.Cases = append(v.Cases, genPQCase(t, "legacy(규약 9절 입력: seed 01…, X 11…·22…, m 33…)",
		bytes.Repeat([]byte{0x01}, 64), bytes.Repeat([]byte{0x11}, 32), bytes.Repeat([]byte{0x22}, 32), bytes.Repeat([]byte{0x33}, 32),
		1765000000000, "v=0\r\no=- offer\r\n", "v=0\r\no=- answer\r\n", legacyMac, legacyPhone))
	rampMac := [3][]byte{macOut("R-20-R375", 0, "안녕 \x1b[1m굵게\x1b[0m\r\n"), {}, []byte(`{"t":"pushkey","k":"AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=","id":1765600000000}`)}
	rampPhone := [3][]byte{[]byte(`{"t":"sub","id":"R-20-R375"}`), []byte(`{"t":"resize","id":"R-20-R375","cols":80,"rows":24}`), bytes.Repeat([]byte{0xff}, 300)}
	v.Cases = append(v.Cases, genPQCase(t, "ramp(seed 00..3f, X 40..5f·60..7f, m 80..9f, 빈 평문·300B 포함)",
		ramp(0x00, 64), ramp(0x40, 32), ramp(0x60, 32), ramp(0x80, 32),
		1765600000123, "v=0\r\no=- 4611731400430051336 2 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\na=group:BUNDLE 0\r\n",
		"v=0\r\no=- 1 2 IN IP4 0.0.0.0\r\ns=-\r\nt=0 0\r\na=fingerprint:sha-256 AB:CD\r\n", rampMac, rampPhone))

	v.Push = append(v.Push, genPQPush(t, "ask 권한(한글·askId 없음)", ramp(0x00, 32), 1764915000123, "R-09-R49-ask", ramp(0xa0, 12),
		pushInner{Title: "R-09-R49 · 확인 필요", Body: "Bash: ls 를 실행해도 될까요?", Ticket: "R-09-R49", Kind: "ask", Ans: "perm"}))
	v.Push = append(v.Push, genPQPush(t, "railpunch_ask(askId·HTML 이스케이프 글자 <>&)", ramp(0x20, 32), 1765600000000, "M2·S-17", ramp(0xc0, 12),
		pushInner{Title: "S-17 질문", Body: "A <b> & B 중 무엇으로 할까요? \"따옴표\"", Ticket: "M2·S-17", Kind: "ask", Ans: "text", AskID: "q-01"}))
	v.Push = append(v.Push, genPQPush(t, "done(빈 tag·선택 칸 없음)", ramp(0x40, 32), 1, "", ramp(0x00, 12),
		pushInner{Title: "Railpunch", Body: "답을 마친 세션이 있습니다"}))
	return v
}

// 불변식: testdata/pq/vectors.json이 지금 제품 코드가 내는 값과 같고, legacy 줄은 pq_test.go의 규약 9절 값과 같다.
func TestPQSharedVectors(t *testing.T) {
	v := genPQVectors(t)
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("UPDATE_VECTORS") == "1" {
		if err := os.MkdirAll(filepath.Dir(pqVectorsPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pqVectorsPath, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(pqVectorsPath)
	if err != nil {
		t.Fatalf("벡터 파일 없음(UPDATE_VECTORS=1로 만들기): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("testdata/pq/vectors.json이 지금 코드와 다르다(규약이 바뀐 것이면 UPDATE_VECTORS=1로 다시 만들고 웹·iOS·Android에 알리기)")
	}
	l := v.Cases[0]
	if l.EKSha256 != "e68d60857f9cb41f88c278ca430e472c6df5679fd5bac3ce872334293c5d0c42" ||
		sha256hex(string(unhex(t, l.CT))) != "c6e990d81871ba824d55bde3a0dbcc1d761984836e6db5f69fb455203019ab20" ||
		l.SsK != "a1ab161d9f356bb12c11b5f11bd570e019e6fb0c53c7219d935ee6ae06b58500" ||
		l.SsX != "9e004098efc091d4ec2663b4e9f5cfd4d7064571690b4bea97ab146ab9f35056" ||
		l.OfferTextSha256 != "025cba2319d5ea83a9dfcbd714b3933f4e1c59b34abf339f826e19586d32c4df" ||
		l.AnswerTextSha256 != "6404bfa6f504d25984bf5ca67ae899fadcd2bb64684de3fb4bdbb44778da7279" ||
		l.PM != "268647750763b5d4cda57e8863f1f47c65cbb94cf20359c98f5f0b8fac0514ee" ||
		l.MP != "76fde173f7ab8b90c045314b11c9db0e24c3a62f49266cb0771f508e07978cbf" ||
		l.Frames[0].Frame != "e10000000000000000b14bcc13a2a40764e37c75f420e2449ad52b898ca7aaff9940a92556cdedeac0b8" ||
		l.Frames[1].Frame != "e100000000000000010e16c999158cfa2c219a2e23c1b7fac56d5af3a4bba0a2351421291a8ddc62c384112a" ||
		l.Frames[3].Frame != "e100000000000000009e3779feb055a63ac399c8cfa1ee9d3021cca0091296ae3164849a69b9ed3dc0a53211" {
		t.Fatal("legacy 줄이 규약 9절 시험 값(pq_test.go TestPQVectors)과 다르다")
	}
	// Mac 쪽 실제 경로(pqEncap)도 이 파일의 휴대폰 공개 값을 받아들이는지(무작위라 값은 비교하지 않음)
	for _, c := range v.Cases {
		p, err := pqEncap(&c.OfferKex)
		if err != nil {
			t.Fatalf("%s: pqEncap이 벡터 offer를 거절: %v", c.Name, err)
		}
		dk, _ := mlkem.NewDecapsulationKey768(unhex(t, c.Seed))
		ct, _ := base64.StdEncoding.DecodeString(p.kex.C)
		if ss, err := dk.Decapsulate(ct); err != nil || !bytes.Equal(ss, p.ssK) {
			t.Fatalf("%s: pqEncap 암호문을 seed 열쇠로 풀지 못함", c.Name)
		}
	}
}
