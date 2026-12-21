package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"regexp"
	"syscall"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// 보관 프로세스당 새 파이프를 만들고 상태 파일에 주소를 보존한다.
// Windows의 프로세스 목록으로 부모를 추정하지 않는다.
func sockPath(dir, id string) string { return "" }

const pipePrefix = `\\.\pipe\railpunch-hold-`

var pipeNameRE = regexp.MustCompile("^" + regexp.QuoteMeta(pipePrefix) + "[0-9a-f]{48}$")

type winHoldSpec struct {
	Args       []string
	Cols, Rows uint16
}

func runHolder(a []string) {
	if len(a) != 1 || !pipeNameRE.MatchString(a[0]) {
		os.Exit(2)
	}
	var spec winHoldSpec
	if json.NewDecoder(os.Stdin).Decode(&spec) != nil {
		os.Exit(2)
	}
	os.Stdin.Close()
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		os.Exit(1)
	}
	ln, err := winio.ListenPipe(a[0], &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + me.User.Sid.String() + ")",
		InputBufferSize:    65536, OutputBufferSize: 65536,
	})
	if err != nil {
		os.Exit(1)
	}
	dir, err := os.Getwd()
	if err != nil {
		os.Exit(1)
	}
	term, _, err := openConPTY(spec.Args, dir, os.Environ(), spec.Cols, spec.Rows)
	if err != nil {
		fmt.Fprintln(os.Stdout, "error", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stdout, "ready")
	os.Stdout.Close()
	serveHolder(ln, term, term.Wait, func(x, y uint16) { _ = term.Resize(x, y) }, term.Kill, func() { os.Exit(0) })
}

// 재접속 실패 구간만 고정 문구와 오류 번호로 남긴다. 이름·SID·경로·원문은 쓰지 않는다.
func holdDiag(stage string, err error) {
	var en syscall.Errno
	if errors.As(err, &en) {
		log.Printf("보관 프로세스 재접속 실패: %s (오류 %d)", stage, uint32(en))
		return
	}
	log.Printf("보관 프로세스 재접속 실패: %s", stage)
}

// 보관 프로세스가 끝난 뒤 다른 사용자가 같은 이름으로 만든 파이프에는 입력을 보내지 않는다.
// 서버 프로세스의 토큰을 열 수 없을 때(서버·보관 프로세스가 서로 다른 로그온 세션의 같은 계정,
// 예: 예약 작업이 다른 Local Service)만 파이프 객체의 소유자 SID로 같은 사용자임을 확인한다.
// 소유자가 내 SID가 아니면 거부한다. 다른 오류는 그대로 돌려준다.
func ownPipe(c net.Conn) error {
	f, ok := c.(interface{ Fd() uintptr })
	if !ok {
		holdDiag("파이프 핸들 없음", nil)
		return os.ErrPermission
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		holdDiag("내 토큰 사용자 조회", err)
		return err
	}
	var pid uint32
	if err := windows.GetNamedPipeServerProcessId(windows.Handle(f.Fd()), &pid); err != nil {
		holdDiag("서버 PID 조회", err)
		return err
	}
	owner, err := pipeServerUser(pid)
	if err != nil {
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return err
		}
		holdDiag("프로세스 토큰 접근 거부, 파이프 소유자로 확인", err)
		sd, err := windows.GetSecurityInfo(windows.Handle(f.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if err != nil {
			holdDiag("파이프 소유자 조회", err)
			return err
		}
		o, _, err := sd.Owner()
		if err != nil || o == nil {
			holdDiag("파이프 소유자 읽기", err)
			return os.ErrPermission
		}
		owner = o
	}
	if !sameUser(me.User.Sid, owner) {
		holdDiag("사용자 SID 불일치", nil)
		return os.ErrPermission
	}
	return nil
}

func sameUser(me, owner *windows.SID) bool { return me != nil && owner != nil && me.Equals(owner) }

// pipeServerUser: 파이프 서버 프로세스의 토큰 사용자 SID.
func pipeServerUser(pid uint32) (*windows.SID, error) {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		holdDiag("프로세스 열기", err)
		return nil, err
	}
	defer windows.CloseHandle(p)
	var token windows.Token
	if err = windows.OpenProcessToken(p, windows.TOKEN_QUERY, &token); err != nil {
		holdDiag("프로세스 토큰 열기", err)
		return nil, err
	}
	defer token.Close()
	u, err := token.GetTokenUser()
	if err != nil {
		holdDiag("상대 토큰 사용자 조회", err)
		return nil, err
	}
	return u.User.Sid, nil
}

