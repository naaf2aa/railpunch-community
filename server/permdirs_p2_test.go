package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 권한 wait 한 줄 요약: 도구 종류·대상·개수·MCP 서버·작업 폴더 밖
func TestPermSummary(t *testing.T) {
	cwd := t.TempDir()
	home := filepath.Dir(cwd)
	_ = os.WriteFile(filepath.Join(cwd, "have.txt"), []byte("x"), 0o600)
	cases := []struct {
		tool, in          string
		kind, target, srv string
		n                 int
		outside           bool
	}{
		{"Edit", `{"file_path":"` + cwd + `/src/a.go"}`, "edit", "src/a.go", "", 0, false},
		{"MultiEdit", `{"file_path":"src/b.go"}`, "edit", "src/b.go", "", 0, false},
		{"Write", `{"file_path":"` + cwd + `/new.txt"}`, "write", "new.txt", "", 0, false},
		{"Write", `{"file_path":"` + cwd + `/have.txt"}`, "edit", "have.txt", "", 0, false},
		{"Bash", `{"command":"git status\nrm -rf x"}`, "bash", "git status", "", 0, false},
		{"Read", `{"file_path":"` + home + `/other/x.md"}`, "read", "~/other/x.md", "", 0, true},
		{"Read", `{"file_path":"` + cwd + `/a.md"}`, "read", "a.md", "", 0, false},
		{"Grep", `{"pattern":"x","path":"/etc"}`, "read", "/etc", "", 0, true},
		{"WebFetch", `{"url":"https://docs.example.com/a?b=1"}`, "web", "docs.example.com", "", 0, false},
		{"mcp__claude_ai_Gmail__search", `{}`, "mcp", "search", "claude_ai_Gmail", 0, false},
		{"apply_patch", `{"input":"*** Begin Patch\n*** Update File: a.go\n*** Add File: b.go\n*** End Patch"}`, "edit", "a.go", "", 2, false},
		{"exec", `{"command":["git","log"]}`, "bash", "git log", "", 0, false},
		{"Task", `{}`, "other", "", "", 0, false},
		{"Bash", `{"command":"echo ‮evil"}`, "bash", "echo evil", "", 0, false},
	}
	for _, c := range cases {
		wt := &Wait{Kind: "permission"}
		permSummary(wt, c.tool, json.RawMessage(c.in), cwd, home)
		if wt.Tool != c.kind || wt.Target != c.target || wt.McpServer != c.srv || wt.Targets != c.n || wt.Outside != c.outside {
			t.Errorf("%s %s: %+v", c.tool, c.in, wt)
		}
	}
}

type answerFix struct {
	*dirFix
	sess *Session
	pr   *permReq
}

func (f *answerFix) answer(actor, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/sessions/"+f.sess.ID+"/answer", strings.NewReader(body))
	r.SetPathValue("id", f.sess.ID)
	if actor == "phone" {
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "phone1"))
	} else {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	w := httptest.NewRecorder()
	f.s.answer(w, r)
	return w
}

