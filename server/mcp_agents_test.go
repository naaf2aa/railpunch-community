package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// 불변식: MCP로 맡겨서 연 세션(깊이 1)은 다시 세션을 만들지 못한다. 맡긴 세션이 maxChildren개 돌면 더 못 맡긴다.
func TestMCPAgentsLimits(t *testing.T) {
	s := &Server{sessions: map[string]*Session{}}
	child := &Session{ID: "c", Project: "default", Agent: "claude", Depth: 1, CreatedBy: "mac"}
	if msg, isErr := s.mcpAgents(child, "railpunch_request", []byte(`{"prompt":"x"}`)); !isErr || !strings.Contains(msg, "다시 만들 수 없습니다") {
		t.Fatalf("깊이 1 세션이 발권했습니다: %q", msg)
	}
	parent := &Session{ID: "p", Project: "default", Agent: "claude", CreatedBy: "mac"}
	for i := 1; i <= maxChildren; i++ {
		id := fmt.Sprintf("k%d", i)
		s.sessions[id] = &Session{ID: id, ReplyTo: "p", Depth: 1}
	}
	if msg, isErr := s.mcpAgents(parent, "railpunch_review", []byte(`{"mode":"work"}`)); !isErr || !strings.Contains(msg, fmt.Sprintf("%d개", maxChildren)) {
		t.Fatalf("맡긴 세션 %d개를 넘었습니다: %q", maxChildren, msg)
	}
	// 결과를 돌려준 세션은 세지 않는다
	s.sessions["k1"].Replied = true
	if msg, _ := s.mcpAgents(parent, "railpunch_review", []byte(`{"mode":"plan"}`)); !strings.Contains(msg, "plan(A안)이 필요") {
		t.Fatalf("돌려준 세션을 셌거나 plan 확인이 없습니다: %q", msg)
	}
}

func checkDerivedID(t *testing.T, id, root string) {
	t.Helper()
	code, ok := strings.CutPrefix(id, root+"-")
	if !ok || len(code) != 4 || strings.Trim(code, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" || !sessionIDOK(id) {
		t.Fatalf("파생 주소 %q (루트 %s)", id, root)
	}
}

func TestDerivedIDRoots(t *testing.T) {
	s := &Server{}
	for old, root := range map[string]string{
		"R-20": "R-20", "R-20-R664-r671": "R-20", "R-20-AB12": "R-20",
		"PA-01-R1": "P-01", "기가-003-검토54": "기-003", "AA-103": "A-103",
		"D-H123-r6": "D-123", "P567-A": "P-567", "custom": "c-01",
		"R-20-" + strings.Repeat("x", 59): "R-20",
	} {
		id, err := s.reserveDerivedID(old)
		if err != nil {
			t.Fatal(err)
		}
		checkDerivedID(t, id, root)
	}
	for _, old := range []string{"R-20", "PA-01", "기가-003", "R-20-R664-r671"} {
		if got := s.reserveSessionID(old); got != old {
			t.Fatalf("입력 번호 %s → %s", old, got)
		}
	}
	if got := s.reserveSessionID("R-20"); got != "R-21" {
		t.Fatalf("예약한 기본 번호와 겹침: %s", got)
	}
}

func TestFreeIDSkipsUsed(t *testing.T) {
	s := &Server{sessions: map[string]*Session{
		"R-20-ZZZZ": {}, "legacy": {ID: "legacy", Meta: json.RawMessage(`{"id":"R-20-0000"}`)},
	}, shelf: &shelf{items: []ShelfItem{
		{ID: "R-20-0001", Status: "archived"}, {ID: "old", Ticket: "R-20-0002", Status: "trash"},
	}}}
	if id := s.reserveSessionID("R-20-0003"); id != "R-20-0003" {
		t.Fatal(id)
	}
	for _, want := range []string{"R-20-0004", "R-20-0005"} {
		id, err := s.reserveDerivedFrom("R-20-R664-r671", codeCount-1)
		if err != nil || id != want {
			t.Fatalf("활성·보관·휴지통·예약 건너뛰기: %s %v", id, err)
		}
	}
	if id := s.reserveSessionID("R-20-0004"); id == "R-20-0004" {
		t.Fatal("기본 발급이 파생 예약을 덮음")
	}
	s.unreserve("R-20-0004")
	if id, err := s.reserveDerivedFrom("R-20", 0); err != nil || id != "R-20-0004" {
		t.Fatalf("예약 해제: %s %v", id, err)
	}
}

