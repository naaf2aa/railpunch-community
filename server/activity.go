package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
)

// iPhone 앱 Live Activity '답할 것'(ios/Live/AskLive.swift와 짝).
//
//   - 앱이 앞에 있을 때는 앱이 직접 켜고 고친다. 앱이 뒤에 있을 때는 이 파일이 APNs liveactivity 푸시로 고친다.
//   - 토큰 두 가지: start(push-to-start, 기기마다 하나. 답할 것이 0→1이 되면 서버가 새 활동을 켠다),
//     update(켜진 활동 하나의 토큰. 개수·맨 앞 티켓이 바뀌면 고치고, 0이 되면 끝낸다).
//   - 2초마다 요약을 만들어, 바뀐 때만 보낸다. 바뀌지 않아도 20분마다 한 번 다시 보내 '오래됨' 표시를 미룬다.
//   - '확인 필요' 알림을 껐으면 보내지 않는다. 데스크톱 쓰는 중 쉬기는 적용하지 않는다(잠금 화면 숫자가 틀리면 안 되므로).
//   - 내용(4.7 ② B-1, 12/5 사용자 결정): 개수와 맨 앞(가장 오래 기다린) 티켓 번호만. 제목·질문·종류는 빈 값으로 둔다
//     (Live Activity는 시스템이 바로 그려 감쌀 자리가 없다). 앱이 키 이름을 그대로 읽으므로 필드는 남긴다.
//     선택 필드 e(감싼 {title,text})는 앱의 B-2 시험 결과를 보고 채운다.

type actToken struct {
	Token  string    `json:"token"`
	Env    string    `json:"env"`
	Kind   string    `json:"kind"` // start | update
	Member string    `json:"member,omitempty"`
	Added  time.Time `json:"added"`
}

// askState: 앱 AskAttributes.ContentState와 같은 모양(키 이름을 바꾸면 앱도 바꾼다).
type askState struct {
	Count  int    `json:"count"`
	Ticket string `json:"ticket"`
	Title  string `json:"title"`
	Text   string `json:"text"`
	Kind   string `json:"kind"`
}

type actSent struct {
	st     askState
	at     time.Time
	zeroAt time.Time // 답할 것이 0이 된 때(바로 끄지 않고 actGrace 뒤에 끈다)
}

const actHeartbeat = 20 * time.Minute

// actGrace: 답할 것이 0이 되어도 이만큼은 활동을 남겨 두고("답할 것 없음"으로 고침) 그 사이 새 요청이 오면 같은 활동을 고쳐 쓴다.
// 예전에는 0이 되면 바로 끝내서, 권한 요청이 연달아 오면 요청마다 push-to-start를 새로 보냈다(12/5 25분에 17번).
// Apple은 시작 푸시를 시간당 횟수로 제한해서 한도를 넘기면 활동이 더는 뜨지 않았다.
const actGrace = 3 * time.Minute

// actStartMax: 시작 푸시는 한 시간에 이만큼만 보낸다. Apple의 push-to-start 예산은 기기마다 고정이고(늘릴 수 없음),
// 짧은 시간에 5~10번 쓰면 바닥나 최대 하루 동안 활동이 뜨지 않는다(Apple 개발자 포럼 DTS 답, 12/5 조사).
// 한도를 넘으면 시작을 건너뛴다. 일반 '확인 필요' 알림은 그대로 가므로 놓치지 않는다.
const (
	actStartMax    = 4
	actStartWindow = time.Hour
)

// startAllowed: 잠금을 잡은 채 부른다. 허락하면 시각을 적는다.
func (p *Push) startAllowed(now time.Time) bool {
	keep := p.actStarts[:0]
	for _, t := range p.actStarts {
		if now.Sub(t) < actStartWindow {
			keep = append(keep, t)
		}
	}
	p.actStarts = keep
	if len(keep) >= actStartMax {
		return false
	}
	p.actStarts = append(p.actStarts, now)
	return true
}

// askNeedAt: 세션이 답을 기다리기 시작한 때. 권한·질문 창(wait)이면 상태가 바뀐 때, railpunch_ask 질문만 열렸으면 질문이 온 때
func askNeedAt(sn *Session) time.Time {
	if sn.State == "waiting" && sn.Wait != nil {
		return sn.StateAt
	}
	if sn.Ask != nil {
		return sn.Ask.At
	}
	return sn.StateAt
}

