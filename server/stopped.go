package main

// 한도로 끊긴 일 처리(12/6 S39, 사용자 결정). 자동으로 다른 에이전트를 고르는 것은 「새 요청」에만 하고(디스패처),
// 하던 일이 한도로 끊기면 넘기지 않고 알린 뒤 사람이 버튼으로 고른다(웹 W50).
//   - 시작점: 새 요청 세션(claude·codex, 요청 글 있음)을 열 때 작업 폴더를 찍는다(checkpoint.go). git이 아니면 「시작점 없음」.
//   - 끊김: Claude 훅 StopFailure rate_limit, Codex 세션 화면의 Codex 한도 문구(codex_limit.go, 12/14)
//     → check.stopped {reason:"limit", until, changed, files(이름만)} + 휴대폰 알림. 두 에이전트가 같은 길(markStopped).
//   - 미리 보기(GET …/stopped/preview, recover.go): 버튼 앞에 진행 상황·남은 할 일·누가 고친 파일인지·충돌을 보여 준다.
//   - 버튼(POST /api/sessions/{id}/stopped/{action}). 예약 취소 외에는 미리 보기의 revision이 필요하다.
//       resume  {"cancel":bool}  풀리는 시각에 「이어서 해 주세요」를 넣는다(치는 중·권한 창이면 다음 차례에)
//       handoff                   다른 에이전트 새 세션에 원래 요청 + 이 세션·다른 세션이 고친 파일 + 남은 할 일 + 멈춘 지점 + 「먼저 빌드·상태 점검」
//       revert  {"to":"start"|"undo"}  시작점으로 되돌리기. 이 세션이 고친 파일만(recover.go classify),
//               다른 세션 파일·충돌 파일은 남기고 kept로 알린다. 직전 상태를 남겨 undo로 다시 되돌림(되돌린 파일만). 확인 창은 웹과 앱.
//   - 파일 내용은 화면·로그·넘기기 글에 내지 않는다. 넘겨받은 쪽이 git diff로 본다.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"time"
)

type Checkpoint struct {
	StartedAt      time.Time `json:"startedAt,omitzero"`
	ResumeRevision string    `json:"resumeRevision,omitempty"`
	Start          string    `json:"start,omitempty"`    // 시작점 커밋(refs/railpunch/start/<세션>)
	None           bool      `json:"none,omitempty"`     // 시작점 없음(git 아님·실패)
	Skipped        int       `json:"skipped,omitempty"`  // 상한(10MB·합계 200MB)을 넘어 시작점에 빠진 추적 안 된 파일 수
	Stopped        *Stopped  `json:"stopped,omitempty"`  // 한도로 중간에 멈춤
	ResumeAt       time.Time `json:"resumeAt,omitempty"` // 「풀리면 이어서 하기」를 누른 경우 그 시각
	Reverted       string    `json:"reverted,omitempty"` // 되돌리기 직전 상태(다시 되돌리기용)
	HandedTo       string    `json:"handedTo,omitempty"` // 다른 에이전트에게 넘긴 새 세션
	Secret         int       `json:"secret,omitempty"`   // 민감해서 시작점에 넣지 않은 파일 수(이름은 싣지 않음, recover.go)
	// 되돌린 파일(저장소 기준 상대 경로). undo는 이 파일만, 그 뒤 다시 바뀐 것은 남긴다
	RevertedFiles []string `json:"revertedFiles,omitempty"`
}

var errNoStart = errors.New("시작점이 없습니다")

type Stopped struct {
	Reason  string    `json:"reason"` // limit
	At      time.Time `json:"at"`
	Until   time.Time `json:"until"`
	Changed int       `json:"changed"`         // 시작점 이후 바뀐 파일 수(-1: 시작점 없음)
	Files   []string  `json:"files,omitempty"` // 바뀐 파일 이름(최대 50개). 내용은 담지 않는다
	LastMsg string    `json:"lastMsg,omitempty"`
}

// takeStart: 새 요청의 시작점. 실패해도 세션은 연다.
func takeStart(dir, id string, filters ...recoveryExclude) *Checkpoint {
	started := time.Now()
	c, skipped, err := saveCheckpoint(dir, "start", id, filters...)
	if err != nil {
		log.Printf("시작점을 찍지 못함(%s): %v", id, err)
		return &Checkpoint{None: true}
	}
	if c == "" {
		return &Checkpoint{None: true}
	}
	return &Checkpoint{Start: c, StartedAt: started, Skipped: skipped, Secret: countSensitive(dir, filters...)}
}

