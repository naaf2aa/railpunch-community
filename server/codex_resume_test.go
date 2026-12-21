package main

// 「Codex를 Claude만큼」 7(1.2.0): 보관한 Codex 세션을 codex resume <uuid>로 다시 연다.
// 대화 번호는 uuid 꼴만(보관함 파일을 거쳐 온 값이라 다시 봄), 원문 경로는 ~/.codex/sessions 아래 .jsonl만, Chrome 칸은 무시.

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const codexTestSID = "0199a1b2-c3d4-4e5f-8a9b-0c1d2e3f4a5b"

// codexTestHome: 시험용 CODEX_HOME과 그 sessions 아래 원문 하나.
func codexTestHome(t *testing.T) (trans string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir()) // macOS /var → /private/var: 원문 검사는 링크를 풀어 같은 경로만 받는다
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "sessions", "2026", "12", "10")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	trans = filepath.Join(dir, "rollout-"+codexTestSID+".jsonl")
	if err := os.WriteFile(trans, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return trans
}

func shelfReopen(s *Server, id, actor, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/shelf/"+id+"/reopen", strings.NewReader(body))
	r.SetPathValue("id", id)
	r.SetPathValue("act", "reopen")
	r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	w := httptest.NewRecorder()
	s.shelfAction(w, r)
	return w
}

func TestCodexReopen(t *testing.T) {
	old := codexScreenOK
	codexScreenOK = func(resume bool) bool { return resume }
	t.Cleanup(func() { codexScreenOK = old })
	trans := codexTestHome(t)
	s, _, calls := chromeSrv(t)
	outside := filepath.Join(t.TempDir(), "x.jsonl") // sessions 밖
	_ = os.WriteFile(outside, []byte("{}\n"), 0o600)
	s.shelf.mu.Lock()
	s.shelf.items = append(s.shelf.items,
		ShelfItem{ID: "cx", Ticket: "D-02", Project: DefaultID, Agent: "codex", CodexSID: codexTestSID, TransPath: trans, Status: "archived", Dir: t.TempDir()},
		ShelfItem{ID: "cx-out", Ticket: "D-03", Project: DefaultID, Agent: "codex", CodexSID: codexTestSID, TransPath: outside, Status: "archived", Dir: t.TempDir()},
		ShelfItem{ID: "cx-none", Ticket: "D-04", Project: DefaultID, Agent: "codex", Status: "archived", Dir: t.TempDir()},
		ShelfItem{ID: "cx-opt", Ticket: "D-05", Project: DefaultID, Agent: "codex", CodexSID: "--dangerously-bypass-approvals-and-sandbox", Status: "archived", Dir: t.TempDir()},
		ShelfItem{ID: "cx-name", Ticket: "D-06", Project: DefaultID, Agent: "codex", CodexSID: "my thread; rm -rf ~", Status: "archived", Dir: t.TempDir()},
		ShelfItem{ID: "sh", Ticket: "D-07", Project: DefaultID, Agent: "zsh", Status: "archived", Dir: t.TempDir()},
	)
	s.shelf.mu.Unlock()

	// Codex: chrome:true를 보내도 무시, codex resume <codexArgs…> <uuid>
	w := shelfReopen(s, "cx", "mac", `{"chrome":true}`)
	if w.Code != 200 || len(*calls) != 1 {
		t.Fatalf("Codex 다시 열기: %d %s", w.Code, w.Body)
	}
	c := (*calls)[0]
	if c.agent != "codex" || hasChrome(c.args) {
		t.Fatalf("에이전트·Chrome: %+v", c)
	}
	i := slices.Index(c.args, "resume")
	if i < 0 || slices.Index(c.args, "--no-alt-screen") != len(c.args)-2 || i >= len(c.args)-2 || c.args[len(c.args)-1] != codexTestSID || !slices.ContainsFunc(c.args[i:], func(a string) bool { return strings.HasPrefix(a, "notify=") }) {
		t.Fatalf("resume 인자: %q", c.args)
	}
	if !strings.Contains(strings.Join(c.args[:i], " "), "codex") {
		t.Fatalf("codex 실행이 아님: %q", c.args)
	}
	sess := s.get(c.id)
	if sess == nil || sess.CodexSID != codexTestSID || sess.Transcript != trans || sess.ClaudeSID != "" {
		t.Fatalf("새 세션 칸: %+v", sess)
	}
	checkDerivedID(t, c.id, "D-02")

	// sessions 밖 원문은 넘기지 않는다(다시 열기는 됨)
	if w := shelfReopen(s, "cx-out", "mac", ``); w.Code != 200 {
		t.Fatalf("밖 원문 항목: %d %s", w.Code, w.Body)
	}
	if sess := s.get((*calls)[1].id); sess == nil || sess.Transcript != "" {
		t.Fatalf("sessions 밖 원문을 넘김: %+v", sess)
	}

	// 대화 번호 없음·uuid 아님(옵션·셸 글)은 400, 띄우지 않음
	n := len(*calls)
	for _, id := range []string{"cx-none", "cx-opt", "cx-name", "sh"} {
		if w := shelfReopen(s, id, "mac", ``); w.Code != 400 || len(*calls) != n {
			t.Fatalf("%s: %d %s (띄움 %d)", id, w.Code, w.Body, len(*calls)-n)
		}
	}
}

