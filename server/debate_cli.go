package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// 토론에서는 주제와 앞 발언만 표준 입력으로 준다. 옵션을 모르는 CLI면 재시도하지 않는다.
func debateArgs(agent, model, dir, sys string, schema []byte) []string {
	switch agent {
	case "claude":
		return []string{"-p", "--model", model, "--tools", "", "--strict-mcp-config", "--no-session-persistence", "--setting-sources", "", "--system-prompt", sys, "--output-format", "json", "--json-schema", string(schema)}
	case "codex":
		args := []string{"exec", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--skip-git-repo-check", "--sandbox", "read-only", "-C", dir, "-m", model,
			"-c", `web_search="disabled"`, "-c", "mcp_servers={}", "-c", "project_doc_max_bytes=0", "-c", `model_reasoning_effort="low"`}
		for _, feature := range []string{"shell_tool", "unified_exec", "plugins", "apps", "computer_use", "browser_use", "browser_use_external", "multi_agent", "image_generation", "skill_mcp_dependency_install"} {
			args = append(args, "--disable", feature)
		}
		return append(args, "--output-schema", filepath.Join(dir, "schema.json"), "-o", filepath.Join(dir, "answer.json"), "-")
	default:
		return nil
	}
}

var errDebateCLI = errors.New("토론 응답을 받지 못했습니다")

type debateOutput struct{ data bytes.Buffer }

func (w *debateOutput) Write(p []byte) (int, error) {
	if w.data.Len()+len(p) > 256<<10 {
		return 0, errDebateCLI
	}
	return w.data.Write(p)
}

func runDebateCLI(ctx context.Context, root, agent, model, sys string, schema, input []byte) (json.RawMessage, error) {
	dir, err := os.MkdirTemp(root, "turn-")
	if err != nil {
		return nil, errDebateCLI
	}
	defer os.RemoveAll(dir)
	args := debateArgs(agent, model, dir, sys, schema)
	if args == nil {
		return nil, errDebateCLI
	}
	if agent == "codex" {
		if os.WriteFile(filepath.Join(dir, "schema.json"), schema, 0600) != nil {
			return nil, errDebateCLI
		}
		input = append([]byte(sys+"\n\n"), input...)
	}
	argv := runInShell(agent, args...)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = bytes.NewReader(input)
	var out debateOutput
	if agent == "claude" {
		cmd.Stdout = &out
	}
	err = cmd.Run()
	if agent == "claude" {
		bgNoteClaude("debate", model, out.data.Bytes())
		var res struct {
			IsError    bool            `json:"is_error"`
			Structured json.RawMessage `json:"structured_output"`
		}
		if err != nil || json.Unmarshal(out.data.Bytes(), &res) != nil || res.IsError || len(res.Structured) == 0 {
			return nil, errDebateCLI
		}
		return res.Structured, nil
	}
	bgNote("debate", bgAgg{NoUsage: 1, Models: map[string]int{"codex:" + model: 1}})
	if err != nil {
		return nil, errDebateCLI
	}
	f, err := os.Open(filepath.Join(dir, "answer.json"))
	if err != nil {
		return nil, errDebateCLI
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 32769))
}
