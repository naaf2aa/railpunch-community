package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// 12/13 A13: 첫 지시문을 넣기 전 Codex 선택 창에 막힌 세션은 「일하는 중」이 아니라 확인 필요(버튼 없이 터미널에서 직접 답),
// 잠자기 방지에서 빼고, 선택 창이 사라지면 다시 일하는 중으로 돌아가 지시문을 넣는다
func TestCodexChoiceHoldAndRelease(t *testing.T) {
	fastFeed(t)
	sess, ft := readySess("codex")
	sess.State = "working" // 만들 때 서버가 잡는 상태(main.go)
	s := &Server{sessions: map[string]*Session{"R-01": sess}}
	var mu sync.Mutex
	var got []string
	sess.notify = func(title, body string) { mu.Lock(); got = append(got, body); mu.Unlock() }
	sess.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
	sess.noteBurst([]byte("› 1. Update now (runs `brew upgrade --cask codex`)  enter to continue"), time.Now().Add(-time.Minute))
	if !s.awakeBusy() {
		t.Fatal("막히기 전 working인데 잠자기 방지 안 함")
	}
	s.startFeed(sess)
	time.Sleep(300 * time.Millisecond)

	sn := sess.snapshot()
	if sn.State != "waiting" || sn.Wait == nil || sn.Wait.Kind != "question" || !sn.Wait.Manual || sn.Wait.ReqID != "" || sn.Wait.Text != codexChoiceText {
		t.Fatalf("막힌 상태: %q %+v", sn.State, sn.Wait)
	}
	if !sess.choiceHeld() || s.awakeBusy() {
		t.Fatalf("잠자기 방지에서 빠지지 않음(held %v)", sess.choiceHeld())
	}
	if ft.String() != "" {
		t.Fatalf("선택 창에 넣음: %q", ft.String())
	}
	mu.Lock()
	if len(got) != 1 || got[0] != codexChoiceText {
		t.Fatalf("알림 %q", got)
	}
	mu.Unlock()
	// 다른 세션이 일하면 잠자기 방지는 그대로
	other, _ := readySess("claude")
	other.ID, other.State = "R-02", "working"
	s.mu.Lock()
	s.sessions["R-02"] = other
	s.mu.Unlock()
	if !s.awakeBusy() {
		t.Fatal("다른 세션이 일하는데 잠자기 방지를 끔")
	}
	s.mu.Lock()
	delete(s.sessions, "R-02")
	s.mu.Unlock()

	// 사람이 고른 뒤 빈 입력 칸이 다시 보이면 working으로 돌아가 넣는다
	sess.mu.Lock()
	sess.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-2*time.Second))
	sess.mu.Unlock()
	for i := 0; i < 100 && ft.String() == ""; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	if ft.String() != "할 일\r" {
		t.Fatalf("입력 칸이 돌아온 뒤 넣은 글: %q", ft.String())
	}
	sn = sess.snapshot()
	if sn.State != "working" || sn.Wait != nil || sess.choiceHeld() || sess.holdWait != nil {
		t.Fatalf("풀린 뒤 상태: %q %+v", sn.State, sn.Wait)
	}
	if !s.awakeBusy() {
		t.Fatal("지시문을 넣고 일하는 중인데 잠자기 방지 안 함")
	}
}

// 이미 다른 확인 필요(훅 다시 믿기 등)면 덮지 않고, 걸어 둔 뒤 훅·사람이 상태를 바꾸면 되돌리지 않는다
func TestCodexChoiceLeavesOtherStates(t *testing.T) {
	c, _ := readySess("codex")
	hooks := &Wait{Kind: "hooks", Text: "훅", Manual: true}
	c.State, c.Wait = "waiting", hooks
	if c.holdForChoice(codexChoiceText) || c.Wait != hooks || c.choiceHeld() {
		t.Fatal("훅 다시 믿기 확인 필요를 덮음")
	}
	for _, st := range []string{"idle", ""} {
		c.State, c.Wait = st, nil
		if c.holdForChoice(codexChoiceText) || c.State != st {
			t.Fatalf("%q 상태를 바꿈", st)
		}
	}
	cl, _ := readySess("claude")
	cl.State = "working"
	if cl.holdForChoice(codexChoiceText) {
		t.Fatal("Claude 세션을 바꿈")
	}

	c.State = "working"
	if !c.holdForChoice(codexChoiceText) {
		t.Fatal("걸지 못함")
	}
	c.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute)) // 입력 칸 표지
	c.setState("idle")                                                            // 그 사이 훅이 바꿈
	if c.releaseChoice() || c.State != "idle" || c.choiceHeld() {
		t.Fatalf("훅이 바꾼 상태를 되돌림: %q", c.State)
	}

	// 입력 칸 표지를 아직 못 봤으면(다시 켠 서버 등) 풀지 않는다
	d, _ := readySess("codex")
	d.State = "working"
	d.holdForChoice(codexChoiceText)
	if d.releaseChoice() || !d.choiceHeld() {
		t.Fatal("입력 칸을 보기 전에 풂")
	}
}