// 보관 문서에 이어 가는 명령, 완전 삭제 때 원문 지우기 판정(Codex는 sessions 안 .jsonl만).
func TestCodexShelfDocAndDrop(t *testing.T) {
	trans := codexTestHome(t)
	it := ShelfItem{Agent: "codex", CodexSID: codexTestSID, TransPath: trans, DropTrans: true}
	if !dropTranscriptOK(it) {
		t.Fatal("sessions 안 원문을 지우지 않음")
	}
	for _, p := range []string{"", "/etc/hosts", filepath.Join(filepath.Dir(trans), "x.json"), trans + "/../../../../../x.jsonl"} {
		it.TransPath = p
		if dropTranscriptOK(it) {
			t.Fatalf("지우면 안 될 경로: %q", p)
		}
	}
	link := filepath.Join(filepath.Dir(trans), "link.jsonl") // 링크로 밖을 가리킴
	out := filepath.Join(t.TempDir(), "o.jsonl")
	_ = os.WriteFile(out, []byte("x"), 0o600)
	_ = os.Symlink(out, link)
	it.TransPath = link
	if dropTranscriptOK(it) {
		t.Fatal("링크로 sessions 밖을 지움")
	}
	it.TransPath, it.DropTrans = trans, false
	if dropTranscriptOK(it) {
		t.Fatal("고르지 않았는데 지움")
	}
	it.Agent, it.DropTrans = "zsh", true
	if dropTranscriptOK(it) {
		t.Fatal("셸 항목 원문을 지움")
	}

	// itemFrom: 세션의 Codex 번호를 보관 항목으로 옮긴다
	x := &Session{ID: "s1", Agent: "codex", CodexSID: codexTestSID, Transcript: trans, CreatedAt: time.Now(), Meta: []byte(`{"id":"D-09","text":"t"}`)}
	if got := itemFrom(x); got.CodexSID != codexTestSID || got.TransPath != trans {
		t.Fatalf("itemFrom: %+v", got)
	}
	if !canReopen(ShelfItem{Agent: "codex", CodexSID: codexTestSID}) || canReopen(ShelfItem{Agent: "codex", CodexSID: strings.ToUpper(codexTestSID)}) {
		t.Fatal("canReopen uuid 검사")
	}
}

