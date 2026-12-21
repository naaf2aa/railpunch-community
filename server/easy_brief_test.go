package main

// 이지 아침 브리핑(E5, easy_brief.go): 설정은 서버 값(15분 단위), 범위 [seen, 오늘 브리핑 시각], 빈 브리핑 없음, 모델·알림 없음.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEasyBriefPrefs(t *testing.T) {
	s, _ := easySrv(t)
	get := func() map[string]any {
		var out map[string]any
		_ = json.Unmarshal(easyDo(s, "mac", "GET", "/api/easy/prefs", "").Body.Bytes(), &out)
		return out
	}
	if b, _ := get()["brief"].(map[string]any); b["on"] != false || b["at"] != "07:30" {
		t.Fatalf("기본: %v", b)
	}
	for body, code := range map[string]string{
		`{}`:                          "bad-request",
		`{"brief":{"at":"07:20"}}`:    "bad-brief",
		`{"brief":{"at":"24:00"}}`:    "bad-brief",
		`{"brief":{"at":"7:30"}}`:     "bad-brief",
		`{"agent":"gpt"}`:             "bad-agent",
		`{"agent":"x","brief":{}}`:    "bad-agent",
		`{"brief":{"at":"07:30 "}}`:   "bad-brief",
		`{"brief":{"at":"07:30\n"}}`:  "bad-brief",
		`{"brief":{"at":"aa:bb"}}`:    "bad-brief",
		`{"brief":{"on":"yes"}}`:      "bad-request",
		`{"brief":{"at":"07:45:00"}}`: "bad-brief",
	} {
		if w := easyDo(s, "mac", "PATCH", "/api/easy/prefs", body); w.Code != 400 || !strings.Contains(w.Body.String(), code) {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := easyDo(s, "mac", "PATCH", "/api/easy/prefs", `{"brief":{"on":true,"at":"06:45"}}`); w.Code != 200 {
		t.Fatalf("켜기: %d %s", w.Code, w.Body)
	}
	// agent만 바꿔도 브리핑은 그대로, 브리핑 일부만 바꾸면 나머지는 그대로
	easyDo(s, "mac", "PATCH", "/api/easy/prefs", `{"agent":"codex"}`)
	easyDo(s, "mac", "PATCH", "/api/easy/prefs", `{"brief":{"at":"23:45"}}`)
	out := get()
	if b, _ := out["brief"].(map[string]any); b["on"] != true || b["at"] != "23:45" || out["agent"] != "codex" {
		t.Fatalf("합치기: %v", out)
	}
	// 서버를 다시 켜도 남음(easy.json)
	if b := loadEasy(s.state).briefLocked(); !b.On || b.At != "23:45" {
		t.Fatalf("저장: %+v", b)
	}
	if w := easyDo(s, "hook", "PATCH", "/api/easy/prefs", `{"brief":{"on":false}}`); w.Code != 403 {
		t.Fatalf("hook %d", w.Code)
	}
}

func TestEasyBriefRange(t *testing.T) {
	s, _ := easySrv(t)
	loc := time.Local
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, loc)
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	e := s.easy
	e.mu.Lock()
	e.st.Brief = &easyBriefPref{On: true, At: "07:30"}
	e.st.Cards = []*easyCard{
		{Ticket: "PA-01-R1", Title: "RSS 날짜", CreatedAt: at(-1, 0), DoneAt: at(3, 0), DoneText: "RSS 날짜를 고쳤습니다."},
		{Ticket: "PA-01-R2", Title: "어제 끝남", CreatedAt: at(-30, 0), DoneAt: at(-20, 0)},
		{Ticket: "PA-01-R3", Title: "브리핑 뒤 끝남", CreatedAt: at(7, 0), DoneAt: at(7, 40)},
		{Ticket: "PA-01-R4", Title: "새벽 끝남", CreatedAt: at(1, 0), DoneAt: at(5, 0)},
	}
	e.items = append(e.items,
		easyItem{Seq: 1, At: at(2, 14), Role: "system", Code: "agent-switch", From: "claude", To: "codex", Why: "limit"},
		easyItem{Seq: 2, At: at(2, 30), Role: "system", Code: "agent-switch", From: "codex", To: "claude", Why: "prefs"},
		easyItem{Seq: 3, At: at(4, 0), Role: "system", Code: "agent-switch", From: "claude", To: "codex", Why: "missing"})
	e.mu.Unlock()
	review := []easyReviewItem{{Kind: "permission", Ticket: "R-5", At: at(6, 0)}, {Kind: "ask", Ticket: "R-6", At: at(7, 45)}}
	seen := at(-12, 0).UnixMilli()
	q := func(ms int64) string {
		if ms == 0 {
			return ""
		}
		b, _ := json.Marshal(ms)
		return string(b)
	}

	b := s.easyBriefFor(at(8, 0), q(seen), review)
	if b == nil || b.Date != "2026-12-13" || b.At != "07:30" || !b.To.Equal(at(7, 30)) || !b.From.Equal(at(-12, 0)) {
		t.Fatalf("브리핑: %+v", b)
	}
	if len(b.Done) != 2 || b.Done[0].Ticket != "PA-01-R4" || b.Done[1].Ticket != "PA-01-R1" || b.Done[1].Summary != "RSS 날짜를 고쳤습니다." {
		t.Fatalf("끝난 일(늦은 것 먼저, 범위 밖 뺌): %+v", b.Done)
	}
	if len(b.Switches) != 2 || b.Switches[0].Why != "limit" || b.Switches[1].Why != "missing" {
		t.Fatalf("바꿈(limit·missing만, 이른 것 먼저): %+v", b.Switches)
	}
	if len(b.Blocked) != 1 || b.Blocked[0].Ticket != "R-5" {
		t.Fatalf("막힌 일(범위 안만): %+v", b.Blocked)
	}
	// 브리핑 시각 전·꺼짐·seen이 브리핑 시각 뒤면 없음
	if s.easyBriefFor(at(7, 29), q(seen), review) != nil {
		t.Fatal("시각 전")
	}
	if s.easyBriefFor(at(9, 0), q(at(7, 31).UnixMilli()), review) != nil {
		t.Fatal("seen이 브리핑 시각 뒤")
	}
	// seen이 없으면 어제 브리핑 시각부터(어제 끝난 R2는 그보다 앞이라 빠짐), RFC3339도 받음
	if b := s.easyBriefFor(at(8, 0), "", review); b == nil || !b.From.Equal(at(-24+7, 30)) || len(b.Done) != 2 {
		t.Fatalf("seen 없음: %+v", b)
	}
	if b := s.easyBriefFor(at(8, 0), at(-21, 0).Format(time.RFC3339), review); b == nil || len(b.Done) != 3 {
		t.Fatalf("RFC3339: %+v", b)
	}
	// 7일보다 앞은 자름
	if b := s.easyBriefFor(at(8, 0), q(at(-24*30, 0).UnixMilli()), review); b == nil || !b.From.Equal(at(7, 30).Add(-easyBriefMaxSpan)) {
		t.Fatalf("7일: %+v", b)
	}
	// 범위에 아무것도 없으면 없음(빈 브리핑 없음)
	if s.easyBriefFor(at(8, 0), q(at(6, 30).UnixMilli()), nil) != nil {
		t.Fatal("빈 브리핑")
	}
	e.mu.Lock()
	e.st.Brief.On = false
	e.mu.Unlock()
	if s.easyBriefFor(at(8, 0), q(seen), review) != nil {
		t.Fatal("꺼짐")
	}
}

