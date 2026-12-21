package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 편집기에 열린 원본은 이름이 바뀐 뒤에도 저장될 수 있다. 작업 폴더에서는
// 분리하고 Git 관리 폴더 안에서 시작점과 같은 기간 동안 기존 파일 자체를 유지한다.
func recoveryOriginals(ctx context.Context, top string, create bool) (*os.Root, error) {
	dir, err := gitRun(ctx, top, nil, nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(dir) {
		return nil, errLocalPath
	}
	root, err := openLocalDir(dir, "railpunch-originals", create, 0700)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm()&0077 != 0 && filepath.Separator == '/' {
		root.Close()
		return nil, errLocalPath
	}
	return root, nil
}

func retainRecoveryOriginal(root *os.Root, old string, storage *os.Root, before string) error {
	info, err := root.Lstat(old)
	if err != nil || !info.Mode().IsRegular() {
		return errRecoveryChanged
	}
	name := strconv.FormatInt(time.Now().Unix(), 10) + "-" + strings.ReplaceAll(before, " ", "-") + "-" + randHex(12)
	if err = linkOriginal(root, old, storage, name); err != nil {
		return err
	}
	saved, err := storage.Lstat(name)
	if err != nil || !os.SameFile(info, saved) || !saved.Mode().IsRegular() {
		return errRecoveryChanged
	}
	return nil
}

var recoveryFileName = regexp.MustCompile(`^([0-9]{10,})-(100644|100755)-([0-9a-f]{40})-[0-9a-f]{24}$`)

func pruneRecoveryOriginals(ctx context.Context, top string, now time.Time) {
	dir, err := recoveryOriginals(ctx, top, false)
	if err != nil {
		return
	}
	defer dir.Close()
	f, err := dir.Open(".")
	if err != nil {
		return
	}
	defer f.Close()
	for ctx.Err() == nil {
		entries, readErr := f.ReadDir(100)
		for _, entry := range entries {
			m := recoveryFileName.FindStringSubmatch(entry.Name())
			if m == nil {
				continue
			}
			sec, err := strconv.ParseInt(m[1], 10, 64)
			if err != nil || now.Sub(time.Unix(sec, 0)) < checkpointKeep {
				continue
			}
			// 분리 후 쓰기가 있었거나 내용을 확인할 수 없는 보존본은 지우지 않는다.
			if stampFile(entry.Name(), dir.Lstat, dir.Open) == m[2]+" "+m[3] {
				_ = dir.Remove(entry.Name())
			}
		}
		if readErr != nil {
			return
		}
	}
}
