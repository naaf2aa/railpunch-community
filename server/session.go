package main

import (
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// 새로 붙는 화면에 다시 보여줄 최근 출력의 크기.
const scrollbackBytes = 512 * 1024

type Session struct {
	meter       transcriptMeter
	act         string     // 객실 진행 줄: 마지막 도구의 종류(actKind, easy_progress.go). 저장하지 않음
	actAt       time.Time  // 그 도구가 끝난 때
	firstActAt  time.Time  // 첫 도구가 끝난 때(객실 단계 시간: 발권→실제 시작)
	saidMid     string     // 객실 비서: 이번 차례 중간에 화면에 흘려보낸 마지막 말(원문 answer 꼴 clip 3000, Stop이 같은 말을 다시 넣지 않게)
	midMu       sync.Mutex // 객실 중간 말을 한 세션에 하나씩(원문 읽기부터 넣기까지, easy_progress.go). 뒤에 잡은 쪽이 늘 최신 원문을 읽어 순서가 뒤집히지 않는다
	todosLive   bool       // 이번 차례에 Todos를 갱신함(객실 진행 줄). 새 차례·서버 다시 켜기에서는 꺼져 지난 목록을 세지 않는다
	turnOff     int64      // 본 차례 UserPromptSubmit 때 원문 크기(turnPath): 계량이 이보다 뒤를 읽어야 이번 차례 답으로 믿는다
	turnPath    string
	stopPend    int             // 아직 처리 중인 객실 Stop 수: 이것이 있으면 중간 말을 미룬다(앞 차례 답보다 먼저 들어가지 않게, 감사 4VDK ②)
	turnNo      int             // 본 차례 번호(UserPromptSubmit마다 하나씩). 늦게 끝난 앞 차례 중간 말을 버린다
	ID          string          `json:"id"`
	Project     string          `json:"project"`
	Agent       string          `json:"agent"`
	Prompt      string          `json:"prompt"`
	Meta        json.RawMessage `json:"meta,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	LastOut     time.Time       `json:"lastOutput"`
	Exited      bool            `json:"exited"`
	Artifacts   []string        `json:"artifacts,omitempty"` // 출력에 나온 Claude 아티팩트 주소
	State       string          `json:"state,omitempty"`     // 훅이 알려 준 상태: working | waiting | idle (셸은 비어 있음)
	Wait        *Wait           `json:"wait,omitempty"`      // 사람의 답을 기다리는 내용
	StateAt     time.Time       `json:"stateAt,omitempty"`
	Links       []Link          `json:"links,omitempty"`         // 다른 세션에 보낸 메시지(mcp.go)
	Pending     []PendingMsg    `json:"pending,omitempty"`       // 다른 세션이 보내려는 메시지(사람이 '보내기'를 눌러야 전달)
	CreatedBy   string          `json:"createdBy,omitempty"`     // 누가 만들었나: mac | device:… | access:… (서버가 기록, 위조 불가)
	Dir         string          `json:"dir,omitempty"`           // 세션을 연 폴더
	CreatedName string          `json:"createdName,omitempty"`   // 만든 사람 이름(지금은 Mac 사용자 이름, personal.go ownerName)
	Ended       bool            `json:"ended,omitempty"`         // 사람이 "끝"으로 정함(END)
	ClaudeSID   string          `json:"claudeSession,omitempty"` // Claude 자체 세션 번호(훅이 알려 줌)
	CodexSID    string          `json:"codexSession,omitempty"`  // Codex 자체 세션 번호(훅이 알려 줌, codex resume — 12/10)
	Name        string          `json:"name,omitempty"`          // Claude에서 /rename으로 붙인 세션 이름(sessname.go)
	Peer        string          `json:"peer,omitempty"`          // Claude 세션 간 메시지 주소(예: railpunch-93, peers.go). 세션 안에 claude가 돌 때만
	Transcript  string          `json:"-"`                       // Claude 대화 원문 경로(화면에는 내지 않음)
	OutBytes    int64           `json:"outBytes"`                // 지금까지 나온 출력 바이트(데이터량 재기)
	TaskLife    TaskLifeView    `json:"taskLife,omitzero"`
	ReplyTo     string          `json:"replyTo,omitempty"`    // MCP request·review로 만든 세션: 끝나면 마지막 말을 이 세션에 돌려준다(mcp_agents.go)
	Depth       int             `json:"depth,omitempty"`      // 세션이 만든 세션의 깊이(사람이 만든 것은 0)
	Check       *Checkpoint     `json:"check,omitempty"`      // 요청 시작점·한도로 멈춤 기록(stopped.go, S39). 바꿀 때는 새 값으로 갈아 끼운다
	Replied     bool            `json:"replied,omitempty"`    // 결과를 돌려줬는지(한 번만)
	Seen        []string        `json:"seen,omitempty"`       // 읽은 등급 자료의 표시 번호(sensitivity.go)
	MsgUnread   int             `json:"msgUnread"`            // 이 세션이 받은 안 읽은 메시지 수(목록에서만 채움, messages.go counts)
	MsgWaiting  int             `json:"msgWaiting"`           // 이 세션에 가려고 기다리는 메시지 수(pending+auto)
	MsgPending  int             `json:"msgPending"`           // 그중 사람이 보내기를 눌러야 하는 것(pending, auto 제외)
	MsgQuiet    int             `json:"msgQuiet,omitempty"`   // 깨우지 않음으로 쌓인 메시지(nowake.go, Pending의 quiet). 화면 「쌓인 메시지 N」용
	Typing      bool            `json:"typing"`               // 입력창에 사람이 치던 글이 남았나(참·거짓만, 글은 싣지 않음. typing.go typed, 12/5 S24)
	Mark        string          `json:"mark,omitempty"`       // 사람이 고른 티켓 강조 이름 열쇠(marks.go, 1.2.0). 끝나고 보관돼도 남는다
	Ask         *SessionAsk     `json:"ask,omitempty"`        // 세션이 railpunch_ask로 물은 열린 질문 하나(ask.go, 1.2.0). 끝난 세션에는 싣지 않는다
	AskGuess    bool            `json:"askGuess,omitempty"`   // 「대답 기다림?」 약한 표시(ask.go): 턴이 물음표로 끝나고 3분 쉼, 열린 질문 없음. 목록에만
	Tags        []string        `json:"tags,omitempty"`       // 세션 태그(tags.go, 12/7 S46). 바꿀 때는 새 조각으로 갈아 끼운다
	Outputs     []Output        `json:"outputs,omitempty"`    // 산출물(outputs.go, 12/7 S47). Artifacts는 웹 W69 뒤 정리
	Subagents   *Subagents      `json:"subagents,omitempty"`  // Claude·Codex 서브에이전트 수·목록(subagents.go, S51·12/10)
	SubOnly     bool            `json:"subOnly,omitempty"`    // 본 세션은 쉬고 서브에이전트만 도는 중(state는 working으로 내보냄, 12/10). 개수는 subagents.running
	Model       *ModelSel       `json:"model,omitempty"`      // 고른 tier·모델·추론 강도와 거절 기록(model.go, M1). 바꿀 때는 새 값으로 갈아 끼운다
	Chrome      bool            `json:"chrome,omitempty"`     // claude --chrome으로 열었음(chrome.go, 1.2.0). 이 Mac 화면만 켠다
	Remote      string          `json:"remote,omitempty"`     // SSH 원격 세션의 원격지 id(ssh_api.go, 1.3.0 ①). agent "ssh"만
	EndReason   string          `json:"endReason,omitempty"`  // 끝 이유(hold-ssh 'e' 조각): remote-lost | hostkey-wait | hostkey-changed | hostkey-revoked | connect-failed | jump-forward-denied. 다른 세션은 비어 있음
	Progress    *int            `json:"progress,omitempty"`   // 원격 SSH 세션 진행률 0~100(remote_status.go). 알 수 없으면 없음
	Result      string          `json:"result,omitempty"`     // 원격 SSH 세션: done | error(OSC 7501만). 다음 working에서 지움
	StateGuess  bool            `json:"stateGuess,omitempty"` // 원격 SSH 세션 상태가 짐작(화면 모양·알림 신호)에서 옴
	GateState   string          `json:"gateState,omitempty"`  // 중대 결정 관문(decide.go, 1.3.0): ""=확인 안 됨 | ok(결정 훅을 받음) | dead(훅 없이 도구가 돎) | nohook(Codex 훅을 믿지 않음)
	DecideEnd   *DecideEndOut   `json:"decideEnd,omitempty"`  // 마지막으로 끝난 중대 결정(끝난 뒤 1분, decide.go)
	Kind        string          `json:"kind,omitempty"`       // 세션 종류: ""=보통 | assistant(이지 모드 비서, Mac마다 하나, easy.go). 보통 목록·숫자·디스패처에서 빠진다
	EasyWork    bool            `json:"easyWork,omitempty"`   // 이지 비서가 연 작업 세션(1.4.1): 출력에서 md·txt·docx·xlsx·pptx·csv 경로도 결과물로 잡는다(outputs.go docRe)

	RememberedDirs int `json:"rememberedDirs,omitempty"` // 열 때 --settings additionalDirectories로 넘긴 「이 프로젝트에서 계속 허용한 폴더」 수((i) 패널, permdirs.go)

	shelving         bool
	contextRequested bool         // 현재 에이전트에 인계 작성을 요청한 차례
	adviceHeld       map[int]bool // 넘기기 권고: 붙이는 중인 예약 단계(저장하지 않음, 재시작하면 사라짐, dispatch_size.go)
	handoffPending   bool
	handoff          taskHandoff
	requestLife      requestLife
	spawning         int // 인계와 자식 발권이 겹치지 않게 발권 중인 호출을 센다

	decideHold           atomic.Pointer[decision] // 확인을 기다리는 중대 결정(decide.go). 있으면 write가 Esc·Ctrl-C 한 바이트만 받는다
	decidePend           map[string]int           // 결정 훅은 받았고 PostToolUse는 아직인 tool_use_id와 그 횟수(생존 확인, decide.go)
	decidePendN          int                      // decidePend 횟수의 합(상한 decidePendingMax)
	decideOrder          []string                 // decidePend에 더한 순서(가장 오래된 것부터 버리기용, 지워진 id가 섞여 있음)
	decidePendPrev       []string                 // 지난 서버의 미완료 digest(같은 holder에 다시 붙었을 때만, 소비만 한다, decide_persist.go)
	decidePendHeld       []string                 // 일시 오류로 아직 못 붙은 세션의 digest. reconnectHeld가 같은 holder에 붙으면 decidePendPrev로 옮기고, 그 밖의 revive는 버린다
	decideGot            bool                     // 이 서버가 이 세션의 결정 훅을 실제로 받았음(메모리)
	decideConfiguredHere bool                     // 서버가 결정 훅을 붙여 시작했고 이후 꺼짐이 확인되지 않음.
	bootTurn             bool                     // 이 서버가 켜진 뒤 이 세션의 턴 경계(UserPromptSubmit·Stop)를 봤음(메모리). 재시작 전에 연 세션은 이것 전까지 관문 판정을 하지 않는다(decide.go)
	askBack              int                      // 부모(ReplyTo)가 보낸 메시지가 들어갔다: 이 턴 끝에 결과를 다시 돌려준다(메모리, reply_again.go)
	hookAny              bool                     // 이 서버가 이 세션의 훅(종류 불문, notify 제외)을 받았음(메모리)
	screenAsk            *Wait                    // 화면으로 짐작한 Codex 실행 허락(내보내기 전, permShowDelay 뒤 확인, 12/18 검토)
	askQAt               time.Time                // 실시간 출력에 Codex 실행 허락 물음이 보인 시각(선택지가 다음 조각에 올 때 잇기, codexAskLive)
	decideEnd            decideEndEv              // 마지막으로 끝난 결정(ws·rtc 출력 고리가 ver를 보고 한 번 알린다)

	hookToken  string
	askQ       bool      // 마지막 턴이 물음표로 끝났다(Stop 훅 끝 글자만, 본문은 남기지 않음, ask.go)
	lastReply  string    // Codex 마지막 답(본 세션 Stop 훅 last_assistant_message, 메모리만·저장하지 않음): 맡긴 일 결과(arena.go lastWords)
	otail      []byte    // 산출물 찾기용 출력 꼬리(outputs.go, tail보다 길다)
	titleScan  bool      // 대화 원문에서 아티팩트 제목을 한 번 훑었음(artifact_titles.go)
	exitAt     time.Time // 이 서버가 프로세스 끝을 본 시각(reply_end.go). 지난 서버 때 끝난 것은 비어 있다
	lost       bool      // 서버를 다시 켤 때 보관 프로세스가 없어 끊김(reply_end.go)
	recovering bool      // 복구 진행 중(중복 복구 방지, mu 아래, recover_session.go)

	claudeStartupBlocked bool // 신뢰·안내 창 뒤 입력 칸을 기다린다

	initPending bool         // 첫 지시문을 아직 넣지 않음(initprompt.go, 실행 인자로 넘기지 않는다)
	replyHeldAt time.Time    // 서브에이전트가 돌아 결과 돌려주기를 미룬 때(reply_end.go holdReply, S51b)
	rejectSeen  bool         // Codex 모델 거절 문구를 이미 봄(model.go)
	onReject    func(string) // 거절 문구를 봤을 때(model | effort, 서버가 넣어 줌, model.go)
	limitTurn   uint64
	limitTail   []byte
	limitSeen   time.Time
	onLimit     func(time.Time, uint64)
	Touched     []Touch `json:"-"` // 도구가 고친 파일(recover.go). 화면 목록에는 싣지 않고 sessions.json에만. 새 조각으로 갈아 끼운다
	Todos       []Todo  `json:"-"` // 마지막 할 일 목록(TodoWrite·update_plan, recover.go). 화면 목록에는 싣지 않음
	burst       []byte  // 마지막 화면 묶음(쉬었다 나온 출력부터, 제어 문자 뺌)
	burstAt     time.Time
	codexRow    int                      // 첫 지시문을 그린 마지막 커서 행. 0은 알 수 없음(s.mu)
	codexTyping string                   // 첫 지시문 입력 중에만 보관하는 최근 입력 문맥(s.mu)
	markTail    []byte                   // Codex 표지 찾기용 앞 조각 끝(initprompt.go codexMarks)
	markPos     int64                    // 지금까지 본 출력 바이트(제어 문자 뺌)
	inputPos    int64                    // Codex 빈 입력 칸 표지가 마지막으로 끝난 자리(0 = 아직 못 봄)
	blockPos    int64                    // Codex 선택 창 표지가 마지막으로 끝난 자리
	holdWait    *Wait                    // 첫 지시문 전 Codex 선택 창 때문에 서버가 건 확인 필요(initprompt.go holdForChoice). 잠자기 방지에서 뺀다
	hookAt      time.Time                // 마지막으로 훅이 온 때(셸에서 띄운 claude도 대리 파일로 훅이 온다)
	permSlot    chan struct{}            // 병렬 권한 훅이 앞 요청의 응답 통로를 덮지 않게 한다
	perm        *permReq                 // 지금 사람의 결정을 기다리는 권한 요청(hooks.go)
	notifyWait  func(*Wait)              // 지연된 화면 알림도 실제로 남은 카드인지 다시 확인한다
	notify      func(title, body string) // 휴대폰 알림(서버가 넣어 줌)
	inMu        sync.Mutex               // 사람 입력과 메시지 전달(붙여넣기+Enter)이 섞이지 않게(typing.go)
	humanAt     time.Time                // 마지막 사람 키
	stagedInput bool                     // 제출을 보류한 뒤 터미널에서 확인할 입력(typing.go)
	typed       bool                     // 입력창에 사람이 치던 글이 남았나(typing.go)
	lineN       int                      // 입력 줄 글자 수 어림(-1 모름, 내용 없음, typing.go lineAfter 1.1.5)
	humanKind   string                   // 마지막 사람 키 종류(로그용, 내용 없음, typing.go S29)
	humanAny    time.Time                // 마지막 사람 키(메뉴 숫자·자동 응답 빼지 않음). trust 띠 풀기(1.1.1 Q3)·「알아서」 reuse 거르기(1.1.4)에 쓴다
	trustSeen   bool                     // 폴더 믿기 창을 이미 한 번 잡음(세션당 한 번만, 1.1.1 Q3)
	turnEnded   bool                     // 본 턴이 Stop 훅으로 끝났고 새 턴 전(hooks.go busyStateLocked). 저장한다(store.go). 새 턴(UserPromptSubmit·setState working)이 끈다
	deliveredAt time.Time                // 마지막으로 메시지를 넣은 때
	ExitCode    int                      `json:"exitCode"`
	Recover     string                   `json:"recover,omitempty"`     // 보관 프로세스를 잃은 세션: reconnecting | unreachable | gone(recover_session.go)
	RecoverMode string                   `json:"recoverMode,omitempty"` // gone일 때: agent | shell | none
	RecoverWhy  string                   `json:"recoverWhy,omitempty"`  // none인 까닭: no-conversation | remote
	sock        string                   // 보관 프로세스 주소(서버를 다시 켜면 여기로 다시 붙는다)
	rs          *remoteState             // 원격 SSH 세션 상태 해석(remote_status.go)

	onRemote func(kind string, at time.Time) // 원격 SSH 세션의 접속 결과를 원격지 기록으로(서버가 넣어 줌, remotes_result.go)
	resKind  string                          // onRemote가 생기기 전에 받은 결과(mu 아래)
	resAt    time.Time

	mu     sync.Mutex
	termMu sync.RWMutex // term 포인터만 지킨다(복구 recover_session.go가 바꾼다). mu 아래서 write를 부르는 곳이 있어 mu와 따로 둔다. 잠금 순서 mu → termMu
	term   Terminal
	buf    []byte // 최근 출력
	base   int64  // buf[0]의 절대 위치
	subs   map[chan struct{}]struct{}
	tail   []byte // 주소가 두 조각으로 나뉘어 와도 찾게 남겨 두는 앞부분
	cols   uint16
	rows   uint16

	namePath string // 이름을 읽은 원문과 읽은 위치(sessname.go)
	nameOff  int64
	naming   bool

	viewers map[string]*viewerInfo // 지금 보는 기기(control.go)
	ctlKey  string                 // 조작하는 기기 열쇠
	ctlVer  int64                  // 조작권이 바뀔 때마다 오른다
}

// launchEnv: 보관 프로세스에 줄 환경 변수와 Codex MCP를 채운 실행 인자(새 세션과 복구가 같은 길을 쓴다).
func launchEnv(id string, args, extraEnv []string) (env, outArgs []string) {
	env = append(childEnv(), // 실행 설정 변수(RAILPUNCH_ADDR 등)는 물려주지 않는다(config.go)
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"LANG=ko_KR.UTF-8",
		"HATCH_SESSION="+id,
		"RAILPUNCH_SESSION="+id,
		"BASH_SILENCE_DEPRECATION_WARNING=1", // Mac bash의 "zsh로 바꾸세요" 안내를 끈다
	)
	env = append(env, extraEnv...)
	env = withEnvPath(env) // 배포판: 앱이 남긴 로그인 셸 PATH를 앞에(envfile.go)
	// Codex Railpunch MCP 주소(그 세션 id)를 채운다. 값이 없으면 그 -c 쌍을 뺀다(codexmcp.go)
	return env, fillCodexMCP(args, env)
}

func startSession(state, id, project, dir, agent, prompt string, args []string, meta json.RawMessage, extraEnv []string, hookToken string) (*Session, error) {
	env, args := launchEnv(id, args, extraEnv)
	s := &Session{
		ID: id, Project: project, Agent: agent, Prompt: prompt, Meta: meta, hookToken: hookToken,
		CreatedAt: time.Now(), subs: map[chan struct{}]struct{}{}, cols: 100, rows: 30,
		decideConfiguredHere: launchHasDecideHook(agent, args),
	}
	if agent == "claude" {
		s.claudeStartupBlocked = runtime.GOOS == "windows" || runtime.GOOS == "linux"
		s.RememberedDirs = settingsDirCount(args) // 이 세션에 넘긴 계속 허용한 폴더 수(permdirs.go)
	}
	term, sock, err := openTerminal(state, id, args, dir, env, s.cols, s.rows)
	if err != nil {
		return nil, err
	}
	s.term, s.sock = term, sock
	go s.pump()
	return s, nil
}

// resumeSession은 다시 켠 서버가 남아 있던 세션에 다시 붙는다. 보관 프로세스가 그동안의 출력을 다시 보내 준다.
func resumeSession(r sessRec) *Session {
	s := &Session{
		ID: r.ID, Project: r.Project, Agent: r.Agent, Prompt: r.Prompt, Meta: r.Meta, CreatedAt: r.CreatedAt, LastOut: r.LastOut,
		Artifacts: cleanArtifacts(r.Artifacts), State: r.State, Wait: r.Wait, StateAt: r.StateAt, Links: r.Links, CreatedBy: r.CreatedBy, CreatedName: r.CreatedName, Dir: r.Dir, Ended: r.Ended, ClaudeSID: r.ClaudeSID, CodexSID: r.CodexSID, Transcript: r.Transcript, Exited: r.Exited, ExitCode: r.ExitCode, handoff: r.Handoff, handoffPending: r.Handoff.Next != "", askBack: r.RequestLife.Followup, requestLife: r.RequestLife, TaskLife: r.TaskLife, ReplyTo: r.ReplyTo, Depth: r.Depth, Replied: r.Replied, Seen: r.Seen, Check: r.Check, Mark: r.Mark, Ask: r.Ask, RememberedDirs: r.RememberedDirs, Tags: normTags(r.Tags), Outputs: migrateOutputs(r.Outputs, cleanArtifacts(r.Artifacts), r.LastOut), titleScan: r.TitleScan, initPending: r.InitPending, Subagents: r.Subagents, Model: r.Model, Chrome: r.Chrome, Remote: r.Remote, EndReason: r.EndReason, turnEnded: r.TurnEnded, Kind: r.Kind, EasyWork: r.EasyWork,
		Touched: r.Touched, Todos: r.Todos, typed: r.Draft.Typed, stagedInput: r.Draft.Staged, lineN: r.Draft.LineN, humanAt: r.Draft.At,
		hookToken: r.HookToken, sock: r.Sock, decideConfiguredHere: r.DecideConfiguredAtLaunch, subs: map[chan struct{}]struct{}{}, cols: 100, rows: 30,
	}
	// 구버전에서 보관함을 통해 다시 연 대화만 보정한다. meta의 권한 값은 신뢰하지 않는다.
	s.claudeStartupBlocked = r.InitPending && r.Agent == "claude" && (runtime.GOOS == "windows" || runtime.GOOS == "linux")
	s.Name = s.handoff.InheritedName
	s.restoreReopenPermission()
	// 저장 주기 사이의 직접 입력 여부를 증명할 수 없어 복구된 자식은 보관만 허용한다.
	if s.requestLife.Request {
		s.requestLife.Uncertain = true
	}
	// 미완료 결정 digest: 같은 holder에 붙을 때만 쓴다(decide_persist.go)
	pend := decidePendLoad(r.DecidePend)
	s.Subagents.closeRunning(time.Now(), false) // 서버를 다시 켜는 동안 놓친 끝 신호가 있을 수 있어 running은 정리(S51)
	s.fixEndedTurn()
	if (s.Exited && r.Recover == "") || s.sock == "" || (s.Ended && r.Recover != "") {
		if s.Ended {
			s.clearRecoverLocked()
		}
		s.Exited = true
		return s
	}
	term, err := attachHeld(s.sock)
	if err != nil {
		s.Exited, s.ExitCode = true, -1
		s.exitAt = time.Now()
		if holderGone(err) { // 보관 프로세스가 없다(컴퓨터를 다시 켰거나 1시간이 지남). 사람이 복구를 눌러야 이어 연다
			s.lost = true
			s.markRecoverable()
		} else { // 일시 오류(시간 초과·권한 확인 지연 등): 프로세스가 살아 있을 수 있어 새로 띄우지 않고 다시 붙어 본다
			s.exitAt = time.Time{} // 끊김 알림(reply_end.go)을 미룬다
			s.Recover = recoverReconnecting
			s.decidePendHeld = pend
		}
		return s
	}
	s.Exited, s.ExitCode = false, 0
	s.decidePendPrev = pend
	s.term = term
	go s.pump()
	return s
}

var endReasonLogRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func (s *Session) pump() {
	term := s.getTerm() // 이 pump가 읽는 터미널(복구가 다른 것으로 바꿔도 이 고루틴은 자기 것만 본다)
	b := make([]byte, 32*1024)
	for {
		n, err := term.Read(b)
		s.pollRemoteResult() // 원격 SSH 세션의 접속 결과('c', remotes_result.go). 다른 터미널은 아무것도 하지 않는다
		if n > 0 {
			s.mu.Lock()
			if s.Agent == "codex" {
				s.buf = appendCodexOutput(s.buf, b[:n])
			} else {
				s.buf = append(s.buf, b[:n]...)
			}
			if over := len(s.buf) - scrollbackBytes; over > 0 {
				s.buf = append([]byte(nil), s.buf[over:]...)
				s.base += int64(over)
			}
			s.LastOut = time.Now()
			s.noteBurst(b[:n], s.LastOut)
			rr, _ := term.(interface{ LastReadReplay() bool })
			replay := rr != nil && rr.LastReadReplay()
			s.scanArtifacts(b[:n], replay)
			var rsReply []byte
			var rsNote *remoteNote
			if s.Agent == sshAgentKind { // 원격 SSH 세션 상태(remote_status.go). 다시 붙을 때의 옛 출력이면 답·알림 없음
				rsReply, rsNote = s.remoteStatus(b[:n], replay, s.LastOut)
			}
			cands := s.findOutputs(b[:n])
			rejected := s.codexRejectCheck(b[:n], s.LastOut) // "" | model | effort(model.go)
			onReject := s.onReject
			for ch := range s.subs {
				select { // 깨우기만 한다. 밀린 출력은 화면이 읽을 때 한꺼번에 가져간다.
				case ch <- struct{}{}:
				default:
				}
			}
			s.mu.Unlock()
			if rsReply != nil { // OSC 7501 질의 답(고정 10바이트). 사람 붙여넣기 사이에 끼지 않게 inMu 안에서, pump는 막지 않게 따로
				go func(term Terminal, r []byte) {
					s.inMu.Lock()
					defer s.inMu.Unlock()
					_, _ = term.Write(r)
				}(term, rsReply)
			}
			if rsNote != nil && s.notify != nil {
				go s.notify(rsNote.title, rsNote.body)
			}
			s.addFiles(cands)
			if rejected != "" && onReject != nil {
				go onReject(rejected)
			}
		}
		if err != nil {
			break
		}
	}
	code := term.Wait()
	term.Close()
	s.mu.Lock()
	s.Exited, s.ExitCode, s.StateAt = true, code, time.Now()
	if er, ok := term.(interface{ EndReason() string }); ok { // SSH 원격 세션만(hold_unix.go 'e')
		s.EndReason = er.EndReason()
	}
	s.exitAt = s.StateAt
	s.Subagents.closeRunning(s.StateAt, false) // 끝난 세션의 서브에이전트는 더 돌지 않는다(S51)
	for ch := range s.subs {
		close(ch)
	}
	s.subs = map[chan struct{}]struct{}{}
	id, remote, reason := s.ID, s.Remote, s.EndReason
	s.mu.Unlock()
	if remote != "" { // 원격 세션 끝(실기 C1): 원격지는 id만(이름·주소 원문은 쓰지 않음), 원격이 스스로 끝나 이유가 비면 「-」
		switch {
		case reason == "":
			reason = "-"
		case !endReasonLogRe.MatchString(reason): // 지금은 hold-ssh 고정 코드뿐. 나중에 원문이 들어와도 줄이 깨지지 않게
			reason = strconv.Quote(reason)
		}
		log.Printf("SSH 세션 끝 %s (원격지 %s, 끝 이유 %s, 종료 코드 %d)", id, remote, reason, code)
	}
}

// subscribe는 새 출력이 생기면 깨워 줄 채널과, 지금 끝 위치를 돌려준다(처음엔 버퍼 처음부터 읽는다).
func (s *Session) subscribe() (chan struct{}, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan struct{}, 1)
	if !s.Exited {
		s.subs[ch] = struct{}{}
	} else {
		close(ch)
	}
	return ch, s.base
}

func (s *Session) unsubscribe(ch chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.subs[ch]; ok {
		delete(s.subs, ch)
		close(ch)
	}
}

// readFrom은 off 이후의 출력을 돌려준다. 너무 밀려서 버려진 부분은 건너뛴다.
func (s *Session) readFrom(off int64) ([]byte, int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	end := s.base + int64(len(s.buf))
	// 서버를 다시 켜서 위치가 처음부터 다시 세어지면 휴대폰이 아는 위치가 끝보다 클 수 있다.
	// 그때는 남아 있는 처음부터 다시 보낸다(휴대폰은 시작 위치가 자기 위치보다 앞이면 화면을 비우고 새로 그린다).
	if off < s.base || off > end {
		off = s.base
	}
	data := append([]byte(nil), s.buf[off-s.base:]...)
	return data, end, s.Exited
}

func (s *Session) getTerm() Terminal {
	s.termMu.RLock()
	defer s.termMu.RUnlock()
	return s.term
}

func (s *Session) write(p []byte) error {
	term := s.getTerm()
	if term == nil {
		return errors.New("끝난 세션입니다")
	}
	// 중대 결정을 기다리는 동안: 세션에 닿는 모든 쓰기(입력·답하기·전달·첫 지시문·/model…)를 여기 한 곳에서 막는다(⑥ 보통 5).
	// 취소(Esc·Ctrl-C 한 바이트)만 받는다. 취소는 도구 호출을 거두는 안전한 쪽이다.
	if s.decideHold.Load() != nil && !(len(p) == 1 && (p[0] == 0x1b || p[0] == 0x03)) {
		return errDecidePending
	}
	_, err := term.Write(p)
	return err
}

// resize는 크기를 바꾸고, 같은 크기라도 화면을 다시 그리게 한다(새로 붙은 화면용).
func (s *Session) resize(cols, rows uint16, force bool) {
	if cols == 0 || rows == 0 {
		return
	}
	s.mu.Lock()
	same := s.cols == cols && s.rows == rows
	s.cols, s.rows = cols, rows
	s.mu.Unlock()
	term := s.getTerm()
	if term == nil {
		return
	}
	if same && force && rows > 1 {
		_ = term.Resize(cols, rows-1)
		time.Sleep(30 * time.Millisecond)
	}
	_ = term.Resize(cols, rows)
}

// typeWhenReady는 셸이 처음 뭔가 출력한(프롬프트가 뜬) 뒤에 첫 명령을 쳐 준다.
func (s *Session) typeWhenReady(line string) {
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		started, exited := !s.LastOut.IsZero(), s.Exited
		s.mu.Unlock()
		if exited {
			return
		}
		if started {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(250 * time.Millisecond) // rc 파일이 프롬프트를 마저 그릴 시간
	_ = s.write([]byte(line + "\r"))
}

func (s *Session) kill() {
	if term := s.getTerm(); term != nil {
		term.Kill()
	}
}

func (s *Session) snapshot() Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	stateAt := s.StateAt
	if stateAt.IsZero() { // 셸·훅이 아직 안 온 세션은 상태 시각이 없다: 0001년 대신 만든 시각으로 내보낸다(저장값은 그대로, 12/5 S30)
		stateAt = s.CreatedAt
	}
	lastOut := s.LastOut
	if lastOut.IsZero() { // 출력이 아직 없는 세션도 같은 방식(S31 앞 한 줄). 판단(session.go started)은 s.LastOut을 직접 본다
		lastOut = s.CreatedAt
	}
	state, subOnly := s.State, s.subOnlyLocked(time.Now())
	if subOnly { // 서브에이전트만 일하는 중: 화면에는 「일하는 중」(여섯 번째 상태는 없음)
		state = "working"
	}
	return Session{
		ID: s.ID, Project: s.Project, Agent: s.Agent, Prompt: s.Prompt, Meta: s.Meta, Artifacts: append([]string(nil), s.Artifacts...), State: state, SubOnly: subOnly, Wait: s.Wait, StateAt: stateAt, Links: append([]Link(nil), s.Links...), Pending: append([]PendingMsg(nil), s.Pending...), CreatedBy: s.CreatedBy, CreatedName: s.CreatedName, Dir: s.Dir, Ended: s.Ended, ClaudeSID: s.ClaudeSID, CodexSID: s.CodexSID, Name: s.Name, Peer: s.Peer, Transcript: s.Transcript, OutBytes: s.base + int64(len(s.buf)), requestLife: s.requestLife, TaskLife: s.taskLifeLocked(), ReplyTo: s.ReplyTo, Depth: s.Depth, Replied: s.Replied, Seen: append([]string(nil), s.Seen...), Typing: s.typingNowLocked(time.Now()), humanAny: s.humanAny, titleScan: s.titleScan, Check: s.Check, Mark: s.Mark, Ask: s.liveAskLocked(), AskGuess: s.askGuessLocked(time.Now()), Tags: append([]string(nil), s.Tags...), Outputs: append([]Output(nil), s.Outputs...), Subagents: s.Subagents.clone(), Model: s.Model.clone(), Chrome: s.Chrome, GateState: s.GateState, DecideEnd: s.decideEndOutLocked(), RememberedDirs: s.RememberedDirs, Kind: s.Kind, EasyWork: s.EasyWork,
		Remote: s.Remote, EndReason: s.EndReason, Progress: s.Progress, Result: s.Result, StateGuess: s.StateGuess, // 1.3.0 ① 원격 SSH 세션
		CreatedAt: s.CreatedAt, LastOut: lastOut, Exited: s.Exited, ExitCode: s.ExitCode, Recover: s.Recover, RecoverMode: s.RecoverMode, RecoverWhy: s.RecoverWhy, decideConfiguredHere: s.decideConfiguredHere,
		act: s.act, actAt: s.actAt, firstActAt: s.firstActAt, saidMid: s.saidMid, // 객실 진행 줄·중간 말(easy_progress.go)
	}
}

var (
	csiRe      = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)                                     // 색·커서 이동 같은 제어 문자
	uuidTailRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`) // code/artifact/<uuid>
	artifactRe = regexp.MustCompile(`https://claude\.ai/(?:code/)?artifact/[A-Za-z0-9_-]{6,}`)
	trustRe    = regexp.MustCompile(`(?i)trust\s+this\s+folder`)
	// Codex가 명령 실행·파일 수정 허락을 묻는 화면(훅을 믿기 전에 쓰는 대비책)
	codexHooksRe = regexp.MustCompile(`(?i)hooks\s+n?eed\s+review|hooks\s+are\s+new\s+or\s+changed`) // Codex가 Railpunch 훅을 믿을지 묻는 첫 화면
	// 일반 문장("approve this", "allow command execution")은 잡지 않는다(12/18 검토 prose 오알림)
	codexAskRe = regexp.MustCompile(`(?i)(would\s+you\s+like\s+to\s+(run|make|apply)|allow\s+command\s*\?)`)
	// Codex 승인 창의 실제 선택지. 물음 문구만으로는 대기로 보지 않는다(본문·옛 화면 조각에도 나온다, 12/18 검토 D3NO 후속)
	codexAskChoiceRe = regexp.MustCompile(`(?i)yes,\s*proceed|yes,\s*and\s+don'?t\s+ask|no,\s*and\s+tell\s+codex|\byes\s*\(y\)|\bno\s*\((n|esc)\)`)
	// Codex 자동 검토(--approve-for-me)가 승인 요청을 사람 대신 보는 중·본 뒤의 표시. 사람이 답할 창이 아니다
	codexAutoReviewRe = regexp.MustCompile(`(?i)reviewing\s+approval\s+request|auto-?review(er)?\s+(approved|denied|rejected|is\s+reviewing)`)
)

