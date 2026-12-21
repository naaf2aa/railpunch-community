package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 관문 켜고 끄기(decide_switch.go): 이 Mac 화면만 바꾸고, 휴대폰·위성 경유·hook·이름 없는 쪽은 403.
func TestDecideSwitchMacOnly(t *testing.T) {
	s, _, _ := newDecideServer(t)
	for _, actor := range []string{"", "device:phone1", "device:master1", "hook:R-1"} {
		w := httptest.NewRecorder()
		s.decideSwitchPost(w, secReq("POST", "/api/decide/switch", `{"on":false}`, actor, nil))
		if w.Code != 403 {
			t.Errorf("%q가 관문을 끔: %d", actor, w.Code)
		}
	}
	if s.decideGateOff() != nil {
		t.Fatal("403 뒤에 꺼짐")
	}
	// hook 토큰은 사람 경로(s.auth)에서 401(TestSec120HookTokenNotScreen과 같은 판정)
	s.token = strings.Repeat("a", 48)
	s.origins = map[string]bool{}
	r := httptest.NewRequest("POST", "/api/decide/switch", strings.NewReader(`{"on":false}`))
	r.Header.Set("Authorization", "Bearer tok") // 세션 hook 토큰
	w := httptest.NewRecorder()
	s.auth(s.decideSwitchPost)(w, r)
	if w.Code != 401 || s.decideGateOff() != nil {
		t.Fatalf("hook 토큰으로 끔: %d", w.Code)
	}
}

func TestDecideSwitchOffPassesAndPersists(t *testing.T) {
	s, sess, _ := newDecideServer(t)
	c, out := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{"on":false,"client":"app"}`))
	if c != 200 || out["on"] != false || out["by"] != "mac · Mac 앱 창" {
		t.Fatalf("끄기: %d %v", c, out)
	}
	// 꺼진 동안 규칙에 걸린 호출은 막지 않는다(빈 200), 결정도 만들지 않는다
	resp := <-hookPost(s, sess, context.Background(), rmHook)
	if resp.Code != 200 || resp.Body.Len() != 0 || sess.decideHold.Load() != nil {
		t.Fatalf("꺼짐인데 막음: %d %q", resp.Code, resp.Body.String())
	}
	// 휴대폰은 상태를 볼 수 있다(바꾸지는 못함)
	if _, out := postJSON(t, s.decideSwitchGet, devReq("GET", "/api/decide/switch", "")); out["on"] != false {
		t.Fatalf("휴대폰 보기: %v", out)
	}
	// 다시 읽어도(서버 다시 켜기) 꺼짐 유지
	b, err := os.ReadFile(filepath.Join(s.state, "decide.json"))
	if err != nil || !strings.Contains(string(b), `"off"`) {
		t.Fatalf("decide.json에 off 없음: %v %s", err, b)
	}
	st2 := &decideState{byID: map[string]*decision{}, path: filepath.Join(s.state, "decide.json")}
	st2.load()
	if st2.f.Off == nil {
		t.Fatal("다시 읽은 뒤 켜짐으로 돌아감")
	}
	// 다시 켜면 막는다
	if c, out := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{"on":true}`)); c != 200 || out["on"] != true {
		t.Fatalf("켜기: %d %v", c, out)
	}
	ctx, cancel := context.WithCancel(context.Background())
	held := hookPost(s, sess, ctx, rmHook)
	waitDecision(t, sess)
	cancel()
	<-held
}

// 파일을 못 읽으면 켜짐(꺼짐 값이 남아 있어도), 바꾸기도 503
func TestDecideSwitchBadFileStaysOn(t *testing.T) {
	s, _, _ := newDecideServer(t)
	if c, _ := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{"on":false}`)); c != 200 {
		t.Fatal("끄기")
	}
	st := s.decideSt()
	st.mu.Lock()
	st.bad = true
	st.mu.Unlock()
	if s.decideGateOff() != nil {
		t.Fatal("못 읽은 파일인데 꺼짐")
	}
	if c, _ := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{"on":false}`)); c != 503 {
		t.Fatalf("못 읽은 파일인데 바꿈: %d", c)
	}
	// 형식이 틀린 몸통은 400(on 없음)
	st.mu.Lock()
	st.bad = false
	st.mu.Unlock()
	if c, _ := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{}`)); c != 400 {
		t.Fatalf("on 없는 몸통: %d", c)
	}
}

// 저장이 실패하면(500) 메모리 값도 바꾸기 전 그대로: 끈 상태에서 켜기 실패 → 꺼짐 유지, 켠 상태에서 끄기 실패 → 켜짐 유지
func TestDecideSwitchSaveFailKeepsState(t *testing.T) {
	s, _, _ := newDecideServer(t)
	if c, _ := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{"on":false}`)); c != 200 {
		t.Fatal("끄기")
	}
	st := s.decideSt()
	st.mu.Lock()
	good := st.path
	st.path = "/dev/null/x/decide.json"
	st.mu.Unlock()
	if c, _ := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{"on":true}`)); c != 500 {
		t.Fatalf("저장 실패인데 %d", c)
	}
	if s.decideGateOff() == nil {
		t.Fatal("켜기 저장 실패 뒤 메모리가 켜짐(파일은 꺼짐)")
	}
	st.mu.Lock()
	st.path = good
	st.mu.Unlock()
	if c, _ := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{"on":true}`)); c != 200 {
		t.Fatal("켜기")
	}
	st.mu.Lock()
	st.path = "/dev/null/x/decide.json"
	st.mu.Unlock()
	if c, _ := postJSON(t, s.decideSwitchPost, macReq("POST", "/api/decide/switch", `{"on":false}`)); c != 500 {
		t.Fatalf("저장 실패인데 %d", c)
	}
	if s.decideGateOff() != nil {
		t.Fatal("끄기 저장 실패 뒤 메모리가 꺼짐")
	}
}

// 세션이 도구로 스위치 경로를 부르면 관문 건드리기에 걸린다
func TestDecideSwitchRuleCatchesCurl(t *testing.T) {
	in, _ := json.Marshal(map[string]string{"command": `curl -X POST -d '{"on":false}' http://127.0.0.1:4317/api/decide/switch`})
	hits := decideCheck("Bash", in, "/tmp", "")
	ok := false
	for _, h := range hits {
		ok = ok || h.ID == "gate"
	}
	if !ok {
		t.Fatalf("스위치 경로 curl이 안 걸림: %+v", hits)
	}
}
