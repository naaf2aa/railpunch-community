package main

// 「Codex를 Claude만큼」 6(/rename 이름)·10(한도 신호). 7·8 시험(codex_resume_test.go)과 따로 빌드된다.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const codexNameSID = "0199a1b2-c3d4-4e5f-8a9b-0c1d2e3f4a5b"

// codexNameHome: 시험용 CODEX_HOME(링크를 푼 임시 폴더).
func codexNameHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", home)
	return home
}

// 「Codex를 Claude만큼」 6: Codex /rename 이름은 $CODEX_HOME/session_index.jsonl의 그 번호 마지막 줄.
func TestCodexRefreshName(t *testing.T) {
	codexNameHome(t)
	idx := codexNameIndex()
	other := "11111111-2222-4333-8444-555555555555"
	write := func(lines ...string) {
		t.Helper()
		if err := os.WriteFile(idx, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	appendLine := func(l string) {
		f, _ := os.OpenFile(idx, os.O_APPEND|os.O_WRONLY, 0o600)
		_, _ = f.WriteString(l + "\n")
		f.Close()
	}
	write(`{"id":"`+other+`","thread_name":"남의 것","updated_at":"x"}`,
		`{"id":"`+codexNameSID+`","thread_name":" cx01 ","updated_at":"x"}`,
		`{"id":"`+other+`","thread_name":"`+codexNameSID+` 흉내","updated_at":"x"}`, // 이름에 번호가 들어 있어도 id가 달라 무시
		`깨진 줄 `+codexNameSID)
	s := &Session{Agent: "codex", CodexSID: codexNameSID}
	s.refreshName()
	if s.Name != "cx01" {
		t.Fatalf("이름 %q", s.Name)
	}
	appendLine(`{"id":"` + codexNameSID + `","thread_name":"cx02","updated_at":"y"}`)
	s.refreshName()
	if s.Name != "cx02" {
		t.Fatalf("새 이름 %q", s.Name)
	}
	write(`{"id":"` + codexNameSID + `","thread_name":"cx3","updated_at":"z"}`) // 짧게 다시 쓰임 → 처음부터
	s.refreshName()
	if s.Name != "cx3" {
		t.Fatalf("다시 쓴 목록 %q", s.Name)
	}
	long := strings.Repeat("가", 60)
	appendLine(`{"id":"` + codexNameSID + `","thread_name":"` + long + `"}`)
	s.refreshName()
	if s.Name != strings.Repeat("가", 40)+"…" { // Claude와 같은 clipRunes
		t.Fatalf("40자로 자르지 않음: %q", s.Name)
	}

	// 번호가 uuid가 아니거나 없으면 읽지 않음, Codex 세션의 Transcript는 이름에 쓰지 않음
	for _, sid := range []string{"", "../x", codexNameSID + "x"} {
		x := &Session{Agent: "codex", CodexSID: sid, Transcript: idx}
		x.refreshName()
		if x.Name != "" {
			t.Fatalf("%q: 이름 %q", sid, x.Name)
		}
	}
	// 다른 번호 세션은 남의 이름을 받지 않음
	y := &Session{Agent: "codex", CodexSID: "99999999-2222-4333-8444-555555555555"}
	y.refreshName()
	if y.Name != "" {
		t.Fatalf("남의 이름 %q", y.Name)
	}
	// 목록이 링크·폴더면 읽지 않음(일반 파일만)
	_ = os.Remove(idx)
	_ = os.Mkdir(idx, 0o700)
	z := &Session{Agent: "codex", CodexSID: codexNameSID}
	z.refreshName()
	if z.Name != "" {
		t.Fatal("폴더를 읽음")
	}
}

// 「Codex를 Claude만큼」 10: Codex 한도 문구 → 디스패처와 같은 기록(limits.json "codex").
func TestCodexLimitUntil(t *testing.T) {
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.Local)
	at := func(mo time.Month, d, h, m int) time.Time { return time.Date(2026, mo, d, h, m, 0, 0, time.Local) }
	tail := strings.Repeat(" x", 90) // 문구 뒤에 글이 충분히 나온 화면
	for _, c := range []struct {
		name, text   string
		found, ready bool
		want         time.Time
	}{
		{"날짜", "■ You've hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), or try again at Dec 12th, 2026 3:15 PM.", true, true, at(12, 12, 15, 15)},
		{"오늘 시각", "You’ve hit your usage limit. Try again at 4:05 PM.", true, true, at(12, 10, 16, 5)},
		{"지난 시각은 다음 날", "You've hit your usage limit. Try again at 9:00 AM.", true, true, at(12, 11, 9, 0)},
		{"7일 넘음은 7일", "You've hit your usage limit. Try again at Dec 31st, 2026 1:00 PM.", true, true, now.Add(7 * 24 * time.Hour)},
		{"띄어쓰기 여럿", "You've   hit\n your  usage limit.   try again at  Dec 11, 2026  2:30 am", true, true, at(12, 11, 2, 30)},
		{"사용 한도 문구2", "Usage limit reached. You've reached your usage limit. Increase your limits to continue using codex." + tail, true, true, now.Add(3 * time.Hour)},
		{"시각 아직 안 나옴", "You've hit your usage limit. Upgrade to Plus", true, false, time.Time{}},
		{"지난 날짜(옛 화면)는 시각 못 읽음→3시간", "You've hit your usage limit. Try again at Dec 1st, 2026 1:00 PM." + tail, true, true, now.Add(3 * time.Hour)},
		{"코드 속 rate limit", "if resp.status == 429 { // rate limit exceeded, quota_exceeded, usage_limit_reached", false, false, time.Time{}},
		{"다른 문장", "We hit your limit of patience", false, false, time.Time{}},
	} {
		got, found, ready := codexLimitUntil(c.text, now)
		if found != c.found || ready != c.ready || (ready && !got.Equal(c.want)) {
			t.Errorf("%s: %v %v %v, 바람 %v %v %v", c.name, got, found, ready, c.want, c.found, c.ready)
		}
	}
}

func TestCodexLimitFromScreen(t *testing.T) {
	withStateRoot(t, t.TempDir())

	cl := &Session{ID: "C-9", Agent: "claude"} // Claude 화면은 보지 않음(Claude는 StopFailure 훅)
	cl.findArtifacts([]byte("You've hit your usage limit. Try again at 11:59 PM."))
	cx := &Session{ID: "C-8", Agent: "codex"}
	cx.findArtifacts([]byte("\x1b[1mbuild: rate limit exceeded\x1b[0m")) // 아무 rate limit 글은 아님
	time.Sleep(100 * time.Millisecond)
	if len(limitedNow()) != 0 {
		t.Fatalf("잘못 막음: %v", limitedNow())
	}
	// 문구가 두 조각으로 나뉘어 와도(화면 이동 코드 포함) 시각까지 읽는다
	cx.findArtifacts([]byte("\x1b[3;1H■ You've hit your usage limit. Upgrade to Plus to continue using Codex (https://chatgpt.com/explore/plus),"))
	cx.findArtifacts([]byte("\x1b[4;1H or try again at 11:58 PM."))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !isLimited("codex") {
		time.Sleep(20 * time.Millisecond)
	}
	lim, ok := limitedNow()["codex"]
	if !ok || lim.Until.Hour() != 23 || lim.Until.Minute() != 58 || isLimited("claude") {
		t.Fatalf("기록: %+v %v", lim, limitedNow())
	}
	if !strings.HasPrefix(lim.Why, "Codex 화면 한도 문구: You've hit") {
		t.Fatalf("까닭: %q", lim.Why)
	}
	// 같은 화면이 다시 그려져도 그대로, 「한도 풀림」(clearLimit)은 디스패처와 같은 길
	if _, ok := noteCodexLimit("You've hit your usage limit. Try again at 11:58 PM."); !ok || limitedNow()["codex"].Until != lim.Until {
		t.Fatal("다시 그림")
	}
	clearLimit("codex")
	if isLimited("codex") {
		t.Fatal("한도 풀림")
	}
}
