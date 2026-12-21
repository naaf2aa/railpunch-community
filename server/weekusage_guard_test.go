package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 5차 감사 재현 시험.

// ② Codex sessions 루트는 처음 허용할 때의 폴더를 기억한다. 바뀌면(다른 폴더로 바꿔치기) Codex 전체를 건너뛰고 partial.
func TestWeekUseCodexRootPinned(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	e.write(e.rollout(sidA), codexLine(now, 50, 50))
	w := freshWeek(now)
	w.addPath("codex", e.rollout(sidA), now)
	if s, _, p := weekNow(w, now); s != 50 || p {
		t.Fatalf("처음 %d %v", s, p)
	}
	sessions := filepath.Join(e.home, ".codex", "sessions")
	if err := os.Rename(sessions, sessions+"-old"); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(e.codex, 0o700) // 같은 자리에 새 폴더, 같은 이름의 원문
	e.write(e.rollout(sidA), codexLine(now, 9_000, 9_000))
	if s, _, p := weekNow(w, now); s != 0 || !p {
		t.Fatalf("루트가 바뀐 뒤 %d %v, 0·partial이어야", s, p)
	}
}

// ③ 계산 중 패닉이 나도 정리되어 다음 조회가 돈다. 기다리는 쪽은 요청이 끝나면 마지막 값을 partial로, 집계에도 시간 제한.
func TestWeekUseFlightCleanup(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	a := filepath.Join(e.claude, "f.jsonl")
	e.write(a, claudeLine("f1", "m", now, 6, 0))
	w := freshWeek(now)
	w.addPath("claude", a, now)
	w.scanHook = func() { panic("시험 패닉") }
	if _, err := w.view(context.Background(), nil, now); err == nil {
		t.Fatal("패닉인데 오류 없음")
	}
	w.scanHook = nil
	w.waitFor = 2 * time.Second
	done := make(chan int64, 1)
	go func() { s, _, _ := weekNow(w, now); done <- s }()
	select {
	case s := <-done:
		if s != 6 {
			t.Fatalf("패닉 뒤 %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("패닉 뒤 조회가 멈춤(flight·calcMu가 남음)")
	}

	// 기다리는 쪽: 요청이 끝나면 마지막 값을 partial로
	release := make(chan struct{})
	w.scanHook = func() { <-release }
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	v, err := w.view(ctx, nil, now.Add(time.Minute))
	if err != nil || v["sessions"].(int64) != 6 || !v["partial"].(bool) {
		t.Fatalf("기다림 끝 %v %v", v, err)
	}
	// 마지막 값이 없으면 바쁨
	w2 := freshWeek(now)
	w2.addPath("claude", a, now)
	w2.scanHook = func() { <-release }
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	if _, err := w2.view(ctx2, nil, now); err != errWeekBusy {
		t.Fatalf("값 없을 때 %v", err)
	}
}

func TestWeekUseCalcTimeLimit(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	w := freshWeek(now)
	for _, n := range []string{"t1.jsonl", "t2.jsonl", "t3.jsonl"} {
		p := filepath.Join(e.claude, n)
		e.write(p, claudeLine(n, "m", now, 1, 0))
		w.addPath("claude", p, now)
	}
	w.calcFor = 50 * time.Millisecond
	w.scanHook = func() { time.Sleep(80 * time.Millisecond) }
	start := time.Now()
	s, _, p := weekNow(w, now)
	if !p || s >= 3 || time.Since(start) > time.Second {
		t.Fatalf("시간 제한 %d %v %v", s, p, time.Since(start))
	}
}

// ④ 실제 읽기는 처음 본 크기·남은 양까지만: 읽는 중에 파일이 커져도 넘지 않고, 남은 양으로 끊으면 다음에 이어 읽는다.
func TestWeekUseReadBudgetWhileGrowing(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	a := filepath.Join(e.claude, "grow.jsonl")
	for i := 0; i < 4; i++ {
		e.write(a, claudeLine("g"+string(rune('a'+i)), "m", now, 1, 0))
	}
	st, _ := os.Stat(a)
	size := st.Size()
	w := freshWeek(now)
	w.addPath("claude", a, now)
	var grown atomic.Bool
	w.readHook = func(p string) { // 읽기 직전 파일이 크게 자란다
		if p == a && grown.CompareAndSwap(false, true) {
			e.write(a, strings.Repeat(claudeLine("late", "m", now, 1_000, 0), 1)+strings.Repeat("x", 2<<20)+"\n")
		}
	}
	if s, _, _ := weekNow(w, now); s != 4 || w.files[a].offset != size {
		t.Fatalf("자라는 중 읽기 %d, offset %d(처음 크기 %d)", s, w.files[a].offset, size)
	}
	// 남은 양 상한: 2줄 반만 읽고 partial, 다음 조회가 이어 읽는다
	b := filepath.Join(e.claude, "budget.jsonl")
	for i := 0; i < 5; i++ {
		e.write(b, claudeLine("b"+string(rune('a'+i)), "m", now, 1, 0))
	}
	line := int64(len(claudeLine("ba", "m", now, 1, 0)))
	w2 := freshWeek(now)
	w2.total = line*2 + line/2
	w2.addPath("claude", b, now)
	if s, _, p := weekNow(w2, now); s != 2 || !p || w2.files[b].offset != line*2 {
		t.Fatalf("남은 양 %d %v offset %d", s, p, w2.files[b].offset)
	}
	if s, _, _ := weekNow(w2, now); s != 4 {
		t.Fatalf("이어 읽기 %d", s)
	}
}

// ⑤ 등록은 메모리만 바꾸고, 저장은 saveNow(저장 고루틴·종료)가 한다.
func TestWeekUseRegisterIsMemoryOnly(t *testing.T) {
	e := newWeekEnv(t)
	dir := t.TempDir()
	now := time.Now()
	w := newWeekUsage(dir, now)
	w.addPath("claude", filepath.Join(e.claude, "m.jsonl"), now)
	w.addSID(sidA, now)
	if _, err := os.Stat(filepath.Join(dir, "usage-week.json")); err == nil {
		t.Fatal("등록이 바로 디스크에 씀")
	}
	w.saveNow()
	if v := newWeekUsage(dir, now); len(v.Paths) != 1 || len(v.SIDs) != 1 {
		t.Fatalf("저장 뒤 %v %v", v.Paths, v.SIDs)
	}
}

// ⑥ 보관함 가져오기: 목록 파일을 미리 쓰지 않고, 가져오기 전에 저장돼도(created 없음) 다음 실행에서 다시 가져온다.
func TestWeekUseBackfillRetry(t *testing.T) {
	e := newWeekEnv(t)
	dir := t.TempDir()
	now := time.Now()
	a := filepath.Join(e.claude, "r.jsonl")
	e.write(a, claudeLine("r1", "m", now, 5, 0))
	items := []ShelfItem{{Agent: "claude", TransPath: a, EndedAt: now.Add(-time.Hour)}}
	w := newWeekUsage(dir, now)
	if _, err := os.Stat(filepath.Join(dir, "usage-week.json")); err == nil {
		t.Fatal("처음 열 때 빈 목록을 먼저 저장")
	}
	w.addSID(sidA, now)
	w.saveNow() // 가져오기 전에 저장 고루틴이 돌고 꺼짐
	v := newWeekUsage(dir, now)
	if !v.Created.IsZero() {
		t.Fatal("가져오기 전인데 created가 저장됨")
	}
	v.backfill(items, now)
	if _, ok := v.Paths[a]; !ok || v.Created.IsZero() || len(v.SIDs) != 1 {
		t.Fatalf("다시 가져오기 %v %v", v.Paths, v.Created)
	}
	if r := newWeekUsage(dir, now); r.Created.IsZero() || len(r.Paths) != 1 { // 한 번에 저장
		t.Fatalf("저장 %v %v", r.Created, r.Paths)
	}
}

// ⑦ 경로를 모르는 SID가 있을 때만 한 번 순회. 못 찾은 SID는 다시 찾지 않음. 여러 파일 일치·폴더 오류는 partial, 그냥 없음은 아님.
func TestWeekUseSIDWalk(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	e.write(e.rollout(sidA), codexLine(now, 7, 7))
	w := freshWeek(now)
	w.addPath("codex", e.rollout(sidA), now)
	w.addSID(sidA, now) // 경로가 등록된 SID는 찾지 않는다
	if s, _, _ := weekNow(w, now); s != 7 || w.walks != 0 {
		t.Fatalf("등록된 SID %d walks %d", s, w.walks)
	}
	w.addSID(sidB, now) // 없는 SID: 한 번 순회, partial 아님
	if _, _, p := weekNow(w, now); p || w.walks != 1 {
		t.Fatalf("없는 SID partial %v walks %d", p, w.walks)
	}
	if weekNow(w, now); w.walks != 1 {
		t.Fatalf("못 찾은 SID를 다시 찾음 %d", w.walks)
	}
	if weekNow(w, now.Add(6*time.Minute)); w.walks != 2 { // 5분 뒤에는 다시
		t.Fatalf("5분 뒤 %d", w.walks)
	}
	// 여러 파일이 맞음
	e.write(e.rollout(sidC), codexLine(now, 1, 1))
	e.write(filepath.Join(e.codex, "rollout-2026-12-10T11-00-00-"+sidC+".jsonl"), codexLine(now, 2, 2))
	w.addSID(sidC, now)
	if _, _, p := weekNow(w, now); !p {
		t.Fatal("여러 파일 일치인데 partial 아님")
	}
	// 폴더 접근 오류
	w2 := freshWeek(now)
	bad := filepath.Join(e.home, ".codex", "sessions", "2026", "12", "11")
	os.MkdirAll(bad, 0o700)
	os.Chmod(bad, 0)
	t.Cleanup(func() { os.Chmod(bad, 0o700) })
	if _, err := os.ReadDir(bad); err == nil {
		t.Skip("관리자 권한이라 폴더 권한 시험은 건너뜀")
	}
	w2.addSID("019b0000-0000-7000-8000-0000000000dd", now)
	if _, _, p := weekNow(w2, now); !p {
		t.Fatal("폴더 접근 오류인데 partial 아님")
	}
}

// ⑧ 7일 안에 측정 못 한 앞 작업(bgusage NoUsage)이 있으면 partial.
func TestWeekUseUnmeasuredBackground(t *testing.T) {
	now := time.Now()
	w := freshWeek(now)
	bg := &bgUsageStore{Days: map[string]map[string]*bgAgg{
		now.AddDate(0, 0, -2).Format("2006-01-02"): {"dispatch": {Calls: 1, NoUsage: 1}},
	}}
	if v := weekView(t, w, bg, now); !v["partial"].(bool) {
		t.Fatal("측정 못 한 앞 작업인데 partial 아님")
	}
	old := &bgUsageStore{Days: map[string]map[string]*bgAgg{
		now.AddDate(0, 0, -8).Format("2006-01-02"): {"dispatch": {Calls: 1, NoUsage: 1}},
	}}
	if v := weekView(t, w, old, now); v["partial"].(bool) {
		t.Fatal("7일 밖인데 partial")
	}
}

// 6차 감사 ① 시간 제한이 SID 순회·긴 줄에도 걸린다. FIFO는 막히지 않고 거절한다.
func TestWeekUseDeadlineEverywhere(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	// SID 순회: 폴더 묶음마다 시간을 본다
	for i := 0; i < 3*weekDirBatch; i++ {
		os.WriteFile(filepath.Join(e.codex, "x"+strconv.Itoa(i)), nil, 0o600)
	}
	w := freshWeek(now)
	w.addSID(sidB, now)
	w.calcFor = 30 * time.Millisecond
	w.dirHook = func() { time.Sleep(20 * time.Millisecond) }
	start := time.Now()
	if _, _, p := weekNow(w, now); !p || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("SID 순회 시간 제한 partial %v %v", p, time.Since(start))
	}
	// 긴 줄: 줄 하나를 넘기는 동안에도 시간을 본다
	a := filepath.Join(e.claude, "long.jsonl")
	e.write(a, strings.Repeat("y", 30<<20))
	w2 := freshWeek(now)
	w2.addPath("claude", a, now)
	w2.calcFor = 50 * time.Millisecond
	w2.readHook = func(string) { time.Sleep(60 * time.Millisecond) } // 읽기 시작 때는 이미 시간이 지남
	if _, _, p := weekNow(w2, now); !p || w2.files[a] == nil || w2.files[a].offset != 0 {
		t.Fatal("긴 줄 시간 제한")
	}
}

// ② 순회 오류·여러 파일 일치는 기억하는 동안 다음 조회에서도 partial. 지금 목록에 없는 SID의 기억은 지운다.
func TestWeekUseSIDBadRemembered(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	e.write(e.rollout(sidC), codexLine(now, 1, 1))
	e.write(filepath.Join(e.codex, "rollout-2026-12-10T11-00-00-"+sidC+".jsonl"), codexLine(now, 2, 2))
	w := freshWeek(now)
	w.addSID(sidC, now)
	w.addSID(sidB, now)
	for i := 0; i < 2; i++ {
		if _, _, p := weekNow(w, now.Add(time.Duration(i)*time.Minute)); !p {
			t.Fatalf("%d번째 조회에서 여러 파일 일치가 사라짐", i+1)
		}
	}
	if w.walks != 1 || w.codexNo[sidB].bad {
		t.Fatalf("walks %d, 없음을 오류로 기억 %v", w.walks, w.codexNo[sidB])
	}
	w.regMu.Lock()
	delete(w.SIDs, sidC)
	delete(w.SIDs, sidB)
	w.regMu.Unlock()
	if _, _, p := weekNow(w, now.Add(2*time.Minute)); p || len(w.codexNo) != 0 || len(w.codexAt) != 0 {
		t.Fatalf("목록에서 빠진 SID 기억이 남음 %v %v %v", p, w.codexNo, w.codexAt)
	}
}

// ③ 종료: 등록 마감 → 저장 고루틴 멈춤 → 마지막 저장. 마감 직전 등록은 남고, 뒤 등록은 무시.
func TestWeekUseCloseSavesLast(t *testing.T) {
	e := newWeekEnv(t)
	dir := t.TempDir()
	now := time.Now()
	w := newWeekUsage(dir, now)
	go w.runSaver()
	for i := 0; i < 100; i++ { // runSaver가 시작될 때까지
		w.regMu.Lock()
		started := w.stop != nil
		w.regMu.Unlock()
		if started {
			break
		}
		time.Sleep(time.Millisecond)
	}
	w.addPath("claude", filepath.Join(e.claude, "last.jsonl"), now)
	w.close()
	if r := newWeekUsage(dir, now); len(r.Paths) != 1 { // close가 마지막 저장을 했다
		t.Fatalf("종료 저장 %v", r.Paths)
	}
	w.addPath("claude", filepath.Join(e.claude, "after.jsonl"), now)
	w.saveNow()
	r := newWeekUsage(dir, now)
	if _, ok := r.Paths[filepath.Join(e.claude, "last.jsonl")]; !ok || len(r.Paths) != 1 {
		t.Fatalf("마감 뒤 등록 %v", r.Paths)
	}
	w.regMu.Lock()
	defer w.regMu.Unlock()
	if w.stop != nil {
		t.Fatal("runSaver가 멈추지 않음")
	}
}

// ④ 목록 파일이 링크면 읽지도 쓰지도 않는다.
func TestWeekUseListFileLink(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(t.TempDir(), "elsewhere.json")
	os.WriteFile(other, []byte(`{"sids":{"`+sidA+`":"`+time.Now().Format("2006-01-02")+`"}}`), 0o600)
	os.Symlink(other, filepath.Join(dir, "usage-week.json"))
	now := time.Now()
	w := newWeekUsage(dir, now)
	if len(w.SIDs) != 0 {
		t.Fatal("링크를 따라 읽음")
	}
	w.addSID(sidB, now)
	w.saveNow()
	if b, _ := os.ReadFile(other); strings.Contains(string(b), sidB) {
		t.Fatal("링크를 따라 씀")
	}
}

// 7차 감사 ① 마감 전에 시작한 등록(addPathAsync)은 close가 끝나길 기다려 마지막 저장에 들어간다. 마감 뒤 등록은 무시.
func TestWeekUseCloseWaitsPending(t *testing.T) {
	e := newWeekEnv(t)
	dir := t.TempDir()
	now := time.Now()
	w := newWeekUsage(dir, now)
	w.asyncHook = func() { time.Sleep(50 * time.Millisecond) }
	sub := filepath.Join(e.claude, "sub.jsonl")
	w.addPathAsync("claude", sub, now)
	w.close()
	if r := newWeekUsage(dir, now); len(r.Paths) != 1 { // close가 기다린 뒤 저장했다
		t.Fatalf("close 직후 %v", r.Paths)
	}
	w.addPathAsync("claude", filepath.Join(e.claude, "late.jsonl"), now)
	time.Sleep(80 * time.Millisecond)
	w.saveNow()
	r := newWeekUsage(dir, now)
	if _, ok := r.Paths[sub]; !ok || len(r.Paths) != 1 {
		t.Fatalf("마감 전 등록 %v", r.Paths)
	}
}

// ⑤ 이어 읽다 끊긴 파일이 지난번에 본 크기보다 작아지면(오프셋보다는 커도) 처음부터 다시 읽는다. ④ 빈 파일은 partial 아님.
func TestWeekUseShrinkBelowSeenSize(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	b := filepath.Join(e.claude, "shrink.jsonl")
	var old string
	for i := 0; i < 5; i++ {
		old += claudeLine("o"+string(rune('a'+i)), "m", now, 1, 0)
	}
	os.WriteFile(b, []byte(old), 0o600)
	line := int64(len(claudeLine("oa", "m", now, 1, 0)))
	w := freshWeek(now)
	w.total = line*2 + line/2
	w.addPath("claude", b, now)
	if s, _, _ := weekNow(w, now); s != 2 {
		t.Fatalf("처음 %d", s)
	}
	w.total = 512 << 20
	var nw string
	for i := 0; i < 3; i++ {
		nw += claudeLine("n"+string(rune('a'+i)), "m", now, 10, 0)
	}
	os.WriteFile(b, []byte(nw), 0o600) // 같은 파일, 크기는 오프셋(2줄)보다 크고 지난번(5줄)보다 작다
	if s, _, _ := weekNow(w, now); s != 30 {
		t.Fatalf("줄어든 뒤 %d, 새 3줄(30)만이어야", s)
	}
	empty := filepath.Join(e.claude, "empty.jsonl")
	os.WriteFile(empty, nil, 0o600)
	w2 := freshWeek(now)
	w2.addPath("claude", empty, now)
	if _, _, p := weekNow(w2, now); p {
		t.Fatal("빈 파일인데 partial")
	}
}

// 8차 감사 ① Claude 허용 루트(HOME)가 링크여서 나온 errWeekRoot 때문에 Codex를 건너뛰지 않는다.
func TestWeekUseClaudeRootDoesNotSkipCodex(t *testing.T) {
	e := newWeekEnv(t)
	now := time.Now()
	e.write(e.rollout(sidA), codexLine(now, 40, 40))
	link := filepath.Join(t.TempDir(), "home-link")
	if err := os.Symlink(e.home, link); err != nil {
		t.Skip("링크를 만들 수 없음")
	}
	t.Setenv("HOME", link) // Claude 루트만 링크, CODEX_HOME은 그대로
	w := freshWeek(now)
	for i := 0; i < 8; i++ { // 지도 순서가 섞이도록 Claude 원문을 여러 개
		w.addValidPath("claude", filepath.Join(link, ".claude", "projects", "p", "c"+strconv.Itoa(i)+".jsonl"), now)
	}
	w.addPath("codex", e.rollout(sidA), now)
	for i := 0; i < 20; i++ {
		s, _, p := weekNow(w, now)
		if s != 40 || !p {
			t.Fatalf("%d번째: %d %v, Codex 40·partial이어야", i+1, s, p)
		}
	}
}
