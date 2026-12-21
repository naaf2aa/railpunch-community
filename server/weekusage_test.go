package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// weekEnv: 임시 HOME·CODEX_HOME 아래 원문 폴더와 줄 쓰기 도구.
type weekEnv struct {
	t      *testing.T
	home   string
	claude string // ~/.claude/projects/p
	codex  string // $CODEX_HOME/sessions/2026/12/10
}

func newWeekEnv(t *testing.T) *weekEnv {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	e := &weekEnv{t: t, home: home, claude: filepath.Join(home, ".claude", "projects", "p"), codex: filepath.Join(home, ".codex", "sessions", "2026", "12", "10")}
	for _, d := range []string{e.claude, e.codex} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *weekEnv) write(path, text string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		e.t.Fatal(err)
	}
}

func (e *weekEnv) rollout(sid string) string {
	return filepath.Join(e.codex, "rollout-2026-12-10T09-00-00-"+sid+".jsonl")
}

func claudeLine(id, model string, at time.Time, in, out int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"model":%q,"usage":{"input_tokens":%d,"output_tokens":%d}}}`+"\n", at.UTC().Format(time.RFC3339Nano), id, model, in, out)
}

func codexLine(at time.Time, last, total int) string {
	return fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":%d},"total_token_usage":{"input_tokens":%d}}}}`+"\n", at.UTC().Format(time.RFC3339Nano), last, total)
}

func weekNow(w *weekUsage, now time.Time) (int64, int64, bool) {
	v, err := w.view(context.Background(), nil, now)
	if err != nil {
		panic(err)
	}
	return v["sessions"].(int64), v["background"].(int64), v["partial"].(bool)
}

func weekView(t *testing.T, w *weekUsage, bg *bgUsageStore, now time.Time) map[string]any {
	t.Helper()
	v, err := w.view(context.Background(), bg, now)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// freshWeek: 캐시 없이, 처음 만든 지 오래된 목록(처음 7일의 「약」이 끼지 않게).
func freshWeek(now time.Time) *weekUsage {
	w := newWeekUsage("", now)
	w.cacheFor = 0
	w.Created = now.AddDate(0, 0, -30)
	return w
}

const (
	sidA = "019b0000-0000-7000-8000-00000000000a"
	sidB = "019b0000-0000-7000-8000-00000000000b"
	sidC = "019b0000-0000-7000-8000-00000000000c"
)

// 같은 원문을 두 세션(다시 열기·Chrome 다시 열기)이 읽어도 한 번. Claude 같은 id는 한 번(파일 안 마지막 줄, 복사된 파일 사이에서도 한 번).
func TestWeekUseSamePathAndClaudeIDs(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	a := filepath.Join(e.claude, "a.jsonl")
	e.write(a, claudeLine("m1", "claude-x", now, 100, 0)+claudeLine("m1", "claude-x", now, 100, 50)+claudeLine("m2", "claude-x", now, 1_000, 0))
	w := freshWeek(now)
	w.noteSession(&Session{ID: "R-1", Agent: "claude", Transcript: a}, now)
	w.noteSession(&Session{ID: "R-1-2", Agent: "claude", Transcript: a}, now)
	if s, _, p := weekNow(w, now); s != 150+1_000 || p {
		t.Fatalf("같은 원문 %d %v, 1,150이어야", s, p)
	}
	b := filepath.Join(e.claude, "b.jsonl") // 다시 열기가 옛 대화를 새 원문에 복사
	e.write(b, claudeLine("m1", "claude-x", now, 100, 50)+claudeLine("m2", "claude-x", now, 1_000, 0)+claudeLine("m3", "claude-x", now, 7, 0))
	w.addPath("claude", b, now)
	if s, _, _ := weekNow(w, now); s != 1_157 {
		t.Fatalf("복사된 원문 %d, 1,157이어야", s)
	}
}

// <synthetic>(한도 오류 글)·사람 줄은 세지 않는다.
func TestWeekUseSkipsSynthetic(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	a := filepath.Join(e.claude, "s.jsonl")
	e.write(a, claudeLine("x1", "<synthetic>", now, 9_999, 0)+`{"type":"user","timestamp":"`+now.UTC().Format(time.RFC3339)+`","message":{"content":"usage"}}`+"\n"+claudeLine("x2", "claude-x", now, 10, 0))
	w := freshWeek(now)
	w.addPath("claude", a, now)
	if s, _, _ := weekNow(w, now); s != 10 {
		t.Fatalf("synthetic 제외 %d, 10이어야", s)
	}
}

// 7일 창: 오늘 포함 7일의 첫날 0시부터. 수정 시각이 창보다 이른 원문은 읽지 않는다.
func TestWeekUseSevenDayBoundary(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.Local)
	firstDay := time.Date(2026, 12, 11, 0, 0, 0, 0, time.Local)
	a := filepath.Join(e.claude, "d.jsonl")
	e.write(a, claudeLine("old", "m", firstDay.Add(-time.Second), 1_000_000, 0)+claudeLine("in", "m", firstDay, 30, 0)+claudeLine("today", "m", now, 12, 0))
	os.Chtimes(a, now, now)
	w := freshWeek(now)
	w.addPath("claude", a, now)
	v := weekView(t, w, nil, now)
	if v["sessions"].(int64) != 42 || v["since"] != "2026-12-11" {
		t.Fatalf("7일 창 %+v", v)
	}
	old := filepath.Join(e.claude, "old.jsonl")
	e.write(old, claudeLine("o2", "m", firstDay.Add(-48*time.Hour), 5, 0))
	os.Chtimes(old, firstDay.Add(-time.Hour), firstDay.Add(-time.Hour))
	w.addPath("claude", old, now)
	if s, _, _ := weekNow(w, now); s != 42 || w.files[old] != nil {
		t.Fatalf("창 밖 파일 %d", s)
	}
}

