package main

import (
	"bytes"
	"encoding/binary"
	"unicode/utf16"
	"unicode/utf8"
)

// BOM이 없는 자료는 UTF-8로만 읽는다. 잘못된 서로게이트를 대체 문자로 저장하지 않는다.
func textOrder(b []byte) binary.ByteOrder {
	if len(b) >= 2 {
		switch binary.BigEndian.Uint16(b) {
		case 0xfffe:
			return binary.LittleEndian
		case 0xfeff:
			return binary.BigEndian
		}
	}
	return nil
}

func previewText(b []byte) (string, bool) {
	order := textOrder(b)
	if order == nil {
		if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
			return "", false
		}
		return string(b), true
	}
	if len(b)%2 != 0 {
		return "", false
	}
	var out bytes.Buffer
	for i := 2; i < len(b); i += 2 {
		r := rune(order.Uint16(b[i:]))
		if r == 0 {
			return "", false
		}
		if utf16.IsSurrogate(r) {
			i += 2
			if i >= len(b) {
				return "", false
			}
			r = utf16.DecodeRune(r, rune(order.Uint16(b[i:])))
			if r == utf8.RuneError {
				return "", false
			}
		}
		out.WriteRune(r)
	}
	return out.String(), true
}

func encodeText(text string, order binary.ByteOrder) []byte {
	if order == nil {
		return []byte(text)
	}
	b := make([]byte, 2, len(text)+2)
	order.PutUint16(b, 0xfeff)
	for _, u := range utf16.Encode([]rune(text)) {
		b = append(b, 0, 0)
		order.PutUint16(b[len(b)-2:], u)
	}
	return b
}
