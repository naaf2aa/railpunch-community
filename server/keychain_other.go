//go:build !darwin

package main

// macOS가 아닌 곳: 키체인이 없다. 위키 열쇠는 파일(0600)로 둔다(wiki_seal.go).

const kcAvailable = false

func kcGetC(svc, acct string) ([]byte, error)           { return nil, errKCUnavailable }
func kcPutC(svc, acct, label string, data []byte) error { return errKCUnavailable }
func kcDelC(svc, acct string) error                     { return errKCUnavailable }
