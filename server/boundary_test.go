package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCodexMCPNames(t *testing.T) {
	d := t.TempDir()
	toml := "[mcp_servers.node_repl]\ncommand = \"x\"\n[mcp_servers.node_repl.env]\nA = \"1\"\n[mcp_servers.computer-use]\ncommand = \"y\"\n[plugins.\"p@q\"]\nenabled = true\n"
	_ = os.WriteFile(filepath.Join(d, "config.toml"), []byte(toml), 0o600)
	t.Setenv("CODEX_HOME", d)
	if got := codexMCPNames(); !reflect.DeepEqual(got, []string{"node_repl", "computer-use"}) {
		t.Fatalf("got %v", got)
	}
}

// 불변식: 경계를 켠 Codex 세션은 boundary.json codexMCP에 있고 config.toml에 원격(https url)으로만 등록된 서버만 남기고 나머지는 끈다.
// 명령·환경 변수·헤더·토큰 설정이 있거나 http인 서버는 허용 목록에 있어도 끈다. 허용한 것이 있으면 경계 규칙에 예외가 붙는다.
func TestAllowedCodexMCP(t *testing.T) {
	d := t.TempDir()
	toml := `model = "x"
[mcp_servers.planner]
url = "https://plan.example/mcp"
enabled = true
[mcp_servers.tokened]
url = "https://t.example/mcp"
bearer_token_env_var = "TOK"
[mcp_servers.headered]
url = "https://h.example/mcp"
[mcp_servers.headered.http_headers]
X = "y"
[mcp_servers.plain]
url = "http://insecure.example/mcp"
[mcp_servers.local]
command = "node"
args = ["x.js"]
[plugins."p@q"]
enabled = true
`
	_ = os.WriteFile(filepath.Join(d, "config.toml"), []byte(toml), 0o600)
	t.Setenv("CODEX_HOME", d)
	bf := filepath.Join(d, "boundary.json")
	old := boundaryFile
	boundaryFile = func() string { return bf }
	defer func() { boundaryFile = old }()

	disabled := func() []string {
		var out []string
		args := codexArgs(true)
		for i, a := range args {
			if i > 0 && args[i-1] == "-c" && strings.HasSuffix(a, ".enabled=false") {
				out = append(out, strings.TrimSuffix(strings.TrimPrefix(a, "mcp_servers."), ".enabled=false"))
			}
		}
		return out
	}
	all := []string{"planner", "tokened", "headered", "plain", "local"}
	if got := disabled(); !reflect.DeepEqual(got, all) || codexBoundaryText() != boundaryRule {
		t.Fatalf("허용 파일이 없으면 모두 꺼야 함: %v", got)
	}
	_ = os.WriteFile(bf, []byte(`{"claudeMCP":["planner"],"codexMCP":["planner","tokened","headered","plain","local","railpunch","nope"]}`), 0o600)
	if got := allowedCodexMCP(); !reflect.DeepEqual(got, []string{"planner"}) {
		t.Fatalf("planner만 허용해야 함: %v", got)
	}
	if got := disabled(); !reflect.DeepEqual(got, []string{"tokened", "headered", "plain", "local"}) {
		t.Fatalf("planner만 남기고 꺼야 함: %v", got)
	}
	if !strings.Contains(codexBoundaryText(), "planner") {
		t.Fatal("Codex 경계 규칙에 예외가 붙어야 함")
	}
	// 경계가 꺼진 프로젝트는 손대지 않는다
	for _, a := range codexArgs(false) {
		if strings.Contains(a, "enabled=false") || strings.Contains(a, codexBoundaryText()[:30]) {
			t.Fatalf("경계 꺼짐인데 바꿈: %s", a)
		}
	}
}
