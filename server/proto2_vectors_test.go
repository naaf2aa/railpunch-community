package main

// 휴대폰 채널 규약 2 공용 시험 벡터(설계 문서 검토 반영 2).
// 파일: 저장소 testdata/phone-chan2-vectors.json. 서버(여기)가 만들고 검사하며, 웹 scripts·iOS swiftc 시험이 같은 파일을 읽는다.
// 다시 만들기: UPDATE_VECTORS=1 go test -run TestPhoneChan2Vectors .
// 'f' 다시 모으기는 휴대폰 몫이라 서버에는 없다. 아래 fragAsm이 표의 기준 구현이다(웹·iOS는 이것과 같은 결과를 내야 한다).

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const vectorsPath = "../testdata/phone-chan2-vectors.json"

// fragAsm: 휴대폰 쪽 'f' 다시 모으기 기준 구현(복호 뒤 평문을 차례대로 넣는다).
type fragAsm struct {
	open   map[uint32]*fragBuf
	sum    int
	maxMid uint32
}

type fragBuf struct {
	total int
	buf   []byte
}

// push: 평문 하나. JSON이 다 되면 out에 넣는다. 위반이면 이유 낱말(연결을 끊을 이유).
func (a *fragAsm) push(pt []byte) (out []byte, bad string) {
	if a.open == nil {
		a.open = map[uint32]*fragBuf{}
	}
	if len(pt) == 0 || pt[0] != 'f' {
		if len(pt) > 0 && pt[0] == '{' {
			return pt, ""
		}
		return nil, "" // 'o' 등 다른 것은 지나간다
	}
	if len(pt) < rtcFragHead {
		return nil, "short"
	}
	mid := binary.BigEndian.Uint32(pt[1:5])
	total := int(binary.BigEndian.Uint32(pt[5:9]))
	off := int(binary.BigEndian.Uint32(pt[9:13]))
	data := pt[rtcFragHead:]
	if len(data) == 0 {
		return nil, "empty"
	}
	b := a.open[mid]
	if off == 0 {
		if b != nil {
			return nil, "restart"
		}
		if mid <= a.maxMid {
			return nil, "mid-order"
		}
		if total == 0 || total > rtcFragMaxTotal {
			return nil, "total-range"
		}
		if len(a.open) >= rtcFragMaxOpen {
			return nil, "too-many"
		}
		if a.sum+total > rtcFragMaxTotal {
			return nil, "too-much"
		}
		a.maxMid = mid
		b = &fragBuf{total: total, buf: make([]byte, 0, total)}
		a.open[mid] = b
		a.sum += total
	} else {
		if b == nil {
			return nil, "unknown-mid"
		}
		if total != b.total {
			return nil, "total"
		}
		if off != len(b.buf) {
			return nil, "off"
		}
	}
	if len(b.buf)+len(data) > b.total {
		return nil, "over"
	}
	b.buf = append(b.buf, data...)
	if len(b.buf) < b.total {
		return nil, ""
	}
	delete(a.open, mid)
	a.sum -= b.total
	if b.buf[0] != '{' {
		return nil, "not-json"
	}
	return b.buf, ""
}

func fragFrame(mid, total, off uint32, data string) []byte {
	f := []byte{'f'}
	f = binary.BigEndian.AppendUint32(f, mid)
	f = binary.BigEndian.AppendUint32(f, total)
	f = binary.BigEndian.AppendUint32(f, off)
	return append(f, data...)
}

type vecKDF struct {
	SsK, SsX              string
	OfferText, AnswerText string
	PM, MP, PingPM        string
	PingMP                string
}

type vecSeal struct {
	Dir, Key, Plain, Frame string
	Seq                    uint64
}

type vecOpenStep struct {
	Frame, Expect, Plain string
}

type vecOpen struct {
	Dir, Key string
	Steps    []vecOpenStep
}

type vecFragHead struct {
	Mid, Total, Off, Len int
}

type vecSplit struct {
	Size  int
	Frags []vecFragHead
}