func (sess *Session) setCheck(f func(c *Checkpoint)) *Checkpoint {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	var c Checkpoint
	if sess.Check != nil {
		c = *sess.Check
	}
	f(&c)
	sess.Check = &c
	return &c
}

func (s *Server) bindRecovery(sess *Session) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	sess.notifyWait = func(w *Wait) { s.notifyWait(sess, w) }
	sess.notify = func(title, body string) { s.notify(sess, title, body) }
	sess.onLimit = func(until time.Time, turn uint64) { s.markStopped(sess, until, "", turn) }
}

// 화면 재출력과 중복 훅은 한 번만 처리한다.
func (s *Server) markStopped(sess *Session, until time.Time, lastMsg string, turns ...uint64) {
	var answer string
	if pre := sess.snapshot(); pre.Agent == "claude" { // 원문 읽기는 전역 recoveryMu 밖에서(처음 읽는 큰 원문이 다른 세션 복구를 붙잡지 않게)
		answer = sess.meter.read(&pre).answer
	}
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	sn := sess.snapshot()
	if sn.Exited || (sn.Check != nil && (sn.Check.HandedTo != "" || sn.Check.Stopped != nil && !until.After(sn.Check.Stopped.Until.Add(time.Minute)))) {
		return
	}
	if sn.Agent == "codex" {
		sess.mu.Lock()
		if len(turns) > 0 && sess.limitTurn != turns[0] {
			sess.mu.Unlock()
			return
		}
		sess.requestLife.Unfinished = true
		if sess.handoffPending {
			sess.handoff.StopFailed = true
		}
		if sess.lastReply != "" {
			lastMsg = sess.lastReply
		}
		if sess.State == "working" {
			sess.State, sess.StateAt = "idle", time.Now()
		}
		sess.mu.Unlock()
	}
	if sn.Agent == "claude" { // StopFailure의 글은 한도 오류 문구다. 「멈춘 지점」에는 대화 원문의 마지막 답 → 회신용 마지막 답 → 오류 문구 순으로 쓴다
		if answer != "" {
			lastMsg = answer
		} else if r := lastReplyOf(sess); r != "" {
			lastMsg = r
		}
	}
	st := &Stopped{Reason: "limit", At: time.Now(), Until: until, Changed: -1, LastMsg: clip(lastMsg, 600)}
	if sn.Check != nil && sn.Check.Start != "" {
		if list, _, err := changedSince(sn.Dir, sn.Check.Start, s.recoveryFilter(sn.Dir, sn.Project)); err == nil {
			st.Changed = len(list)
			for i, f := range list {
				if i >= 50 {
					break
				}
				st.Files = append(st.Files, f.Path)
			}
		}
	}
	sess.mu.Lock()
	if len(turns) > 0 && sess.limitTurn != turns[0] {
		sess.mu.Unlock()
		return
	}
	var c Checkpoint
	if sess.Check != nil {
		c = *sess.Check
	}
	if c.HandedTo != "" {
		sess.mu.Unlock()
		return
	}
	c.Stopped = st
	c.ResumeAt = time.Time{}
	c.ResumeRevision = ""
	sess.Check = &c
	sess.mu.Unlock()
	body := fmt.Sprintf("%s 풀림", until.Format("15:04"))
	if st.Changed >= 0 {
		body = fmt.Sprintf("바뀐 파일 %d개 · %s", st.Changed, body)
	}
	log.Printf("한도로 멈춤 %s: %s", sn.ID, body)
	s.notify(sess, "한도로 중간에 멈춤", body)
}

