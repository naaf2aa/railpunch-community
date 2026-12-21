package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func kinds(out []Output) string {
	var b []string
	for _, o := range out {
		b = append(b, o.Kind+" "+o.URL+o.Path)
	}
	return strings.Join(b, "\n")
}

// S47 ②: PR은 세 곳의 병합 요청 주소만. pull/new(만들기 안내)는 뺀다
func TestScanPR(t *testing.T) {
	text := "Created https://github.com/acme/app/pull/42 ok\n" +
		"Create a pull request: https://github.com/acme/app/pull/new/feat-x\n" +
		"MR https://gitlab.com/g/sub/proj/-/merge_requests/7.\n" +
		"bb https://bitbucket.org/team/repo/pull-requests/3/overview\n" +
		"files https://github.com/acme/app/pull/42/files\n끝"
	found, _ := scanOutputs(text, time.Now())
	got := kinds(found)
	want := "pr https://github.com/acme/app/pull/42\npr https://gitlab.com/g/sub/proj/-/merge_requests/7\npr https://bitbucket.org/team/repo/pull-requests/3\npr https://github.com/acme/app/pull/42"
	if got != want {
		t.Fatalf("PR이 틀림:\n%s", got)
	}
	if found[0].Title != "#42" {
		t.Fatalf("제목: %q", found[0].Title)
	}
}

// S47 ③: 배포 플랫폼 호스트이거나 같은 줄·앞 2줄에 배포 신호가 있을 때만. 일반 링크는 뺀다
func TestScanDeploy(t *testing.T) {
	text := "see docs https://developer.mozilla.org/en-US/docs/Web\n" +
		"site https://railpun.ch/ko/\n" +
		"https://my-app.pages.dev/\n" +
		"Deployment complete!\n" +
		"  (build 12s)\n" +
		"  https://shop.example.com/\n" +
		"Production: https://www.example.org/app?ref=x#top\n" +
		"three lines later\n" +
		"a\nb\nhttps://later.example.net/\n" +
		"https://claude.ai/artifact/abc\n끝"
	found, _ := scanOutputs(text, time.Now())
	got := kinds(found)
	want := "deploy https://my-app.pages.dev\ndeploy https://shop.example.com\ndeploy https://www.example.org/app"
	if got != want {
		t.Fatalf("배포가 틀림:\n%s", got)
	}
}

// S47 ⑤: userinfo 버림, 쿼리·조각 뗌, 토큰 같은 경로 조각이 있는 배포 주소 버림
func TestCleanURL(t *testing.T) {
	if u := cleanURL("https://user:pw@x.pages.dev/a", true); u != "" {
		t.Fatalf("userinfo가 남음: %q", u)
	}
	if u := cleanURL("https://x.pages.dev/a?token=abc#frag", true); u != "https://x.pages.dev/a" {
		t.Fatalf("쿼리·조각: %q", u)
	}
	if u := cleanURL("https://x.vercel.app/s/"+strings.Repeat("aB3_", 11), true); u != "" {
		t.Fatalf("토큰 조각이 남음: %q", u)
	}
	if u := cleanURL("http://x.pages.dev/", true); u != "" {
		t.Fatalf("http가 통과: %q", u)
	}
	found, _ := scanOutputs("Deployed https://a:b@x.fly.dev/ and https://y.fly.dev/?k=1.\n끝", time.Now())
	if kinds(found) != "deploy https://y.fly.dev" {
		t.Fatalf("스캔에서 비밀 막기: %s", kinds(found))
	}
}

// S47 ⑥: 같은 것은 하나(시각만), 종류마다 20개, 전체 50개
func TestAddOutputLimits(t *testing.T) {
	t0 := time.Unix(1000, 0)
	var list []Output
	list = addOutput(list, Output{Kind: "pr", URL: "https://github.com/a/b/pull/1", At: t0})
	list = addOutput(list, Output{Kind: "pr", URL: "https://github.com/a/b/pull/1", At: t0.Add(time.Hour)})
	if len(list) != 1 || !list[0].At.Equal(t0.Add(time.Hour)) {
		t.Fatalf("중복: %+v", list)
	}
	for i := 0; i < 25; i++ {
		list = addOutput(list, Output{Kind: "deploy", URL: "https://d" + itoaT(i) + ".pages.dev", At: t0.Add(time.Duration(i) * time.Minute)})
	}
	n := 0
	for _, o := range list {
		if o.Kind == "deploy" {
			n++
			if o.URL == "https://d0.pages.dev" {
				t.Fatal("가장 오래된 배포가 남음")
			}
		}
	}
	if n != 20 {
		t.Fatalf("종류 한도: %d", n)
	}
	for _, k := range []string{"file", "artifact"} {
		for i := 0; i < 20; i++ {
			list = addOutput(list, Output{Kind: k, URL: "https://x/" + k + itoaT(i), Path: "", At: t0.Add(time.Duration(100+i) * time.Minute)})
		}
	}
	if len(list) != outTotal {
		t.Fatalf("전체 한도: %d", len(list))
	}
	// 아티팩트: 잘린 주소는 긴 쪽 하나로
	a := addOutput(nil, Output{Kind: "artifact", URL: "https://claude.ai/artifact/ExampleFix", At: t0})
	a = addOutput(a, Output{Kind: "artifact", URL: "https://claude.ai/artifact/ExampleFixture0", At: t0})
	a = addOutput(a, Output{Kind: "artifact", URL: "https://claude.ai/artifact/Examp", At: t0})
	if len(a) != 1 || a[0].URL != "https://claude.ai/artifact/ExampleFixture0" {
		t.Fatalf("아티팩트 합치기: %+v", a)
	}
}

