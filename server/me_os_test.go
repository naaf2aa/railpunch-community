package main

import (
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"testing"
)

// /api/me는 호스트 OS를 싣는다(R35 B7). 웹이 휴대폰·허브 화면에서도 셸 선택지와 OS 문구를 정한다.
func TestMeCarriesHostOS(t *testing.T) {
	s := &Server{}
	w := httptest.NewRecorder()
	s.me(w, httptest.NewRequest("GET", "/api/me", nil))
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("json: %v (%s)", err, w.Body.String())
	}
	if out["os"] != runtime.GOOS {
		t.Fatalf("os = %v, want %s", out["os"], runtime.GOOS)
	}
	if out["owner"] != true {
		t.Fatalf("owner = %v", out["owner"])
	}
}
