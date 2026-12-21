package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const debateRequest = `{"topic":"주제","lang":"ko-KR"}`

func debateFixture(t *testing.T, run debateDispatch) *Server {
	t.Helper()
	gateDefaults(t)
	s := &Server{easyOn: true, token: "mock", projects: &Registry{}, state: t.TempDir(), mux: http.NewServeMux(),
		rtc: &RTC{devices: []rtcDevice{{ID: "a", Kind: "app"}, {ID: "b", Kind: "web"}, {ID: "remote", Kind: "mac"}}}}
	s.debates.claude, s.debates.codex = run, run
	s.registerEasyDebate(s.mux)
	return s
}

func debateDo(t *testing.T, s *Server, actor, body string, code int) debateView {
	t.Helper()
	path, method := "/api/easy/debate", "POST"
	if body == "" {
		method = "GET"
	} else if strings.HasPrefix(body, "stop:") {
		path += "/stop"
		body = fmt.Sprintf(`{"id":%q}`, strings.TrimPrefix(body, "stop:"))
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	switch actor {
	case "mac":
		r.Header.Set("Authorization", "Bearer mock")
	case "":
	default:
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, actor))
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != code || strings.Contains(w.Body.String(), "private-error") {
		t.Fatalf("응답 코드 %d, 기대 %d 또는 오류 노출", w.Code, code)
	}
	var v debateView
	if code == 200 && (w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Messages == nil) {
		t.Fatal("응답 형식")
	}
	return v
}

func debateWait(t *testing.T, s *Server) {
	t.Helper()
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); time.Sleep(time.Millisecond) {
		s.debates.mu.Lock()
		n := s.debates.active
		s.debates.mu.Unlock()
		if n == 0 {
			return
		}
	}
	t.Fatal("실행기 미종료")
}

func TestEasyDebateTurns(t *testing.T) {
	n := 0
	s := debateFixture(t, func(ctx context.Context, dir, agent, model, sys string, schema, input []byte) (json.RawMessage, error) {
		var data struct {
			Topic, Lang string
			Messages    []debateMessage
		}
		if json.Unmarshal(input, &data) != nil || data.Topic != "주제" || data.Lang != "ko-KR" || len(data.Messages) != n || agent != []string{"claude", "codex"}[n%2] || !strings.Contains(sys, []string{"주장", "반론", "보완", "쟁점"}[n]) || model == "" || !json.Valid(schema) {
			t.Error("발언 순서 또는 입력")
		}
		for i, m := range data.Messages {
			if m.Text != fmt.Sprint(i) {
				t.Error("이전 발언")
			}
		}
		n++
		return json.RawMessage(fmt.Sprintf(`{"text":"%d"}`, n-1)), nil
	})
	if v := debateDo(t, s, "mac", "", 200); v.Status != "idle" {
		t.Fatal(v)
	}
	first := debateDo(t, s, "mac", debateRequest, 200)
	if first.Status != "running" || first.ID == "" || len(first.Messages) != 0 {
		t.Fatal(first)
	}
	debateWait(t, s)
	v := debateDo(t, s, "mac", "", 200)
	if v.ID != first.ID || v.Status != "done" || n != 4 || len(v.Messages) != 4 {
		t.Fatal(v)
	}
	for i, m := range v.Messages {
		if m.Agent != []string{"claude", "codex"}[i%2] || m.Text != fmt.Sprint(i) {
			t.Fatal(m)
		}
	}
}

