package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 허용 목록에 있고 url만 있는 https 서버만 붙인다. 헤더·명령·http가 있는 서버는 빼고, 목록이 없으면 예전과 같다.
func TestAllowedExternalMCP(t *testing.T) {
	dir := t.TempDir()
	bf, uf := filepath.Join(dir, "boundary.json"), filepath.Join(dir, "claude.json")
	oldB, oldU := boundaryFile, claudeUserConfig
	boundaryFile, claudeUserConfig = func() string { return bf }, func() string { return uf }
	defer func() { boundaryFile, claudeUserConfig = oldB, oldU }()

	user := `{"mcpServers":{
	  "planner":{"type":"http","url":"https://plan.example/mcp"},
	  "secret":{"type":"http","url":"https://x.example/mcp","headers":{"Authorization":"Bearer s"}},
	  "local":{"command":"node","args":["x.js"]},
	  "plain":{"type":"http","url":"http://insecure.example/mcp"}}}`
	os.WriteFile(uf, []byte(user), 0o600)

	if allowedExternalMCP() != nil || boundaryText() != boundaryRule {
		t.Fatal("허용 파일이 없으면 아무것도 붙지 않아야 한다")
	}
	os.WriteFile(bf, []byte(`{"claudeMCP":["planner","secret","local","plain","railpunch","nope"]}`), 0o600)
	got := allowedExternalMCP()
	if len(got) != 1 || got["planner"]["url"] != "https://plan.example/mcp" {
		t.Fatalf("planner만 붙어야 한다: %v", got)
	}
	var cfg struct{ MCPServers map[string]json.RawMessage }
	json.Unmarshal([]byte(claudeMCP(true)), &cfg)
	if _, ok := cfg.MCPServers["planner"]; !ok || len(cfg.MCPServers) != 2 || strings.Contains(claudeMCP(true), "Bearer s") {
		t.Fatalf("railpunch+planner만, 비밀값 없이: %s", claudeMCP(true))
	}
	// 경계가 꺼져 있으면 사용자 MCP가 그대로 붙으니 Railpunch MCP만 더한다(이름이 겹치지 않게)
	cfg.MCPServers = nil
	json.Unmarshal([]byte(claudeMCP(false)), &cfg)
	if _, ok := cfg.MCPServers["railpunch"]; !ok || len(cfg.MCPServers) != 1 {
		t.Fatalf("경계 꺼짐이면 railpunch만: %s", claudeMCP(false))
	}
	if !strings.Contains(boundaryText(), "planner") {
		t.Fatal("경계 규칙에 예외가 붙어야 한다")
	}
}

// 자료 경계 스위치: 꺼져 있으면(기본) 실행 인자에 --strict-mcp-config·경계 규칙·커넥터 끄기가 없고, 켜져 있으면 있다.
func TestBoundarySwitch(t *testing.T) {
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{addr: "127.0.0.1:1", projects: reg}
	pid := reg.list[0].ID
	if s.projects.Boundary(pid) || s.projects.Boundary("") {
		t.Fatal("기본은 꺼짐이어야 한다")
	}
	has := func(list []string, v string) bool {
		for _, a := range list {
			if a == v || strings.Contains(a, v) {
				return true
			}
		}
		return false
	}
	check := func(on bool) {
		args, err := command("claude", "hi", "ask", s.projects.Boundary(pid), "")
		if err != nil {
			t.Fatal(err)
		}
		env := s.sessionEnv("R-1", "tok", s.projects.Boundary(pid))
		codex, _ := command("codex", "hi", "ask", s.projects.Boundary(pid), "")
		if has(args, "--strict-mcp-config") != on || has(args, "자료 경계") != on || has(env, "ENABLE_CLAUDEAI_MCP_SERVERS=false") != on || has(codex, codexBoundaryText()[:30]) != on {
			t.Fatalf("경계 %v: args=%v env=%v", on, args, env)
		}
		if !has(args, "--mcp-config") || !has(env, "HATCH_HOOK_TOKEN=tok") {
			t.Fatalf("Railpunch MCP·세션 토큰은 늘 있어야 한다: %v %v", args, env)
		}
	}
	check(false)
	if err := s.projects.SetBoundary(pid, true); err != nil {
		t.Fatal(err)
	}
	check(true)
	// 다시 읽어도 유지
	reg2, _ := loadRegistry(dir, dir, dir, dir)
	if !reg2.Boundary(pid) {
		t.Fatal("스위치가 저장되지 않았다")
	}
}
