package main

import (
	"strings"
	"unicode"
)

const snippetMax = 240

// wikiSnippet: 본문에서 q(소문자)가 처음 맞은 줄과 앞뒤 한 줄을 합쳐 240자 안으로 자르고, 조각 안의 맞은 자리를 모두 돌려준다.
// 자리는 글자(코드 포인트) 단위 [시작, 끝). 본문에 없고 제목만 맞으면 첫 줄들을 조각으로 주고 hits는 비운다.
func wikiSnippet(body, q string) (string, [][2]int) {
	qr := []rune(q)
	if len(qr) == 0 {
		return "", nil
	}
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	at := -1
	for i, l := range lines {
		if indexFold([]rune(l), qr, 0) >= 0 {
			at = i
			break
		}
	}
	if at < 0 { // 제목만 맞음: 빈 줄이 아닌 처음 두 줄
		var head []string
		for _, l := range lines {
			if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "---") {
				head = append(head, t)
				if len(head) == 2 {
					break
				}
			}
		}
		return clipRunes(strings.Join(head, "\n"), snippetMax), nil
	}
	from, to := max(at-1, 0), min(at+2, len(lines))
	for from < at && strings.TrimSpace(lines[from]) == "" {
		from++
	}
	for to > at+1 && strings.TrimSpace(lines[to-1]) == "" {
		to--
	}
	sn := []rune(strings.Join(lines[from:to], "\n"))
	// 맞은 줄의 첫 맞은 자리가 보이게 240자 창을 고른다
	first := indexFold(sn, qr, len([]rune(strings.Join(lines[from:at], "\n")))+boolInt(at > from))
	pre, post := false, false
	if len(sn) > snippetMax {
		start := first - (snippetMax-len(qr))/2
		start = max(0, min(start, len(sn)-snippetMax))
		pre, post = start > 0, start+snippetMax < len(sn)
		sn = sn[start : start+snippetMax]
	}
	var out []rune
	off := 0
	if pre {
		out, off = append(out, '…'), 1
	}
	out = append(out, sn...)
	if post {
		out = append(out, '…')
	}
	var hits [][2]int
	for i := 0; ; {
		j := indexFold(sn, qr, i)
		if j < 0 {
			break
		}
		hits = append(hits, [2]int{j + off, j + off + len(qr)})
		i = j + len(qr)
	}
	return string(out), hits
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// indexFold: 글자 단위로 대소문자를 가리지 않고 찾는다(소문자로 바꿔도 글자 수가 그대로라 자리가 어긋나지 않는다).
func indexFold(s, q []rune, from int) int {
	for i := max(from, 0); i+len(q) <= len(s); i++ {
		ok := true
		for k, r := range q {
			if unicode.ToLower(s[i+k]) != r {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}
