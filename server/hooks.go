package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Claude Code 훅으로 세션 상태를 받는다.
// 세션마다 따로 만든 훅 토큰만 넘긴다(접속 토큰은 세션 안에 두지 않는다. 에이전트가 다른 세션을 열 수 없게).

// Wait는 세션이 사람의 답을 기다리는 내용이다.
type Wait struct {
	Kind      string       `json:"kind"` // permission | question | trust | hooks(Codex 훅 검토)
	Text      string       `json:"text"`
	Options   []string     `json:"options,omitempty"`   // question일 때 고를 것들(첫 질문, 예전 화면용)
	Suggest   []PermOpt    `json:"suggest,omitempty"`   // permission: Claude가 제안한 "다시 묻지 않기"들. 답 always의 index(choices.go)
	Questions []Question   `json:"questions,omitempty"` // question: 질문 전부(여러 개·여러 개 고르기)
	Hooked    bool         `json:"hooked,omitempty"`    // question: 훅이 기다리는 중이라 answers로 답할 수 있다(직접 입력·여러 질문)
	ReqID     string       `json:"reqId,omitempty"`     // 답은 이 번호가 맞아야 받는다(다른 요청에 잘못 답하지 않게)
	Manual    bool         `json:"manual,omitempty"`    // 화면 글자로 짐작한 상태 등: 버튼 없이 터미널에서 직접 답한다
	Rules     []decideHit  `json:"rules,omitempty"`     // decide: 걸린 규칙(decide.go)
	Note      string       `json:"note,omitempty"`      // decide: 휴대폰 통과가 버려진 까닭 등(화면에 한 줄)
	Exp       int64        `json:"exp,omitempty"`       // decide: 이때(유닉스 ms)까지 확인이 없으면 저절로 거부
	Tool      string       `json:"tool,omitempty"`      // decide: 도구 이름(파일 경로가 있으면 「 · <경로>」, 제어·방향 문자는 ⟪U+XXXX⟫)
	Cmd       string       `json:"cmd,omitempty"`       // decide: 명령 원문 전체(8192바이트까지, 자르지 않음). 줄바꿈 그대로, 제어·방향 문자만 ⟪U+XXXX⟫(text는 알림·옛 판용으로 그대로)
	TooLong   bool         `json:"tooLong,omitempty"`   // decide: 명령이 8192바이트를 넘어 허용할 수 없음(거부만). 끝나면 decideEnd why too-long
	Sub       string       `json:"sub,omitempty"`       // decide: 서브에이전트가 부른 도구면 그 종류 이름(agent_type, 없으면 agent_id)
	Cwd       string       `json:"cwd,omitempty"`       // decide: 그 도구가 도는 작업 폴더(훅 cwd, 없으면 세션 폴더). 큰 카드에 보이기만(12/11), 제어·방향 문자는 ⟪U+XXXX⟫, 512자
	Paths     *DecidePaths `json:"paths,omitempty"`     // decide: 지금 허용할 수 있는 길(휴대폰 등록·메뉴바 Touch ID 키, decide.go). 화면 안내용, 통과 판정에 쓰지 않음
	Touch     *DecideTouch `json:"touch,omitempty"`     // decide: Mac 화면 [Touch ID로 허용]이 남긴 창 요청 상태(decide_touch.go). 화면 표시용, 통과 판정에 쓰지 않음
	// permission 한 줄 요약(permsum.go, 12/12 ③). tool은 permission이면 edit|write|bash|read|web|mcp|other(decide의 tool과 칸만 같음)
	Target    string    `json:"target,omitempty"`    // permission: 경로(작업 폴더 기준, 밖이면 ~ 줄임)·명령 첫 줄·도메인·MCP 도구 이름
	Targets   int       `json:"targets,omitempty"`   // permission: 파일이 여럿이면 개수
	McpServer string    `json:"mcpServer,omitempty"` // permission: MCP 서버 이름
	Outside   bool      `json:"outside,omitempty"`   // permission: 읽기 대상이 작업 폴더 밖
	Dirs      []PermDir `json:"dirs,omitempty"`      // permission: 폴더 추가 제안 속 폴더와 기억 가능 여부(permdirs.go)
}

// permReq는 권한 요청 훅이 기다리는 사람의 결정이다.
type permReq struct {
	toolID, agentID string
	id              string
	suggestions     []json.RawMessage // 제안 하나씩(Claude가 보낸 그대로). 고른 하나만 돌려준다
	input           json.RawMessage   // 질문 도구 입력(답을 넣어 updatedInput으로 돌려준다)
	questions       []Question
	ch              chan []byte // 훅에 돌려줄 JSON
	wait            *Wait       // 권한 요청의 대기 카드(permShowDelay 뒤 내보냄). 시간 초과 때 수동 대기로 바꾼다
}