func itoaT(i int) string { return string(rune('a'+i/10)) + string(rune('0'+i%10)) }

// S47 ④: 세션 폴더 안·허용 확장자·50MB 이하·숨김/node_modules 아님·심볼릭 링크로 밖이면 뺀다
func TestOutFile(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	w := func(p string, n int) string {
		full := filepath.Join(dir, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		_ = os.WriteFile(full, make([]byte, n), 0o644)
		return full
	}
	w("dist/report.html", 10)
	w("node_modules/x/a.png", 10)
	w(".build/a.png", 10)
	w("notes.txt", 10)
	_ = os.WriteFile(filepath.Join(out, "secret.png"), []byte("x"), 0o644)
	_ = os.Symlink(filepath.Join(out, "secret.png"), filepath.Join(dir, "link.png"))
	if r := outFile(dir, "dist/report.html"); r != "dist/report.html" {
		t.Fatalf("상대 경로: %q", r)
	}
	if r := outFile(dir, filepath.Join(dir, "dist/report.html")); r != "dist/report.html" {
		t.Fatalf("절대 경로: %q", r)
	}
	for _, p := range []string{"node_modules/x/a.png", ".build/a.png", "notes.txt", "link.png", filepath.Join(out, "secret.png"), "../x.png", "없음.png"} {
		if r := outFile(dir, p); r != "" {
			t.Fatalf("%s가 통과: %q", p, r)
		}
	}
	big := w("big.pdf", 0)
	f, _ := os.OpenFile(big, os.O_WRONLY, 0o644)
	_ = f.Truncate(outFileMax + 1)
	f.Close()
	if r := outFile(dir, "big.pdf"); r != "" {
		t.Fatalf("50MB 넘는 파일이 통과: %q", r)
	}

	// 출력에서 경로 후보 → 확인해 더하기(주소 안의 파일 이름은 후보가 아님)
	s := &Session{Dir: dir}
	s.mu.Lock()
	cands := s.findOutputs([]byte("Wrote dist/report.html and https://x.test/a.png\n끝"))
	s.mu.Unlock()
	if len(cands) != 1 || cands[0] != "dist/report.html" {
		t.Fatalf("후보: %v", cands)
	}
	s.addFiles(cands)
	if kinds(s.Outputs) != "file dist/report.html" {
		t.Fatalf("파일 산출물: %s", kinds(s.Outputs))
	}
}

// S47 ④(b): git이면 시작점 뒤 새로 생긴 결과 파일
func TestNewFilesSince(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	if _, err := gitRun(ctx, dir, nil, nil, "init", "-q"); err != nil {
		t.Skip("git 없음")
	}
	_ = os.WriteFile(filepath.Join(dir, "old.png"), []byte("x"), 0o644)
	base, _, err := saveCheckpoint(dir, "start", "T-1")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "new.png"), []byte("y"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "new.txt"), []byte("y"), 0o644)
	got := newFilesSince(dir, base)
	if strings.Join(got, ",") != "new.png" {
		t.Fatalf("새 파일: %v", got)
	}
}

// S47 ①: 옛 Artifacts는 Outputs로 옮기고, 보관·다시 열기에 이어지고, 보관 문서에 「산출물」
func TestOutputsMigrateArchive(t *testing.T) {
	outs := migrateOutputs(nil, []string{"https://claude.ai/artifact/aaaaaaaaaaaaaaaaaaaaaaaa"}, time.Now())
	if len(outs) != 1 || outs[0].Kind != "artifact" {
		t.Fatalf("옮기기: %+v", outs)
	}
	outs = append(outs, Output{Kind: "pr", URL: "https://github.com/a/b/pull/9", Title: "#9"}, Output{Kind: "file", Path: "dist/r.html"})
	sess := &Session{ID: "s1", Outputs: outs}
	it := itemFrom(sess)
	if len(it.Outputs) != 3 {
		t.Fatalf("보관 복사: %+v", it.Outputs)
	}
	re := &Session{ID: "s1-r1"}
	inheritShelf(re, it)
	if len(re.snapshot().Outputs) != 3 {
		t.Fatalf("다시 열기 이어받기: %+v", re.Outputs)
	}
	doc := outputsDoc(it.Outputs)
	for _, w := range []string{"## 산출물", "[아티팩트 1](https://claude.ai/artifact/", "PR #9: https://github.com/a/b/pull/9", "파일: `dist/r.html`"} {
		if !strings.Contains(doc, w) {
			t.Fatalf("문서에 %q 없음:\n%s", w, doc)
		}
	}
}
