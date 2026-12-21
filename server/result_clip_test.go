package main

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// 12/13 검토: 맡긴 일 결과(한글 표+점검)가 뒤쪽 4,000바이트만 와 표 머리와 1·2번 줄이 빠졌다.
// 자르기는 UTF-8 글자 경계에서, 맡긴 일 결과는 16KB까지 통째로, 넘으면 머리와 꼬리를 남긴다.

func TestClipTailUTF8(t *testing.T) {
	s := strings.Repeat("가", 1334) // 4,002바이트: 옛 코드는 s[2:]로 글자 가운데서 잘라 깨진 글자로 시작했다
	got := clipTail(s, 4000)
	body := strings.TrimPrefix(got, "…(앞부분 생략)…\n")
	if body == got || !utf8.ValidString(got) || len(body) > 4000 || len(body) != 3999 || !strings.HasPrefix(body, "가") {
		t.Fatalf("한글 4002 경계: 표식 %v, 올바름 %v, %d바이트", body != got, utf8.ValidString(got), len(body))
	}
	for n := 1; n <= 12; n++ { // 경계마다(1~4바이트 글자 섞음)
		mix := strings.Repeat("a가😀é", 3)
		got := strings.TrimPrefix(clipTail(mix, n), "…(앞부분 생략)…\n")
		if !utf8.ValidString(got) || len(got) > n || !strings.HasSuffix(mix, got) {
			t.Fatalf("n=%d: %q", n, got)
		}
	}
	if clipTail("짧음", 4000) != "짧음" {
		t.Fatal("짧은 글은 그대로")
	}
}

func TestClipMid(t *testing.T) {
	var b strings.Builder
	b.WriteString("| # | 판정 | 근거 |\n|---|---|---|\n")
	for i := 1; i <= 400; i++ {
		fmt.Fprintf(&b, "| %d | 통과 | 서버 로그 한글 근거 줄입니다 %d |\n", i, i)
	}
	b.WriteString("결론: 모두 통과입니다.")
	s := b.String()
	if len(s) <= resultMax {
		t.Fatalf("시험 글이 짧음 %d", len(s))
	}
	got := clipMid(s, resultMax)
	if len(got) > resultMax || !utf8.ValidString(got) {
		t.Fatalf("길이 %d, 올바름 %v", len(got), utf8.ValidString(got))
	}
	if !strings.HasPrefix(got, "| # | 판정 | 근거 |\n|---|---|---|\n| 1 | 통과 |") || !strings.Contains(got, "| 2 | 통과 |") {
		t.Fatal("표 머리와 1·2번 줄이 남아야 함")
	}
	if !strings.HasSuffix(got, "결론: 모두 통과입니다.") || !strings.Contains(got, "\n…(가운데 생략)…\n| ") {
		t.Fatalf("꼬리·표식(줄 단위): %q", got[len(got)-200:])
	}
	if clipMid("짧음", resultMax) != "짧음" {
		t.Fatal("짧은 글은 그대로")
	}
	// 줄바꿈 없는 한글: 글자 경계
	k := strings.Repeat("가나다", 3000)
	for _, n := range []int{100, 101, 102, 4000, 4001, 4002} {
		got := clipMid(k, n)
		if len(got) > n || !utf8.ValidString(got) || !strings.HasPrefix(got, "가") || !strings.HasSuffix(got, "다") {
			t.Fatalf("n=%d: %d바이트, 올바름 %v", n, len(got), utf8.ValidString(got))
		}
	}
	if got := clipMid(k, 10); len(got) > 10+len("…(앞부분 생략)…\n") || !utf8.ValidString(got) { // 표식보다 작은 한도는 꼬리만
		t.Fatalf("아주 작은 한도: %q", got)
	}
}