// claudeSettings는 --settings로 넘길 훅 설정. 사용자 설정의 훅과 합쳐진다.
// 개인용 Only(12/4 밤): 샌드박스와 거부 규칙을 걸지 않는다. Railpunch 세션도 보통 터미널의 Claude처럼 돈다.
// dir은 세션 작업 폴더(모르면 ""): 그 폴더의 프로젝트 설정에 statusLine이 있으면 넣지 않는다(userHasStatusLine).
// Windows에서는 sh 꼴 대신 이 실행 파일의 하위 명령(hook_wincmd.go, R35 B6). 다른 OS는 바이트까지 그대로.
func claudeSettings(dir string) string {
	event, perm, preTool, status := nativeHookCommand("event", hookCmd), nativeHookCommand("wait=1", permHookCmd), nativeHookCommand("decide=1", preToolHookCmd), nativeHookCommand("status=1", statusCmd)
	h := func(matcher string) []map[string]any {
		return []map[string]any{{"matcher": matcher, "hooks": []map[string]any{{"type": "command", "command": event, "timeout": 5}}}}
	}
	m := map[string]any{
		"disableAllHooks": false, // 프로젝트 settings.local.json의 disableAllHooks:true가 관문을 끄지 못하게(명령줄 설정이 앞선다, ⑥ 감사 높음 3)
		"permissions": map[string]any{
			// 세션끼리 이야기하는 도구는 묻지 않는다(보내기는 서버가 사람 확인을 받는다).
			"allow": []string{"mcp__railpunch"},
		},
		"hooks": map[string]any{
			"UserPromptSubmit":  h(""),
			"PermissionRequest": []map[string]any{{"matcher": "", "hooks": []map[string]any{{"type": "command", "command": perm, "timeout": 610}}}},
			// AskUserQuestion 상태 훅 + 중대 결정 관문(모든 도구, decide.go). 결정 명령은 Codex와 공용 문자열
			"PreToolUse":    append(h("AskUserQuestion"), map[string]any{"matcher": "", "hooks": []map[string]any{{"type": "command", "command": preTool, "timeout": 340}}}),
			"PostToolUse":   h(""),
			"Stop":          h(""),
			"StopFailure":   h(""), // API 오류로 턴이 끝남. error가 rate_limit이면 한도 기록(limits.go, S38)
			"SubagentStart": h(""), // 서브에이전트 수·목록(subagents.go, S51)
			"SubagentStop":  h(""),
			"Notification":  h("permission_prompt|idle_prompt"),
		}}
	if th := claudeTheme(); th != "" { // 화면 설정 「Claude·Codex 세션에도 적용」(termtheme.go)
		m["theme"] = th
	}
	// statusLine은 훅과 달리 합쳐지지 않고 명령줄 설정이 사용자·프로젝트 것을 덮는다. 이미 쓰는 사람의 상태줄은 그대로 둔다
	if !userHasStatusLine(dir) {
		m["statusLine"] = map[string]any{"type": "command", "command": status}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

type hookIn struct {
	Event      string          `json:"hook_event_name"`
	Type       string          `json:"type"` // Codex notify: "agent-turn-complete"
	NotifType  string          `json:"notification_type"`
	Message    string          `json:"message"`
	ToolName   string          `json:"tool_name"`
	ToolInput  json.RawMessage `json:"tool_input"`
	Suggest    json.RawMessage `json:"permission_suggestions"`
	SessionID  string          `json:"session_id"`      // Claude 자체 세션 번호(보관 후 다시 열기: claude --resume)
	Transcript string          `json:"transcript_path"` // Claude 대화 원문(jsonl)
	Error      string          `json:"error"`           // StopFailure: rate_limit | billing_error | overloaded | …
	ErrDetail  string          `json:"error_details"`
	LastMsg    string          `json:"last_assistant_message"`
	ToolResp   json.RawMessage `json:"tool_response"` // PostToolUse: 아티팩트 발행 결과의 제목(artifact_titles.go)
	AgentID    string          `json:"agent_id"`      // SubagentStart·SubagentStop, 서브에이전트 안의 도구 훅(subagents.go, S51)
	AgentType  string          `json:"agent_type"`
	Cwd        string          `json:"cwd"`         // PreToolUse(결정 관문): 작업 폴더
	ToolUseID  string          `json:"tool_use_id"` // PreToolUse·PostToolUse: 같은 호출 맞추기(결정 관문 생존 확인)
	// Codex notify(턴 끝, 훅을 믿기 전에도 옴)는 칸 이름이 다르다(0.174 실행 파일에서 확인, 12/10)
	NotifyLast   string `json:"last-assistant-message"`
	NotifyThread string `json:"thread-id"`
	// SubagentStop: 서브에이전트 원문(이번 주 토큰, weekusage.go)
	AgentTrans string `json:"agent_transcript_path"`
	PermMode   string `json:"permission_mode"` // 권한 요청 기록용(auto 등). 판정에는 쓰지 않는다
}

// codexNotifySkip: Codex 옛 notify(agent-turn-complete)를 상태 판정에서 뺄까. newMain이 참이면 thread가 새 본 스레드다.
// 훅을 믿은 세션(이 서버가 훅을 받음)은 Stop 훅이 턴 끝을 알린다(/new 뒤에도 Stop 훅의 session_id가 새 번호).
// 믿기 전에 알려진 본 세션 번호와 thread-id가 다르면 그 스레드 원문 첫 줄로 가린다(Codex 0.174는 서브에이전트 턴에도
// notify를 보낸다): 서브에이전트면 건너뛰고, 아니면 /new·다른 대화로 바뀐 본 스레드로 본다. 원문을 못 찾으면 건너뛴다.
func (s *Session) codexNotifySkip(thread string) (skip, newMain bool) {
	s.mu.Lock()
	agent, hooked, sid := s.Agent, s.hookAny, s.CodexSID
	strict := s.requestLife.Request || s.handoffPending || s.TaskLife.ContinuedFrom != ""
	s.mu.Unlock()
	if agent != "codex" {
		return false, false
	}
	if hooked {
		return true, false
	}
	// 과제 세션은 첫 알림부터 본 스레드임을 확인한다. 보조 스레드가 먼저 끝날 수 있다.
	if strict && (sid == "" || thread == "") {
		if !uuidRe.MatchString(thread) || codexThreadKind(thread) != "main" {
			return true, false
		}
		return false, true
	}
	if thread == "" || sid == "" || thread == sid {
		return false, false
	}
	switch codexThreadKind(thread) {
	case "main":
		return false, true
	case "subagent":
		return true, false
	}
	log.Printf("Codex notify thread 원문을 찾지 못해 건너뜀(서브에이전트인지 모름)")
	return true, false
}

// 권한 요청을 사람이 읽을 문장으로.
func permissionText(tool string, in json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(in, &m)
	str := func(k string) string { v, _ := m[k].(string); return v }
	switch tool {
	case "Bash":
		return fmt.Sprintf("명령을 실행할까요? %s", str("command"))
	case "Write":
		return fmt.Sprintf("%s 파일을 만들까요?", str("file_path"))
	case "Edit", "MultiEdit":
		return fmt.Sprintf("%s 파일을 고칠까요?", str("file_path"))
	case "WebFetch":
		return fmt.Sprintf("%s 를 열어 볼까요?", str("url"))
	}
	if tool == "" {
		return "허락을 기다립니다"
	}
	return fmt.Sprintf("%s 도구를 써도 될까요?", tool)
}

// hookError: 권한 요청 훅(?wait=1, permHookCmd는 curl -s라 몸통을 그대로 낸다)에는 오류 글 없이 상태 번호만.
// Codex는 모르는 몸통을 실패로 보고 오류 줄을 띄운다. 다른 훅은 몸통을 버리므로 글을 남긴다.
func hookError(w http.ResponseWriter, r *http.Request, msg string, code int) {
	if r.URL.Query().Get("wait") == "1" {
		w.WriteHeader(code)
		return
	}
	http.Error(w, msg, code)
}

// 세션에는 답할 수 있는 카드가 한 장뿐이다. 훅별 제한 시간 안에서만 앞 요청을 기다린다.
// 취소되거나 시간이 다 되면 결정을 만들지 않고 CLI에 돌려준다.
func (sess *Session) takePermSlot(ctx context.Context) (func(), bool) {
	sess.mu.Lock()
	if sess.permSlot == nil {
		sess.permSlot = make(chan struct{}, 1)
	}
	slot := sess.permSlot
	sess.mu.Unlock()
	select {
	case slot <- struct{}{}:
		return func() { <-slot }, true
	case <-ctx.Done():
		return nil, false
	}
}

func (s *Server) hook(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if sess == nil || subtle.ConstantTimeCompare([]byte(got), []byte(sess.hookToken)) != 1 {
		s.authFails.record()
		hookError(w, r, "훅 토큰이 맞지 않습니다", http.StatusUnauthorized)
		return
	}
	if r.URL.Query().Get("status") == "1" { // Claude statusLine 입력(usage.go U2). 세션 상태는 건드리지 않는다
		hookStatus(w, r, sess)
		return
	}
	var in hookIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		hookError(w, r, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if r.URL.Query().Get("decide") == "1" { // 중대 결정 관문 PreToolUse(decide.go)
		if in.Event != "" && in.Event != "PreToolUse" {
			w.WriteHeader(http.StatusOK)
			return
		}
		sess.mu.Lock()
		sess.hookAt = time.Now()
		s.trackEditLocked(sess, in, true, sess.hookAt)
		sess.mu.Unlock()
		s.hookDecide(w, r, sess, in)
		return
	}
	var permDeadline time.Time
	if in.Event == "PermissionRequest" { // 같은 턴의 다른 호출이 결정 카드를 덮지 않게, 결정이 끝날 때까지 기다린다
		permDeadline = time.Now().Add(permWaitMax)
		ctx, cancel := context.WithDeadline(r.Context(), permDeadline)
		defer cancel()
		release, ok := sess.takePermSlot(ctx)
		if !ok {
			return
		}
		defer release()
		sess.waitDecideClear(ctx.Done())
		if ctx.Err() != nil {
			return
		}
	}
	notify := in.Event == "" && in.Type == "agent-turn-complete"
	skipNotify, newMain := false, false
	if notify {
		skipNotify, newMain = sess.codexNotifySkip(in.NotifyThread)
	}
	if skipNotify {
		// Codex의 옛 notify는 서브에이전트 스레드의 턴이 끝날 때도 온다(0.174 run_legacy_after_agent_hook, 거르기 없음).
		// 그것을 본 세션 Stop으로 보면 일하는 중에 「쉬는 중」이 되어 맡긴 일 결과가 일찍 간다(12/11 검토).
		// 훅을 믿은 세션은 Stop 훅이 턴 끝을 알리므로 notify로 상태를 바꾸지 않는다.
		log.Printf("훅 %s Codex notify 건너뜀(서브에이전트 스레드이거나 Stop 훅이 대신함)", sess.ID)
		s.week.addSID(in.NotifyThread, time.Now()) // 이번 주 토큰: 자식 스레드도 센다(weekusage.go, 같은 줄은 열쇠로 한 번)
		w.WriteHeader(http.StatusOK)
		return
	}
	if notify {
		in.Event = "Stop" // Codex의 옛 알림 설정(notify)은 턴이 끝날 때만 온다
		if in.LastMsg == "" {
			in.LastMsg = in.NotifyLast // 「물어본 듯」 끝 글자만 본다(아래 Stop). 본문은 남기지 않는다
		}
		if in.SessionID == "" {
			in.SessionID = in.NotifyThread // Codex 세션 번호(훅을 믿기 전에도 다시 열기에 쓰게)
		}
	}
	sess.mu.Lock()
	sess.hookAt = time.Now()
	sess.markHookLocked(notify)
	if in.AgentID == "" && (in.Event == "UserPromptSubmit" || in.Event == "Stop" || in.Event == "StopFailure") {
		sess.screenAsk, sess.askQAt = nil, time.Time{} // 턴이 바뀌었다: 아직 내보내지 않은 화면 짐작(실행 허락)은 낡았다
	}
	prev, prevWait := sess.State, sess.Wait
	// Claude 대화 원문 위치. 훅 토큰을 쥔 에이전트가 아무 파일이나 가리키지 못하게 ~/.claude/projects 아래 .jsonl만 받는다.
	if sess.Agent == "claude" && in.SessionID != "" && validTranscript(in.Transcript) && uuidRe.MatchString(in.SessionID) {
		sess.ClaudeSID, sess.Transcript = in.SessionID, in.Transcript
		// 이번 주 토큰이 읽을 원문(weekusage.go, 위에서 검사함)
		s.week.addValidPath("claude", in.Transcript, time.Now())
		go sess.refreshName() // /rename으로 붙인 이름(잠금을 잡은 채라 따로 돈다)
	}
	// Codex 세션 번호·대화 원문 위치(다시 열기 codex resume·이름은 lifecycle 쪽이 쓴다). 원문은 Codex sessions 아래 .jsonl만(codexmcp.go)
	// notify의 thread-id는 서브에이전트 스레드일 수 있어(위) 처음과 원문으로 본 스레드임을 가렸을 때만 받는다. 훅의 session_id는 늘 본 세션(루트) 번호다.
	if sess.Agent == "codex" && uuidRe.MatchString(in.SessionID) && (!notify || sess.CodexSID == "" || newMain) {
		sess.CodexSID = in.SessionID
		// 이번 주 토큰: 원문 없이 번호만 와도(/new) 집계 때 rollout으로 푼다(weekusage.go)
		s.week.addSID(in.SessionID, time.Now())
		go sess.refreshName() // Codex /rename 이름(sessname.go, $CODEX_HOME/session_index.jsonl — 검토). 잠금을 잡은 채라 따로 돈다
		if validCodexTranscript(in.Transcript) {
			sess.Transcript = in.Transcript
			if strings.HasSuffix(in.Transcript, in.SessionID+".jsonl") { // 번호가 맞는 원문만(weekusage.go noteSession과 같은 검사)
				s.week.addValidPath("codex", in.Transcript, time.Now())
			}
		}
	}
	prevSub := sess.subOnlyLocked(time.Now())
	sess.subagentHook(in, time.Now()) // 서브에이전트 수·목록(subagents.go, S51)
	if sess.Agent == "claude" && in.Event == "SubagentStop" {
		s.week.addPathAsync("claude", in.AgentTrans, time.Now()) // 이번 주 토큰: 서브에이전트 원문 검사(validTranscript)는 세션 잠금 밖에서(weekusage.go)
	}
	if in.AgentID == "" && (in.Event == "UserPromptSubmit" || in.Event == "Stop") {
		sess.bootTurn = true // 턴이 바뀌었다: 재시작 전에 시작한 도구는 더 남지 않는다(decide.go decideCheckPostLocked)
	}
	// 한도 신호 직후 늦게 온 Stop·idle 통지로 실패한 차례를 완료 처리하지 않는다.
	interrupted := !sess.limitSeen.IsZero() || (sess.Check != nil && sess.Check.Stopped != nil && sess.Check.HandedTo == "") ||
		(sess.turnEnded && sess.requestLife.Unfinished)
	// Claude가 터미널에서 먼저 처리하면 권한 훅 연결만 남을 수 있다.
	// 같은 호출 완료 또는 해당 에이전트의 종료만 인정한다. 빈 응답은 승인이 아니다.
	if pr := sess.perm; sess.Agent == "claude" && pr != nil && pr.agentID == in.AgentID {
		finished := in.Event == "PostToolUse" && pr.toolID != "" && pr.toolID == in.ToolUseID
		stopped := (in.Event == "Stop" && !notify && !interrupted && in.AgentID == "" && sess.Subagents.live(time.Now()) == 0) ||
			(in.Event == "SubagentStop" && in.AgentID != "")
		if finished || stopped {
			sess.perm = nil
			if sess.Wait != nil && sess.Wait.ReqID == pr.id {
				sess.State, sess.Wait = sess.busyStateLocked(), nil
			}
			pr.ch <- nil
		}
	}
	switch in.Event {
	case "UserPromptSubmit":
		sess.State, sess.Wait = "working", nil
		if in.AgentID == "" {
			sess.beginLimitTurnLocked()
			sess.clearStoppedLocked()
			sess.requestLife.Unfinished = sess.requestLife.Request
			sess.requestLife.InputPending = false
			if sess.requestLife.Followup == askMarked {
				sess.requestLife.Followup = askTurn
			}
		}
		if sess.askBack == askMarked && in.AgentID == "" {
			sess.askBack = askTurn // 부모 메시지로 시작한 턴(reply_again.go)
		}
		sess.lastReply = ""
		if in.AgentID == "" { // 새 본 차례: 중간 말·진행 줄을 비운다(easy_progress.go)
			sess.turnNo++
			sess.saidMid, sess.act, sess.todosLive = "", "", false
			sess.turnPath, sess.turnOff = sess.Transcript, 0 // 원문이 아직 없으면 0: 새로 쓰일 답은 모두 이번 차례 것
			if fi, err := os.Stat(sess.Transcript); err == nil {
				sess.turnOff = fi.Size() // 이 위치 뒤에 쓰인 답 줄만 이번 차례 답(감사 9KEO ①·6LU0 ②)
			} else if sess.Transcript != "" && !os.IsNotExist(err) {
				sess.turnOff = -1 // 크기를 모름: 중간 말·빈 Stop 답을 믿지 않는다
			}
		}
		sess.turnEnded = false
	case "PostToolUse":
		// 병렬 호출이 끝난 훅이 아직 열린 권한 요청의 단추 카드를 지우지 않게 한다(요청이 끝나면 waitPermission이 푼다)
		openPerm := sess.perm != nil && sess.Wait != nil && sess.Wait.ReqID == sess.perm.id
		if (sess.State == "waiting" || sess.State == "") && !openPerm {
			sess.State, sess.Wait = sess.busyStateLocked(), nil
		}
		if sess.turnEnded && sess.Agent == "codex" {
			log.Printf("훅 %s 턴이 끝난 뒤 온 도구 호출 %s(앞 턴에 남은 호출, 일하는 중으로 바꾸지 않음)", sess.ID, in.ToolName)
		}
		if sess.decideCheckPostLocked(in.ToolUseID) { // 결정 훅 없이 도구가 돎 → 관문 꺼짐(잠금을 잡은 채라 따로 알린다)
			go s.markGateDead(sess, "post-without-decide "+in.ToolName)
		}
		if in.ToolUseID != "" {
			s.saveSoon() // 소비한 digest를 바로 지운다(decide_persist.go)
		}
		sess.hookArtifactTitle(in.ToolName, in.ToolResp) // 아티팩트 산출물 제목(artifact_titles.go, S47b)
		s.trackEditLocked(sess, in, false, time.Now())
		sess.noteToolUseLocked(in.ToolName, in.ToolInput, time.Now())
		if sess.Kind == easyKind && in.AgentID == "" { // 객실 비서의 중간 말을 차례 끝 전에 화면으로(easy_progress.go). 차례 번호를 지금 잡는다
			go s.easySayMid(sess, sess.turnNo)
		}
		// 서브에이전트가 보낸 메시지(잠금을 잡은 채라 따로 돈다). 도구 이름은 Claude·Codex 같은 꼴(codexmcp.go isRailpunchTool)
		if in.AgentID != "" && isRailpunchTool(in.ToolName, "railpunch_send") {
			go s.markFromAgent(sess, in.ToolInput, in.AgentID)
		}
		var ti map[string]any // 표시된 경로를 읽었으면 남긴다(sensitivity.go). 잠금을 잡은 채라 따로 돈다
		if json.Unmarshal(in.ToolInput, &ti) == nil && len(ti) > 0 {
			go s.pathTaint(sess, ti)
		} else if str := ""; json.Unmarshal(in.ToolInput, &str) == nil && str != "" { // Codex apply_patch 등 FREEFORM 도구는 입력이 글(패치 본문) 하나
			go s.pathTaint(sess, map[string]any{"input": str})
		}
	case "PermissionRequest":
		hookWait := r.URL.Query().Get("wait") == "1" && (sess.Agent == "claude" || sess.Agent == "codex")
		if in.ToolName == "AskUserQuestion" {
			// 질문 도구도 권한 요청을 거친다. 훅이 기다리면 사람의 답을 updatedInput.answers로 돌려준다(choices.go).
			if !hookWait {
				break // 질문 내용(PreToolUse에서 만든 선택지)을 덮지 않는다
			}
			qs := parseQuestions(in.ToolInput)
			if len(qs) == 0 {
				break
			}
			pr := &permReq{toolID: in.ToolUseID, agentID: in.AgentID, id: randHex(6), input: in.ToolInput, questions: qs, ch: make(chan []byte, 1)}
			wt := questionWait(qs)
			wt.ReqID, wt.Hooked = pr.id, true
			sess.perm = pr
			first := prev != "waiting"
			sess.State, sess.Wait, sess.StateAt = "waiting", wt, time.Now()
			sess.mu.Unlock()
			if first {
				s.notifyWait(sess, wt)
			}
			log.Printf("훅 %s 질문 %s (답 기다림, 질문 %d개)", sess.ID, pr.id, len(qs))
			s.waitPermission(w, r, sess, pr, permDeadline)
			return
		}
		if hookWait && sess.Agent == "codex" && sess.handoff.Permission == permAutoEdit {
			// 「파일 수정은 자동 허용」(--approve-for-me): 승인 요청은 Codex 자동 검토가 정한다. Codex는 이 훅을 자동 검토보다
			// 먼저 부르므로 여기서 사람 답을 기다리면 자동 검토를 가로채고 「확인 필요」 알림이 간다(12/18 검토).
			// 빈 답(결정 없음)만 돌려준다. 허용을 만들지 않으며, 거절·사람 확인은 Codex 자기 흐름이 맡는다.
			sess.mu.Unlock()
			log.Printf("훅 %s 권한 요청 %s: 자동 검토 세션이라 결정 없이 넘김(알림 없음)", sess.ID, in.ToolName)
			w.WriteHeader(http.StatusOK)
			return
		}
		wt := &Wait{Kind: "permission", Text: permissionText(in.ToolName, in.ToolInput), Manual: true}
		permSummary(wt, in.ToolName, in.ToolInput, firstNonEmpty(in.Cwd, sess.Dir), s.homeDir())
		if hookWait {
			// 이 요청 번호로만 답을 받는다. 결정은 훅의 답(JSON)으로 Claude에 돌아간다(화면에 키를 치지 않는다).
			pr := &permReq{toolID: in.ToolUseID, agentID: in.AgentID, id: randHex(6), suggestions: splitSuggestions(in.Suggest), ch: make(chan []byte, 1)}
			if sess.Agent == "codex" { // Codex는 updatedPermissions가 있으면 fail closed: 제안이 실려 와도 「앞으로 묻지 않기」를 만들지 않는다
				pr.suggestions = nil
			}
			s.fillSuggest(sess, wt, pr.suggestions) // 제안 문구 + 폴더 기억 가능 여부(permdirs.go)
			sess.perm = pr
			wt.ReqID, wt.Manual = pr.id, false
			pr.wait = wt
			sess.mu.Unlock()
			// 대기 카드·알림은 permShowDelay 뒤 이 요청이 아직 열려 있을 때만(곧 거둬지는 요청에 알림이 가지 않게, 12/18 검토).
			// 목록을 읽는 Mac 메뉴바·위젯도 상태로 알림을 내므로 상태도 함께 늦춘다.
			go s.showPermLater(r.Context(), sess, pr, wt, permShowDelay) // 지연 값은 고루틴 시작 전에 잡는다(시험이 전역 값을 바꿔도 경쟁 없음)
			log.Printf("훅 %s 권한 요청 %s (휴대폰 결정 기다림, 제안 %d개, 모드 %q)", sess.ID, pr.id, len(wt.Suggest), in.PermMode)
			s.waitPermission(w, r, sess, pr, permDeadline)
			return
		}
		sess.State, sess.Wait = "waiting", wt
	case "PreToolUse": // AskUserQuestion
		if in.ToolName != "AskUserQuestion" && in.ToolName != "" {
			s.trackEditLocked(sess, in, true, time.Now())
			break
		}
		// 권한 요청 훅이 곧 같은 질문을 기다리는 것으로 바꾼다(그 전까지, 또는 훅이 없으면 키로 고른다)
		if sess.perm != nil && sess.perm.questions != nil {
			break
		}
		wt := questionWait(parseQuestions(in.ToolInput))
		wt.ReqID = randHex(6)
		sess.State, sess.Wait = "waiting", wt
	case "Notification":
		if in.NotifType == "permission_prompt" && sess.Wait == nil && sess.perm == nil {
			sess.State, sess.Wait = "waiting", &Wait{Kind: "permission", Text: fmt.Sprintf("%s (터미널에서 직접 답하세요)", in.Message), Manual: true}
		}
		if in.NotifType == "idle_prompt" && sess.State != "waiting" && sess.perm == nil {
			sess.State = "idle"
		}
	case "Stop":
		if interrupted {
			sess.requestLife.Unfinished = true
			break
		}
		mainStop := in.AgentID == "" && (!notify || (sess.Agent == "codex" && uuidRe.MatchString(in.NotifyThread) && sess.CodexSID == in.NotifyThread))
		if mainStop {
			sess.requestLife.Unfinished = false
			if notify {
				sess.requestLife.InputPending = false
				if sess.askBack == askMarked {
					sess.askBack = askTurn
				}
				if sess.requestLife.Followup == askMarked {
					sess.requestLife.Followup = askTurn
				}
			}
		}
		if mainStop && !sess.turnEnded {
			sess.TaskLife.Turns++
			if !sess.handoffPending {
				sess.contextRequested = false
			}
			sess.TaskLife.OutputBytes = sess.base + int64(len(sess.buf))
		}
		sess.State, sess.Wait = "idle", nil
		if in.AgentID == "" && !notify { // 켜기만 한다. 서브에이전트 Stop이 늦게 와도 본 턴 끝을 되돌리지 않는다(끄는 것은 새 턴만).
			// notify(훅을 믿기 전)로는 켜지 않는다: 그때는 UserPromptSubmit 훅이 없어 새 턴에 꺼지지 않고, 저장돼 다시 켤 때 일하는 중을 내릴 수 있다
			sess.turnEnded = true
		}
		if mainStop && (sess.Agent == "codex" || sess.requestLife.Request) { // 본 턴의 답만 회신에 사용한다
			sess.lastReply = strings.TrimSpace(in.LastMsg)
		}
		if sess.Agent == "codex" { // 사용량(usage.go): 원문 끝의 token_count rate_limits. 원문을 아직 모르면 본 세션 번호로 찾는다
			go codexUsageFrom(sess.Transcript, sess.CodexSID)
		}
		sess.askQ = endsWithQuestion(in.LastMsg) // 끝 글자만(ask.go). 본문은 남기지 않는다
		if sess.askQ {
			log.Printf("물음표로 끝난 턴 %s(railpunch_ask 보조 표시 셈)", sess.ID)
		}
	case "StopFailure":
		if in.AgentID == "" {
			sess.contextRequested = false
		}
		if in.AgentID == "" && sess.handoffPending {
			sess.handoff.StopFailed = true
		}
		if in.AgentID == "" {
			sess.requestLife.Unfinished = true
		}
		sess.State, sess.Wait = "idle", nil
		sess.turnEnded = true
		if in.Error == "rate_limit" && sess.Agent == "claude" {
			until := parseReset(in.ErrDetail+" "+in.LastMsg, time.Now())
			go markLimited("claude", until, "StopFailure rate_limit: "+clip(in.LastMsg, 80))
			go s.markStopped(sess, until, in.LastMsg, sess.limitTurn) // 하던 일이 끊김: 자동으로 넘기지 않고 알리고 버튼으로(stopped.go, S39)
		}
		if in.Error == "model_not_found" && sess.Agent == "claude" && sess.Model != nil && sess.Model.Model != "" && sess.Model.FellBack == nil {
			go s.modelRejected(sess, time.Now()) // 고른 모델 거절 → 기본 모델로(model.go, M1)
		}
	}
	// 다른 에이전트의 종료로 살아 있는 승인 카드가 사라지면 입력만 보이지 않게 막힌다.
	if pr := sess.perm; pr != nil && prevWait != nil && prevWait.ReqID == pr.id && sess.Wait == nil {
		sess.State, sess.Wait = "waiting", prevWait
	}
	// 중대 결정을 기다리는 중이면 다른 훅(병렬 호출의 PostToolUse 등)이 결정 카드를 지우지 못하게 되돌린다
	if d := sess.decideHold.Load(); d != nil {
		sess.State, sess.Wait = "waiting", d.wait
	}
	// 지금 상태가 된 시각: 상태가 바뀔 때, 또는 기다리는 중에 다른 확인 창으로 바뀔 때만(12/5 S12).
	// 예전엔 훅마다 바뀌어 '마지막 훅 시각'이었다. 권한 요청 갈래(위)는 새 창마다 이미 직접 적는다.
	// 내보내는 상태(서브에이전트만 일하는 중이면 working): 「답을 마쳤습니다」는 이것이 working → idle일 때만(12/10).
	// 본 세션이 쉬어도 서브에이전트가 돌면 미루고, 마지막 서브에이전트가 끝나는 훅에서 낸다.
	shown, prevShown := sess.State, prev
	if sess.subOnlyLocked(time.Now()) {
		shown = "working"
	}
	if prevSub {
		prevShown = "working"
	}
	if sess.State != prev || shown != prevShown || sess.StateAt.IsZero() || (sess.State == "waiting" && sess.Wait != prevWait) {
		sess.StateAt = time.Now()
	}
	retryResult := in.Event == "Stop" && in.AgentID == "" && sess.requestLife.Request && !sess.requestLife.Unfinished
	state := sess.State
	stopLast, stopTurn, stopAt := "", sess.turnNo, time.Now() // 차례 번호·받은 시각: 늦게 도는 easyOnStop이 새 차례에 끼지 않게(감사 검토 ③·4VDK ①②)
	if in.Event == "Stop" && in.AgentID == "" {
		stopLast = in.LastMsg
	}
	easyStop := !interrupted && in.Event != "StopFailure" && state == "idle" && shown == "idle" && prevShown == "working"
	if easyStop && sess.Kind == easyKind {
		sess.stopPend++ // 잠금 안에서 올려 다음 차례 중간 말이 이 Stop보다 먼저 들어가지 않게
	}
	waitCard := sess.Wait
	// Stop의 본문과 후속 회신 표시를 같은 턴에서 가져온다. 잠금을 놓으면 새 입력이 들어올 수 있다.
	if !interrupted && in.Event != "StopFailure" && state == "idle" && shown == "idle" && (prevShown == "working" || retryResult) {
		if job := sess.takeReplyLocked(false); job.to != "" {
			go s.sendClaimed(sess, job)
		}
	}
	sess.mu.Unlock()
	// 알림: 답을 기다리기 시작할 때, 일을 마쳤을 때
	if state == "waiting" && prev != "waiting" && waitCard != nil && waitCard.Kind != "decide" { // 중대 결정은 notifyDecide에서 별도로 알린다
		s.notifyWait(sess, waitCard)
	} else if easyStop {
		s.notify(sess, "답을 마쳤습니다", "")
		go s.planCheck(sess)       // 계획 비교의 두 안이 다 나왔으면 비교 카드(arena_plan.go)
		go s.collectNewFiles(sess) // 요청 시작점 뒤 새 결과 파일을 산출물로(outputs.go, S47)
		go func() {                // 이지 모드: 비서 말·맡긴 일의 끝난 일(easy.go)
			if sess.Kind == easyKind {
				defer s.easyStopDone(sess)
			}
			s.easyOnStopTurn(sess, stopLast, stopTurn, stopAt)
		}()
	}
	log.Printf("훅 %s %s → %s", sess.ID, in.Event, state)
	if r.URL.Query().Get("wait") == "1" {
		// 권한 요청 훅(permHookCmd)은 몸통을 에이전트에 그대로 낸다. 결정이 아니면 빈 답이어야 한다:
		// Codex는 모르는 JSON({"ok":true})을 실패로 보고 도구마다 오류 줄을 띄운다(검토 Codex 0.174 소스 확인).
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// busyStateLocked: 권한 답·도구 끝 뒤의 상태(s.mu를 잡은 채). 보통은 working.
// Codex는 턴이 끝난(Stop) 뒤에도 앞 턴에서 기다리지 않고 버려 둔 도구 호출(code mode의 Promise.race 등)이 늦게
// 권한을 묻고 끝나며 PermissionRequest·PostToolUse 훅을 보낸다. 그 턴은 이미 끝나 Stop이 다시 오지 않으므로
// working으로 바꾸면 끝없이 「일하는 중」으로 남는다(12/12 검토: 18:28:17 Stop 뒤 앞 턴의 railpunch_wiki_read가
// 권한을 묻고 18:33:43에 끝남). 그래서 Codex는 Stop 뒤 UserPromptSubmit 전이면 idle로 둔다.
func (s *Session) busyStateLocked() string {
	if s.Agent == "codex" && s.turnEnded {
		return "idle"
	}
	return "working"
}

// waitPermission은 사람의 결정을 기다렸다가 훅에 돌려준다. 10분이 지나거나 Claude가 요청을 거두면
// 아무것도 돌려주지 않는다(Claude가 평소처럼 터미널 권한 창을 띄운다. 그때는 터미널에서 직접 답한다).
// permWaitMax: 사람의 답을 기다리는 최대 시간(훅 curl 600초·Codex timeout 610초보다 짧게). 시험이 줄인다.
var permWaitMax = 590 * time.Second

func (s *Server) waitPermission(w http.ResponseWriter, r *http.Request, sess *Session, pr *permReq, deadline time.Time) {
	var out []byte
	timedOut := false
	select {
	case out = <-pr.ch:
	case <-time.After(time.Until(deadline)):
		timedOut = true
	case <-r.Context().Done():
	}
	sess.mu.Lock()
	lateManual := ""
	if sess.perm == pr {
		sess.perm = nil
		if out == nil && timedOut && pr.wait != nil && (sess.Wait == nil || sess.Wait.ReqID != pr.id) && !sess.Exited && !sess.permShowBlockedLocked(pr) {
			// 내보내기 전에 시간이 다 됨(permShowDelay가 permWaitMax보다 긺): 터미널 창은 살아 있으니 수동 대기로 내보낸다
			lateManual = fmt.Sprintf("%s (터미널에서 직접 답하세요)", pr.wait.Text)
			sess.State, sess.Wait, sess.StateAt = "waiting", &Wait{Kind: pr.wait.Kind, Text: lateManual, Manual: true}, time.Now()
		} else if out == nil && sess.Wait != nil && sess.Wait.ReqID == pr.id {
			if timedOut || pr.questions != nil {
				// 답 없이 시간이 다 됨(또는 질문): 에이전트가 터미널 창을 띄운다(살아 있는 수동 대기)
				sess.Wait = &Wait{Kind: sess.Wait.Kind, Text: fmt.Sprintf("%s (터미널에서 직접 답하세요)", sess.Wait.Text), Manual: true}
			} else {
				// 에이전트가 요청을 거둠(자동 검토·중단 등): 남은 대기는 낡았다. 수동 대기로 바꾸면 목록을 읽는 메뉴바가
				// 다시 알린다. 터미널에 정말 창이 남으면 Claude는 Notification permission_prompt, Codex는 화면 감지가 다시 잡는다.
				sess.State, sess.Wait, sess.StateAt = sess.busyStateLocked(), nil, time.Now()
			}
		}
	}
	lateCard := sess.Wait
	sess.mu.Unlock()
	if lateManual != "" {
		s.notifyWait(sess, lateCard)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// permShowDelay: 훅 권한 요청을 대기 카드·알림으로 내보내기 전 기다리는 시간. 그 안에 거둬지거나 답이 정해진 요청은
// 사람에게 보이지 않는다. Claude가 스스로 permission_prompt 알림을 내는 6초보다 짧게. 시험이 줄인다.
var permShowDelay = 3 * time.Second

// showPermLater: delay 뒤 pr이 아직 이 세션의 열린 권한 요청이면 대기로 내보내고 알린다.
// 그때 다른 대기(중대 결정·질문·훅 검토 등)가 보이고 있으면 덮지 않고, 그것이 풀릴 때까지 delay마다 다시 본다.
// 화면으로 짐작한 수동 실행 허락(ReqID 없음)은 같은 창이라 이 요청 단추로 바꾼다.
func (s *Server) showPermLater(ctx context.Context, sess *Session, pr *permReq, wt *Wait, delay time.Duration) {
	if delay <= 0 {
		delay = time.Millisecond
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		sess.mu.Lock()
		if ctx.Err() != nil || sess.perm != pr || sess.Exited || sess.Ended {
			sess.mu.Unlock()
			log.Printf("훅 %s 권한 요청 %s: 내보내기 전에 끝남(알림 없음)", sess.ID, pr.id)
			return
		}
		if sess.permShowBlockedLocked(pr) {
			sess.mu.Unlock()
			continue
		}
		sess.State, sess.Wait, sess.StateAt = "waiting", wt, time.Now()
		sess.screenAsk, sess.askQAt = nil, time.Time{} // 같은 창의 화면 짐작은 이 단추가 대신한다
		sess.mu.Unlock()
		s.notifyWait(sess, wt)
		return
	}
}

// permShowBlockedLocked: 늦게 내보낼 권한 요청이 지금 보이는 다른 대기를 덮게 되는가(s.mu 안)
func (s *Session) permShowBlockedLocked(pr *permReq) bool {
	if s.decideHold.Load() != nil {
		return true
	}
	if s.State != "waiting" || s.Wait == nil || s.Wait.ReqID == pr.id {
		return false
	}
	return !(s.Wait.Kind == "permission" && s.Wait.Manual && s.Wait.ReqID == "")
}

// answer는 기다리는 요청에 답한다. 요청 번호(reqId)가 지금 기다리는 것과 같아야 한다.
//   - 권한(훅이 기다리는 중): allow / always / deny → 훅 결정 JSON. 화면에 키를 치지 않는다.
//   - 질문(AskUserQuestion): n번째 항목 = 아래 n번 + Enter(질문 도구는 훅으로 답할 수 없어 키로 고른다)
//   - 화면 글자로 짐작한 상태(폴더 믿기, Codex 확인)는 버튼이 없다. 터미널에서 직접 답한다.
func (s *Server) answer(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil || sess.snapshot().Exited {
		http.Error(w, "열려 있는 세션이 아닙니다", 404)
		return
	}
	var req struct {
		Choice  string         `json:"choice"` // allow | always | remember-dir | deny | option | answers
		Index   int            `json:"index"`  // always·remember-dir: 제안 번호, option: 선택지 번호
		ReqID   string         `json:"reqId"`
		Message string         `json:"message"` // deny: 거절 이유(선택)
		Answers map[string]any `json:"answers"` // answers: 질문 글 → 답(글 또는 글 배열)
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	// 중대 결정 대기 중(결정 카드는 /api/decide로만), 휴대폰 입력 관문: 거절은 안전한 쪽이라 관문 밖(phonegate.go)
	if !decidePendingOK(w, sess) || req.Choice != "deny" && !s.phoneGateOK(w, r, sess, "answer") {
		return
	}
	sess.mu.Lock()
	wt, pr := sess.Wait, sess.perm
	if wt == nil || wt.Manual || wt.ReqID == "" || subtle.ConstantTimeCompare([]byte(wt.ReqID), []byte(req.ReqID)) != 1 {
		sess.mu.Unlock()
		http.Error(w, "이미 지나간 요청이거나 화면에서 직접 답해야 하는 요청입니다", 409)
		return
	}
	if wt.Kind == "question" && wt.Hooked {
		s.answerQuestion(w, r, sess, wt, pr, req.Choice, req.Index, req.Answers)
		return
	}
	if wt.Kind == "permission" {
		if pr == nil || pr.id != req.ReqID {
			sess.mu.Unlock()
			http.Error(w, "권한 요청이 이미 끝났습니다", 409)
			return
		}
		dec := map[string]any{}
		switch req.Choice {
		case "allow":
			dec["behavior"] = "allow"
		case "always": // 고른 제안 하나만(choices.go)
			if req.Index < 0 || req.Index >= len(pr.suggestions) {
				sess.mu.Unlock()
				http.Error(w, "없는 제안입니다", 400)
				return
			}
			dec["behavior"] = "allow"
			dec["updatedPermissions"] = []json.RawMessage{pr.suggestions[req.Index]}
		case "remember-dir": // 폴더 권한 기억(permdirs.go): 기억 → 이번 요청은 세션 범위로 허용. 기억이 실패하면 허용하지 않고 4xx
			var dirs []string
			if req.Index >= 0 && req.Index < len(pr.suggestions) {
				dirs = suggestionDirs(pr.suggestions[req.Index])
			}
			agent, project, kind := sess.Agent, sess.Project, sess.Kind
			sess.mu.Unlock()
			if agent != "claude" {
				writeCode(w, 400, "not-claude", "Claude 세션에서만 폴더를 기억합니다", nil)
				return
			}
			if kind == easyKind { // 이지 비서: 기본 프로젝트에 기록되면 그 프로젝트의 Claude 세션이 물려받는다(사용자 결정 범위 밖)
				writeCode(w, 400, "assistant", "비서 세션에서는 폴더를 기억하지 않습니다", nil)
				return
			}
			reals, ok := s.rememberDirFor(w, r, project, sess.ID, dirs)
			if !ok {
				return
			}
			afterRememberDir() // 시험만 끼어든다(기억하는 동안 다른 답이 먼저 온 경우)
			sess.mu.Lock()
			if sess.perm != pr { // 기억하는 동안 다른 답이 먼저 감(기억은 남는다)
				sess.mu.Unlock()
				writeCode(w, 409, "answered", "권한 요청이 이미 끝났습니다", nil)
				return
			}
			dec["behavior"] = "allow"
			// 검사를 지난 실제 경로만 넘긴다(Claude가 보낸 글자 경로가 링크면 나중에 다른 곳을 가리킬 수 있다)
			dec["updatedPermissions"] = []map[string]any{{"type": "addDirectories", "directories": reals, "destination": "session"}}
		case "deny":
			dec["behavior"], dec["message"] = "deny", denyMessage(req.Message)
		default:
			sess.mu.Unlock()
			http.Error(w, fmt.Sprintf("모르는 답입니다: %s", req.Choice), 400)
			return
		}
		out, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PermissionRequest", "decision": dec}})
		sess.perm = nil
		sess.State, sess.Wait, sess.StateAt = sess.busyStateLocked(), nil, time.Now()
		sess.mu.Unlock()
		pr.ch <- out
		what := wt.Text
		if (req.Choice == "always" || req.Choice == "remember-dir") && req.Index < len(wt.Suggest) {
			what += " · " + wt.Suggest[req.Index].Text
		}
		s.audit.log(actorOf(r), "permission-"+req.Choice, sess.ID, what)
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	sess.mu.Unlock()
	if wt.Kind != "question" || req.Choice != "option" || req.Index < 0 || req.Index >= max(len(wt.Options), 1)+1 {
		http.Error(w, "답할 수 없는 요청입니다", 400)
		return
	}
	// 방향키를 하나씩 천천히 보낸다(TUI가 한꺼번에 받으면 놓칠 수 있다).
	for _, k := range splitKeys(strings.Repeat("\x1b[B", req.Index) + "\r") {
		_ = sess.write([]byte(k))
		time.Sleep(60 * time.Millisecond)
	}
	sess.mu.Lock()
	sess.State, sess.Wait, sess.StateAt = sess.busyStateLocked(), nil, time.Now()
	sess.tail = nil // 답한 질문 화면 글자로 다시 "기다림"이 되지 않게
	sess.mu.Unlock()
	s.audit.log(actorOf(r), "answer-option", sess.ID, fmt.Sprintf("%d %s", req.Index, wt.Text))
	writeJSON(w, map[string]bool{"ok": true})
}

// denyMessage: 거절할 때 Claude에 돌려줄 말. 이유를 적었으면 붙인다(터미널의 "아니오, 다르게 하라고 말하기").
func denyMessage(why string) string {
	why = clip(strings.TrimSpace(oneLine(cleanPaste(why))), 1000)
	if why == "" {
		return "사용자가 Railpunch에서 거절했습니다"
	}
	return "사용자가 Railpunch에서 거절했습니다. 사용자의 말: " + why
}

// questionWait: 질문들로 기다림을 만든다(첫 질문은 예전 화면을 위해 Text·Options에도).
func questionWait(qs []Question) *Wait {
	wt := &Wait{Kind: "question", Text: "에이전트가 묻습니다", Questions: qs}
	if len(qs) > 0 {
		wt.Text = qs[0].Question
		if len(qs) > 1 {
			wt.Text = fmt.Sprintf("%s (질문 %d개)", qs[0].Question, len(qs))
		}
		for _, o := range qs[0].Options {
			wt.Options = append(wt.Options, o.Label)
		}
	}
	return wt
}

// answerQuestion: 훅이 기다리는 질문에 답한다. sess.mu를 잡은 채로 부른다(여기서 푼다).
//   - answers: 질문 글 → 답. 모든 질문에 답해야 한다.
//   - option + index: 질문이 하나이고 여러 개 고르기가 아닐 때 그 선택지(알림 버튼·예전 화면).
//   - deny: 답하지 않고 넘김(질문 도구를 거절).
func (s *Server) answerQuestion(w http.ResponseWriter, r *http.Request, sess *Session, wt *Wait, pr *permReq, choice string, index int, answers map[string]any) {
	if pr == nil || pr.id != wt.ReqID || pr.questions == nil {
		sess.mu.Unlock()
		http.Error(w, "질문이 이미 끝났습니다", 409)
		return
	}
	dec := map[string]any{}
	switch choice {
	case "option":
		q := pr.questions[0]
		if len(pr.questions) != 1 || q.Multi || index < 0 || index >= len(q.Options) {
			sess.mu.Unlock()
			http.Error(w, "이 질문은 화면에서 골라 답하세요", 400)
			return
		}
		answers = map[string]any{q.Question: q.Options[index].Label}
		fallthrough
	case "answers":
		if len(answers) != len(pr.questions) {
			sess.mu.Unlock()
			http.Error(w, "모든 질문에 답해 주세요", 400)
			return
		}
		in, err := questionInput(pr.input, pr.questions, answers)
		if err != nil {
			sess.mu.Unlock()
			http.Error(w, err.Error(), 400)
			return
		}
		dec["behavior"], dec["updatedInput"] = "allow", in
	case "deny":
		dec["behavior"], dec["message"] = "deny", "사용자가 질문에 답하지 않고 넘겼습니다"
	default:
		sess.mu.Unlock()
		http.Error(w, fmt.Sprintf("모르는 답입니다: %s", choice), 400)
		return
	}
	out, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PermissionRequest", "decision": dec}})
	sess.perm = nil
	sess.State, sess.Wait, sess.StateAt = sess.busyStateLocked(), nil, time.Now()
	sess.tail = nil
	sess.mu.Unlock()
	pr.ch <- out
	s.audit.log(actorOf(r), "answer-question", sess.ID, wt.Text)
	writeJSON(w, map[string]bool{"ok": true})
}

func splitKeys(k string) []string {
	out := []string{}
	for len(k) > 0 {
		if strings.HasPrefix(k, "\x1b[B") || strings.HasPrefix(k, "\x1b[A") {
			out, k = append(out, k[:3]), k[3:]
			continue
		}
		out, k = append(out, k[:1]), k[1:]
	}
	return out
}

// codexHookCommand: Windows 경로 인용은 Claude와 같은 규칙(hook_wincmd.go). 경로가 안전하면 예전과 같은 글이라 /hooks 신뢰가 유지된다.
func codexHookCommand(mode, unix string) string { return nativeHookCommand(mode, unix) }
func codexDecideConfig() string {
	command, _ := json.Marshal(codexHookCommand("decide=1", codexPreToolHookCmd))
	return fmt.Sprintf("hooks.PreToolUse=[{hooks=[{type=\"command\",command=%s,timeout=340}]}]", command)
}

// codexArgs: 자료 경계가 켜졌을 때만 경계 규칙을 넣고 사용자 config.toml의 MCP를 끈다(boundary.go). 꺼져 있으면 사용자 설정 그대로.
func codexArgs(boundary bool) []string {
	q := func(v string) string { b, _ := json.Marshal(v); return string(b) } // JSON 문자열은 TOML 문자열로도 맞다
	notify := "notify=[" + strings.Join([]string{q("/bin/sh"), q("-c"), q(codexNotify), q("railpunch")}, ",") + "]"
	if runtime.GOOS == "windows" {
		exe, _ := os.Executable()
		notify = "notify=[" + q(exe) + "," + q("codex-hook") + "," + q("notify") + "]"
	}
	args := []string{"-c", notify}
	// paste burst 끄기(12/12 검토): Codex는 빠르게 몰려 들어온 글자를 붙여넣기로 보고, 그 뒤 120ms 안에 처리한 Enter를
	// 보내기가 아니라 줄바꿈으로 넣는다(tui/src/bottom_pane/paste_burst.rs PASTE_ENTER_SUPPRESS_WINDOW, 시작 중 입력 칸도 같음).
	// 서버가 첫 지시문을 글자로 넣으면 긴 지시문은 Codex가 늦게 처리해 마지막 Enter가 그 창 안에 들어가 보내지지 않았다.
	// 끄면 Enter는 늘 보내기다. Railpunch의 사람 붙여넣기(웹 xterm·iOS·서버 메시지)는 모두 괄호 붙여넣기(ESC[200~)라 영향이 없고,
	// 괄호 없이 빠르게 들어오는 글(일부 받아쓰기·IME 묶음)만 붙여넣기 묶음으로 보지 않게 된다. 키는 [tui] 쪽(최상위 키는 옛 대체값)
	args = append(args, "-c", "tui.disable_paste_burst=true")
	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "Stop", "SubagentStart", "SubagentStop"} { // SessionStart는 결정 관문 판단에 쓰지 않는다(검토 공용 정의). 서브에이전트(subagents.go, 입력 칸은 Claude와 같음)
		args = append(args, "-c", fmt.Sprintf("hooks.%s=[{hooks=[{type=%s,command=%s,timeout=5}]}]", ev, q("command"), q(codexHookCommand("event", codexHookCmd))))
	}
	// 실행 허락(12/10 「Codex를 Claude만큼」 ①): Claude처럼 서버가 사람의 답을 기다렸다가 결정 {behavior, message}를 돌려준다.
	// Codex 0.174는 updatedPermissions·updatedInput·interrupt가 있으면 fail closed라 서버가 넣지 않는다(answer).
	// 10분 안에 답이 없으면 아무것도 내지 않아 Codex 자체 승인 화면으로 돌아간다. 정의가 바뀌면 사용자가 /hooks에서 한 번 다시 믿는다.
	args = append(args, "-c", fmt.Sprintf("hooks.PermissionRequest=[{hooks=[{type=%s,command=%s,timeout=610}]}]", q("command"), q(codexHookCommand("wait=1", codexPermHookCmd))))
	// 중대 결정 관문(decide.go): PreToolUse Codex판(matcher 없음, timeout 340, hookcurl.go). Codex판은 바꾸면 사용자가 /hooks에서 다시 믿어야 하므로, 다른 Codex 훅 고침과 묶어 한 번에
	args = append(args, "-c", codexDecideConfig())
	// Railpunch MCP(codexmcp.go): 경계와 상관없이 붙인다. 붙이면 위키 안내도 Claude처럼 함께 준다
	mcpArgs, mine := codexMCPArgs()
	args = append(args, mcpArgs...)
	prompt := markPrompt + "\n\n" + subagentPrompt
	if mine != "" {
		prompt = sessionPrompt()
	}
	if !boundary { // 표식 안내는 늘(msgmark.go). 사용자 config.toml에 developer_instructions가 있으면 덮지 않는다. 경계 규칙은 경계가 켜진 프로젝트만
		if !userCodexDevInstr() {
			args = append(args, "-c", "developer_instructions="+q(prompt))
		}
		return args
	}
	args = append(args, "-c", "developer_instructions="+q(prompt+"\n\n"+codexBoundaryText()))
	allowed := allowedCodexMCP()
	for _, name := range codexMCPNames() { // 사용자 전역 MCP는 끈다. boundary.json codexMCP 허용 목록(원격 기록 도구)만 남긴다(boundary.go)
		if name == mine || (mine == codexMCPAlt && name == codexMCPName) { // 우리 것은 남기고, 이름이 부딪힌 사용자 것은 위에서 이미 껐다
			continue
		}
		if !slices.Contains(allowed, name) {
			args = append(args, "-c", "mcp_servers."+name+".enabled=false")
		}
	}
	return args
}
