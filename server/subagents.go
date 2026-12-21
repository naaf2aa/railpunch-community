package main

// Claude 세션의 서브에이전트(12/7 S51, 웹 W82). 설치된 Claude Code 2.1.337에서 실제 훅으로 확인한 것:
//   - SubagentStart {agent_id, agent_type}: 서브에이전트가 시작. 병렬로 여럿 떠도 agent_id가 서로 다르다.
//   - SubagentStop {agent_id, agent_type, agent_transcript_path, background_tasks, …}: 어느 것이 끝났는지 agent_id로 온다.
//     시작 없이 끝만 오는 내부 에이전트(agent_type 빈 값)가 있어 짝 없는 끝은 버린다.
//   - 부모의 PostToolUse(tool_name "Agent", 옛 이름 "Task"): tool_input {description, subagent_type, prompt},
//     tool_response {agentId, isAsync, status:"async_launched"…}. agentId로 시작·끝과 짝을 맞춰 설명을 붙인다.
//     시작보다 먼저 올 수도(비동기), 나중에 올 수도(동기) 있다.
//   - 서브에이전트 안에서 쓴 도구의 PostToolUse에도 agent_id가 실린다 → 서브에이전트가 railpunch_send로 보낸
//     메시지에 「보낸 서브에이전트」를 표시한다(Msg.FromAgent).
// 세션 상태 subagents {running, total, items[{id, desc, type, state, startAt, endAt}]}: 프롬프트·결과 원문은 싣지 않는다.
// running은 items의 running 개수로 센다(0 아래로 안 내려가고 새지 않음). 세션이 끝나거나 서버를 다시 켜면 running은 끝으로
// 정리, 부모 Stop 때는 동기 서브에이전트만 정리(비동기는 부모 턴이 끝나도 돈다), 2시간 넘게 running이면 끝으로 본다.
// Codex는 이 신호가 없어 싣지 않는다.

import (
	"encoding/json"
	"time"
)

type SubItem struct {
	ID      string    `json:"id"`
	Desc    string    `json:"desc,omitempty"`
	Type    string    `json:"type,omitempty"`
	State   string    `json:"state"` // running | done
	Async   bool      `json:"async,omitempty"`
	StartAt time.Time `json:"startAt"`
	EndAt   time.Time `json:"endAt,omitempty"`
}

type Subagents struct {
	Running int       `json:"running"`
	Total   int       `json:"total"`
	Items   []SubItem `json:"items"`
}

const (
	subKeep  = 20
	subStale = 2 * time.Hour
)

func (sa *Subagents) find(id string) *SubItem {
	for i := range sa.Items {
		if sa.Items[i].ID == id {
			return &sa.Items[i]
		}
	}
	return nil
}

// add: 새 항목(세션당 최근 20개, 넘치면 끝난 것 중 오래된 것부터, 없으면 가장 오래된 것).
func (sa *Subagents) add(it SubItem) *SubItem {
	sa.Items = append(sa.Items, it)
	sa.Total++
	for len(sa.Items) > subKeep {
		drop := -1
		for i, x := range sa.Items {
			if x.State == "done" {
				drop = i
				break
			}
		}
		if drop < 0 {
			drop = 0
		}
		sa.Items = append(sa.Items[:drop], sa.Items[drop+1:]...)
	}
	return sa.find(it.ID)
}

func (sa *Subagents) recount(now time.Time) {
	n := 0
	for i := range sa.Items {
		x := &sa.Items[i]
		if x.State == "running" && now.Sub(x.StartAt) > subStale {
			x.State, x.EndAt = "done", now
		}
		if x.State == "running" {
			n++
		}
	}
	sa.Running = n
}

// closeRunning: running을 끝으로(onlySync면 동기 서브에이전트만).
func (sa *Subagents) closeRunning(now time.Time, onlySync bool) {
	if sa == nil {
		return
	}
	for i := range sa.Items {
		if x := &sa.Items[i]; x.State == "running" && (!onlySync || !x.Async) {
			x.State, x.EndAt = "done", now
		}
	}
	sa.recount(now)
}

// live: 지금 도는 서브에이전트 수(2시간 넘은 것은 끝으로 본다, recount와 같은 기준). 고치지 않고 센다.
func (sa *Subagents) live(now time.Time) int {
	if sa == nil {
		return 0
	}
	n := 0
	for _, x := range sa.Items {
		if x.State == "running" && now.Sub(x.StartAt) <= subStale {
			n++
		}
	}
	return n
}

// subOnlyLocked: 본 세션은 쉬는데 서브에이전트가 도는 중(개발총괄 12/10 「서브에이전트만 일하는 중」, sess.mu를 잡은 채).
// 안쪽 State는 idle 그대로 두고(입력·보내기는 그대로 간다) 내보내는 상태만 working + subOnly로 바꾼다(snapshot).
// Claude·Codex(12/10, Codex 0.174 SubagentStart·Stop). 백그라운드 셸·Monitor·크론은 서브에이전트 신호가 아니라 세지 않는다.
func (s *Session) subOnlyLocked(now time.Time) bool {
	return (s.Agent == "claude" || s.Agent == "codex") && s.State == "idle" && !s.Exited && !s.Ended && s.Subagents.live(now) > 0
}

