package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 한 세션의 자식 프로세스를 Job으로 묶는다. 보관 프로세스가 종료되면 자식도 함께 끝난다.
type winTerminal struct {
	in, out      *os.File
	mu           sync.Mutex
	console, job windows.Handle
	done         chan struct{}
	code         int
}

func (t *winTerminal) Read(p []byte) (int, error)  { return t.out.Read(p) }
func (t *winTerminal) Write(p []byte) (int, error) { return t.in.Write(p) }
func (t *winTerminal) Wait() int                   { <-t.done; return t.code }
func (t *winTerminal) Kill() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job != 0 {
		_ = windows.TerminateJobObject(t.job, 1)
	}
}
func (t *winTerminal) Close() error {
	t.Kill()
	return errors.Join(t.in.Close(), t.out.Close())
}
func (t *winTerminal) Resize(cols, rows uint16) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.console == 0 {
		return os.ErrClosed
	}
	if cols == 0 || rows == 0 || cols > 32767 || rows > 32767 {
		return os.ErrInvalid
	}
	return windows.ResizePseudoConsole(t.console, windows.Coord{X: int16(cols), Y: int16(rows)})
}

// pump는 EOF 뒤에 Wait한다. 출력 파이프를 계속 비울 수 있게 별도 고루틴에서 콘솔을 닫는다.
func (t *winTerminal) reap(process windows.Handle) {
	var code uint32
	t.code = -1
	if status, err := windows.WaitForSingleObject(process, windows.INFINITE); err == nil && status == windows.WAIT_OBJECT_0 {
		if windows.GetExitCodeProcess(process, &code) == nil {
			t.code = int(code)
		}
	}
	windows.CloseHandle(process)
	t.mu.Lock()
	job, console := t.job, t.console
	t.job, t.console = 0, 0
	t.mu.Unlock()
	windows.CloseHandle(job)
	windows.ClosePseudoConsole(console)
	close(t.done)
}

func windowsEnv(env []string) ([]uint16, error) {
	// Windows 환경 블록은 이름순이며 대소문자를 구별하지 않는다. 세션별 설정이 우선한다.
	values := make(map[string]string)
	for _, v := range env {
		if len(v) < 2 {
			continue
		}
		i := strings.IndexByte(v[1:], '=')
		if i < 0 {
			continue
		}
		values[strings.ToUpper(v[:i+1])] = v
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var block []uint16
	for _, k := range keys {
		u, err := windows.UTF16FromString(values[k])
		if err != nil {
			return nil, err
		}
		block = append(block, u...)
	}
	if len(block) == 0 {
		block = append(block, 0)
	}
	return append(block, 0), nil
}

func nativeProgram(name string) (string, error) {
	if name == "" {
		return "", os.ErrInvalid
	}
	if filepath.Ext(name) == "" {
		name += ".exe"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ".exe") {
		return "", fmt.Errorf("Windows 실행 파일(.exe)이 필요합니다")
	}
	return filepath.Abs(path)
}

func openConPTY(args []string, dir string, env []string, cols, rows uint16) (Terminal, string, error) {
	if len(args) == 0 || cols == 0 || rows == 0 || cols > 32767 || rows > 32767 {
		return nil, "", os.ErrInvalid
	}
	if args[0] == "" {
		return openPlanProcess(args, dir, env)
	}
	path, err := nativeProgram(args[0])
	if err != nil {
		return nil, "", err
	}
	app, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, "", err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{path}, args[1:]...)))
	if err != nil {
		return nil, "", err
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, "", err
	}
	block, err := windowsEnv(env)
	if err != nil {
		return nil, "", err
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, "", err
	}
	defer inR.Close()
	outR, outW, err := os.Pipe()
	if err != nil {
		inW.Close()
		return nil, "", err
	}
	defer outW.Close()
	t := &winTerminal{in: inW, out: outR, done: make(chan struct{})}
	started := false
	defer func() {
		if !started {
			inW.Close()
			outR.Close()
			if t.job != 0 {
				windows.CloseHandle(t.job)
			}
			if t.console != 0 {
				windows.ClosePseudoConsole(t.console)
			}
		}
	}()
	if err = windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, windows.Handle(inR.Fd()), windows.Handle(outW.Fd()), 0, &t.console); err != nil {
		return nil, "", err
	}
	attr, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, "", err
	}
	defer attr.Delete()
	// HPCON은 핸들 값 자체를 lpValue로 전달한다.
	update := windows.NewLazySystemDLL("kernel32.dll").NewProc("UpdateProcThreadAttribute")
	if ok, _, e := update.Call(uintptr(unsafe.Pointer(attr.List())), 0, windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, uintptr(t.console), unsafe.Sizeof(t.console), 0, 0); ok == 0 {
		return nil, "", e
	}
	t.job, err = windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, "", err
	}
	var limit windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limit.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(t.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), uint32(unsafe.Sizeof(limit))); err != nil {
		return nil, "", err
	}
	var si windows.StartupInfoEx
	si.Flags = windows.STARTF_USESTDHANDLES
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = attr.List()
	var pi windows.ProcessInformation
	flags := uint32(windows.CREATE_UNICODE_ENVIRONMENT | windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_SUSPENDED)
	if err = windows.CreateProcess(app, line, nil, nil, false, flags, &block[0], cwd, &si.StartupInfo, &pi); err != nil {
		return nil, "", err
	}
	defer windows.CloseHandle(pi.Thread)
	if err = windows.AssignProcessToJobObject(t.job, pi.Process); err == nil {
		_, err = windows.ResumeThread(pi.Thread)
	}
	if err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		return nil, "", err
	}
	started = true
	go t.reap(pi.Process)
	return t, "", nil
}

// codex exec는 대화형 콘솔을 거치지 않는다. 지시문을 명령줄이나 환경 변수에 싣지 않는다.
type planProcess struct {
	*os.File
	cmd *exec.Cmd
}

func (p *planProcess) Write([]byte) (int, error)   { return 0, os.ErrInvalid }
func (p *planProcess) Resize(uint16, uint16) error { return nil }
func (p *planProcess) Kill()                       { _ = p.cmd.Process.Kill() }
func (p *planProcess) Wait() int                   { _ = p.cmd.Wait(); return p.cmd.ProcessState.ExitCode() }
func openPlanProcess(args []string, dir string, env []string) (Terminal, string, error) {
	if len(args) < 4 || args[2] != "codex" || args[len(args)-1] != "-" {
		return nil, "", os.ErrInvalid
	}
	defer os.Remove(args[1])
	path, err := nativeProgram(args[2])
	if err != nil {
		return nil, "", err
	}
	input, err := os.ReadFile(args[1])
	if err != nil {
		return nil, "", err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, "", err
	}
	defer w.Close()
	cmd := exec.Command(path, args[3:]...)
	cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, env, bytes.NewReader(input), w, w
	if err = cmd.Start(); err != nil {
		r.Close()
		return nil, "", err
	}
	return &planProcess{r, cmd}, "", nil
}
