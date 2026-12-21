package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalDataTrees(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	original := filepath.Join(outside, "note.md")
	if err := os.WriteFile(original, []byte("원본"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk := newWikiAt(home)
	if _, err := wk.writeNow("project", "일반/노트", "본문", "시험"); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(wk.projectDir("project"), "별칭")
	if err := os.Symlink(outside, dirLink); err != nil {
		t.Fatal(err)
	}
	fileLink := filepath.Join(wk.projectDir("project"), "note.md")
	if err := os.Symlink(original, fileLink); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"별칭/note", "note"} {
		if _, err := wk.read("project", title); !errors.Is(err, errLocalLink) {
			t.Fatalf("위키 링크 읽기 오류: %s: %v", title, err)
		}
		if _, err := wk.writeNow("project", title, "변경", "시험"); !errors.Is(err, errLocalLink) {
			t.Fatalf("위키 링크 쓰기 오류: %s: %v", title, err)
		}
	}
	if got := wk.list("project"); len(got) != 1 || got[0].Title != "일반/노트" {
		t.Fatalf("위키 목록: %+v", got)
	}
	s := &Server{home: home}
	archive := s.archiveTree()
	if err := os.MkdirAll(archive.root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(archive.root, "project")); err != nil {
		t.Fatal(err)
	}
	archived := filepath.Join(archive.root, "project", "note.md")
	if _, err := archive.read(archived); err == nil {
		t.Fatal("보관함 링크 읽기 허용")
	}
	if err := archive.write(archived, []byte("변경")); err == nil {
		t.Fatal("보관함 링크 쓰기 허용")
	}
	if err := archive.remove(archived); err == nil {
		t.Fatal("보관함 링크 삭제 허용")
	}
	u := newUploads(home)
	if err := os.MkdirAll(u.root, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Symlink(outside, filepath.Join(u.root, now.Format("2006-01"))); err != nil {
		t.Fatal(err)
	}
	if up, err := u.start("mac", "new.md", "", "", now); err == nil {
		up.f.Close()
		t.Fatal("첨부 링크 쓰기 허용")
	}
	projectRoot := filepath.Join(home, "프로젝트")
	if err := os.Symlink(outside, projectRoot); err != nil {
		t.Fatal(err)
	}
	reg := &Registry{home: home, root: projectRoot}
	if _, err := reg.createProjectDir("새 프로젝트"); err == nil {
		t.Fatal("홈 밖 프로젝트 생성 허용")
	}
	entries, err := os.ReadDir(outside)
	raw, readErr := os.ReadFile(original)
	if err != nil || readErr != nil || len(entries) != 1 || string(raw) != "원본" {
		t.Fatalf("자료 폴더 밖에 변경 발생: %v %v", err, readErr)
	}
	reg.root = filepath.Join(home, "dev", "projects")
	if path, err := reg.createProjectDir("새 프로젝트"); err != nil || path == "" {
		t.Fatalf("홈 안 프로젝트 생성 실패: %v", err)
	}
}

type submitTestTerm struct {
	fakeTerm
	onPaste func()
}

func (t *submitTestTerm) Write(b []byte) (int, error) {
	if strings.HasPrefix(string(b), "\x1b[200~") {
		t.onPaste()
	}
	return t.fakeTerm.Write(b)
}

func TestDeliveryRechecksBeforeSubmit(t *testing.T) {
	session := &Session{Agent: "claude", GateState: "ok", State: "idle", StateAt: time.Now()}
	term := &submitTestTerm{onPaste: func() { session.setState("waiting") }}
	session.term = term
	msg := PendingMsg{ID: "fixture", Text: "대기 확인", Auto: true}
	session.Pending = []PendingMsg{msg}
	s := &Server{}
	if err := s.deliverNow(session, msg, true); !errors.Is(err, errWaiting) {
		t.Fatalf("제출을 보류하지 않음: %v", err)
	}
	if strings.Contains(term.String(), "\r") {
		t.Fatal("보류 뒤 Enter를 보냄")
	}
	if len(session.Pending) != 1 || session.Pending[0].Auto {
		t.Fatal("보류 입력은 사람 확인으로 남아야 함")
	}
	session.setState("idle")
	if err := s.deliverNow(session, msg, true); !errors.Is(err, errTyping) {
		t.Fatalf("확인하기 전 다시 입력함: %v", err)
	}
}

func TestArchiveSummaryRedactsInputs(t *testing.T) {
	s := &Server{token: "fixture-local-value"}
	it := ShelfItem{Title: "password: \"fixture with spaces\""}
	conv := "확인할 본문\n" +
		"Authorization: Bearer fixture-authorization-value\n" +
		"https://localhost/?token=fixture-query-value\n" +
		"fixture-local-value\n" +
		"-----BEGIN PRIVATE KEY-----\nfixture-key-lines\n-----END PRIVATE KEY-----\n"
	got := s.archiveSummaryInput(it, conv)
	for _, value := range []string{"fixture with spaces", "fixture-authorization-value", "fixture-query-value", "fixture-local-value", "fixture-key-lines"} {
		if strings.Contains(got, value) {
			t.Fatalf("요약 입력에 시험 값이 남음: %q", value)
		}
	}
	if !strings.Contains(got, "확인할 본문") {
		t.Fatal("일반 본문이 사라짐")
	}
}

func TestAutoSendWithDecisionHookConfiguredThisRun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	codexNameHome(t)
	for _, tc := range []struct {
		agent string
		args  []string
	}{
		{"claude", claudeBaseArgs(false, dir)},
		{"codex", codexArgs(false)},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			target := &Session{Agent: tc.agent, State: "idle", decideConfiguredHere: launchHasDecideHook(tc.agent, runInShell(tc.agent, tc.args...))}
			sendInitialGateMessage(t, target, true)
		})
	}
}

