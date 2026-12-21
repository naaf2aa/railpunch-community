package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// codexThreadKind: Codex 스레드 원문($CODEX_HOME/sessions/…/rollout-*-<thread>.jsonl) 첫 줄 session_meta로
// 본 스레드("main")인지 서브에이전트("subagent")인지. 못 찾거나 읽지 못하면 "".
// 0.174 실물(12/11): 서브에이전트는 source {"subagent":{"thread_spawn":…}}·thread_source "subagent"·parent_thread_id가 있고,
// 본 스레드는 source "cli"·thread_source "user"다. 첫 줄은 기본 지시문을 품어 수십 KB다.
func codexThreadKind(thread string) string {
	if !uuidRe.MatchString(thread) { // glob 글자가 들어가지 않게
		return ""
	}
	ms, _ := filepath.Glob(filepath.Join(codexHome(), "sessions", "*", "*", "*", "rollout-*-"+thread+".jsonl"))
	for _, p := range ms {
		if !validCodexTranscript(p) {
			continue
		}
		if k := codexMetaKind(p, thread); k != "" {
			return k
		}
	}
	return ""
}

// codexThreadPath: 스레드 원문 경로(Codex sessions 안, 여럿이면 가장 늦게 바뀐 것). 못 찾으면 "".
func codexThreadPath(thread string) string {
	if !uuidRe.MatchString(thread) { // glob 글자가 들어가지 않게
		return ""
	}
	ms, _ := filepath.Glob(filepath.Join(codexHome(), "sessions", "*", "*", "*", "rollout-*-"+thread+".jsonl"))
	best, bestT := "", time.Time{}
	for _, p := range ms {
		if !validCodexTranscript(p) {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.ModTime().After(bestT) {
			best, bestT = p, st.ModTime()
		}
	}
	return best
}

func codexMetaKind(path, thread string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 256<<10), 8<<20)
	if !sc.Scan() {
		return ""
	}
	var m struct {
		Type    string `json:"type"`
		Payload struct {
			ID           string          `json:"id"`
			Source       json.RawMessage `json:"source"`
			ThreadSource string          `json:"thread_source"`
			Parent       string          `json:"parent_thread_id"`
		} `json:"payload"`
	}
	if json.Unmarshal(sc.Bytes(), &m) != nil || m.Type != "session_meta" || m.Payload.ID != thread {
		return ""
	}
	var src map[string]json.RawMessage
	if m.Payload.Parent != "" || m.Payload.ThreadSource == "subagent" || (json.Unmarshal(m.Payload.Source, &src) == nil && src["subagent"] != nil) {
		return "subagent"
	}
	return "main"
}