// 계약(개발총괄 정함): suggest[i].rememberable은 그 제안의 폴더가 모두 기억 가능할 때만 true, wait.dirs는 폴더마다 이유
func TestRememberDirWaitContract(t *testing.T) {
	data := func(h string) string { return filepath.Join(h, "other", "data") }
	cases := []struct {
		agent string
		dirs  func(h string) []string
		want  bool
		why   []string
	}{
		{"claude", func(h string) []string { return []string{data(h)} }, true, []string{""}},
		{"claude", func(h string) []string { return []string{data(h), filepath.Join(h, ".ssh")} }, false, []string{"", dirSecret}},
		{"claude", func(h string) []string { return []string{h} }, false, []string{dirSystem}},
		{"claude", func(h string) []string { return []string{filepath.Join(h, "dev", "shop", "sub")} }, false, []string{dirInside}},
		{"codex", func(h string) []string { return []string{data(h)} }, false, []string{"agent"}},
	}
	for n, c := range cases {
		af := newAnswerFixAt(t, c.agent, c.dirs)
		wt := af.sess.Wait
		if len(wt.Suggest) != 2 || wt.Suggest[0].Rememberable || wt.Suggest[1].Kind != "dirs" || wt.Suggest[1].Rememberable != c.want {
			t.Fatalf("%d: suggest %+v", n, wt.Suggest)
		}
		if len(wt.Dirs) != len(c.why) {
			t.Fatalf("%d: dirs %+v", n, wt.Dirs)
		}
		for i, d := range wt.Dirs {
			if d.Reason != c.why[i] || d.Rememberable != (c.why[i] == "") {
				t.Fatalf("%d: dirs[%d] %+v", n, i, d)
			}
		}
		b, _ := json.Marshal(wt.Suggest[1])
		if strings.Contains(string(b), `"rememberable":true`) != c.want {
			t.Fatalf("%d JSON: %s", n, b)
		}
	}
}

