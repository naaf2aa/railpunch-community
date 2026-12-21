package main

// 디스패처 실행과 담당 고르기(12/6 S38). dispatch.go가 판단 입력·뒤거르기를 맡고, 여기서는 에이전트를 부른다.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// dispatchRun: 에이전트 하나로 판단을 받아 답 JSON(tasks, ask)을 준다. 시험은 이 값을 바꿔 끼운다.
var dispatchRun = func(ctx context.Context, state, agent, model, sys string, schema, input []byte) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if agent == "codex" {
		return runCodexDispatch(ctx, state, model, sys, schema, input)
	}
	args := runInShell("claude", "-p", "--model", model, "--tools", "", "--strict-mcp-config", "--no-session-persistence",
		"--setting-sources", "", "--system-prompt", sys, "--output-format", "json", "--json-schema", string(schema))
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = state
	cmd.Stdin = bytes.NewReader(input) // 입력은 표준 입력으로(명령줄에 싣지 않는다, S48b)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	runErr := cmd.Run()
	bgNoteClaude("dispatch", model, so.Bytes()) // bgusage.go
	recordAuto(state, "dispatch", "claude", model, &so, &se, runErr)
	if err := runErr; err != nil {
		return nil, fmt.Errorf("%v %s %s", err, clip(se.String(), 200), clip(so.String(), 200)) // 한도 안내는 stdout JSON에 오기도 한다
	}
	var res struct {
		IsError    bool            `json:"is_error"`
		Result     string          `json:"result"`
		Structured json.RawMessage `json:"structured_output"`
	}
	if err := json.Unmarshal(so.Bytes(), &res); err != nil {
		return nil, fmt.Errorf("답을 읽지 못했습니다: %v", err)
	}
	if res.IsError {
		return nil, fmt.Errorf("Claude 오류: %s", clip(res.Result, 200))
	}
	if len(res.Structured) > 0 {
		return res.Structured, nil
	}
	return json.RawMessage(res.Result), nil
}

// runCodexDispatch: codex exec를 사용자 설정·규칙·세션 기록 없이, 읽기 전용 샌드박스로 빈 임시 폴더에서 부른다.
// 지시문과 입력은 한 프롬프트로(Codex exec에는 시스템 프롬프트 인자가 없다). 답은 --output-schema 형식으로 -o 파일에.
func runCodexDispatch(ctx context.Context, state, model, sys string, schema, input []byte) (json.RawMessage, error) {
	dir, err := os.MkdirTemp("", "railpunch-dispatch-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	sf, of := filepath.Join(dir, "schema.json"), filepath.Join(dir, "out.json")
	if err := os.WriteFile(sf, schema, 0o600); err != nil {
		return nil, err
	}
	prompt := sys + "\n- 명령을 실행하거나 파일을 읽지 말고, 아래 입력만 보고 정해진 JSON 형식으로만 답한다.\n\n입력:\n" + string(input)
	args := runInShell("codex", "exec", "--json", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--skip-git-repo-check",
		"--sandbox", "read-only", "-C", dir, "-m", model, "-c", `model_reasoning_effort="low"`,
		"--output-schema", sf, "-o", of, "-") // 지시문은 표준 입력으로(명령줄에 싣지 않는다, initprompt.go S48b)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	runErr := cmd.Run()
	bgNote("dispatch", codexDispatchUsage(model, so.Bytes())) // --json 표준 출력의 turn.completed 사용량(없으면 횟수만, bgusage.go)
	recordAuto(state, "dispatch", "codex", model, &so, &se, runErr)
	if err := runErr; err != nil {
		return nil, fmt.Errorf("%v %s", err, clip(se.String(), 300))
	}
	b, err := os.ReadFile(of)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return nil, errors.New("Codex가 답을 남기지 않았습니다")
	}
	return json.RawMessage(bytes.TrimSpace(b)), nil
}

// 설정: <state>/dispatch.json {"agent":"auto|claude|codex"}
type dispatchPrefs struct {
	Agent  string `json:"agent"`  // 디스패처를 맡을 쪽: auto|claude|codex
	Prefer string `json:"prefer"` // 일을 맡길 선호 에이전트: claude|codex(「알아서」에서 기본)
	// tier 매핑 덮어쓰기(model.go, M1): 에이전트 → tier → {model, effort}. 없는 칸은 defaultTiers
	Tiers map[string]map[string]*tierSpec `json:"tiers,omitempty"`
}

func (s *Server) loadDispatchPrefs() dispatchPrefs {
	var p dispatchPrefs
	b, _ := os.ReadFile(filepath.Join(s.state, "dispatch.json"))
	_ = json.Unmarshal(b, &p)
	if p.Agent != "claude" && p.Agent != "codex" {
		p.Agent = "auto"
	}
	if p.Prefer != "codex" {
		p.Prefer = "claude"
	}
	return p
}

