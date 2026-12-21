package main

// 셸 터미널 테마를 Claude·Codex 세션에도(12/4 밤, R-02 요청). 화면 설정 「Claude·Codex 세션에도 적용」.
//
// Claude Code는 강조색·diff 바탕 같은 많은 부분을 24비트 RGB로 직접 칠해서 터미널 테마(16색)만 바꾸면 색이 섞인다.
// 그래서 켜면 새 Claude 세션을 ANSI 색만 쓰는 테마(light-ansi·dark-ansi, Claude Code 2.1.336 /theme에 있음)로 띄운다.
// 테마는 --settings의 "theme"으로 세션마다 넘긴다(설정 출처를 차례로 보는 resolveSetting이 flagSettings도 읽는다).
// 사용자 전역 설정(~/.claude.json)은 고치지 않는다. 실제로 띄워 보니 기본 dark는 첫 화면에 24비트 색 14번, dark-ansi·light-ansi는 0번.
// Codex 입력칸은 기기별 테마가 달라도 읽도록 출력에 글자색을 붙인다(codex_contrast.go).
// 밝은·어두운 테마는 기기가 고른 터미널 테마 바탕으로 정해 보낸다. ~/.hatch/term.json

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

type TermPref struct {
	Agents      bool   `json:"agents"`                // Claude·Codex 세션에도 터미널 테마 적용
	ClaudeTheme string `json:"claudeTheme,omitempty"` // light-ansi | dark-ansi
}

var (
	termMu   sync.Mutex
	termNow  TermPref
	termPath string
)

func loadTermPref(state string) {
	termMu.Lock()
	defer termMu.Unlock()
	termPath = filepath.Join(state, "term.json")
	termNow = TermPref{}
	if b, err := os.ReadFile(termPath); err == nil {
		_ = json.Unmarshal(b, &termNow)
	}
}

// claudeTheme: 새 Claude 세션의 --settings에 넣을 테마. 꺼져 있으면 빈 글자(사용자 설정 그대로).
func claudeTheme() string {
	termMu.Lock()
	defer termMu.Unlock()
	if !termNow.Agents {
		return ""
	}
	return termNow.ClaudeTheme
}

// GET·PUT /api/term {agents, claudeTheme}
func (s *Server) termPref(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var in TermPref
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
			http.Error(w, "요청 형식이 올바르지 않습니다", 400)
			return
		}
		if in.ClaudeTheme != "" && in.ClaudeTheme != "light-ansi" && in.ClaudeTheme != "dark-ansi" {
			http.Error(w, "테마는 light-ansi·dark-ansi 중에서 고릅니다", 400)
			return
		}
		termMu.Lock()
		termNow = in
		b, _ := json.MarshalIndent(in, "", "  ")
		if termPath != "" {
			_ = os.WriteFile(termPath, b, 0o600)
		}
		termMu.Unlock()
	}
	termMu.Lock()
	out := termNow
	termMu.Unlock()
	writeJSON(w, out)
}