// addArtifact는 아티팩트 주소를 목록에 더한다. Claude Code는 화면을 조금씩 다시 그려서 주소가 잘린 채로
// 지나가기도 한다(…/ExampleFix, …/ExampleFixtu). 아이디(마지막 '-' 뒤)가 20자 미만이면 잘린 것으로 보고 버리고,
// 이미 있는 주소의 앞부분이거나 그 반대면 긴 쪽 하나만 남긴다.
func addArtifact(list []string, u string) []string {
	seg := u[strings.LastIndex(u, "/")+1:]
	id := seg
	if i := strings.LastIndex(seg, "-"); i >= 0 {
		id = seg[i+1:]
	}
	if len(id) < 20 && !uuidTailRe.MatchString(seg) {
		return list
	}
	for i, a := range list {
		if a == u || strings.HasPrefix(a, u) {
			return list
		}
		if strings.HasPrefix(u, a) {
			list[i] = u
			return list
		}
	}
	return append(list, u)
}

// cleanArtifacts는 예전에 잘린 채로 저장된 주소를 걸러 낸다.
func cleanArtifacts(in []string) []string {
	var out []string
	for _, u := range in {
		out = addArtifact(out, u)
	}
	return out
}

// findArtifacts는 새 출력에서 아티팩트 주소를 찾는다. s.mu를 잡은 채로 부른다.
func (s *Session) findArtifacts(chunk []byte) { s.scanArtifacts(chunk, false) }
func (s *Session) scanArtifacts(chunk []byte, replay bool) {
	text := csiRe.ReplaceAll(append(append([]byte(nil), s.tail...), chunk...), nil)
	for _, loc := range artifactRe.FindAllIndex(text, -1) {
		// 주소가 출력 끝에 걸려 있으면 아직 덜 나온 것일 수 있다(한 글자씩 찍히는 중). 다음 출력에서 다시 본다.
		if loc[1] >= len(text) {
			continue
		}
		if u := string(text[loc[0]:loc[1]]); len(s.Artifacts) < 30 {
			s.Artifacts = addArtifact(s.Artifacts, u)
		}
	}
	// Claude가 처음 여는 폴더면 "이 폴더를 믿나요?" 창이 먼저 뜬다(기본 선택이 "No, exit").
	// 1.1.1 Q3: 사람이 답한 것을 알아채 띠를 푼다(서버가 대신 답하지 않는다).
	//   - 띠를 띄운 뒤 그 세션 터미널에 사람 키가 오고 그 뒤 출력이 나오면 풀린다. 훅(상태 바꿈)이 와도 풀린다(setState).
	//   - 창이 사라진 큰 화면(믿기 낱말 없이 글자·숫자 200개 넘게, 1초 뒤)이 와도 풀린다. 테두리 문자는 세지 않는다.
	//   - 세션당 한 번만 잡고, 잡은 뒤 tail을 비운다(옛 믿기 글로 다시 잡히지 않게).
	clearTail := false
	if s.Wait != nil && s.Wait.Kind == "trust" {
		answered := s.humanAny.After(s.StateAt)
		gone := false
		if plain := csiRe.ReplaceAll(chunk, []byte(" ")); letterCount(plain) >= trustGoneLetters && time.Since(s.StateAt) > time.Second && !trustWordRe.Match(plain) {
			gone = true
		}
		if answered || gone {
			s.State, s.Wait, s.StateAt = "", nil, time.Now()
		}
	} else if s.Agent == "claude" && s.State == "" && s.Wait == nil && !s.trustSeen {
		spaced := csiRe.ReplaceAll(append(append([]byte(nil), s.tail...), chunk...), []byte(" "))
		if trustRe.Match(spaced) {
			s.trustSeen, clearTail = true, true
			s.State, s.Wait, s.StateAt = "waiting", &Wait{Kind: "trust", Text: "Claude가 이 프로젝트 폴더를 믿어도 되는지 묻습니다. 아래 터미널에서 직접 답하세요", Manual: true}, time.Now()
			if s.notify != nil {
				go s.notify("확인 필요", s.Wait.Text) // 잠금을 잡은 채라 따로 돈다
			}
		}
	}
	if s.Agent == "codex" {
		s.scanLimitLocked(chunk, replay)
		s.scanCodexApprovalLocked(chunk, replay)
	}
	if len(text) > 200 {
		text = text[len(text)-200:]
	}
	if clearTail {
		text = nil
	}
	s.tail = text
}

