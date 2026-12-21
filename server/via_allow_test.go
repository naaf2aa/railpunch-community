package main

import "testing"

// 설계 ⑦ 2절 허용 목록과 8-9 우회 변형 표(HTTP 줄)
func TestAllowVia(t *testing.T) {
	for _, c := range []struct {
		method, raw, fwd string
		ok               bool
	}{
		// 허용 목록 표
		{"GET", "/api/sessions", "/api/sessions", true},
		{"GET", "/api/sessions?v=12&x=1", "/api/sessions?v=12", true},
		{"GET", "/api/sessions?v=../x", "/api/sessions", true},
		{"GET", "/api/shelf", "/api/shelf", true},
		{"POST", "/api/sessions/s1/answer", "/api/sessions/s1/answer", true},
		{"POST", "/api/sessions/s1/ask/answer", "/api/sessions/s1/ask/answer", true},
		{"POST", "/api/plans/p1/pick", "/api/plans/p1/pick", true},
		{"GET", "/api/plans/p1", "/api/plans/p1", true},
		{"POST", "/api/sessions/R-09-R25/input", "/api/sessions/R-09-R25/input", true},
		{"POST", "/api/sessions/s1/end", "/api/sessions/s1/end", true},
		{"DELETE", "/api/sessions/s1", "/api/sessions/s1", true},
		{"GET", "/api/projects", "/api/projects", true},
		{"GET", "/api/setup", "/api/setup", true},
		{"POST", "/api/sessions", "/api/sessions", true},
		{"POST", "/api/sessions/s1/title", "/api/sessions/s1/title", true},
		{"PUT", "/api/sessions/s1/tags", "/api/sessions/s1/tags", true},
		{"PATCH", "/api/sessions/s1/mark", "/api/sessions/s1/mark", true},
		// 8-9 표
		{"POST", "/api/sessions/s1/ask/answer/", "/api/sessions/s1/ask/answer", true},
		{"POST", "/api/sessions/s1/ask/answer?x=1", "/api/sessions/s1/ask/answer", true},
		{"POST", "/api/sessions/%EA%B8%B0-01/ask/answer", "/api/sessions/%EA%B8%B0-01/ask/answer", true}, // 한글 세션 id 「기-01」
		{"POST", "/api/sessions/기-01/input", "/api/sessions/%EA%B8%B0-01/input", true},
		{"POST", "/api/sessions/s1/ask/../../rtc/devices", "", false},
		{"POST", "/api/sessions/s1%2Fask%2Fanswer", "", false},
		{"POST", "/api/sessions/s1%252Fask/answer", "", false}, // 두 번 인코딩: 한 번 풀면 %가 남음
		{"POST", "/api//sessions/s1/ask/answer", "", false},
		{"POST", "/API/sessions/s1/ask/answer", "", false},
		{"POST", "/api/Sessions/s1/ask/answer", "", false},
		{"GET", "/api/sessions/s1/ask/answer", "", false},
		{"POST", "/api/sessions/./s1/answer", "", false},
		{"POST", "/api/sessions/s%5C1/answer", "", false},    // 「\」
		{"POST", "/api/sessions/s%001/answer", "", false},    // 제어 문자
		{"POST", "/api/sessions/s1%2e%2e/answer", "", false}, // 「s1..」는 id 규칙 밖
		{"POST", "/api/sessions/%2e%2e/answer", "", false},
		{"POST", "/api/sessions/%zz/answer", "", false},
		{"POST", "api/sessions/s1/answer", "", false},
		{"POST", "/api/sessions//answer", "", false},
		// 넘기지 않는 것(설계 2절 「넘기지 않는 것」)
		{"POST", "/api/rtc/devices/x/approve", "", false},
		{"POST", "/api/peer/leave", "", false},
		{"POST", "/api/remote", "", false},
		{"POST", "/api/license/activate", "", false},
		{"GET", "/api/peer/wiki", "", false},
		{"GET", "/api/projects/p/fs/file", "", false},
		{"PUT", "/api/projects/p/fs/file", "", false},
		{"POST", "/api/sessions/s1/git/push", "", false},
		{"PUT", "/api/git/settings", "", false},
		{"GET", "/api/pii", "", false},
		{"GET", "/api/system", "", false},
		{"POST", "/api/dispatch", "", false},
		{"POST", "/api/push/subscribe", "", false},
		{"GET", "/api/messages", "", false},
		// 개발총괄 12/9: 대기 글 보내기·버리기와 모델 목록은 됨, 보관·지우기·멈춘 일·산출물은 안 됨
		{"POST", "/api/sessions/s1/deliver", "/api/sessions/s1/deliver", true},
		{"POST", "/api/sessions/%EA%B8%B0-01/deliver", "/api/sessions/%EA%B8%B0-01/deliver", true},
		{"GET", "/api/sessions/s1/deliver", "", false},
		{"GET", "/api/models", "/api/models", true},
		{"GET", "/api/models?x=1", "/api/models", true},
		{"POST", "/api/models", "", false},
		{"POST", "/api/sessions/s1/archive", "", false},
		{"POST", "/api/sessions/s1/trash", "", false},
		{"POST", "/api/shelf/s1/trash", "", false},
		{"POST", "/api/shelf/s1/restore", "", false},
		{"POST", "/api/shelf/s1/reopen", "", false},
		{"POST", "/api/sessions/s1/stopped/resume", "", false},
		{"POST", "/api/sessions/s1/stopped/handoff", "", false},
		{"POST", "/api/sessions/s1/stopped/revert", "", false},
		{"POST", "/api/sessions/s1/outputs/open", "", false},
		{"POST", "/api/sessions/s1/outputs/check", "", false},
		{"POST", "/api/sessions/s1/outputs/remove", "", false},
		{"GET", "/api/sessions/s1/ws", "", false},
		{"PUT", "/api/wiki/p/t", "", false},
	} {
		fwd, ok := allowVia(c.method, c.raw)
		if ok != c.ok || fwd != c.fwd {
			t.Errorf("%s %s: (%q, %v), 바람 (%q, %v)", c.method, c.raw, fwd, ok, c.fwd, c.ok)
		}
	}
}