// Codex: last_token_usage를 더하고, 누적이 바로 앞과 같은 줄(다시 알림)은 뺀다. 번호만 알아도 rollout으로 푼다. 복사된 rollout도 한 번.
func TestWeekUseCodexIncrements(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	t1, t2, t3 := now.Add(-3*time.Minute), now.Add(-2*time.Minute), now.Add(-time.Minute)
	e.write(e.rollout(sidA), codexLine(t1, 100, 100)+codexLine(t1.Add(time.Second), 100, 100)+codexLine(t2, 40, 140)+codexLine(t3, 60, 200))
	w := freshWeek(now)
	w.noteSession(&Session{ID: "R-2", Agent: "codex", CodexSID: sidA}, now)
	if s, _, _ := weekNow(w, now); s != 200 {
		t.Fatalf("Codex 증가분 합 %d, 200이어야", s)
	}
	e.write(e.rollout(sidB), codexLine(t1, 100, 100)+codexLine(t2, 40, 140)+codexLine(now, 5, 205))
	w.addPath("codex", e.rollout(sidB), now)
	if s, _, _ := weekNow(w, now); s != 205 {
		t.Fatalf("복사된 rollout %d, 205이어야", s)
	}
}

// ③ Codex /new: 원문 경로 없이 번호만 바뀌어도(20초 관찰 전) 앞 대화와 새 대화를 모두 센다.
func TestWeekUseCodexNewBySID(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	e.write(e.rollout(sidA), codexLine(now.Add(-time.Minute), 300, 300))
	e.write(e.rollout(sidB), codexLine(now, 20, 20))
	w := freshWeek(now)
	x := &Session{ID: "R-3", Agent: "codex", CodexSID: sidA}
	w.noteSession(x, now) // 훅이 번호를 알림
	x.CodexSID = sidB     // /new: 새 번호만 옴
	w.noteSession(x, now)
	if s, _, _ := weekNow(w, now); s != 320 {
		t.Fatalf("/new 앞뒤 %d, 320이어야", s)
	}
	// 번호가 맞지 않는 원문 경로는 넣지 않는다
	w.noteSession(&Session{ID: "R-4", Agent: "codex", CodexSID: sidC, Transcript: e.rollout(sidA)}, now)
	if _, ok := w.Paths[e.rollout(sidA)]; ok {
		t.Fatal("번호가 다른 원문을 넣음")
	}
}

