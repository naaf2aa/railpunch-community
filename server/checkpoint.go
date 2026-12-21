package main

// 요청 시작점(12/6 S39, 한도로 끊긴 일 처리). 사용자 브랜치·index·stash 목록은 건드리지 않는다.
//   - 찍기: 임시 index(GIT_INDEX_FILE)에 HEAD를 읽고 작업 폴더 전체를 add -A(.gitignore 존중, 추적 안 된 파일 포함)한 뒤
//     write-tree → commit-tree(-p HEAD)로 떠 있는 커밋을 만들어 refs/railpunch/<종류>/<티켓>에 둔다.
//   - 종류: start(요청 시작), before-revert(되돌리기 직전, 다시 되돌릴 수 있게).
//   - git 저장소가 아니거나 실패하면 「시작점 없음」(빈 값). 오래 걸리면(20초) 포기한다.
//   - 추적 안 된 파일은 하나 10MB, 합계 200MB까지만 넣는다. 넘는 것은 빼고 「시작점에 빠진 파일 N개」로 알린다.
//     뺀 파일 이름은 그 커밋 메시지에 「skipped: <경로>」로 적어 두고(최대 2000개), 되돌릴 때 지우지 않는다
//     (시작점에는 없지만 그때 이미 있던 파일이라, 나중 상태와 견주면 「새로 생김」으로 보이기 때문).
//   - 민감한 파일(.env, 키 파일 등, recover.go sensitiveName)은 넣지 않는다(12/14). 모든 스냅숏이 같은 규칙이라
//     비교·되돌리기에도 나오지 않는다. 그래도 화면·로그·넘기기 글에는 파일 이름만 내고 내용은 내지 않는다.
//     ref는 refs/railpunch/ 아래라 보통 push에 실리지 않지만 `git push --mirror`는 싣는다(README).
//   - 14일 지난 ref는 지운다(pruneCheckpoints, 남은 객체 정리는 git gc 몫).
//   - 되돌리기: 승인 범위와 실제 파일 지문을 다시 확인해 시작점 내용으로 복원(index는 그대로),
//     시작점 뒤에 생긴 파일은 지운다. 무시(.gitignore)되는 파일은 건드리지 않는다.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var refNameRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,40}$`)

func gitRun(ctx context.Context, dir string, env []string, stdin []byte, args ...string) (string, error) {
	// git -C ""는 서버의 현재 폴더를 사용하므로 복구 대상이 없을 때는 실행하지 않는다.
	if dir == "" {
		return "", errors.New("Git 작업 폴더가 없습니다")
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), append([]string{"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0"}, env...)...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v %s", args[0], err, clip(se.String(), 160))
	}
	if bytes.HasSuffix(so.Bytes(), []byte{0}) {
		return so.String(), nil
	}
	return strings.TrimSpace(so.String()), nil
}

// gitTop: dir이 들어 있는 저장소 맨 위. 저장소가 아니면 "".
func gitTop(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	top, err := gitRun(ctx, dir, nil, nil, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return ""
	}
	return filepath.FromSlash(top)
}

const checkpointKeep = 14 * 24 * time.Hour

// 시작점에 넣는 추적 안 된 파일 상한(시험이 줄여 쓴다)
var (
	snapFileMax  int64 = 10 << 20
	snapTotalMax int64 = 200 << 20
)

