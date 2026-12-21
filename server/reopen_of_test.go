package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func metaOf(t *testing.T, s *Server, id string) map[string]any {
	t.Helper()
	x := s.get(id)
	if x == nil {
		t.Fatalf("세션 %s 없음", id)
	}
	var m map[string]any
	if err := json.Unmarshal(x.snapshot().Meta, &m); err != nil {
		t.Fatalf("%s meta: %v", id, err)
	}
	return m
}

// 다시 연 세션 meta에 reopenOf = 바로 앞 번호. 보관함 다시 열기·relaunch, 두 번 다시 열기, meta 없음·null.
func TestReopenOfMeta(t *testing.T) {
	s, _, _ := chromeSrv(t)
	dir := t.TempDir()
	shelfReopen := func(id string) string {
		r := httptest.NewRequest("POST", "/api/shelf/"+id+"/reopen", strings.NewReader(`{}`))
		r.SetPathValue("id", id)
		r.SetPathValue("act", "reopen")
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		w := httptest.NewRecorder()
		s.shelfAction(w, r)
		var out struct{ ID string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID == "" {
			t.Fatalf("%s 다시 열기: %d %s", id, w.Code, w.Body)
		}
		if x := s.get(out.ID); x == nil || x.handoff.Permission != permAsk {
			t.Fatal("다시 연 세션에 인계 권한 누락")
		}
		return out.ID
	}
	relaunch := func(id string) string {
		r := httptest.NewRequest("POST", "/api/sessions/"+id+"/relaunch", strings.NewReader(`{}`))
		r.SetPathValue("id", id)
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, "mac"))
		w := httptest.NewRecorder()
		s.relaunchSession(w, r)
		var out struct{ ID string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID == "" {
			t.Fatalf("%s relaunch: %d %s", id, w.Code, w.Body)
		}
		return out.ID
	}
	s.shelf.mu.Lock()
	s.shelf.items = append(s.shelf.items,
		ShelfItem{ID: "A-01", Ticket: "A-01", Title: "meta 없음", Project: DefaultID, Agent: "claude", ClaudeSID: "sid-a", Status: "archived", Dir: dir},
		ShelfItem{ID: "B-01-r5", Ticket: "B-01-r5", Project: DefaultID, Agent: "claude", ClaudeSID: "sid-b", Status: "archived", Dir: dir,
			Meta: json.RawMessage(`{"id":"B-01-r5","text":"두 번째","reopenOf":"B-01","parent":"P-01"}`)},
		ShelfItem{ID: "C-01", Ticket: "C-01", Project: DefaultID, Agent: "claude", ClaudeSID: "sid-c", Status: "archived", Dir: dir, Meta: json.RawMessage(`null`)},
	)
	s.shelf.mu.Unlock()

	a := shelfReopen("A-01")
	if m := metaOf(t, s, a); m["reopenOf"] != "A-01" || m["id"] != a || m["text"] != "meta 없음" {
		t.Fatalf("meta 없던 항목: %v", m)
	}
	b := shelfReopen("B-01-r5")
	checkDerivedID(t, b, "B-01")
	if m := metaOf(t, s, b); m["reopenOf"] != "B-01-r5" || m["id"] != b || m["parent"] != "P-01" || m["text"] != "두 번째" {
		t.Fatalf("두 번 다시 연 항목(바로 앞 번호만, 다른 값 그대로): %v", m)
	}
	c := shelfReopen("C-01") // null meta도 넘어지지 않고 연다
	if m := metaOf(t, s, c); m["id"] != c || m["reopenOf"] != "C-01" {
		t.Fatal("null meta 다시 열기 실패")
	}

	// relaunch: 쉬는 세션 → 새 번호, 그 새 번호를 다시 relaunch → 바로 앞(첫 새 번호)만
	s.mu.Lock()
	s.sessions["D-01"] = &Session{ID: "D-01", Project: DefaultID, Agent: "claude", State: "idle", ClaudeSID: "sid-d", Dir: dir, CreatedAt: time.Now(),
		Meta: json.RawMessage(`{"id":"D-01","text":"이전 일"}`), subs: map[chan struct{}]struct{}{}, term: &fakeTerm{}}
	s.mu.Unlock()
	d1 := relaunch("D-01")
	if m := metaOf(t, s, d1); m["reopenOf"] != "D-01" || m["id"] != d1 {
		t.Fatalf("relaunch: %v", m)
	}
	x := s.get(d1)
	x.mu.Lock()
	x.State = "idle"
	x.mu.Unlock()
	d2 := relaunch(d1)
	checkDerivedID(t, d1, "D-01")
	checkDerivedID(t, d2, "D-01")
	if m := metaOf(t, s, d2); m["reopenOf"] != d1 || d2 == d1 {
		t.Fatalf("두 번 relaunch: %s → %v", d1, m)
	}
	for id, root := range map[string]string{b: "B-01", d2: "D-01"} {
		raw, _, ok := liteMeta(s.get(id).snapshot().Meta)
		var m struct{ ReopenAncestors []string }
		if !ok || json.Unmarshal(raw, &m) != nil || len(m.ReopenAncestors) != 1 || m.ReopenAncestors[0] != root {
			t.Fatalf("여러 번 다시 열기에서 이전 연결이 사라짐: %s", raw)
		}
	}
}

func TestReopenLifetimeRestore(t *testing.T) {
	r := sessRec{ID: "D-01-TEST", Agent: "codex", Dir: t.TempDir(), HookToken: "mock", CodexSID: codexTestSID, State: "working",
		Meta: json.RawMessage(`{"id":"D-01-TEST","reopenOf":"D-01","permission":"auto-edit"}`)}
	x := resumeSession(r)
	x.Exited = false // 실제 보관 프로세스 없이 복구
	if x.handoff.Permission != permAsk || !x.autoConfigurableLocked() || x.handoff.AutoContext {
		t.Fatal("이전 판에서 다시 연 세션의 수명 설정")
	}
	r.Handoff.Permission = permAgentDefault
	if resumeSession(r).handoff.Permission != permAgentDefault {
		t.Fatal("기존 권한 변경")
	}
	r.Handoff.Permission = ""
	r.Meta = json.RawMessage(`{"id":"D-01-TEST","permission":"auto-edit"}`)
	if resumeSession(r).handoff.Permission != "" {
		t.Fatal("다시 열지 않은 세션의 권한 변경")
	}
}
