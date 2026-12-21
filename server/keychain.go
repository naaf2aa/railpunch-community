package main

// 위키 열쇠 키체인 공통(1.2.0 ⑨). 플랫폼 몫은 keychain_darwin.go(cgo)·keychain_other.go.
//   - 새 항목: 서비스 「Railpunch wiki seal」(이 Mac 열쇠)·「Railpunch wiki peer seal」(일꾼이 받은 주인 열쇠).
//     Security 프레임워크로 쓰므로 값이 명령줄에 안 나오고, 만든 서버 실행 파일만 묻지 않고 읽는다.
//   - 옛 항목(「Railpunch wiki」·「Railpunch wiki peer」, security가 만듦)은 security로 한 번 읽어 새 항목에 쓰고,
//     다시 읽어 같을 때만 지운다. 안 되면 옛 항목을 그대로 두고 로그에 남긴다(열쇠 값은 로그에 없음).
//   - 접근 창에서 「거부」면 새 열쇠를 만들지 않는다(만들면 봉인 노트를 영영 못 연다). 10분 동안 다시 묻지 않고,
//     사람 화면(/api/system wikiKey)에 「키체인 접근을 허락해야 등급 노트를 열 수 있습니다」를 낸다.
//   - 창에 답이 없으면 kcWait 뒤 「기다리는 중」으로 돌려주고 서버는 계속 돈다. 늦게 온 답은 다음 번에 쓴다.

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	errKCNotFound    = errors.New("키체인에 없음")
	errKCDenied      = errors.New("키체인 접근을 허락해야 등급 노트를 열 수 있습니다")
	errKCWaiting     = errors.New("키체인 접근 창에 답을 기다리는 중입니다")
	errKCUnavailable = errors.New("이 컴퓨터에는 키체인이 없습니다")
)

const (
	kcSealService     = "Railpunch wiki seal"
	kcPeerSealService = "Railpunch wiki peer seal"
	kcSealLabel       = "Railpunch 위키 봉인 열쇠"
	kcPeerSealLabel   = "Railpunch 위키 주인 봉인 열쇠"
	kcDenyHold        = 10 * time.Minute
)

var (
	kcPath string // 시험용 키체인 파일. 비면 사용자 기본 키체인
	kcGet  = kcGetSafe
	kcPut  = kcPutSafe
	kcDel  = kcDelSafe
	kcWait = 60 * time.Second

	kcMu       sync.Mutex
	kcState    string // "" | denied | waiting | error
	kcDeniedAt time.Time
	kcFly      = map[string]*kcCall{}
)

type kcCall struct {
	done chan struct{}
	b    []byte
	err  error
}

// kcTestBlocked: 시험 빌드(kcNoUserKC, keychain_guard_test.go가 켬)에서 시험용 키체인 파일(kcPath)이 없으면 사용자 키체인을 건드리지 않는다.
// 실제 열쇠가 시험 실행 파일 소유 항목으로 옮겨지고 옛 항목이 지워지는 일을 막는다. 운영 빌드에서는 늘 false.
var kcNoUserKC bool

func kcTestBlocked() bool { return kcNoUserKC && kcPath == "" }

func kcGetSafe(svc, acct string) ([]byte, error) {
	if kcTestBlocked() {
		return nil, errKCUnavailable
	}
	return kcGetC(svc, acct)
}

func kcPutSafe(svc, acct, label string, data []byte) error {
	if kcTestBlocked() {
		return errKCUnavailable
	}
	return kcPutC(svc, acct, label, data)
}

func kcDelSafe(svc, acct string) error {
	if kcTestBlocked() {
		return errKCUnavailable
	}
	return kcDelC(svc, acct)
}

// wikiKeyState: 사람 화면용. 문제가 없으면 "".
func wikiKeyState() (state, msg string) {
	kcMu.Lock()
	defer kcMu.Unlock()
	switch kcState {
	case "denied":
		return kcState, errKCDenied.Error()
	case "waiting":
		return kcState, errKCWaiting.Error()
	case "error":
		return kcState, "키체인에서 위키 열쇠를 읽지 못했습니다(서버 로그를 보세요)"
	}
	return "", ""
}

func kcNote(err error) {
	kcMu.Lock()
	defer kcMu.Unlock()
	switch {
	case err == nil || errors.Is(err, errKCNotFound):
		kcState = ""
	case errors.Is(err, errKCDenied):
		kcState, kcDeniedAt = "denied", time.Now()
	case errors.Is(err, errKCWaiting):
		kcState = "waiting"
	default:
		kcState = "error"
	}
}

