package main

// 이지 일꾼 목록(1.4.1): railpunch_request role·card, 카드 보기 role·workers, GET /api/easy/cards/{ticket}/workers,
// 일꾼 끝남·자동 보관·카드 상태 합침, 저장소 결과물 kind done·q.

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func workersGet(s *Server, ticket string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/easy/cards/"+ticket+"/workers", nil)
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
	r.SetPathValue("ticket", ticket)
	w := httptest.NewRecorder()
	s.easyWorkers(w, r)
	return w
}

func TestEasyWorkers(t *testing.T) {
	s, a := easyStarted(t)
	req := func(args string) (string, bool) { return s.mcpCall(a, "railpunch_request", json.RawMessage(args)) }
	if out, bad := req(`{"prompt":"블로그 조사","agent":"claude","role":"조사 담당"}`); bad {
		t.Fatal(out)
	}
	card := s.easy.st.Cards[0].Ticket
	if out, bad := req(`{"prompt":"조사 결과 검토","agent":"codex","role":"검토 담당","card":"` + card + `"}`); bad {
		t.Fatal(out)
	}
	if out, bad := req(`{"prompt":"x","card":"PA-99-R1"}`); !bad {
		t.Fatalf("남의 카드에 붙음: %s", out)
	}
	if out, bad := req(`{"prompt":"x","role":"이십오자가넘는아주긴역할이름입니다정말로길어요아주아주"}`); !bad {
		t.Fatalf("긴 role: %s", out)
	}
	if n := len(s.easy.st.Cards); n != 1 {
		t.Fatalf("일꾼이 새 카드가 됨: 카드 %d장", n)
	}
	c := s.easy.st.Cards[0]
	if len(c.Workers) != 1 || c.Workers[0].Role != "검토 담당" || c.Role != "조사 담당" {
		t.Fatalf("카드 일꾼 %+v role %q", c.Workers, c.Role)
	}
	reviewer := s.get(c.Workers[0].Ticket)
	if prompt := reviewer.snapshot().Prompt; !strings.Contains(prompt, "조사 결과 검토") || !strings.Contains(prompt, "검토 결과나 파일 없는 답변은 줄이지 않는다") {
		t.Fatalf("검토 담당에게 전체 검토 결과를 요청하지 않음: %q", prompt)
	}
	first := s.get(card)

	// 카드 보기: role·workers, 첫 일꾼이 끝나도 검토 일꾼이 일하면 working
	doneQuiet(s, first, time.Minute, true)
	reviewer.mu.Lock()
	reviewer.State = "working"
	reviewer.mu.Unlock()
	s.easy.mu.Lock()
	v := s.easyViewLocked(c)
	s.easy.mu.Unlock()
	if v.Role != "조사 담당" || v.Workers != 2 || v.State != "working" {
		t.Fatalf("카드 보기 %+v", v)
	}
	w := workersGet(s, card)
	var out struct {
		Card    easyCardView     `json:"card"`
		Workers []easyWorkerView `json:"workers"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || len(out.Workers) != 2 || out.Workers[1].ID != reviewer.ID || out.Workers[0].Role != "조사 담당" || out.Workers[0].State != "done" || out.Workers[1].Ticket != reviewer.ID || out.Workers[1].State != "working" || out.Workers[1].Agent != "codex" {
		t.Fatalf("일꾼 목록 %d %s", w.Code, w.Body)
	}
	if w := workersGet(s, "PA-01-R000"); w.Code != 404 {
		t.Fatalf("없는 카드 %d", w.Code)
	}

	// 검토 일꾼이 끝나면 끝남 기록, 30분 뒤 둘 다 자동 보관, 목록에 shelved
	s.easyOnStop(reviewer, "검토 끝: 고칠 것 없음.")
	if _, wk := s.easy.workerLocked(reviewer.ID); wk.DoneAt.IsZero() || wk.DoneText != "검토 끝: 고칠 것 없음." {
		t.Fatalf("일꾼 끝남 %+v", wk)
	}
	doneQuiet(s, first, easyShelfIdle+time.Minute, true)
	reviewer.mu.Lock()
	reviewer.State, reviewer.StateAt, reviewer.Replied = "idle", time.Now().Add(-easyShelfIdle-time.Minute), true
	reviewer.mu.Unlock()
	s.easyShelfOnce(time.Now())
	if !shelved(s, first.ID) || !shelved(s, reviewer.ID) {
		t.Fatal("카드·일꾼이 자동 보관되지 않음")
	}
	_ = json.Unmarshal(workersGet(s, card).Body.Bytes(), &out)
	if !out.Workers[0].Shelved || !out.Workers[1].Shelved || out.Workers[1].State != "done" {
		t.Fatalf("보관 뒤 일꾼 목록 %+v", out.Workers)
	}

	// 저장소 kind done: 끝난 일 줄, q 찾기
	done := storeOuts(t, s, "?kind=done")
	if len(done) != 1 || done[0].Ticket != card || !done[0].Shelved || done[0].Title == "" || done[0].Workers != 2 {
		t.Fatalf("끝난 일 줄 %+v", done)
	}
	if o := storeOuts(t, s, "?kind=done&q=없는말"); len(o) != 0 {
		t.Fatal("q 거르기")
	}
}

// 감사 검토 nit ②: 붙일 카드가 그 사이 사라졌으면 새 카드로 넣는다(어디에도 없는 세션이 생기지 않게)
func TestEasyAddWorkerMissingCard(t *testing.T) {
	s, _ := easyStarted(t)
	s.easyAddWorker("PA-01-R404", &easyWorker{Ticket: "PA-01-R777", Role: "검토 담당", Agent: "codex", Project: DefaultID, CreatedAt: time.Now()}, "검토")
	s.easy.mu.Lock()
	c := s.easy.cardLocked("PA-01-R777")
	inChat := s.easy.cardInChatLocked("PA-01-R777")
	s.easy.mu.Unlock()
	if c == nil || c.Role != "검토 담당" || c.Title != "검토" || !inChat {
		t.Fatalf("사라진 카드의 일꾼이 새 카드로 들어가지 않음: %+v (대화 %v)", c, inChat)
	}
}
