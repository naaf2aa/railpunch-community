package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSafeUploadName(t *testing.T) {
	for in, want := range map[string]string{
		"../../etc/passwd": "passwd",
		".hidden.png":      "hidden.png",
		"가격표 사진.png":       "가격표_사진.png",
		"":                 "file",
		"a\\..\\b.jpg":     "b.jpg",
	} {
		if got := safeUploadName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestUploadChunks(t *testing.T) {
	dir := t.TempDir()
	s := &Server{uploads: &uploads{root: filepath.Join(dir, "첨부"), open: map[string]*upload{}}}
	post := func(actor string, body map[string]any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/uploads", bytes.NewReader(b))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		w := httptest.NewRecorder()
		s.uploadHandler(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 100)...)
	enc := base64.StdEncoding.EncodeToString

	c, out := post("a", map[string]any{"name": "../shot.png", "data": enc(png[:50])})
	if c != 200 {
		t.Fatalf("첫 조각 %d", c)
	}
	id := out["id"].(string)
	if c, _ := post("b", map[string]any{"id": id, "data": enc(png[50:]), "last": true}); c != 404 {
		t.Fatalf("다른 사람이 이어 보냈는데 %d", c)
	}
	c, out = post("a", map[string]any{"id": id, "data": enc(png[50:]), "last": true})
	if c != 200 {
		t.Fatalf("마지막 조각 %d", c)
	}
	p := out["path"].(string)
	if !strings.HasPrefix(p, s.uploads.root) || !strings.HasSuffix(p, "-shot.png") {
		t.Fatalf("경로 %s", p)
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, png) {
		t.Fatalf("내용이 다름 %d", len(got))
	}
	if c, _ := post("a", map[string]any{"id": id, "data": enc(png), "last": true}); c != 404 {
		t.Fatalf("끝난 첨부에 또 보냈는데 %d", c)
	}
}

// S31: 이미지가 아닌 파일도 받고(0600), 묶음(group)·폴더 안 경로(rel)로 폴더 모양을 지키며, 합계·개수 한도와 위험한 경로를 막는다.
func TestUploadFilesAndFolders(t *testing.T) {
	dir := t.TempDir()
	s := &Server{uploads: newUploads(dir)}
	post := func(actor string, body map[string]any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/uploads", bytes.NewReader(b))
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		w := httptest.NewRecorder()
		s.uploadHandler(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	enc := base64.StdEncoding.EncodeToString

	// 텍스트 파일 하나
	c, out := post("a", map[string]any{"name": "메모.txt", "data": enc([]byte("hello")), "last": true})
	if c != 200 {
		t.Fatalf("텍스트 %d %v", c, out)
	}
	p := out["path"].(string)
	fi, _ := os.Stat(p)
	if got, _ := os.ReadFile(p); string(got) != "hello" || fi.Mode().Perm() != 0o600 || !strings.HasSuffix(p, "-메모.txt") {
		t.Fatalf("저장이 틀림 %s %v", p, fi.Mode().Perm())
	}

	// 폴더 묶음: rel 모양 그대로, 응답에 묶음 폴더
	c, out = post("a", map[string]any{"name": "a.go", "group": "g-1", "rel": "proj/src/a.go", "data": enc([]byte("package a")), "last": true})
	if c != 200 {
		t.Fatalf("묶음 %d %v", c, out)
	}
	gp, _ := out["groupPath"].(string)
	if gp == "" || filepath.Base(gp) != "g-1" || out["path"] != filepath.Join(gp, "proj", "src", "a.go") {
		t.Fatalf("묶음 경로 %v", out)
	}
	if c, _ := post("a", map[string]any{"name": "a.go", "group": "g-1", "rel": "proj/src/a.go", "data": enc([]byte("x")), "last": true}); c != 409 {
		t.Fatalf("같은 경로 두 번 %d", c)
	}

	// 위험한 rel·묶음 id
	for _, rel := range []string{"../x.txt", "proj/../../x", "/etc/passwd", ".ssh/id", "a/.git/config", "a//b", strings.Repeat("d/", 9) + "f"} {
		if c, _ := post("a", map[string]any{"name": "x", "group": "g-2", "rel": rel, "data": enc([]byte("x")), "last": true}); c != 400 {
			t.Fatalf("rel %q를 받음 %d", rel, c)
		}
	}
	if c, _ := post("a", map[string]any{"name": "x", "rel": "a/b.txt", "data": enc([]byte("x")), "last": true}); c != 400 {
		t.Fatalf("묶음 없는 rel을 받음 %d", c)
	}
	if c, _ := post("a", map[string]any{"name": "x", "group": "../g", "data": enc([]byte("x")), "last": true}); c != 400 {
		t.Fatalf("이상한 묶음 id를 받음 %d", c)
	}

	// 한도: 합계 100MB(조각 256KB씩 쌓다가 넘으면 400), 개수 200
	s.uploads.groups["a\x00g-big"] = &upGroup{dir: filepath.Join(s.uploads.root, "2026-12", "g-big"), bytes: groupMaxBytes - 10, at: time.Now()}
	c, out = post("a", map[string]any{"name": "big.bin", "group": "g-big", "data": enc(bytes.Repeat([]byte{1}, 100))})
	if c != 400 {
		t.Fatalf("합계 넘음 %d %v", c, out)
	}
	s.uploads.groups["a\x00g-many"] = &upGroup{dir: filepath.Join(s.uploads.root, "2026-12", "g-many"), files: groupMaxFiles, at: time.Now()}
	if c, _ := post("a", map[string]any{"name": "n.txt", "group": "g-many", "data": enc([]byte("x")), "last": true}); c != 400 {
		t.Fatalf("개수 넘음 %d", c)
	}
	// 다른 보낸 쪽의 같은 묶음 id는 따로 센다
	if c, _ := post("b", map[string]any{"name": "n.txt", "group": "g-many", "data": enc([]byte("x")), "last": true}); c == 400 {
		t.Fatal("다른 보낸 쪽 묶음이 섞임")
	}
	if got := s.uploads.groups["a\x00g-big"]; got.bytes != groupMaxBytes-10 || got.files != 0 { // 넣었다가 버린 파일 하나는 개수에서도 빠진다
		t.Fatalf("버린 파일이 합계에 남음 %+v", got)
	}
}
