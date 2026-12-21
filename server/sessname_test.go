package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRefreshName(t *testing.T) {
	home, _ := os.UserHomeDir()
	dir, err := os.MkdirTemp(filepath.Join(home, ".claude", "projects"), "rp-name-test-")
	if err != nil {
		t.Skip("~/.claude/projects 없음")
	}
	defer os.RemoveAll(dir)
	p := filepath.Join(dir, "x.jsonl")
	_ = os.WriteFile(p, []byte(`{"type":"user","message":"custom-title 이야기"}`+"\n"+`{"type":"custom-title","customTitle":"dg01","sessionId":"a"}`+"\n"), 0o600)
	s := &Session{Transcript: p}
	s.refreshName()
	if s.Name != "dg01" {
		t.Fatalf("이름이 %q", s.Name)
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(`{"type":"custom-title","customTitle":" dg02 "}` + "\n")
	f.Close()
	s.refreshName()
	if s.Name != "dg02" {
		t.Fatalf("새 이름을 못 읽음: %q", s.Name)
	}
}
