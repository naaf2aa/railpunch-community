package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const contextTarget = 272000

func validLifeLimit(n int) bool { return n == 1 || n == 2 || n == 3 || n == 5 || n == 10 }
func (h taskHandoff) lifeLimit() int {
	if validLifeLimit(h.Limit) {
		return h.Limit
	}
	return 3
}

type tokenCounts struct {
	Input  int64 `json:"input_tokens"`
	Cached int64 `json:"cached_input_tokens"`
	Read   int64 `json:"cache_read_input_tokens"`
	Write  int64 `json:"cache_creation_input_tokens"`
	Output int64 `json:"output_tokens"`
}

func (t tokenCounts) normalized() tokenCounts {
	// Codex 입력에는 캐시 적중이 이미 들어 있다.
	t.Read += t.Cached
	t.Input -= t.Cached
	t.Cached = 0
	return t
}
func (t tokenCounts) contextSize() int64 { return t.Input + t.Read + t.Write }
func (t *tokenCounts) add(v tokenCounts) {
	t.Input += v.Input
	t.Read += v.Read
	t.Write += v.Write
	t.Output += v.Output
}

type quotaWindow struct {
	Used    float64 `json:"used_percent"`
	Minutes int     `json:"window_minutes"`
	Reset   int64   `json:"resets_at"`
}
type quotaReport struct {
	Primary, Secondary *quotaWindow
	Credits            *struct {
		Balance   string `json:"balance"`
		Unlimited bool   `json:"unlimited"`
	}
	Plan string `json:"plan_type"`
}
type meterData struct {
	Compactions int          `json:"compactions"`
	USD         float64      `json:"usd,omitempty"`
	Tokens      int64        `json:"tokens"`
	Total       tokenCounts  `json:"total"`
	Model       string       `json:"model,omitempty"`
	Quota       *quotaReport `json:"quota,omitempty"`
	At          time.Time    `json:"at"`
	answer      string       // Claude 원문의 마지막 답 글(사람 요청이 새로 오면 비움). 화면·JSON에 내지 않고 한도 멈춤 기록만 쓴다(stopped.go)
	ansAt       int64        // answer·long을 적은 줄의 원문 시작 위치(객실: 답이 이번 차례 경계 뒤에 쓰였는지, easy.go answerFresh)
	long        string       // answer와 같되 easySayMax바이트까지(뒤쪽). 객실 Stop이 이번 차례 답만 읽을 때(easy.go easyTurnAnswer)
}

// Codex can emit a compacted record and a context_compacted event for the same pass.
func (m *transcriptMeter) compact(kind string) {
	m.data.Tokens = 0
	if m.marker != "" && m.marker != kind {
		m.marker = ""
		return
	}
	m.marker = kind
	m.data.Compactions++
}

type transcriptMeter struct {
	marker   string
	status   *quotaReport
	statusAt time.Time
	cost     float64
	mu       sync.Mutex
	file     os.FileInfo
	offset   int64
	lineAt   int64 // 지금 consume하는 줄의 시작 위치
	data     meterData
	ids      map[string]tokenCounts
}