// today 응답: 조건이 맞으면 brief 칸, 아니면 칸 자체가 없음.
func TestEasyBriefToday(t *testing.T) {
	s, _ := easySrv(t)
	now := time.Now()
	mid := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	e := s.easy
	e.mu.Lock()
	e.st.Cards = []*easyCard{{Ticket: "PA-01-R9", Title: "밤 일", CreatedAt: mid.Add(-3 * time.Hour), DoneAt: mid.Add(-time.Hour)}}
	e.mu.Unlock()
	path := "/api/easy/today?seen=" + time.Now().Add(-48*time.Hour).Format(time.RFC3339)
	if strings.Contains(easyDo(s, "mac", "GET", path, "").Body.String(), `"brief"`) {
		t.Fatal("꺼져 있는데 brief")
	}
	easyDo(s, "mac", "PATCH", "/api/easy/prefs", `{"brief":{"on":true,"at":"00:00"}}`)
	var out struct {
		Brief *easyBrief
	}
	_ = json.Unmarshal(easyDo(s, "mac", "GET", path, "").Body.Bytes(), &out)
	if out.Brief == nil || len(out.Brief.Done) != 1 || out.Brief.Done[0].Ticket != "PA-01-R9" || !out.Brief.To.Equal(mid) {
		t.Fatalf("today brief: %+v", out.Brief)
	}
}
