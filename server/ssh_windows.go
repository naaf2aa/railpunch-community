//go:build windows

package main

// Windows는 SSH 원격 세션을 아직 끈다(1.3.0 ①, 보관 프로세스가 없음). 빌드만 되게 한다.

import (
	"errors"
	"os"
)

func openSSHTerminal(state, id string, sp sshSpec, cols, rows uint16) (Terminal, string, error) {
	return nil, "", errors.New("Windows에서는 아직 SSH 원격 세션을 쓸 수 없습니다")
}

func runSSHHolder(a []string) { os.Exit(2) }
