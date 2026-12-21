package main

// 모델 목록(1.1.0 「고급」 칸, 설계 문서). 사용자 결정 12/8: 「새 모델은 우리가 업데이트로 제공」.
//   - 주 출처: 우리 목록 https://railpun.ch/models.json. 원본은 저장소 server/models_default.json 하나다.
//     서버가 내장하고(마지막 기본값), site 빌드가 dist/models.json으로 복사해 낸다.
//     새 모델은 이 파일을 고쳐 site를 배포하면 새 앱 판 없이 모든 사용자에게 간다.
//   - 배포판은 하루 한 번 받아 <state>/models-remote.json에 둔다. 받을 때 Mac id·계정 정보는 붙이지 않는다.
//     받은 목록은 모델 id 정규식·강도 모양 검사를 통과한 항목만 쓰고 나머지는 버리고 로그만 남긴다.
//     파일 전체가 깨졌으면 마지막 캐시, 그것도 없으면 내장본. 개발판은 받지 않고 내장본(또는 남은 캐시).
//   - 받은 목록이 앱 판보다 늦을 수 있다(예: 내장본에는 새 모델이 있는데 받은 캐시는 아직 옛 목록, 12/12 1.3.0 실기 c2 GPT-6.3 Astra).
//     그래서 내장본에만 있는 모델은 받은 목록에 합친다(mergeBuiltin). 받은 목록의 순서·강도·기본값은 그대로 두고,
//     내장본에서 바로 뒤에 오는 모델 앞에 끼운다. 받은 목록에서 모델을 빼려면 지우지 말고 hidden:true로 남긴다(그것을 존중한다).
//   - Codex 계정 캐시 ~/.codex/models_cache.json(CODEX_HOME)은 「그 계정에 보이는 모델」로 거르는 데만 쓴다(있을 때만).
//     우리가 실제로 돌려 확인한 모델은 verified:true로 표시해 캐시에 없어도 거르지 않는다(계정 캐시가 늦게 갱신됨).
//     계정에서 거절되면 Codex 오류가 세션 화면에 그대로 보이고 거절을 기억한다(model.go codexModelRejectRe의 ChatGPT 계정 문구).
//   - 사용자 CLI 설정의 기본 모델(~/.codex/config.toml model, ~/.claude/settings.json model)은 목록에 없으면 더한다.
//   - 고급 사용자용 <state>/models.json: {"models":[{agent,id,name?,short?,efforts?}], "hide":["codex:gpt-x"]}.
// 읽는 파일은 모두 비밀이 아니다(auth.json·토큰은 열지 않고, 계정 캐시에서는 모델 id만 읽는다).

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed models_default.json
var builtinModels []byte

// 받는 주소는 고정(시험만 바꿔 끼운다)
var (
	modelsURL   = "https://railpun.ch/models.json"
	modelsEvery = 24 * time.Hour
	modelsFirst = 30 * time.Second // 서버를 켠 뒤 첫 받기까지
)

type listModel struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Short         string   `json:"short"`
	Efforts       []string `json:"efforts"`
	DefaultEffort string   `json:"defaultEffort"`
	Hidden        bool     `json:"hidden"`
	Verified      bool     `json:"verified"` // 우리가 그 CLI 판에서 돌려 확인함: Codex 계정 캐시에 없어도 거르지 않는다
}

type modelList struct {
	Version int    `json:"version"`
	Updated string `json:"updated"`
	Agents  map[string]struct {
		Efforts []string    `json:"efforts"`
		Models  []listModel `json:"models"`
	} `json:"agents"`
}

var effortNameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,15}$`)

// parseModelList: 모양 검사. 파일이 깨졌거나 version이 없으면 오류. 항목은 검사를 통과한 것만 남기고 버린 것을 돌려준다.
func parseModelList(b []byte) (*modelList, []string, error) {
	var l modelList
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, nil, fmt.Errorf("모델 목록을 읽지 못했습니다: %v", err)
	}
	if l.Version < 1 || len(l.Agents) == 0 {
		return nil, nil, fmt.Errorf("모델 목록 모양이 아닙니다(version·agents)")
	}
	var dropped []string
	for ag, a := range l.Agents {
		if ag != "claude" && ag != "codex" {
			delete(l.Agents, ag)
			continue
		}
		a.Efforts = goodEfforts(a.Efforts, &dropped, ag)
		keep := a.Models[:0]
		seen := map[string]bool{}
		for _, m := range a.Models {
			if !modelNameRe.MatchString(m.ID) || seen[m.ID] {
				dropped = append(dropped, ag+":"+clip(m.ID, 70))
				continue
			}
			seen[m.ID] = true
			m.Efforts = goodEfforts(m.Efforts, &dropped, ag+":"+m.ID)
			if m.DefaultEffort != "" && !effortNameRe.MatchString(m.DefaultEffort) {
				dropped = append(dropped, ag+":"+m.ID+" defaultEffort")
				m.DefaultEffort = ""
			}
			m.Name, m.Short = clip(m.Name, 40), clip(m.Short, 14)
			keep = append(keep, m)
		}
		a.Models = keep
		l.Agents[ag] = a
	}
	return &l, dropped, nil
}

func goodEfforts(in []string, dropped *[]string, where string) []string {
	var out []string
	for _, e := range in {
		if effortNameRe.MatchString(e) && !hasStr(out, e) {
			out = append(out, e)
		} else {
			*dropped = append(*dropped, where+" effort "+clip(e, 20))
		}
	}
	return out
}

// currentList: 받은 캐시(검사 통과, 내장본에만 있는 모델을 합침) → 내장본. from: remote | builtin.
func (s *Server) currentList() (*modelList, string, time.Time) {
	bl, _, berr := parseModelList(builtinModels)
	if berr != nil { // 시험(TestBuiltinModels)이 막는다
		log.Printf("내장 모델 목록이 깨졌습니다: %v", berr)
		bl = nil
	}
	p := filepath.Join(s.state, "models-remote.json")
	if b, err := os.ReadFile(p); err == nil {
		if l, _, err := parseModelList(b); err == nil {
			fi, _ := os.Stat(p)
			mergeBuiltin(l, bl)
			return l, "remote", fi.ModTime()
		}
	}
	if bl == nil {
		return &modelList{Version: 1}, "builtin", time.Time{}
	}
	return bl, "builtin", time.Time{}
}

// mergeBuiltin: 내장본에만 있는 모델을 받은 목록에 끼운다. 받은 목록에 있는 모델(hidden 포함)은 받은 것 그대로 둔다.
// 자리는 내장본에서 그 모델 뒤에 오는 첫 「받은 목록에도 있는」 모델 앞(없으면 끝). 받은 목록에 그 에이전트가 없으면 내장본 것을 쓴다.
func mergeBuiltin(remote, builtin *modelList) {
	if remote == nil || builtin == nil {
		return
	}
	if remote.Agents == nil {
		remote.Agents = map[string]struct {
			Efforts []string    `json:"efforts"`
			Models  []listModel `json:"models"`
		}{}
	}
	for ag, ba := range builtin.Agents {
		ra, ok := remote.Agents[ag]
		if !ok {
			remote.Agents[ag] = ba
			continue
		}
		have := map[string]bool{}
		for _, m := range ra.Models {
			have[m.ID] = true
		}
		for i, m := range ba.Models {
			if have[m.ID] {
				continue
			}
			at := len(ra.Models)
			for _, next := range ba.Models[i+1:] {
				if !have[next.ID] {
					continue
				}
				for k, rm := range ra.Models {
					if rm.ID == next.ID {
						at = k
						break
					}
				}
				break
			}
			ra.Models = append(ra.Models[:at], append([]listModel{m}, ra.Models[at:]...)...)
			have[m.ID] = true
		}
		remote.Agents[ag] = ra
	}
}

// fetchModels: railpun.ch/models.json을 받아 검사 뒤 캐시에 쓴다. 식별 정보(Mac id·계정)는 붙이지 않는다.
func (s *Server) fetchModels() error {
	req, _ := http.NewRequest("GET", modelsURL, nil)
	req.Header.Set("User-Agent", "Railpunch")
	c := &http.Client{Timeout: 15 * time.Second}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("모델 목록 응답 %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err != nil {
		return err
	}
	l, dropped, err := parseModelList(b)
	if err != nil {
		return err // 마지막 캐시를 그대로 둔다
	}
	if len(dropped) > 0 {
		log.Printf("받은 모델 목록에서 검사를 통과하지 못한 항목 %d개를 버림: %s", len(dropped), clip(strings.Join(dropped, ", "), 300))
	}
	if err := writeFileAtomic(filepath.Join(s.state, "models-remote.json"), b, 0o600); err != nil {
		return err
	}
	log.Printf("모델 목록 받음(판 %d, %s)", l.Version, clip(l.Updated, 20))
	return nil
}

// modelsLoop: 배포판만. 켠 뒤 30초, 그 뒤 하루 한 번.
func (s *Server) modelsLoop() {
	if s.edition != "release" {
		return // 개발판은 내장본(위키 결정)
	}
	time.Sleep(modelsFirst)
	for {
		if err := s.fetchModels(); err != nil {
			log.Printf("모델 목록을 받지 못함(마지막 것을 씀): %v", err)
		}
		time.Sleep(modelsEvery)
	}
}

type modelInfo struct {
	ID      string   `json:"id"`    // 실행 인자 값(--model / -m)
	Name    string   `json:"name"`  // 화면 이름
	Short   string   `json:"short"` // 배지용 짧은 이름
	Efforts []string `json:"efforts"`
	Default string   `json:"defaultEffort,omitempty"`
	Source  string   `json:"source"` // list(우리 목록) | cli-config(사용자 CLI 기본 모델) | settings(고급 사용자 models.json)
}

type agentModels struct {
	Installed bool                `json:"installed"`
	Models    []modelInfo         `json:"models"`
	Efforts   []string            `json:"efforts"` // 에이전트 기본 강도 목록(모델별 목록이 없는 모델은 이것)
	Tiers     map[string]tierSpec `json:"tiers"`   // 세 칸 매핑(설정 반영)
}

type modelCatalog map[string]*agentModels

type listInfo struct {
	Version   int       `json:"version"`
	Updated   string    `json:"updated"`
	From      string    `json:"from"` // remote(받은 것) | builtin(앱에 든 것)
	FetchedAt time.Time `json:"fetchedAt,omitzero"`
}

func codexHome() string {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".codex")
}

func claudeHome() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude")
}

// codexVisible: 계정 캐시의 모델 id(가림·보임 모두). 파일이 없거나 깨졌으면 nil(거르지 않음).
func codexVisible() map[string]bool {
	var cc struct {
		Models []struct {
			Slug string `json:"slug"`
		} `json:"models"`
	}
	b, err := os.ReadFile(filepath.Join(codexHome(), "models_cache.json"))
	if err != nil || json.Unmarshal(b, &cc) != nil || len(cc.Models) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, m := range cc.Models {
		out[m.Slug] = true
	}
	return out
}

type modelsFile struct {
	Models []struct {
		Agent   string   `json:"agent"`
		ID      string   `json:"id"`
		Name    string   `json:"name"`
		Short   string   `json:"short"`
		Efforts []string `json:"efforts"`
	} `json:"models"`
	Hide []string `json:"hide"` // "agent:id"
}

// loadModelCatalog: 우리 목록(받은 것·내장) → Codex 계정 캐시로 거름 → 사용자 CLI 기본 모델 → 고급 사용자 설정.
func (s *Server) loadModelCatalog() modelCatalog {
	cat, _ := s.loadModelCatalogInfo()
	return cat
}

func (s *Server) loadModelCatalogInfo() (modelCatalog, listInfo) {
	list, from, at := s.currentList()
	info := listInfo{Version: list.Version, Updated: list.Updated, From: from, FetchedAt: at}
	tiers := s.loadDispatchPrefs().tiers()
	visible := codexVisible()
	cat := modelCatalog{}
	for _, ag := range []string{"claude", "codex"} {
		a := list.Agents[ag]
		am := &agentModels{Installed: hasCLI(ag), Tiers: tiers[ag], Efforts: a.Efforts, Models: []modelInfo{}}
		if len(am.Efforts) == 0 {
			am.Efforts = []string{"low", "medium", "high"}
		}
		for _, m := range a.Models {
			if m.Hidden || (ag == "codex" && visible != nil && !visible[m.ID] && !m.Verified) {
				continue
			}
			am.add(modelInfo{ID: m.ID, Name: m.Name, Short: m.Short, Efforts: m.Efforts, Default: m.DefaultEffort, Source: "list"})
		}
		cat[ag] = am
	}
	// 사용자 CLI 기본 모델(목록에 없으면 더함: 지금 쓰는 모델이 고급 칸에서 사라지지 않게)
	var cs struct {
		Model string `json:"model"`
	}
	if b, err := os.ReadFile(filepath.Join(claudeHome(), "settings.json")); err == nil && json.Unmarshal(b, &cs) == nil && modelNameRe.MatchString(cs.Model) {
		cat["claude"].add(modelInfo{ID: cs.Model, Source: "cli-config"})
	}
	if id := tomlString(filepath.Join(codexHome(), "config.toml"), "model"); modelNameRe.MatchString(id) {
		cat["codex"].add(modelInfo{ID: id, Source: "cli-config"})
	}
	// 고급 사용자 설정(한 줄 더하면 보임, 같은 id는 이름·강도를 덮기)
	var mf modelsFile
	if b, err := os.ReadFile(filepath.Join(s.state, "models.json")); err == nil {
		_ = json.Unmarshal(b, &mf)
	}
	for _, m := range mf.Models {
		if cat[m.Agent] == nil || !modelNameRe.MatchString(m.ID) {
			continue
		}
		var dropped []string
		cat[m.Agent].add(modelInfo{ID: m.ID, Name: clip(m.Name, 40), Short: clip(m.Short, 14), Efforts: goodEfforts(m.Efforts, &dropped, ""), Source: "settings"})
	}
	hide := map[string]bool{}
	for _, h := range mf.Hide {
		hide[h] = true
	}
	for ag, am := range cat {
		keep := am.Models[:0]
		for _, m := range am.Models {
			if hide[ag+":"+m.ID] {
				continue
			}
			if len(m.Efforts) == 0 {
				m.Efforts = am.Efforts
			}
			keep = append(keep, m)
		}
		am.Models = keep
	}
	return cat, info
}

// add: 새 모델은 뒤에, 같은 id면 비지 않은 칸만 덮는다(출처는 처음 것을 둔다: 우리 목록이 이긴다).
func (am *agentModels) add(m modelInfo) {
	for i := range am.Models {
		x := &am.Models[i]
		if x.ID != m.ID {
			continue
		}
		if m.Source == "settings" { // 고급 사용자 설정만 이름·강도를 덮는다
			if m.Name != "" {
				x.Name = m.Name
			}
			if m.Short != "" {
				x.Short = m.Short
			}
			if len(m.Efforts) > 0 {
				x.Efforts = m.Efforts
			}
		}
		return
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	if m.Short == "" {
		m.Short = m.ID
	}
	am.Models = append(am.Models, m)
}

func (c modelCatalog) find(agent, id string) *modelInfo {
	if c == nil || c[agent] == nil || id == "" {
		return nil
	}
	for i := range c[agent].Models {
		if c[agent].Models[i].ID == id {
			return &c[agent].Models[i]
		}
	}
	return nil
}

// defaultModel: -m 없이 열면 쓰이는 모델(Codex config.toml model). 강도 검사에 쓴다.
func (c modelCatalog) defaultModel(agent string) string {
	if agent != "codex" {
		return ""
	}
	return tomlString(filepath.Join(codexHome(), "config.toml"), "model")
}

// effortsFor: 그 모델이 받는 강도. 모르는 Codex 모델이면 nil(검사하지 않고 받아 준 뒤 CLI 거절을 기억).
// Claude는 CLI가 모르는 단계를 낮춰 돌리므로 모르는 모델도 에이전트 목록으로 본다.
func (c modelCatalog) effortsFor(agent, model string) []string {
	if c == nil || c[agent] == nil {
		return nil
	}
	if model == "" {
		model = c.defaultModel(agent)
	}
	if m := c.find(agent, model); m != nil && len(m.Efforts) > 0 {
		return m.Efforts
	}
	if agent == "claude" {
		return c[agent].Efforts
	}
	return nil
}

// tomlString: 아주 단순한 TOML 읽기(맨 위 `key = "값"` 한 줄만, 첫 표 [..] 앞까지).
func tomlString(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	re := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=\s*"([^"]*)"`)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			return ""
		}
		if m := re.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return ""
}

// GET /api/models: {claude:{installed, models[{id,name,short,efforts,defaultEffort?,source}], efforts, tiers}, codex:{…}, list, rejected}
func (s *Server) modelsList(w http.ResponseWriter, r *http.Request) {
	cat, info := s.loadModelCatalogInfo()
	out := map[string]any{"list": info, "rejected": rejectedList(time.Now())}
	keys := make([]string, 0, len(cat))
	for ag := range cat {
		keys = append(keys, ag)
	}
	sort.Strings(keys)
	for _, ag := range keys {
		out[ag] = cat[ag]
	}
	writeJSON(w, out)
}