func TestAllowPhoneMacs(t *testing.T) {
	m := "dc6cabcdefghijklmnopqrst33" // base32 소문자 26자
	for _, c := range []struct {
		method, raw, fwd string
		ok               bool
	}{
		{"GET", "/api/macs", "/api/macs", true},
		{"GET", "/api/macs/" + m + "/sessions?v=7", "/api/macs/" + m + "/sessions?v=7", true},
		{"GET", "/api/macs/" + m + "/choices", "/api/macs/" + m + "/choices", true},
		{"POST", "/api/macs/" + m + "/sessions/%EA%B8%B0-01/message", "/api/macs/" + m + "/sessions/%EA%B8%B0-01/message", true},
		{"POST", "/api/macs/" + m + "/api/sessions/s1/ask/answer", "/api/macs/" + m + "/api/sessions/s1/ask/answer", true},
		{"GET", "/api/macs/" + m + "/api/sessions?v=3&x=1", "/api/macs/" + m + "/api/sessions?v=3", true},
		{"GET", "/api/macs/" + m + "/api/models", "/api/macs/" + m + "/api/models", true},
		{"POST", "/api/macs/" + m + "/api/sessions/s1/deliver", "/api/macs/" + m + "/api/sessions/s1/deliver", true},
		{"POST", "/api/macs/" + m + "/api/sessions/s1/archive", "", false},
		// Mac 관리·위키·git·다리 웹소켓은 휴대폰에 없다
		{"POST", "/api/macs/pair", "", false},
		{"POST", "/api/macs/" + m + "/confirm", "", false},
		{"PATCH", "/api/macs/" + m, "", false},
		{"DELETE", "/api/macs/" + m, "", false},
		{"GET", "/api/macs/" + m + "/wiki", "", false},
		{"POST", "/api/macs/" + m + "/wiki/key/offer", "", false},
		{"GET", "/api/macs/" + m + "/git", "", false},
		{"GET", "/api/macs/" + m + "/sessions/s1/ws", "", false},
		// rest도 허용 목록·정규화를 지난다
		{"POST", "/api/macs/" + m + "/api/rtc/devices/x/approve", "", false},
		{"POST", "/api/macs/" + m + "/api/sessions/s1/../../remote", "", false},
		{"POST", "/api/macs/" + m + "/api/sessions/s1%2F..%2F..%2Fremote", "", false},
		// mac id 엄격
		{"GET", "/api/macs/DC6CABCDEFGHIJKLMNOPQRST33/choices", "", false},
		{"GET", "/api/macs/short/choices", "", false},
		{"POST", "/api/macs", "", false},
	} {
		fwd, ok := allowPhoneMacs(c.method, c.raw)
		if ok != c.ok || fwd != c.fwd {
			t.Errorf("%s %s: (%q, %v), 바람 (%q, %v)", c.method, c.raw, fwd, ok, c.fwd, c.ok)
		}
	}
}

// 8-9 데이터 채널 s 「<mac>/<sid>」
func TestViaSessKey(t *testing.T) {
	m := "dc6cabcdefghijklmnopqrst33"
	if mac, sid, ok := viaSessKey(m + "/기-01"); !ok || mac != m || sid != "기-01" {
		t.Fatal("한글 세션 id")
	}
	if _, _, ok := viaSessKey(m + "/s1"); !ok {
		t.Fatal("보통 id")
	}
	for _, bad := range []string{"DC6CABCDEFGHIJKLMNOPQRST33/s1", "x/s1", m + "/s1/x", m + "/../s1", m + "/", m, m + "/%EA%B8%B0", m + "/s 1"} {
		if _, _, ok := viaSessKey(bad); ok {
			t.Fatalf("받으면 안 됨: %q", bad)
		}
	}
}
