package main

// 모델 선택 M1(1.1.0, 설계 문서). 요청 창 「알아서/빠르게/보통/꼼꼼하게」를 실행 인자로 바꾼다.
//   - tier: fast | normal | thorough(요청의 auto는 디스패처가 정하고 저장하지 않는다).
//   - 매핑(defaultTiers, 설정 dispatch.json tiers로 칸별로 바꿈): Claude --model 별칭·--effort, Codex -m·-c model_reasoning_effort.
//     Codex는 모델 이름이 자주 바뀌어 기본으로 -m을 넣지 않는다. 설정 파일은 고치지 않고 실행 인자로만 넣는다.
//   - 거절: Claude는 첫 턴 StopFailure error model_not_found(12/8 실측, 404 not_found_error,
//     "There's an issue with the selected model (X). It may not exist or you may not have access to it.").
//     → 세션에 「/model default」를 넣고 첫 지시문을 다시 보낸다. Codex는 화면 문구로 알아보고(인자 없이 모델을 바꾸는 명령이 없음)
//     알리기만 한다. 둘 다 (에이전트, 모델)을 24시간 기억해 그동안 새 세션은 처음부터 그 모델 없이 연다.
//   - fellBack.code: rejected(이 세션에서 거절됨) | remembered(최근 거절을 기억해 처음부터 기본 모델로 엶).

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type tierSpec struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

var tierNames = []string{"fast", "normal", "thorough"}

var defaultTiers = map[string]map[string]tierSpec{
	"claude": {"fast": {Model: "sonnet", Effort: "low"}, "normal": {}, "thorough": {Model: "opus", Effort: "high"}},
	"codex":  {"fast": {Effort: "low"}, "normal": {}, "thorough": {Effort: "high"}},
}

var (
	modelNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-\[\]]{0,63}$`) // 「-」로 시작 못 함(인자 끼워 넣기)
	// Codex 오류 줄(■ unexpected status 400 …: The 'x' model is not supported …). 첫 몇 분, 고른 모델·강도가 있을 때만 본다.
	// 강도 거절 실측(12/8, codex 0.174): 400 invalid_request_error, 메시지 줄
	//   "[ReasoningEffortParam] [reasoning.effort] [invalid_enum_value] Invalid value: 'turbo'. Supported values are: …"
	// 그 줄에는 error·status 낱말이 없어 [reasoning.effort] 표지로 잡는다. 모델이 받지 않는 값(gpt-6.2-sol에 minimal)은 다른 모양:
	//   "message":"Unsupported value: 'minimal' is not supported with the 'gpt-6.2-sol' model. …","param":"reasoning.effort"
	// 옛 모양(… reasoning effort … not supported)도 둔다. 강도 쪽을 먼저 본다
	codexEffortRejectRe = regexp.MustCompile(`(?i)\[reasoning\.effort\][^\n]{0,80}(invalid|unsupported|not supported)|unsupported value[^\n]{0,400}"param"\s*:\s*"reasoning\.effort"|(unexpected status|error|400)[^\n]{0,200}(reasoning[._ ]?effort|reasoning_effort)[^\n]{0,160}(not supported|unsupported|invalid|not allowed)`)
	codexModelRejectRe  = regexp.MustCompile(`(?i)(unexpected status|error|40[04])[^\n]{0,200}(model[^\n]{0,120}(not supported|does not exist|not found|no access|unavailable)|model_not_found)` +
		// ChatGPT 계정 거절(12/12 0.177.3 실기): 「⚠ Your ChatGPT model list doesn't include `x`」, 「■ The 'x' model is not supported when using Codex with a ChatGPT account.」
		`|your\s+chatgpt\s+model\s+list\s+doesn.?t\s+include|the\s+'[^'\n]{1,80}'\s+model\s+is\s+not\s+supported\s+when\s+using\s+codex`)
)

const (
	rejectFor         = 24 * time.Hour
	codexRejectWindow = 5 * time.Minute
)

var ( // 시험은 줄인다
	modelSwitchSettle  = 1500 * time.Millisecond
	modelRejectPreWait = 800 * time.Millisecond
)

func validTier(t string) bool {
	for _, n := range tierNames {
		if t == n {
			return true
		}
	}
	return false
}

