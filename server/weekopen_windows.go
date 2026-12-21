//go:build windows

package main

import "os"

// weekOpenFile: Windows에는 O_NOFOLLOW가 없다. 부르는 쪽(localRegularWith)이 Lstat으로 링크·일반 파일 아님을 거절하고, 연 뒤 SameFile로 같은 파일인지 본다.
func weekOpenFile(dir *os.Root, name string) (*os.File, error) {
	return dir.Open(name)
}

// weekOpenRoot: Windows는 Lstat으로 링크·폴더 아님을 거절한 뒤 연다(weekRootDir).
func weekOpenRoot(p string) (*os.Root, error) {
	if err := weekRootDir(p); err != nil {
		return nil, err
	}
	return os.OpenRoot(p)
}
