package main

// 앱 알림 중계 문구표(edge/src/pushText.json)가 server 원본(pushGeneric + i18n)과 같은지(감사 ④: 원본은 server 하나).
// 표는 edge/scripts/push-text-gen.mjs가 뽑는다(edge npm test가 먼저 돌림). 다르면 그 스크립트를 다시 돌린다.

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPushTextMatchesEdge(t *testing.T) {
	b, err := os.ReadFile("testdata/pushText.json")
	if err != nil {
		t.Fatal(err)
	}
	var tbl map[string]map[string]string
	if err := json.Unmarshal(b, &tbl); err != nil {
		t.Fatal(err)
	}
	kinds := []string{"ask", "done", "ticket", "device", "health", "other"}
	langs := []string{"ko", "en", "ja", "zh-Hans", "zh-Hant", "es", "fr"}
	if len(tbl) != len(kinds) {
		t.Fatalf("종류 수 %d", len(tbl))
	}
	for _, k := range kinds {
		if len(tbl[k]) != len(langs) {
			t.Fatalf("%s 언어 수 %d", k, len(tbl[k]))
		}
		for _, l := range langs {
			title, body := pushGeneric(l, k)
			if title != "Railpunch" || tbl[k][l] != body {
				t.Errorf("%s/%s: edge %q, server %q", k, l, tbl[k][l], body)
			}
		}
	}
}