// ④ 서브에이전트: Claude 서브에이전트 원문과 Codex 자식 스레드도 센다. 부모·자식에 같은 메시지가 있으면 한 번.
func TestWeekUseSubagents(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	parent := filepath.Join(e.claude, "parent.jsonl")
	sub := filepath.Join(e.claude, "parent", "subagents", "agent-1.jsonl")
	os.MkdirAll(filepath.Dir(sub), 0o700)
	e.write(parent, claudeLine("p1", "m", now, 100, 0)+claudeLine("shared", "m", now, 40, 0))
	e.write(sub, claudeLine("s1", "m", now, 7, 0)+claudeLine("shared", "m", now, 40, 0))
	w := freshWeek(now)
	w.addPath("claude", parent, now)
	w.addPath("claude", sub, now) // SubagentStop의 agent_transcript_path
	e.write(e.rollout(sidA), codexLine(now.Add(-time.Minute), 500, 500))
	e.write(e.rollout(sidB), codexLine(now, 9, 9)+codexLine(now.Add(-time.Minute), 500, 500)) // 자식 스레드(부모와 같은 줄 하나)
	w.addSID(sidA, now)
	w.addSID(sidB, now) // notify를 건너뛴 자식 스레드 번호
	if s, _, _ := weekNow(w, now); s != 100+40+7+500+9 {
		t.Fatalf("서브에이전트 합 %d, 656이어야", s)
	}
}

// ① 등록 뒤 파일이나 상위 폴더가 링크로 바뀌어도 허용 폴더 밖을 읽지 않는다(그 파일은 빼고 partial).
func TestWeekUseSymlinkAfterRegister(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	outside := t.TempDir()
	secret := filepath.Join(outside, "x.jsonl")
	e.write(secret, claudeLine("secret", "m", now, 9_000, 0))

	a := filepath.Join(e.claude, "a.jsonl")
	e.write(a, claudeLine("a1", "m", now, 1, 0))
	sub := filepath.Join(e.claude, "sub")
	os.MkdirAll(sub, 0o700)
	b := filepath.Join(sub, "x.jsonl")
	e.write(b, claudeLine("b1", "m", now, 2, 0))
	w := freshWeek(now)
	w.addPath("claude", a, now)
	w.addPath("claude", b, now)
	if s, _, p := weekNow(w, now); s != 3 || p {
		t.Fatalf("처음 %d %v", s, p)
	}
	os.Remove(a)
	if err := os.Symlink(secret, a); err != nil { // 파일이 링크로
		t.Fatal(err)
	}
	os.RemoveAll(sub)
	if err := os.Symlink(outside, sub); err != nil { // 상위 폴더가 링크로
		t.Fatal(err)
	}
	if s, _, p := weekNow(w, now); s != 0 || !p {
		t.Fatalf("링크로 바뀐 뒤 %d %v, 0·partial이어야", s, p)
	}
}