// cliCache: 설치 확인은 로그인 셸을 부를 수 있어 5분 기억한다.
var cliCache struct {
	sync.Mutex
	at  time.Time
	has map[string]bool
}

// hasCLI: 시험은 바꿔 끼운다.
var hasCLI = func(prog string) bool {
	cliCache.Lock()
	defer cliCache.Unlock()
	if cliCache.has == nil || time.Since(cliCache.at) > 5*time.Minute {
		cliCache.has, cliCache.at = map[string]bool{}, time.Now()
		for _, p := range []string{"claude", "codex"} {
			path, _ := findCLI(p)
			cliCache.has[p] = path != ""
		}
	}
	return cliCache.has[prog]
}

// dispatchOrder: 부를 순서. auto: 둘 다 → Claude 뒤 Codex, 하나 → 그쪽. claude·codex로 고정하면 그쪽만.
func (s *Server) dispatchOrder() []string {
	switch p := s.loadDispatchPrefs(); p.Agent {
	case "claude", "codex":
		return []string{p.Agent}
	}
	var out, later []string
	for _, ag := range []string{"claude", "codex"} {
		if !hasCLI(ag) {
			continue
		}
		if isLimited(ag) { // 한도인 쪽은 뒤로(다른 쪽이 없으면 그래도 해 본다)
			later = append(later, ag)
		} else {
			out = append(out, ag)
		}
	}
	return append(out, later...)
}

// GET·PATCH /api/dispatch/prefs: {"agent":"auto|claude|codex"} + 읽기 전용 {"installed":{"claude":bool,"codex":bool},"models":{…}}
func (s *Server) dispatchPrefsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPatch {
		in := s.loadDispatchPrefs() // 보낸 칸만 바꾼다
		var patch struct {
			Agent, Prefer *string
			Tiers         map[string]map[string]*tierSpec
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&patch); err != nil {
			http.Error(w, "요청 형식이 올바르지 않습니다", 400)
			return
		}
		if patch.Agent != nil {
			if *patch.Agent != "auto" && *patch.Agent != "claude" && *patch.Agent != "codex" {
				http.Error(w, "agent는 auto, claude, codex 중 하나입니다", 400)
				return
			}
			in.Agent = *patch.Agent
		}
		if patch.Prefer != nil {
			if *patch.Prefer != "claude" && *patch.Prefer != "codex" {
				http.Error(w, "prefer는 claude, codex 중 하나입니다", 400)
				return
			}
			in.Prefer = *patch.Prefer
		}
		if patch.Tiers != nil {
			t, err := mergeTiersPatch(in.Tiers, patch.Tiers, s.loadModelCatalog())
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			in.Tiers = t
		}
		b, _ := json.Marshal(in)
		if err := writeFileAtomic(filepath.Join(s.state, "dispatch.json"), b, 0o600); err != nil {
			http.Error(w, "설정을 저장하지 못했습니다", 500)
			return
		}
		s.audit.log(actorOf(r), "dispatch-prefs", in.Agent+"/"+in.Prefer, "")
	}
	p := s.loadDispatchPrefs()
	writeJSON(w, map[string]any{"agent": p.Agent, "prefer": p.Prefer, "installed": map[string]bool{"claude": hasCLI("claude"), "codex": hasCLI("codex")}, "models": dispatchModels, "limited": limitedNow(),
		"tiers": p.tiers(), "rejected": rejectedList(time.Now())})
}

// DELETE /api/dispatch/limits?agent=claude|codex(비면 모두): 설정 「한도 풀림」. 잘못 읽은 한도로 몇 시간 막히지 않게.
func (s *Server) dispatchLimitsClear(w http.ResponseWriter, r *http.Request) {
	ag := r.URL.Query().Get("agent")
	if ag != "" && ag != "claude" && ag != "codex" {
		http.Error(w, "agent는 claude, codex 중 하나입니다", 400)
		return
	}
	clearLimit(ag)
	s.audit.log(actorOf(r), "dispatch-limit-clear", ag, "")
	writeJSON(w, map[string]any{"limited": limitedNow()})
}

// codexDispatchUsage: codex exec --json 출력에서 읽은 사용량(token_usage.go parseAuto와 같은 해석). 읽지 못하면 횟수만.
func codexDispatchUsage(model string, out []byte) bgAgg {
	models := map[string]int{"codex:" + model: 1}
	t, _, ok, _ := parseAuto("codex", out)
	// 빈 usage·음수(입력보다 큰 캐시 포함)·한 번에 1억 토큰 넘음은 믿지 않는다
	if sum := t.Input + t.Output + t.Read + t.Write; !ok || t.Input < 0 || t.Output < 0 || t.Read < 0 || t.Write < 0 || sum <= 0 || sum > 100_000_000 {
		return bgAgg{NoUsage: 1, Models: models}
	}
	return bgAgg{Input: t.Input, Output: t.Output, CacheWrite: t.Write, CacheRead: t.Read, Models: models}
}
