package main

import (
	"errors"
	"io"
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSSHHolderFlags(t *testing.T) {
	const kill = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	const allow = windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	const base = windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP
	for _, tc := range []struct {
		name             string
		interactive, ssh bool
		limits, want     uint32
	}{
		{"OpenSSH", true, true, kill | allow, base | windows.CREATE_BREAKAWAY_FROM_JOB},
		{"local", true, false, kill | allow, base},
		{"plan", false, true, kill | allow, base},
		{"restricted", true, true, kill, base},
		{"no kill", true, true, allow, base},
		{"unknown", true, true, 0, base},
	} {
		if got := holderFlags(tc.interactive, tc.ssh, tc.limits); got != tc.want {
			t.Errorf("%s: got %#x want %#x", tc.name, got, tc.want)
		}
	}
}

func TestStartHolderRetry(t *testing.T) {
	const bo = windows.CREATE_BREAKAWAY_FROM_JOB
	const base = windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP
	denied := &exec.Error{Name: "x", Err: windows.ERROR_ACCESS_DENIED}
	for _, tc := range []struct {
		name      string
		flags     uint32
		errs      []error
		wantCalls []uint32
		wantErr   bool
	}{
		{"denied then ok", base | bo, []error{syscall.Errno(windows.ERROR_ACCESS_DENIED), nil}, []uint32{base | bo, base}, false},
		{"wrapped denied", base | bo, []error{denied, nil}, []uint32{base | bo, base}, false},
		{"denied twice stops", base | bo, []error{syscall.Errno(windows.ERROR_ACCESS_DENIED), syscall.Errno(windows.ERROR_ACCESS_DENIED)}, []uint32{base | bo, base}, true},
		{"other error no retry", base | bo, []error{errors.New("boom")}, []uint32{base | bo}, true},
		{"no breakaway no retry", base, []error{syscall.Errno(windows.ERROR_ACCESS_DENIED)}, []uint32{base}, true},
		{"first ok", base | bo, []error{nil}, []uint32{base | bo}, false},
	} {
		var calls []uint32
		_, _, err := startHolder(tc.flags, func(f uint32) (*exec.Cmd, io.ReadCloser, error) {
			e := tc.errs[len(calls)]
			calls = append(calls, f)
			return nil, nil, e
		})
		if (err != nil) != tc.wantErr || len(calls) != len(tc.wantCalls) {
			t.Fatalf("%s: err=%v calls=%#x", tc.name, err, calls)
		}
		for i := range calls {
			if calls[i] != tc.wantCalls[i] {
				t.Errorf("%s: call %d flags %#x want %#x", tc.name, i, calls[i], tc.wantCalls[i])
			}
		}
	}
}

func TestSameUserPipeOwner(t *testing.T) {
	me, _ := windows.StringToSid("S-1-5-19")
	other, _ := windows.StringToSid("S-1-5-20")
	same, _ := windows.StringToSid("S-1-5-19")
	if !sameUser(me, same) || sameUser(me, other) || sameUser(me, nil) || sameUser(nil, me) {
		t.Fatal("소유자 SID 비교가 틀렸다")
	}
}
