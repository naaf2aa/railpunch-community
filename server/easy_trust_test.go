package main

// 12/13 첫 이지 실기: 비서 세션이 Claude 폴더 신뢰 화면에 멈추면 이지 「오늘」 확인 줄에 뜨는데,
// 답하기가 보통 목록(비서 세션은 빠짐)에서 세션을 찾다 「없어짐」으로 끝났다. 화면은 ?assistant=1로 그 세션을 읽고,
// 확인 줄은 assistant로 비서 자신임을 알려 이름(Porter)·프로젝트(default) 대신 언어별 「차장」으로 보인다.

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEasyAssistantTrustReachable(t *testing.T) {
	s, a := easyStarted(t)
	a.mu.Lock()
	a.State, a.Wait, a.StateAt = "waiting", &Wait{Kind: "trust", Text: "Claude가 이 프로젝트 폴더를 믿어도 되는지 묻습니다. 아래 터미널에서 직접 답하세요", Manual: true}, time.Now()
	a.mu.Unlock()

	w := easyDo(s, "mac", "GET", "/api/easy/today", "")
	if w.Code != 200 {
		t.Fatalf("today %d %s", w.Code, w.Body)
	}
	var today struct {
		Review []easyReviewItem `json:"review"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &today); err != nil {
		t.Fatal(err)
	}
	var got *easyReviewItem
	for i := range today.Review {
		if today.Review[i].SessionID == a.ID {
			got = &today.Review[i]
		}
	}
	if got == nil || got.Kind != "trust" || !got.Assistant || !got.Easy {
		t.Fatalf("비서 신뢰 화면 확인 줄: %+v", got)
	}

	list := func(q string) bool {
		r := httptest.NewRequest("GET", "/api/sessions"+q, nil)
		rec := httptest.NewRecorder()
		s.listSessions(rec, r)
		return strings.Contains(rec.Body.String(), `"id":"`+a.ID+`"`)
	}
	if list("") {
		t.Fatal("보통 목록에 비서 세션이 보임")
	}
	if !list("?assistant=1") {
		t.Fatal("?assistant=1 목록에 비서 세션이 없음(화면이 답할 터미널을 열 수 없음)")
	}

	// 비서가 맡긴 세션의 확인 줄은 assistant가 아니다
	s.mu.Lock()
	for _, x := range s.sessions {
		if x.ID != a.ID {
			x.mu.Lock()
			x.ReplyTo = a.ID
			x.mu.Unlock()
		}
	}
	s.mu.Unlock()
	for _, it := range s.easyReview("ko") {
		if it.SessionID != a.ID && it.Assistant {
			t.Fatalf("맡긴 세션이 assistant로 보임: %+v", it)
		}
	}
}
