package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const artA = "https://claude.ai/artifact/XJM6abcdefghijklmnopqr"

// S47b: 제목 다듬기(제어·서식 문자 지움, 공백 하나, 120자)
func TestCleanTitle(t *testing.T) {
	if got := cleanTitle("  베타\x1b[31m 모집‮글 \n\t끝 "); got != "베타[31m 모집글 끝" {
		t.Fatalf("다듬기: %q", got)
	}
	long := cleanTitle(strings.Repeat("가", 200))
	if n := len([]rune(long)); n != artTitleMax {
		t.Fatalf("길이: %d", n)
	}
}

// S47b: 도구 결과의 여러 모양에서 url·title
func TestPublishResult(t *testing.T) {
	inner := `{"slug":"s","title":"베타 모집 글","url":"` + artA + `","version":"v1"}`
	q, _ := json.Marshal(inner)
	for _, raw := range []string{
		inner,
		`[{"type":"text","text":` + string(q) + `},{"type":"text","text":"Once this session's watch…"}]`,
		`{"content":[{"type":"text","text":` + string(q) + `}]}`,
		string(q),
	} {
		u, ti := publishResult(json.RawMessage(raw))
		if u != artA || ti != "베타 모집 글" {
			t.Fatalf("%s → %q %q", raw[:20], u, ti)
		}
	}
	if !isArtifactPublish("mcp__claude-artifacts__edit_version") || isArtifactPublish("mcp__claude-artifacts__read_artifact") || isArtifactPublish("publish_version") {
		t.Fatal("도구 이름 가리기")
	}
}

// S47b: 훅이 같은 아티팩트(잘린 주소·code/ 주소 포함)에 제목을 채우고, 없으면 더한다
func TestHookArtifactTitle(t *testing.T) {
	s := &Session{Outputs: []Output{{Kind: "artifact", URL: "https://claude.ai/code/artifact/XJM6abcdefghijklmnopqr"}}}
	resp := json.RawMessage(`{"title":"베타 모집 글","url":"` + artA + `?x=1"}`)
	s.hookArtifactTitle("mcp__claude-artifacts__publish_version", resp)
	if len(s.Outputs) != 1 || s.Outputs[0].Title != "베타 모집 글" {
		t.Fatalf("채우기: %+v", s.Outputs)
	}
	s.hookArtifactTitle("mcp__claude-artifacts__read_artifact", json.RawMessage(`{"title":"다른","url":"`+artA+`"}`))
	if s.Outputs[0].Title != "베타 모집 글" {
		t.Fatal("읽기 도구가 제목을 바꿈")
	}
	s.hookArtifactTitle("mcp__claude-artifacts__publish_files", json.RawMessage(`{"title":"새 글","url":"https://claude.ai/artifact/NEWabcdefghijklmnopqrstu?t=1"}`))
	if len(s.Outputs) != 2 || s.Outputs[1].URL != "https://claude.ai/artifact/NEWabcdefghijklmnopqrstu" || s.Outputs[1].Title != "새 글" {
		t.Fatalf("더하기: %+v", s.Outputs)
	}
	s.hookArtifactTitle("mcp__claude-artifacts__publish_files", json.RawMessage(`{"title":"x","url":"https://evil.example/artifact/abcdefghijklmnopqrstuv"}`))
	if len(s.Outputs) != 2 {
		t.Fatalf("아티팩트 아닌 주소가 들어감: %+v", s.Outputs)
	}
}

// S47b: 대화 원문에서 한 번 채우기(세션·보관 항목), 원문 밖 경로는 읽지 않음, 다시 훑지 않음
func TestBackfillTitles(t *testing.T) {
	home, _ := filepath.EvalSymlinks(t.TempDir()) // macOS /var → /private/var(validTranscript는 링크를 받지 않음)
	t.Setenv("HOME", home)
	proj := filepath.Join(home, ".claude", "projects", "p")
	_ = os.MkdirAll(proj, 0o700)
	inner, _ := json.Marshal(`{"title":"베타 모집 글","url":"` + artA + `"}`)
	lines := []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tu1","name":"mcp__claude-artifacts__publish_version","input":{}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":[{"type":"text","text":` + string(inner) + `}]}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"other","content":[{"type":"text","text":"{\"title\":\"가짜\",\"url\":\"https://claude.ai/artifact/FAKEabcdefghijklmnopqrs\"}"}]}]}}`,
		strings.Repeat("x", transLineMax+10),
	}
	tr := filepath.Join(proj, "a.jsonl")
	_ = os.WriteFile(tr, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	outside := filepath.Join(home, "b.jsonl")
	_ = os.WriteFile(outside, []byte(strings.Join(lines, "\n")), 0o600)

	dir := t.TempDir()
	s := &Server{sessions: map[string]*Session{}, shelf: loadShelf(dir), state: dir}
	mk := func() []Output {
		return []Output{{Kind: "artifact", URL: artA, At: time.Now()}, {Kind: "artifact", URL: "https://claude.ai/artifact/FAKEabcdefghijklmnopqrs"}}
	}
	s.sessions["s1"] = &Session{ID: "s1", Transcript: tr, Outputs: mk()}
	s.sessions["s2"] = &Session{ID: "s2", Transcript: outside, Outputs: mk()}
	s.shelf.items = []ShelfItem{{ID: "a1", TransPath: tr, Outputs: mk()}}
	s.backfillTitles()
	if o := s.sessions["s1"].Outputs; o[0].Title != "베타 모집 글" || o[1].Title != "" {
		t.Fatalf("세션 채우기(발행 도구 결과만): %+v", o)
	}
	if s.sessions["s2"].Outputs[0].Title != "" || !s.sessions["s2"].titleScan {
		t.Fatal("projects 밖 원문을 읽음")
	}
	if it := s.shelf.items[0]; it.Outputs[0].Title != "베타 모집 글" || !it.TitleScan {
		t.Fatalf("보관 채우기: %+v", it)
	}
	// 한 번만: 다시 돌려도 지운 제목을 다시 채우지 않는다
	s.sessions["s1"].Outputs[0].Title = ""
	s.backfillTitles()
	if s.sessions["s1"].Outputs[0].Title != "" {
		t.Fatal("두 번 훑음")
	}
	// 저장·복원에 TitleScan이 남는다
	if recs := s.records(); !recs[0].TitleScan || !recs[1].TitleScan {
		t.Fatal("저장 레코드에 TitleScan 없음")
	}
}