// 맡긴 일 결과: Codex 마지막 답이 4,000바이트를 넘어도(한글 표) 머리부터 받는 세션까지 그대로 간다
func TestLongResultKeepsHead(t *testing.T) {
	var b strings.Builder
	b.WriteString("| 줄 | 결과 |\n|---|---|\n")
	for i := 1; i <= 120; i++ {
		fmt.Fprintf(&b, "| %d | 한글로 쓴 점검 결과 줄입니다 |\n", i)
	}
	long := b.String() // 약 5KB: 옛 한도 4,000바이트를 넘음
	if len(long) <= 4000 || len(long) > resultMax {
		t.Fatalf("시험 글 길이 %d", len(long))
	}
	sess := &Session{ID: "C-02", Agent: "codex", lastReply: long}
	if got := lastWords(sess); got != long {
		t.Fatalf("lastWords가 잘림: %d → %d바이트", len(long), len(got))
	}
	s, _, to, _, _ := newMsgServer(t)
	child := &Session{ID: "R-09-R8", Agent: "codex", Project: DefaultID, Meta: []byte(`{"id":"R-09-R8"}`), lastReply: long}
	_ = s.projects.SetAutoSend(DefaultID, false)
	s.sessions[child.ID] = child
	if !s.deliverResult(child, to.ID, "[R-09-R8 결과]", lastWords(child)+"\n(서브에이전트가 아직 도는 중일 수 있음)") {
		t.Fatal("전달 실패")
	}
	to.mu.Lock()
	p := to.Pending[0]
	to.mu.Unlock()
	if !strings.HasPrefix(p.Text, "| 줄 | 결과 |\n|---|---|\n| 1 |") || !strings.HasSuffix(p.Text, "(서브에이전트가 아직 도는 중일 수 있음)") {
		t.Fatalf("전달 본문 머리·꼬리: %q … %q", p.Text[:40], p.Text[len(p.Text)-40:])
	}
	// 16KB를 넘으면 머리·꼬리를 남기고 가운데만 줄인다(전달에서 한 번 더 자르지 않음)
	huge := long + strings.Repeat("| 가운데 | 긴 줄 |\n", 1500) + "| 끝 | 결론 |"
	child.lastReply = huge
	got := lastWords(child)
	if len(got) > resultMax || !strings.HasPrefix(got, "| 줄 | 결과 |") || !strings.HasSuffix(got, "| 끝 | 결론 |") || strings.Count(got, "가운데 생략") != 1 {
		t.Fatalf("16KB 넘음: %d바이트", len(got))
	}
	to.mu.Lock()
	to.Pending = nil
	to.mu.Unlock()
	s.deliverResult(child, to.ID, "[R-09-R8 결과]", got+"\n(서브에이전트가 아직 도는 중일 수 있음)")
	to.mu.Lock()
	p = to.Pending[0]
	to.mu.Unlock()
	if strings.Count(p.Text, "생략") != 1 || !strings.HasSuffix(p.Text, "(서브에이전트가 아직 도는 중일 수 있음)") {
		t.Fatal("전달에서 다시 잘림")
	}
}

// 교차 검토 첫 지시문은 예전 크기(결과 4,000바이트)를 넘지 않는다: 글자로 넣는 첫 지시문을 키우지 않는다
func TestReviewWordsBounded(t *testing.T) {
	huge := "| 머리 | 표 |\n" + strings.Repeat("한글 결과 줄입니다\n", 2000) + "결론 줄"
	sess := &Session{ID: "C-03", Agent: "codex", lastReply: huge}
	got := lastWordsMax(sess, reviewWordsMax)
	if len(got) > 4000 || !strings.HasPrefix(got, "| 머리 | 표 |") || !strings.HasSuffix(got, "결론 줄") {
		t.Fatalf("검토용 %d바이트", len(got))
	}
	req := clip(strings.Repeat("요", 3000), 2000)
	if p, base := fmt.Sprintf(reviewPrompt, "Codex", req, got), fmt.Sprintf(reviewPrompt, "Codex", req, ""); len(p) > len(base)+4000 {
		t.Fatalf("검토 지시문 %d바이트: 예전 최대(%d)보다 큼", len(p), len(base)+4000)
	}
	if len(lastWords(sess)) <= 4000 {
		t.Fatal("전달용은 16KB 한도여야 함")
	}
}
