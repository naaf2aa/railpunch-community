package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// 진짜 git으로 돌린다: 로컬 bare 원격(remote.git), 다른 사람 자리(seed), 프로젝트 폴더(기본 = 일하는 사본).
type gitFix struct {
	t                  *testing.T
	s                  *Server
	dir, remote, seed  string
	work               string
	proj               string
	initialRemoteRefs  string
	initialRemoteCount int
}

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitT(t *testing.T, dir, file, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "add", file)
	gitT(t, dir, "commit", "-q", "-m", file+" "+body)
}

func newGitFix(t *testing.T) *gitFix {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git 없음")
	}
	dir := t.TempDir()
	empty := filepath.Join(dir, "gitconfig")
	_ = os.WriteFile(empty, nil, 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", empty) // 사용자 전역 설정(서명·훅 경로 등)을 쓰지 않는다
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.invalid")
	f := &gitFix{t: t, dir: dir, remote: filepath.Join(dir, "remote.git"), seed: filepath.Join(dir, "seed"), work: filepath.Join(dir, "기본")}
	gitT(t, dir, "init", "-q", "--bare", "-b", "main", f.remote)
	gitT(t, dir, "clone", "-q", f.remote, f.seed)
	commitT(t, f.seed, "a.txt", "1")
	gitT(t, f.seed, "tag", "v1")
	gitT(t, f.seed, "push", "-q", "origin", "main", "v1")
	gitT(t, dir, "clone", "-q", f.remote, f.work)
	// 한도 시작점 refs/railpunch/*(checkpoint.go)가 사용자 .git에 있다
	head := gitT(t, f.work, "rev-parse", "HEAD")
	gitT(t, f.work, "update-ref", "refs/railpunch/stop/R-1", head)
	gitT(t, f.work, "update-ref", "refs/railpunch/stop/R-2", head)

	useKeychain, sealKey = false, nil
	reg, err := loadRegistry(dir, dir, dir, f.work)
	if err != nil {
		t.Fatal(err)
	}
	f.proj = DefaultID
	f.s = &Server{sessions: map[string]*Session{}, projects: reg, pii: &PII{}, msgs: loadMsgStore(dir), shelf: loadShelf(dir), gits: loadGitStore(dir), state: dir,
		rtc: &RTC{devices: []rtcDevice{{ID: "phone1", Kind: "app"}}}}
	f.initialRemoteRefs = gitT(t, dir, "ls-remote", f.remote)
	t.Cleanup(f.s.gits.bg.Wait) // 자동 올리기 고루틴이 끝난 뒤에 임시 폴더를 지운다(TempDir 정리는 그 뒤에 돈다)
	return f
}

func (f *gitFix) remoteRefs() []string {
	out := gitT(f.t, f.dir, "ls-remote", f.remote)
	var refs []string
	for _, l := range strings.Split(out, "\n") {
		if p := strings.Fields(l); len(p) == 2 {
			refs = append(refs, p[1])
		}
	}
	sort.Strings(refs)
	return refs
}

func (f *gitFix) sync(pr, auto bool) {
	if err := f.s.projects.SetGit(f.proj, GitCfg{Mode: "sync", PR: pr, AutoPush: auto}); err != nil {
		f.t.Fatal(err)
	}
}

// before: gitBeforeStart를 부르고 (통과, 응답 코드, 멈춤 코드)를 준다.
func (f *gitFix) before(skip bool) (bool, int, string) {
	rec := httptest.NewRecorder()
	ok, gr := f.s.gitBeforeStart(rec, f.proj, f.work, "claude", skip)
	code := ""
	if !ok {
		var st gitStop
		_ = json.Unmarshal(rec.Body.Bytes(), &st)
		code = st.Code
	} else if gr != nil {
		f.s.gits.put("R-9", *gr)
	}
	return ok, rec.Code, code
}

func gitReq(method, path, actor, body string, pv map[string]string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if strings.HasPrefix(actor, "device:") {
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
	} else if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
	}
	for k, v := range pv {
		r.SetPathValue(k, v)
	}
	return r
}

