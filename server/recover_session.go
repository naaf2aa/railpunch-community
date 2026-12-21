package main

// 서버 복구(GitHub #1): 서버를 다시 켤 때 보관 프로세스에 붙지 못한 세션을 같은 번호·프로젝트·폴더·기록 그대로 둔 채
// 사람이 눌렀을 때만 이어 연다.
//
//   - 붙기 실패가 「프로세스 없음」(소켓·파이프 없음, 연결 거부)이면 gone: 세션은 끊긴 채 보이고 복구 가능 표시(recover/recoverMode)가 붙는다.
//   - 그 밖의 오류(시간 초과·권한 확인 지연 등)는 reconnecting: 살아 있을 수 있어 아무것도 새로 띄우지 않고 서버가 다시 붙어 본다.
//   - POST /api/sessions/{id}/recover → 세션 스냅샷. 먼저 다시 붙어 보고(살아 있으면 그대로 연결), 확실히 없을 때만 새로 연다.
//     agent: Claude·Codex가 저장된 대화 번호로 claude --resume / codex resume(첫 지시문·옛 입력·승인은 다시 넣지 않는다).
//     shell: 마지막 폴더(없으면 프로젝트 폴더·홈)에서 빈 셸. 끊기기 전에 돌던 명령과 못 보낸 입력은 실행하지 않는다.
//     none: 대화 번호가 없는 에이전트·원격 SSH 세션(SSH 키·접속 정보는 저장하지 않으니 새로 연결해야 한다).
//   - 오류 코드: not-found 404 · not-recoverable 409 · busy 409 · holder-unreachable 409(일시 오류, 새로 띄우지 않음) ·
//     local-only 403(로컬 소유자 "mac"만) · no-conversation 409 · remote 409 · no-dir 400 · project-deleted 400 · start-failed 500.

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"runtime"
	"syscall"
	"time"
)

const (
	recoverReconnecting = "reconnecting"
	recoverUnreachable  = "unreachable" // 다시 붙기를 포기했지만 프로세스가 없다고 확인하지는 못함
	recoverGone         = "gone"
)

// holderGone: 붙기 실패가 보관 프로세스가 없다는 뜻인가(그 밖의 오류는 일시 오류로 본다, 새 프로세스를 띄우지 않는다).
func holderGone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED)
}

// markRecoverable: 프로세스가 사라진 세션에 복구 방법을 적는다(s.mu를 잡지 않은 초기화 단계나 잡은 채로 부른다).
func (s *Session) markRecoverable() {
	s.Recover = recoverGone
	s.decidePendPrev, s.decidePendHeld = nil, nil // holder가 없다: 미완료 digest를 복구에 넘기지 않는다
	switch {
	case s.Remote != "" || s.Agent == sshAgentKind:
		s.RecoverMode, s.RecoverWhy = "none", "remote"
	case shellKinds[s.Agent]:
		s.RecoverMode, s.RecoverWhy = "shell", ""
	case s.Agent == "claude" && uuidRe.MatchString(s.ClaudeSID), s.Agent == "codex" && uuidRe.MatchString(s.CodexSID):
		s.RecoverMode, s.RecoverWhy = "agent", ""
	default:
		s.RecoverMode, s.RecoverWhy = "none", "no-conversation"
	}
}

// claimRecover: 복구·다시 붙기는 세션당 하나만.
func (s *Session) claimRecover() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recovering {
		return false
	}
	s.recovering = true
	return true
}

func (s *Session) releaseRecover() {
	s.mu.Lock()
	s.recovering = false
	s.mu.Unlock()
}

// revive: 끊긴 세션에 터미널을 물린다. 이미 살아 있으면 false(둘이 붙지 않게).
// 끝내기·보관·지우기와 겹치면(Ended·shelving) 붙이지 않는다: 호출자가 새로 띄운 프로세스를 정리한다(고아 방지).
// 같은 s.mu 안에서 검사·연결해, 끝내기가 먼저면 거절되고 나중이면 kill()이 새 터미널을 닫는다. mutate는 연결과 같은 잠금 안에서 옛 상태를 비운다.
func (s *Session) revive(term Terminal, sock string, note string, mutate func()) bool {
	s.mu.Lock()
	if !s.Exited || s.Ended || s.shelving {
		s.mu.Unlock()
		return false
	}
	// 미완료 결정(지난 서버 digest와 이 서버 메모리 모두)은 같은 holder 재접속(reconnectHeld)만 mutate로 되살린다.
	// 명시 복구·새 프로세스에는 넘기지 않는다(남기면 저장 때 새 sock으로 digest돼 새 프로세스의 post와 맞는다).
	s.decidePendPrev, s.decidePendHeld = nil, nil
	s.decidePend, s.decideOrder, s.decidePendN = nil, nil, 0
	if mutate != nil {
		mutate()
	}
	s.termMu.Lock()
	s.term = term
	s.termMu.Unlock()
	s.sock = sock
	s.Exited, s.ExitCode, s.lost = false, 0, false
	s.exitAt = time.Time{}
	s.Recover, s.RecoverMode, s.RecoverWhy = "", "", ""
	s.StateAt = time.Now()
	if note != "" {
		s.buf = append(s.buf, note...)
	}
	s.mu.Unlock()
	go s.pump()
	return true
}

