package main

// 이지 「새 프로젝트 만들기」 카드: railpunch_ask newProject → create 줄, 사람이 고르면(이름 고침 포함) 만들기, 실패는 열린 채,
// 검토 기다리는 중(phase reviewing).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEasyNewProjectCard(t *testing.T) {
	s, a := easyStarted(t)
	s.projects.mu.Lock()
	s.projects.root = filepath.Join(s.projects.home, "dev") // 실제처럼 홈 안의 ~/dev(아직 없음: 만들 때 함께 만든다)
	s.projects.mu.Unlock()
	ask := func(args string) (string, bool) { return s.mcpCall(a, "railpunch_ask", json.RawMessage(args)) }
	if out, bad := ask(`{"question":"어느 프로젝트에서 할까요?","options":["기본","가","나","다"],"newProject":"블로그"}`); !bad {
		t.Fatalf("만들기 줄까지 다섯 개를 받음: %s", out)
	}
	if out, bad := ask(`{"question":"어느 프로젝트에서 할까요?","options":["기본"],"newProject":"a/b"}`); !bad || !strings.Contains(out, "다른 이름") {
		t.Fatalf("규칙에 어긋난 이름: %s", out)
	}
	if err := os.MkdirAll(filepath.Join(s.projects.root, "있는폴더"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, bad := ask(`{"question":"어느 프로젝트에서 할까요?","options":["기본"],"newProject":"있는폴더"}`); !bad {
		t.Fatalf("있는 폴더 이름을 받음: %s", out)
	}
	askRate.Lock()
	askRate.hist = map[string][]time.Time{}
	askRate.Unlock()
	if out, bad := ask(`{"question":"어느 프로젝트에서 할까요?","options":["기본"],"newProject":"블로그"}`); bad {
		t.Fatal(out)
	}
	q := askOf(a)
	if q == nil || q.Create == nil || q.Create.Name != "블로그" || q.Create.Choice != 1 || len(q.Options) != 2 || q.Options[1] != "새 프로젝트 『블로그』 만들기" || !strings.HasSuffix(q.Create.Dir, "/블로그") {
		t.Fatalf("만들기 줄 %+v", q)
	}
	// 이지 화면의 질문 줄(GET /api/easy/today review)에도 create가 실린다
	if b := easyDo(s, "mac", "GET", "/api/easy/today", "").Body.String(); !strings.Contains(b, `"create":{"name":"블로그","choice":1,"dir":"`) {
		t.Fatalf("today review 줄에 create 없음: %s", b)
	}
	// 다른 줄에 name을 주면 400, 질문은 그대로
	if code, _ := askPost(t, s, "mac", a.ID, `{"id":"`+q.ID+`","choice":0,"name":"딴이름"}`); code != 400 || askOf(a) == nil {
		t.Fatalf("다른 줄의 name %d", code)
	}
	// 그 사이 같은 이름 폴더가 생기면 409, 질문은 열린 채
	_ = os.MkdirAll(filepath.Join(s.projects.root, "블로그"), 0o755)
	if code, out := askPost(t, s, "mac", a.ID, `{"id":"`+q.ID+`","choice":1}`); code != 409 || out["code"] != "project-exists" || askOf(a) == nil {
		t.Fatalf("겹친 이름 %d %v", code, out)
	}
	// 사람이 이름을 고쳐 만들기
	if code, out := askPost(t, s, "mac", a.ID, `{"id":"`+q.ID+`","choice":1,"name":"블로그 글"}`); code != 200 {
		t.Fatalf("만들기 %d %v", code, out)
	}
	var made *Project
	for _, p := range s.projects.List() {
		if p.Name == "블로그 글" {
			p := p
			made = &p
		}
	}
	if made == nil || askOf(a) != nil {
		t.Fatal("프로젝트가 만들어지지 않았거나 질문이 남음")
	}
	if fi, err := os.Stat(made.Dir); err != nil || !fi.IsDir() {
		t.Fatalf("폴더 %s %v", made.Dir, err)
	}
	// 이지 비서가 아닌 세션은 newProject를 쓸 수 없다
	plain := &Session{ID: "R-9", Agent: "claude"}
	if out, bad := s.askCall(plain, json.RawMessage(`{"question":"q","options":["가"],"newProject":"x"}`)); !bad {
		t.Fatalf("일반 세션의 newProject: %s", out)
	}
}

// 부름 창 「받는 곳」: today chat은 지금 비서가 있고 경계 뒤에 말이 있을 때만
func TestEasyTodayChat(t *testing.T) {
	s, _ := easySrv(t)
	chat := func() any {
		var m map[string]any
		_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/today", "").Body.Bytes(), &m)
		return m["chat"]
	}
	if c := chat(); c != false {
		t.Fatalf("비서 없을 때 chat %v", c)
	}
	if w := easyDo(s, "mac", "POST", "/api/easy/message", `{"text":"안녕"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if c := chat(); c != true {
		t.Fatalf("대화 중 chat %v", c)
	}
	a := s.easyAssistant() // 비서가 끝나면(말은 남아도) 새 대화로
	a.mu.Lock()
	a.Exited = true
	a.mu.Unlock()
	if c := chat(); c != false {
		t.Fatalf("비서가 끝났는데 chat %v", c)
	}
	a.mu.Lock()
	a.Exited = false
	a.mu.Unlock()
	if w := easyDo(s, "mac", "POST", "/api/easy/new", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if c := chat(); c != false {
		t.Fatalf("새 대화 뒤 chat %v", c)
	}
}