// 화면으로 추정한 수동 대기만 자동 검토 표시로 해제한다. 훅 단추나 다른 대기는 유지한다.
func (s *Session) scanCodexApprovalLocked(chunk []byte, replay bool) {
	if s.State == "waiting" && (replay || s.Wait == nil || s.Wait.Kind != "permission" || !s.Wait.Manual || s.Wait.ReqID != "") {
		return
	}
	spaced := csiRe.ReplaceAll(append(append([]byte(nil), s.tail...), chunk...), []byte(" "))
	// 자동 검토 이전의 창은 끝났다. 그 뒤 새 수동 창까지 같은 조각에 올 수 있다.
	// 꼬리에만 남은 검토 문구는 새 창을 지우지 않는다.
	start := 0
	if reviews := codexAutoReviewRe.FindAllIndex(spaced, -1); len(reviews) > 0 {
		start = reviews[len(reviews)-1][1]
		if start > len(s.tail) {
			s.screenAsk, s.askQAt = nil, time.Time{}
			if s.State == "waiting" {
				s.State, s.Wait, s.StateAt = s.busyStateLocked(), nil, time.Now()
			}
		}
	}
	if s.State == "waiting" {
		return // 기존 수동 창이 열린 동안은 다시 알리지 않는다.
	}
	if s.hasHookReview(spaced, replay) {
		// 상태는 waiting으로 둔다: 다른 세션 메시지·줄 선 입력이 신뢰 화면에 키로 들어가지 않게(대신 답하지 않음).
		// 알림·푸시는 보내지 않는다(DESIGN 「Codex 훅 다시 믿기 필요」 12/10: 확인 필요 숫자에 세지 않음, 화면은 Wait Kind hooks로 따로 그림)
		s.State, s.Wait, s.StateAt = "waiting", &Wait{Kind: "hooks", Text: "Codex가 Railpunch 훅을 믿을지 묻습니다(훅이 바뀌면 한 번 더). 이 세션 터미널에서 /hooks로 직접 답하세요", Manual: true}, time.Now()
	} else if s.codexAskLive(spaced[start:], max(0, len(s.tail)-start), replay) {
		wt := &Wait{Kind: "permission", Text: "Codex가 실행 허락을 기다립니다. 아래 터미널에서 직접 답하세요", Manual: true}
		s.askQAt = time.Time{}
		if replay {
			// 다시 붙을 때 재생된 화면: 창이 살아 있을 수 있어 상태는 두되 알림은 보내지 않는다(옛 화면일 수 있음)
			s.State, s.Wait, s.StateAt = "waiting", wt, time.Now()
		} else if s.screenAsk == nil {
			// 바로 내보내지 않는다: 곧 자동 검토 표시가 오거나 훅이 단추 달린 요청으로 바꾸면 사람에게 보일 필요가 없다.
			// 목록을 읽는 Mac 메뉴바도 상태로 알리므로 상태도 함께 늦춘다(permShowDelay, hooks.go)
			s.screenAsk = wt
			go s.showScreenAskLater(wt, permShowDelay) // 지연 값은 고루틴 시작 전에 잡는다(전역 값이 바뀌어도 경쟁 없음)
		}
	}
}