// 넣는 도중 선택 창이 떠 Enter를 보내지 않았으면 확인 필요(문구 codexHeldText)로 남는다
func TestCodexChoiceEnterHeld(t *testing.T) {
	fastFeed(t)
	s := &Server{sessions: map[string]*Session{}}
	c, _ := readySess("codex")
	c.State = "working"
	c.Prompt = strings.Repeat("가나다 1. 2. 3.\n", 200)
	pt := &popupTerm{after: 1}
	pt.s, c.term = c, pt
	var mu sync.Mutex
	var got []string
	c.notify = func(title, body string) { mu.Lock(); got = append(got, body); mu.Unlock() }
	c.noteBurst([]byte("Ask Codex to do anything"), time.Now().Add(-time.Minute))
	s.startFeed(c)
	for i := 0; i < 100; i++ {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	sn := c.snapshot()
	if sn.State != "waiting" || sn.Wait == nil || sn.Wait.Text != codexHeldText || !sn.Wait.Manual || !c.choiceHeld() {
		t.Fatalf("Enter 멈춤 뒤 상태: %q %+v", sn.State, sn.Wait)
	}
	if strings.Contains(pt.String(), "\r") {
		t.Fatal("Enter를 보냄")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != codexHeldText {
		t.Fatalf("알림 %q", got)
	}
}

// 다시 켠 서버: 저장된 확인 필요가 이 대기면 다시 알아보고 잠자기 방지에서 뺀다. 다른 manual 질문은 그대로
func TestCodexChoiceRestore(t *testing.T) {
	for _, text := range []string{codexChoiceText, codexHeldText} {
		r := resumeSession(sessRec{ID: "R-01", Agent: "codex", State: "waiting", Wait: &Wait{Kind: "question", Text: text, Manual: true}, InitPending: text == codexChoiceText})
		r.rememberChoiceHold()
		s := &Server{sessions: map[string]*Session{"R-01": r}}
		if !r.choiceHeld() || s.awakeBusy() {
			t.Fatalf("%q: 다시 알아보지 못함", text)
		}
	}
	// restoreSessions 길(저장 파일에서 불러오기)
	dir := t.TempDir()
	b, _ := json.Marshal([]sessRec{{ID: "R-05", Agent: "codex", State: "waiting", Wait: &Wait{Kind: "question", Text: codexHeldText, Manual: true}, CreatedAt: time.Now(), LastOut: time.Now()}})
	if err := os.WriteFile(filepath.Join(dir, "sessions.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	rs := &Server{state: dir, sessions: map[string]*Session{}}
	rs.restoreSessions()
	if x := rs.sessions["R-05"]; x == nil || !x.choiceHeld() || rs.awakeBusy() {
		t.Fatal("다시 켠 서버가 이 대기를 알아보지 못함")
	}
	for _, rec := range []sessRec{
		{ID: "R-02", Agent: "codex", State: "waiting", Wait: &Wait{Kind: "question", Text: "다른 질문", Manual: true}},
		{ID: "R-03", Agent: "claude", State: "waiting", Wait: &Wait{Kind: "question", Text: codexChoiceText, Manual: true}},
		{ID: "R-04", Agent: "codex", State: "waiting", Wait: &Wait{Kind: "question", Text: codexChoiceText, ReqID: "q1"}},
	} {
		r := resumeSession(rec)
		r.rememberChoiceHold()
		if r.choiceHeld() {
			t.Fatalf("%s: 다른 대기를 이 대기로 봄", rec.ID)
		}
	}
}

// 두 문구는 서버 번역 사전 7개 언어에 있다(확인 필요 칸·알림이 화면 언어로)
func TestCodexChoiceTextsTranslated(t *testing.T) {
	for _, k := range []string{codexChoiceText, codexHeldText} {
		for _, lang := range []string{"en", "es", "fr", "ja", "zh-Hans", "zh-Hant"} {
			if v := tr(lang, k); v == k || v == "" {
				t.Errorf("%s 번역 없음: %q", lang, k)
			}
		}
		if tr("ko", k) != k {
			t.Errorf("ko가 바뀜: %q", k)
		}
	}
}