type vecAsm struct {
	Name   string
	Frames []string // 복호 뒤 평문(hex)
	Out    []string // 차례대로 화면 처리기로 가는 JSON(문자열)
	Bad    string   // 마지막 프레임에서 나는 위반 낱말(없으면 "")
}

type phoneVectors struct {
	Note         string
	KDF          vecKDF
	PingSeal     []vecSeal
	PingOpen     []vecOpen
	FragSplit    []vecSplit
	FragAssemble []vecAsm
}

func seqBytes(n int, start byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = start + byte(i)
	}
	return b
}

func genPhoneVectors(t *testing.T) phoneVectors {
	t.Helper()
	ssK, ssX := seqBytes(32, 0), seqBytes(32, 0x40)
	ot := "railpunch-offer2\n1765400000000\nX\nK\nv=0 offer"
	at := "railpunch-answer2\nH\nX\nC\nv=0 answer"
	pm, mp, err := pqDerive(ssK, ssX, ot, at)
	if err != nil {
		t.Fatal(err)
	}
	ppm, pmp, err := pqDeriveInfo(ssK, ssX, ot, at, pqInfoPingPM, pqInfoPingMP)
	if err != nil {
		t.Fatal(err)
	}
	v := phoneVectors{
		Note: "휴대폰 채널 규약 2 공용 벡터. server/proto2_vectors_test.go가 만든다: UPDATE_VECTORS=1 go test -run TestPhoneChan2Vectors . 값은 모두 hex, 문자열 Plain·Out은 UTF-8 그대로.",
		KDF: vecKDF{SsK: hex.EncodeToString(ssK), SsX: hex.EncodeToString(ssX), OfferText: ot, AnswerText: at,
			PM: hex.EncodeToString(pm), MP: hex.EncodeToString(mp), PingPM: hex.EncodeToString(ppm), PingMP: hex.EncodeToString(pmp)},
	}
	keys := map[string][]byte{"phone->mac": ppm, "mac->phone": pmp}
	plains := map[string]string{"phone->mac": `{"t":"ping","ts":1234.5}`, "mac->phone": `{"t":"pong","ts":1234.5}`}
	for _, dir := range []string{"phone->mac", "mac->phone"} {
		k := keys[dir]
		snd, _ := newPingChan(append([]byte(nil), k...), seqBytes(32, 0))
		var frames [][]byte
		for seq := range uint64(5) {
			f, _ := snd.seal([]byte(plains[dir]))
			frames = append(frames, f)
			if seq == 0 || seq == 1 || seq == 4 {
				v.PingSeal = append(v.PingSeal, vecSeal{Dir: dir, Key: hex.EncodeToString(k), Seq: seq, Plain: plains[dir], Frame: hex.EncodeToString(f)})
			}
		}
		tampered := bytes.Clone(frames[3])
		tampered[len(tampered)-1] ^= 1
		wrongTag := bytes.Clone(frames[3])
		wrongTag[0] = pqFrameTag
		steps := []vecOpenStep{
			{hex.EncodeToString(frames[0]), "ok", plains[dir]},
			{hex.EncodeToString(frames[2]), "ok", plains[dir]}, // 1이 빠져도 받는다
			{hex.EncodeToString(frames[1]), "old", ""},         // 늦게 온 작은 seq
			{hex.EncodeToString(frames[2]), "old", ""},         // 되풀이
			{hex.EncodeToString(tampered), "bad", ""},          // 복호 실패: 최대 seq는 그대로 2
			{hex.EncodeToString(wrongTag), "bad", ""},          // 0xE2 아님
			{hex.EncodeToString(frames[3][:20]), "bad", ""},    // 너무 짧음
			{hex.EncodeToString(frames[3]), "ok", plains[dir]}, // 실패 뒤에도 3은 받는다
			{hex.EncodeToString(frames[4]), "ok", plains[dir]},
		}
		v.PingOpen = append(v.PingOpen, vecOpen{Dir: dir, Key: hex.EncodeToString(k), Steps: steps})
	}
	for _, size := range []int{rtcBigRes + 1, rtcFragChunk*5 + 1, rtcFragChunk * 6} {
		var hs []vecFragHead
		for off := 0; off < size; off += rtcFragChunk {
			hs = append(hs, vecFragHead{Mid: 1, Total: size, Off: off, Len: min(rtcFragChunk, size-off)})
		}
		v.FragSplit = append(v.FragSplit, vecSplit{Size: size, Frags: hs})
	}
	j1, j2 := `{"t":"res","id":1,"body":"abcdef"}`, `{"t":"res","id":2,"body":"xyz"}`
	n1, n2 := uint32(len(j1)), uint32(len(j2))
	o := []byte{'o', 2, 'D', '1', 0, 0, 0, 0, 0, 0, 0, 3, 'a', 'b', 'c'}
	big := uint32(17 << 20)
	cases := []struct {
		name   string
		frames [][]byte
	}{
		{"한 묶음 세 조각", [][]byte{fragFrame(1, n1, 0, j1[:10]), fragFrame(1, n1, 10, j1[10:20]), fragFrame(1, n1, 20, j1[20:])}},
		{"두 묶음 섞임 + 사이에 JSON·출력", [][]byte{fragFrame(1, n1, 0, j1[:10]), fragFrame(2, n2, 0, j2[:5]), []byte(`{"t":"pong","ts":1}`), o, fragFrame(1, n1, 10, j1[10:]), fragFrame(2, n2, 5, j2[5:])}},
		{"건너뛴 mid는 괜찮음", [][]byte{fragFrame(5, n2, 0, j2)}},
		// 다 모은 묶음은 합에서 빠진다: 17MB를 열어 둔 채 작은 묶음을 다 모으고, 15MB를 열면 합이 정확히 32MB(⑥ 벡터 틈)
		{"다 모은 묶음은 합에서 빠짐", [][]byte{fragFrame(1, big, 0, "{"), fragFrame(2, n2, 0, j2), fragFrame(3, rtcFragMaxTotal-big, 0, "{")}},
		{"short", [][]byte{fragFrame(1, n1, 0, "")[:12]}},
		{"empty", [][]byte{fragFrame(1, n1, 0, "")}},
		{"off", [][]byte{fragFrame(1, n1, 0, j1[:10]), fragFrame(1, n1, 11, j1[11:])}},
		{"total", [][]byte{fragFrame(1, n1, 0, j1[:10]), fragFrame(1, n1+1, 10, j1[10:])}},
		{"unknown-mid", [][]byte{fragFrame(1, n1, 10, j1[10:])}},
		{"over", [][]byte{fragFrame(1, 5, 0, j1[:6])}},
		{"total-range 0", [][]byte{fragFrame(1, 0, 0, "{")}},
		{"total-range 32MB 넘음", [][]byte{fragFrame(1, rtcFragMaxTotal+1, 0, "{")}},
		{"restart", [][]byte{fragFrame(1, n1, 0, j1[:10]), fragFrame(1, n1, 0, j1[:10])}},
		{"mid-order 다 모은 mid 다시", [][]byte{fragFrame(1, n2, 0, j2), fragFrame(1, n2, 0, j2)}},
		{"mid-order 작은 mid", [][]byte{fragFrame(3, n1, 0, j1[:10]), fragFrame(2, n2, 0, j2[:5])}},
		{"mid-order 0", [][]byte{fragFrame(0, n2, 0, j2)}},
		{"not-json", [][]byte{fragFrame(1, 3, 0, "oab")}},
		{"too-many", func() [][]byte {
			var fs [][]byte
			for m := uint32(1); m <= rtcFragMaxOpen+1; m++ {
				fs = append(fs, fragFrame(m, 100, 0, "{"))
			}
			return fs
		}()},
		{"too-much", [][]byte{fragFrame(1, big, 0, "{"), fragFrame(2, big, 0, "{")}},
	}
	for _, c := range cases {
		var a fragAsm
		vc := vecAsm{Name: c.name, Out: []string{}}
		for _, f := range c.frames {
			vc.Frames = append(vc.Frames, hex.EncodeToString(f))
			out, bad := a.push(f)
			if bad != "" {
				vc.Bad = bad
				break
			}
			if out != nil {
				vc.Out = append(vc.Out, string(out))
			}
		}
		v.FragAssemble = append(v.FragAssemble, vc)
	}
	return v
}