func (s *Server) stoppedAction(w http.ResponseWriter, r *http.Request) {
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		http.Error(w, "없는 세션입니다", 404)
		return
	}
	if a := r.PathValue("action"); (a == "handoff" || a == "revert") && !s.easyNotShelf(w, sess) {
		// 이지 비서: 넘기기는 Kind 없는 보통 세션을 새로 열고, 되돌리기는 비서 폴더에 할 일이 없다(감사 검토 F1). 이어 하기(resume)는 같은 세션이라 된다.
		return
	}
	var in struct {
		Cancel       bool
		To, Revision string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
		http.Error(w, "요청을 읽지 못했습니다", 400)
		return
	}
	action := r.PathValue("action")
	if (action == "resume" && !in.Cancel || action == "handoff") && (!decidePendingOK(w, sess) || !s.phoneGateOK(w, r, sess, "input")) {
		return
	}
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	sess.inMu.Lock()
	defer sess.inMu.Unlock()
	sn := sess.snapshot()
	sess.mu.Lock()
	busy := sess.handoffPending || sess.shelving
	sess.mu.Unlock()
	if busy || s.get(sn.ID) != sess {
		http.Error(w, "세션 상태를 확인하세요", 409)
		return
	}
	if sn.Check == nil || sn.Check.Stopped == nil || sn.Check.HandedTo != "" {
		http.Error(w, "복구할 중단 작업이 없습니다", 409)
		return
	}
	var pv *Preview
	if action != "resume" || !in.Cancel {
		if sn.State == "working" || sn.State == "waiting" || (action == "resume" && (sn.Exited || sn.Ended || sn.State != "idle" || sn.Agent != "claude" && sn.Agent != "codex")) {
			http.Error(w, "세션 상태를 확인하세요", 409)
			return
		}
		var err error
		pv, err = s.buildPreview(sess)
		if err != nil || pv.Revision != in.Revision {
			http.Error(w, "작업 상태가 바뀌었습니다. 미리 보기를 다시 확인하세요", 409)
			return
		}
		if cur := sess.snapshot(); cur.State != sn.State || cur.Check != sn.Check || cur.Ended != sn.Ended || cur.Exited != sn.Exited {
			http.Error(w, "세션 상태가 바뀌었습니다. 다시 확인하세요", 409)
			return
		}
		if action != "revert" && pv.Scope != nil && pv.Scope.Conflict > 0 {
			http.Error(w, "충돌한 파일을 먼저 확인하고 정리하세요", 409)
			return
		}
	}
	switch action {
	case "resume":
		sess.mu.Lock()
		if sess.Check != sn.Check || !in.Cancel && (sess.State != "idle" || sess.Ended || sess.Exited || sess.handoffPending) {
			sess.mu.Unlock()
			http.Error(w, "세션 상태가 바뀌었습니다. 다시 확인하세요", 409)
			return
		}
		c := *sess.Check
		c.ResumeAt, c.ResumeRevision = c.Stopped.Until, in.Revision
		if in.Cancel {
			c.ResumeAt, c.ResumeRevision = time.Time{}, ""
		}
		sess.Check = &c
		sess.mu.Unlock()
		s.audit.log(actorOf(r), "stopped-resume", sn.ID, fmt.Sprint(!in.Cancel))
		writeJSON(w, c)
	case "handoff":
		id, err := s.handoff(r, sess, pv)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]any{"session": id, "check": sess.snapshot().Check})
	case "revert":
		s.stoppedRevert(w, r, sess, in.To, pv, sn.Check)
	default:
		http.Error(w, "모르는 동작입니다", 404)
	}
}

// handoffMeta: 넘겨받은 세션의 meta. text는 호환용 한국어 이름이고, 웹은 handoffFrom·handoffReq가 있고
// text가 「넘겨받음: 」+handoffReq 그대로면(사람이 이름을 안 바꿈) 화면 언어로 그린다(12/7 S52).
func handoffMeta(sn *Session) []byte {
	req80 := clip(requestOf(sn), 80)
	b, _ := json.Marshal(map[string]any{"text": "넘겨받음: " + req80, "handoffFrom": sn.ID, "handoffReq": req80, "request": requestOf(sn)})
	return b
}

// 화면 meta는 권한 증명이 아니다. 검토·계획처럼 서버에 권한 기록이 없는 세션과
// 부모 회신·일회성 보관·별도 실행 조건을 일반 세션 생성으로 승계할 수 없는 경우는 제외한다.
func (x *Session) canContinueLocked() bool {
	p := x.handoff.Permission
	return ordinaryAgent(x) && p != "" && validPermission(p) && x.Dir != "" &&
		x.State == "idle" && !x.Exited && !x.Ended && !x.shelving && !x.initPending &&
		x.ReplyTo == "" && x.Depth == 0 && !x.requestLife.Request && !x.requestLife.Once &&
		x.Wait == nil && x.Ask == nil && x.perm == nil && x.decideHold.Load() == nil && x.spawning == 0 &&
		x.Subagents.live(time.Now()) == 0 && x.noLivePendingLocked() && !x.typingNowLocked(time.Now()) // 쌓인(깨우지 않음) 것은 넘길 때 새 세션으로 옮긴다
}

func (s *Server) canRecoverHandoff(x *Session) bool {
	x.mu.Lock()
	ok := x.canContinueLocked() && !x.handoffPending && x.Check != nil && x.Check.Stopped != nil && x.Check.HandedTo == ""
	x.mu.Unlock()
	return ok && !s.hasLiveChild(x.ID) && !s.handoffIncoming(x)
}

