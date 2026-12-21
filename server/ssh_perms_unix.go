//go:build !windows

package main

import "os"

func sshPrivateFile(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0077 == 0
}
func restrictSSHFile(path string) error { return os.Chmod(path, 0600) }
