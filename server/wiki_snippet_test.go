package main

import (
	"strings"
	"testing"
)

func TestWikiSnippet(t *testing.T) {
	body := "# 제목\n\n첫 줄\n앞 줄\n여기에 Railpunch 서버와 railpunch 웹\n뒤 줄\n끝"
	sn, hits := wikiSnippet(body, "railpunch")
	if sn != "앞 줄\n여기에 Railpunch 서버와 railpunch 웹\n뒤 줄" {
		t.Fatalf("조각이 틀림: %q", sn)
	}
	r := []rune(sn)
	if len(hits) != 2 {
		t.Fatalf("맞은 자리 수: %v", hits)
	}
	for _, h := range hits {
		if got := strings.ToLower(string(r[h[0]:h[1]])); got != "railpunch" {
			t.Fatalf("자리가 어긋남: %v → %q", h, got)
		}
	}
	// 긴 줄: 240자 안, 맞은 말이 보이고 앞뒤 … 표시
	long := strings.Repeat("가", 400) + "찾는말" + strings.Repeat("나", 400)
	sn, hits = wikiSnippet("위\n"+long+"\n아래", "찾는말")
	r = []rune(sn)
	if len(r) > snippetMax+2 || !strings.HasPrefix(sn, "…") || !strings.HasSuffix(sn, "…") || len(hits) != 1 || string(r[hits[0][0]:hits[0][1]]) != "찾는말" {
		t.Fatalf("긴 줄 조각이 틀림: len=%d hits=%v", len(r), hits)
	}
	// 첫 줄에서 맞음: 앞 줄 없음. 빈 앞뒤 줄은 뺀다
	sn, hits = wikiSnippet("찾는말 처음\n\n다음", "찾는말")
	if sn != "찾는말 처음" || len(hits) != 1 || hits[0] != [2]int{0, 3} {
		t.Fatalf("첫 줄 조각: %q %v", sn, hits)
	}
	// 제목만 맞음: 첫 두 줄, hits 없음
	sn, hits = wikiSnippet("# 머리\n\n본문 하나\n본문 둘\n본문 셋", "없는말")
	if sn != "# 머리\n본문 하나" || hits != nil {
		t.Fatalf("제목만 맞은 조각: %q %v", sn, hits)
	}
}

// 불변식: 화면 찾기 결과에는 조각이 붙고, 읽을 수 없는 노트(canRead false)는 본문 조각이 붙지 않는다.
func TestWikiSearchSnippetRule(t *testing.T) {
	wk := &Wiki{root: t.TempDir()}
	if _, err := wk.write("p", "열린 노트", "앞\n비밀 아닌 말 찾기\n뒤", "나"); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.write("p", "찾기 잠긴 노트", "잠긴 본문 찾기", "나"); err != nil {
		t.Fatal(err)
	}
	list := wk.searchFor("p", "찾기", func(_, title string) bool { return title != "찾기 잠긴 노트" })
	got := map[string]WikiNote{}
	for _, n := range list {
		got[n.Title] = n
	}
	if n := got["열린 노트"]; !strings.Contains(n.Snippet, "찾기") || len(n.Hits) != 1 {
		t.Fatalf("열린 노트 조각이 없음: %+v", n)
	}
	if n, ok := got["찾기 잠긴 노트"]; !ok || n.Snippet != "" || n.Hits != nil {
		t.Fatalf("잠긴 노트에 조각이 붙음(또는 제목 찾기에서 빠짐): %+v", n)
	}
	if list := wk.search("p", ""); len(list) != 2 || list[0].Snippet != "" {
		t.Fatal("찾는 말이 없으면 조각도 없어야 함")
	}
}