// codexAskWindow: 물음이 보인 뒤 선택지가 다음 출력 조각으로 올 때 같은 창으로 이어 보는 시간
const codexAskWindow = 30 * time.Second

// codexAskLive: 화면에 사람이 답할 Codex 승인 창이 실제로 떠 있는가(s.mu 안).
// 물음 문구(codexAskRe)만으로는 아니다: 실제 선택지(codexAskChoiceRe)가 물음 뒤에 함께 있어야 한다.
//   - 실시간: 선택지가 새 조각에 있어야 한다(tail에 남은 옛 창으로 다시 잡지 않음). 물음은 같은 글(tail+조각) 안
//     선택지 앞에 있거나, 앞 조각에서 본 물음이 codexAskWindow 안이면 된다(명령이 길어 물음이 tail 밖으로 밀린 분할 출력).
//   - 재생: 옛 화면일 수 있다. 재생 글 안에서 물음과 그 뒤 선택지가 함께 있을 때만 대기로 본다(알림은 없음, 호출부).
func (s *Session) codexAskLive(spaced []byte, oldBytes int, replay bool) bool {
	qs := codexAskRe.FindAllIndex(spaced, -1)
	recent := !replay && !s.askQAt.IsZero() && time.Since(s.askQAt) < codexAskWindow // 앞 조각에서 본 물음
	live := false
	for _, c := range codexAskChoiceRe.FindAllIndex(spaced, -1) {
		if !replay && c[1] <= oldBytes {
			continue
		}
		if recent || len(qs) > 0 && qs[0][1] <= c[0] {
			live = true
			break
		}
	}
	if !replay && len(qs) > 0 && qs[len(qs)-1][1] > oldBytes {
		s.askQAt = time.Now() // 새로 그려진 물음: 선택지가 다음 조각에 오면 잇는다
	}
	return live
}

