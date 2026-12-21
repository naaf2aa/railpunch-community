//go:build !darwin && !linux

package main

import (
	"os"
	"path/filepath"
)

func linkOriginal(from *os.Root, old string, to *os.Root, name string) error {
	return os.Link(filepath.Join(from.Name(), old), filepath.Join(to.Name(), name))
}