func (m *transcriptMeter) consume(agent string, line []byte) {
	d := &m.data
	if agent == "codex" {
		if !bytes.Contains(line, []byte("event_msg")) && !bytes.Contains(line, []byte("turn_context")) && !bytes.Contains(line, []byte("compacted")) {
			return
		}
		var ev struct {
			Type      string
			Timestamp time.Time
			Payload   struct {
				Type, Model string
				Info        *struct {
					Last  tokenCounts `json:"last_token_usage"`
					Total tokenCounts `json:"total_token_usage"`
				}
				Limits *quotaReport `json:"rate_limits"`
			}
		}
		if json.Unmarshal(line, &ev) != nil {
			return
		}
		p := ev.Payload
		switch ev.Type {
		case "turn_context":
			d.Model = p.Model
		case "compacted":
			m.compact("record")
		case "event_msg":
			switch p.Type {
			case "context_compacted":
				m.compact("event")
			case "token_count":
				if p.Limits != nil && (p.Limits.Primary != nil || p.Limits.Secondary != nil || p.Limits.Credits != nil) {
					d.Quota = p.Limits
					d.At = ev.Timestamp
				}
				if p.Info != nil {
					if p.Info.Last.Input > 0 {
						m.marker = ""
					}
					d.Tokens = p.Info.Last.Input
					d.Total = p.Info.Total.normalized()
				}
			}
		}
		return
	}
	var ev struct {
		Type, Subtype string
		Side          bool `json:"isSidechain"`
		Timestamp     time.Time
		Message       struct {
			ID, Model string
			Usage     *tokenCounts
			Content   json.RawMessage
		}
	}
	if json.Unmarshal(line, &ev) != nil || ev.Side {
		return
	}
	if ev.Type == "system" && ev.Subtype == "compact_boundary" {
		d.Compactions++
		d.Tokens = 0
		return
	}
	msg := ev.Message
	if ev.Type == "user" { // 사람이 쓴 새 요청(글)이면 앞 답은 이번 차례의 답이 아니다. 도구 결과만 든 줄은 넘긴다
		var text string
		if json.Unmarshal(msg.Content, &text) == nil {
			if strings.TrimSpace(text) != "" {
				d.answer, d.long = "", ""
			}
			return
		}
		var parts []struct{ Type, Text string }
		_ = json.Unmarshal(msg.Content, &parts)
		for _, p := range parts {
			if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
				d.answer, d.long = "", ""
				return
			}
		}
		return
	}
	if ev.Type != "assistant" || msg.Usage == nil || msg.Model == "<synthetic>" { // 한도 오류 글은 <synthetic>이라 답으로 남지 않는다
		return
	}
	var blocks []struct{ Type, Text string }
	if json.Unmarshal(msg.Content, &blocks) == nil {
		var all strings.Builder // 한 메시지의 글 블록을 모두 이어 붙인다(arena.go transcriptAnswer와 같게, 감사 9KEO ③)
		for _, b := range blocks {
			if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
				d.answer = clip(b.Text, 3000)
				d.ansAt = m.lineAt
				all.WriteString(b.Text)
			}
		}
		if t := strings.TrimSpace(all.String()); t != "" {
			d.long = clipTail(t, easySayMax)
		}
	}
	u := msg.Usage.normalized()
	if msg.ID != "" {
		if m.ids == nil {
			m.ids = map[string]tokenCounts{}
		}
		old := m.ids[msg.ID]
		m.ids[msg.ID] = u
		d.Total.add(tokenCounts{Input: -old.Input, Read: -old.Read, Write: -old.Write, Output: -old.Output})
	}
	d.Total.add(u)
	d.Tokens = u.contextSize()
	d.Model = msg.Model
	d.At = ev.Timestamp
}

// 세션마다 새로 끝난 JSONL 줄만 읽는다. 쓰다 만 줄은 다음 조회 때 다시 읽는다.
func (m *transcriptMeter) read(sn *Session) meterData {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := sn.Transcript
	switch sn.Agent {
	case "codex":
		if uuidRe.MatchString(sn.CodexSID) && (!validCodexTranscript(path) || !strings.HasSuffix(path, sn.CodexSID+".jsonl")) {
			path = ""
			matches, _ := filepath.Glob(filepath.Join(codexHome(), "sessions", "*", "*", "*", "rollout-*-"+sn.CodexSID+".jsonl"))
			if len(matches) == 1 {
				path = matches[0]
			}
		}
		if !validCodexTranscript(path) {
			return meterData{}
		}
	case "claude":
		if !validTranscript(path) {
			return m.statusOnly()
		}
	default:
		return meterData{}
	}
	f, err := os.Open(path)
	if err != nil {
		return m.statusOnly()
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return meterData{}
	}
	if m.file == nil || !os.SameFile(m.file, stat) || stat.Size() < m.offset {
		m.marker = ""
		m.data = meterData{}
		m.ids = nil
		m.offset = 0
	}
	m.file = stat
	if m.offset == stat.Size() {
		return m.snapshot()
	}
	if _, err = f.Seek(m.offset, 0); err != nil {
		return meterData{}
	}
	reader := bufio.NewReaderSize(f, 65536)
	for {
		var line []byte
		var consumed int64
		for {
			part, e := reader.ReadSlice('\n')
			consumed += int64(len(part))
			if len(line) <= 32<<20 {
				line = append(line, part...)
			}
			if e == bufio.ErrBufferFull {
				continue
			}
			if e != nil {
				return m.snapshot()
			}
			m.offset += consumed
			break
		}
		if len(line) <= 32<<20 {
			m.lineAt = m.offset - consumed
			m.consume(sn.Agent, line)
		}
	}
}

