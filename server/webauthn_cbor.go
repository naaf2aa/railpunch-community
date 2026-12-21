package main

// 1.3.0 ③ 관문: WebAuthn에 필요한 만큼만 읽는 작은 CBOR 파서(RFC 8949의 일부).
// 받는 것: 양의 정수·음의 정수(int64 범위), 바이트열, 글자열(UTF-8), 배열, 맵(키는 정수나 글자열, 겹치면 거부), true·false·null.
// 거부: 실수·태그·무한 길이·예약 값·깊이 8 넘음·남은 바이트보다 긴 길이. 맵 키 순서(정규형)는 보지 않는다.

import (
	"errors"
	"math"
	"unicode/utf8"
)

const cborMaxDepth = 8

var errCBOR = errors.New("CBOR 형식이 올바르지 않습니다")

// cborDecode: 값 하나를 읽고 남은 바이트를 돌려준다. 정수는 int64, 맵은 map[any]any(키 int64|string).
func cborDecode(b []byte) (any, []byte, error) {
	return cborItem(b, 0)
}

// cborDecodeAll: 값 하나를 읽고, 뒤에 남은 바이트가 있으면 거부한다.
func cborDecodeAll(b []byte) (any, error) {
	v, rest, err := cborDecode(b)
	if err != nil {
		return nil, err
	}
	if len(rest) != 0 {
		return nil, errCBOR
	}
	return v, nil
}

func cborHead(b []byte) (major byte, val uint64, rest []byte, err error) {
	if len(b) == 0 {
		return 0, 0, nil, errCBOR
	}
	major, ai := b[0]>>5, b[0]&0x1f
	b = b[1:]
	switch {
	case ai < 24:
		return major, uint64(ai), b, nil
	case ai <= 27:
		n := 1 << (ai - 24) // 1, 2, 4, 8
		if len(b) < n {
			return 0, 0, nil, errCBOR
		}
		for i := 0; i < n; i++ {
			val = val<<8 | uint64(b[i])
		}
		return major, val, b[n:], nil
	}
	return 0, 0, nil, errCBOR // 28~30 예약, 31 무한 길이
}

func cborItem(b []byte, depth int) (any, []byte, error) {
	if depth > cborMaxDepth {
		return nil, nil, errCBOR
	}
	major, val, rest, err := cborHead(b)
	if err != nil {
		return nil, nil, err
	}
	switch major {
	case 0:
		if val > math.MaxInt64 {
			return nil, nil, errCBOR
		}
		return int64(val), rest, nil
	case 1:
		if val > math.MaxInt64 {
			return nil, nil, errCBOR
		}
		return -1 - int64(val), rest, nil
	case 2, 3:
		if val > uint64(len(rest)) {
			return nil, nil, errCBOR
		}
		s := rest[:val]
		if major == 3 {
			if !utf8.Valid(s) {
				return nil, nil, errCBOR
			}
			return string(s), rest[val:], nil
		}
		return append([]byte(nil), s...), rest[val:], nil
	case 4:
		if val > uint64(len(rest)) { // 항목마다 적어도 1바이트
			return nil, nil, errCBOR
		}
		arr := make([]any, 0, val)
		for i := uint64(0); i < val; i++ {
			var v any
			if v, rest, err = cborItem(rest, depth+1); err != nil {
				return nil, nil, err
			}
			arr = append(arr, v)
		}
		return arr, rest, nil
	case 5:
		if val > uint64(len(rest))/2 { // 키·값마다 적어도 1바이트씩
			return nil, nil, errCBOR
		}
		m := make(map[any]any, val)
		for i := uint64(0); i < val; i++ {
			var k, v any
			if k, rest, err = cborItem(rest, depth+1); err != nil {
				return nil, nil, err
			}
			switch k.(type) {
			case int64, string:
			default:
				return nil, nil, errCBOR
			}
			if _, dup := m[k]; dup {
				return nil, nil, errCBOR
			}
			if v, rest, err = cborItem(rest, depth+1); err != nil {
				return nil, nil, err
			}
			m[k] = v
		}
		return m, rest, nil
	case 7:
		if b[0]&0x1f >= 24 { // 실수·1바이트 단순 값은 받지 않는다
			return nil, nil, errCBOR
		}
		switch val {
		case 20:
			return false, rest, nil
		case 21:
			return true, rest, nil
		case 22:
			return nil, rest, nil
		}
	}
	return nil, nil, errCBOR // 태그(6), 그 밖의 단순 값
}
