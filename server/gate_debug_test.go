//go:build gatedebug

package main

import "testing"

// gatedebug 빌드: 허용 꼴만 받는다.
func TestGateTestOriginDebugBuild(t *testing.T) {
	t.Setenv("RAILPUNCH_GATE_TEST_ORIGIN", "https://t1.railpunch-edge.workers.dev")
	if gateTestOrigin() != "https://t1.railpunch-edge.workers.dev" {
		t.Fatal("시험 RP를 받지 않음")
	}
	t.Setenv("RAILPUNCH_GATE_TEST_ORIGIN", "https://evil.example")
	if gateTestOrigin() != "" {
		t.Fatal("허용 목록 밖을 받음")
	}
}