// askSummary: 답을 기다리는 세션.
// railpunch_ask 질문(세션 ask)도 센다: 서버는 질문을 ask로만 싣고 state는 working 그대로 두므로(ask.go),
// state waiting + wait만 세면 질문이 열린 세션이 Live Activity에서 빠졌다(12/13 실기 B7, 메뉴바 A13 06e27bc와 같은 줄기. 웹 live.ts·iOS 앱 안 숫자는 이미 셈)
func (s *Server) askSummary() askState {
	s.mu.Lock()
	var ws []*Session
	for _, x := range s.sessions {
		sn := x.snapshot()
		// 이지 비서 세션은 뺀다: 비서의 권한·결정은 이지 「오늘」과 알림으로 보이고, iOS LiveAsk·보통 목록 숫자도 뺀다(12/13 검토 nit ②)
		if sn.Exited || sn.Ended || sn.Kind == easyKind {
			continue
		}
		// 원격 짐작 기다림은 세지 않음(1.3.0 ①). Codex 「훅 다시 믿기」(wait kind hooks)도 뺀다: 사람이 터미널에서 /hooks로 할 일이라
		// iOS·웹 확인 필요 수와 같게(DESIGN 12/10). 안 빼면 앱이 뒤에 있을 때(서버가 고치는 Live Activity)만 숫자가 달랐다(12/13 검토)
		waits := sn.State == "waiting" && sn.Wait != nil && sn.Wait.Kind != "hooks" && !sn.StateGuess
		if !waits && sn.Ask == nil {
			continue
		}
		ws = append(ws, &sn)
	}
	s.mu.Unlock()
	st := askState{Count: len(ws)}
	if len(ws) == 0 {
		return st
	}
	sort.Slice(ws, func(i, j int) bool { return askNeedAt(ws[i]).Before(askNeedAt(ws[j])) })
	top := ws[0]
	var meta struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(top.Meta, &meta)
	st.Ticket = meta.ID
	if st.Ticket == "" {
		st.Ticket = top.ID
	}
	return st // 제목·질문·종류는 싣지 않는다(B-1)
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// actPayload: event start | update | end.
func actPayload(event string, st askState, now time.Time) []byte {
	aps := map[string]any{
		"timestamp":     now.Unix(),
		"event":         event,
		"content-state": st,
	}
	switch event {
	case "start":
		aps["attributes-type"] = "AskAttributes"
		aps["attributes"] = map[string]any{"name": "Railpunch"}
		aps["alert"] = map[string]string{"title": st.Ticket + " · 확인 필요", "body": ""} // 질문은 싣지 않는다(B-1)
		aps["input-push-token"] = 1                                                   // iOS 18+: 서버가 켠 활동도 업데이트 토큰을 내고 앱을 깨운다(앱이 그 토큰을 올림)
		aps["stale-date"] = now.Add(actHeartbeat + 10*time.Minute).Unix()
	case "update":
		aps["stale-date"] = now.Add(actHeartbeat + 10*time.Minute).Unix()
	case "end":
		aps["dismissal-date"] = now.Unix()
	}
	b, _ := json.Marshal(map[string]any{"aps": aps})
	return b
}

func (s *Server) activityLoop() {
	for range time.Tick(2 * time.Second) {
		s.activityTick(time.Now())
	}
}

// activityTick: 한 번 돈다(시험에서 직접 부른다).
func (s *Server) activityTick(now time.Time) {
	p := s.push
	if !p.apns.ready() {
		return
	}
	p.mu.Lock()
	if len(p.Acts) == 0 {
		p.mu.Unlock()
		return
	}
	if p.actLast == nil {
		p.actLast = map[string]actSent{}
	}
	byMember := map[string][]actToken{}
	for _, t := range p.Acts {
		mid := t.Member
		if mid == "" {
			mid = ownerID
		}
		if pr := p.Prefs[mid]; pr != nil && pr.Off["ask"] {
			continue
		}
		byMember[mid] = append(byMember[mid], t)
	}
	p.mu.Unlock()

	var dead []string
	for mid, toks := range byMember {
		st := s.askSummary()
		p.mu.Lock()
		last, seen := p.actLast[mid]
		p.mu.Unlock()
		hasUpdate := false
		for _, t := range toks {
			if t.Kind == "update" {
				hasUpdate = true
			}
		}
		graceOver := seen && st.Count == 0 && !last.zeroAt.IsZero() && now.Sub(last.zeroAt) >= actGrace && hasUpdate
		if seen && last.st == st && !graceOver && (st.Count == 0 || now.Sub(last.at) < actHeartbeat) {
			continue
		}
		next := actSent{st: st, at: now}
		if st.Count == 0 && seen {
			next.zeroAt = last.zeroAt
			if next.zeroAt.IsZero() {
				next.zeroAt = now
			}
		}
		p.mu.Lock()
		p.actLast[mid] = next
		p.mu.Unlock()
		if !seen {
			continue // 서버를 막 켰을 때: 지금 상태만 기억하고 보내지 않는다(다시 켤 때마다 활동이 새로 뜨지 않게)
		}
		var updates, starts []actToken
		for _, t := range toks {
			if t.Kind == "update" {
				updates = append(updates, t)
			} else {
				starts = append(starts, t)
			}
		}
		prio := "5"
		if st.Count > last.st.Count {
			prio = "10" // 새로 답할 것이 생겼을 때만 바로 보인다(Apple의 높은 우선순위 예산을 아낀다)
		}
		switch {
		case len(updates) > 0:
			ev := "update"
			if st.Count == 0 && graceOver {
				ev = "end"
			}
			for _, t := range updates {
				gone, err := p.apns.post(t.Env, t.Token, "liveactivity", ".push-type.liveactivity", prio, "", actPayload(ev, st, now))
				if err != nil {
					log.Printf("Live Activity %s 실패 …%s: %v", ev, tail8(t.Token), err)
				} else {
					log.Printf("Live Activity %s 보냄 …%s (답할 것 %d)", ev, tail8(t.Token), st.Count)
				}
				if gone || ev == "end" {
					dead = append(dead, t.Token) // 끝난 활동의 토큰은 다시 쓰지 않는다
				}
			}
		case st.Count > 0 && last.st.Count == 0:
			p.mu.Lock()
			// 12/7: 시작은 보통 알림과 같은 규칙(데스크톱 화면을 쓰는 중이면 휴대폰에 띄우지 않음, deskOn이면 띄움).
			// 진행 중 활동의 update·end와 앱이 앞에서 직접 켠 활동은 이 규칙과 무관하다.
			if len(starts) > 0 && p.quiet(mid, "ask") {
				p.mu.Unlock()
				log.Printf("Live Activity 시작 건너뜀: 데스크톱 화면을 쓰는 중")
				break
			}
			ok := len(starts) == 0 || p.startAllowed(now)
			p.mu.Unlock()
			if !ok {
				log.Printf("Live Activity 시작 건너뜀: 한 시간에 %d번 한도(Apple 시작 예산 보호)", actStartMax)
				break
			}
			for _, t := range starts {
				gone, err := p.apns.post(t.Env, t.Token, "liveactivity", ".push-type.liveactivity", "10", "", actPayload("start", st, now))
				if err != nil {
					log.Printf("Live Activity 시작 실패 …%s: %v", tail8(t.Token), err)
				} else {
					log.Printf("Live Activity 시작 보냄 …%s", tail8(t.Token))
				}
				if gone {
					dead = append(dead, t.Token)
				}
			}
		}
	}
	if len(dead) > 0 {
		p.mu.Lock()
		p.dropActs(func(t actToken) bool { return containsStr(dead, t.Token) })
		p.save()
		p.mu.Unlock()
	}
}

// dropActs: 잠금을 잡은 채 부른다.
func (p *Push) dropActs(drop func(actToken) bool) {
	keep := p.Acts[:0]
	for _, t := range p.Acts {
		if !drop(t) {
			keep = append(keep, t)
		}
	}
	p.Acts = keep
}

func tail8(t string) string {
	if len(t) > 8 {
		return t[len(t)-8:]
	}
	return t
}

// pushActivity: 앱이 Live Activity 토큰을 올린다(POST) 또는 지운다(DELETE).
// start는 환경별 하나만, update는 최근 4개까지 둔다(끝났다는 소식을 놓친 옛 토큰이 쌓이지 않게).
func (s *Server) pushActivity(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
		Env   string `json:"env"`
		Kind  string `json:"kind"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		http.Error(w, "형식이 올바르지 않습니다", 400)
		return
	}
	ready, err := s.saveActToken(req.Token, req.Env, req.Kind, r.Method == http.MethodPost)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "ready": ready})
}

// saveActToken: 활동 토큰을 더하거나(add) 지운다. 앱 연결(/api/push/activity)과 railpun.ch 중계(/api/rtc/activity)가 같이 쓴다.
func (s *Server) saveActToken(token, env, kind string, add bool) (bool, error) {
	token = strings.ToLower(strings.TrimSpace(token))
	if !validAPNsToken(token) {
		return false, errors.New("토큰이 올바르지 않습니다")
	}
	if env != "sandbox" {
		env = "production"
	}
	if kind != "start" {
		kind = "update"
	}
	mid := ownerID
	p := s.push
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dropActs(func(t actToken) bool { return t.Token == token })
	if add {
		if kind == "start" {
			p.dropActs(func(t actToken) bool { return t.Kind == "start" && t.Member == mid && t.Env == env })
		} else {
			var mine []int
			for i, t := range p.Acts {
				if t.Kind == "update" && t.Member == mid {
					mine = append(mine, i)
				}
			}
			if len(mine) >= 4 {
				old := p.Acts[mine[0]].Token
				p.dropActs(func(t actToken) bool { return t.Token == old })
			}
		}
		p.Acts = append(p.Acts, actToken{Token: token, Env: env, Kind: kind, Member: mid, Added: time.Now()})
	}
	p.save()
	return p.apns.ready(), nil
}
