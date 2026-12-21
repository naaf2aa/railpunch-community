//go:build darwin && !cgo

package main

// macOS 빌드는 cgo가 있어야 한다(키체인 Security 프레임워크). cgo 없이 빌드하면 여기서 일부러 멈춘다.
// 조용히 옛 길(/usr/bin/security)이나 파일 열쇠로 떨어지지 않게 하려는 것이다.
// 교차 빌드(arm64 Mac에서 amd64)는 CGO_ENABLED=1 CC="clang -arch x86_64"를 준다(scripts/release-mac.sh).

var _ = macOS_빌드에는_CGO_ENABLED_1이_필요합니다

const kcAvailable = false

func kcGetC(svc, acct string) ([]byte, error)           { return nil, errKCUnavailable }
func kcPutC(svc, acct, label string, data []byte) error { return errKCUnavailable }
func kcDelC(svc, acct string) error                     { return errKCUnavailable }