// handoff: 다른 에이전트의 새 세션으로 넘긴다. 세션 만들기 경로(createSession)를 그대로 탄다(권한·번호·시작점 같음).
func (s *Server) handoff(r *http.Request, sess *Session, pv *Preview) (string, error) {
	sn := sess.snapshot()
	other := map[string]string{"claude": "codex", "codex": "claude"}[sn.Agent]
	if other == "" {
		return "", errors.New("에이전트 세션만 넘길 수 있습니다")
	}
	if !s.canRecoverHandoff(sess) {
		return "", errors.New("지금은 이 과제를 새 세션으로 넘길 수 없습니다.")
	}
	if !hasCLI(other) {
		return "", fmt.Errorf("%s가 설치되어 있지 않습니다", agentName[other])
	}
	if isLimited(other) {
		return "", fmt.Errorf("%s도 한도라 넘길 수 없습니다", agentName[other])
	}
	sess.mu.Lock()
	if sess.Check != sn.Check || sess.handoffPending || sess.spawning > 0 || sess.State != "idle" {
		sess.mu.Unlock()
		return "", errHandoff
	}
	sess.handoffPending = true
	permission := sess.handoff.Permission
	sess.mu.Unlock()
	prompt := handoffPromptScoped(&sn, pv.Scope, pv.Todos, pv.Progress)
	meta := handoffMeta(&sn)
	body, _ := json.Marshal(createReq{Project: sn.Project, Agent: other, Permission: permission, Prompt: prompt, Meta: meta})
	req := httptest.NewRequest("POST", "/api/sessions", bytes.NewReader(body)).WithContext(r.Context())
	rec := httptest.NewRecorder()
	s.createSessionFrom(rec, req, sess)
	if rec.Code != 200 {
		s.cancelHandoff(sess, taskHandoff{Recovery: true})
		return "", fmt.Errorf("새 세션을 열지 못했습니다: %s", clip(rec.Body.String(), 160))
	}
	var out struct{ ID string }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	log.Printf("넘김 %s → %s(%s)", sn.ID, out.ID, other)
	s.audit.log(actorOf(r), "stopped-handoff", sn.ID, out.ID)
	return out.ID, nil
}

// stoppedLoop: 「풀리면 이어서 하기」 시각이 된 세션에 이어 하기를 넣고, 하루에 한 번 오래된 시작점을 지운다.
func (s *Server) stoppedLoop() {
	lastPrune := time.Time{}
	for {
		time.Sleep(30 * time.Second)
		s.mu.Lock()
		list := make([]*Session, 0, len(s.sessions))
		alive := map[string]bool{}
		for id, x := range s.sessions {
			list = append(list, x)
			alive[id] = true
		}
		s.mu.Unlock()
		for _, x := range list {
			s.resumeIfDue(x, time.Now())
		}
		if time.Since(lastPrune) > 24*time.Hour {
			lastPrune = time.Now()
			for _, p := range s.projects.List() {
				if n := pruneCheckpoints(p.Dir, alive, time.Now()); n > 0 {
					log.Printf("오래된 시작점 %d개 지움(%s)", n, p.ID)
				}
			}
		}
	}
}

const resumeText = "사용 한도가 풀렸습니다. 멈춘 곳에서 이어서 해 주세요."

// 완료 여부를 판단할 때는 한도로 쉰 차례를 정상 종료와 구분한다. 스냅샷에 사용한다.
func (sn *Session) interruptedWork() bool {
	return sn.Check != nil && sn.Check.Stopped != nil && sn.Check.HandedTo == "" || sn.requestLife.Unfinished && sn.State == "idle"
}

// 새 차례에는 이전 중단에 대한 승인을 재사용하지 않는다. 스냅샷은 불변이다.
func (x *Session) clearStoppedLocked() {
	if x.Check == nil || x.Check.HandedTo == "" && x.Check.Stopped == nil && x.Check.ResumeAt.IsZero() {
		return
	}
	c := *x.Check
	c.HandedTo = ""
	c.ResumeAt, c.ResumeRevision, c.Stopped = time.Time{}, "", nil
	c.Reverted, c.RevertedFiles = "", nil
	x.Check = &c
}

