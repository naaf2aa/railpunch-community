package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// S37: 배포판 env.json — claude·codex 절대 경로로 실행, 세션 PATH 앞에 붙이기, 남이 쓸 수 있는 파일·상대 경로는 버림, /api/setup.
func TestEnvFile(t *testing.T) {
	st := t.TempDir()
	withStateRoot(t, st)
	bin := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(bin, 0o755)
	claude := filepath.Join(bin, "claude")
	_ = os.WriteFile(claude, []byte("#!/bin/sh\n"), 0o755)
	n := 0
	write := func(v any, mode os.FileMode) {
		b, _ := json.Marshal(v)
		p := filepath.Join(st, "env.json")
		_ = os.WriteFile(p, b, 0o600)
		_ = os.Chmod(p, mode)
		n++
		_ = os.Chtimes(p, time.Now(), time.Now().Add(time.Duration(n)*time.Second)) // 수정 시각으로 다시 읽게
	}

	// 없으면 지금 그대로
	if a := runInShell("claude", "x"); !strings.Contains(strings.Join(a, " "), "exec claude") {
		t.Fatalf("env.json 없을 때: %v", a)
	}
	if _, s := loadEnvFile(); s != "missing" {
		t.Fatalf("상태 %s", s)
	}

	write(map[string]string{"path": "/opt/x/bin:relative/bin:" + bin, "claude": claude, "codex": "codex"}, 0o600)
	a := runInShell("claude", "--resume", "id")
	if a[len(a)-3] != claude || a[len(a)-2] != "--resume" || !strings.Contains(a[3], `exec "$0" "$@"`) {
		t.Fatalf("절대 경로 실행: %v", a)
	}
	if a := runInShell("codex", "x"); !strings.Contains(strings.Join(a, " "), "exec codex") {
		t.Fatalf("상대 codex 값은 버리고 PATH에서: %v", a)
	}
	env := withEnvPath([]string{"A=1", "PATH=/usr/bin"})
	if env[1] != "PATH=/opt/x/bin:"+bin+":/usr/bin" {
		t.Fatalf("세션 PATH: %v", env)
	}

	// 남이 쓸 수 있는 파일은 통째로 무시
	write(map[string]string{"path": "/evil", "claude": claude}, 0o666)
	if _, s := loadEnvFile(); s != "unsafe" || cliFromEnv("claude") != "" || withEnvPath([]string{"PATH=/usr/bin"})[0] != "PATH=/usr/bin" {
		t.Fatalf("쓰기 열린 env.json을 씀: %s", s)
	}
	write("not an object", 0o600)
	if _, s := loadEnvFile(); s != "bad" {
		t.Fatalf("깨진 파일 상태 %s", s)
	}

	// /api/setup
	write(map[string]string{"claude": claude}, 0o600)
	s := &Server{edition: "release", web: true, state: st}
	w := httptest.NewRecorder()
	s.setupInfo(w, httptest.NewRequest("GET", "/api/setup", nil))
	var out struct {
		Edition, EnvFile string
		Web              bool
		CLI              map[string]struct {
			Found      bool
			Path, From string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	c := out.CLI["claude"]
	if out.Edition != "release" || !out.Web || out.EnvFile != "ok" || !c.Found || c.Path != claude || c.From != "env.json" {
		t.Fatalf("setup: %s", w.Body.String())
	}
	if _, ok := out.CLI["codex"]; !ok {
		t.Fatal("codex 칸 없음")
	}
}