func attachHeld(sock string) (Terminal, error) {
	if !pipeNameRE.MatchString(sock) {
		holdDiag("파이프 이름 형식", nil)
		return nil, os.ErrInvalid
	}
	timeout := 2 * time.Second
	c, err := winio.DialPipe(sock, &timeout)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			holdDiag("파이프 연결", err)
		}
		return nil, err
	}
	if err = ownPipe(c); err != nil {
		c.Close()
		return nil, err
	}
	return &heldTerm{c: c, r: bufio.NewReaderSize(c, 64*1024), done: make(chan struct{})}, nil
}

// Windows OpenSSH는 연결이 끝날 때 자기 Job에 남은 프로세스를 종료한다.
// SSH가 분리를 허용할 때만 대화형 보관 프로세스를 분리한다. 실제 셸과
// 그 자식은 계속 보관 프로세스가 만든 별도 Job에서 함께 종료된다.
func holderFlags(interactive, ssh bool, limits uint32) uint32 {
	flags := uint32(windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP)
	const required = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if interactive && ssh && limits&required == required {
		flags |= windows.CREATE_BREAKAWAY_FROM_JOB
	}
	return flags
}

// 중첩 Job이 분리를 막으면 cmd.Start가 권한 거부로 실패한다. 이 경우에만,
// 프로세스가 만들어지지 않았으므로 분리 플래그를 빼고 정확히 한 번 다시 시도한다.
func startHolder(flags uint32, start func(uint32) (*exec.Cmd, io.ReadCloser, error)) (*exec.Cmd, io.ReadCloser, error) {
	cmd, out, err := start(flags)
	if err != nil && flags&windows.CREATE_BREAKAWAY_FROM_JOB != 0 && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return start(flags &^ windows.CREATE_BREAKAWAY_FROM_JOB)
	}
	return cmd, out, err
}

func currentJobLimits() uint32 {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return 0
	}
	return info.BasicLimitInformation.LimitFlags
}

func openTerminal(state, id string, args []string, dir string, env []string, cols, rows uint16) (Terminal, string, error) {
	if len(args) == 0 {
		return nil, "", os.ErrInvalid
	}
	if args[0] != "" {
		path, err := nativeProgram(args[0])
		if err != nil {
			return nil, "", err
		}
		args = append([]string{path}, args[1:]...)
	}
	self, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	sock := pipePrefix + newToken()
	// 명령행에 에이전트 설정이나 지시문을 노출하지 않는다.
	data, err := json.Marshal(winHoldSpec{args, cols, rows})
	if err != nil {
		return nil, "", err
	}
	flags := holderFlags(args[0] != "", os.Getenv("SSH_CONNECTION") != "", currentJobLimits())
	cmd, out, err := startHolder(flags, func(f uint32) (*exec.Cmd, io.ReadCloser, error) {
		cmd := exec.Command(self, "hold", sock)
		cmd.Dir, cmd.Env, cmd.Stdin = dir, env, bytes.NewReader(data)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: f}
		out, err := cmd.StdoutPipe()
		if err != nil {
			return nil, nil, err
		}
		if err = cmd.Start(); err != nil {
			out.Close()
			return nil, nil, err
		}
		return cmd, out, nil
	})
	if err != nil {
		return nil, "", err
	}
	timer := time.AfterFunc(25*time.Second, func() { _ = out.Close() })
	line, err := bufio.NewReader(out).ReadString('\n')
	timer.Stop()
	out.Close()
	go cmd.Wait()
	if err != nil || line != "ready\n" {
		_ = cmd.Process.Kill()
		return nil, "", errors.New("Windows 터미널을 시작하지 못했습니다. 실행 파일과 작업 폴더를 확인하세요")
	}
	term, err := attachHeld(sock)
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, "", err
	}
	return term, sock, nil
}