func TestFreeIDConcurrent(t *testing.T) {
	s := &Server{}
	ids := make(chan string, 50)
	var wg sync.WaitGroup
	for i := range cap(ids) {
		wg.Go(func() {
			id, err := s.reserveDerivedFrom(fmt.Sprintf("B-42-r%d", i), 42)
			if err != nil {
				t.Error(err)
			}
			ids <- id
		})
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		checkDerivedID(t, id, "B-42")
		if seen[id] {
			t.Fatalf("동시에 고른 번호가 겹쳤습니다: %s", id)
		}
		seen[id] = true
	}
}

func TestFreeIDFull(t *testing.T) {
	s := &Server{reserved: map[string]bool{}}
	for i := range 10000 {
		s.reserved[fmt.Sprintf("C-01-%04d", i)] = true
	}
	if id, err := s.reserveDerivedFrom("C-01", 0); err != nil || id != "C-01-000A" {
		t.Fatalf("숫자 코드가 다 차도 네 자리를 유지: %s %v", id, err)
	}
}

func TestDerivedIDQueueRestore(t *testing.T) {
	old := &easyCard{Queued: true, Ticket: "PA-01-R123-r45", Req: &easyReq{}}
	taken := &easyCard{Queued: true, Ticket: "P-01-0000", Req: &easyReq{}}
	s := &Server{easy: &easyStore{st: easyState{Cards: []*easyCard{old, taken}}},
		shelf: &shelf{items: []ShelfItem{{ID: taken.Ticket, Status: "trash"}}}}
	s.restoreQueuedIDs()
	if !s.reserved[old.Ticket] || old.reissue || !taken.reissue || s.reserved[taken.Ticket] {
		t.Fatalf("대기 번호 복원: %v", s.reserved)
	}
	if id, err := s.reserveDerivedFrom("PA-01", 0); err != nil || id != "P-01-0001" {
		t.Fatalf("대기 번호 충돌 처리: %s %v", id, err)
	}
}

func TestDerivedIDParent(t *testing.T) {
	s, calls := easySrv(t)
	const old = "R-20-R664-r671"
	parent := &Session{ID: old, Project: DefaultID, Agent: "claude", CreatedBy: "mac", CreatedAt: time.Now()}
	s.mu.Lock()
	s.sessions[old] = parent
	s.mu.Unlock()
	for _, name := range []string{"railpunch_request", "railpunch_review", "review"} {
		if name == "review" {
			r := httptest.NewRequest("POST", "/", strings.NewReader(`{"agent":"codex"}`))
			r.SetPathValue("id", old)
			w := httptest.NewRecorder()
			s.review(w, r)
			if w.Code != 200 {
				t.Fatalf("교차 검토: %d %s", w.Code, w.Body)
			}
		} else if msg, bad := s.mcpAgents(parent, name, []byte(`{"prompt":"확인","mode":"plan","plan":"초안"}`)); bad {
			t.Fatal(msg)
		}
		id := (*calls)[len(*calls)-1].id
		checkDerivedID(t, id, "R-20")
		m := metaOf(t, s, id)
		if m["id"] != id || m["parentId"] != old || (name != "railpunch_request" && m["reviewOf"] != old) {
			t.Fatalf("원래 연결 누락: %v", m)
		}
		if name != "review" && s.get(id).snapshot().ReplyTo != old {
			t.Fatal("답장 주소 변경")
		}
	}
	parent.mu.Lock()
	parent.Dir, _ = s.projects.Dir(parent.Project)
	parent.State, parent.Check, parent.handoff.Permission = "idle", &Checkpoint{None: true}, permAsk
	parent.mu.Unlock()
	s.markStopped(parent, time.Now().Add(time.Hour), "완료")
	if s.canRecoverHandoff(parent) {
		t.Fatal("진행 중인 자식과 함께 넘김")
	}
	for _, call := range *calls {
		child := s.get(call.id)
		child.mu.Lock()
		child.Ended = true
		child.mu.Unlock()
	}
	pv, err := s.buildPreview(parent)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.handoff(httptest.NewRequest("POST", "/", nil), parent, pv)
	if err != nil {
		t.Fatal(err)
	}
	checkDerivedID(t, id, "R-20")
	if m := metaOf(t, s, id); m["id"] != id || m["handoffFrom"] != old {
		t.Fatalf("한도 뒤 넘기기 연결 누락: %v", m)
	}
	if s.get(old) != parent || len(s.reserved) != 0 || len(*calls) != 4 {
		t.Fatal("원본 변경·예약 누수·시작 횟수 오류")
	}
}

