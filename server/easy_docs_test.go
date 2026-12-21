package main

// 개발총괄 12/13 밤: md·txt·docx·xlsx·pptx·csv는 이지 세션(비서·비서가 연 작업 세션)에서만 결과물로 잡는다.
// 첫 이지 시험의 .md 레포트(R892가 /Users/…/별헤는밤_문학성_레포트.md에 저장)가 저장소 결과물에 잡혀야 한다.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// feedOut: 세션 출력 한 조각을 서버처럼 훑는다(findOutputs는 세션 잠금 아래, addFiles는 밖).
func feedOut(x *Session, text string) {
	x.mu.Lock()
	cands := x.findOutputs([]byte(text))
	x.mu.Unlock()
	x.addFiles(cands)
}

func hasFile(x *Session, rel string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return hasFileOutput(x.Outputs, rel)
}

func TestEasyDocOutputs(t *testing.T) {
	s, a := easyStarted(t)
	child := easyChild(t, s, a, "별 헤는 밤 레포트")
	if !child.snapshot().EasyWork {
		t.Fatal("비서가 연 작업 세션에 EasyWork가 없음")
	}
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	for _, f := range []string{"별헤는밤_문학성_레포트.md", "표.xlsx", "README.md"} {
		_ = os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
	}
	child.mu.Lock()
	child.Dir = dir
	child.mu.Unlock()
	feedOut(child, "레포트를 저장했습니다.\n파일 경로: "+filepath.Join(dir, "별헤는밤_문학성_레포트.md")+"\n표도 "+filepath.Join(dir, "표.xlsx")+" 에 있습니다.\n")
	if !hasFile(child, "별헤는밤_문학성_레포트.md") || !hasFile(child, "표.xlsx") {
		t.Fatalf("이지 작업 세션의 문서 결과물이 안 잡힘: %+v", child.snapshot().Outputs)
	}
	// 저장소 결과물에도
	found := false
	for _, o := range storeOuts(t, s, "?kind=file") {
		if o.Path == "별헤는밤_문학성_레포트.md" && o.Ticket == child.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("저장소 결과물에 .md 레포트가 없음")
	}

	// 보통 개발 세션은 지금대로(.md 경로를 잡지 않음)
	plain := &Session{ID: "R-9", Dir: dir}
	feedOut(plain, "README.md를 고쳤습니다: "+filepath.Join(dir, "README.md")+"\n")
	if hasFile(plain, "README.md") {
		t.Fatal("보통 세션이 .md 경로를 결과물로 잡음")
	}

	// 비서 말 줄 outputs도 .md를 그 세션 파일로 싣는다
	s.easy.mu.Lock()
	outs := s.easySayOutputsLocked("레포트: "+filepath.Join(dir, "별헤는밤_문학성_레포트.md")+" 입니다.", a)
	s.easy.mu.Unlock()
	ok := false
	for _, o := range outs {
		ok = ok || (o.Kind == "file" && o.Session == child.ID && o.Path == "별헤는밤_문학성_레포트.md")
	}
	if !ok {
		b, _ := json.Marshal(outs)
		t.Fatalf("비서 말 줄에 .md 레포트가 없음: %s", b)
	}
}
