package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTextPreviewEncoding(t *testing.T) {
	for _, b := range [][]byte{{0xff, 0xfe, 0x41}, {0, 0}, {0x80}, {0xff, 0xfe, 0, 0xd8}, {0xfe, 0xff, 0xdc, 0}, {0xff, 0xfe, 0, 0}, {0xfe, 0xff, 0xd8, 0, 0, 65}} {
		if _, ok := previewText(b); ok {
			t.Errorf("binary accepted: %x", b)
		}
	}
	for _, order := range []binary.ByteOrder{nil, binary.LittleEndian, binary.BigEndian} {
		home := t.TempDir()
		dir := filepath.Join(home, "proj")
		reg, err := loadRegistry(home, home, home, dir)
		if err != nil {
			t.Fatal(err)
		}
		s := &Server{projects: reg}
		file := filepath.Join(dir, "a.txt")
		text := "레일펀치 1651\r\n🚆"
		if err = os.WriteFile(file, encodeText(text, order), 0600); err != nil {
			t.Fatal(err)
		}
		request := func(method string, body []byte) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, "/?path=a.txt", bytes.NewReader(body))
			r.SetPathValue("id", DefaultID)
			w := httptest.NewRecorder()
			s.fsFile(w, r)
			return w
		}
		w := request("GET", nil)
		var v struct {
			Text  string
			Mtime int64
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Text != text {
			t.Fatal(w.Body.String())
		}
		body, _ := json.Marshal(map[string]any{"text": text + "완료", "mtime": v.Mtime})
		if w = request("PUT", body); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		if b, err := os.ReadFile(file); err != nil || !bytes.Equal(b, encodeText(text+"완료", order)) {
			t.Fatal("encoding changed", err)
		}
	}
}

func TestUTF16OutputPreview(t *testing.T) {
	s, dir, _ := outAPIServer(t)
	name := "result.txt"
	const text = "레일펀치 1651"
	b := []byte{0xff, 0xfe, 0x08, 0xb8, 0x7c, 0xc7, 0x80, 0xd3, 0x58, 0xce, 32, 0, 49, 0, 54, 0, 53, 0, 49, 0}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
		t.Fatal(err)
	}
	sess := s.sessions["R-1"]
	sess.Outputs = append(sess.Outputs, Output{Kind: "file", Path: name})
	w := getFile(s, "device:abc", "R-1", "path=result.txt&as=json")
	var v struct{ Text string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Text != text {
		t.Fatal(w.Code, w.Body.String())
	}
}
