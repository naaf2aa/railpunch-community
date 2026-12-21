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

// projdirs.json이 깨져도 서버는 켠다: 빈 기록, 깨진 파일은 projdirs.json.broken-<시각>으로, 그 뒤 기억·저장은 평소대로
func TestProjDirsBrokenFile(t *testing.T) {
	f := newDirFix(t)
	state := filepath.Join(f.home, ".hatch")
	if _, _, err := f.reg.RememberDirs(f.proj.ID, []string{filepath.Join(f.home, "other", "data")}, RememberedDir{AddedFrom: "mac"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "projdirs.json"), []byte(`{"shop":[{"path":`), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := loadRegistry(state, f.home, filepath.Join(f.home, "dev"), filepath.Join(f.home, "dev", "기본"))
	if err != nil {
		t.Fatalf("깨진 기록 파일로 켜지지 않음: %v", err)
	}
	reg.testRoots = f.reg.testRoots
	if v, err := reg.DirViews(f.proj.ID); err != nil || len(v) != 0 {
		t.Fatalf("빈 기록이어야 함: %+v %v", v, err)
	}
	if reg.find(f.proj.ID) == nil {
		t.Fatal("프로젝트 목록은 그대로여야 함")
	}
	m, _ := filepath.Glob(filepath.Join(state, "projdirs.json.broken-*"))
	if len(m) != 1 {
		t.Fatalf("깨진 파일 옮김: %v", m)
	}
	if b, _ := os.ReadFile(m[0]); string(b) != `{"shop":[{"path":` {
		t.Fatalf("깨진 파일 내용: %q", b)
	}
	if _, err := os.Stat(filepath.Join(state, "projdirs.json")); !os.IsNotExist(err) {
		t.Fatalf("원래 자리는 비어야 함: %v", err)
	}
	if _, _, err := reg.RememberDirs(f.proj.ID, []string{filepath.Join(f.home, "other", "a")}, RememberedDir{}); err != nil {
		t.Fatal(err)
	}
	reg2, err := loadRegistry(state, f.home, filepath.Join(f.home, "dev"), filepath.Join(f.home, "dev", "기본"))
	if err != nil || len(reg2.dirs[f.proj.ID]) != 1 {
		t.Fatalf("다시 저장한 뒤 읽기: %v %+v", err, reg2.dirs)
	}
}

// GET /api/me: home(끝 / 없음)을 싣고, 허브를 거친 요청(via)에는 싣지 않는다
func TestMeHome(t *testing.T) {
	f := newDirFix(t)
	get := func(via bool) map[string]any {
		r := httptest.NewRequest("GET", "/api/me", nil)
		ctx := context.WithValue(r.Context(), rtcAuthKey{}, "phone1")
		if via {
			ctx = context.WithValue(ctx, viaCtxKey{}, &viaTag{K: "phone", Dev: "p2", Name: "폰"})
		}
		w := httptest.NewRecorder()
		f.s.me(w, r.WithContext(ctx))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	if h, _ := get(false)["home"].(string); h != f.home || strings.HasSuffix(h, "/") {
		t.Fatalf("home: %q (기대 %q)", h, f.home)
	}
	if out := get(true); out["home"] != nil || out["owner"] != true {
		t.Fatalf("via에 home: %v", out)
	}
	f.reg.home = f.home + "/"
	if h, _ := get(false)["home"].(string); h != f.home {
		t.Fatalf("끝 /: %q", h)
	}
}
