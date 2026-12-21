package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Claude 원문의 마지막 답: 글 블록만, 도구 결과 줄은 넘기고, 사람의 새 요청이면 비우고, 한도 오류(<synthetic>)는 답이 아니다.
func TestMeterClaudeAnswer(t *testing.T) {
	var m transcriptMeter
	asst := func(model, text string) []byte {
		return []byte(`{"type":"assistant","message":{"id":"` + text + `","model":"` + model + `","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"text","text":"` + text + `"}]}}`)
	}
	m.consume("claude", []byte(`{"type":"user","message":{"content":"a.go 고쳐 줘"}}`))
	if m.data.answer != "" {
		t.Fatal("답 전에 답이 있음")
	}
	m.consume("claude", asst("claude-opus-5-5", "a.go를 읽었습니다"))
	m.consume("claude", []byte(`{"type":"assistant","message":{"id":"t","model":"claude-opus-5-5","usage":{"input_tokens":1},"content":[{"type":"tool_use","name":"Edit"}]}}`))
	m.consume("claude", []byte(`{"type":"user","message":{"content":[{"type":"tool_result","content":"ok"}]}}`))
	if m.data.answer != "a.go를 읽었습니다" {
		t.Fatalf("도구 줄이 답을 지움: %q", m.data.answer)
	}
	m.consume("claude", []byte(`{"type":"assistant","message":{"model":"<synthetic>","usage":{"input_tokens":0},"content":[{"type":"text","text":"You've hit your limit · resets 3am"}]}}`))
	if m.data.answer != "a.go를 읽었습니다" {
		t.Fatalf("한도 오류가 답이 됨: %q", m.data.answer)
	}
	m.consume("claude", asst("claude-opus-5-5", "v2로 바꿨고 시험 중입니다"))
	if m.data.answer != "v2로 바꿨고 시험 중입니다" {
		t.Fatalf("마지막 답: %q", m.data.answer)
	}
	m.consume("claude", []byte(`{"type":"user","message":{"content":[{"type":"text","text":"다음은 b.go"}]}}`))
	if m.data.answer != "" {
		t.Fatalf("새 요청 뒤 옛 답이 남음: %q", m.data.answer)
	}
}

// Claude 세션이 한도로 멈추면 「멈춘 지점」은 StopFailure 오류 문구가 아니라 원문의 마지막 답이다. 원문에 답이 없으면 오류 문구 그대로.
func TestMarkStoppedClaudeProgress(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "projects", "p", "s.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	stop := func(id, transcript string) string {
		x := &Session{ID: id, Project: DefaultID, Agent: "claude", State: "working", Dir: t.TempDir(), CreatedAt: time.Now(), Transcript: transcript}
		s.mu.Lock()
		s.sessions[id] = x
		s.mu.Unlock()
		s.markStopped(x, time.Now().Add(time.Hour), "You've hit your limit · resets 3am")
		st := x.snapshot().Check
		if st == nil || st.Stopped == nil {
			t.Fatalf("%s 멈춤 기록 없음", id)
		}
		return st.Stopped.LastMsg
	}
	if err := os.WriteFile(path, []byte(strings.Join([]string{
		`{"type":"user","message":{"content":"결제 모듈 정리"}}`,
		`{"type":"assistant","message":{"id":"a","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1},"content":[{"type":"text","text":"세 파일 중 두 개를 옮겼습니다"}]}}`,
		`{"type":"assistant","message":{"model":"<synthetic>","usage":{"input_tokens":0},"content":[{"type":"text","text":"You've hit your limit · resets 3am"}]}}`,
	}, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := stop("C-1", path); got != "세 파일 중 두 개를 옮겼습니다" {
		t.Fatalf("멈춘 지점: %q", got)
	}
	if got := stop("C-2", ""); got != "You've hit your limit · resets 3am" {
		t.Fatalf("원문 없을 때: %q", got)
	}
}
