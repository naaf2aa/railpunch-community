package main

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"
)

// 세션 목록을 ~/.hatch/sessions.json에 남겨, 다시 켠 서버가 이어받게 한다.
// 출력은 남기지 않는다(보관 프로세스가 쥐고 있다가 다시 붙으면 보내 준다).

// 입력 원문은 남기지 않는다. 서버가 다시 붙은 뒤에도 미제출 입력을 보호한다.
type draftState struct {
	Typed  bool
	Staged bool
	LineN  int
	At     time.Time
}

type sessRec struct {
	Draft       draftState      `json:"draft,omitzero"`
	ID          string          `json:"id"`
	Project     string          `json:"project"`
	Agent       string          `json:"agent"`
	Prompt      string          `json:"prompt"`
	Meta        json.RawMessage `json:"meta,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	LastOut     time.Time       `json:"lastOutput"`
	Exited      bool            `json:"exited"`
	ExitCode    int             `json:"exitCode"`
	Recover     string          `json:"recover,omitempty"` // recover_session.go
	Artifacts   []string        `json:"artifacts,omitempty"`
	State       string          `json:"state,omitempty"`
	Wait        *Wait           `json:"wait,omitempty"`
	StateAt     time.Time       `json:"stateAt,omitempty"`
	HookToken   string          `json:"hookToken"` // 세션 안의 훅이 계속 쓰는 값이라 함께 남긴다(파일은 본인만 읽기)
	Sock        string          `json:"sock,omitempty"`
	Links       []Link          `json:"links,omitempty"`
	CreatedBy   string          `json:"createdBy,omitempty"`
	Dir         string          `json:"dir,omitempty"`
	CreatedName string          `json:"createdName,omitempty"`
	Ended       bool            `json:"ended,omitempty"`
	ClaudeSID   string          `json:"claudeSession,omitempty"`
	CodexSID    string          `json:"codexSession,omitempty"`
	Transcript  string          `json:"transcript,omitempty"`
	Handoff     taskHandoff     `json:"handoff,omitzero"`
	RequestLife requestLife     `json:"requestLife,omitzero"`
	TaskLife    TaskLifeView    `json:"taskLife,omitzero"`
	ReplyTo     string          `json:"replyTo,omitempty"`
	Depth       int             `json:"depth,omitempty"`
	Replied     bool            `json:"replied,omitempty"`
	Seen        []string        `json:"seen,omitempty"`
	Check       *Checkpoint     `json:"check,omitempty"`
	Tags        []string        `json:"tags,omitempty"`
	Mark        string          `json:"mark,omitempty"`
	Ask         *SessionAsk     `json:"ask,omitempty"`
	Outputs     []Output        `json:"outputs,omitempty"`
	Subagents   *Subagents      `json:"subagents,omitempty"`
	TitleScan   bool            `json:"titleScan,omitempty"`
	InitPending bool            `json:"initPending,omitempty"` // 첫 지시문을 아직 넣지 않음(initprompt.go)
	Model       *ModelSel       `json:"model,omitempty"`       // model.go(M1)
	Chrome      bool            `json:"chrome,omitempty"`      // chrome.go(1.2.0)
	Remote      string          `json:"remote,omitempty"`      // ssh_api.go(1.3.0 ①)
	EndReason   string          `json:"endReason,omitempty"`   // hold-ssh 끝 이유(1.3.0 ①)
	TurnEnded   bool            `json:"turnEnded,omitempty"`   // 본 턴이 Stop 훅으로 끝났고 새 턴 전(hooks.go busyStateLocked). 다시 켠 뒤에도 늦은 앞 턴 훅을 턴 밖으로 본다
	Kind        string          `json:"kind,omitempty"`        // assistant(이지 모드 비서, easy.go)
	EasyWork    bool            `json:"easyWork,omitempty"`    // 이지 비서가 연 작업 세션(session.go)

	RememberedDirs int `json:"rememberedDirs,omitempty"` // permdirs.go(12/12 ③)

	DecideConfiguredAtLaunch bool    `json:"decideConfiguredAtLaunch,omitempty"`
	Touched                  []Touch `json:"touched,omitempty"` // 도구가 고친 파일(recover.go)
	Todos                    []Todo  `json:"todos,omitempty"`   // 마지막 할 일 목록(recover.go)

	DecidePend []string `json:"decidePend,omitempty"` // 미완료 결정 훅 digest(원문 id 아님, decide_persist.go)
}

// 끝난 세션은 이만큼 지나면 다시 켤 때 버린다.
const keepExited = 3 * 24 * time.Hour

func (s *Server) storePath() string { return filepath.Join(s.state, "sessions.json") }

func (s *Server) records() []sessRec {
	s.generationMu.RLock()
	defer s.generationMu.RUnlock()
	return s.recordsLocked()
}

// recordsLocked: 호출자가 generationMu를 (읽기든 쓰기든) 잡고 있다.
func (s *Server) recordsLocked() []sessRec {
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	out := make([]sessRec, 0, len(list))
	for _, x := range list {
		x.mu.Lock()
		out = append(out, sessRec{
			ID: x.ID, Project: x.Project, Agent: x.Agent, Prompt: x.Prompt, Meta: x.Meta, CreatedAt: x.CreatedAt, LastOut: x.LastOut,
			Exited: x.Exited, ExitCode: x.ExitCode, Recover: x.Recover, Artifacts: append([]string(nil), x.Artifacts...), CreatedBy: x.CreatedBy, CreatedName: x.CreatedName, Dir: x.Dir, Ended: x.Ended, ClaudeSID: x.ClaudeSID, CodexSID: x.CodexSID, Transcript: x.Transcript, State: x.State, Wait: x.Wait,
			StateAt: x.StateAt, HookToken: x.hookToken, Sock: x.sock, Links: append([]Link(nil), x.Links...), Handoff: x.handoff, RequestLife: x.requestLife, TaskLife: x.TaskLife, ReplyTo: x.ReplyTo, Depth: x.Depth, Replied: x.Replied, Seen: append([]string(nil), x.Seen...), Check: x.Check, Mark: x.Mark, Ask: x.Ask, Tags: append([]string(nil), x.Tags...), Outputs: append([]Output(nil), x.Outputs...), TitleScan: x.titleScan, InitPending: x.initPending, Subagents: x.Subagents.clone(), Model: x.Model.clone(), Chrome: x.Chrome, Remote: x.Remote, EndReason: x.EndReason, TurnEnded: x.turnEnded, RememberedDirs: x.RememberedDirs, Kind: x.Kind, EasyWork: x.EasyWork,

			Draft:                    draftState{x.typed, x.stagedInput, x.lineN, x.humanAt},
			DecideConfiguredAtLaunch: x.decideConfiguredHere,
			DecidePend:               x.decidePendRecLocked(),
			Touched:                  x.Touched, Todos: x.Todos,
		})
		x.mu.Unlock()
	}
	return out
}

// saveLoop는 바뀐 것이 있을 때만 파일을 새로 쓴다. 모으기와 쓰기를 generationMu(읽기)·saveMu 안에서 해,
// 세대 승격 때 바로 쓴 파일(saveSessionsLocked)을 그보다 앞서 모은 낡은 목록으로 덮지 않는다.
func (s *Server) saveLoop() {
	var last []byte
	for {
		s.generationMu.RLock()
		s.saveMu.Lock()
		b, _ := json.MarshalIndent(s.recordsLocked(), "", "  ")
		saved := bytes.Equal(b, last)
		if !saved && s.writeSessionsFile(b) == nil {
			last, saved = b, true
		}
		deferred := saved && len(s.deferredMoves) > 0
		s.saveMu.Unlock()
		s.generationMu.RUnlock()
		if deferred {
			s.runDeferredMoves()
		}
		select { // 1초마다, 또는 saveSoon이 깨우면 바로
		case <-time.After(time.Second):
		case <-s.saveWake:
		}
	}
}

// saveSoon: 다음 1초를 기다리지 않고 세션 기록을 저장하게 한다(채널이 없는 시험 서버에서는 아무것도 안 함).
func (s *Server) saveSoon() {
	select {
	case s.saveWake <- struct{}{}:
	default:
	}
}

// saveSessionsLocked: 지금 세션 목록을 바로 쓴다(세대 승격, R-13 6차 감사 ②). 호출자는 generationMu를 잡고 있다.
// 상태 폴더가 없는 서버(시험)는 저장 없이 성공으로 본다.
func (s *Server) saveSessionsLocked() error {
	if s.state == "" {
		return nil
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	b, err := json.MarshalIndent(s.recordsLocked(), "", "  ")
	if err != nil {
		return err
	}
	return s.writeSessionsFile(b)
}

func (s *Server) writeSessionsFile(b []byte) error {
	tmp := s.storePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.storePath())
}

// restoreSessions는 지난번 서버가 남긴 세션에 다시 붙는다.
func (s *Server) restoreSessions() {
	b, err := os.ReadFile(s.storePath())
	if err != nil {
		return
	}
	var recs []sessRec
	if err := json.Unmarshal(b, &recs); err != nil {
		log.Printf("%s를 읽지 못했습니다: %v", s.storePath(), err)
		return
	}
	alive := 0
	for _, r := range recs {
		if r.Exited && r.Recover == "" && time.Since(r.LastOut) > keepExited && time.Since(r.CreatedAt) > keepExited {
			continue
		}
		sess := resumeSession(r)
		sess.rememberChoiceHold() // 첫 지시문 전 Codex 선택 창 대기(initprompt.go)
		s.bindRecovery(sess)
		sess.mu.Lock()
		sess.onReject = func(kind string) { s.onReject(sess, kind) } // Codex 거절 문구(model.go)
		sess.mu.Unlock()
		if sess.Remote != "" && s.remotes != nil { // 다시 붙은 SSH 세션의 접속 결과(보관이 다시 보낸 'c', remotes_result.go)
			id, born := sess.Remote, sess.CreatedAt
			sess.setOnRemote(func(kind string, at time.Time) { s.remotes.noteResult(id, kind, at, born) })
		}
		s.mu.Lock()
		s.sessions[sess.ID] = sess
		s.mu.Unlock()
		if sess.snapshot().Recover == recoverReconnecting {
			go s.reconnectHeld(sess)
		}
		if !sess.snapshot().Exited {
			alive++
			if sess.initPending { // 첫 지시문을 넣기 전에 서버가 꺼졌다(initprompt.go)
				go s.feedPrompt(sess)
			}
		}
	}
	if len(recs) > 0 {
		log.Printf("지난 세션 %d개를 이어받았습니다(살아 있는 것 %d개)", len(recs), alive)
	}
}
