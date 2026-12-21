package main

// 이지 모드 E3(서버·MCP 목록 6·8): ⌥Space 미리보기와 빈 화면 예시.
//   POST /api/dispatch/preview {text} → {project, projectName, agent, agentBy, reviewer?, mac, reason{code, why?}, ms}
//     - 「알아서」 디스패처의 고르기만 하고 세션은 만들지 않는다. 목표 1초 안이라 모델을 부르지 않는다:
//       프로젝트는 디스패처 입력 힌트(dispatch_hints.go, 글 안의 실제 경로·폴더·이름·낱말 정확 일치, 「blog에서」처럼 뒤에 붙은 한글 조사도 받음)의 가장 강한 것, 없으면 기본 프로젝트.
//       에이전트는 글에 Claude·Codex가 나오면 그것(둘 다면 앞이 쓰기, 뒤가 검토), 아니면 pickAgent(선호·한도, 디스패처와 같은 함수).
//       검토자는 쓰는 쪽과 다른 에이전트(설치됐고 한도가 아닐 때만).
//     - 모드(이지·일반)와 상관없이 같은 규칙이다(일반 모드에서도 ⌥Space, 12/12 개발총괄). 이지에서 비서가 다르게 고르면 대화에 그대로 적힌다.
//     - 문장은 서버가 만들지 않는다. 화면이 언어별로 「<프로젝트>에서 <에이전트>로 시작하고, 끝나면 <검토자>가 검토합니다」를 만든다.
//   GET /api/easy/examples → {examples:[{kind, project, projectName}]}: 최근에 쓴 프로젝트(기본 프로젝트 빼고) 셋까지. 비면 화면의 고정 문장.
//     kind fix | review | summary(화면이 언어별 틀에 프로젝트 이름을 넣음, 이름 뒤에는 「에서」처럼 받침과 상관없는 말만).

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type previewReason struct {
	Code string   `json:"code"` // hint | default
	Why  []string `json:"why,omitempty"`
}

type previewOut struct {
	Project     string        `json:"project"`
	ProjectName string        `json:"projectName"`
	Agent       string        `json:"agent"`
	AgentBy     string        `json:"agentBy"` // text(글에 나옴) | pref(선호) | limit(선호가 한도라 바꿈)
	Reviewer    string        `json:"reviewer,omitempty"`
	Mac         *string       `json:"mac"` // 1차는 늘 null(이 Mac)
	Reason      previewReason `json:"reason"`
	Ms          int64         `json:"ms"`
}

// textAgents: 글에 나온 에이전트를 나온 차례대로(한 번씩). 조사가 붙어도(「Codex로」) 잡도록 낱말 경계를 보지 않는다.
func textAgents(text string) []string {
	low := strings.ToLower(text)
	type hit struct {
		agent string
		at    int
	}
	var hits []hit
	for agent, words := range map[string][]string{"claude": {"claude", "클로드"}, "codex": {"codex", "코덱스"}} {
		best := -1
		for _, w := range words {
			if i := strings.Index(low, w); i >= 0 && (best < 0 || i < best) {
				best = i
			}
		}
		if best >= 0 {
			hits = append(hits, hit{agent, best})
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].at < hits[j].at })
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.agent
	}
	return out
}

// bestHint: 경로 일치가 가장 강하고, 그다음 근거 수. 같으면 앞의 것.
func bestHint(hs []dispatchHint) *dispatchHint {
	score := func(h dispatchHint) int {
		n := 0
		for _, w := range h.Why {
			n++
			if strings.HasPrefix(w, "경로 ") {
				n += 10
			}
		}
		return n
	}
	var best *dispatchHint
	for i := range hs {
		if best == nil || score(hs[i]) > score(*best) {
			best = &hs[i]
		}
	}
	return best
}

func (s *Server) preview(text string) previewOut {
	start := time.Now()
	projects := s.projects.List()
	out := previewOut{Project: DefaultID, Reason: previewReason{Code: "default"}}
	if h := bestHint(dispatchHints(text, projects)); h != nil {
		out.Project, out.Reason = h.Project, previewReason{Code: "hint", Why: h.Why}
	}
	for _, p := range projects {
		if p.ID == out.Project {
			out.ProjectName = safeShow(p.Name)
		}
	}
	prefs := s.loadDispatchPrefs()
	lim := limitedNow()
	var usable []string
	for _, ag := range []string{"claude", "codex"} {
		if _, l := lim[ag]; hasCLI(ag) && !l {
			usable = append(usable, ag)
		}
	}
	named := textAgents(text)
	if len(named) > 0 {
		out.Agent, out.AgentBy = named[0], "text"
	} else {
		agent, _, _, rs := pickAgent("auto", "", "", prefs.Prefer, usable, lim)
		out.Agent, out.AgentBy = agent, "pref"
		if rs != nil && rs.Code == "limit" {
			out.AgentBy = "limit"
		}
		if out.Agent == "" {
			out.Agent = "claude"
		}
	}
	other := map[string]string{"claude": "codex", "codex": "claude"}[out.Agent]
	if len(named) > 1 {
		other = named[1]
	}
	for _, u := range usable {
		if u == other && other != out.Agent {
			out.Reviewer = other
		}
	}
	out.Ms = time.Since(start).Milliseconds()
	return out
}

// POST /api/dispatch/preview {text}
func (s *Server) previewHandler(w http.ResponseWriter, r *http.Request) {
	if !s.easyActor(w, r) {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeCode(w, 400, "bad-request", "요청 형식이 올바르지 않습니다", nil)
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" || utf8.RuneCountInString(in.Text) > easyTextMax {
		writeCode(w, 400, "bad-text", "글은 1~4000자여야 합니다", map[string]any{"max": easyTextMax})
		return
	}
	writeJSON(w, s.preview(in.Text))
}

type easyExample struct {
	Kind        string `json:"kind"` // fix | review | summary
	Project     string `json:"project"`
	ProjectName string `json:"projectName"`
}

// GET /api/easy/examples
func (s *Server) easyExamples(w http.ResponseWriter, r *http.Request) {
	if !s.easyActor(w, r) {
		return
	}
	last := map[string]time.Time{} // 프로젝트 → 그 프로젝트 세션의 마지막 출력
	s.mu.Lock()
	for _, x := range s.sessions {
		sn := x.snapshot()
		if sn.Kind == easyKind {
			continue
		}
		if t := sn.LastOut; t.After(last[sn.Project]) {
			last[sn.Project] = t
		}
	}
	s.mu.Unlock()
	var ps []Project
	for _, p := range s.projects.List() {
		if p.ID != DefaultID && strings.TrimSpace(p.Name) != "" {
			ps = append(ps, p)
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return last[ps[i].ID].After(last[ps[j].ID]) })
	kinds := []string{"fix", "review", "summary"}
	out := []easyExample{}
	for i, p := range ps {
		if i >= len(kinds) {
			break
		}
		out = append(out, easyExample{Kind: kinds[i], Project: p.ID, ProjectName: safeShow(clip(p.Name, 40))})
	}
	writeJSON(w, map[string]any{"examples": out})
}
