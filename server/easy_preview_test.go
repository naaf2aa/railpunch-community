package main

// 이지 모드 E3(easy_preview.go): 미리보기는 세션을 만들지 않고 규칙으로만 고름(힌트·글에 나온 에이전트·선호·한도·검토자), 예시는 최근 프로젝트.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func easyProject(t *testing.T, s *Server, name string) string {
	t.Helper()
	dir := filepath.Join(s.home, name)
	_ = os.MkdirAll(filepath.Join(dir, "feeds"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "feeds", "rss.go"), []byte("package feeds"), 0o600)
	r := httptest.NewRequest("POST", "/api/projects", strings.NewReader(`{"name":"`+name+`","dir":"`+dir+`"}`))
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	w := httptest.NewRecorder()
	s.createProject(w, r)
	var p struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if p.ID == "" {
		t.Fatalf("프로젝트 %s: %d %s", name, w.Code, w.Body)
	}
	return p.ID
}

func previewDo(s *Server, actor, body string) (*httptest.ResponseRecorder, previewOut) {
	r := httptest.NewRequest("POST", "/api/dispatch/preview", strings.NewReader(body))
	if strings.HasPrefix(actor, "device:") {
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
	} else if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	s.previewHandler(w, r)
	var out previewOut
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func TestEasyPreview(t *testing.T) {
	s, calls := easySrv(t)
	blog := easyProject(t, s, "blog")
	n := len(*calls)
	// 경로 힌트 → 그 프로젝트, 선호 Claude, 검토자 Codex
	w, p := previewDo(s, "mac", `{"text":"feeds/rss.go 날짜 형식 고쳐 줘"}`)
	if w.Code != 200 || p.Project != blog || p.ProjectName != "blog" || p.Agent != "claude" || p.AgentBy != "pref" || p.Reviewer != "codex" || p.Reason.Code != "hint" || p.Mac != nil {
		t.Fatalf("힌트: %d %+v", w.Code, p)
	}
	if !strings.Contains(w.Body.String(), `"mac":null`) {
		t.Fatalf("mac null: %s", w.Body)
	}
	// 힌트 없음 → 기본 프로젝트
	if _, p := previewDo(s, "mac", `{"text":"오늘 할 일 정리해 줘"}`); p.Project != DefaultID || p.Reason.Code != "default" {
		t.Fatalf("기본: %+v", p)
	}
	// 글에 나온 에이전트(조사가 붙어도), 둘 다면 앞이 쓰기·뒤가 검토
	if _, p := previewDo(s, "mac", `{"text":"blog에서 Codex로 고쳐 줘"}`); p.Agent != "codex" || p.AgentBy != "text" || p.Reviewer != "claude" || p.Project != blog {
		t.Fatalf("Codex로: %+v", p)
	}
	if _, p := previewDo(s, "mac", `{"text":"blogs 정리"}`); p.Project != DefaultID {
		t.Fatalf("영문이 이어지면 다른 낱말: %+v", p)
	}
	if _, p := previewDo(s, "mac", `{"text":"코덱스가 쓰고 클로드가 검토"}`); p.Agent != "codex" || p.Reviewer != "claude" {
		t.Fatalf("한글 이름: %+v", p)
	}
	// 한도: 선호 Claude가 한도면 Codex(limit), 검토자 없음
	markLimited("claude", time.Now().Add(time.Hour), "시험")
	if _, p := previewDo(s, "mac", `{"text":"아무 일"}`); p.Agent != "codex" || p.AgentBy != "limit" || p.Reviewer != "" {
		t.Fatalf("한도: %+v", p)
	}
	// 세션을 만들지 않음
	if len(*calls) != n {
		t.Fatal("미리보기가 세션을 만듦")
	}
	// 문지기·입력
	if w, _ := previewDo(s, "hook", `{"text":"x"}`); w.Code != 403 {
		t.Fatalf("hook %d", w.Code)
	}
	if w, _ := previewDo(s, "mac", `{"text":"  "}`); w.Code != 400 {
		t.Fatalf("빈 글 %d", w.Code)
	}
	if w, _ := previewDo(s, "mac", `nope`); w.Code != 400 {
		t.Fatalf("나쁜 몸통 %d", w.Code)
	}
}

func TestEasyExamples(t *testing.T) {
	s, _ := easySrv(t)
	get := func() []easyExample {
		r := httptest.NewRequest("GET", "/api/easy/examples", nil)
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		w := httptest.NewRecorder()
		s.easyExamples(w, r)
		var out struct{ Examples []easyExample }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Examples
	}
	if ex := get(); len(ex) != 0 {
		t.Fatalf("기본 프로젝트만이면 비어야 함: %+v", ex)
	}
	ids := []string{}
	for _, n := range []string{"alpha", "beta", "gamma", "delta"} {
		ids = append(ids, easyProject(t, s, n))
	}
	// delta에 최근 세션
	s.mu.Lock()
	s.sessions["Z-01"] = &Session{ID: "Z-01", Project: ids[3], Agent: "claude", LastOut: time.Now(), subs: map[chan struct{}]struct{}{}, term: &fakeTerm{}}
	s.mu.Unlock()
	ex := get()
	if len(ex) != 3 || ex[0].Project != ids[3] || ex[0].Kind != "fix" || ex[1].Kind != "review" || ex[2].Kind != "summary" {
		t.Fatalf("예시: %+v", ex)
	}
	r := httptest.NewRequest("GET", "/api/easy/examples", nil)
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "hook"))
	w := httptest.NewRecorder()
	s.easyExamples(w, r)
	if w.Code != 403 {
		t.Fatalf("hook %d", w.Code)
	}
}
