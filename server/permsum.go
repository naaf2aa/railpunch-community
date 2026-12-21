package main

// 권한 요청 한 줄 요약(12/12 UI 개편 ③, DESIGN 「권한 요청 카드: 한 줄 요약」). 화면이 영어 원문 대신 정해진 문장을 고르도록
// 도구 종류(tool)·대상(target)을 wait에 싣는다. 모델을 쓰지 않고 도구 이름·입력만 본다. 못 정하면 tool=other이고 화면은 text를 쓴다.

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// PermDir: 권한 요청의 폴더 추가 제안 속 폴더 하나. rememberable이면 「이 프로젝트에서 계속 허용」 단추를 보인다(permdirs.go).
type PermDir struct {
	Path         string `json:"path"`
	Rememberable bool   `json:"rememberable"`
	Reason       string `json:"reason,omitempty"` // too-broad | secret | system | inside | missing | invalid | agent(Claude 세션이 아님)
}

// permSummary: 도구 이름·입력으로 wait의 tool·target·targets·mcpServer·outside를 채운다. cwd는 세션 작업 폴더, home은 ~ 줄임용.
func permSummary(wt *Wait, tool string, input json.RawMessage, cwd, home string) {
	var m map[string]any
	if json.Unmarshal(input, &m) != nil {
		m = nil
	}
	str := func(k string) string { v, _ := m[k].(string); return v }
	path := func(p string) string { return shortPath(p, cwd, home) }
	switch tool {
	case "Edit", "MultiEdit", "NotebookEdit":
		wt.Tool, wt.Target = "edit", path(firstNonEmpty(str("file_path"), str("notebook_path")))
	case "Write":
		wt.Tool, wt.Target = "write", path(str("file_path"))
		if p := absUnder(str("file_path"), cwd); p != "" {
			if _, err := os.Stat(p); err == nil { // 있는 파일을 덮으면 고치기
				wt.Tool = "edit"
			}
		}
	case "Bash":
		wt.Tool, wt.Target = "bash", firstLine(str("command"))
	case "Read", "Glob", "Grep", "LS":
		p := firstNonEmpty(str("file_path"), str("path"))
		wt.Tool = "read"
		if p != "" {
			wt.Target, wt.Outside = path(p), outsideDir(p, cwd)
		} else {
			wt.Target = clip(str("pattern"), 200)
		}
	case "WebFetch":
		wt.Tool = "web"
		if u, err := url.Parse(str("url")); err == nil && u.Host != "" {
			wt.Target = u.Hostname()
		}
	case "WebSearch":
		wt.Tool, wt.Target = "web", clip(str("query"), 200)
	case "apply_patch": // Codex: 입력이 패치 글 하나이거나 {input|patch: 글}
		wt.Tool = "edit"
		body := firstNonEmpty(str("input"), str("patch"))
		if body == "" {
			_ = json.Unmarshal(input, &body)
		}
		files := patchFiles(body)
		if len(files) > 0 {
			wt.Target = path(files[0])
		}
		if len(files) > 1 {
			wt.Targets = len(files)
		}
	case "exec", "exec_command", "shell", "local_shell", "container.exec": // Codex 명령
		wt.Tool = "bash"
		if c := str("command"); c != "" {
			wt.Target = firstLine(c)
		} else if arr, ok := m["command"].([]any); ok {
			var parts []string
			for _, a := range arr {
				if s, ok := a.(string); ok {
					parts = append(parts, s)
				}
			}
			wt.Target = firstLine(strings.Join(parts, " "))
		} else {
			wt.Target = firstLine(str("cmd"))
		}
	default:
		if srv, name, ok := mcpToolName(tool); ok {
			wt.Tool, wt.McpServer, wt.Target = "mcp", srv, name
		} else {
			wt.Tool = "other"
		}
	}
	wt.Target = cleanShown(wt.Target)
}

// mcpToolName: mcp__<서버>__<도구>. 서버 이름에 _가 있을 수 있어 마지막 __로 나눈다.
func mcpToolName(t string) (srv, name string, ok bool) {
	rest, ok := strings.CutPrefix(t, "mcp__")
	if !ok {
		return "", "", false
	}
	i := strings.LastIndex(rest, "__")
	if i <= 0 || i+2 >= len(rest) {
		return rest, rest, rest != ""
	}
	return rest[:i], rest[i+2:], true
}

// patchFiles: apply_patch 본문의 「*** Add|Update|Delete File: <경로>」들(차례대로, 겹치면 하나).
func patchFiles(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		for _, pre := range []string{"*** Add File: ", "*** Update File: ", "*** Delete File: "} {
			if p, ok := strings.CutPrefix(l, pre); ok && p != "" && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// homeDir: ~ 줄임에 쓰는 홈(프로젝트 목록이 아는 값).
func (s *Server) homeDir() string {
	if s.projects == nil {
		return ""
	}
	return s.projects.home
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return clip(s, 200)
}

// cleanShown: 화면 한 줄에 보일 값. 제어·방향 문자는 빼고 512바이트까지.
func cleanShown(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x200e || r == 0x200f {
			return -1
		}
		return r
	}, s)
	return clip(s, 512)
}

func absUnder(p, cwd string) string {
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		if cwd == "" {
			return ""
		}
		p = filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

// shortPath: 작업 폴더 안이면 상대 경로, 밖이면 홈을 ~로 줄인 경로.
func shortPath(p, cwd, home string) string {
	a := absUnder(p, cwd)
	if a == "" {
		return p
	}
	if cwd != "" {
		if rel, err := filepath.Rel(cwd, a); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return rel
		}
	}
	if home != "" && (a == home || strings.HasPrefix(a, home+"/")) {
		return "~" + strings.TrimPrefix(a, home)
	}
	return a
}

// outsideDir: 작업 폴더 밖인가(링크를 풀 수 있으면 풀어서 본다).
func outsideDir(p, cwd string) bool {
	a := absUnder(p, cwd)
	if a == "" || cwd == "" {
		return false
	}
	rel, err := filepath.Rel(evalExisting(cwd), evalExisting(a))
	return err != nil || rel == ".." || strings.HasPrefix(rel, "../")
}

// evalExisting: 있는 데까지 링크를 풀고 나머지(아직 없는 파일 이름 등)는 그대로 붙인다.
func evalExisting(p string) string {
	rest := ""
	for cur := p; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		up := filepath.Dir(cur)
		if up == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = up
	}
}

// suggestionDirs: 제안이 폴더 추가(addDirectories)면 그 폴더들.
func suggestionDirs(raw json.RawMessage) []string {
	var v struct {
		Type        string   `json:"type"`
		Directories []string `json:"directories"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Type != "addDirectories" {
		return nil
	}
	return v.Directories
}