// approvalHiddenLocked: 승인 대기가 있지만 permShowDelay 동안 아직 상태로 내보내지 않았다(s.mu 안).
// 입력·전달·첫 지시문은 waiting과 같이 막는다(끝의 Enter가 권한 창의 「예」가 되지 않게).
func (s *Session) approvalHiddenLocked() bool { return s.perm != nil || s.screenAsk != nil }

// showScreenAskLater: 화면으로 짐작한 Codex 실행 허락을 permShowDelay 뒤에도 유효하면 대기로 내보내고 알린다.
// 그 사이 자동 검토 표시가 왔거나(screenAsk 비움) 훅이 대기를 만들었거나(State waiting) 세션이 끝났으면 버린다.
// 훅을 믿은 세션도 훅 시간 초과 뒤 남은 직접 승인 창이 있을 수 있어 막지 않는다(그때는 훅 쪽 perm이 없다).
func (s *Session) showScreenAskLater(wt *Wait, delay time.Duration) {
	time.Sleep(delay)
	s.mu.Lock()
	live := s.screenAsk == wt && s.State != "waiting" && s.perm == nil && s.decideHold.Load() == nil && !s.Exited && !s.Ended
	if s.screenAsk == wt {
		s.screenAsk = nil
	}
	if live {
		s.State, s.Wait, s.StateAt = "waiting", wt, time.Now()
	}
	notify, notifyWait := s.notify, s.notifyWait
	s.mu.Unlock()
	if live && notifyWait != nil {
		notifyWait(wt)
	} else if live && notify != nil {
		notify("확인 필요", wt.Text)
	}
}

