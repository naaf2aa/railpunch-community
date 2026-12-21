package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var errRecoveryChanged = errors.New("작업 상태가 바뀌었습니다. 미리 보기를 다시 확인하세요")

// 적용하려는 내용을 먼저 같은 파일 시스템에 준비한다. 기존 파일은 바로 덮지 않고
// 분리한 뒤 다시 대조한다. 경합으로 새로 생긴 경로에는 절대 덮어쓰지 않는다.
func restoreVerified(ctx context.Context, top, rel, before, after string, storage *os.Root) (applied bool, failure error) {
	if before == "" || after == "" || before == after || !filepath.IsLocal(rel) || filepath.Clean(rel) != rel {
		return false, errRecoveryChanged
	}
	// 경로를 검사할 때 연 폴더에서만 파일을 조작한다.
	root, err := openLocalDir(top, filepath.Dir(rel), false, 0)
	if err != nil {
		return false, err
	}
	defer root.Close()
	full := filepath.Base(rel)
	stamp := func(p string) string { return stampFile(p, root.Lstat, root.Open) }
	if stamp(full) != before {
		return false, errRecoveryChanged
	}
	scratch := ".railpunch-recovery-" + randHex(16)
	if err = root.Mkdir(scratch, 0700); err != nil {
		return false, err
	}
	defer root.Remove(scratch) // 분리한 원본이 남아 있으면 삭제하지 않는다.
	staged := filepath.Join(scratch, "new")
	old := filepath.Join(scratch, "previous")
	if after != "deleted" {
		mode, oid, ok := strings.Cut(after, " ")
		if !ok || (mode != "100644" && mode != "100755") {
			return false, errRecoveryChanged
		}
		perm := os.FileMode(0600)
		if st, e := root.Lstat(full); e == nil {
			perm = st.Mode().Perm()
		}
		if mode == "100755" {
			perm |= 0100
		} else {
			perm &^= 0111
		}
		output, e := root.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if e != nil {
			return false, e
		}
		defer root.Remove(staged)
		cmd := exec.CommandContext(ctx, "git", "-C", top, "cat-file", "blob", oid)
		cmd.Stdout = output
		e = cmd.Run()
		closeErr := output.Close()
		if e != nil || closeErr != nil || stamp(staged) != after {
			return false, errRecoveryChanged
		}
	}
	if ctx.Err() != nil || stamp(full) != before {
		return false, errRecoveryChanged
	}
	if before != "deleted" {
		if err = root.Rename(full, old); err != nil {
			return false, err
		}
		defer func() {
			// 다른 작성자가 원래 경로를 선점했다면 보관한 파일도 그대로 남긴다.
			if !applied && root.Link(old, full) == nil {
				_ = root.Remove(old)
			}
		}()
		if stamp(old) != before {
			return false, errRecoveryChanged
		}
		if storage == nil {
			return false, errRecoveryChanged
		}
		if err = retainRecoveryOriginal(root, old, storage, before); err != nil {
			return false, err
		}
	}
	if after != "deleted" {
		if err = root.Link(staged, full); err != nil {
			return false, err
		}
	}
	// 링크 성공(또는 삭제 대상 분리) 뒤에는 정리 오류와 적용 결과를 구별한다.
	applied = true
	if before != "deleted" {
		// 늦은 쓰기는 별도로 연결해 둔 보존본에도 반영된다.
		if err = root.Remove(old); err != nil {
			return true, err
		}
	}
	if stamp(full) != after {
		return true, errRecoveryChanged
	}
	return true, nil
}
