//go:build !darwin || !cgo

package main

import "errors"

// seCheckHelperSig: Mac(cgo)이 아니면 Secure Enclave 도우미를 쓰지 않는다(1.3.0 ⑧).
func seCheckHelperSig(string) error {
	return errors.New("이 컴퓨터에서는 Secure Enclave를 쓸 수 없습니다")
}