// 13절 7·8: 받기 멈춤 넷과 ff
func TestGitPrecheck(t *testing.T) {
	f := newGitFix(t)
	// 꺼져 있으면 아무것도 하지 않는다
	if ok, _, _ := f.before(false); !ok {
		t.Fatal("off인데 멈춤")
	}
	if _, has := f.s.gits.get("R-9"); has {
		t.Fatal("off인데 기록")
	}
	f.sync(false, false)

	// 뒤짐만 → ff
	commitT(t, f.seed, "b.txt", "2")
	gitT(t, f.seed, "push", "-q", "origin", "main")
	if ok, _, c := f.before(false); !ok {
		t.Fatalf("뒤짐만인데 멈춤 %s", c)
	}
	if gitT(t, f.work, "rev-parse", "HEAD") != gitT(t, f.seed, "rev-parse", "HEAD") {
		t.Fatal("ff 받기 안 됨")
	}
	rec, _ := f.s.gits.get("R-9")
	if rec.Start != gitT(t, f.work, "rev-parse", "HEAD") || rec.Remote != "origin" || rec.Base != "main" {
		t.Fatalf("시작 기록: %+v", rec)
	}
	// 둘 다 0 → 그대로, 앞섬만 → 그대로
	if ok, _, _ := f.before(false); !ok {
		t.Fatal("같은데 멈춤")
	}
	commitT(t, f.work, "c.txt", "3")
	ahead := gitT(t, f.work, "rev-parse", "HEAD")
	if ok, _, _ := f.before(false); !ok || gitT(t, f.work, "rev-parse", "HEAD") != ahead {
		t.Fatal("앞섬만인데 바뀜")
	}
	// 추적 안 된 새 파일은 막지 않는다
	_ = os.WriteFile(filepath.Join(f.work, "new.txt"), []byte("x"), 0o644)
	if ok, _, _ := f.before(false); !ok {
		t.Fatal("추적 안 된 파일로 멈춤")
	}
	// ① 추적 파일 고침 → git-dirty
	_ = os.WriteFile(filepath.Join(f.work, "a.txt"), []byte("changed"), 0o644)
	if ok, code, c := f.before(false); ok || code != 409 || c != "git-dirty" {
		t.Fatalf("dirty: %v %d %s", ok, code, c)
	}
	// gitSkip이면 받지 않고 시작(기록에 skipped)
	if ok, _, _ := f.before(true); !ok {
		t.Fatal("gitSkip인데 멈춤")
	}
	if rec, _ := f.s.gits.get("R-9"); !rec.Skipped || rec.Start == "" {
		t.Fatalf("skip 기록: %+v", rec)
	}
	gitT(t, f.work, "checkout", "-q", "--", "a.txt")
	// ② 양쪽 커밋 → git-diverged
	commitT(t, f.seed, "d.txt", "4")
	gitT(t, f.seed, "push", "-q", "origin", "main")
	if ok, _, c := f.before(false); ok || c != "git-diverged" {
		t.Fatalf("diverged: %v %s", ok, c)
	}
	if gitT(t, f.work, "rev-parse", "HEAD") != ahead {
		t.Fatal("갈라졌는데 HEAD가 바뀜")
	}
	// ③ 떠 있는 HEAD·upstream 없는 브랜치 → git-no-upstream
	gitT(t, f.work, "checkout", "-q", "--detach")
	if ok, _, c := f.before(false); ok || c != "git-no-upstream" {
		t.Fatalf("detached: %v %s", ok, c)
	}
	gitT(t, f.work, "checkout", "-q", "-b", "local-only")
	if ok, _, c := f.before(false); ok || c != "git-no-upstream" {
		t.Fatalf("no upstream: %v %s", ok, c)
	}
	gitT(t, f.work, "checkout", "-q", "main")
	gitT(t, f.work, "reset", "-q", "--hard", "origin/main")
	// ④ 원격 주소를 없는 곳으로 → git-fetch-failed, 주소 안 자격 증명은 응답에 나오지 않는다(13절 10)
	gitT(t, f.work, "remote", "set-url", "origin", "https://user:sekrit-tok@127.0.0.1:1/x.git")
	rr := httptest.NewRecorder()
	ok, _ := f.s.gitBeforeStart(rr, f.proj, f.work, "claude", false)
	var st gitStop
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	if ok || rr.Code != 409 || st.Code != "git-fetch-failed" {
		t.Fatalf("fetch-failed: %v %d %+v", ok, rr.Code, st)
	}
	if strings.Contains(rr.Body.String(), "sekrit") {
		t.Fatalf("자격 증명이 응답에 나옴: %s", rr.Body.String())
	}
	// 셸 세션·배포판(multiMac 꺼짐)은 받기를 부르지 않는다
	if ok, gr := f.s.gitBeforeStart(httptest.NewRecorder(), f.proj, f.work, "shell", false); !ok || gr != nil {
		t.Fatal("셸에서 받기")
	}
	f.s.edition = "release"
	if ok, gr := f.s.gitBeforeStart(httptest.NewRecorder(), f.proj, f.work, "claude", false); !ok || gr != nil {
		t.Fatal("배포판에서 받기")
	}
}