// gitSnapshot: 작업 폴더 전체를 떠 있는 커밋으로 찍는다(사용자 index와 따로). skipped = 상한 넘어 뺀 추적 안 된 파일 수.
func gitSnapshot(top, msg string, filters ...recoveryExclude) (commit string, skipped int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tmp, err := os.CreateTemp("", "railpunch-index-")
	if err != nil {
		return "", 0, err
	}
	tmp.Close()
	os.Remove(tmp.Name()) // git이 새로 만들게(빈 파일은 깨진 index로 본다)
	defer os.Remove(tmp.Name())
	env := []string{"GIT_INDEX_FILE=" + tmp.Name()}
	head, herr := gitRun(ctx, top, nil, nil, "rev-parse", "--verify", "-q", "HEAD")
	if herr == nil && head != "" {
		if _, err := gitRun(ctx, top, env, nil, "read-tree", head); err != nil {
			return "", 0, err
		}
	}
	// add -u 전에 임시 index에서 민감한 경로를 빼야 새 내용이 Git 객체로 남지 않는다.
	tracked, err := gitRun(ctx, top, env, nil, "ls-files", "-z")
	if err != nil {
		return "", 0, err
	}
	var excluded []string
	for _, p := range strings.Split(tracked, "\x00") {
		if p != "" && recoveryExcluded(top, p, filters) {
			excluded = append(excluded, p)
		}
	}
	if len(excluded) > 0 {
		if _, err := gitRun(ctx, top, env, []byte(strings.Join(excluded, "\x00")+"\x00"), "update-index", "--force-remove", "-z", "--stdin"); err != nil {
			return "", 0, err
		}
	}
	// 임시 index를 기준으로 stage에만 추가한 파일도 함께 찾는다.
	if _, err := gitRun(ctx, top, env, nil, "add", "-u"); err != nil {
		return "", 0, err
	}
	out, err := gitRun(ctx, top, env, nil, "ls-files", "-o", "--exclude-standard", "-z")
	if err != nil {
		return "", 0, err
	}
	var keep, skippedPaths []string
	total := int64(0)
	for _, p := range strings.Split(out, "\x00") {
		if p == "" || strings.HasSuffix(p, "/") || recoveryExcluded(top, p, filters) { // 민감한 파일은 시작점에 넣지 않는다(recover.go)
			continue
		}
		fi, e := os.Lstat(filepath.Join(top, filepath.FromSlash(p)))
		if e != nil {
			continue
		}
		if fi.Size() > snapFileMax || total+fi.Size() > snapTotalMax {
			skipped++
			if len(skippedPaths) < 2000 {
				skippedPaths = append(skippedPaths, p)
			}
			continue
		}
		total += fi.Size()
		keep = append(keep, p)
	}
	if len(keep) > 0 {
		spec := []byte(strings.Join(keep, "\x00") + "\x00")
		if _, err := gitRun(ctx, top, env, spec, "--literal-pathspecs", "add", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", 0, err
		}
	}
	tree, err := gitRun(ctx, top, env, nil, "write-tree")
	if err != nil {
		return "", 0, err
	}
	for _, p := range skippedPaths {
		msg += "\nskipped: " + strings.ReplaceAll(p, "\n", " ")
	}
	args := []string{"-c", "user.name=Railpunch", "-c", "user.email=railpunch@localhost", "commit-tree", tree, "-m", msg}
	if head != "" {
		args = append(args, "-p", head)
	}
	commit, err = gitRun(ctx, top, nil, nil, args...)
	return commit, skipped, err
}

func railRef(kind, ticket string) string { return "refs/railpunch/" + kind + "/" + ticket }

