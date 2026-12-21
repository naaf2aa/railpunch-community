package main

// 중대 결정 관문(1.3.0 ⑦, 설계 문서, ⑥ 감사 반영 칸이 앞선다).
//
// 위협 모델: 이 관문은 에이전트의 실수·지시 오해(주입 포함)를 평범한 도구 호출 단계에서 막는다.
// 사용자 권한으로 도는 에이전트가 작정하면 우회할 수 있다(악의적 에이전트를 가두는 장치가 아니다).
// 그래서 훅이 조용히 꺼지지 않게 알리는 것(생존 확인)이 절반이다.
//
// 흐름: PreToolUse 훅(?decide=1) → 규칙판(decide_rules.go) → 걸리면 결정 하나를 만들어 기다린다.
// 통과는 휴대폰 관문(③ 프레임 kind "decide") 또는 메뉴바 앱의 Secure Enclave 서명 둘뿐이다. 주 토큰만으로 통과하는 길은 없다.
// 실패·시간 초과(320초)·훅 연결 끊김이면 거부. 기다리는 동안 그 세션 쓰기는 Esc·Ctrl-C 한 바이트만(Session.write).

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// 서버 320초 < curl 330초 < 훅 340초: 훅 시간 초과로 fail-open 되지 않게 서버가 먼저 거부로 답한다.
var decideWaitMax = 320 * time.Second

const (
	decideMacWait  = 10 * time.Minute // 휴대폰 관문이 없을 때 Mac 키 첫 등록·phonegate 끄기가 효력을 얻기까지
	decideNonceTTL = 2 * time.Minute
	decideMaxShow  = 600 // ③ gateMaxDisplay와 같게
	// decidePendingMax: 결정 훅은 받았지만 PostToolUse가 아직 오지 않은 tool_use_id를 이만큼까지 기억한다.
	// 짝이 맞으면 바로 지우므로 오래 도는 Bash가 뒤따른 짧은 호출에 밀리지 않는다(12/18 검토: 옛 최근-64 링이 밀려 오판).
	// 실패·중단·거부로 PostToolUse가 오지 않는 호출만 남으며, 넘으면 가장 오래된 것부터 버린다(유한 메모리).
	decidePendingMax = 1024
	decideMaxCmd     = 8192 // 결정 카드 명령 원문(Wait.cmd) 바이트. 넘으면 허용 불가(거부만)
	// decideBarFresh: 메뉴바 앱(1.3.0 Decide.swift)은 2초마다 GET /api/decide/pending을 읽는다. 이보다 오래 안 오면
	// 메뉴바 앱이 꺼졌거나 그 경로를 모르는 옛 판(1.2.0)이라 Touch ID로 허용할 수 없다(12/11 운영 실기: 메뉴바만 1.2.0이었음).
	decideBarFresh = 15 * time.Second
)

// decidePathsEvery: 붙잡은 동안 「허용할 수 있는 길」(Wait.paths)을 다시 재는 간격. 시험이 바꾼다.
var decidePathsEvery = 3 * time.Second

var errDecidePending = errors.New("중대 결정 확인을 기다리는 중이라 입력을 막았습니다(Esc·Ctrl-C만 됩니다)")

// decision은 붙잡은 도구 호출 하나다.
type decision struct {
	ID      string
	sessID  string
	ticket  string
	agent   string
	tool    string
	rules   []decideHit
	text    string // 화면 문구(제어·양방향 문자는 ⟪U+XXXX⟫로)
	sheet   string // 본인 확인 시트 문구(③ display, decideSheet)
	reason  string // 메뉴바 Touch ID 사유 글(160자 요약)
	tooLong bool   // 명령이 decideMaxCmd바이트를 넘음: 허용 불가, 거부만(개발총괄 결정)
	action  []byte
	hash    [32]byte
	wait    *Wait
	created time.Time
	exp     time.Time
	touch   *decideTouch // Mac 화면 [Touch ID로 허용]이 남긴 창 요청(하나만, st.mu 아래, decide_touch.go)
	// touchShown: wait.Touch에 마지막으로 쓴 요청 상태의 판(sess.mu 아래). 늦게 온 옛 쓰기를 버린다(decideSetTouch)
	touchShown int64
	ch         chan decideResult // 하나만(먼저 온 결과)
	done       chan struct{}     // 결정이 끝나면 닫힌다(권한 요청 훅이 기다린다)
}

type decideResult struct {
	allow    bool
	via, why string
}

// decideReq: Mac Touch ID 키 등록·phonegate 끄기 신청(⑥ 감사 높음 1). 휴대폰 통과·Mac 서명·10분 기다림 가운데 하나로 효력.
type decideReq struct {
	Kind    string    `json:"kind"` // mackey | phonegate-off
	ID      string    `json:"id"`   // mackey: 키 지문, phonegate-off: 프로젝트 id
	Pub     string    `json:"pub,omitempty"`
	At      time.Time `json:"at"`
	Until   time.Time `json:"until,omitempty"` // 비어 있으면 휴대폰 통과만(기다림 길 없음)
	By      string    `json:"by"`
	PhoneOK bool      `json:"-"`
}

type decideMacKey struct {
	Pub string    `json:"pub"` // base64 X9.63 비압축 65B
	FP  string    `json:"fp"`
	At  time.Time `json:"at"`
}

type decideFile struct {
	MacKey *decideMacKey `json:"macKey,omitempty"`
	Ever   bool          `json:"ever,omitempty"` // Mac 키가 한 번이라도 있었음: 그 뒤 기다림 길로 등록하지 않는다
	// PhoneEver: 휴대폰 관문 등록을 한 번이라도 봄. 주 토큰으로 등록을 지워 10분 길을 다시 여는 것을 막는다(⑥ 감사).
	PhoneEver bool                  `json:"phoneEver,omitempty"`
	Reqs      map[string]*decideReq `json:"reqs,omitempty"` // kind+":"+id
	// Off: 중대 결정 관문을 이 Mac 화면에서 끔(decide_switch.go). 없으면 켜짐, 파일을 못 읽어도 켜짐
	Off    *decideOff             `json:"off,omitempty"`
	Nonces map[string]decideNonce `json:"-"`
}

type decideNonce struct {
	v   string
	exp time.Time
}

type decideState struct {
	mu   sync.Mutex
	byID map[string]*decision
	path string
	f    decideFile
	bad  bool // decide.json을 못 읽음: Mac 키 길은 닫힘(휴대폰 길만), Mac에서 파일 확인
	now  func() time.Time
	// macFails: 열쇠(d:<결정>, mackey, pg:<프로젝트>)별 틀린 Mac 서명 수(메모리)
	macFails map[string]int
	// barAt: 이 Mac(주 토큰)이 마지막으로 GET /api/decide/pending을 읽은 때(메모리). 메뉴바 앱이 살아 있는지 보는 데만 쓴다
	barAt time.Time
	// touchSeq·touchVer·touchWake: Mac 화면 Touch ID 창 요청 번호(시각 바닥, 재시작에도 앞 번호보다 큼)·요청 상태 판·메뉴바 긴 대기 깨우기(decide_touch.go)
	touchSeq  int64
	touchVer  int64
	touchWake chan struct{}
}

// DecidePaths: 붙잡은 결정을 지금 허용할 수 있는 길(Wait.paths). 화면이 「왜 허용 단추·Touch ID가 없는지」를 말하는 데만 쓰고,
// 통과 판정에는 쓰지 않는다(통과는 늘 휴대폰 관문 또는 유효 Mac 키 서명).
//   - phone: 휴대폰 관문(패스키·PIN) 등록이 지금 있음 → 휴대폰 [본인 확인 뒤 허용]
//   - mac: ok(메뉴바 앱이 오고 Touch ID 키가 효력 있음) | nobar(메뉴바 앱이 15초 넘게 안 옴: 꺼짐·옛 판) |
//     pending(키 등록 신청이 효력 전) | none(키 없음·decide.json을 못 읽음)
type DecidePaths struct {
	Phone bool   `json:"phone"`
	Mac   string `json:"mac"`
}

