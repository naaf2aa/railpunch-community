package main

// 이지 아침 브리핑(E5, DESIGN ui16b 「아침 브리핑」, 사용자 결정 ⑥ 2차·기본 꺼짐·07:30).
//   - 1단계: 모델을 부르지 않는다. 비서 카드·대화 기록·지금 확인할 것에서 규칙으로 모은다. 결과 한 문장(text)은 비서가 쓰는 2단계라
//     지금은 싣지 않는다(화면이 「끝난 일 N · 막힌 일 N」으로 대신). 알림은 보내지 않는다(DESIGN 「알림 없음」).
//   - 설정 brief{on, at "HH:MM" 15분 단위}는 서버 값(easy.json)이라 기기마다 같다. 시각은 Mac 서버의 로컬 시간대다(개인용이라
//     Mac과 휴대폰이 같은 곳에 있는 것이 보통, 개발총괄 결정 12/12). 기기 시간대는 받지 않는다.
//   - GET /api/easy/today?seen=: 범위 [from, to], to = 오늘 브리핑 시각, from = seen(없으면 어제 브리핑 시각, 7일보다 앞이면 7일 전).
//     켜짐·지금이 to 뒤·from이 to 앞·범위에 끝난 일·막힌 일·바꿈(limit·missing) 중 하나라도 있을 때만 brief를 싣는다(빈 브리핑 없음).
//     seen은 「오늘 브리핑 시각 전에 마지막으로 본 시각」이고, 화면이 그날 내내 같은 값을 보내 브리핑이 자정까지 머문다. 닫기는 기기 로컬.

import (
	"regexp"
	"sort"
	"strconv"
	"time"
)

const (
	easyBriefDefaultAt = "07:30"
	easyBriefMaxSpan   = 7 * 24 * time.Hour
)

var easyBriefAtRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):(00|15|30|45)$`)

type easyBriefPref struct {
	On bool   `json:"on"`
	At string `json:"at"` // "HH:MM", 15분 단위, Mac 로컬 시각
}

type easyBriefSwitch struct {
	At   time.Time `json:"at"`
	From string    `json:"from"`
	To   string    `json:"to"`
	Why  string    `json:"why"` // limit | missing
}

type easyBrief struct {
	Date     string            `json:"date"` // Mac 로컬 날짜 YYYY-MM-DD
	At       string            `json:"at"`
	From     time.Time         `json:"from"`
	To       time.Time         `json:"to"`
	Done     []easyCardView    `json:"done"`     // 범위 안에 끝난 카드(today.done과 같은 꼴), 늦은 것 먼저
	Switches []easyBriefSwitch `json:"switches"` // 범위 안 agent-switch 중 limit·missing, 이른 것 먼저
	Blocked  []easyReviewItem  `json:"blocked"`  // 범위 안에 생긴 지금 열린 확인할 것(오늘 review와 겹치는 것은 화면이 브리핑 쪽에서 뺌)
}

func (e *easyStore) briefLocked() easyBriefPref {
	b := easyBriefPref{At: easyBriefDefaultAt}
	if e.st.Brief != nil {
		b = *e.st.Brief
		if !easyBriefAtRe.MatchString(b.At) {
			b.At = easyBriefDefaultAt
		}
	}
	return b
}

// parseTimeQ: RFC3339나 유닉스 ms.
func parseTimeQ(q string) (time.Time, bool) {
	if q == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, q); err == nil {
		return t, true
	}
	if ms, err := strconv.ParseInt(q, 10, 64); err == nil && ms > 0 {
		return time.UnixMilli(ms), true
	}
	return time.Time{}, false
}

// easyBriefFor: 지금 실을 브리핑(없으면 nil). review는 호출하는 쪽이 e.mu 밖에서 만든 지금 확인할 것.
func (s *Server) easyBriefFor(now time.Time, seenQ string, review []easyReviewItem) *easyBrief {
	e := s.easy
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.briefLocked()
	if !b.On || !s.easyOn { // 스위치가 꺼져 있으면 싣지 않는다(설정 값 on은 지우지 않음, 검토)
		return nil
	}
	h, _ := strconv.Atoi(b.At[:2])
	m, _ := strconv.Atoi(b.At[3:])
	now = now.Local()
	to := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
	if now.Before(to) {
		return nil
	}
	from := to.AddDate(0, 0, -1)
	if t, ok := parseTimeQ(seenQ); ok {
		from = t
	}
	if !from.Before(to) {
		return nil
	}
	if from.Before(to.Add(-easyBriefMaxSpan)) {
		from = to.Add(-easyBriefMaxSpan)
	}
	in := func(t time.Time) bool { return !t.IsZero() && !t.Before(from) && !t.After(to) }
	out := &easyBrief{Date: to.Format("2006-01-02"), At: b.At, From: from, To: to,
		Done: []easyCardView{}, Switches: []easyBriefSwitch{}, Blocked: []easyReviewItem{}}
	for _, c := range e.st.Cards {
		if v := s.easyViewLocked(c); v.State == "done" && v.DoneAt != nil && in(*v.DoneAt) {
			out.Done = append(out.Done, v)
		}
	}
	for _, it := range e.items {
		if it.Code == "agent-switch" && (it.Why == "limit" || it.Why == "missing") && in(it.At) {
			out.Switches = append(out.Switches, easyBriefSwitch{At: it.At, From: it.From, To: it.To, Why: it.Why})
		}
	}
	for _, r := range review {
		if in(r.At) {
			out.Blocked = append(out.Blocked, r)
		}
	}
	if len(out.Done) == 0 && len(out.Switches) == 0 && len(out.Blocked) == 0 {
		return nil
	}
	sort.Slice(out.Done, func(i, j int) bool { return out.Done[i].DoneAt.After(*out.Done[j].DoneAt) })
	sort.Slice(out.Switches, func(i, j int) bool { return out.Switches[i].At.Before(out.Switches[j].At) })
	return out
}