func TestAutoSendWaitsForDecisionHookAfterRestart(t *testing.T) {
	recovered := resumeSession(sessRec{Agent: "codex", State: "idle", Exited: true})
	recovered.Exited = false
	sendInitialGateMessage(t, recovered, false)
	target := &Session{Agent: "codex", State: "idle", decideConfiguredHere: launchHasDecideHook("codex", []string{"-c", "hooks.PostToolUse=[]"})}
	sendInitialGateMessage(t, target, false)
}

func sendInitialGateMessage(t *testing.T, target *Session, wantAuto bool) {
	t.Helper()
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, filepath.Join(dir, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.SetAutoSend(DefaultID, true); err != nil {
		t.Fatal(err)
	}
	term := &fakeTerm{}
	target.ID, target.Project, target.term = "R-02", DefaultID, term
	sender := &Session{ID: "R-01", Agent: "codex", Project: DefaultID}
	s := &Server{projects: reg, sessions: map[string]*Session{sender.ID: sender, target.ID: target}}
	if _, failed := s.mcpCall(sender, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"추가 지시"}`)); failed {
		t.Fatal("메시지를 등록하지 못함")
	}
	got := term.String()
	if wantAuto {
		if !strings.Contains(got, "추가 지시") || !strings.HasSuffix(got, "\r") || len(target.Pending) != 0 {
			t.Fatal("새 세션에 자동 전달하지 못함")
		}
	} else if got != "" || len(target.Pending) != 1 || target.Pending[0].Auto {
		t.Fatal("첫 결정 훅을 받기 전에는 사람 확인으로 남아야 함")
	}
}

func TestAutoSendDecisionHookSettingSurvivesRestart(t *testing.T) {
	for _, tc := range []struct {
		name     string
		state    string
		wantAuto bool
	}{
		{name: "configured", wantAuto: true},
		{name: "dead", state: "dead"},
		{name: "nohook", state: "nohook"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := &Session{
				ID: "R-02", Agent: "codex", State: "idle", CreatedAt: time.Now(),
				decideConfiguredHere: true,
			}
			switch tc.state {
			case "dead":
				target.decideCheckPostLocked("fixture")
			case "nohook":
				target.markHookLocked(true)
			}
			if target.GateState != tc.state {
				t.Fatalf("관문 상태 = %q, 기대 %q", target.GateState, tc.state)
			}
			s := &Server{sessions: map[string]*Session{target.ID: target}}
			data, err := json.Marshal(s.records())
			if err != nil {
				t.Fatal(err)
			}
			var records []sessRec
			if err := json.Unmarshal(data, &records); err != nil || len(records) != 1 {
				t.Fatalf("세션 기록 복원 실패: %v", err)
			}
			recovered := resumeSession(records[0])
			if recovered.GateState != "" {
				t.Fatal("훅 확인 결과는 재시작을 넘겨 저장하지 않는다")
			}
			recovered.Exited = false // 실제 보관 터미널 대신 입력을 기록하는 시험 터미널을 붙인다.
			sendInitialGateMessage(t, recovered, tc.wantAuto)
		})
	}
}
