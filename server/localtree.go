package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var (
	errLocalPath = errors.New("자료 폴더 안의 일반 경로만 쓸 수 있습니다")
	errLocalLink = errors.New("바로가기 파일이나 폴더는 쓸 수 없습니다")
)

// localTree는 신뢰하는 기준 폴더에서 자료 폴더와 그 하위 경로를 연다.
type localTree struct {
	base string
	root string
}

func localRel(base, path string) (string, error) {
	rel, err := filepath.Rel(base, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errLocalPath
	}
	return rel, nil
}

func openLocalDir(base, rel string, create bool, perm os.FileMode) (*os.Root, error) {
	if !filepath.IsLocal(rel) {
		return nil, errLocalPath
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	return localWalk(root, rel, create, perm)
}

// localWalk: 이미 연 root에서 rel의 폴더를 링크 없이 한 단계씩 연다. root는 넘겨받아 닫는다(실패해도).
func localWalk(root *os.Root, rel string, create bool, perm os.FileMode) (*os.Root, error) {
	if !filepath.IsLocal(rel) {
		root.Close()
		return nil, errLocalPath
	}
	if rel == "." {
		return root, nil
	}
	for part := range strings.SplitSeq(rel, string(os.PathSeparator)) {
		next, err := localChildDir(root, part, create, perm)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

func localChildDir(root *os.Root, name string, create bool, perm os.FileMode) (*os.Root, error) {
	info, err := root.Lstat(name)
	if create && os.IsNotExist(err) {
		if err := root.Mkdir(name, perm); err != nil && !os.IsExist(err) {
			return nil, err
		}
		info, err = root.Lstat(name)
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, errLocalLink
	}
	if !info.IsDir() {
		return nil, errLocalPath
	}
	child, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := child.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		child.Close()
		return nil, errLocalPath
	}
	return child, nil
}

func (t localTree) dir(path string, create bool) (*os.Root, error) {
	if t.base == "" || t.root == "" {
		return nil, errLocalPath
	}
	if _, err := localRel(t.root, path); err != nil {
		return nil, err
	}
	rel, err := localRel(t.base, path)
	if err != nil {
		return nil, err
	}
	return openLocalDir(t.base, rel, create, 0o700)
}

func (t localTree) parent(path string, create bool) (*os.Root, error) {
	return t.dir(filepath.Dir(path), create)
}

func (t localTree) stat(path string) (os.FileInfo, error) {
	if filepath.Clean(path) == filepath.Clean(t.root) {
		dir, err := t.dir(path, false)
		if err != nil {
			return nil, err
		}
		defer dir.Close()
		return dir.Stat(".")
	}
	dir, err := t.parent(path, false)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat(filepath.Base(path))
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, errLocalLink
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return nil, errLocalPath
		}
	}
	return info, err
}

func localRegular(dir *os.Root, name string) (*os.File, os.FileInfo, error) {
	return localRegularWith(dir, name, (*os.Root).Open)
}

// localRegularWith: localRegular와 같되 여는 방법을 고른다(weekopen_*.go: 링크를 따라가지 않고, Unix는 막히지 않게).
func localRegularWith(dir *os.Root, name string, open func(*os.Root, string) (*os.File, error)) (*os.File, os.FileInfo, error) {
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errLocalLink
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errLocalPath
	}
	f, err := open(dir, name)
	if err != nil {
		return nil, nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		f.Close()
		return nil, nil, errLocalPath
	}
	return f, opened, nil
}

func (t localTree) read(path string) ([]byte, error) {
	dir, err := t.parent(path, false)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	f, _, err := localRegular(dir, filepath.Base(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func (t localTree) write(path string, data []byte) error {
	dir, err := t.parent(path, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	_, err = localReplace(dir, filepath.Base(path), data, 0o600, nil)
	return err
}

// localReplace는 같은 폴더에 배타적으로 만든 임시 파일을 완전히 쓴 뒤 교체한다.
func localReplace(dir *os.Root, name string, data []byte, mode os.FileMode, expected os.FileInfo) (os.FileInfo, error) {
	tmp := ".railpunch-" + randHex(16) + ".tmp"
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return nil, err
	}
	defer dir.Remove(tmp)
	_, writeErr := f.Write(data)
	info, statErr := f.Stat()
	if err := errors.Join(writeErr, statErr, f.Close()); err != nil {
		return nil, err
	}
	current, err := dir.Lstat(name)
	switch {
	case err == nil && current.Mode()&os.ModeSymlink != 0:
		return nil, errLocalLink
	case err == nil && !current.Mode().IsRegular():
		return nil, errLocalPath
	case err != nil && !os.IsNotExist(err):
		return nil, err
	case expected != nil && (err != nil || !os.SameFile(expected, current) || !expected.ModTime().Equal(current.ModTime()) || expected.Size() != current.Size()):
		return nil, errLocalChanged
	}
	staged, err := dir.Lstat(tmp)
	if err != nil || !os.SameFile(info, staged) {
		return nil, errLocalPath
	}
	if err := dir.Rename(tmp, name); err != nil {
		return nil, err
	}
	if saved, err := dir.Lstat(name); err == nil && os.SameFile(info, saved) {
		info = saved
	}
	return info, nil
}

var errLocalChanged = errors.New("파일이 바뀌었습니다")

func (t localTree) remove(path string) error {
	if _, err := t.stat(path); err != nil {
		return err
	}
	dir, err := t.parent(path, false)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Remove(filepath.Base(path))
}

func (t localTree) rename(src, dst string) error {
	if _, err := t.stat(src); err != nil {
		return err
	}
	dir, err := t.parent(dst, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	if _, err := dir.Lstat(filepath.Base(dst)); !os.IsNotExist(err) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	root, err := t.dir(t.root, false)
	if err != nil {
		return err
	}
	defer root.Close()
	from, _ := localRel(t.root, src)
	to, _ := localRel(t.root, dst)
	return root.Rename(from, to)
}
