//go:build !gatedebug

package main

// gateTestOrigin: 보통 빌드는 시험 worker를 RP로 받지 않는다(gate_debug.go).
func gateTestOrigin() string { return "" }