// any: 허용할 수 있는 길이 하나라도 있나
func (p DecidePaths) any() bool { return p.Phone || p.Mac == "ok" }

// logText: 서버 로그·훅 거부 문구용 한 줄(비밀 없음)
func (p DecidePaths) logText() string {
	mac := map[string]string{"ok": "Touch ID 키 있음", "nobar": "메뉴바 앱 응답 없음, 꺼졌거나 1.3.0 전 판", "pending": "Touch ID 키 등록 대기", "none": "Touch ID 키 없음"}[p.Mac]
	ph := "휴대폰 본인 확인 등록 없음"
	if p.Phone {
		ph = "휴대폰 본인 확인 있음"
	}
	return "Mac " + firstNonEmpty(mac, p.Mac) + " · " + ph
}

// decidePaths: 지금의 허용 길. 잠금 순서: st.mu를 놓은 뒤 ③(decideEnrolled, g.mu)을 부른다.
func (s *Server) decidePaths() DecidePaths {
	s.applyDueReqs()
	st := s.decideSt()
	st.mu.Lock()
	mac := "none"
	switch {
	case st.barAt.IsZero() || st.now().Sub(st.barAt) > decideBarFresh:
		mac = "nobar"
	case st.bad:
		mac = "none"
	case st.f.MacKey != nil:
		mac = "ok"
	default:
		for _, q := range st.f.Reqs {
			if q.Kind == "mackey" {
				mac = "pending"
			}
		}
	}
	st.mu.Unlock()
	return DecidePaths{Phone: decideEnrolled(s), Mac: mac}
}

// decideSetPaths: 붙잡은 결정의 Wait.paths를 바꾼다(바뀌었을 때만, Wait는 새 값으로 갈아 끼우고 화면을 깨운다).
func (s *Server) decideSetPaths(d *decision, p DecidePaths) {
	sess := s.get(d.sessID)
	if sess == nil {
		return
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if d.wait.Paths != nil && *d.wait.Paths == p {
		return
	}
	nw := *d.wait
	nw.Paths = &p
	d.wait = &nw
	if sess.Wait != nil && sess.Wait.ReqID == d.ID {
		sess.Wait = &nw
		sess.wakeLocked()
	}
}

var decideGlobal = map[*Server]*decideState{}
var decideGlobalMu sync.Mutex

func (s *Server) decideSt() *decideState {
	decideGlobalMu.Lock()
	defer decideGlobalMu.Unlock()
	if d := decideGlobal[s]; d != nil {
		return d
	}
	d := &decideState{byID: map[string]*decision{}, path: filepath.Join(s.state, "decide.json"), now: time.Now}
	d.load()
	decideGlobal[s] = d
	return d
}

func (d *decideState) load() {
	d.f = decideFile{Reqs: map[string]*decideReq{}, Nonces: map[string]decideNonce{}}
	b, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || json.Unmarshal(b, &d.f) != nil {
		d.bad = true
		d.f = decideFile{Reqs: map[string]*decideReq{}, Nonces: map[string]decideNonce{}}
		log.Printf("결정 관문: decide.json을 읽지 못해 Mac 키 길을 닫음")
		return
	}
	if st, err := os.Stat(d.path); err == nil && st.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(d.path, 0o600)
	}
	if d.f.Reqs == nil {
		d.f.Reqs = map[string]*decideReq{}
	}
	d.f.Nonces = map[string]decideNonce{}
}

// saveLocked: CreateTemp(매번 새 이름) + 0600 + fsync + rename.
func (d *decideState) saveLocked() error {
	b, err := json.MarshalIndent(d.f, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(d.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".decide-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, d.path)
}

// ---------- 훅 ----------

// hookDecide: PreToolUse(?decide=1). 안 걸림·통과는 빈 답(평소 권한 흐름으로), 거부는 deny JSON.
func (s *Server) hookDecide(w http.ResponseWriter, r *http.Request, sess *Session, in hookIn) {
	cwd := in.Cwd
	snap := sess.snapshot()
	if cwd == "" {
		cwd = snap.Dir
	}
	sess.decideSaw(in.ToolUseID)
	if in.ToolUseID != "" {
		s.saveSoon() // 미완료 digest를 바로 저장(교체 직전 pre를 잃지 않게, decide_persist.go)
	}
	hits := decideCheck(in.ToolName, in.ToolInput, cwd, s.state)
	if len(hits) == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}
	if s.decideGateOff() != nil { // 관문 꺼짐(decide_switch.go): 막지 않고 기록만. 빈 답 = 평소 권한 흐름
		log.Printf("결정 관문 %s 관문 꺼짐으로 통과(%s)", sess.ID, ruleIDs(hits))
		s.audit.log("hook", "decide.off-pass", sess.ID, ruleIDs(hits))
		w.WriteHeader(http.StatusOK)
		return
	}
	st := s.decideSt()
	d := &decision{
		ID: randHex(8), sessID: sess.ID, ticket: notifyMsg(&snap, "", "").Ticket, agent: sess.Agent, tool: in.ToolName, rules: hits,
		created: time.Now(), ch: make(chan decideResult, 1), done: make(chan struct{}),
	}
	d.action = decideAction(sess.ID, sess.Agent, in.ToolName, cwd, in.ToolUseID, in.ToolInput)
	d.hash = sha256.Sum256(d.action)
	d.exp = d.created.Add(decideWaitMax)
	d.text = decideDisplay(d.ticket, hits, in.ToolName, in.ToolInput)
	d.sheet = decideSheet(hits, in.ToolName, in.ToolInput)
	d.reason = decideReason(in.ToolName, in.ToolInput)
	body := decideBody(in.ToolName, in.ToolInput)
	d.tooLong = len(body) > decideMaxCmd
	d.wait = &Wait{Kind: "decide", Text: d.text, ReqID: d.ID, Rules: hits, Exp: d.exp.UnixMilli(), Tool: decideToolLine(in.ToolName, in.ToolInput),
		Cmd: safeShowLines(clipBytes(body, decideMaxCmd)), TooLong: d.tooLong, Sub: decideClip(safeShow(firstNonEmpty(in.AgentType, in.AgentID)), 80),
		Cwd: decideClip(safeShow(cwd), 512)}
	paths := s.decidePaths()
	first := paths // Wait는 복사본을 가리킨다(아래 다시 재기가 지역 값을 바꿔도 화면 쪽 값은 잠금 안에서만 갈아 끼움)
	d.wait.Paths = &first
	if !sess.decideHold.CompareAndSwap(nil, d) {
		s.audit.log("hook", "decide.deny", sess.ID, "busy "+ruleIDs(hits))
		writeDecideDeny(w, "앞의 중대 결정이 아직 확인을 기다리는 중이라 막았습니다. 그 결정이 끝난 뒤 다시 시도하세요.")
		return
	}
	st.mu.Lock()
	st.byID[d.ID] = d
	st.mu.Unlock()
	sess.mu.Lock()
	prevState := sess.State
	sess.State, sess.Wait, sess.StateAt = "waiting", d.wait, time.Now()
	sess.mu.Unlock()
	s.audit.log("hook", "decide.hold", sess.ID, fmt.Sprintf("%s h=%x", ruleIDs(hits), d.hash[:8]))
	log.Printf("결정 관문 %s %s 붙잡음(%s) 허용 길: %s", sess.ID, d.ID, ruleIDs(hits), paths.logText())
	s.notifyDecide(sess, d)

	var res decideResult
	expire := time.NewTimer(decideWaitMax)
	defer expire.Stop()
	repath := time.NewTicker(decidePathsEvery)
	defer repath.Stop()
hold:
	for {
		select {
		case res = <-d.ch:
			break hold
		case <-expire.C:
			res = decideResult{why: "timeout"}
			break hold
		case <-r.Context().Done(): // Esc·Ctrl-C로 Claude가 호출을 거둠(curl이 죽음): 결정을 바로 지운다(⑥ 보통 6)
			res = decideResult{why: "gone"}
			break hold
		case <-repath.C: // 메뉴바 앱을 켜거나 키 등록이 끝나면 카드 문구가 따라 바뀐다
			paths = s.decidePaths()
			s.decideSetPaths(d, paths)
			s.decideTouchExpire(d)
		}
	}
	st.mu.Lock()
	delete(st.byID, d.ID)
	st.mu.Unlock()
	// 결과가 정해진 뒤 들어온 통과는 버려진다(채널 하나, 먼저 온 것만)
	select {
	case late := <-d.ch:
		_ = late
	default:
	}
	sess.decideHold.CompareAndSwap(d, nil)
	close(d.done)
	endWhy := map[string]string{"deny": "denied", "timeout": "expired", "gone": "gone"}[firstNonEmpty(res.why, "deny")]
	switch {
	case d.tooLong:
		endWhy = "too-long"
	case res.allow:
		endWhy = "allowed"
	}
	sess.mu.Lock()
	sess.decideEnd = decideEndEv{ver: sess.decideEnd.ver + 1, id: d.ID, why: endWhy, via: res.via, at: time.Now()}
	sess.wakeLocked()
	if sess.Wait != nil && sess.Wait.ReqID == d.ID {
		sess.Wait = nil
		busy := sess.busyStateLocked() // Codex 턴 밖의 버려진 호출이 관문에 걸렸으면 idle(hooks.go, 12/12 검토)
		if prevState == "waiting" {
			prevState = busy
		}
		sess.State, sess.StateAt = busy, time.Now()
	}
	sess.mu.Unlock()
	switch {
	case res.allow:
		s.audit.log(res.via, "decide.pass", sess.ID, fmt.Sprintf("%s h=%x", ruleIDs(hits), d.hash[:8]))
		w.WriteHeader(http.StatusOK) // 빈 답: 평소 권한 흐름으로(allow를 내지 않는다)
	case res.why == "gone":
		s.audit.log("hook", "decide.gone", sess.ID, ruleIDs(hits))
	default:
		who := res.via
		if who == "" {
			who = "server"
		}
		s.audit.log(who, "decide.deny", sess.ID, firstNonEmpty(res.why, "deny")+" "+ruleIDs(hits))
		msg := "사람이 이 도구 호출을 거부했습니다(Railpunch 중대 결정 관문: " + ruleTexts(hits) + "). 같은 일을 다른 방법으로 하지 말고, 사용자에게 무엇을 왜 하려는지 말한 뒤 지시를 기다리세요."
		if d.tooLong {
			msg = "명령이 너무 길어 허용할 수 없습니다(Railpunch 중대 결정 관문: " + ruleTexts(hits) + "). 더 짧은 명령으로 나누거나 사용자에게 직접 실행을 부탁하세요."
		} else if res.why == "timeout" {
			msg = "중대 결정 확인이 시간 안에 오지 않아 막았습니다(" + ruleTexts(hits) + "). 사용자에게 확인을 부탁한 뒤 다시 시도하세요."
		}
		if !d.tooLong && !paths.any() {
			// 사람이 허용할 길이 없었다: 「사람이 거부」만으로는 원인을 알 수 없어서(12/11 운영 실기) 그때의 상태를 덧붙인다
			msg += " 이때는 사람이 허용할 방법이 없었습니다(" + paths.logText() + "). 이 상태를 사용자에게 그대로 알려 주세요."
		}
		writeDecideDeny(w, msg)
	}
}

func writeDecideDeny(w http.ResponseWriter, why string) {
	b, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": why,
	}})
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// decideAction: 결정이 묶이는 내용. 키를 정렬한 JSON(공백 없음)으로 입력을 정규화한다.
func decideAction(sessID, agent, tool, cwd, toolUseID string, input json.RawMessage) []byte {
	var v any
	norm := []byte(input)
	if json.Unmarshal(input, &v) == nil {
		if b, err := json.Marshal(v); err == nil { // map은 키 순서로 나온다
			norm = b
		}
	}
	var b bytes.Buffer
	b.WriteString("railpunch-decide1\n")
	for _, p := range []string{sessID, agent, tool, cwd, toolUseID} {
		b.WriteString(p)
		b.WriteByte('\n')
	}
	b.Write(norm)
	return b.Bytes()
}

