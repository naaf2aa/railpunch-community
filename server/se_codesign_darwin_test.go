//go:build darwin && cgo

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// ⑥ 감사: 팀 서명 서버는 주인이 나이고 0755인 가짜(ad hoc·서명 없음) 도우미를 띄우지 않는다.
func TestSEHelperSigRejectsFake(t *testing.T) {
	p := filepath.Join(t.TempDir(), seHelperName)
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho '{\"sig\":\"\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := seCheckHelperFile(p); err != nil {
		t.Fatalf("파일 검사는 통과해야 함(서명 검사를 따로 보려고): %v", err)
	}
	old := seSelfTeamFn
	seSelfTeamFn = func() (string, error) { return "TEST123456", nil }
	t.Cleanup(func() { seSelfTeamFn = old })
	if err := seCheckHelperSig(p); err == nil {
		t.Fatal("서명 없는 가짜 도우미를 받음")
	}
	// 실제 서명된 Apple 실행 파일도 identifier·팀이 다르면 거부
	if err := seCheckHelperSig("/bin/ls"); err == nil {
		t.Fatal("다른 identifier·팀을 받음")
	}
	seSelfTeamFn = func() (string, error) { return `X" or anchor apple`, nil }
	if err := seCheckHelperSig("/bin/ls"); err == nil {
		t.Fatal("팀 ID 모양 검사 없음")
	}
	// 개발판(ad hoc 서버): 서명 검사는 건너뛰고 파일 검사만
	seSelfTeamFn = func() (string, error) { return "", nil }
	if err := seCheckHelperSig(p); err != nil {
		t.Fatalf("개발판 %v", err)
	}
}