// 호출자는 세션을 잠근다. 한도에 걸린 건은 stopped.go의 복구로만 넘긴다.
func (x *Session) contextReadyLocked(sn *Session) bool {
	stateAt := x.StateAt
	if stateAt.IsZero() {
		stateAt = x.CreatedAt
	}
	return x.canContinueLocked() && (x.Check == nil || x.Check.Stopped == nil && x.Check.HandedTo == "") && stateAt.Equal(sn.StateAt) && x.Transcript == sn.Transcript
}
func (s *Server) contextReady(x, sn *Session) bool {
	x.mu.Lock()
	ok := !x.handoffPending && x.contextReadyLocked(sn)
	x.mu.Unlock()
	return ok && s.canMoveChildren(x) && !s.handoffIncoming(x)
}
func contextRevision(sn *Session, d meterData) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(sn.ID, sn.CreatedAt, sn.StateAt, sn.Transcript, sn.TaskLife.Turns, d.Tokens, d.Total))))
}
func (s *Server) contextMeter(w http.ResponseWriter, r *http.Request) {
	x := s.get(r.PathValue("id"))
	if x == nil {
		http.NotFound(w, r)
		return
	}
	sn := x.snapshot()
	d := x.lifetimeMeter(x.meter.read(&sn))
	ready := d.Tokens > 0 && s.contextReady(x, &sn)
	x.mu.Lock()
	auto := x.handoff.AutoContext && !x.handoff.AutoTried
	limit := x.handoff.lifeLimit()
	canSet := x.autoConfigurableLocked()
	writing := x.contextRequested && (x.handoffPending || x.State != "idle")
	next := ""
	if writing {
		next = x.handoff.Next
	}
	x.mu.Unlock()
	out := map[string]any{"warningAt": lifetimeWarning, "origin": firstNonEmpty(sn.TaskLife.Origin, sn.CreatedAt.UTC().Format(time.RFC3339Nano)), "lifetimeTokens": d.Total.contextSize() + d.Total.Output, "compactions": d.Compactions, "limit": limit, "auto": auto, "configurable": canSet && !writing, "instance": sn.CreatedAt.UTC().Format(time.RFC3339Nano), "tokens": d.Tokens, "target": contextTarget, "ready": ready && !writing, "writing": writing, "next": next}
	if ready && !writing {
		out["revision"] = contextRevision(&sn, d)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}

// 노트는 현재 대화를 가진 에이전트만 작성한다. 새 세션 시작과 첫 지시 전달 확인은 task_handoff.go가 맡는다.
const contextInstruction = "지금 이 과제를 새 세션에 인계해 주세요. 현재 대화 전체에서 파악한 역할과 목표, 사용자 결정·약속·제약, 완료한 일과 검증 결과, 관련 파일·커밋·운영 상태, 미완료 항목과 다음 단계를 구체적으로 정리하세요. 마지막 답변만 요약하지 마세요. 비밀값과 개인정보는 제외하세요. 인계노트를 사용자에게 따로 출력하거나 확인을 요청하지 말고, 4000자 이내로 작성해 railpunch_handoff 도구의 note에 한 번만 전달하세요. 성공하면 이 차례를 마치세요. 도구를 사용할 수 없거나 실패하면 다른 방식으로 새 세션을 만들거나 보관하지 말고 이유만 알려 주세요."

func (s *Server) contextTransfer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Limit     int
		Auto      *bool
		Instance  string
		Revision  string
		Confirmed bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || (in.Auto == nil && (!in.Confirmed || in.Revision == "")) || (in.Auto != nil && *in.Auto && !in.Confirmed) {
		http.Error(w, "인계 요청을 다시 확인하세요", 400)
		return
	}
	x := s.get(r.PathValue("id"))
	if x == nil {
		http.NotFound(w, r)
		return
	}
	if !decidePendingOK(w, x) || !s.phoneGateOK(w, r, x, "input") {
		return
	}
	if in.Auto != nil {
		if in.Limit != 0 && !validLifeLimit(in.Limit) {
			http.Error(w, "지원하지 않는 압축 횟수입니다", 400)
			return
		}
		if !x.inMu.TryLock() {
			http.Error(w, "입력 중입니다", 409)
			return
		}
		defer x.inMu.Unlock()
		x.mu.Lock()
		if in.Instance != x.CreatedAt.UTC().Format(time.RFC3339Nano) || !x.autoConfigurableLocked() || x.contextRequested {
			x.mu.Unlock()
			http.Error(w, "세션 상태를 다시 확인하세요", 409)
			return
		}
		if in.Limit != 0 {
			x.handoff.Limit = in.Limit
		}
		x.handoff.AutoContext = *in.Auto
		x.handoff.AutoTried = false
		x.mu.Unlock()
		s.audit.log(actorOf(r), "context-auto", x.ID, fmt.Sprint(*in.Auto))
		writeJSON(w, map[string]bool{"auto": *in.Auto})
		return
	}
	sn := x.snapshot()
	d := x.lifetimeMeter(x.meter.read(&sn))
	dir, err := s.projects.Dir(sn.Project)
	if err != nil || dir != sn.Dir || d.Tokens <= 0 || contextRevision(&sn, d) != in.Revision || isLimited(sn.Agent) || !s.contextReady(x, &sn) || !x.inMu.TryLock() {
		http.Error(w, "세션 상태나 작업 폴더가 바뀌었거나 한도에 도달했습니다. 다시 확인하세요", 409)
		return
	}
	defer x.inMu.Unlock()
	x.mu.Lock()
	ok := !x.handoffPending && x.contextReadyLocked(&sn)
	stamp := pasteState{state: x.State, at: x.StateAt, context: true}
	x.mu.Unlock()
	if !ok || s.get(sn.ID) != x {
		http.Error(w, "세션 상태가 바뀌었습니다", 409)
		return
	}
	if err := x.pasteAndSubmit(contextInstruction, stamp, false); err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	s.audit.log(actorOf(r), "context-request", sn.ID, sn.Agent)
	writeJSON(w, map[string]bool{"requested": true})
}

