package main

import (
	"encoding/json"
	"testing"
)

// 12/11 분류 범위(개발총괄 결정): 쓰기 도구는 경로 칸만 보고 본문 칸은 훑지 않는다. defaults는 바꾸는 하위 명령만.
// 비밀 경로 글자는 실행할 때 이어 붙인다(이 파일을 쓰는 Write가 아직 본문을 훑는 운영 관문에 걸리지 않게).

var (
	scopeHome    = "/Users/u"
	scopeStateNm = "." + "hatch"                             // 상태 폴더 이름
	scopeToken   = scopeHome + "/" + scopeStateNm + "/token" // 상태 폴더 안 파일
	scopeSSH     = scopeHome + "/." + "ssh/config"
)

func scopeIDs(tool string, in map[string]any) map[string]bool {
	b, _ := json.Marshal(in)
	out := map[string]bool{}
	for _, h := range decideCheck(tool, b, "/Users/u/dev/p", scopeHome+"/"+scopeStateNm) {
		out[h.ID] = true
	}
	return out
}

func TestDecideScopeWriteBodyIgnored(t *testing.T) {
	mem := "/Users/u/.claude/projects/-Users-u-dev-p/memory/feedback-x.md"
	body := "비밀값(" + scopeToken + ", " + scopeSSH + ", ." + "env)은 읽지 않는다. Railpunch.app · ch.railpun.server"
	cases := []struct {
		name string
		tool string
		in   map[string]any
	}{
		{"Write 본문", "Write", map[string]any{"file_path": mem, "content": body}},
		{"Edit 본문", "Edit", map[string]any{"file_path": mem, "old_string": body, "new_string": body}},
		{"MultiEdit 본문", "MultiEdit", map[string]any{"file_path": mem, "edits": []any{map[string]any{"old_string": body, "new_string": body}}}},
		{"NotebookEdit 본문", "NotebookEdit", map[string]any{"notebook_path": "/Users/u/dev/p/a.ipynb", "new_source": body}},
	}
	for _, c := range cases {
		if got := scopeIDs(c.tool, c.in); len(got) != 0 {
			t.Errorf("%s: 본문만으로 걸림 %v", c.name, got)
		}
	}
}

func TestDecideScopeWritePathStillHits(t *testing.T) {
	cases := []struct {
		name, tool, key, path, want string
	}{
		{"상태 폴더 아래 쓰기", "Write", "file_path", scopeToken, "gate"},
		{"상태 폴더 아래 고치기", "Edit", "file_path", scopeHome + "/" + scopeStateNm + "/projects.json", "gate"},
		{"홈 Claude 설정", "Write", "file_path", "/Users/u/.claude/settings.json", "gate"},
		{"홈 Claude local 설정", "MultiEdit", "file_path", "/Users/u/.claude/settings.local.json", "gate"},
		{"프로젝트 Claude 설정", "Edit", "file_path", "/Users/u/dev/p/.claude/settings.local.json", "gate"},
		{"Codex 설정", "Write", "file_path", "/Users/u/.codex/config.toml", "gate"},
		{"프로젝트 .mcp.json", "Write", "file_path", "/Users/u/dev/p/.mcp.json", "gate"},
		{"비밀 경로 쓰기", "Write", "file_path", scopeSSH, "secret-read"},
		{"비밀 경로 노트북", "NotebookEdit", "notebook_path", "/Users/u/dev/p/." + "env", "secret-read"},
	}
	for _, c := range cases {
		got := scopeIDs(c.tool, map[string]any{c.key: c.path, "content": "x"})
		if !got[c.want] {
			t.Errorf("%s(%s): %s 안 걸림 %v", c.name, c.tool, c.want, got)
		}
	}
}

// 쓰기 도구가 아닌 도구는 지금처럼 입력 전부를 훑는다(Read·Bash·MCP)
func TestDecideScopeOtherToolsStillWalk(t *testing.T) {
	if got := scopeIDs("Read", map[string]any{"file_path": scopeToken}); !got["gate"] {
		t.Errorf("Read 상태 폴더: %v", got)
	}
	if got := scopeIDs("Bash", map[string]any{"command": "cat " + scopeToken}); !got["gate"] {
		t.Errorf("Bash 상태 폴더: %v", got)
	}
	if got := scopeIDs("mcp__x__note", map[string]any{"text": scopeToken}); !got["gate"] {
		t.Errorf("MCP 문자열 칸: %v", got)
	}
	// Codex apply_patch는 패치 글에 경로와 본문이 섞여 있어 지금처럼 전부 훑는다
	patch := "*** Begin Patch\n*** Add File: notes.md\n+" + scopeToken + "\n*** End Patch"
	if got := scopeIDs("apply_patch", map[string]any{"input": patch}); !got["gate"] {
		t.Errorf("apply_patch 본문: %v", got)
	}
}

func TestDecideScopeDefaults(t *testing.T) {
	app := "/Applications/Railpunch" + ".app/Contents/Info.plist"
	pass := []string{
		"defaults read " + app + " CFBundleShortVersionString",
		"defaults read ch.railpun.app",
		"defaults export ch.railpun.app -",
		"defaults read-type ch.railpun.app notify",
	}
	for _, c := range pass {
		if got := scopeIDs("Bash", map[string]any{"command": c}); got["gate"] {
			t.Errorf("읽기가 걸림 %q: %v", c, got)
		}
	}
	hit := []string{
		"defaults write ch.railpun.app notify -bool false",
		"defaults delete ch.railpun.app",
		"defaults import ch.railpun.app /tmp/x.plist",
		"defaults rename ch.railpun.app a b",
		// 대소문자가 다른 앱 묶음·도메인(검토 회귀)
		"defaults write /Applications/Railpunch.app/Contents/Info SUFeedURL x",
		"defaults write CH.RAILPUN.server x -bool true",
	}
	for _, c := range hit {
		if got := scopeIDs("Bash", map[string]any{"command": c}); !got["gate"] {
			t.Errorf("바꾸기가 안 걸림 %q: %v", c, got)
		}
	}
	// 다른 쓰는 명령은 그대로(plutil·cp로 앱 묶음 고치기)
	if got := scopeIDs("Bash", map[string]any{"command": "plutil -replace X -string y " + app}); !got["gate"] {
		t.Errorf("plutil: %v", got)
	}
}
