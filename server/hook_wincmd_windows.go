package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// shortPathName: 8.3 짧은 경로. 볼륨에서 8.3이 꺼졌거나 실패하면 "" 또는 긴 경로 그대로(호출한 쪽이 다시 검사한다).
func shortPathName(p string) string {
	in, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return ""
	}
	n, err := syscall.GetShortPathName(in, nil, 0)
	if err != nil || n == 0 {
		return ""
	}
	buf := make([]uint16, n)
	n, err = syscall.GetShortPathName(in, &buf[0], n)
	if err != nil || n == 0 || int(n) > len(buf) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// hookAliasExe: 8.3 이름이 없을 때 쓰는 안전한 별칭 경로(R35 B6).
// 사용자 전용 %LOCALAPPDATA%\Railpunch\hook\<실행 파일 폴더 해시 12자> 를 그 폴더로 잇는 디렉터리 연결(junction)로 만들고
// <연결>\<실행 파일 이름>을 돌려준다. 연결은 실행할 때 풀리므로 업데이트로 바뀐 실행 파일도 그대로 가리킨다.
//   - 명령 글에 들어가는 것은 LocalAppData + 고정 글자 + 16진수뿐이다(실행 파일 경로를 글에 끼우지 않는다).
//   - LocalAppData는 그 사용자만 쓸 수 있어 다른 사용자가 연결을 바꿔 끼울 수 없다. PATH·스크립트·실행 정책과 무관하다.
//   - 같은 파일(볼륨·파일 번호)을 가리키는지 확인한 뒤에만 쓴다. 아니면 그 자리가 디렉터리 연결일 때만 지우고 다시 만든다.
//     보통 파일·폴더·다른 종류 링크가 있으면 건드리지 않고 "".
//   - 만들 수 없으면(LocalAppData 경로도 안전하지 않음, 네트워크 경로, 실행 파일 이름에 특수 글자 등) "".
func hookAliasExe(exe string) string {
	base, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil || base == "" {
		return ""
	}
	dir := filepath.Dir(exe)
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dir))))
	link := filepath.Join(base, "Railpunch", "hook", hex.EncodeToString(sum[:6]))
	alias := filepath.Join(link, filepath.Base(exe))
	if !hookPathSafe(winSlash(alias)) {
		return ""
	}
	want, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	same := func() bool {
		fi, err := os.Stat(alias)
		return err == nil && os.SameFile(fi, want)
	}
	if same() {
		return alias
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		return ""
	}
	switch hookLinkKind(link) {
	case linkJunction:
		if err := os.Remove(link); err != nil {
			return ""
		}
	case linkOther:
		return ""
	}
	_ = createJunction(link, dir)
	if same() { // 다른 서버가 동시에 만든 경우도 여기서 받아들인다
		return alias
	}
	return ""
}

const (
	linkNone = iota
	linkJunction
	linkOther
)

// hookLinkKind: 그 자리에 아무것도 없으면 linkNone, 디렉터리 연결(mount point)이면 linkJunction, 그 밖(확인 실패 포함)은 linkOther.
func hookLinkKind(p string) int {
	if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
		return linkNone
	}
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return linkOther
	}
	var fd windows.Win32finddata
	h, err := windows.FindFirstFile(name, &fd)
	if err != nil {
		return linkOther
	}
	windows.FindClose(h)
	const want = windows.FILE_ATTRIBUTE_DIRECTORY | windows.FILE_ATTRIBUTE_REPARSE_POINT
	if fd.FileAttributes&want == want && fd.Reserved0 == windows.IO_REPARSE_TAG_MOUNT_POINT {
		return linkJunction
	}
	return linkOther
}

// createJunction: link(새 빈 폴더)를 target 폴더로 잇는 mount point 재분석 지점. 관리자 권한·개발자 모드가 필요 없다.
func createJunction(link, target string) error {
	target, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if strings.HasPrefix(target, `\\?\`) && !strings.HasPrefix(target, `\\?\UNC\`) {
		target = target[4:]
	}
	if len(target) < 3 || target[1] != ':' || target[2] != '\\' {
		return errors.New("junction: 로컬 드라이브 경로가 아님")
	}
	sub := utf16.Encode([]rune(`\??\` + target))
	prn := utf16.Encode([]rune(target))
	subB, prnB := len(sub)*2, len(prn)*2
	dataLen := 8 + subB + 2 + prnB + 2
	buf := make([]byte, 8+dataLen)
	if len(buf) > windows.MAXIMUM_REPARSE_DATA_BUFFER_SIZE {
		return errors.New("junction: 경로가 너무 김")
	}
	le := binary.LittleEndian
	le.PutUint32(buf[0:], windows.IO_REPARSE_TAG_MOUNT_POINT)
	le.PutUint16(buf[4:], uint16(dataLen))
	le.PutUint16(buf[8:], 0)
	le.PutUint16(buf[10:], uint16(subB))
	le.PutUint16(buf[12:], uint16(subB+2))
	le.PutUint16(buf[14:], uint16(prnB))
	off := 16
	for _, c := range sub {
		le.PutUint16(buf[off:], c)
		off += 2
	}
	off += 2
	for _, c := range prn {
		le.PutUint16(buf[off:], c)
		off += 2
	}

	if err := os.Mkdir(link, 0o700); err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(link)
	if err != nil {
		_ = os.Remove(link)
		return err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		_ = os.Remove(link)
		return err
	}
	var n uint32
	err = windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &buf[0], uint32(len(buf)), nil, 0, &n, nil)
	windows.CloseHandle(h)
	if err != nil {
		_ = os.Remove(link)
	}
	return err
}
