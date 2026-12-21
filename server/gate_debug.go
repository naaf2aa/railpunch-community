//go:build gatedebug

package main

import "os"

// gateTestOrigin: 시험 worker origin(gatedebug 빌드에서만). RAILPUNCH_GATE_TEST_ORIGIN=https://<이름>.railpunch-edge.workers.dev
// 꼴이 아니면 받지 않는다. 배포판(release-mac.sh)은 이 태그를 쓰지 않으므로 이 파일이 들어가지 않는다.
func gateTestOrigin() string {
	v := os.Getenv("RAILPUNCH_GATE_TEST_ORIGIN")
	if _, ok := gateTestOriginOK(v); ok {
		return v
	}
	return ""
}