// 파일이 만든 값과 같은지, 그리고 표의 기대가 설계와 맞는지(위반 낱말·정상 출력) 본다.
func TestPhoneChan2Vectors(t *testing.T) {
	v := genPhoneVectors(t)
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("UPDATE_VECTORS") == "1" {
		if err := os.MkdirAll(filepath.Dir(vectorsPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(vectorsPath, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(vectorsPath)
	if err != nil {
		t.Fatalf("벡터 파일 없음(UPDATE_VECTORS=1로 만들기): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("testdata/phone-chan2-vectors.json이 지금 코드와 다르다(UPDATE_VECTORS=1로 다시 만들고 웹·iOS에 알리기)")
	}
	// 표 기대: 이름이 곧 위반 낱말인 줄은 그 낱말로 끝나야 하고, 정상 줄은 위반이 없어야 한다
	wantBad := map[string]string{"short": "short", "empty": "empty", "off": "off", "total": "total", "unknown-mid": "unknown-mid", "over": "over",
		"total-range 0": "total-range", "total-range 32MB 넘음": "total-range", "restart": "restart", "mid-order 다 모은 mid 다시": "mid-order",
		"mid-order 작은 mid": "mid-order", "mid-order 0": "mid-order", "not-json": "not-json", "too-many": "too-many", "too-much": "too-much"}
	seen := map[string]bool{}
	for _, c := range v.FragAssemble {
		if w, ok := wantBad[c.Name]; ok {
			if c.Bad != w || len(c.Out) != 0 && c.Name != "mid-order 다 모은 mid 다시" {
				t.Errorf("%s: bad %q out %q", c.Name, c.Bad, c.Out)
			}
			seen[w] = true
			continue
		}
		if c.Bad != "" {
			t.Errorf("%s: 정상인데 %q", c.Name, c.Bad)
		}
	}
	if len(seen) != 12 {
		t.Errorf("위반 낱말 %d개(12개여야 함): %v", len(seen), seen)
	}
	norm := map[string][]string{}
	for _, c := range v.FragAssemble {
		norm[c.Name] = c.Out
	}
	if fmt.Sprint(norm["한 묶음 세 조각"]) != `[{"t":"res","id":1,"body":"abcdef"}]` ||
		fmt.Sprint(norm["두 묶음 섞임 + 사이에 JSON·출력"]) != `[{"t":"pong","ts":1} {"t":"res","id":1,"body":"abcdef"} {"t":"res","id":2,"body":"xyz"}]` {
		t.Errorf("정상 출력: %v", norm)
	}
	if fmt.Sprint(norm["다 모은 묶음은 합에서 빠짐"]) != `[{"t":"res","id":2,"body":"xyz"}]` {
		t.Errorf("합 해제: %v", norm["다 모은 묶음은 합에서 빠짐"])
	}
	// ping 열기: 서버 pingChan이 표대로 받고 버린다(양 방향 키로)
	for _, o := range v.PingOpen {
		k, _ := hex.DecodeString(o.Key)
		rc, _ := newPingChan(seqBytes(32, 0), k)
		for i, s := range o.Steps {
			f, _ := hex.DecodeString(s.Frame)
			pt, err := rc.open(f)
			res := "ok"
			if err == errPingOld {
				res = "old"
			} else if err != nil {
				res = "bad"
			}
			if res != s.Expect || res == "ok" && string(pt) != s.Plain {
				t.Errorf("%s 단계 %d: %s %q, 바람 %s", o.Dir, i, res, pt, s.Expect)
			}
		}
	}
}
