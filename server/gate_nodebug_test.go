//go:build !gatedebug

package main

import "testing"

// 보통 빌드(gatedebug 아님)는 환경 변수가 있어도 시험 worker를 RP로 받지 않는다.
func TestGateTestOriginOffInNormalBuild(t *testing.T) {
	t.Setenv("RAILPUNCH_GATE_TEST_ORIGIN", "https://t1.railpunch-edge.workers.dev")
	if gateTestOrigin() != "" {
		t.Fatal("보통 빌드가 시험 RP를 받음")
	}
}