func (s *Server) resumeIfDue(x *Session, now time.Time) bool {
	sn := x.snapshot()
	if sn.Exited || sn.Ended || sn.Check == nil || sn.Check.ResumeAt.IsZero() || now.Before(sn.Check.ResumeAt) || sn.State != "idle" {
		return false
	}
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	x.inMu.Lock()
	defer x.inMu.Unlock()
	c := sn.Check
	if s.get(sn.ID) != x || c.HandedTo != "" || x.snapshot().Check != c || (sn.Agent != "claude" && sn.Agent != "codex") {
		return false
	}
	hold := func() {
		x.mu.Lock()
		if x.Check != c {
			x.mu.Unlock()
			return
		}
		next := *c
		next.ResumeAt, next.ResumeRevision = time.Time{}, ""
		x.Check = &next
		x.mu.Unlock()
		s.notify(x, "이어서 하기 보류", "변경 범위를 다시 확인하세요")
	}
	pv, err := s.buildPreview(x)
	if err != nil || c.ResumeRevision == "" || pv.Revision != c.ResumeRevision || (pv.Scope != nil && pv.Scope.Conflict > 0) {
		hold()
		return false
	}
	if x.typingHold(true, time.Now()) || s.get(sn.ID) != x {
		return false
	}
	stamp, err := x.pasteState(true)
	if err != nil {
		return false
	}
	stamp.resume = c
	body := markedBody(PendingMsg{From: "railpunch", Text: resumeText})
	if err := x.pasteAndSubmit(body, stamp, true); err != nil {
		if errors.Is(err, errStaged) {
			hold()
		}
		return false
	}
	log.Printf("한도 풀림: %s 이어서 하기 넣음", sn.ID)
	return true
}

// handoffPrompt: 넘겨받는 에이전트에게 줄 첫 글. 파일 내용은 넣지 않고 이름과 git diff 길만.
func handoffPrompt(sn *Session) string {
	progress := ""
	if sn.Check != nil && sn.Check.Stopped != nil {
		progress = sn.Check.Stopped.LastMsg
	}
	return handoffPromptScoped(sn, nil, nil, progress)
}

// handoffPromptScoped: 바뀐 파일을 누가 고쳤는지(recover.go classify)와 남은 할 일을 함께 넣는다.
func handoffPromptScoped(sn *Session, sc *Scope, todos []Todo, progress string) string {
	ticket, _ := ticketOf(sn)
	var b strings.Builder
	fmt.Fprintf(&b, "먼저 빌드·상태 점검 후 이어 가기: 이 일은 %s 세션 %s에서 사용 한도로 중간에 멈춘 것입니다. 먼저 빌드·시험·git 상태를 점검해 지금 어디까지 됐는지 확인한 뒤, 남은 일을 이어서 해 주세요.\n\n", agentName[sn.Agent], ticket)
	fmt.Fprintf(&b, "원래 요청:\n%s\n\n", requestOf(sn))
	if c := sn.Check; c != nil && c.Start != "" {
		files := []string{}
		n := 0
		if sc != nil {
			n = len(sc.Files)
			for _, f := range sc.Files {
				if len(files) < 50 {
					files = append(files, f.Path)
				}
			}
		} else if c.Stopped != nil {
			files, n = c.Stopped.Files, c.Stopped.Changed
		}
		fmt.Fprintf(&b, "시작점 이후 바뀐 파일(%d개): %s\n", n, strings.Join(files, ", "))
		if sc != nil {
			group := func(owner string) []string {
				var out []string
				for _, f := range sc.Files {
					if f.Owner == owner {
						if len(f.By) > 0 {
							out = append(out, f.Path+"("+strings.Join(f.By, "·")+")")
						} else {
							out = append(out, f.Path)
						}
					}
					if len(out) >= 50 {
						break
					}
				}
				return out
			}
			if l := group("mine"); len(l) > 0 {
				fmt.Fprintf(&b, "- 앞 세션이 고친 파일: %s\n", strings.Join(l, ", "))
			}
			if l := group("conflict"); len(l) > 0 {
				fmt.Fprintf(&b, "- 충돌 주의, 다른 세션도 고친 파일: %s — 다른 세션의 변경을 지우거나 덮어쓰지 말고, 필요하면 사람에게 물어보세요.\n", strings.Join(l, ", "))
			}
			if l := group("others"); len(l) > 0 {
				fmt.Fprintf(&b, "- 다른 세션이 고친 파일(이 일과 상관없을 수 있음, 건드리지 마세요): %s\n", strings.Join(l, ", "))
			}
			if l := group("unknown"); len(l) > 0 {
				fmt.Fprintf(&b, "- 누가 고쳤는지 모르는 파일(셸 명령 등): %s\n", strings.Join(l, ", "))
			}
			if len(sc.Live) > 0 {
				fmt.Fprintf(&b, "같은 저장소에서 지금 다른 세션도 일하고 있습니다(%s). git checkout·reset·stash처럼 폴더 전체를 바꾸는 명령은 쓰지 마세요.\n", strings.Join(sc.Live, ", "))
			}
		}
		fmt.Fprintf(&b, "바뀐 내용은 이 작업의 파일만 골라 `git diff refs/railpunch/start/%s -- <경로>`로 확인하세요. 추적하지 않는 새 파일은 따로 확인하세요. 시작점에서 제외한 민감한 파일은 열지 마세요.\n\n", sn.ID)
	} else {
		b.WriteString("시작점이 없습니다(git 저장소가 아님). 폴더 상태를 직접 확인하세요.\n\n")
	}
	var left []string
	for _, t := range todos {
		if t.Status != "completed" {
			left = append(left, "- "+t.Text)
		}
	}
	if len(left) > 0 {
		fmt.Fprintf(&b, "앞 세션의 할 일 목록에서 남은 것:\n%s\n\n", strings.Join(left, "\n"))
	}
	if progress != "" {
		fmt.Fprintf(&b, "멈춘 지점(앞 에이전트의 마지막 말):\n%s\n", progress)
	}
	return b.String()
}

