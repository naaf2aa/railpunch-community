package main

import (
	"strings"
	"testing"
)

// 시험용 보관 주소. Windows는 형식(pipeNameRE)에 맞는 이름의 없는 파이프 = 프로세스 없음.
func testGoneSock(t *testing.T, id string) string {
	sum := strings.Repeat("a", 48)
	return pipePrefix + sum
}

// 형식에 어긋난 이름: attachHeld가 「없음·거부」가 아닌 오류(os.ErrInvalid)를 돌려준다 = 일시 오류로 취급.
func testTransientSock(dir string) string { return `\\other\pipe\x` }