// decideDisplay: 「R-xx · 규칙 · 도구: 명령」 한 줄. 줄바꿈은 ⏎, 제어·양방향 문자는 ⟪U+XXXX⟫, 600자 안.
func decideDisplay(ticket string, hits []decideHit, tool string, input json.RawMessage) string {
	head := strings.TrimSpace(ticket + " · " + ruleTexts(hits) + " · " + tool + ": ")
	body := strings.TrimPrefix(decideBody(tool, input), tool+"\n") // MCP 등은 본문 첫 줄이 도구 이름: 머리와 겹치지 않게
	return decideClip(safeShow(head+" "+body), decideMaxShow)
}

// decideBody: 승인이 걸리는 내용 전체(카드 cmd, 개발총괄 결정). action은 입력 전체에 묶이므로 보이는 것도 전체여야 한다.
//   - 셸: 명령(Codex argv는 낱말마다 필요하면 따옴표)
//   - Write: 경로 + 내용 / Edit·MultiEdit: 경로 + 바꿀 글 → 새 글
//   - MCP·그 밖: 도구 이름 + 인자 JSON(키 정렬, 들여쓰기)
func decideBody(tool string, input json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(input, &m)
	str := func(k string) string { v, _ := m[k].(string); return v }
	if isShellTool(tool) {
		for _, k := range []string{"command", "cmd"} {
			switch v := m[k].(type) {
			case string:
				return v
			case []any:
				var parts []string
				for _, x := range v {
					parts = append(parts, showQuote(fmt.Sprint(x)))
				}
				return strings.Join(parts, " ")
			}
		}
	}
	switch tool {
	case "Write":
		if p := str("file_path"); p != "" && len(m) <= 2 {
			return p + "\n" + str("content")
		}
	case "Edit":
		if p := str("file_path"); p != "" {
			return p + editLines(m)
		}
	case "MultiEdit":
		if p := str("file_path"); p != "" {
			out := p
			edits, _ := m["edits"].([]any)
			for _, e := range edits {
				if em, ok := e.(map[string]any); ok {
					out += editLines(em)
				}
			}
			return out
		}
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil || m == nil {
		return tool + "\n" + string(input)
	}
	return tool + "\n" + string(b)
}

func editLines(m map[string]any) string {
	o, _ := m["old_string"].(string)
	n, _ := m["new_string"].(string)
	out := "\n--- old\n" + o + "\n+++ new\n" + n
	if all, _ := m["replace_all"].(bool); all {
		out += "\n(replace_all)"
	}
	return out
}

// showQuote: 보이기용. 셸 특수 문자가 없으면 그대로, 있으면 작은따옴표로.
func showQuote(w string) string {
	if w != "" && !strings.ContainsAny(w, " \t\n'\"\\$`;&|<>(){}[]*?!#~=%") {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}

// decideTarget: Touch ID 사유 글용 대상(경로·수신자·주소). 없으면 "".
func decideTarget(input json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(input, &m)
	for _, k := range []string{"file_path", "notebook_path", "path", "to", "recipient", "recipients", "url", "repo", "channel"} {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case []any:
			var parts []string
			for _, x := range v {
				parts = append(parts, fmt.Sprint(x))
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
	}
	return ""
}

// safeShowLines: safeShow와 같되 줄바꿈·탭은 그대로 둔다(결정 카드 명령 상자).
func safeShowLines(s string) string {
	var b strings.Builder
	for _, line := range strings.SplitAfter(s, "\n") {
		nl := strings.HasSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\n")
		parts := strings.Split(line, "\t")
		for i, p := range parts {
			if i > 0 {
				b.WriteByte('\t')
			}
			b.WriteString(safeShow(p))
		}
		if nl {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func safeShow(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(" ⏎ ")
		case r == '\t':
			b.WriteByte(' ')
		case r == utf8.RuneError, unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F, r == 0x061C, r == 0xFEFF:
			fmt.Fprintf(&b, "⟪U+%04X⟫", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func decideClip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func sha256Sum(b []byte) []byte {
	h := sha256.Sum256(b)
	return h[:]
}

func ruleIDs(h []decideHit) string {
	var ids []string
	for _, x := range h {
		ids = append(ids, x.ID)
	}
	return strings.Join(ids, ",")
}

func ruleTexts(h []decideHit) string {
	var t []string
	for _, x := range h {
		t = append(t, x.Text)
	}
	return strings.Join(t, "·")
}

// resolve는 결정 하나에 결과를 넣는다(먼저 온 것만). 없는 결정·이미 끝난 결정이면 false.
func (st *decideState) resolve(id string, res decideResult) bool {
	st.mu.Lock()
	d := st.byID[id]
	st.mu.Unlock()
	if d == nil {
		return false
	}
	select {
	case d.ch <- res:
		return true
	default:
		return false
	}
}

func (st *decideState) get(id string) *decision {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.byID[id]
}

// ---------- 세션 쪽 ----------

// decideSaw: 결정 훅이 이 세션에서 돌았음(생존 확인). tool_use_id는 PostToolUse가 올 때까지 미완료로 기억한다.
func (s *Session) decideSaw(toolUseID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.GateState != "dead" {
		s.GateState = "ok" // 「확인됨」은 결정 훅(PreToolUse)이 실제로 온 것으로만(개발총괄 결정, SessionStart·UPS는 쓰지 않음)
	}
	s.decideGot = true
	if toolUseID != "" {
		s.decidePendAddLocked(toolUseID)
	}
}

// decidePendAddLocked: 미완료 id 하나를 더한다. 같은 id의 결정 훅이 두 번 오면 두 번 센다(PostToolUse도 그만큼만 통과).
func (s *Session) decidePendAddLocked(id string) {
	if s.decidePend == nil {
		s.decidePend = map[string]int{}
	}
	s.decidePend[id]++
	s.decidePendN++
	s.decideOrder = append(s.decideOrder, id)
	for s.decidePendN > decidePendingMax && len(s.decideOrder) > 0 { // 가장 오래된 미완료부터 버린다
		old := s.decideOrder[0]
		s.decideOrder = s.decideOrder[1:]
		if n := s.decidePend[old]; n > 0 {
			s.decidePendDecLocked(old)
		}
	}
	if len(s.decideOrder) > 4*decidePendingMax { // 짝이 맞아 지워진 id가 순서 목록에 쌓이지 않게 다시 만든다
		left := maps.Clone(s.decidePend)
		keep := make([]string, 0, s.decidePendN)
		for i := len(s.decideOrder) - 1; i >= 0; i-- { // 뒤(최근)부터 남은 개수만큼만
			if id := s.decideOrder[i]; left[id] > 0 {
				left[id]--
				keep = append(keep, id)
			}
		}
		slices.Reverse(keep)
		s.decideOrder = keep
	}
}

func (s *Session) decidePendDecLocked(id string) {
	if s.decidePend[id] <= 1 {
		delete(s.decidePend, id)
	} else {
		s.decidePend[id]--
	}
	s.decidePendN--
}

// decidePendTakeLocked: PostToolUse의 id가 미완료 목록에 있으면 하나 지우고 true. 없으면(본 적 없음·이미 짝 맞음) false.
func (s *Session) decidePendTakeLocked(id string) bool {
	if s.decidePend[id] <= 0 {
		return false
	}
	s.decidePendDecLocked(id)
	return true
}

// decideCheckPost: PostToolUse에서 부른다(잠금 안). 결정 훅 없이 도구가 돌았으면 dead로 바꾸고 true.
// 기본값은 「확인 안 됨」(빈 값)이고, 결정 훅을 한 번 받아야 ok가 된다(⑥ 재감사 보통).
func (s *Session) decideCheckPostLocked(toolUseID string) bool {
	if s.GateState == "dead" || (s.Agent != "claude" && s.Agent != "codex") {
		return false
	}
	// 짝이 맞는 PostToolUse는 아래 부팅 직후 예외보다 먼저 소비한다(한 번만). 이 서버의 미완료 id, 그다음 같은 holder에서
	// 이어받은 지난 서버의 digest(decide_persist.go, 12/18 검토 교체 중에 시작한 긴 Bash).
	if toolUseID != "" && (s.decidePendTakeLocked(toolUseID) || s.decidePendTakePrevLocked(toolUseID)) {
		return false
	}
	// 이 서버가 켜지기 전에 연 세션(holder가 붙잡고 있던 것)은 이 서버에서 결정 훅을 한 번 받기 전까지 판정하지 않는다.
	// 관문 상태와 본 도구 id는 재시작 뒤 새로 확인한다. 자동 전달은 별도로 저장한 시작 설정도 본다.
	if !s.decideGot && s.CreatedAt.Before(decideBoot) {
		return false
	}
	// 재시작 전에 시작해 재시작 뒤에 끝난 도구는 결정 id가 옛 서버 메모리에만 있어 PostToolUse만 온다(12/13 23:16 배포 뒤 검토,
	// 12/11 09:35 네 세션 오판). 재시작 전에 연 세션은 이 서버에서 턴 경계를 한 번 본 뒤에만 판정한다.
	if s.CreatedAt.Before(decideBoot) && !s.bootTurn {
		return false
	}
	if toolUseID == "" && s.decideGot {
		return false // id를 주지 않는 도구(Codex 일부): 이 서버에서 결정 훅을 실제로 받은 적이 있을 때만 넘어간다
	}
	s.GateState, s.decideConfiguredHere = "dead", false
	return true
}

// gateTrusted: 결정 관문이 살아 있다고 확인된 세션인가(결정 훅을 받음). 「알아서」 reuse 후보는 이것만.
// 자동 전달은 gateAutoOK에서 따로 판단한다.
func (s *Session) gateTrusted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.GateState == "ok"
}

// decideBoot: 이 서버가 켜진 때. 그 전에 열린 세션(holder가 붙잡고 있던 것, 1.3.0 전 세션 포함)의 꺼짐은 알림을 묶는다.
var decideBoot = time.Now()

var (
	deadBatchMu  sync.Mutex
	deadBatchN   int
	deadBatchSet bool
)

func (s *Server) markGateDead(sess *Session, why string) {
	s.audit.log("server", "decide.dead", sess.ID, why)
	log.Printf("결정 관문 꺼짐 %s (%s)", sess.ID, why)
	if sess.snapshot().CreatedAt.Before(decideBoot) {
		// 업그레이드 직후 알림 폭탄을 막는다: 상태 표시만 하고, 30초 동안 모은 수를 알림 한 번으로
		deadBatchMu.Lock()
		deadBatchN++
		first := !deadBatchSet
		deadBatchSet = true
		deadBatchMu.Unlock()
		if first {
			time.AfterFunc(30*time.Second, func() {
				deadBatchMu.Lock()
				n := deadBatchN
				deadBatchN, deadBatchSet = 0, false
				deadBatchMu.Unlock()
				s.notifyOwner("중대 결정 확인이 꺼진 세션", fmt.Sprintf("중대 결정 확인이 꺼진 세션 %d개 · 새로 열면 다시 켜집니다", n))
			})
		}
		return
	}
	if s.push != nil {
		s.notify(sess, "결정 관문 꺼짐", "이 세션은 중대 결정 확인 없이 도구를 실행합니다. 새 세션으로 다시 여세요.")
	}
}

// waitDecideClear: 그 세션에 결정이 대기 중이면 끝날 때까지(최대 decideWaitMax) 기다린다.
// 권한 요청 훅이 결정 Wait를 덮지 않게(같은 턴의 다른 도구 호출).
func (s *Session) waitDecideClear(done <-chan struct{}) {
	for {
		d := s.decideHold.Load()
		if d == nil {
			return
		}
		select {
		case <-d.done:
		case <-done:
			return
		case <-time.After(decideWaitMax + 5*time.Second):
			return
		}
	}
}

// ---------- 알림 ----------

func (s *Server) notifyDecide(sess *Session, d *decision) {
	snap := sess.snapshot()
	m := notifyMsg(&snap, "중대 결정 확인", d.text)
	m.Kind, m.Open = "ticket", true // 잠금 화면 「허용」 단추 없이 앱 열기만(서버가 정한다)
	// 다른 Mac(⑦ 일꾼)의 결정 알림은 주인에게 넘기지 않는다(notifyMaster는 ask·done만, 동작 단추가 붙을 수 있어서). 휴대폰은 그 Mac 세션 카드로 본다
	if s.push != nil {
		go s.push.Send(m)
	}
}

// ---------- 휴대폰 관문(③ 프레임 kind "decide") ----------

func init() {
	gateDescribers["decide"] = (*Server).decideDescribe
	gateOnPass["decide"] = (*Server).decideOnPass
}

// decideDescribe: ref → (화면 문구, action). ref는 결정 id, mackey:<지문>, phonegate-off:<프로젝트 id>.
func (s *Server) decideDescribe(ref string) (string, []byte, error) {
	st := s.decideSt()
	switch {
	case strings.HasPrefix(ref, "mackey:"):
		st.mu.Lock()
		q := st.f.Reqs["mackey:"+strings.TrimPrefix(ref, "mackey:")]
		st.mu.Unlock()
		if q == nil {
			return "", nil, errors.New("없는 신청입니다")
		}
		return "Mac Touch ID 키 등록 — 지문 " + q.ID, decideReqAction(q), nil
	case strings.HasPrefix(ref, "phonegate-off:"):
		pid := strings.TrimPrefix(ref, "phonegate-off:")
		st.mu.Lock()
		q := st.f.Reqs["phonegate-off:"+pid]
		st.mu.Unlock()
		if q == nil {
			return "", nil, errors.New("없는 신청입니다")
		}
		return decideClip(safeShow(s.projects.Name(pid)+" 휴대폰 입력 본인 확인 끄기"), decideMaxShow), decideReqAction(q), nil
	}
	d := st.get(ref)
	if d == nil {
		return "", nil, errors.New("없거나 끝난 결정입니다")
	}
	if d.tooLong {
		return "", nil, errors.New("명령이 너무 길어 허용할 수 없습니다")
	}
	return d.sheet, d.action, nil
}

// decideSheet: 본인 확인 시트 문구(③ display, 서명 값). 「중대 결정 · <규칙 id,…>」 + 명령 앞 3줄.
// ③ 문구는 줄바꿈을 받지 않으므로 줄은 「 ⏎ 」로 잇는다(화면이 이것으로 줄을 나눈다). 줄마다 160자, 전체 600자.
func decideSheet(hits []decideHit, tool string, input json.RawMessage) string {
	out := "중대 결정 · " + ruleIDs(hits)
	cut := false
	for i, l := range strings.Split(decideBody(tool, input), "\n") {
		if i == 3 {
			cut = true
			break
		}
		l = safeShow(strings.ReplaceAll(l, "⏎", "⟪U+23CE⟫"))
		if utf8.RuneCountInString(l) > 160 {
			l, cut = decideClip(l, 160), true
		}
		out += " ⏎ " + l
	}
	room := decideMaxShow - utf8.RuneCountInString(decideMore)
	if utf8.RuneCountInString(out) > room {
		out, cut = string([]rune(out)[:room]), true
	}
	if cut {
		out += decideMore
	}
	return out
}

func decideReqAction(q *decideReq) []byte {
	return []byte("railpunch-decide-req1\n" + q.Kind + "\n" + q.ID + "\n" + q.Pub + "\n" + q.At.UTC().Format(time.RFC3339Nano))
}

// ③ 관문과 닿는 곳(시험이 바꾼다. ③ 코드에 시험용 칸을 요구하지 않게).
var (
	decideGatePass   = func(s *Server, r *http.Request, kind string, action []byte) error { return s.gatePass(r, kind, action) }
	decideEnrolled   = func(s *Server) bool { return s.gateEnrolledAny() }
	decideWeakenedAt = func(s *Server) time.Time { return s.gateWeakenedAt() }
	decideEver       = func(s *Server) bool { return s.gateEverEnrolled() } // ③ gate.json Ever: 휴대폰 관문 등록이 한 번이라도 있었음(짝을 지워도 남음)
)

// decideOnPass: ③이 통과 판정·세대 확인 뒤 g.mu 밖에서 부른다. 효력을 넣기 직전에 내 잠금 안에서 p.Still()로 한 번 더 본다
// (잠금 순서 ⑦ → g.mu, ③ 검토와 맞춤. Within은 쓰지 않는다).
func (s *Server) decideOnPass(p gatePassed) {
	s.decidePassed(p.Device, p.Ref, p.Action, p.Still)
}

func (s *Server) decidePassed(device, ref string, action []byte, still func() bool) {
	st := s.decideSt()
	via := "device:" + device
	if strings.HasPrefix(ref, "mackey:") || strings.HasPrefix(ref, "phonegate-off:") {
		st.mu.Lock()
		q := st.f.Reqs[ref]
		if q == nil || subtle.ConstantTimeCompare(decideReqAction(q), action) != 1 {
			st.mu.Unlock()
			return
		}
		st.mu.Unlock()
		s.applyReq(q, via, still)
		return
	}
	d := st.get(ref)
	if d == nil || d.tooLong {
		return
	}
	h := sha256.Sum256(action)
	if subtle.ConstantTimeCompare(h[:], d.hash[:]) != 1 {
		s.audit.log(via, "decide.mismatch", d.sessID, "")
		return
	}
	st.mu.Lock() // 세대 재확인과 결과 넣기 사이에 끼어들지 않게
	defer st.mu.Unlock()
	if !still() {
		s.audit.log(via, "decide.ended", d.sessID, "")
		go s.decideNote(d, "본인 확인이 끝난 연결(짝 바뀜·끝내기·다시 연결)에서 와서 버렸습니다. 다시 확인하세요.")
		return
	}
	select {
	case d.ch <- decideResult{allow: true, via: via}:
	default:
	}
}

// ---------- Mac: 대기 목록·서명 통과·거부 ----------

func (s *Server) decideRoutes(mux *http.ServeMux) {
	if s.state != "" && !testing.Testing() {
		go s.watchHookSettings()
	}
	mux.HandleFunc("GET /api/decide/pending", s.auth(s.decidePending))
	mux.HandleFunc("POST /api/decide/{id}/mac", s.auth(s.decideMac))
	mux.HandleFunc("POST /api/decide/{id}/deny", s.auth(s.decideDeny))
	// Mac 화면 [Touch ID로 허용]: 창을 띄우라는 요청일 뿐, 허용은 위 /mac 서명만(decide_touch.go)
	mux.HandleFunc("POST /api/decide/{id}/touch", s.auth(s.decideTouchPost))
	mux.HandleFunc("POST /api/decide/{id}/touch/end", s.auth(s.decideTouchEnd))
	mux.HandleFunc("GET /api/decide/touch/wait", s.auth(s.decideTouchWait))
	mux.HandleFunc("GET /api/decide/mackey", s.auth(s.macKeyGet))
	mux.HandleFunc("POST /api/decide/mackey", s.auth(s.macKeyPost))
	mux.HandleFunc("POST /api/decide/mackey/cancel", s.auth(s.macKeyCancel))
	mux.HandleFunc("GET /api/decide/switch", s.auth(s.decideSwitchGet))   // 관문 켜짐·꺼짐(이 Mac·짝 기기는 보기만)
	mux.HandleFunc("POST /api/decide/switch", s.auth(s.decideSwitchPost)) // 켜고 끄기: 이 Mac 화면만(decide_switch.go)
	mux.HandleFunc("POST /api/projects/{id}/phonegate", s.auth(s.setPhoneGate))
	mux.HandleFunc("POST /api/projects/{id}/phonegate/cancel", s.auth(s.cancelPhoneGateOff))
	mux.HandleFunc("GET /api/decide/pgoff", s.auth(s.pgOffList))
	mux.HandleFunc("GET /api/decide/requests", s.auth(s.decideReqList)) // 휴대폰·Mac: 대기 중인 신청(승인은 begin{kind:"decide", ref}, 취소는 각 cancel) // 메뉴바: 휴대폰 입력 관문 끄기 신청 목록(Touch ID로 바로 끄기)
}

// nonceFor: Mac 서명에 한 번 쓰는 값(2분). key마다 하나, 새로 달라면 갈아 끼운다.
func (st *decideState) nonceLocked(key string) string {
	if n, ok := st.f.Nonces[key]; ok && st.now().Before(n.exp) {
		return n.v
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	v := base64.RawURLEncoding.EncodeToString(b)
	st.f.Nonces[key] = decideNonce{v: v, exp: st.now().Add(decideNonceTTL)}
	return v
}

// nonceOKLocked: 살아 있는 nonce와 같은가(지우지 않는다). 지우기는 서명이 맞은 뒤 useNonceLocked로만 —
// 틀린 서명이 nonce를 태워 진짜 Touch ID 허용을 계속 막지 못하게(⑥ nit, ⑧ 검토과 맞춤).
func (st *decideState) nonceOKLocked(key, v string) bool {
	n, ok := st.f.Nonces[key]
	return ok && st.now().Before(n.exp) && subtle.ConstantTimeCompare([]byte(n.v), []byte(v)) == 1
}

func (st *decideState) useNonceLocked(key string) { delete(st.f.Nonces, key) }

// macSigOKLocked: nonce가 맞고 유효 Mac 키 서명이 맞으면 nonce를 지우고 true. 틀리면 그 열쇠의 틀린 수를 올린다.
func (st *decideState) macSigOKLocked(key, nonce string, msg [32]byte, sig string) (ok bool, fails int) {
	if st.nonceOKLocked(key, nonce) && st.verifyMacLocked(msg, sig) {
		st.useNonceLocked(key)
		delete(st.macFails, key)
		return true, 0
	}
	if st.macFails == nil {
		st.macFails = map[string]int{}
	}
	st.macFails[key]++
	return false, st.macFails[key]
}

const decideMacFailWarn = 3 // 같은 결정·신청에 틀린 서명이 이만큼이면 알림(휴대폰 길로 안내)

// macBad: 틀린 서명 audit·알림.
func (s *Server) macBad(target string, fails int) {
	s.audit.log("mac", "decide.mac-bad", target, fmt.Sprintf("fails=%d", fails))
	if fails == decideMacFailWarn {
		s.notifyOwner("Touch ID 서명이 여러 번 틀렸습니다", "누군가 Mac에서 대신 허용하려 했을 수 있습니다. 휴대폰에서 본인 확인으로 결정하세요.")
	}
}

func (s *Server) decidePending(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac에서만 볼 수 있습니다", 403)
		return
	}
	st := s.decideSt()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.barAt = st.now() // 메뉴바 앱이 살아 있다(DecidePaths.mac nobar 판정)
	out := []map[string]any{}
	ids := make([]string, 0, len(st.byID))
	for id := range st.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		d := st.byID[id]
		it := map[string]any{
			"id": d.ID, "sess": d.sessID, "ticket": d.ticket, "text": d.text, "rules": d.rules, "reason": d.reason, "tooLong": d.tooLong,
			"nonce": st.nonceLocked("d:" + d.ID), "hash": hex.EncodeToString(d.hash[:]), "exp": d.exp,
		}
		if d.touch.open() { // Mac 화면이 Touch ID 창을 요청함(긴 대기를 못 쓰는 경우의 대체 길, decide_touch.go)
			if d.touch.picked.IsZero() {
				d.touch.picked = st.now()
			}
			it["touch"] = d.touch.seq
		}
		out = append(out, it)
	}
	writeJSON(w, out)
}

// macSigMsg: 메뉴바 앱이 SecKeyCreateSignature(.ecdsaSignatureMessageX962SHA256)에 넣는 32바이트.
func macSigMsg(id, nonce, hashHex string) [32]byte {
	return sha256.Sum256([]byte("railpunch-decide-mac1\n" + id + "\n" + nonce + "\n" + hashHex))
}

func parseMacPub(b64 string) (*ecdsa.PublicKey, []byte, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, nil, errors.New("공개 키 형식이 올바르지 않습니다")
	}
	if len(raw) != 65 || raw[0] != 4 {
		return nil, nil, errors.New("P-256 비압축 공개 키(65바이트)만 받습니다")
	}
	pk, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil {
		return nil, nil, errors.New("곡선 위의 점이 아닙니다")
	}
	return pk, raw, nil
}

func macFP(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])[:16]
}

// verifyMacLocked: 지금 유효한(active) Mac 키로 서명했는가.
func (st *decideState) verifyMacLocked(msg [32]byte, sigB64 string) bool {
	if st.bad || st.f.MacKey == nil {
		return false
	}
	pk, _, err := parseMacPub(st.f.MacKey.Pub)
	if err != nil {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil || len(sig) > 80 {
		return false
	}
	h := sha256.Sum256(msg[:]) // X962SHA256: 앱은 msg를 다시 SHA-256해 서명한다
	return ecdsa.VerifyASN1(pk, h[:], sig)
}

func (s *Server) decideMac(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac에서만 할 수 있습니다", 403)
		return
	}
	var in struct{ Nonce, Sig string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	st := s.decideSt()
	id := r.PathValue("id")
	st.mu.Lock()
	d := st.byID[id]
	if d == nil {
		st.mu.Unlock()
		http.Error(w, "없거나 끝난 결정입니다", 404)
		return
	}
	if d.tooLong {
		st.mu.Unlock()
		w.WriteHeader(409)
		writeJSON(w, map[string]any{"code": "too-long", "error": "명령이 너무 길어 허용할 수 없습니다"})
		return
	}
	okSig, fails := st.macSigOKLocked("d:"+id, in.Nonce, macSigMsg(id, in.Nonce, hex.EncodeToString(d.hash[:])), in.Sig)
	if okSig {
		select {
		case d.ch <- decideResult{allow: true, via: "mac-se"}:
		default:
		}
	}
	st.mu.Unlock()
	if !okSig {
		s.macBad(d.sessID, fails)
		writeJSONStatus(w, 403, map[string]any{"code": "mac-sig-bad", "fails": fails, "error": "Touch ID 서명이 맞지 않습니다(목록을 다시 받아 새 nonce로 서명해 주세요)"})
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// decideDeny: 거부는 안전한 쪽이라 관문이 없다(Mac 화면·짝 기기). hook·unknown은 안 된다.
func (s *Server) decideDeny(w http.ResponseWriter, r *http.Request) {
	a := actorOf(r)
	if a != "mac" && !strings.HasPrefix(a, "device:") && !strings.HasPrefix(a, "access:") {
		http.Error(w, "거부할 수 없는 요청입니다", 403)
		return
	}
	if !s.decideSt().resolve(r.PathValue("id"), decideResult{via: a, why: "deny"}) {
		http.Error(w, "없거나 끝난 결정입니다", 404)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// ---------- Mac 키 등록(신청 → 효력) ----------

func (s *Server) macKeyGet(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" && !strings.HasPrefix(actorOf(r), "device:") {
		http.Error(w, "볼 수 없는 요청입니다", 403)
		return
	}
	s.applyDueReqs()
	st := s.decideSt()
	st.mu.Lock()
	defer st.mu.Unlock()
	out := map[string]any{"state": "none", "broken": st.bad}
	if st.f.MacKey != nil {
		out["state"], out["fp"], out["at"] = "active", st.f.MacKey.FP, st.f.MacKey.At
		if actorOf(r) == "mac" {
			out["nonce"] = st.nonceLocked("mackey")
		}
	}
	for _, q := range st.f.Reqs {
		if q.Kind == "mackey" {
			out["pending"] = map[string]any{"fp": q.ID, "at": q.At, "until": q.Until, "phoneOnly": q.Until.IsZero()}
		}
	}
	writeJSON(w, out)
}

func (s *Server) macKeyPost(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		http.Error(w, "이 Mac에서만 할 수 있습니다", 403)
		return
	}
	var in struct{ Pub, Nonce, OldSig string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	_, raw, err := parseMacPub(in.Pub)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	fp := macFP(raw)
	st := s.decideSt()
	st.mu.Lock()
	if st.bad {
		st.mu.Unlock()
		http.Error(w, "decide.json을 읽지 못했습니다(Mac에서 파일 확인)", 503)
		return
	}
	// 옛 키 서명으로 바꾸기: 바로 효력
	if st.f.MacKey != nil && in.OldSig != "" {
		h := sha256.Sum256(raw)
		ok, fails := st.macSigOKLocked("mackey", in.Nonce, macSigMsg("mackey", in.Nonce, hex.EncodeToString(h[:])), in.OldSig)
		if !ok {
			st.mu.Unlock()
			s.macBad("mackey", fails)
			http.Error(w, "옛 키 서명이 맞지 않습니다", 403)
			return
		}
		st.f.MacKey = &decideMacKey{Pub: in.Pub, FP: fp, At: st.now()}
		err := st.saveLocked()
		st.mu.Unlock()
		if err != nil {
			http.Error(w, "저장하지 못했습니다", 500)
			return
		}
		s.audit.log("mac", "decide.mackey", fp, "replace-signed")
		s.notifyOwner("Touch ID 키가 바뀌었습니다", "지문 "+fp)
		writeJSON(w, map[string]any{"state": "active", "fp": fp})
		return
	}
	for k, q := range st.f.Reqs {
		if q.Kind == "mackey" {
			st.mu.Unlock()
			http.Error(w, "이미 등록 신청이 있습니다(먼저 취소: "+k+")", 409)
			return
		}
	}
	q := &decideReq{Kind: "mackey", ID: fp, Pub: in.Pub, At: st.now(), By: "mac"}
	// 기다림 길은 휴대폰 관문도, 예전 Mac 키도 없을 때만(⑥ 감사 높음 1)
	if !st.phoneEverLocked(s) && !st.f.Ever && st.f.MacKey == nil {
		q.Until = q.At.Add(decideMacWait)
	}
	st.f.Reqs["mackey:"+fp] = q
	err = st.saveLocked()
	st.mu.Unlock()
	if err != nil {
		http.Error(w, "저장하지 못했습니다", 500)
		return
	}
	s.audit.log("mac", "decide.mackey-req", fp, map[bool]string{true: "phone-only", false: "wait-10m"}[q.Until.IsZero()])
	body := "지문 " + fp + " — 내가 한 일이 아니면 취소하세요"
	if !q.Until.IsZero() {
		body = "10분 뒤 효력. " + body
	}
	s.notifyOwner("Touch ID 키 등록 신청", body)
	writeJSON(w, map[string]any{"state": "pending", "fp": fp, "until": q.Until, "ref": "mackey:" + fp})
}

// macKeyCancel: 대기 중인 등록 신청을 지운다. 약하게 하는 일이 아니라 누구나(Mac·짝 기기).
func (s *Server) macKeyCancel(w http.ResponseWriter, r *http.Request) {
	a := actorOf(r)
	if a != "mac" && !strings.HasPrefix(a, "device:") {
		http.Error(w, "취소할 수 없는 요청입니다", 403)
		return
	}
	st := s.decideSt()
	st.mu.Lock()
	n := 0
	for k, q := range st.f.Reqs {
		if q.Kind == "mackey" {
			delete(st.f.Reqs, k)
			n++
		}
	}
	err := st.saveLocked()
	st.mu.Unlock()
	if err != nil {
		http.Error(w, "저장하지 못했습니다", 500)
		return
	}
	if n > 0 {
		s.audit.log(a, "decide.mackey-cancel", "", "")
	}
	writeJSON(w, map[string]any{"ok": true, "cancelled": n})
}

// applyReq: 신청 하나에 효력을 넣는다(휴대폰 통과·10분 지남). 다시 한 번 신청이 그대로인지 본다.
// still은 휴대폰 통과일 때 ③의 세대 재확인(내 잠금 안에서 부른다), 10분 기다림이면 nil.
func (s *Server) applyReq(q *decideReq, via string, still func() bool) {
	st := s.decideSt()
	key := q.Kind + ":" + q.ID
	st.mu.Lock()
	if st.f.Reqs[key] != q || still != nil && !still() {
		st.mu.Unlock()
		return
	}
	delete(st.f.Reqs, key)
	if q.Kind == "mackey" {
		st.f.MacKey = &decideMacKey{Pub: q.Pub, FP: q.ID, At: st.now()}
		st.f.Ever = true
	}
	err := st.saveLocked()
	st.mu.Unlock()
	if err != nil {
		log.Printf("결정 관문: 신청 효력을 저장하지 못함: %v", err)
		return
	}
	switch q.Kind {
	case "mackey":
		s.audit.log(via, "decide.mackey", q.ID, "active")
		s.notifyOwner("Touch ID 키 등록됨", "지문 "+q.ID)
	case "phonegate-off":
		if err := s.projects.SetPhoneGate(q.ID, false); err == nil {
			s.audit.log(via, "phonegate-off", q.ID, "")
			s.notifyOwner("휴대폰 입력 본인 확인 꺼짐", s.projects.Name(q.ID))
		}
	}
}

// applyDueReqs: 10분 기다림이 지난 신청에 효력을 넣는다(읽는 길에서 부른다).
func (s *Server) applyDueReqs() {
	st := s.decideSt()
	st.mu.Lock()
	enrolled := st.phoneEverLocked(s)
	var due []*decideReq
	for _, q := range st.f.Reqs {
		if enrolled && !q.Until.IsZero() { // 기다리는 사이 휴대폰 관문이 생겼으면 휴대폰 통과만
			q.Until = time.Time{}
			_ = st.saveLocked()
			continue
		}
		if !q.Until.IsZero() && !st.now().Before(q.Until) {
			due = append(due, q)
		}
	}
	st.mu.Unlock()
	for _, q := range due {
		s.applyReq(q, "wait-10m", nil)
	}
}

// notifyOwner: 세션과 상관없는 알림(앱 열기만).
func (s *Server) notifyOwner(title, body string) {
	m := pushMsg{Title: title, Body: body, Tag: "railpunch-decide", Kind: "device", Open: true}
	if s.push != nil {
		go s.push.Send(m)
	}
}

// phoneEverLocked: 휴대폰 관문 등록이 지금 있거나 예전에 본 적이 있는가(st.mu 안, 잠금 순서 ⑦ → g.mu).
// 본 적이 있으면 decide.json에 남겨, 등록을 지워도 10분 기다림 길이 다시 열리지 않게 한다.
func (st *decideState) phoneEverLocked(s *Server) bool {
	if st.f.PhoneEver || decideEver(s) { // ③ Ever와 OR: 주 토큰으로 짝만 지워도 10분 길이 다시 열리지 않게
		return true
	}
	if decideEnrolled(s) {
		st.f.PhoneEver = true
		_ = st.saveLocked()
		return true
	}
	// ③ gateWeakenedAt: Mac에서 관문을 지우거나 약하게 한 뒤 24시간은 기다림 길을 열지 않는다(재등록만 길)
	return time.Since(decideWeakenedAt(s)) < gateWeakenHold
}

// decideNote: 결정 카드에 한 줄을 붙인다(Wait는 새 값으로 갈아 끼운다).
func (s *Server) decideNote(d *decision, note string) {
	sess := s.get(d.sessID)
	if sess == nil {
		return
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	nw := *d.wait
	nw.Note = note
	d.wait = &nw
	if sess.Wait != nil && sess.Wait.ReqID == d.ID {
		sess.Wait = &nw
	}
}

// watchHookSettings: 60초마다 Claude 설정 파일(홈·열린 세션의 프로젝트)의 disableAllHooks를 본다(⑥ 감사 높음 3·4).
// 고치지 않고 알리기만 한다. Railpunch 세션은 --settings의 disableAllHooks:false가 앞서지만, 밖에서 연 claude와 다음 판을 위해 알린다.
func (s *Server) watchHookSettings() {
	seen := map[string]time.Time{}
	for {
		home, _ := os.UserHomeDir()
		files := []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".claude", "settings.local.json")}
		s.mu.Lock()
		for _, x := range s.sessions {
			if x.Dir != "" {
				files = append(files, filepath.Join(x.Dir, ".claude", "settings.json"), filepath.Join(x.Dir, ".claude", "settings.local.json"))
			}
		}
		s.mu.Unlock()
		for _, f := range files {
			st, err := os.Stat(f)
			if err != nil || st.Size() > 1<<20 || seen[f].Equal(st.ModTime()) {
				continue
			}
			seen[f] = st.ModTime()
			if hooksDisabledIn(f) { // 처음 볼 때와 바뀔 때마다 한 번
				s.audit.log("server", "decide.settings", f, "disableAllHooks")
				s.notifyOwner("Claude 훅이 꺼지는 설정", f+" 에 disableAllHooks:true가 있습니다. Railpunch 밖에서 연 Claude는 중대 결정 확인 없이 돕니다.")
			}
		}
		time.Sleep(60 * time.Second)
	}
}

func hooksDisabledIn(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var m struct {
		Disable bool `json:"disableAllHooks"`
	}
	return json.Unmarshal(b, &m) == nil && m.Disable
}

// decideToolLine: 결정 카드의 도구 줄. 「Bash」, 「Write · .claude/settings.json」(경로는 160자까지, 제어·방향 문자는 보이게).
func decideToolLine(tool string, input json.RawMessage) string {
	line := decideClip(safeShow(tool), 80)
	var m map[string]any
	if json.Unmarshal(input, &m) == nil {
		for _, k := range []string{"file_path", "notebook_path", "path"} {
			if p, _ := m[k].(string); p != "" {
				return line + " · " + decideClip(safeShow(p), 160)
			}
		}
	}
	return line
}

// decideEndEv: 끝난 결정 하나(why: allowed | denied | expired | gone | too-long, via: 답한 쪽).
type decideEndEv struct {
	ver          int64
	id, why, via string
	at           time.Time
}

// DecideEndOut: 세션 JSON의 마지막 결정(끝난 뒤 decideEndShow 동안). why: allowed | denied | expired | gone | too-long | elsewhere.
type DecideEndOut struct {
	ID  string    `json:"id"`
	Why string    `json:"why"`
	At  time.Time `json:"at"`
	via string
}

const decideEndShow = time.Minute

// decideWhyFor: 허용·거부를 다른 쪽(다른 기기·Mac)이 했으면 elsewhere.
func decideWhyFor(why, via, viewer string) string {
	norm := func(a string) string { return strings.TrimSuffix(a, "-se") }
	if (why == "allowed" || why == "denied") && norm(via) != norm(viewer) {
		return "elsewhere"
	}
	return why
}

// decideEndOutLocked: snapshot용(잠금 안).
func (s *Session) decideEndOutLocked() *DecideEndOut {
	e := s.decideEnd
	if e.ver == 0 || time.Since(e.at) > decideEndShow {
		return nil
	}
	return &DecideEndOut{ID: e.id, Why: e.why, At: e.at, via: e.via}
}

// decideEndVer: 지금 끝 알림 번호. 출력 고리는 붙을 때 이것부터 센다(예전 것을 다시 보내지 않게).
func (s *Session) decideEndVer() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.decideEnd.ver
}

// decideEndFor: sent 뒤에 끝난 결정이 있으면 viewer(actor)에게 보낼 {decide:"end", id, why}.
// 거부·허용을 다른 기기(또는 Mac)가 했으면 why는 elsewhere.
func (s *Session) decideEndFor(viewer string, sent int64) (map[string]any, int64) {
	s.mu.Lock()
	e := s.decideEnd
	s.mu.Unlock()
	if e.ver == sent || e.ver == 0 {
		return nil, e.ver
	}
	return map[string]any{"decide": "end", "id": e.id, "why": decideWhyFor(e.why, e.via, viewer)}, e.ver
}

// markHookLocked: 훅 하나가 왔다(잠금 안). Codex 턴 끝(notify)이 왔는데 이 서버가 그 세션 훅을 종류 불문 한 번도 못 받았으면
// 「훅을 믿지 않음」(nohook)으로 본다(⑥ 보통·개발총괄 결정). 첫 메시지는 이미 들어갔고, 그 뒤 자동 전달에서 뺀다.
// 이 서버가 켜지기 전에 연 세션은 받은 훅을 모르므로 보지 않는다. 훅이 나중에 오면 다시 「확인 안 됨」으로.
func (s *Session) markHookLocked(notify bool) {
	if !notify {
		s.hookAny = true
		if s.GateState == "nohook" {
			s.GateState, s.decideConfiguredHere = "", false
		}
		return
	}
	if s.Agent == "codex" && !s.hookAny && !s.decideGot && s.GateState == "" && !s.CreatedAt.Before(decideBoot) {
		s.GateState, s.decideConfiguredHere = "nohook", false
	}
}

// launchHasDecideHook는 서버가 이 실행에 넘길 결정 훅 설정을 확인한다.
func launchHasDecideHook(agent string, args []string) bool {
	switch agent {
	case "claude":
		var settings string
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--settings" {
				settings = args[i+1]
			}
		}
		var config struct {
			DisableAllHooks bool
			Hooks           struct {
				PreToolUse []struct {
					Matcher string
					Hooks   []struct {
						Type, Command string
					}
				}
			}
		}
		if json.Unmarshal([]byte(settings), &config) != nil || config.DisableAllHooks {
			return false
		}
		for _, matcher := range config.Hooks.PreToolUse {
			for _, hook := range matcher.Hooks {
				if matcher.Matcher == "" && hook.Type == "command" && hook.Command == preToolHookCmd {
					return true
				}
			}
		}
	case "codex":
		var config string
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-c" && strings.HasPrefix(args[i+1], "hooks.PreToolUse=") {
				config = args[i+1]
			}
		}
		return config == codexDecideConfig()
	}
	return false
}

// gateAutoOK는 스냅샷 또는 세션 잠금 안에서 확인한다.
func (s *Session) gateAutoOK() bool {
	return s.GateState == "ok" || (s.GateState == "" && s.decideConfiguredHere)
}

// clipBytes: 앞 n바이트(글자 중간에서 자르지 않음).
func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

const decideMore = " (전체는 화면에서)"

// decideReason: 메뉴바 Touch ID 사유 글의 명령 칸(번호·규칙은 메뉴바가 앞에 붙인다, 검토).
// 셸은 명령 한 줄, 그 밖은 「<도구> · <경로/수신자>」(개발총괄 결정). 160자, 내용이 빠졌거나 잘렸으면 끝에 「(전체는 화면에서)」.
func decideReason(tool string, input json.RawMessage) string {
	what, cut := decideBody(tool, input), false
	if !isShellTool(tool) {
		what, cut = tool, true
		if t := decideTarget(input); t != "" {
			what += " · " + t
		}
	}
	full := safeShow(what)
	room := 160
	if cut {
		room -= utf8.RuneCountInString(decideMore)
	}
	if utf8.RuneCountInString(full) > room {
		full, cut = string([]rune(full)[:160-utf8.RuneCountInString(decideMore)]), true
	}
	if cut {
		full += decideMore
	}
	return full
}