// 「Codex를 Claude만큼」 8 보안 시험: Codex apply_patch·셸로 표시된 경로를 다루면 Seen에 남는다(보수적으로).
func TestCodexPathTaint(t *testing.T) {
	s := sensServer(t)
	s.pii.Marks = []PIIMark{
		{ID: "pm-dir", Kind: "path", Project: "crm", Target: "members"},
		{ID: "pm-file", Kind: "path", Project: "crm", Target: "secret/keys.env"},
		{ID: "pm-sug", Kind: "path", Project: "crm", Target: "drafts", Suggested: true}, // 확인 전 제안은 세지 않음
		{ID: "pm-other", Kind: "path", Project: "blog", Target: "members"},              // 다른 프로젝트
	}
	dir := "/Users/x/crm"
	hit := func(in map[string]any) []string {
		sess := &Session{ID: "C-1", Project: "crm", Agent: "codex", Dir: dir}
		s.pathTaint(sess, in)
		return sess.Seen
	}
	want := func(name string, in map[string]any, ids ...string) {
		t.Helper()
		got := hit(in)
		if !slices.Equal(got, ids) && !(len(got) == 0 && len(ids) == 0) {
			t.Errorf("%s: Seen %v, 바람 %v", name, got, ids)
		}
	}
	// 패치(문자열·input 칸), 머리줄 네 가지
	want("패치 Update", map[string]any{"input": "*** Begin Patch\n*** Update File: members/list.csv\n@@\n-a\n+b\n*** End Patch"}, "pm-dir")
	want("패치 Add 절대", map[string]any{"patch": "*** Begin Patch\n*** Add File: /Users/x/crm/secret/keys.env\n+K=1\n*** End Patch"}, "pm-file")
	want("패치 Delete", map[string]any{"input": "*** Delete File: ./members/old.csv"}, "pm-dir")
	want("패치 Move to", map[string]any{"input": "*** Update File: tmp/a.csv\n*** Move to: members/a.csv"}, "pm-dir")
	want("패치 밖", map[string]any{"input": "*** Update File: ../../etc/hosts"})
	want("패치 다른 파일만", map[string]any{"input": "*** Update File: src/app.go\n+members/list.csv 를 읽는 코드"}) // 본문 글은 셸로 보지 않음
	// 셸: 문자열·배열·cmd, workdir
	want("셸 cat", map[string]any{"command": "cat members/list.csv | head"}, "pm-dir")
	want("셸 배열", map[string]any{"command": []any{"bash", "-lc", "grep -r x members"}}, "pm-dir")
	want("셸 cmd", map[string]any{"cmd": "sed -n 1p secret/keys.env"}, "pm-file")
	want("셸 workdir 안", map[string]any{"cmd": "cat keys.env", "workdir": "/Users/x/crm/secret"}, "pm-file")
	want("셸 workdir 상대", map[string]any{"cmd": "cat list.csv", "workdir": "members"}, "pm-dir")
	want("셸 이름만(cd 뒤)", map[string]any{"command": "cd secret && cat keys.env"}, "pm-file")
	want("셸 따옴표", map[string]any{"command": `cat "members/list.csv"`}, "pm-dir")
	want("셸 리디렉트", map[string]any{"command": "echo x>secret/keys.env"}, "pm-file")
	want("셸 상위 폴더 통째", map[string]any{"command": "tar czf /tmp/a.tgz ."}, "pm-dir", "pm-file")
	want("셸 와일드카드", map[string]any{"command": "cat mem*/*.csv"}, "pm-dir")
	want("셸 secret 폴더", map[string]any{"command": "ls secret"}, "pm-file")
	want("셸 상관없음", map[string]any{"command": "go test ./src/..."})
	want("셸 workdir 밖은 세션 폴더 기준", map[string]any{"cmd": "cat members/x", "workdir": "/etc"}, "pm-dir")
	want("셸 밖 같은 이름 폴더", map[string]any{"command": "cat /tmp/other/members.txt"})
	want("빈 명령", map[string]any{"command": "  "})
	want("제안 표시 무시", map[string]any{"command": "cat drafts/a.md"})

	// 프로젝트 전체 표시("")면 Codex 명령 하나로도
	s.pii.Marks = []PIIMark{{ID: "pm-all", Kind: "path", Project: "crm", Target: ""}}
	want("전체 표시 셸", map[string]any{"command": "echo hi"}, "pm-all")
	want("전체 표시 패치", map[string]any{"input": "*** Add File: a.txt\n+x"}, "pm-all")
	want("전체 표시 명령 없음", map[string]any{"description": "x"})

	// 세션 폴더가 없으면 아무것도 하지 않는다
	sess := &Session{ID: "C-2", Project: "crm", Agent: "codex"}
	s.pathTaint(sess, map[string]any{"command": "cat members/a"})
	if len(sess.Seen) != 0 {
		t.Fatal("폴더 없는 세션")
	}
}

func TestCodexGlobTouches(t *testing.T) {
	for _, c := range []struct {
		p, target string
		want      bool
	}{
		{"*", "members", true}, {"*.txt", "members", false}, {"mem*/*.csv", "members", true},
		{"mem*/*.csv", "members/a/b.csv", false}, {"src/*", "members", false}, {"**/x", "a/b", true},
		{"[", "members", true}, {"secret/*.env", "secret/keys.env", true}, {"secret/*.txt", "secret/keys.env", false},
	} {
		if got := globTouches(c.p, c.target); got != c.want {
			t.Errorf("globTouches(%q,%q)=%v", c.p, c.target, got)
		}
	}
	if !nameIn("cd a && cat keys.env", "secret/keys.env") || nameIn("cat a.go", "x/a.go2") || nameIn("cat ab", "x/ab") {
		t.Error("nameIn")
	}
}