// saveCheckpoint: 시작점(또는 되돌리기 직전)을 찍어 ref에 둔다. 저장소가 아니면 ("", 0, nil) = 「시작점 없음」.
func saveCheckpoint(dir, kind, ticket string, filters ...recoveryExclude) (string, int, error) {
	if !sessionIDOK(ticket) || len(ticket) > 255 {
		return "", 0, errors.New("티켓 번호가 올바르지 않습니다")
	}
	top := gitTop(dir)
	if top == "" {
		return "", 0, nil
	}
	c, skipped, err := gitSnapshot(top, fmt.Sprintf("railpunch %s %s", kind, ticket), filters...)
	if err != nil {
		return "", 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := gitRun(ctx, top, nil, nil, "update-ref", railRef(kind, ticket), c); err != nil {
		return "", 0, err
	}
	return c, skipped, nil
}

// pruneCheckpoints: 저장소의 refs/railpunch/ 중 만든 지 14일 넘은 것을 지운다(살아 있는 티켓 것은 남긴다).
func pruneCheckpoints(dir string, alive map[string]bool, now time.Time) int {
	top := gitTop(dir)
	if top == "" {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := gitRun(ctx, top, nil, nil, "for-each-ref", "--format=%(refname) %(committerdate:unix)", "refs/railpunch/")
	if err != nil {
		return 0
	}
	pruneRecoveryOriginals(ctx, top, now)
	n := 0
	for _, line := range strings.Split(out, "\n") {
		ref, ts, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		sec, _ := strconv.ParseInt(ts, 10, 64)
		if alive[filepath.Base(ref)] || now.Sub(time.Unix(sec, 0)) < checkpointKeep {
			continue
		}
		if _, err := gitRun(ctx, top, nil, nil, "update-ref", "-d", ref); err == nil {
			n++
		}
	}
	return n
}

// changedSince: 시작점 커밋 이후 바뀐 파일(상태 글자 A·M·D 등과 경로). 지금 작업 폴더를 찍어 견준다.
type changedFile struct {
	Status string `json:"status"`
	Path   string `json:"path"`
}

func changedSince(dir, base string, filters ...recoveryExclude) ([]changedFile, string, error) {
	return changedSinceTop(gitTop(dir), base, filters...)
}

// 미리보기에서 변경 목록과 소유자 판정에 같은 저장소를 쓴다.
func changedSinceTop(top, base string, filters ...recoveryExclude) ([]changedFile, string, error) {
	if top == "" || base == "" {
		return nil, "", errors.New("시작점이 없습니다")
	}
	now, _, err := gitSnapshot(top, "railpunch now", filters...)
	if err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := gitRun(ctx, top, nil, nil, "diff", "--name-status", "--no-renames", "-z", base, now)
	if err != nil {
		return nil, "", err
	}
	var list []changedFile
	parts := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		if recoveryExcluded(top, parts[i+1], filters) {
			continue
		}
		list = append(list, changedFile{parts[i], parts[i+1]})
	}
	return list, now, nil
}

// revertWorktree: 시작점 이후 바뀐 파일을 시작점 내용으로 되돌린다. 먼저 지금 상태를 before-revert로 찍어 둔다.
// 돌려주는 값: 되돌리기 직전 커밋(다시 되돌릴 때 base로 쓴다), 바뀐 파일 수.
func revertWorktree(dir, base, ticket string) (string, int, error) {
	before, done, err := revertPaths(dir, base, ticket, "", nil)
	return before, len(done), err
}

// countSensitive: 시작점에서 뺀 민감한 파일 수(이름은 내지 않는다).
func countSensitive(dir string, filters ...recoveryExclude) int {
	top := gitTop(dir)
	if top == "" {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := gitRun(ctx, top, nil, nil, "ls-files", "-c", "-o", "--exclude-standard", "-z")
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range strings.Split(out, "\x00") {
		if p != "" && recoveryExcluded(top, p, filters) {
			n++
		}
	}
	return n
}

// revertPaths: revertWorktree에 고를 파일(allow, nil이면 모두)을 더한 것. done = 되돌린 파일(저장소 기준 상대 경로).
func revertPaths(dir, base, ticket, expected string, allow func(rel string) bool) (string, []string, error) {
	return restoreSelection(dir, base, ticket, expected, allow, "before-revert")
}

func restoreSelection(dir, base, ticket, expected string, allow func(string) bool, kind string, filters ...recoveryExclude) (string, []string, error) {
	top := gitTop(dir)
	if top == "" || base == "" {
		return "", nil, errors.New("시작점이 없어 되돌릴 수 없습니다")
	}
	before, _, err := saveCheckpoint(dir, kind, ticket, filters...)
	if err != nil {
		return "", nil, fmt.Errorf("되돌리기 전 상태를 남기지 못했습니다: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if expected != "" {
		if _, err := gitRun(ctx, top, nil, nil, "diff", "--quiet", expected, before); err != nil {
			return "", nil, errors.New("미리 보기 뒤 파일이 바뀌었습니다. 다시 확인하세요")
		}
	}
	out, err := gitRun(ctx, top, nil, nil, "diff", "--name-status", "--no-renames", "-z", base, before)
	if err != nil {
		return before, nil, err
	}
	parts := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	keepFiles := map[string]bool{} // 시작점에서 상한으로 뺀 파일: 지우지 않는다
	if body, err := gitRun(ctx, top, nil, nil, "log", "-1", "--format=%B", base); err == nil {
		for _, line := range strings.Split(body, "\n") {
			if p, ok := strings.CutPrefix(line, "skipped: "); ok {
				keepFiles[p] = true
			}
		}
	}
	var paths, done []string
	for i := 0; i+1 < len(parts); i += 2 {
		st, p := parts[i], parts[i+1]
		if recoveryExcluded(top, p, filters) || !filepath.IsLocal(p) || (allow != nil && !allow(p)) || (st == "A" && (keepFiles[p] || strings.ContainsAny(p, "\r\n"))) {
			continue
		}
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		return before, nil, nil
	}
	expectedFiles, err := gitEditStamps(ctx, top, before, paths)
	if err != nil {
		return before, nil, err
	}
	target, err := gitEditStamps(ctx, top, base, paths)
	if err != nil {
		return before, nil, err
	}
	storage, err := recoveryOriginals(ctx, top, true)
	if err != nil {
		return before, nil, err
	}
	defer storage.Close()
	var failed error
	for _, p := range paths {
		applied, err := restoreVerified(ctx, top, p, expectedFiles[p], target[p], storage)
		if applied {
			done = append(done, p)
		}
		if err != nil {
			failed = err
		}
	}
	return before, done, failed
}
