//go:build !windows

package main

import (
	"os"
	"syscall"
)

// seOwnerOK: Secure Enclave 도우미 파일 주인이 나 또는 root인가(1.3.0 ⑧).
func seOwnerOK(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	uid := uint32(os.Getuid())
	return st.Uid == uid || st.Uid == 0
}
