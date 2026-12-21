package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// 권한 요청 훅(?wait=1)은 결정이 아니면 빈 몸통(Codex는 모르는 JSON·글을 실패로 보고 오류 줄을 띄운다, 검토)
func TestPermHookEmptyBody(t *testing.T) {
	s, _, _ := codexPermServer(t)
	post := func(q, tok, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/hook/C-01"+q, strings.NewReader(body))
		r.SetPathValue("id", "C-01")
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		s.hook(w, r)
		return w
	}
	cases := []struct{ name, tok, body string }{
		{"질문 없는 질문 도구", "tok", `{"hook_event_name":"PermissionRequest","tool_name":"AskUserQuestion","tool_input":{}}`},
		{"기다림 아닌 사건", "tok", `{"hook_event_name":"Stop"}`},
		{"토큰 틀림", "bad", `{"hook_event_name":"PermissionRequest","tool_name":"shell"}`},
		{"형식 틀림", "tok", `{`},
	}
	for _, c := range cases {
		if w := post("?wait=1", c.tok, c.body); w.Body.Len() != 0 {
			t.Fatalf("%s: 권한 요청 훅 몸통이 비지 않음: %d %q", c.name, w.Code, w.Body.String())
		}
	}
	if w := post("?wait=1", "bad", `{}`); w.Code != 401 {
		t.Fatalf("토큰 틀림 상태 번호: %d", w.Code)
	}
	// 상태 훅(몸통을 버림)은 예전 그대로
	if w := post("", "tok", `{"hook_event_name":"Stop"}`); !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("상태 훅 답이 바뀜: %q", w.Body.String())
	}
}
