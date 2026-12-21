package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// 자동화는 --ephemeral / --no-session-persistence로 실행하므로 결과의 수치만 일별로 합산한다.
type autoUse struct {
	Day, Kind, Agent, Model string
	Calls, Measured, Failed int
	Tokens                  tokenCounts
	USD                     float64
}

var usageMu sync.Mutex

func autoLog(state string) []autoUse {
	var rows []autoUse
	b, _ := os.ReadFile(filepath.Join(state, "automation-usage.json"))
	_ = json.Unmarshal(b, &rows)
	cut := time.Now().AddDate(0, 0, -29).Format("2006-01-02")
	kept := rows[:0]
	for _, row := range rows {
		if row.Day >= cut {
			kept = append(kept, row)
		}
	}
	return kept
}
func parseAuto(agent string, b []byte) (tokenCounts, float64, bool, bool) {
	if agent == "codex" {
		var sum tokenCounts
		ok, failed := false, false
		for _, line := range bytes.Split(b, []byte("\n")) {
			var ev struct {
				Type  string
				Usage *tokenCounts
			}
			if json.Unmarshal(line, &ev) != nil {
				continue
			}
			if ev.Type == "turn.failed" {
				failed = true
			}
			if ev.Type == "turn.completed" && ev.Usage != nil {
				sum.add(ev.Usage.normalized())
				ok = true
			}
		}
		return sum, 0, ok, failed
	}
	var res struct {
		Usage *tokenCounts
		Cost  float64 `json:"total_cost_usd"`
		Error bool    `json:"is_error"`
	}
	if json.Unmarshal(b, &res) != nil || res.Usage == nil {
		return tokenCounts{}, 0, false, res.Error
	}
	return res.Usage.normalized(), res.Cost, true, res.Error
}
func recordAuto(state, kind, agent, model string, so, se *bytes.Buffer, err error) {
	t, cost, ok, bad := parseAuto(agent, so.Bytes())
	if bad || err != nil && !ok {
		// 오류 본문이나 프롬프트는 비용 기록에 넣지 않는다.
		if limitText.Match(se.Bytes()) || bad && limitText.Match(so.Bytes()) {
			markLimited(agent, parseReset(se.String()+" "+so.String(), time.Now()), "자동화 한도 · "+kind)
		}
	}
	now := time.Now()
	day := now.Format("2006-01-02")
	usageMu.Lock()
	defer usageMu.Unlock()
	rows := []autoUse{}
	row := autoUse{Day: day, Kind: kind, Agent: agent, Model: model}
	for _, v := range autoLog(state) {
		if v.Day == day && v.Agent == agent && v.Model == model && v.Kind == kind {
			row = v
		} else {
			rows = append(rows, v)
		}
	}
	row.Calls++
	if ok {
		row.Measured++
		row.Tokens.add(t)
		row.USD += cost
	}
	if err != nil || bad {
		row.Failed++
	}
	b, _ := json.Marshal(append(rows, row))
	_ = writeFileAtomic(filepath.Join(state, "automation-usage.json"), b, 0600)
}

type liveUse struct {
	ID, Agent, Kind, Project string
	Meter                    meterData
}

func (s *Server) usageSessions() []*Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	var xs []*Session
	for _, x := range s.sessions {
		if isAgentKind(x.Agent) {
			xs = append(xs, x)
		}
	}
	return xs
}
func (s *Server) usageReport(w http.ResponseWriter, r *http.Request) {
	rows := []liveUse{}
	for _, x := range s.usageSessions() {
		if r.Context().Err() != nil {
			return
		}
		sn := x.snapshot()
		var meta struct{ ReviewOf, PlanSide string }
		_ = json.Unmarshal(sn.Meta, &meta)
		kind := ""
		if meta.ReviewOf != "" {
			kind = "review"
		} else if meta.PlanSide != "" {
			kind = "plan"
		}
		if sn.Ended && x.handoffRetired() {
			continue
		}
		ticket, _ := ticketOf(&sn)
		rows = append(rows, liveUse{ticket, sn.Agent, kind, sn.Project, x.lifetimeMeter(x.meter.read(&sn))})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Meter.At.After(rows[j].Meter.At) })
	usageMu.Lock()
	logs := autoLog(s.state)
	usageMu.Unlock()
	until := map[string]time.Time{}
	for k, v := range limitedNow() {
		until[k] = v.Until
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"sessions": rows, "projects": projectUsage(rows, s.projects.List()), "automation": logs, "limited": until})
}

