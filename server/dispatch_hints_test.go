package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// S38c: 요청 글의 경로·폴더·이름·낱말이 프로젝트와 정확히 맞으면 힌트. 흔한 이름·없는 경로·폴더 밖 경로는 힌트가 아니다.
func TestDispatchHints(t *testing.T) {
	root := t.TempDir()
	rp := filepath.Join(root, "Railpunch")
	_ = os.MkdirAll(filepath.Join(rp, "server"), 0o755)
	_ = os.WriteFile(filepath.Join(rp, "server", "README.md"), []byte("x"), 0o644)
	_ = os.MkdirAll(filepath.Join(rp, "brand"), 0o755)
	pl := filepath.Join(root, "planner")
	_ = os.MkdirAll(pl, 0o755)
	projects := []Project{
		{ID: "railpunch", Name: "Railpunch", Dir: rp},
		{ID: "planner", Name: "2027 플래너", Dir: pl, Keywords: []string{"플래너"}},
		{ID: DefaultID, Name: "기본", Default: true},
	}
	get := func(text string) map[string]string {
		m := map[string]string{}
		for _, h := range dispatchHints(text, projects) {
			m[h.Project] = strings.Join(h.Why, ",")
		}
		return m
	}
	if h := get("계획 A안 · server/README.md 첫 줄 제목이 지금 단계와 다릅니다"); !strings.Contains(h["railpunch"], "경로 server/README.md") || len(h) != 1 {
		t.Fatalf("경로 힌트: %v", h)
	}
	if h := get("brand 아이콘 다시 뽑아 줘"); !strings.Contains(h["railpunch"], "폴더 안 brand") {
		t.Fatalf("맨 위 항목: %v", h)
	}
	if h := get("플래너에 오늘 기록 옮겨 줘"); h["planner"] == "" || h["railpunch"] != "" {
		t.Fatalf("낱말: %v", h)
	}
	if h := get(rp + "/server 빌드"); h["railpunch"] == "" {
		t.Fatalf("절대 경로: %v", h)
	}
	// 12/12: 영문 이름 뒤에 한글 조사가 바로 붙어도(「Railpunch에서」·「brand를」) 힌트, 영문이 이어지면(railpunchy) 아님
	if h := get("Railpunch에서 로그 정리해 줘"); !strings.Contains(h["railpunch"], "이름 Railpunch") {
		t.Fatalf("이름 + 조사: %v", h)
	}
	if h := get("brand를 다시 뽑아 줘"); !strings.Contains(h["railpunch"], "폴더 안 brand") {
		t.Fatalf("폴더 안 이름 + 조사: %v", h)
	}
	if h := get("railpunch로 보내"); !strings.Contains(h["railpunch"], "id railpunch") {
		t.Fatalf("id + 조사: %v", h)
	}
	// 감사 검토 F1: 짧은 이름(AI)이 다른 프로젝트의 긴 이름(AI비서) 안에 들면 근거가 아니다(목록 순서와 상관없이)
	for _, order := range [][]Project{
		{{ID: "ai", Name: "AI", Dir: filepath.Join(root, "ai")}, {ID: "aib", Name: "AI비서", Dir: filepath.Join(root, "aib")}},
		{{ID: "aib", Name: "AI비서", Dir: filepath.Join(root, "aib")}, {ID: "ai", Name: "AI", Dir: filepath.Join(root, "ai")}},
	} {
		hs := dispatchHints("AI비서에서 버튼 고쳐", order)
		if len(hs) != 1 || hs[0].Project != "aib" {
			t.Fatalf("긴 이름이 이겨야 함: %+v", hs)
		}
		if b := bestHint(dispatchHints("AI에서 버튼 고쳐", order)); b == nil || b.Project != "ai" {
			t.Fatalf("AI만 쓰면 ai: %+v", b)
		}
	}
	for _, text := range []string{"server 고쳐 줘", "nothing/here.md 열어", "../../etc/passwd 보기", "railpunchy 이야기", "xrailpunch에서"} {
		if h := get(text); h["railpunch"] != "" {
			t.Fatalf("%q를 힌트로 봄: %v", text, h)
		}
	}
}
