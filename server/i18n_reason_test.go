package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// S52: 디스패처 에이전트 이유는 구조 칸(agentReason)으로도, 옛 글자(agentWhy)는 그대로
func TestPickAgentReason(t *testing.T) {
	both := []string{"claude", "codex"}
	if a, by, why, rs := pickAgent("claude", "codex", "x", "claude", both, nil); a != "claude" || by != "user" || why != "" || rs != nil {
		t.Fatalf("사용자 선택: %s %s %q %+v", a, by, why, rs)
	}
	if _, _, why, rs := pickAgent("auto", "claude", "", "claude", both, nil); why != "선호 에이전트" || rs.Code != "pref" || rs.Agent != "claude" {
		t.Fatalf("선호: %q %+v", why, rs)
	}
	if _, _, why, rs := pickAgent("auto", "codex", "검토 일이라", "claude", both, nil); why != "검토 일이라" || rs.Code != "model" || rs.Agent != "codex" {
		t.Fatalf("모델 이유: %q %+v", why, rs)
	}
	until := time.Date(2026, 12, 7, 18, 0, 0, 0, time.Local)
	a, _, why, rs := pickAgent("auto", "claude", "", "claude", []string{"codex"}, map[string]agentLimit{"claude": {Until: until}})
	if a != "codex" || !strings.Contains(why, "한도(18:00 풀림)") || rs.Code != "limit" || rs.Agent != "claude" || rs.Until == nil || !rs.Until.Equal(until) {
		t.Fatalf("한도: %s %q %+v", a, why, rs)
	}
	b, _ := json.Marshal(dispatchTask{Agent: a, AgentReason: rs})
	if !strings.Contains(string(b), `"agentReason":{"code":"limit","agent":"claude","until":"2026-12-07T18:00:00`) {
		t.Fatalf("JSON: %s", b)
	}
}

// S52: 넘겨받은 세션 meta에 handoffFrom·handoffReq, text는 호환용 「넘겨받음: 」+요청
func TestHandoffMeta(t *testing.T) {
	sn := &Session{ID: "R-1", Prompt: "로그인 고치기"}
	var m map[string]string
	_ = json.Unmarshal(handoffMeta(sn), &m)
	if m["handoffFrom"] != "R-1" || m["handoffReq"] == "" || m["text"] != "넘겨받음: "+m["handoffReq"] {
		t.Fatalf("meta: %v", m)
	}
}