// ② 집계하는 중에도 등록은 바로 돌아오고, 동시 조회는 진행 중인 계산 하나를 함께 기다린다.
func TestWeekUseRegisterDuringCompute(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	a := filepath.Join(e.claude, "c.jsonl")
	e.write(a, claudeLine("c1", "m", now, 5, 0))
	w := freshWeek(now)
	w.addPath("claude", a, now)
	entered, release := make(chan struct{}), make(chan struct{})
	var scans atomic.Int32
	w.scanHook = func() {
		if scans.Add(1) == 1 {
			close(entered)
		}
		<-release
	}
	w.cacheFor = time.Minute
	res := make(chan int64, 2)
	go func() { s, _, _ := weekNow(w, now); res <- s }()
	<-entered
	go func() { s, _, _ := weekNow(w, now); res <- s }() // 같은 계산을 기다린다
	done := make(chan struct{})
	go func() {
		w.addPath("claude", filepath.Join(e.claude, "d.jsonl"), now)
		w.addSID(sidA, now)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("집계 중 등록이 막힘")
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	if a, b := <-res, <-res; a != 5 || b != 5 || scans.Load() != 1 {
		t.Fatalf("함께 기다림 %d %d, 파일 읽기 %d번", a, b, scans.Load())
	}
}

// 파일이 커지면 이어 읽고(쓰다 만 줄은 다음에), 줄거나 같은 크기로 다시 쓰이면 처음부터 다시 읽는다. 30초 캐시.
func TestWeekUseGrowAndShrink(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	a := filepath.Join(e.claude, "g.jsonl")
	e.write(a, claudeLine("g1", "m", now, 10, 0))
	w := freshWeek(now)
	w.addPath("claude", a, now)
	if s, _, _ := weekNow(w, now); s != 10 {
		t.Fatal(s)
	}
	off := w.files[a].offset
	half := claudeLine("g2", "m", now, 20, 0)
	e.write(a, half[:len(half)/2])
	if s, _, _ := weekNow(w, now); s != 10 || w.files[a].offset != off {
		t.Fatalf("쓰다 만 줄 %d %d", s, w.files[a].offset)
	}
	e.write(a, half[len(half)/2:]+claudeLine("g3", "m", now, 3, 0))
	ent := w.files[a].entries
	if s, _, _ := weekNow(w, now); s != 33 {
		t.Fatalf("이어 읽기 %d, 33이어야", s)
	}
	if fmt.Sprintf("%p", ent) != fmt.Sprintf("%p", w.files[a].entries) {
		t.Fatal("커졌는데 처음부터 다시 읽음")
	}
	os.WriteFile(a, []byte(claudeLine("z1", "m", now, 4, 0)), 0o600) // 줄어듦
	if s, _, _ := weekNow(w, now); s != 4 {
		t.Fatalf("줄어든 뒤 %d, 4여야", s)
	}
	os.WriteFile(a, []byte(claudeLine("z1", "m", now, 9, 0)), 0o600) // 같은 크기로 다시 씀(⑧)
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(a, later, later)
	if s, _, _ := weekNow(w, now); s != 9 {
		t.Fatalf("같은 크기 다시 쓰기 %d, 9여야", s)
	}
	w.cacheFor = time.Minute
	weekNow(w, now)
	e.write(a, claudeLine("z2", "m", now, 100, 0))
	if s, _, _ := weekNow(w, now.Add(10*time.Second)); s != 9 {
		t.Fatalf("캐시 %d", s)
	}
	if s, _, _ := weekNow(w, now.Add(2*time.Minute)); s != 109 {
		t.Fatalf("캐시 지난 뒤 %d", s)
	}
}

// 파일당 읽기 상한과 한 번 집계의 모든 양 상한을 넘으면 partial.
func TestWeekUsePartial(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	a := filepath.Join(e.claude, "p.jsonl")
	for i := 0; i < 20; i++ {
		e.write(a, claudeLine(fmt.Sprintf("p%02d", i), "m", now, 1, 0))
	}
	line := int64(len(claudeLine("p00", "m", now, 1, 0)))
	w := freshWeek(now)
	w.limit = line*3 + line/2 // 끝 3줄 반: 잘린 줄은 버리고 3줄
	w.addPath("claude", a, now)
	if s, _, partial := weekNow(w, now); !partial || s != 3 {
		t.Fatalf("partial %v %d", partial, s)
	}
	w2 := freshWeek(now)
	w2.addPath("claude", a, now)
	if s, _, partial := weekNow(w2, now); partial || s != 20 {
		t.Fatalf("상한 안 %v %d", partial, s)
	}
	w3 := freshWeek(now)
	w3.total = line * 5 // 모든 양 상한
	w3.addPath("claude", a, now)
	if _, _, partial := weekNow(w3, now); !partial {
		t.Fatal("모든 양 상한")
	}
}

// ⑦ 열지 못한 파일(없는 파일은 빼고), 32MiB 넘는 한 줄은 partial.
func TestWeekUseFailureMarksPartial(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	w := freshWeek(now)
	w.addPath("claude", filepath.Join(e.claude, "missing.jsonl"), now)
	if _, _, p := weekNow(w, now); p {
		t.Fatal("없는 파일로 partial")
	}
	locked := filepath.Join(e.claude, "locked.jsonl")
	e.write(locked, claudeLine("l1", "m", now, 3, 0))
	os.Chmod(locked, 0)
	t.Cleanup(func() { os.Chmod(locked, 0o600) })
	w.addPath("claude", locked, now)
	if f, err := os.Open(locked); err == nil { // 관리자 권한이면 열려 버린다
		f.Close()
		t.Log("권한 시험은 건너뜀(열림)")
	} else if _, _, p := weekNow(w, now); !p {
		t.Fatal("열지 못한 파일인데 partial 아님")
	}
	w2 := freshWeek(now)
	big := filepath.Join(e.claude, "big.jsonl")
	e.write(big, claudeLine("ok", "m", now, 2, 0)+`{"type":"assistant","x":"`+strings.Repeat("a", weekLineLimit+10)+"\"}\n"+claudeLine("ok2", "m", now, 3, 0))
	w2.limit = 1 << 30
	w2.addPath("claude", big, now)
	if s, _, p := weekNow(w2, now); !p || s != 5 {
		t.Fatalf("긴 줄 %d %v", s, p)
	}
}

// ⑤ 목록을 처음 만들 때 한 번, 최근 7일 안에 보관된 항목의 원문·SID를 가져온다. 처음 7일은 partial. 경로·SID는 14일 지나면 뺀다(⑨).
func TestWeekUseBackfillAndPaths(t *testing.T) {
	e := newWeekEnv(t)
	dir := t.TempDir()
	now := time.Now()
	a := filepath.Join(e.claude, "k.jsonl")
	e.write(a, claudeLine("k1", "m", now, 5, 0))
	e.write(e.rollout(sidA), codexLine(now, 11, 11))
	old := filepath.Join(e.claude, "old.jsonl")
	e.write(old, claudeLine("o1", "m", now, 1_000, 0))
	items := []ShelfItem{
		{Agent: "claude", TransPath: a, EndedAt: now.Add(-48 * time.Hour)},
		{Agent: "codex", CodexSID: sidA, BuildAt: now.Add(-72 * time.Hour)},
		{Agent: "claude", TransPath: old, EndedAt: now.AddDate(0, 0, -10)}, // 7일보다 전
		{Agent: "claude", TransPath: "/etc/passwd", EndedAt: now},
		{Agent: "codex", CodexSID: "not-a-sid", EndedAt: now},
	}
	w := newWeekUsage(dir, now)
	w.cacheFor = 0
	w.backfill(items, now)
	if len(w.Paths) != 1 || len(w.SIDs) != 1 {
		t.Fatalf("가져오기 %v %v", w.Paths, w.SIDs)
	}
	if s, _, p := weekNow(w, now); s != 16 || !p { // 처음 만든 날: 약
		t.Fatalf("처음 %d %v", s, p)
	}
	if _, _, p := weekNow(w, now.AddDate(0, 0, 8)); p {
		t.Fatal("8일 뒤에도 약")
	}
	v := newWeekUsage(dir, now.Add(time.Hour)) // 다시 켜도 가져오기는 한 번, 만든 때는 그대로
	v.backfill(append(items, ShelfItem{Agent: "claude", TransPath: old, EndedAt: now}), now)
	if !v.Created.Equal(w.Created) || len(v.Paths) != 1 || len(v.SIDs) != 1 {
		t.Fatalf("다시 켠 뒤 %v %v %v", v.Created, v.Paths, v.SIDs)
	}
	// 14일 지난 항목은 복원·조회에서 뺀다
	if r := newWeekUsage(dir, now.AddDate(0, 0, 14)); len(r.Paths) != 0 || len(r.SIDs) != 0 {
		t.Fatalf("14일 지난 복원 %v %v", r.Paths, r.SIDs)
	}
	v.cacheFor = 0
	if s, _, _ := weekNow(v, now.AddDate(0, 0, 14)); s != 0 {
		t.Fatalf("14일 지난 조회 %d", s)
	}
	os.WriteFile(filepath.Join(dir, "usage-week.json"), []byte(`{"created":"2026-12-01T00:00:00Z","paths":{"`+a+`":null,"/etc/passwd":{"agent":"claude","seen":"2999-01-01"},"x.jsonl":{"agent":"shell"}},"sids":{"bad":"2999-01-01"}}`), 0o600)
	if c := newWeekUsage(dir, now); len(c.Paths) != 0 || len(c.SIDs) != 0 || c.Created.IsZero() {
		t.Fatalf("손상 항목 %v %v", c.Paths, c.SIDs)
	}
	bg := &bgUsageStore{Days: map[string]map[string]*bgAgg{
		now.Format("2006-01-02"):                   {"summary": {Input: 10, Output: 20}},
		now.AddDate(0, 0, -6).Format("2006-01-02"): {"plan": {CacheWrite: 30, CacheRead: 40}},
		now.AddDate(0, 0, -7).Format("2006-01-02"): {"plan": {Input: 1_000}},
	}}
	if out := weekView(t, freshWeek(now), bg, now); out["background"].(int64) != 100 || out["partial"].(bool) {
		t.Fatalf("앞 작업 %+v", out)
	}
}

// Codex 자동 배정: --json 출력의 사용량을 남긴다. 빈 값·음수·입력보다 큰 캐시·1억 넘음·읽지 못함은 횟수만.
func TestCodexDispatchUsage(t *testing.T) {
	out := []byte(`{"type":"thread.started"}
{"type":"turn.completed","usage":{"input_tokens":1200,"cached_input_tokens":200,"output_tokens":30}}`)
	a := codexDispatchUsage("gpt-x", out)
	if a.NoUsage != 0 || a.Input != 1000 || a.CacheRead != 200 || a.Output != 30 || a.Models["codex:gpt-x"] != 1 {
		t.Fatalf("사용량 %+v", a)
	}
	for _, bad := range []string{
		"엉뚱한 글",
		`{"type":"turn.completed","usage":{}}`,
		`{"type":"turn.completed","usage":{"input_tokens":-5,"output_tokens":30}}`,
		`{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":500,"output_tokens":3}}`,
		`{"type":"turn.completed","usage":{"input_tokens":200000000,"output_tokens":3}}`,
	} {
		if b := codexDispatchUsage("gpt-x", []byte(bad)); b.NoUsage != 1 || b.Input != 0 || b.Output != 0 {
			t.Fatalf("%s → %+v", bad, b)
		}
	}
}

func TestWeekUseGet(t *testing.T) {
	oldBg := bgUsage.Load()
	bgUsage.Store(nil)
	t.Cleanup(func() { bgUsage.Store(oldBg) })
	w := httptest.NewRecorder()
	(&Server{}).weekUsageGet(w, httptest.NewRequest("GET", "/api/usage/week", nil))
	var body struct {
		Sessions, Background int64
		Since                string
		Partial              *bool
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Sessions != 0 || body.Background != 0 || body.Since == "" || body.Partial == nil {
		t.Fatalf("GET %s %v", w.Body.String(), err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("캐시")
	}
}