// kcGetWait: 읽기. 같은 항목을 묻는 중이면 그 답을 같이 기다린다(창을 둘 띄우지 않음).
func kcGetWait(svc, acct string) ([]byte, error) {
	k := svc + "\x00" + acct
	kcMu.Lock()
	if kcState == "denied" && time.Since(kcDeniedAt) < kcDenyHold {
		kcMu.Unlock()
		return nil, errKCDenied
	}
	c := kcFly[k]
	if c == nil {
		c = &kcCall{done: make(chan struct{})}
		kcFly[k] = c
		go func() {
			c.b, c.err = kcGet(svc, acct)
			close(c.done)
		}()
	}
	kcMu.Unlock()
	select {
	case <-c.done:
		kcMu.Lock()
		if kcFly[k] == c {
			delete(kcFly, k)
		}
		kcMu.Unlock()
		return c.b, c.err
	case <-time.After(kcWait):
		return nil, errKCWaiting
	}
}

// 옛 항목(security가 만든 것, 값은 hex). 값은 표준 출력 관으로만 받는다(명령줄에 없음).
func legacyArgs(args ...string) []string {
	if kcPath != "" {
		args = append(args, kcPath)
	}
	return args
}

// legacyGet: security가 「항목 없음」(종료 코드 44)이라고 할 때만 errKCNotFound.
// 다른 종료 코드·시간 초과·hex 깨짐·길이 오류는 오류로 돌려 새 열쇠를 만들지 않게 한다
// (만들면 새 항목이 늘 있어 옛 열쇠를 다시 옮기지 못하고, 그동안의 봉인 노트를 영영 못 연다).
func legacyGet(svc, acct string) ([]byte, error) {
	if kcTestBlocked() {
		return nil, errKCUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), kcWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/security", legacyArgs("find-generic-password", "-s", svc, "-a", acct, "-w")...).Output()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee) && ee.ExitCode() == 44:
		return nil, errKCNotFound
	case ctx.Err() != nil:
		return nil, errors.New("옛 키체인 항목 읽기 시간 초과")
	default:
		return nil, fmt.Errorf("옛 키체인 항목을 읽지 못했습니다: %v", err)
	}
	k, err := hex.DecodeString(strings.TrimSpace(string(out)))
	if err != nil || len(k) != 32 {
		return nil, errors.New("옛 키체인 항목 값이 열쇠 모양이 아닙니다")
	}
	return k, nil
}

func legacyDel(svc, acct string) error {
	if kcTestBlocked() {
		return errKCUnavailable
	}
	return exec.Command("/usr/bin/security", legacyArgs("delete-generic-password", "-s", svc, "-a", acct)...).Run()
}

// kcLoad: 새 항목을 읽고, 없으면 옛 항목을 옮긴다. 둘 다 없으면 errKCNotFound(그때만 새로 만들어도 된다).
func kcLoad(svc, oldSvc, acct, label string) ([]byte, error) {
	b, err := kcGetWait(svc, acct)
	if err == nil {
		if len(b) != 32 {
			err = errors.New("키체인 열쇠 길이가 맞지 않습니다")
			kcNote(err)
			return nil, err
		}
		kcNote(nil)
		return b, nil
	}
	if !errors.Is(err, errKCNotFound) {
		kcNote(err)
		return nil, err
	}
	old, err := legacyGet(oldSvc, acct)
	if errors.Is(err, errKCNotFound) {
		kcNote(nil)
		return nil, errKCNotFound
	}
	if err != nil {
		log.Printf("위키 열쇠: 옛 항목(%s)을 옮기지 못해 새 열쇠를 만들지 않습니다: %v", oldSvc, err)
		kcNote(err)
		return nil, err
	}
	if err := kcPut(svc, acct, label, old); err != nil {
		log.Printf("위키 열쇠: 새 키체인 항목에 쓰지 못해 옛 항목을 그대로 둡니다(%s): %v", svc, err)
		return old, nil
	}
	if got, err := kcGetWait(svc, acct); err != nil || !bytes.Equal(got, old) {
		log.Printf("위키 열쇠: 새 항목을 다시 읽어 맞추지 못해 옛 항목을 그대로 둡니다(%s): %v", svc, err)
		return old, nil
	}
	if err := legacyDel(oldSvc, acct); err != nil {
		log.Printf("위키 열쇠: 옛 항목을 지우지 못했습니다(%s): %v", oldSvc, err)
	} else {
		log.Printf("위키 열쇠: 키체인 항목을 새 방식으로 옮겼습니다(%s → %s)", oldSvc, svc)
	}
	kcNote(nil)
	return old, nil
}