// ModelSel: 세션 상태의 model 칸. 고른 것이 없으면(옛 화면·셸) 세션에 칸이 없다.
type ModelSel struct {
	Tier     string         `json:"tier,omitempty"`
	TierBy   string         `json:"tierBy,omitempty"` // user | project | auto(화면이 보낸 값, 툴팁용)
	By       string         `json:"by,omitempty"`     // user(고급에서 모델·강도를 직접 고름) | tier(세 칸 매핑)
	Model    string         `json:"model,omitempty"`  // 실제로 넣은 --model/-m(거절 뒤엔 비고 fellBack.from에 남음)
	Effort   string         `json:"effort,omitempty"` // 실제로 넣은 강도
	Name     string         `json:"name,omitempty"`   // 모델 화면 이름(모델 목록에서, 세션을 열 때)
	Short    string         `json:"short,omitempty"`  // 배지용 짧은 이름
	FellBack *modelFallback `json:"fellBack,omitempty"`
}

type modelFallback struct {
	Code string    `json:"code"` // rejected | remembered(모델) | effort-rejected | effort-remembered(강도)
	From string    `json:"from"` // 원래 모델(모델 거절) 또는 강도(강도 거절)
	At   time.Time `json:"at"`
}

func (m *ModelSel) clone() *ModelSel {
	if m == nil {
		return nil
	}
	c := *m
	if m.FellBack != nil {
		f := *m.FellBack
		c.FellBack = &f
	}
	return &c
}

// args: 실행 인자(runInShell 뒤에 붙인다. "$@"로 그대로 넘어간다).
func (m *ModelSel) args(agent string) []string {
	if m == nil {
		return nil
	}
	var a []string
	switch agent {
	case "claude":
		if m.Model != "" {
			a = append(a, "--model", m.Model)
		}
		if m.Effort != "" {
			a = append(a, "--effort", m.Effort)
		}
	case "codex":
		if m.Model != "" {
			a = append(a, "-m", m.Model)
		}
		if m.Effort != "" {
			a = append(a, "-c", fmt.Sprintf("model_reasoning_effort=%q", m.Effort))
		}
	}
	return a
}

// checkModelEffort: 모양 검사 + 모델 목록에 그 모델의 강도 목록이 있으면 그 안인지(모르는 모델·강도는 받아 주고 CLI 거절을 기억).
func checkModelEffort(agent, model, effort string, cat modelCatalog) error {
	if model != "" && !modelNameRe.MatchString(model) {
		return fmt.Errorf("모델 이름이 올바르지 않습니다")
	}
	if effort == "" {
		return nil
	}
	if !effortNameRe.MatchString(effort) {
		return fmt.Errorf("추론 강도 이름이 올바르지 않습니다")
	}
	if effs := cat.effortsFor(agent, model); effs != nil && !hasStr(effs, effort) {
		who := model
		if who == "" {
			who = agentName[agent] + " 기본 모델"
		}
		return fmt.Errorf("%s의 추론 강도는 %s 중 하나입니다", who, strings.Join(effs, ", "))
	}
	return nil
}

func hasStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// resolveModel: 세션 만들기 요청의 tier·model·effort를 실제 값으로. 에이전트 세션이 아니거나 아무것도 안 골랐으면 nil.
func resolveModel(agent, tier, tierBy, model, effort string, tiers map[string]map[string]tierSpec, cat modelCatalog, now time.Time) (*ModelSel, error) {
	if agent != "claude" && agent != "codex" {
		return nil, nil
	}
	if tier != "" && !validTier(tier) {
		return nil, fmt.Errorf("tier는 fast, normal, thorough 중 하나입니다")
	}
	if tierBy != "" && tierBy != "user" && tierBy != "project" && tierBy != "auto" {
		tierBy = ""
	}
	if err := checkModelEffort(agent, model, effort, cat); err != nil { // 고급에서 직접 고른 값은 엄격히(400)
		return nil, err
	}
	if tier == "" && model == "" && effort == "" {
		return nil, nil
	}
	by := "tier"
	if model != "" || effort != "" {
		by = "user"
	}
	spec := tiers[agent][tier]
	if model == "" {
		model = spec.Model
	}
	if effort == "" {
		effort = spec.Effort
		if effort != "" && checkModelEffort(agent, model, effort, cat) != nil {
			effort = "" // 매핑의 강도를 이 모델이 받지 않으면 강도 없이(모델 기본)
		}
	}
	sel := &ModelSel{Tier: tier, By: by, Model: model, Effort: effort}
	if tier != "" {
		sel.TierBy = tierBy
	}
	if model != "" && isRejected(agent, model, "", now) {
		sel.Model, sel.FellBack = "", &modelFallback{Code: "remembered", From: model, At: now}
	} else if effort != "" && isRejected(agent, model, effort, now) {
		sel.Effort, sel.FellBack = "", &modelFallback{Code: "effort-remembered", From: effort, At: now}
	}
	if m := cat.find(agent, sel.Model); m != nil {
		sel.Name, sel.Short = m.Name, m.Short
	}
	return sel, nil
}