// recoverStoppedLocked: 끝내기·보관·지우기가 이미 걸렸으면 복구·재접속을 더 하지 않는다(s.mu 아래).
func (s *Session) recoverStoppedLocked() bool { return s.Ended || s.shelving }

// clearRecoverLocked: 명시 종료된 세션의 복구 표시를 비운다. 남기면 저장돼 서버를 다시 켤 때 되살아난다(s.mu 아래).
func (s *Session) clearRecoverLocked() { s.Recover, s.RecoverMode, s.RecoverWhy = "", "", "" }

// reconnectHeld: 일시 오류로 못 붙은 세션에 다시 붙어 본다(서버 시작 뒤 백그라운드). 새 프로세스는 띄우지 않는다.
func (s *Server) reconnectHeld(sess *Session) {
	for i := 0; i < 40; i++ {
		time.Sleep(3 * time.Second)
		if s.get(sess.ID) != sess {
			return
		}
		if !sess.claimRecover() {
			continue
		}
		sess.mu.Lock()
		stopped := sess.recoverStoppedLocked()
		sess.mu.Unlock()
		if stopped {
			sess.releaseRecover()
			return
		}
		sn := sess.snapshot()
		if !sn.Exited || sn.Recover != recoverReconnecting {
			sess.releaseRecover()
			return
		}
		term, err := attachHeld(sess.sock)
		switch {
		case err == nil:
			sess.mu.Lock() // 같은 holder에 다시 붙음: 지난 서버의 digest와 이 서버의 미완료를 그대로 잇는다(decide_persist.go)
			held, pend, order, pendN := sess.decidePendHeld, sess.decidePend, sess.decideOrder, sess.decidePendN
			sess.mu.Unlock()
			if sess.revive(term, sess.sock, "", func() {
				sess.decidePendPrev = held
				sess.decidePend, sess.decideOrder, sess.decidePendN = pend, order, pendN
			}) {
				log.Printf("보관 프로세스에 다시 붙음 %s", sess.ID)
			} else {
				term.Close()
			}
			sess.releaseRecover()
			return
		case holderGone(err):
			sess.mu.Lock()
			if !sess.recoverStoppedLocked() {
				sess.lost, sess.exitAt = true, time.Now()
				sess.markRecoverable()
			}
			sess.mu.Unlock()
			sess.releaseRecover()
			s.saveSoon()
			return
		}
		sess.releaseRecover()
	}
	sess.mu.Lock()
	if sess.Exited && sess.Recover == recoverReconnecting && !sess.recoverStoppedLocked() {
		sess.Recover = recoverUnreachable
	}
	sess.mu.Unlock()
	s.saveSoon()
}