// 13절 1~6·9: 올리기는 railpunch/… 한 줄만
func TestGitPush(t *testing.T) {
	f := newGitFix(t)
	f.sync(false, false)
	if ok, _, c := f.before(false); !ok {
		t.Fatal(c)
	}
	before := f.remoteRefs()
	// 9: 커밋 없음 → 올리지 않음
	res, _ := f.s.gitPush("R-9", "R-9", f.work, "t", false)
	if res.OK || res.Code != "no-commits" {
		t.Fatalf("커밋 없음: %+v", res)
	}
	commitT(t, f.work, "e.txt", "5")
	gitT(t, f.work, "tag", "-a", "v2", "-m", "주석 태그") // 3: followTags여도 태그는 안 올라감
	gitT(t, f.work, "config", "push.followTags", "true")
	gitT(t, f.work, "config", "remote.origin.push", "refs/*:refs/*") // 2: push 설정이 있어도 한 줄만
	_ = os.WriteFile(filepath.Join(f.work, "a.txt"), []byte("dirty"), 0o644)
	res, _ = f.s.gitPush("R-9", "R-9", f.work, "t", false)
	if !res.OK || res.Branch != "railpunch/m1-R-9" || res.Pushed.Commits != 1 || res.Pushed.Dirty != 1 {
		t.Fatalf("올리기: %+v", res)
	}
	after := f.remoteRefs()
	if len(after) != len(before)+1 || !strings.Contains(strings.Join(after, " "), "refs/heads/railpunch/m1-R-9") {
		t.Fatalf("원격 ref가 한 줄만 늘어야 함:\n%v\n%v", before, after)
	}
	for _, r := range after {
		if strings.HasPrefix(r, "refs/railpunch/") || strings.Contains(r, "v2") {
			t.Fatalf("올라가면 안 되는 ref: %s", r)
		}
	}
	if gitT(t, f.dir, "--git-dir", f.remote, "rev-parse", "main") != gitT(t, f.seed, "rev-parse", "main") {
		t.Fatal("원격 main이 바뀜")
	}
	gitT(t, f.work, "checkout", "-q", "--", "a.txt")
	rec, _ := f.s.gits.get("R-9")
	if rec.Pushed == nil || rec.Pushed.Branch != "railpunch/m1-R-9" || rec.Code != "" {
		t.Fatalf("기록: %+v", rec)
	}

	// 5: 원격에 같은 이름 브랜치가 갈라져 있으면 거절(force 없음), -2 제안 → -2로 올리기
	gitT(t, f.seed, "fetch", "-q", "origin")
	gitT(t, f.seed, "checkout", "-q", "-b", "other", "origin/railpunch/m1-R-9")
	commitT(t, f.seed, "f.txt", "6")
	gitT(t, f.seed, "push", "-q", "origin", "other:railpunch/m1-R-9")
	theirs := gitT(t, f.dir, "--git-dir", f.remote, "rev-parse", "railpunch/m1-R-9")
	commitT(t, f.work, "g.txt", "7")
	res, _ = f.s.gitPush("R-9", "R-9", f.work, "t", false)
	if res.OK || res.Code != "git-push-rejected" || res.Alt != "railpunch/m1-R-9-2" {
		t.Fatalf("거절: %+v", res)
	}
	if gitT(t, f.dir, "--git-dir", f.remote, "rev-parse", "railpunch/m1-R-9") != theirs {
		t.Fatal("원격 브랜치를 덮어씀")
	}
	res, _ = f.s.gitPush("R-9", "R-9", f.work, "t", true)
	if !res.OK || res.Branch != "railpunch/m1-R-9-2" {
		t.Fatalf("-2: %+v", res)
	}

	// 한 번 -2로 올렸으면 다음 [브랜치 올리기]도 -2에 이어 올린다
	commitT(t, f.work, "g2.txt", "7b")
	if res, _ = f.s.gitPush("R-9", "R-9", f.work, "t", false); !res.OK || res.Branch != "railpunch/m1-R-9-2" {
		t.Fatalf("-2 이어 올리기: %+v", res)
	}
	if res, _ = f.s.gitPush("R-9", "R-9", f.work, "t", false); res.OK || res.Code != "no-commits" {
		t.Fatalf("이미 올림: %+v", res)
	}
	// 6: pre-push 훅이 1이면 git-hook, 0이면 통과
	hook := filepath.Join(f.work, ".git", "hooks", "pre-push")
	_ = os.WriteFile(hook, []byte("#!/bin/sh\necho 막음 >&2\nexit 1\n"), 0o755)
	commitT(t, f.work, "h.txt", "8")
	res, _ = f.s.gitPush("R-9", "R-9", f.work, "t", true)
	if res.OK || res.Code != "git-hook" {
		t.Fatalf("훅: %+v", res)
	}
	_ = os.WriteFile(hook, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	if res, _ = f.s.gitPush("R-9", "R-9", f.work, "t", true); !res.OK {
		t.Fatalf("훅 0: %+v", res)
	}

	// 4: mirror면 거절, 원격 그대로
	gitT(t, f.work, "config", "remote.origin.mirror", "true")
	commitT(t, f.work, "i.txt", "9")
	snap := f.remoteRefs()
	snapOut := gitT(t, f.dir, "ls-remote", f.remote)
	res, _ = f.s.gitPush("R-9", "R-9", f.work, "t", true)
	if res.OK || res.Code != "git-mirror" || gitT(t, f.dir, "ls-remote", f.remote) != snapOut || len(f.remoteRefs()) != len(snap) {
		t.Fatalf("mirror: %+v", res)
	}
}

// 13절 10: 자격 증명이 든 원격 주소는 기록에 가린 꼴로만. PR은 가짜 gh로.
func TestGitRedactAndPR(t *testing.T) {
	f := newGitFix(t)
	cred := "https://user:sekrit-tok@example.invalid/r.git"
	gitT(t, f.work, "remote", "set-url", "origin", cred)
	gitT(t, f.work, "config", "url."+f.remote+".insteadOf", cred) // 실제로는 로컬 bare로
	fake := filepath.Join(f.dir, "fakegh")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\ncase \"$1\" in\nauth) exit 0;;\npr) echo 'Creating pull request ghp_ABCDEFGHIJKLMNOPQRSTUV'; echo https://github.com/x/y/pull/7;;\nrepo) echo \"$FAKE_VIS\";;\nesac\n"), 0o755)
	old := ghBin
	ghBin = fake
	defer func() { ghBin = old }()
	f.sync(true, false)
	if ok, _, c := f.before(false); !ok {
		t.Fatal(c)
	}
	commitT(t, f.work, "e.txt", "5")
	res, _ := f.s.gitPush("R-9", "R-9", f.work, "제목", false)
	if !res.OK || res.PR != "https://github.com/x/y/pull/7" || res.Pushed.Remote != "https://***@example.invalid/r.git" {
		t.Fatalf("올리기·PR: %+v", res)
	}
	b, _ := os.ReadFile(filepath.Join(f.dir, "gitsync.json"))
	if strings.Contains(string(b), "sekrit") || strings.Contains(string(b), "ghp_") || strings.Contains(string(b), "Creating") {
		t.Fatalf("gitsync.json에 비밀·gh 원문: %s", b)
	}
	if fi, _ := os.Stat(filepath.Join(f.dir, "gitsync.json")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("권한 %v", fi.Mode().Perm())
	}
	// gh가 없으면 push까지만
	ghBin = filepath.Join(f.dir, "없음")
	commitT(t, f.work, "f.txt", "6")
	res, _ = f.s.gitPush("R-9", "R-9", f.work, "제목", true)
	if !res.OK || res.PR != "" || !strings.Contains(res.PRNote, "gh") {
		t.Fatalf("gh 없음: %+v", res)
	}
	for in, want := range map[string]string{
		"fatal: https://a:b@host/x":            "fatal: https://***@host/x",
		"ssh://git@github.com/x":               "ssh://***@github.com/x",
		"token ghp_0123456789abcdefABCDEF end": "token *** end",
		"git@github.com:x/y.git":               "git@github.com:x/y.git", // scp 꼴은 비밀이 없다
	} {
		if got := redactGit(in); got != want {
			t.Fatalf("redact %q = %q", in, got)
		}
	}
}

