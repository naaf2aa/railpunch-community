//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 시험용 보관 주소. 안전한 폴더 안의 없는 소켓 = 프로세스 없음.
// macOS 유닉스 소켓 주소는 104바이트까지라 t.TempDir(길다)을 쓰지 않고 /tmp 아래 짧은 폴더를 쓴다.
func testGoneSock(t *testing.T, id string) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "rpr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return filepath.Join(d, "h.sock")
}

// 소켓 폴더 자리가 파일이면 attachHeld는 「없음·거부」가 아닌 오류를 돌려준다 = 일시 오류.
func testTransientSock(dir string) string {
	bad := filepath.Join(dir, "bad")
	_ = os.WriteFile(bad, []byte("x"), 0o600)
	return filepath.Join(bad, "h.sock")
}