// 미리 보기에서 확인한 파일만 복원한다. 취소할 때도 그 뒤 수정된 파일은 건너뛴다.
func (s *Server) stoppedRevert(w http.ResponseWriter, r *http.Request, sess *Session, to string, pv *Preview, approved *Checkpoint) {
	sn := sess.snapshot()
	if pv.Scope == nil {
		http.Error(w, "시작점이 없습니다", 409)
		return
	}
	allow := map[string]bool{}
	base := sn.Check.Start
	switch to {
	case "start":
		if sn.Check.Reverted != "" {
			http.Error(w, "이미 되돌렸습니다", 409)
			return
		}
		for _, f := range pv.Scope.Files {
			if f.Owner == "mine" {
				allow[f.Path] = true
			}
		}
	case "undo":
		base = sn.Check.Reverted
		for _, p := range pv.Undo {
			allow[p] = true
		}
	default:
		http.Error(w, "to는 start나 undo입니다", 400)
		return
	}
	if len(allow) == 0 || base == "" {
		http.Error(w, "안전하게 되돌릴 파일이 없습니다", 409)
		return
	}
	kind := "before-revert"
	if to == "undo" {
		kind = "before-undo"
	}
	// 입력 잠금만으로는 훅에서 새 차례가 시작되는 것을 막지 못한다.
	exclude := s.recoveryFilter(sn.Dir, sn.Project)
	sess.mu.Lock()
	if sess.Check != approved || sess.State != sn.State || sess.State == "working" || sess.State == "waiting" || sess.handoffPending || sess.shelving {
		sess.mu.Unlock()
		http.Error(w, "세션 상태가 바뀌었습니다. 다시 확인하세요", 409)
		return
	}
	before, done, err := restoreSelection(sn.Dir, base, sn.ID, pv.Scope.now, func(p string) bool { return allow[p] }, kind, exclude)
	if len(done) == 0 {
		sess.mu.Unlock()
		http.Error(w, "파일을 되돌리지 못했습니다. 변경 범위를 다시 확인하세요", 409)
		return
	}
	c := *approved
	c.ResumeAt = time.Time{}
	c.ResumeRevision = ""
	if to == "undo" {
		// 취소하지 못한 경로는 같은 원본 참조로 재시도한다.
		pending := make([]string, 0, len(c.RevertedFiles))
		for _, p := range c.RevertedFiles {
			if !slices.Contains(done, p) {
				pending = append(pending, p)
			}
		}
		c.RevertedFiles = pending
		if len(pending) == 0 {
			c.Reverted = ""
		}
	} else {
		c.Reverted, c.RevertedFiles = before, done
	}
	sess.Check = &c
	sess.mu.Unlock()
	s.audit.log(actorOf(r), "stopped-revert", sn.ID, fmt.Sprintf("%s %d", to, len(done)))
	if err != nil || len(done) != len(allow) {
		http.Error(w, "일부 파일만 복원했습니다. 변경 범위를 다시 확인하세요", 409)
		return
	}
	writeJSON(w, map[string]any{"files": len(done), "check": c})
}