// 개발총괄 덧붙임: 브랜치의 Mac 부분 슬러그
func TestGitSlug(t *testing.T) {
	for in, want := range map[string]string{
		"M2":                    "m2",
		"작업용 맥":                 "abcdef",
		"🍎 Mac":                 "mac",
		"--":                    "abcdef",
		"   ":                   "abcdef",
		"My  Big--Mac__2":       "my-big-mac-2",
		strings.Repeat("a", 70): strings.Repeat("a", 24),
	} {
		if got := macSlug(in, "ABCDEF123"); got != want {
			t.Fatalf("slug %q = %q, want %q", in, got, want)
		}
	}
}

// 켜기 API: 원격 없음 400, autoPush는 private이 아니면 confirm, 사람 화면만
func TestGitProjectAPI(t *testing.T) {
	f := newGitFix(t)
	fake := filepath.Join(f.dir, "fakegh")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\ncase \"$1\" in\nauth) exit 0;;\nrepo) echo \"$FAKE_VIS\";;\nesac\n"), 0o755)
	old := ghBin
	ghBin = fake
	defer func() { ghBin = old }()
	gitT(t, f.work, "remote", "set-url", "origin", "https://github.com/x/y.git")
	post := func(actor, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.s.projectGit(rec, gitReq("POST", "/api/projects/x/git", actor, body, map[string]string{"id": f.proj}))
		return rec
	}
	if c := post("mac", `{"mode":"bad"}`).Code; c != 400 {
		t.Fatalf("bad mode %d", c)
	}
	if c := post("hook:R-1", `{"mode":"sync"}`).Code; c != 403 {
		t.Fatalf("hook %d", c)
	}
	t.Setenv("FAKE_VIS", "PRIVATE")
	if rec := post("mac", `{"mode":"sync","autoPush":true}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"visibility":"private"`) {
		t.Fatalf("private: %d %s", rec.Code, rec.Body)
	}
	_ = post("mac", `{"autoPush":false}`)
	t.Setenv("FAKE_VIS", "PUBLIC")
	if rec := post("device:phone1", `{"autoPush":true}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), `"confirm-public"`) || !strings.Contains(rec.Body.String(), `"public"`) {
		t.Fatalf("public confirm 없이: %d %s", rec.Code, rec.Body)
	}
	if f.s.projects.GitCfg(f.proj).AutoPush {
		t.Fatal("409인데 켜짐")
	}
	if rec := post("mac", `{"autoPush":true,"confirm":true}`); rec.Code != 200 || !f.s.projects.GitCfg(f.proj).AutoPush {
		t.Fatalf("public confirm: %d %s", rec.Code, rec.Body)
	}
	_ = post("mac", `{"autoPush":false}`)
	ghBin = filepath.Join(f.dir, "없음") // gh 없음 → unknown
	if rec := post("mac", `{"autoPush":true}`); rec.Code != 409 || !strings.Contains(rec.Body.String(), `"unknown"`) {
		t.Fatalf("unknown: %d %s", rec.Code, rec.Body)
	}
	// 원격 없는 저장소는 sync를 켤 수 없다
	gitT(t, f.work, "remote", "remove", "origin")
	_ = f.s.projects.SetGit(f.proj, GitCfg{Mode: "off"})
	if c := post("mac", `{"mode":"sync"}`).Code; c != 400 {
		t.Fatalf("원격 없음 %d", c)
	}
	// 짧은 이름 설정 → 브랜치에 반영
	rec := httptest.NewRecorder()
	f.s.gitSettings(rec, gitReq("PUT", "/api/git/settings", "mac", `{"short":"M3"}`, nil))
	if rec.Code != 200 || f.s.gitShort() != "M3" {
		t.Fatalf("short: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	f.s.gitSettings(rec, gitReq("PUT", "/api/git/settings", "mac", `{"short":"맥"}`, nil))
	if rec.Code != 400 {
		t.Fatalf("한글 short %d", rec.Code)
	}
	if b, _ := f.s.gitBranch("R-9", ""); b != "railpunch/m3-R-9" {
		t.Fatalf("branch %s", b)
	}
}

// 자동 올리기(기본 꺼짐), 세션 기록 읽기 권한, 지우기·정리
func TestGitAutoPushAndCleanup(t *testing.T) {
	f := newGitFix(t)
	f.sync(false, false)
	if ok, _, c := f.before(false); !ok {
		t.Fatal(c)
	}
	sess := &Session{ID: "R-9", Agent: "claude", Project: f.proj, Dir: f.work, Meta: json.RawMessage(`{"id":"R-9"}`)}
	f.s.sessions["R-9"] = sess
	commitT(t, f.work, "e.txt", "5")
	n := len(f.remoteRefs())
	f.s.gitAutoPush(sess) // autoPush 꺼짐 → 그대로
	time.Sleep(300 * time.Millisecond)
	if len(f.remoteRefs()) != n {
		t.Fatal("autoPush 꺼졌는데 올라감")
	}
	f.sync(false, true)
	f.s.gitAutoPush(sess)
	deadline := time.Now().Add(30 * time.Second)
	for len(f.remoteRefs()) == n && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if len(f.remoteRefs()) != n+1 {
		t.Fatal("autoPush 켜졌는데 안 올라감")
	}
	// 세션 기록 읽기: 사람 화면은 됨, hook·모름은 403, 없는 세션 404
	get := func(actor, id string) int {
		rec := httptest.NewRecorder()
		f.s.sessionGit(rec, gitReq("GET", "/api/sessions/"+id+"/git", actor, "", map[string]string{"id": id}))
		return rec.Code
	}
	waitPushed := time.Now().Add(30 * time.Second) // 뒤에서 기록을 쓰는 중일 수 있다(부하 때 git이 느림). 바쁨이 풀릴 때까지
	for time.Now().Before(waitPushed) {
		rec, _ := f.s.gits.get("R-9")
		f.s.gits.mu.Lock()
		busy := f.s.gits.busy["R-9"]
		f.s.gits.mu.Unlock()
		if rec.Pushed != nil && !busy {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if get("mac", "R-9") != 200 || get("device:phone1", "R-9") != 200 || get("hook:R-9", "R-9") != 403 || get("", "R-9") != 403 || get("mac", "R-77") != 404 {
		t.Fatal("세션 기록 권한")
	}
	// [브랜치 올리기] HTTP: 새 커밋 없음 → 200 no-commits
	rec := httptest.NewRecorder()
	f.s.sessionGitPush(rec, gitReq("POST", "/api/sessions/R-9/git/push", "mac", `{}`, map[string]string{"id": "R-9"}))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "no-commits") {
		t.Fatalf("push HTTP: %d %s", rec.Code, rec.Body)
	}
	// 정리: 살아 있는 세션·보관함 항목만 남는다
	f.s.gits.put("R-gone", gitRec{Project: f.proj})
	f.s.gitPrune()
	if _, ok := f.s.gits.get("R-gone"); ok {
		t.Fatal("prune 안 됨")
	}
	if _, ok := f.s.gits.get("R-9"); !ok {
		t.Fatal("살아 있는 세션 기록을 지움")
	}
	f.s.gits.forget("R-9")
	if g2 := loadGitStore(f.dir); len(g2.Recs) != 0 {
		t.Fatalf("지운 기록이 파일에 남음: %+v", g2.Recs)
	}
}

// 주인 쪽 g.done: 결과만 받고, 크기·세션 번호를 검사하고, 주소를 다시 가린다. 이 Mac 화면만 읽음
func TestGitFromWorker(t *testing.T) {
	s := &Server{gits: loadGitStore(t.TempDir())}
	s.gitFromWorker("w1", []byte(`{"t":"g.done","session":"R-3","branch":"railpunch/m2-R-3","pr":"https://a:b@github.com/x/y/pull/1","pushed":{"branch":"railpunch/m2-R-3","remote":"https://u:tok@h/r.git","commits":2}}`))
	s.gitFromWorker("w1", []byte(`{"t":"g.done","session":"../x"}`))
	s.gitFromWorker("w1", []byte(`{"t":"g.done","session":"R-4","code":"`+strings.Repeat("x", 20<<10)+`"}`))
	get := func(actor string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.macGit(rec, gitReq("GET", "/api/macs/w1/git", actor, "", map[string]string{"id": "w1"}))
		return rec
	}
	rec := get("mac")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `"R-3"`) || strings.Contains(body, "../x") || strings.Contains(body, "R-4") || strings.Contains(body, "tok") || strings.Contains(body, "a:b@") {
		t.Fatalf("g.done: %d %s", rec.Code, body)
	}
	if get("device:phone1").Code != 403 {
		t.Fatal("휴대폰이 일꾼 git 결과를 읽음")
	}
}

// 감사 고침: git 길 요청한 쪽 허용 목록, 원격 이름이 「-」로 시작하면 거절
func TestGitActorAndRemoteName(t *testing.T) {
	f := newGitFix(t)
	f.s.rtc = &RTC{devices: []rtcDevice{{ID: "phone1", Kind: "app"}, {ID: "web1", Kind: "web"}, {ID: "boss", Kind: "mac"}, {ID: "newmac", Kind: "mac", Pending: true}, {ID: "old1", Kind: ""}}}
	get := func(actor string) int {
		rec := httptest.NewRecorder()
		f.s.projectGit(rec, gitReq("GET", "/api/projects/x/git", actor, "", map[string]string{"id": f.proj}))
		return rec.Code
	}
	for a, want := range map[string]int{"mac": 200, "device:phone1": 200, "device:web1": 200, "device:boss": 200,
		"device:newmac": 403, "device:old1": 403, "device:nobody": 403, "hook:R-1": 403, "": 403} {
		if c := get(a); c != want {
			t.Fatalf("%s: %d, want %d", a, c, want)
		}
	}
	// 같은 판정 함수라도 mark 길은 주인 Mac도 403
	if ok, _ := f.s.screenActor(gitReq("GET", "/", "device:boss", "", nil), false); ok {
		t.Fatal("mark 길에서 주인 Mac 허용")
	}
	f.s.rtc = nil
	if get("device:phone1") != 403 {
		t.Fatal("rtc nil인데 device 허용")
	}

	f.sync(false, false)
	gitT(t, f.work, "config", "branch.main.remote", "--upload-pack=touch PWNED")
	if ok, _, c := f.before(false); ok || (c != "git-fetch-failed" && c != "git-no-upstream") {
		t.Fatalf("fetch 쪽 「-」 원격: %v %s", ok, c)
	}
	if _, err := os.Stat(filepath.Join(f.work, "PWNED")); err == nil {
		t.Fatal("fetch에서 옵션으로 읽힘")
	}
	gitT(t, f.work, "config", "branch.main.remote", "origin")
	for r, want := range map[string]bool{"origin": true, "up-stream": true, "-x": false, "--upload-pack=x": false, "": false, "a b": false} {
		if okRemote(r) != want {
			t.Fatalf("okRemote(%q)", r)
		}
	}
	if ok, _, c := f.before(false); !ok {
		t.Fatal(c)
	}
	rec, _ := f.s.gits.get("R-9")
	rec.Remote = "--receive-pack=touch PWNED"
	f.s.gits.put("R-9", rec)
	commitT(t, f.work, "e.txt", "5")
	n := len(f.remoteRefs())
	res, _ := f.s.gitPush("R-9", "R-9", f.work, "t", false)
	if res.OK || res.Code != "git-push-failed" || len(f.remoteRefs()) != n {
		t.Fatalf("push 쪽 「-」 원격: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(f.work, "PWNED")); err == nil {
		t.Fatal("옵션으로 읽힘")
	}
}

// 「403」이 경로·주소에 우연히 든 실패는 인증 실패가 아니다(전체 시험에서 임시 폴더 이름 …403… 때문에 흔들리던 것)
func TestClassifyPush403(t *testing.T) {
	for _, c := range []struct{ se, want string }{
		{"error: failed to push some refs to '/var/folders/T/TestGitPush1234036/001/remote.git'", "git-push-failed"},
		{"fatal: unable to access 'https://github.com/x/y.git/': The requested URL returned error: 403", "git-auth"},
		{"remote: HTTP 403 Forbidden", "git-auth"},
		{"fatal: Authentication failed for 'https://github.com/x/y.git/'", "git-auth"},
		{"remote: 403 FORBIDDEN", "git-auth"},
		{"remote: Permission to owner/repo.git denied to someone.\nfatal: unable to access 'https://github.com/owner/repo.git/': The requested URL returned error: 403", "git-auth"},
		{"remote: Permission to owner/repo.git denied to someone.", "git-auth"},
		{"fatal: could not read Username for 'https://github.com': terminal prompts disabled", "git-auth"},
	} {
		if got, _ := classifyPush(t.TempDir(), c.se); got != c.want {
			t.Errorf("%q: %s, 바람 %s", c.se, got, c.want)
		}
	}
}