// tiers: 기본 매핑에 설정(dispatch.json tiers)을 칸별로 덮는다.
func (p dispatchPrefs) tiers() map[string]map[string]tierSpec {
	out := map[string]map[string]tierSpec{}
	for ag, m := range defaultTiers {
		out[ag] = map[string]tierSpec{}
		for t, sp := range m {
			if o, ok := p.Tiers[ag][t]; ok && o != nil {
				sp = *o
			}
			out[ag][t] = sp
		}
	}
	return out
}

// mergeTiersPatch: PATCH tiers 검사·합치기. null은 그 칸을 Railpunch 기본 매핑으로 되돌리고(「처음 값으로」),
// 빈 객체 {}는 「인자 없음」(모델·강도 모두 사용자 CLI 기본)으로 저장한다(12/8 검토과 맞춤).
func mergeTiersPatch(cur, patch map[string]map[string]*tierSpec, cat modelCatalog) (map[string]map[string]*tierSpec, error) {
	out := map[string]map[string]*tierSpec{}
	for ag, m := range cur {
		out[ag] = map[string]*tierSpec{}
		for t, sp := range m {
			out[ag][t] = sp
		}
	}
	for ag, m := range patch {
		if ag != "claude" && ag != "codex" {
			return nil, fmt.Errorf("tiers의 에이전트는 claude, codex 중 하나입니다")
		}
		if out[ag] == nil {
			out[ag] = map[string]*tierSpec{}
		}
		for t, sp := range m {
			if !validTier(t) {
				return nil, fmt.Errorf("tier는 fast, normal, thorough 중 하나입니다")
			}
			if sp == nil {
				delete(out[ag], t)
				continue
			}
			if err := checkModelEffort(ag, sp.Model, sp.Effort, cat); err != nil {
				return nil, err
			}
			c := *sp
			out[ag][t] = &c
		}
		if len(out[ag]) == 0 {
			delete(out, ag)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// 거절 기억(메모리만, 서버를 다시 켜면 비워짐)
var rejectedModels struct {
	sync.Mutex
	m map[[3]string]time.Time // (에이전트, 모델, 강도) → 기억 끝. 강도가 비면 모델 거절, 있으면 그 모델의 그 강도 거절
}

func noteRejected(agent, model, effort string, now time.Time) {
	rejectedModels.Lock()
	defer rejectedModels.Unlock()
	if rejectedModels.m == nil {
		rejectedModels.m = map[[3]string]time.Time{}
	}
	rejectedModels.m[[3]string{agent, model, effort}] = now.Add(rejectFor)
}

func isRejected(agent, model, effort string, now time.Time) bool {
	rejectedModels.Lock()
	defer rejectedModels.Unlock()
	until, ok := rejectedModels.m[[3]string{agent, model, effort}]
	return ok && now.Before(until)
}

type rejectedItem struct {
	Agent  string    `json:"agent"`
	Model  string    `json:"model"`            // 비면 기본 모델(강도 거절일 때)
	Effort string    `json:"effort,omitempty"` // 있으면 강도 거절
	Until  time.Time `json:"until"`
}

func rejectedList(now time.Time) []rejectedItem {
	rejectedModels.Lock()
	defer rejectedModels.Unlock()
	out := []rejectedItem{}
	for k, until := range rejectedModels.m {
		if now.Before(until) {
			out = append(out, rejectedItem{k[0], k[1], k[2], until.Local().Truncate(time.Second)})
		} else {
			delete(rejectedModels.m, k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Agent+out[i].Model+out[i].Effort < out[j].Agent+out[j].Model+out[j].Effort
	})
	return out
}

// modelRejected: 고른 모델이 거절됐다. 한 세션에 한 번만. Claude는 기본 모델로 바꿔 첫 지시문을 다시 보낸다.
func (s *Server) modelRejected(sess *Session, now time.Time) {
	sess.mu.Lock()
	sel := sess.Model
	if sel == nil || sel.Model == "" || sel.FellBack != nil {
		sess.mu.Unlock()
		return
	}
	from := sel.Model
	n := sel.clone()
	n.Model, n.Name, n.Short, n.FellBack = "", "", "", &modelFallback{Code: "rejected", From: from, At: now}
	sess.Model = n
	prompt, agent, initPending := sess.Prompt, sess.Agent, sess.initPending
	sess.mu.Unlock()
	noteRejected(agent, from, "", now)
	log.Printf("모델 거절 %s (%s %s) → 기본 모델로", sess.ID, agent, from)
	if agent == "claude" {
		s.switchToDefaultModel(sess, prompt, initPending)
		s.notify(sess, "기본 모델로 바꿈", fmt.Sprintf("%s 모델을 쓸 수 없어 기본 모델로 다시 보냈습니다", from))
		return
	}
	s.notify(sess, "기본 모델로 다시 열어 주세요", fmt.Sprintf("Codex가 %s 모델을 받지 않았습니다. 이 세션을 닫고 같은 요청을 다시 보내면 기본 모델로 엽니다", from))
}

// onReject: Codex 화면에서 거절 문구를 봤을 때(session.go pump).
func (s *Server) onReject(sess *Session, kind string) {
	if kind == "effort" {
		s.effortRejected(sess, time.Now())
		return
	}
	s.modelRejected(sess, time.Now())
}

// effortRejected: Codex가 고른 강도를 받지 않았다. 세션 안에서 바꿀 명령이 없어 알리고, (에이전트, 모델, 강도)를 기억한다.
// Claude는 모르는 강도를 낮춰 돌리므로 오지 않는다.
func (s *Server) effortRejected(sess *Session, now time.Time) {
	sess.mu.Lock()
	sel := sess.Model
	if sel == nil || sel.Effort == "" || sel.FellBack != nil {
		sess.mu.Unlock()
		return
	}
	from, model := sel.Effort, sel.Model
	n := sel.clone()
	n.Effort, n.FellBack = "", &modelFallback{Code: "effort-rejected", From: from, At: now}
	sess.Model = n
	agent := sess.Agent
	sess.mu.Unlock()
	noteRejected(agent, model, from, now)
	log.Printf("추론 강도 거절 %s (%s %s %s) → 기본 강도로", sess.ID, agent, model, from)
	s.notify(sess, "기본 강도로 다시 열어 주세요", fmt.Sprintf("Codex가 추론 강도 %s 값을 받지 않았습니다. 이 세션을 닫고 같은 요청을 다시 보내면 기본 강도로 엽니다", from))
}

// switchToDefaultModel: 「/model default」 뒤 첫 지시문을 다시 붙여 넣는다(첫 지시문을 이미 넣은 뒤일 때만).
var switchToDefaultModelHook func(sess *Session) // 시험용

func (s *Server) switchToDefaultModel(sess *Session, prompt string, initPending bool) {
	time.Sleep(modelRejectPreWait) // StopFailure 뒤 입력창이 돌아오기를 잠깐 기다린다
	sess.inMu.Lock()
	defer sess.inMu.Unlock()
	_ = sess.write([]byte("/model default"))
	time.Sleep(80 * time.Millisecond)
	_ = sess.write([]byte("\r"))
	if p := strings.TrimSpace(prompt); p != "" && !initPending {
		time.Sleep(modelSwitchSettle)
		_ = sess.write([]byte("\x1b[200~" + cleanPaste(cleanInitPrompt(p)) + "\x1b[201~"))
		time.Sleep(80 * time.Millisecond)
		_ = sess.write([]byte("\r"))
		sess.setState("working")
	}
	if switchToDefaultModelHook != nil {
		switchToDefaultModelHook(sess)
	}
}

// codexRejectCheck: pump가 sess.mu를 잡은 채 부른다. 거절 문구를 처음 보면 "effort" 또는 "model"
// (부르는 쪽이 잠금 밖에서 effortRejected·modelRejected). 강도 문구를 먼저 본다(강도 오류에도 model 낱말이 섞일 수 있음).
func (sess *Session) codexRejectCheck(chunk []byte, now time.Time) string {
	m := sess.Model
	if sess.Agent != "codex" || m == nil || (m.Model == "" && m.Effort == "") || m.FellBack != nil || sess.rejectSeen {
		return ""
	}
	if now.Sub(sess.CreatedAt) > codexRejectWindow {
		return ""
	}
	text := csiRe.ReplaceAll(chunk, nil)
	kind := ""
	switch {
	case m.Effort != "" && codexEffortRejectRe.Match(text):
		kind = "effort"
	case m.Model != "" && codexModelRejectRe.Match(text):
		kind = "model"
	default:
		return ""
	}
	sess.rejectSeen = true
	return kind
}

// POST /api/projects/{id}/tier {"tier":"auto|fast|normal|thorough"}: 프로젝트 기본 tier(auto는 지움).
func (s *Server) setProjectTier(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" && !strings.HasPrefix(actorOf(r), "device:") {
		http.Error(w, "짝 맺은 기기나 이 Mac에서만 바꿀 수 있습니다", 403)
		return
	}
	var in struct{ Tier string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if in.Tier == "auto" {
		in.Tier = ""
	}
	if in.Tier != "" && !validTier(in.Tier) {
		http.Error(w, "tier는 auto, fast, normal, thorough 중 하나입니다", 400)
		return
	}
	if err := s.projects.SetTier(r.PathValue("id"), in.Tier); err != nil {
		http.Error(w, err.Error(), 404)
		return
	}
	out := in.Tier
	if out == "" {
		out = "auto"
	}
	s.audit.log(actorOf(r), "project-tier", r.PathValue("id"), out)
	writeJSON(w, map[string]any{"ok": true, "tier": out})
}

// 디스패처 tier 고르기(dispatch.go)
const dispatchTierRules = `
일의 크기 고르기(tier·tierWhy):
- fast: 한 줄 고침, 짧은 질문, 이름·문구 바꾸기처럼 작고 분명한 일.
- thorough: 여러 파일에 걸친 변경, 설계, 원인을 찾아야 하는 버그, 보안·결제·데이터 이전처럼 틀리면 비싼 일.
- normal: 그 밖의 일. 애매하면 normal.
- tierWhy: 그 크기로 본 이유 한 구절(한국어, 30자 안쪽).`

type tierReason struct {
	Code string `json:"code"` // user | project | model | default
}

// pickTier: 할 일 하나의 tier(서버 뒤거르기). 요청 tier가 비면(옛 화면) 정하지 않는다.
// 우선순위: 요청 tier(auto 아님) > 프로젝트 기본값 > 디스패처 판단 > normal.
func pickTier(req, got, why, projTier string) (tier, by, reason string, rs *tierReason) {
	switch {
	case req == "":
		return "", "", "", nil
	case validTier(req):
		return req, "user", "", &tierReason{Code: "user"}
	case req != "auto":
		return "", "", "", nil
	case validTier(projTier):
		return projTier, "project", "프로젝트 기본값", &tierReason{Code: "project"}
	case validTier(got):
		return got, "auto", clip(why, 40), &tierReason{Code: "model"}
	}
	return "normal", "auto", "", &tierReason{Code: "default"}
}

// 고급·프로젝트·사용자 설정을 고르지 않은 자동 배정에서만 쓴다.
func autoModel(cat modelCatalog, agent, tier string) string {
	if agent == "claude" {
		id := "sonnet"
		if tier == "thorough" {
			id = "opus"
		}
		if cat.find(agent, id) != nil {
			return id
		}
		return ""
	}
	if agent != "codex" || cat[agent] == nil {
		return ""
	}
	family := "-sol"
	if tier == "thorough" {
		family = "-astra"
	}
	for _, m := range cat[agent].Models {
		if strings.HasSuffix(m.ID, family) && strings.HasPrefix(m.ID, "gpt-") {
			return m.ID
		}
	}
	return ""
}
