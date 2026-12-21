package main

import (
	"os"
	"path/filepath"
	"testing"
)

// S45: edge.json이 없으면 배포판만 기본 안내 서버(Mac마다 길)에 붙는다.
func TestLoadEdgeConfig(t *testing.T) {
	dir := t.TempDir()
	if c := loadEdgeConfig(dir, "release"); c.URL != "wss://app.railpun.ch/mac/connect" || !c.PerMac {
		t.Fatalf("배포판 기본값이 틀림: %+v", c)
	}
	if c := loadEdgeConfig(dir, "dev"); c.URL != "" {
		t.Fatalf("개발판인데 붙음: %+v", c)
	}
	p := filepath.Join(dir, "edge.json")
	_ = os.WriteFile(p, []byte(`{"url":"wss://x.test/mac/connect"}`), 0o600)
	if c := loadEdgeConfig(dir, "release"); c.URL != "wss://x.test/mac/connect" || c.PerMac {
		t.Fatalf("파일 값을 따르지 않음: %+v", c)
	}
	_ = os.WriteFile(p, []byte(`{"url":""}`), 0o600)
	if c := loadEdgeConfig(dir, "release"); c.URL != "" {
		t.Fatalf("배포판 끄기가 안 됨: %+v", c)
	}
	_ = os.WriteFile(p, []byte(`{`), 0o600)
	if c := loadEdgeConfig(dir, "release"); c.URL != "" {
		t.Fatalf("깨진 파일인데 붙음: %+v", c)
	}
}