// POST /api/sessions/{id}/recover
func (s *Server) recoverSession(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" { // 이 컴퓨터의 로컬 소유자 화면만(휴대폰·원격 기기는 프로세스를 새로 띄우지 못한다)
		writeCode(w, 403, "local-only", "복구는 이 컴퓨터 화면에서만 할 수 있습니다", nil)
		return
	}
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		writeCode(w, 404, "not-found", "없는 세션입니다", nil)
		return
	}
	if !sess.claimRecover() {
		writeCode(w, 409, "busy", "이미 복구하는 중입니다", nil)
		return
	}
	defer sess.releaseRecover()
	sn := sess.snapshot()
	sess.mu.Lock()
	busy := sess.shelving
	sess.mu.Unlock()
	if !sn.Exited || sn.Ended || busy || sn.Recover == "" {
		writeCode(w, 409, "not-recoverable", "복구할 수 있는 상태가 아닙니다", nil)
		return
	}
	sess.mu.Lock()
	sock := sess.sock
	sess.mu.Unlock()
	// 1) 보관 프로세스가 살아 있으면 새로 띄우지 않고 그대로 다시 붙는다
	var attachErr error = errors.New("no sock")
	if sock != "" {
		var term Terminal
		term, attachErr = attachHeld(sock)
		if attachErr == nil {
			if sess.revive(term, sock, "", nil) {
				s.audit.log(actorOf(r), "session-recover", sn.ID, "reattach")
				s.saveSoon()
				writeJSON(w, sess.snapshot())
				return
			}
			term.Close()
		}
	}
	if sock != "" && !holderGone(attachErr) {
		writeCode(w, 409, "holder-unreachable", "보관 프로세스에 지금 연결할 수 없습니다. 잠시 뒤 다시 시도하세요(새로 열지 않았습니다)", nil)
		return
	}
	// 2) 확실히 없다: 방법에 따라 이어 연다
	sess.mu.Lock()
	sess.markRecoverable()
	mode, why := sess.RecoverMode, sess.RecoverWhy
	sess.mu.Unlock()
	if mode == "none" {
		msg := "저장된 대화 번호가 없어 이어 열 수 없습니다. 새 세션을 여세요"
		if why == "remote" {
			msg = "원격 SSH 세션은 새로 연결해야 합니다(접속 정보는 저장하지 않습니다)"
		}
		writeCode(w, 409, why, msg, nil)
		return
	}
	if s.projects.IsDeleted(sn.Project) {
		writeCode(w, 400, "project-deleted", "지운 프로젝트의 세션은 복구할 수 없습니다", nil)
		return
	}
	dir := sn.Dir
	if dir == "" {
		dir, _ = s.projects.Dir(sn.Project)
	}
	boundary := s.projects.Boundary(sn.Project)
	var args []string
	var extraEnv []string
	hookToken := newToken()
	extraEnv = s.sessionEnv(sn.ID, hookToken, boundary)
	var note string
	if mode == "shell" {
		if st, err := os.Stat(dir); dir == "" || err != nil || !st.IsDir() {
			d, fallback, err := s.projects.ShellDir(sn.Project)
			if err != nil {
				writeCode(w, 400, "no-dir", "작업 폴더가 없습니다", nil)
				return
			}
			_ = fallback
			dir = d
		}
		a, err := command(sn.Agent, "", "", boundary, dir)
		if err != nil {
			writeCode(w, 400, "no-dir", err.Error(), nil)
			return
		}
		if a2, e, err := shellShim(sn.ID, a, boundary, dir); err != nil {
			log.Printf("셸 대리 실행 파일을 만들지 못함(%s): %v", sn.ID, err)
		} else {
			a, extraEnv = a2, append(extraEnv, e...)
		}
		args = a
		note = "\r\n[Railpunch] 서버가 다시 켜져 새 셸로 이어 열었습니다. 끊기기 전에 실행 중이던 명령과 치던 입력은 실행하지 않았습니다.\r\n"
	} else {
		if st, err := os.Stat(dir); dir == "" || err != nil || !st.IsDir() {
			writeCode(w, 400, "no-dir", "프로젝트 폴더가 없습니다", nil)
			return
		}
		it := ShelfItem{Project: sn.Project, Agent: sn.Agent, ClaudeSID: sn.ClaudeSID, CodexSID: sn.CodexSID, TransPath: sn.Transcript, Dir: dir}
		if args, _ = s.resumeArgs(it, dir); len(args) == 0 || !canReopenSID(it) {
			writeCode(w, 409, "no-conversation", "저장된 대화 번호가 올바르지 않아 이어 열 수 없습니다", nil)
			return
		}
		note = "\r\n[Railpunch] 서버가 다시 켜져 저장된 대화를 이어 엽니다. 이전 요청·승인은 다시 보내지 않았습니다.\r\n"
	}
	env, args := launchEnv(sn.ID, args, extraEnv)
	term, newSock, err := recoverOpenFn(s.state, sn.ID, args, dir, env, 100, 30)
	if err != nil {
		writeCode(w, 500, "start-failed", "복구하지 못했습니다: "+err.Error(), nil)
		return
	}
	if !sess.revive(term, newSock, note, func() {
		sess.hookToken, sess.Dir = hookToken, dir
		sess.initPending, sess.typed, sess.stagedInput, sess.lineN = false, false, false, 0 // 첫 지시문·못 보낸 입력은 다시 넣지 않는다
		sess.State, sess.Wait, sess.perm, sess.Ask = "", nil, nil, nil                      // 옛 승인·확인 대기·열린 질문은 이어 열지 않는다
		for i := range sess.Pending {                                                       // 쌓인 메시지는 남기되 저절로 들어가지 않고 사람이 보내야 한다
			sess.Pending[i].Auto = false
		}
		sess.claudeStartupBlocked = sn.Agent == "claude" && (runtime.GOOS == "windows" || runtime.GOOS == "linux")
	}) {
		term.Kill() // 복구 중 끝내기·보관·지우기가 먼저 왔다: 새로 띄운 프로세스를 남기지 않는다
		term.Close()
		writeCode(w, 409, "busy", "복구 중 세션이 끝나거나 정리돼 취소했습니다", nil)
		return
	}
	s.audit.log(actorOf(r), "session-recover", sn.ID, mode)
	log.Printf("끊긴 세션 복구 %s (%s)", sn.ID, mode)
	s.saveSoon()
	writeJSON(w, sess.snapshot())
}

// 시험에서 가짜 터미널로 바꾼다.
var recoverOpenFn = openTerminal

func canReopenSID(it ShelfItem) bool {
	switch it.Agent {
	case "claude":
		return uuidRe.MatchString(it.ClaudeSID)
	case "codex":
		return uuidRe.MatchString(it.CodexSID)
	}
	return false
}