// remember-dir: 기억 → destination session으로 허용. 받지 않는 폴더·한도·규칙 제안·Codex는 허용하지 않고 4xx, 띠는 남음.
// 휴대폰은 본인 확인(answer와 같은 관문).
func TestRememberDirAnswer(t *testing.T) {
	t.Run("허용", func(t *testing.T) {
		af := newAnswerFixAt(t, "claude", func(h string) []string { return []string{filepath.Join(h, "other", "data")} })
		data := filepath.Join(af.home, "other", "data")
		w := af.answer("mac", `{"choice":"remember-dir","index":1,"reqId":"rq1"}`)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var out struct {
			H struct {
				Decision struct {
					Behavior string `json:"behavior"`
					Updated  []struct {
						Type        string   `json:"type"`
						Directories []string `json:"directories"`
						Destination string   `json:"destination"`
					} `json:"updatedPermissions"`
				} `json:"decision"`
			} `json:"hookSpecificOutput"`
		}
		_ = json.Unmarshal(<-af.pr.ch, &out)
		d := out.H.Decision
		if d.Behavior != "allow" || len(d.Updated) != 1 || d.Updated[0].Type != "addDirectories" || d.Updated[0].Destination != "session" || !slices.Equal(d.Updated[0].Directories, []string{data}) {
			t.Fatalf("훅 답: %+v", d)
		}
		if v, _ := af.reg.DirViews(af.proj.ID); len(v) != 1 || v[0].Path != data || v[0].AddedFrom != "mac" || v[0].FromSession != "S-01" {
			t.Fatalf("기억: %+v", v)
		}
		if af.sess.Wait != nil || af.sess.perm != nil {
			t.Fatal("답 뒤 띠가 남음")
		}
	})
	t.Run("링크 제안은 실제 경로로", func(t *testing.T) { // P2 감사 검토: 훅에 글자 경로(링크)를 넘기지 않음
		var lnk string
		af := newAnswerFixAt(t, "claude", func(h string) []string {
			lnk = filepath.Join(h, "lnk")
			_ = os.Symlink(filepath.Join(h, "other", "data"), lnk)
			return []string{lnk}
		})
		data := filepath.Join(af.home, "other", "data")
		for round := 0; round < 2; round++ { // 두 번째는 이미 기억된 폴더(added 없음)여도 실제 경로
			if round == 1 {
				af.pr = &permReq{id: "rq2", suggestions: af.pr.suggestions, ch: make(chan []byte, 1)}
				af.sess.Wait, af.sess.perm = &Wait{Kind: "permission", ReqID: "rq2"}, af.pr
			}
			w := af.answer("mac", `{"choice":"remember-dir","index":1,"reqId":"`+af.pr.id+`"}`)
			if w.Code != 200 {
				t.Fatalf("%d: %d %s", round, w.Code, w.Body)
			}
			b := string(<-af.pr.ch)
			if !strings.Contains(b, `"directories":["`+data+`"]`) || strings.Contains(b, lnk) {
				t.Fatalf("%d 훅 directories: %s", round, b)
			}
		}
	})
	t.Run("기억하는 동안 다른 답", func(t *testing.T) { // 409 answered, 기억은 남고 이 답은 훅에 가지 않음
		af := newAnswerFixAt(t, "claude", func(h string) []string { return []string{filepath.Join(h, "other", "data")} })
		other := &permReq{id: "rqX", ch: make(chan []byte, 1)}
		afterRememberDir = func() {
			af.sess.mu.Lock()
			af.sess.perm = other
			af.sess.mu.Unlock()
		}
		t.Cleanup(func() { afterRememberDir = func() {} })
		w := af.answer("mac", `{"choice":"remember-dir","index":1,"reqId":"rq1"}`)
		if w.Code != 409 || !strings.Contains(w.Body.String(), "answered") || len(af.pr.ch) != 0 || len(other.ch) != 0 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if v, _ := af.reg.DirViews(af.proj.ID); len(v) != 1 {
			t.Fatalf("기억: %+v", v)
		}
	})
	refuse := func(t *testing.T, af *answerFix, actor, body string, code int, want string) {
		t.Helper()
		w := af.answer(actor, body)
		if w.Code != code || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%d %s (기대 %d %s)", w.Code, w.Body, code, want)
		}
		select {
		case b := <-af.pr.ch:
			t.Fatalf("허용되면 안 됨: %s", b)
		default:
		}
		if af.sess.Wait == nil || af.sess.perm != af.pr {
			t.Fatal("띠가 사라짐")
		}
		if v, _ := af.reg.DirViews(af.proj.ID); len(v) != 0 {
			t.Fatalf("기억됨: %+v", v)
		}
	}
	for _, c := range []struct {
		dirs func(h string) []string
		want string
	}{
		{func(h string) []string { return []string{filepath.Join(h, ".ssh")} }, "dir-secret"},
		{func(h string) []string { return []string{filepath.Join(h, "other", "data"), filepath.Join(h, ".ssh")} }, "dir-secret"}, // 하나라도
		{func(h string) []string { return []string{h} }, "dir-system"},
		{func(h string) []string { return []string{filepath.Join(h, "dev")} }, "dir-too-broad"},
		{func(h string) []string { return []string{filepath.Join(h, "nope")} }, "dir-missing"},
	} {
		t.Run("받지 않는 폴더 "+c.want, func(t *testing.T) {
			refuse(t, newAnswerFixAt(t, "claude", c.dirs), "mac", `{"choice":"remember-dir","index":1,"reqId":"rq1"}`, 400, c.want)
		})
	}
	t.Run("규칙 제안·없는 번호", func(t *testing.T) {
		af := newAnswerFixAt(t, "claude", func(h string) []string { return []string{filepath.Join(h, "other", "data")} })
		refuse(t, af, "mac", `{"choice":"remember-dir","index":0,"reqId":"rq1"}`, 400, "not-dirs")
		refuse(t, af, "mac", `{"choice":"remember-dir","index":9,"reqId":"rq1"}`, 400, "not-dirs")
	})
	t.Run("Codex", func(t *testing.T) {
		af := newAnswerFixAt(t, "codex", func(h string) []string { return []string{filepath.Join(h, "other", "data")} })
		refuse(t, af, "mac", `{"choice":"remember-dir","index":1,"reqId":"rq1"}`, 400, "not-claude")
	})
	t.Run("이지 비서", func(t *testing.T) { // P2 감사: 비서 세션(기본 프로젝트)은 기억하지 않음, 단추도 없음
		af := newAnswerFixAt(t, "claude", func(h string) []string { return []string{filepath.Join(h, "other", "data")} })
		af.sess.Project, af.sess.Kind = DefaultID, easyKind
		wt := &Wait{Kind: "permission", ReqID: af.pr.id}
		af.s.fillSuggest(af.sess, wt, af.pr.suggestions)
		af.sess.Wait = wt
		if wt.Suggest[1].Rememberable || len(wt.Dirs) != 1 || wt.Dirs[0].Reason != "agent" || wt.Dirs[0].Rememberable {
			t.Fatalf("비서 wait: %+v %+v", wt.Suggest, wt.Dirs)
		}
		w := af.answer("mac", `{"choice":"remember-dir","index":1,"reqId":"rq1"}`)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"assistant"`) || len(af.pr.ch) != 0 || af.sess.perm != af.pr {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		for _, id := range []string{DefaultID, af.proj.ID} {
			if v, _ := af.reg.DirViews(id); len(v) != 0 {
				t.Fatalf("%s에 기록됨: %+v", id, v)
			}
		}
		if len(af.s.projectDirPaths(DefaultID)) != 0 {
			t.Fatal("기본 프로젝트 세션으로 번짐")
		}
	})
	t.Run("한도", func(t *testing.T) {
		af := newAnswerFixAt(t, "claude", func(h string) []string { return []string{filepath.Join(h, "other", "data")} })
		for i := 0; i < maxProjectDirs; i++ {
			d := filepath.Join(af.home, "many", string(rune('a'+i)))
			_ = os.MkdirAll(d, 0o700)
			if _, why, err := af.reg.RememberDirs(af.proj.ID, []string{d}, RememberedDir{}); why != "" || err != nil {
				t.Fatal(why, err)
			}
		}
		w := af.answer("mac", `{"choice":"remember-dir","index":1,"reqId":"rq1"}`)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "dirs-full") || af.sess.perm != af.pr || len(af.pr.ch) != 0 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	})
	t.Run("휴대폰 본인 확인", func(t *testing.T) {
		af := newAnswerFixAt(t, "claude", func(h string) []string { return []string{filepath.Join(h, "other", "data")} })
		if err := af.reg.SetBoundary(af.proj.ID, true); err != nil { // 자료 경계를 켜면 phoneGate도 켜진다
			t.Fatal(err)
		}
		old := decideGatePass
		decideGatePass = func(_ *Server, r *http.Request, kind string, action []byte) error { return errGateRequired }
		t.Cleanup(func() { decideGatePass = old })
		refuse(t, af, "phone", `{"choice":"remember-dir","index":1,"reqId":"rq1"}`, 403, "gate-required")
		decideGatePass = func(_ *Server, r *http.Request, kind string, action []byte) error {
			if kind == "answer" { // 「허용 답하기」와 같은 셈
				return nil
			}
			return errGateRequired
		}
		if w := af.answer("phone", `{"choice":"remember-dir","index":1,"reqId":"rq1"}`); w.Code != 200 {
			t.Fatalf("본인 확인 뒤: %d %s", w.Code, w.Body)
		}
		if v, _ := af.reg.DirViews(af.proj.ID); len(v) != 1 || v[0].AddedFrom != "phone" {
			t.Fatalf("휴대폰 기록: %+v", v)
		}
	})
}

// 같은 픽스처를 한 번만 만들고 그 홈 기준 폴더로 제안을 싣는다.
func newAnswerFixAt(t *testing.T, agent string, dirs func(home string) []string) *answerFix {
	f := newDirFix(t)
	ds := dirs(f.home)
	sg, _ := json.Marshal([]any{
		map[string]any{"type": "addRules", "rules": []any{map[string]any{"toolName": "Read"}}, "behavior": "allow", "destination": "session"},
		map[string]any{"type": "addDirectories", "directories": ds, "destination": "session"},
	})
	sess := &Session{ID: "S-01", Project: f.proj.ID, Agent: agent, Dir: f.shop}
	pr := &permReq{id: "rq1", suggestions: splitSuggestions(sg), ch: make(chan []byte, 1)}
	wt := &Wait{Kind: "permission", Text: "Read?", ReqID: pr.id}
	f.s.fillSuggest(sess, wt, pr.suggestions)
	sess.Wait, sess.perm, sess.State = wt, pr, "waiting"
	f.s.sessions[sess.ID] = sess
	return &answerFix{dirFix: f, sess: sess, pr: pr}
}

// 세션을 열 때: 기억한 폴더를 --settings additionalDirectories로(--add-dir 아님), 없는 폴더·링크로 바꿔치기한 폴더는 빼고, 관문(--settings PreToolUse)은 그대로
func TestRememberDirSessionArgs(t *testing.T) {
	f := newDirFix(t)
	h, id := f.home, f.proj.ID
	a, b, c := filepath.Join(h, "other", "data"), filepath.Join(h, "other", "a"), filepath.Join(h, "other", "b")
	if _, why, err := f.reg.RememberDirs(id, []string{a, b, c}, RememberedDir{AddedFrom: "mac"}); why != "" || err != nil {
		t.Fatal(why, err)
	}
	_ = os.RemoveAll(b)
	_ = os.RemoveAll(c)
	_ = os.Symlink(filepath.Join(h, ".ssh"), c)
	if got := f.s.projectDirPaths(id); !slices.Equal(got, []string{a}) {
		t.Fatalf("넘길 폴더: %q", got)
	}
	base := runInShell("claude", append(claudeBaseArgs(false, f.shop), "--resume", "x")...)
	full := f.s.withProjectDirs(id, base)
	if slices.Contains(full, "--add-dir") || len(full) != len(base) {
		t.Fatalf("--add-dir를 쓰면 안 됨(신뢰 화면): %q", full)
	}
	if n := settingsDirCount(full); n != 1 {
		t.Fatalf("셈: %d", n)
	}
	var st struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Dirs  []string `json:"additionalDirectories"`
		} `json:"permissions"`
		Hooks map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(full[slices.Index(full, "--settings")+1]), &st); err != nil || !slices.Equal(st.Permissions.Dirs, []string{a}) || !slices.Contains(st.Permissions.Allow, "mcp__railpunch") || st.Hooks["PreToolUse"] == nil {
		t.Fatalf("설정 합치기: %+v %v", st, err)
	}
	if settingsDirCount(base) != 0 || slices.Equal(base, full) {
		t.Fatal("원래 인자를 바꿈")
	}
	// 관문: 기억한 폴더와 상관없이 같은 --settings(PreToolUse 결정 훅)가 붙는다
	i := slices.Index(full, "--settings")
	if i < 0 || !strings.Contains(full[i+1], `"PreToolUse"`) || !strings.Contains(full[i+1], preToolHookCmd[:20]) {
		t.Fatalf("관문 설정 없음: %q", full)
	}
	// 관문 판정은 기억한 폴더를 보지 않는다: 기억한 폴더 안이어도 비밀 파일 읽기는 걸린다
	_ = os.WriteFile(filepath.Join(a, ".env"), []byte("K=v"), 0o600)
	hits := decideCheck("Bash", json.RawMessage(`{"command":"cat `+filepath.Join(a, ".env")+`"}`), f.shop, filepath.Join(h, ".hatch"))
	found := false
	for _, x := range hits {
		if x.ID == "secret-read" {
			found = true
		}
	}
	if !found {
		t.Fatalf("관문이 비밀 읽기를 놓침: %+v", hits)
	}
	// 다른 프로젝트·모르는 프로젝트는 아무것도 없음
	if len(f.s.projectDirPaths(DefaultID)) != 0 || len(f.s.projectDirPaths("zz")) != 0 || !slices.Equal(f.s.withProjectDirs(DefaultID, base), base) {
		t.Fatal("다른 프로젝트에 번짐")
	}
}
