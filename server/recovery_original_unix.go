//go:build darwin || linux

package main

import (
	"golang.org/x/sys/unix"
	"os"
	"runtime"
)

func linkOriginal(from *os.Root, old string, to *os.Root, name string) error {
	a, err := from.Open(".")
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := to.Open(".")
	if err != nil {
		return err
	}
	defer b.Close()
	err = unix.Linkat(int(a.Fd()), old, int(b.Fd()), name, 0)
	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
	return err
}
