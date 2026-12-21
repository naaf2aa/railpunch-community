package main

// 잠자기 방지: 세션이 일하는 중이거나 사람 답을 기다리는 동안 Mac이 저절로 잠들지 않게 한다.
//
//   - macOS의 caffeinate -i(유휴 잠자기 막기)를 켜고, 일하는 세션이 없어지면 끈다. 화면은 꺼져도 된다.
//   - caffeinate -w <서버 pid>로 띄워, 서버가 죽어도 caffeinate가 남지 않는다.
//   - 첫 지시문을 넣기 전 Codex 선택 창에 막힌 세션(choiceHeld)은 세지 않는다: 사람이 답하기 전에는 일이 시작되지 않아 잠들어도 잃는 것이 없다(12/13 A13).
//   - 노트북 뚜껑을 닫으면 macOS가 잠재운다(전원·외장 화면이 있으면 예외). 이건 막지 않는다.
//   - ~/.hatch/awake.json {"off": true}면 쓰지 않는다.

import (
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"
)

type awake struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	done chan struct{}
}

func (s *Server) awakeLoop() {
	if runtime.GOOS != "darwin" {
		return
	}
	var cfg struct{ Off bool }
	if b, err := os.ReadFile(filepath.Join(s.state, "awake.json")); err == nil && json.Unmarshal(b, &cfg) == nil && cfg.Off {
		return
	}
	a := &awake{}
	for {
		a.set(s.awakeBusy())
		time.Sleep(10 * time.Second)
	}
}

// awakeBusy: 잠자기를 막을 세션이 있나(일하는 중·사람 답 기다림). 첫 지시문 전 Codex 선택 창 대기는 뺀다(choiceHeld)
func (s *Server) awakeBusy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.sessions {
		sn := x.snapshot()
		if !sn.Exited && (sn.State == "working" || sn.State == "waiting") && (sn.Agent != sshAgentKind || x.remoteFresh(time.Now())) && !x.choiceHeld() { // 원격은 마지막 신호 뒤 10분만(1.3.0 ①)
			return true
		}
	}
	return false
}

func (a *awake) set(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	running := false
	if a.cmd != nil {
		select {
		case <-a.done:
		default:
			running = true
		}
	}
	switch {
	case on && !running:
		c := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
		if err := c.Start(); err != nil {
			log.Printf("잠자기 방지를 켜지 못했습니다: %v", err)
			return
		}
		a.cmd, a.done = c, make(chan struct{})
		done := a.done
		go func() { _ = c.Wait(); close(done) }()
		log.Printf("잠자기 방지 켬(일하는 세션 있음)")
	case !on && running:
		_ = a.cmd.Process.Kill()
		a.cmd = nil
		log.Printf("잠자기 방지 끔(일하는 세션 없음)")
	}
}