func TestEasyDebateStopAndIsolation(t *testing.T) {
	entered := make(chan struct{}, 3)
	release := make(chan struct{})
	s := debateFixture(t, func(ctx context.Context, dir, agent, model, sys string, schema, input []byte) (json.RawMessage, error) {
		entered <- struct{}{}
		<-ctx.Done()
		<-release
		return json.RawMessage(`{"text":"늦은 답"}`), nil
	})
	a := debateDo(t, s, "a", debateRequest, 200)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("시작 실패")
	}
	debateDo(t, s, "a", debateRequest, 409)
	if v := debateDo(t, s, "b", "", 200); v.Status != "idle" || v.Topic != "" || v.ID != "" {
		t.Fatal(v)
	}
	debateDo(t, s, "b", "stop:"+a.ID, 404)
	b := debateDo(t, s, "b", debateRequest, 200)
	debateDo(t, s, "mac", debateRequest, 429)
	if v := debateDo(t, s, "a", "stop:"+a.ID, 200); v.Status != "stopped" {
		t.Fatal(v)
	}
	debateDo(t, s, "a", debateRequest, 429)
	close(release)
	debateDo(t, s, "b", "stop:"+b.ID, 200)
	debateWait(t, s)
	if v := debateDo(t, s, "a", "", 200); v.Status != "stopped" || len(v.Messages) != 0 {
		t.Fatal(v)
	}
	next := debateDo(t, s, "a", debateRequest, 200)
	debateDo(t, s, "a", "stop:"+a.ID, 404)
	debateDo(t, s, "a", "stop:"+next.ID, 200)
	debateWait(t, s)
}

func TestEasyDebateGuards(t *testing.T) {
	s := debateFixture(t, nil)
	for _, b := range []string{"", debateRequest, "stop:x"} {
		debateDo(t, s, "", b, 401)
		debateDo(t, s, "remote", b, 403)
		debateDo(t, s, "unknown", b, 403)
		s.easyOn = false
		debateDo(t, s, "mac", b, 404)
		s.easyOn = true
	}
	s.projects.list = []Project{{ID: DefaultID, PhoneGate: true}}
	debateDo(t, s, "a", debateRequest, 403)
	debateDo(t, s, "a", "stop:x", 403)
	for _, b := range []string{`{}`, `{"topic":" ","lang":"ko"}`, debateRequest + "{}", strings.Replace(debateRequest, "주제", strings.Repeat("한", 501), 1), strings.Replace(debateRequest, "ko-KR", "bad lang", 1), strings.Repeat(" ", 8192) + debateRequest, "stop:"} {
		debateDo(t, s, "mac", b, 400)
	}
	s.debates.claude = func(context.Context, string, string, string, string, []byte, []byte) (json.RawMessage, error) {
		t.Error("Codex 격리 미확인 상태로 실행")
		return nil, nil
	}
	v := debateDo(t, s, "mac", strings.Replace(debateRequest, "주제", strings.Repeat("한", 500), 1), 200)
	if v.Status != "failed" || len(v.Messages) != 0 {
		t.Fatal("격리 확인 실패 처리")
	}
}

func TestEasyDebateFailure(t *testing.T) {
	for _, kind := range []string{"timeout", "error", "invalid"} {
		t.Run(kind, func(t *testing.T) {
			s := debateFixture(t, func(ctx context.Context, dir, agent, model, sys string, schema, input []byte) (json.RawMessage, error) {
				switch kind {
				case "timeout":
					<-ctx.Done()
					return json.RawMessage(`{"text":"private-error"}`), nil
				case "error":
					return json.RawMessage(`{"text":"private-error"}`), errors.New("private-error")
				default:
					return json.RawMessage("private-error"), nil
				}
			})
			if kind == "timeout" {
				s.debates.timeout = 15 * time.Millisecond
			}
			debateDo(t, s, "mac", debateRequest, 200)
			debateWait(t, s)
			if v := debateDo(t, s, "mac", "", 200); v.Status != "failed" || len(v.Messages) != 0 {
				t.Fatal(v)
			}
		})
	}
}

func TestDebateOpening(t *testing.T) {
	s := debateFixture(t, func(context.Context, string, string, string, string, []byte, []byte) (json.RawMessage, error) {
		t.Error("시작 시각 이전에 실행기 호출")
		return nil, nil
	})
	d := &s.debates
	d.notBefore = debateOpening
	opening := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	if d.available(opening.Add(-time.Nanosecond)) || !d.available(opening) || !d.available(opening.Add(time.Second)) {
		t.Fatal("한국 시각 경계 오류")
	}
	d.notBefore = time.Now().Add(time.Hour)
	debateDo(t, s, "mac", debateRequest, 503)
	if d.active != 0 || len(d.latest) != 0 {
		t.Fatal("보류 중 토론 생성")
	}
}