// 보관 프로세스에 다시 붙으면 이전 훅 검토 화면도 재생된다. Stop을 받은 뒤
// 쉬던 세션이면 옛 안내만으로 입력을 막지 않는다. 실제 대기 상태는 건드리지
// 않고, 첫 지시문 전이거나 턴 종료가 불확실할 때는 원래대로 차단한다.
func (s *Session) hasHookReview(spaced []byte, replay bool) bool {
	if !s.turnEnded || s.initPending || s.State != "idle" {
		return codexHooksRe.Match(spaced)
	}
	if replay {
		return false
	}
	// s.tail은 제어 문자를 제거한 이전 출력이다. 새 조각까지 이어진 문구는 유효하다.
	for _, loc := range codexHooksRe.FindAllIndex(spaced, -1) {
		if loc[1] > len(s.tail) {
			return true
		}
	}
	return false
}

// trustGoneLetters: 믿기 창이 사라졌다고 볼 새 화면 크기(글자·숫자 수, 제어·테두리 문자 뺌)
var (
	trustGoneLetters = 200
	trustWordRe      = regexp.MustCompile(`(?i)trust|folder`) // 창 조각이 섞인 화면이면 사라졌다고 보지 않는다
)

// letterCount: 글자·숫자 개수(테두리·공백·기호는 세지 않음)
func letterCount(b []byte) int {
	n := 0
	for _, r := range string(b) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

func (s *Session) setState(st string) {
	s.mu.Lock()
	s.State, s.Wait, s.StateAt = st, nil, time.Now()
	// 서버가 상태를 정했다: 내보내기 전 화면 짐작은 버린다
	s.screenAsk, s.askQAt = nil, time.Time{}
	if st == "working" { // 서버가 새 턴을 시작함(입력 넣기·맡기기·다시 시작): 앞 턴 끝 표시를 끈다. 그래서 working이면 turnEnded는 늘 거짓
		s.turnEnded = false
	}
	s.mu.Unlock()
}

// fixEndedTurn: 다시 켠 서버가 불러온 세션. 본 턴이 Stop 훅으로 끝난 뒤(turnEnded) 새 턴 없이 working으로 남았으면 idle로 되돌린다.
// 새 턴은 UserPromptSubmit·setState("working")가 turnEnded를 끄므로, 정말 일하는 중인 세션은 turnEnded가 거짓이라 건드리지 않는다.
// turnEnded 칸이 없던 옛 저장값(이 판 전)은 거짓으로 읽혀 그대로 둔다(알 수 없음).
func (s *Session) fixEndedTurn() {
	if s.Agent == "codex" && s.turnEnded && s.State == "working" {
		s.State, s.Wait = "idle", nil
		log.Printf("다시 붙음 %s: 본 턴이 끝난 뒤 남은 「일하는 중」을 쉬는 중으로", s.ID)
	}
}

// hookedRecently: 최근 30분 안에 훅이 왔는가(peers.go가 같은 알림을 두 번 보내지 않게)
func (sn *Session) hookedRecently() bool {
	sn.mu.Lock()
	defer sn.mu.Unlock()
	return time.Since(sn.hookAt) < 30*time.Minute
}

func (s *Session) restoreReopenPermission() {
	if s.handoff.Permission != "" || s.Prompt != "" || s.Dir == "" || s.hookToken == "" ||
		!ordinaryAgent(s) || s.Depth != 0 || s.ReplyTo != "" || s.requestLife.Request || s.requestLife.Once ||
		!canReopen(ShelfItem{Agent: s.Agent, ClaudeSID: s.ClaudeSID, CodexSID: s.CodexSID}) {
		return
	}
	var meta struct{ ID, ReopenOf string }
	if json.Unmarshal(s.Meta, &meta) == nil && meta.ID == s.ID && meta.ReopenOf != "" && meta.ReopenOf != s.ID {
		s.handoff.Permission = permAsk
	}
}