func quotaPercent(q *quotaReport, now time.Time) float64 {
	var pct float64
	if q != nil {
		for _, v := range []*quotaWindow{q.Primary, q.Secondary} {
			if v != nil && v.Reset > now.Unix() && v.Used > pct {
				pct = v.Used
			}
		}
	}
	return pct
}
func (s *Server) monitorUsage() {
	previous := map[string]int{}
	for range time.Tick(20 * time.Second) {
		current := map[string]int{}
		now := time.Now()
		latest := map[string]meterData{}
		for _, x := range s.usageSessions() {
			sn := x.snapshot()
			s.week.noteSession(&sn, now) // 이번 주 토큰이 읽을 원문 경로(weekusage.go)
			if sn.Exited {
				continue
			}
			d := x.meter.read(&sn)
			if !sn.Ended && !s.handoffIncoming(x) && x.claimUsageWarning(x.lifetimeMeter(d).Total) {
				s.notify(x, "세션 누적 입출력 1,000만 토큰", "인계 전후의 입력과 출력을 합친 사용량입니다. 과금 한도가 아니며 작업은 계속됩니다.")
			}
			s.tryAutoContext(x, &sn, d)
			if d.Quota != nil && d.At.After(latest[sn.Agent].At) {
				latest[sn.Agent] = d
			}

		}
		for _, ag := range []string{"codex", "claude"} {
			key := "usage/" + ag
			if quotaPercent(latest[ag].Quota, now) >= 90 {
				current[key] = 1
			}
			if isLimited(ag) {
				current[key] = 2
			}
			if current[key] <= previous[key] {
				continue
			}
			title := agentName[ag] + " 한도 임박"
			body := "Codex 자동 배정과 검토가 중단될 수 있습니다."
			if ag == "claude" {
				body = "보관 요약, 위키 정리, 계획 비교와 Claude 자동 배정이 중단될 수 있습니다."
			}
			if current[key] == 2 {
				title = agentName[ag] + " 한도 도달"
				body = "Codex 자동 배정과 검토를 이용하지 못할 수 있습니다."
				if ag == "claude" {
					body = "보관 요약, 위키 정리, 계획 비교와 Claude 자동 배정을 이용하지 못할 수 있습니다."
				}
			}
			go s.push.Send(pushMsg{Tag: key, Title: title, Body: body, Kind: "ticket"})
		}
		previous = current
	}
}

func (v *claudeWindow) quotaWindow(minutes int) *quotaWindow {
	if v == nil || v.UsedPercentage == nil || *v.UsedPercentage < 0 || *v.UsedPercentage > 100 || v.ResetsAt <= 0 {
		return nil
	}
	return &quotaWindow{Used: *v.UsedPercentage, Reset: v.ResetsAt, Minutes: minutes}
}
func (m *transcriptMeter) snapshot() meterData {
	d := m.data
	if m.status != nil {
		if m.status.Primary != nil || m.status.Secondary != nil {
			d.Quota = m.status
			d.At = m.statusAt
		}
		d.USD = m.cost
	}
	return d
}

// 디스패처는 이미 받은 비율만 본다. 결제 정보와 원문은 전달하지 않는다.
func (s *Server) quotaPressure() map[string]float64 {
	last := map[string]meterData{}
	for _, x := range s.usageSessions() {
		x.meter.mu.Lock()
		d := x.meter.snapshot()
		x.meter.mu.Unlock()
		if d.Quota != nil && d.At.After(last[x.Agent].At) {
			last[x.Agent] = d
		}
	}
	out := map[string]float64{}
	for a, d := range last {
		out[a] = quotaPercent(d.Quota, time.Now())
	}
	return out
}

func (s *Server) automationFailed(label string) {
	if s.push == nil {
		return
	}
	go s.push.Send(pushMsg{Tag: "automation/" + label, Title: label + " 중단", Body: "이번 " + label + " 작업을 완료하지 못했습니다. 설정에서 토큰 사용량과 한도를 확인하세요.", Kind: "ticket"})
}

// 자동화 호출에는 프로젝트가 없으므로 현재 세션만 합산한다. 이름이 같은 프로젝트도 ID로 구분한다.
type projectTotal struct {
	ID, Name           string
	Sessions, Measured int
	Total              tokenCounts
}

func projectUsage(rows []liveUse, projects []Project) []projectTotal {
	names := map[string]string{}
	for _, p := range projects {
		names[p.ID] = p.Name
	}
	totals := map[string]projectTotal{}
	for _, row := range rows {
		id := row.Project
		v := totals[id]
		v.ID, v.Name = id, names[id]
		if v.Name == "" {
			v.Name = id
		}
		v.Sessions++
		c := row.Meter.Total
		if c.contextSize()+c.Output > 0 {
			v.Measured++
			v.Total.add(c)
		}
		totals[id] = v
	}
	out := make([]projectTotal, 0, len(totals))
	for _, v := range totals {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Total, out[j].Total
		x, y := a.contextSize()+a.Output, b.contextSize()+b.Output
		if x == y {
			return out[i].ID < out[j].ID
		}
		return x > y
	})
	return out
}