func (sa *Subagents) clone() *Subagents {
	if sa == nil {
		return nil
	}
	c := *sa
	c.Items = append([]SubItem(nil), sa.Items...)
	return &c
}

// subagentHook: 훅 하나를 반영한다(sess.mu를 잡은 채). 서브에이전트 신호가 아니면 아무것도 안 한다.
func (sess *Session) subagentHook(in hookIn, now time.Time) {
	if sess.Agent != "claude" && sess.Agent != "codex" {
		return
	}
	switch {
	case in.Event == "SubagentStart" && in.AgentID != "":
		if sess.Subagents == nil {
			sess.Subagents = &Subagents{}
		}
		if it := sess.Subagents.find(in.AgentID); it == nil {
			sess.Subagents.add(SubItem{ID: in.AgentID, Type: cleanSub(in.AgentType, 60), State: "running", StartAt: now})
		} else if it.Type == "" {
			it.Type = cleanSub(in.AgentType, 60)
		}
	case in.Event == "SubagentStop" && in.AgentID != "":
		if sess.Subagents == nil {
			return
		}
		if it := sess.Subagents.find(in.AgentID); it != nil && it.State == "running" {
			it.State, it.EndAt = "done", now // 짝 없는 끝(내부 에이전트)은 버린다
		}
	case in.Event == "PostToolUse" && in.AgentID == "" && (in.ToolName == "Agent" || in.ToolName == "Task"):
		var ti struct {
			Desc string `json:"description"`
			Type string `json:"subagent_type"`
		}
		var tr struct {
			AgentID string `json:"agentId"`
			IsAsync bool   `json:"isAsync"`
			Status  string `json:"status"`
		}
		_ = json.Unmarshal(in.ToolInput, &ti)
		_ = json.Unmarshal(in.ToolResp, &tr)
		if tr.AgentID == "" {
			return
		}
		if sess.Subagents == nil {
			sess.Subagents = &Subagents{}
		}
		it := sess.Subagents.find(tr.AgentID)
		if it == nil { // 시작 훅보다 먼저 옴(또는 시작 훅을 놓침)
			st := "running"
			if !tr.IsAsync && tr.Status != "async_launched" {
				st = "done" // 동기: 도구가 돌아왔으면 이미 끝남
			}
			it = sess.Subagents.add(SubItem{ID: tr.AgentID, State: st, StartAt: now})
			if st == "done" {
				it.EndAt = now
			}
		}
		it.Desc, it.Async = cleanSub(ti.Desc, artTitleMax), tr.IsAsync
		if ti.Type != "" {
			it.Type = cleanSub(ti.Type, 60)
		}
		if !tr.IsAsync && it.State == "running" && tr.Status != "async_launched" {
			it.State, it.EndAt = "done", now
		}
	case in.Event == "Stop":
		sess.Subagents.closeRunning(now, true)
	default:
		if sess.Subagents == nil {
			return
		}
	}
	if sess.Subagents != nil {
		sess.Subagents.recount(now)
	}
}

func cleanSub(s string, max int) string {
	s = cleanTitle(csiRe.ReplaceAllString(s, ""))
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

// subagentDesc: agent_id의 설명(없으면 종류, 그것도 없으면 id). s.mu 밖에서 부른다.
func (sess *Session) subagentDesc(id string) string {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.Subagents != nil {
		if it := sess.Subagents.find(id); it != nil {
			if it.Desc != "" {
				return it.Desc
			}
			if it.Type != "" {
				return it.Type
			}
		}
	}
	return "서브에이전트 " + id
}

// markFromAgent: 서브에이전트가 railpunch_send로 보낸 메시지(그 도구의 PostToolUse에 agent_id가 실림)에 보낸 서브에이전트를 적는다.
// MCP 요청에는 agent_id가 없어서, 같은 세션이 최근 1분 안에 보낸 같은 글의 메시지를 찾아 붙인다.
func (s *Server) markFromAgent(sess *Session, toolInput json.RawMessage, agentID string) {
	if s.msgs == nil || agentID == "" {
		return
	}
	var in struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(toolInput, &in) != nil || in.Message == "" {
		return
	}
	want := clip(cleanPaste(in.Message), 4000)
	desc := sess.subagentDesc(agentID)
	st := s.msgs
	st.mu.Lock()
	var hit string
	var at time.Time
	for _, m := range st.byID {
		if m.FromSession == sess.ID && m.FromAgent == "" && m.Text == want && time.Since(m.At) < time.Minute && m.At.After(at) {
			hit, at = m.ID, m.At
		}
	}
	st.mu.Unlock()
	if hit != "" {
		st.update(hit, func(m *Msg) { m.FromAgent = desc })
	}
}
