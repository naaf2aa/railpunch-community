package main

// 시험 빌드에서는 시험용 키체인 파일(kcPath)이 없으면 사용자 키체인을 건드리지 않는다(keychain.go kcTestBlocked).
func init() { kcNoUserKC = true }