// 불변식: railpunch_request의 model·effort는 세션 만들기와 같은 길(resolveModel)을 탄다.
// 고른 값은 Codex -m·model_reasoning_effort 인자와 세션 Model로 붙고, 목록 밖 강도·잘못된 이름은 세션을 열지 않고 이유를 돌려준다.
func TestMCPRequestModel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir()) // 실제 계정 캐시로 거르지 않게
	s, _, calls := chromeSrv(t)
	parent := &Session{ID: "p", Project: DefaultID, Agent: "claude", CreatedBy: "mac"}
	req := func(body string) (string, bool) { return s.mcpAgents(parent, "railpunch_request", []byte(body)) }

	msg, isErr := req(`{"prompt":"x","agent":"codex","model":"gpt-6.3-astra","effort":"persistent"}`)
	if isErr || !strings.Contains(msg, "모델: 6.3 astra · persistent.") {
		t.Fatalf("6.3 astra persistent 발권: %v %q", isErr, msg)
	}
	c := (*calls)[len(*calls)-1]
	if got := s.get(c.id).snapshot().Prompt; got != "[p 세션이 맡긴 일] x" {
		t.Fatalf("일반 요청에 객실 지시가 섞임: %q", got)
	}
	joined := strings.Join(c.args, " ")
	if i := slices.Index(c.args, "-m"); i < 0 || i+1 >= len(c.args) || c.args[i+1] != "gpt-6.3-astra" || !strings.Contains(joined, `model_reasoning_effort="persistent"`) {
		t.Fatalf("Codex 인자에 모델·강도가 없습니다: %v", c.args)
	}
	if m := s.get(c.id).snapshot().Model; m == nil || m.By != "user" || m.Model != "gpt-6.3-astra" || m.Effort != "persistent" || m.Short != "6.3 astra" {
		t.Fatalf("세션 Model: %+v", m)
	}

	// 비우면 지금처럼 인자 없이(그 에이전트 기본)
	n := len(*calls)
	if msg, isErr := req(`{"prompt":"x","agent":"codex"}`); isErr || strings.Contains(msg, "모델:") {
		t.Fatalf("모델 없이 발권: %v %q", isErr, msg)
	}
	c = (*calls)[n]
	if slices.Contains(c.args, "-m") || strings.Contains(strings.Join(c.args, " "), "model_reasoning_effort") || s.get(c.id).snapshot().Model != nil {
		t.Fatalf("고르지 않았는데 모델 인자가 붙었습니다: %v", c.args)
	}

	// 목록에 그 모델의 강도 목록이 있으면 그 밖은 거절, 모양이 틀린 이름도 거절. 세션은 열리지 않는다
	n = len(*calls)
	for _, bad := range []string{
		`{"prompt":"x","agent":"codex","model":"gpt-5.6-luna","effort":"persistent"}`,
		`{"prompt":"x","agent":"codex","model":"gpt; rm -rf"}`,
		`{"prompt":"x","agent":"claude","effort":"Turbo"}`,
		`{"prompt":"x","agent":"claude","effort":"persistent"}`,
	} {
		if msg, isErr := req(bad); !isErr || !(strings.Contains(msg, "추론 강도") || strings.Contains(msg, "모델 이름")) {
			t.Fatalf("%s: 거절되지 않았습니다 %v %q", bad, isErr, msg)
		}
	}
	if len(*calls) != n {
		t.Fatalf("거절한 요청으로 세션이 열렸습니다: %d", len(*calls)-n)
	}

	// 전에 거절된 강도는 빼고 열고, 알림 글에 밝힌다(세션 만들기의 effort-remembered와 같음)
	t.Cleanup(func() {
		rejectedModels.Lock()
		delete(rejectedModels.m, [3]string{"codex", "gpt-6.3-astra", "persistent"})
		rejectedModels.Unlock()
	})
	noteRejected("codex", "gpt-6.3-astra", "persistent", time.Now())
	msg, isErr = req(`{"prompt":"x","agent":"codex","model":"gpt-6.3-astra","effort":"persistent"}`)
	c = (*calls)[len(*calls)-1]
	if isErr || !strings.Contains(msg, "전에 거절된 값이라 빼고 열었습니다: persistent.") || strings.Contains(strings.Join(c.args, " "), "model_reasoning_effort") {
		t.Fatalf("기억한 거절: %v %q %v", isErr, msg, c.args)
	}
}
