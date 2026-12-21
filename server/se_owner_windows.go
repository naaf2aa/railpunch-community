//go:build windows

package main

import "os"

// seOwnerOK: Windows에는 Secure Enclave가 없다(1.3.0 ⑧). 늘 거부.
func seOwnerOK(os.FileInfo) bool { return false }