func (m *transcriptMeter) statusOnly() meterData {
	d := m.snapshot()
	return meterData{Quota: d.Quota, At: d.At, USD: d.USD}
}

func (x *Session) autoConfigurableLocked() bool {
	return ordinaryAgent(x) && !x.Exited && !x.Ended && !x.handoffPending && !x.shelving &&
		x.handoff.Permission != "" && validPermission(x.handoff.Permission) && x.ReplyTo == "" && x.Depth == 0 && !x.requestLife.Request && !x.requestLife.Once
}

// 활성 창이 없어도 사용량 감시 루프에서 처리한다. 실패 시 같은 대화에 자동 재입력하지 않는다.
func (s *Server) tryAutoContext(x, sn *Session, d meterData) {
	if d.Compactions == 0 || sn.State != "idle" || sn.Ended || sn.Exited {
		return
	}
	x.mu.Lock()
	enabled := d.Compactions >= x.handoff.lifeLimit() && x.handoff.AutoContext && !x.handoff.AutoTried
	x.mu.Unlock()
	if !enabled || !s.contextReady(x, sn) || isLimited(sn.Agent) || !x.inMu.TryLock() {
		return
	}
	defer x.inMu.Unlock()
	if s.get(sn.ID) != x {
		return
	}
	dir, err := s.projects.Dir(sn.Project)
	if err != nil || dir != sn.Dir {
		return
	}
	x.mu.Lock()
	if d.Compactions < x.handoff.lifeLimit() || !x.handoff.AutoContext || x.handoff.AutoTried || !x.autoConfigurableLocked() || x.contextRequested ||
		!x.contextReadyLocked(sn) || !x.gateAutoOK() || time.Since(x.humanAt) < typingQuiet ||
		len(x.requestLife.PendingResults) > 0 || x.requestLife.InputPending || x.askBack == askMarked ||
		(x.TaskLife.ContinuedFrom != "" && (!x.handoff.Sent || x.TaskLife.Turns < 2)) {
		x.mu.Unlock()
		return
	}
	x.handoff.AutoTried = true
	stamp := pasteState{context: true, state: x.State, at: x.StateAt}
	x.mu.Unlock()
	if err := x.pasteAndSubmit(contextInstruction, stamp, true); err != nil {
		s.audit.log("server", "context-auto-failed", sn.ID, sn.Agent)
		return
	}
	s.audit.log("server", "context-auto-start", sn.ID, sn.Agent)
}
