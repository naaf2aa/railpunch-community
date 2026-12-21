package main

import (
	"bytes"
	"math"
	"strconv"
)

// Codex 0.177은 첫 터미널의 색으로 입력칸 배경을 고정하지만 글자는
// 기본색(39)을 쓴다. 같은 출력을 다른 테마로 보는 기기에서도 읽을 수 있게
// 배경과 짝지은 글자색을 덧붙인다. 이미 보낸 바이트는 고치지 않는다.
func appendCodexOutput(dst, chunk []byte) []byte {
	const prefix = "\x1b[39;48;2;"
	const longest = len(prefix) + len("255;255;255m")
	for {
		i := bytes.IndexByte(chunk, 'm')
		if i < 0 {
			return append(dst, chunk...)
		}
		dst = append(dst, chunk[:i+1]...)
		chunk = chunk[i+1:]
		// PTY 읽기 경계에 걸친 SGR도 포함해 마지막 명령만 검사한다.
		tail := dst[max(0, len(dst)-longest) : len(dst)-1]
		start := bytes.LastIndexByte(tail, '\x1b')
		if start < 0 || !bytes.HasPrefix(tail[start:], []byte(prefix)) {
			continue
		}
		dst = append(dst, codexInk(tail[start+len(prefix):])...)
	}
}

// sRGB 상대 휘도로 흰색과 검정 중 명암비가 큰 쪽을 고른다.
func codexInk(rgb []byte) string {
	var lum float64
	for i, weight := range [...]float64{0.2126, 0.7152, 0.0722} {
		part, rest, more := bytes.Cut(rgb, []byte(";"))
		if more != (i < 2) || len(part) > 3 {
			return ""
		}
		n, err := strconv.ParseUint(string(part), 10, 8)
		if err != nil {
			return ""
		}
		v := float64(n) / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		lum += weight * v
		rgb = rest
	}
	if (lum+0.05)/0.05 > 1.05/(lum+0.05) {
		return "\x1b[38;2;0;0;0m"
	}
	return "\x1b[38;2;255;255;255m"
}
