package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 시험용: 키체인 대신 임시 열쇠 파일, 임시 위키 폴더.
func sensServer(t *testing.T) *Server {
	t.Helper()
	useKeychain = false
	dir := t.TempDir()
	sealKeyFile = func() string { return filepath.Join(dir, "wiki.key") }
	sealMu.Lock()
	sealKey = nil
	sealMu.Unlock()
	s := &Server{pii: &PII{}}
	s.wiki = &Wiki{root: filepath.Join(dir, "위키")}
	s.pii.path = filepath.Join(dir, "pii.json")
	s.audit = newAudit(dir)
	s.sessions = map[string]*Session{}
	return s
}

func TestSealRoundTrip(t *testing.T) {
	s := sensServer(t)
	if _, err := s.wiki.write("crm", "고객/명단", "홍길동 010-1234-5678", "주인"); err != nil {
		t.Fatal(err)
	}
	if err := s.wiki.seal("crm", "고객/명단", "pii"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(s.wiki.path("crm", "고객/명단"))
	if strings.Contains(string(raw), "010-1234") || !isSealed(string(raw)) || !strings.Contains(string(raw), "level: pii") {
		t.Fatalf("디스크에 평문이 남음")
	}
	// 봉인된 노트에 이어 써도 봉인이 유지되고, 서버는 풀어서 읽는다
	if _, err := s.wiki.write("crm", "고객/명단", "추가 줄", "주인"); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(s.wiki.path("crm", "고객/명단"))
	n, err := s.wiki.read("crm", "고객/명단")
	if err != nil || !isSealed(string(raw)) || !strings.Contains(n.Body, "010-1234") || !strings.Contains(n.Body, "추가 줄") {
		t.Fatalf("이어 쓰기 뒤 봉인·읽기: %v", err)
	}
	if err := s.wiki.unseal("crm", "고객/명단"); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(s.wiki.path("crm", "고객/명단"))
	if isSealed(string(raw)) || !strings.Contains(string(raw), "010-1234") {
		t.Fatal("봉인 풀기")
	}
}

// 등급 노트를 읽은 세션은 그 표시가 남고, 그 세션이 쓴 노트는 같은 등급으로 봉인된다.
func TestMarkedWikiTaintAndAutoSeal(t *testing.T) {
	s := sensServer(t)
	s.wiki.write("crm", "고객/명단", "비밀 고객 홍길동", "주인")
	s.pii.Marks = []PIIMark{{ID: "pm-1", Kind: "wiki", Project: "crm", Target: "고객/명단", Level: "restricted"}}
	_ = s.wiki.seal("crm", "고객/명단", "restricted")
	own := &Session{ID: "T-2", Project: "crm", CreatedBy: "mac"}
	out, isErr := s.wikiCall(own, "railpunch_wiki_read", json.RawMessage(`{"title":"고객/명단"}`))
	if isErr || !strings.Contains(out, "홍길동") || len(own.Seen) != 1 {
		t.Fatalf("세션 읽기: %v %v", isErr, own.Seen)
	}
	s.wikiCall(own, "railpunch_wiki_write", json.RawMessage(`{"title":"정리","body":"홍길동 요약"}`))
	if mk := s.pii.markFor("wiki", "crm", "정리"); mk == nil || mk.level() != "restricted" {
		t.Fatalf("자동 등급: %+v", mk)
	}
	raw, _ := os.ReadFile(s.wiki.path("crm", "정리"))
	if strings.Contains(string(raw), "홍길동") {
		t.Fatal("자동 등급 노트가 평문")
	}
}

func TestPathTaint(t *testing.T) {
	s := sensServer(t)
	s.pii.Marks = []PIIMark{{ID: "pm-2", Kind: "path", Project: "crm", Target: "members"}}
	own := &Session{ID: "T-3", Project: "crm", Dir: "/Users/x/crm", CreatedBy: "mac"}
	s.pathTaint(own, map[string]any{"file_path": "/Users/x/crm/members/list.csv"})
	if len(own.Seen) != 1 {
		t.Fatal("표시된 경로를 읽은 것이 안 남음")
	}
	s.pathTaint(own, map[string]any{"file_path": "/Users/x/crm/../../etc/passwd"})
	if len(own.Seen) != 1 {
		t.Fatal("프로젝트 밖 경로")
	}
}
