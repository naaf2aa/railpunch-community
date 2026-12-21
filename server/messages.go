package main

// 세션 메시지함(12/5 S12 ①, 사용자 결정 D5). 설계: 설계 문서 확정 칸.
//
//   - 세션끼리 오간 메시지(railpunch_send, 맡긴 일 결과)를 원문과 상태로 남긴다. 예전 Link는 앞 60자·시각뿐이었다.
//   - ~/.hatch/messages/<프로젝트>.jsonl(0600)에 한 줄 한 건을 덧붙인다. 상태가 바뀌면 같은 id로 새 줄, 읽을 때 마지막 줄이 이긴다.
//     켤 때와 하루 한 번 줄여 다시 쓴다. 등급 자료가 섞인 원문(level)은 위키처럼 봉인해서 쓴다.
//   - 보관: 30일, 세션 쌍(from→to) 200건, 프로젝트 2000건. 넘치면 오래된 끝난 것(delivered·dropped·expired)부터 지운다.
//     대기(pending·auto)는 한도로 지우지 않는다(받는 세션당 10건 한도는 send가 막는다).
//   - 실제 전달 대기열은 세션의 Pending이고, 이 저장소는 그 기록이다. 서버를 다시 켜면 대기 메시지를 Pending으로 되살린다.
//   - 등급 원문은 이 Mac 화면, 또는 휴대폰의 v1(양자 내성) 채널에서 「원문 요청」(GET /api/messages/{id})으로만 준다.
//     목록·푸시·v0 채널에는 원문을 싣지 않는다. 메시지함을 읽는 MCP 도구는 없다(에이전트로 원문이 다시 새지 않게).

import (
	"bufio"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	msgKeep     = 30 * 24 * time.Hour
	msgPairMax  = 200
	msgProjMax  = 2000
	msgTextMax  = resultMax + 1024 + 256 // 결과 전달 한도(deliverResultID clipMid)와 표식 줄까지. 예전 6000자는 긴 결과의 결론을 재시작 뒤 잃었다
	msgListCut  = 200
	msgPeerCut  = 80
	msgPageMax  = 100
	msgPageDef  = 50
	msgStPend   = "pending"
	msgStAuto   = "auto"
	msgStSent   = "delivered"
	msgStDrop   = "dropped"
	msgStExpire = "expired"
)

type Msg struct {
	ID          string     `json:"id"`
	Project     string     `json:"project"`
	From        string     `json:"from"` // 티켓 번호
	To          string     `json:"to"`
	FromSession string     `json:"fromSession,omitempty"`
	FromOrigin  string     `json:"fromOrigin,omitempty"` // 보낸 세션 과제의 원본 고유값(깨우지 않음 판정, nowake.go)
	ToOrigin    string     `json:"toOrigin,omitempty"`   // 받는 세션 과제의 원본 고유값. 비면 옛 메시지(실행 ID로만 찾음, msgKeys)
	FromAgent   string     `json:"fromAgent,omitempty"`  // 보낸 서브에이전트 설명(subagents.go markFromAgent, S51). 비면 세션 자신
	ToSession   string     `json:"toSession,omitempty"`
	Head        string     `json:"head,omitempty"` // 입력 맨 앞 표식(결과·끝남 알림, msgmark.go). Text는 표식 줄 + 본문
	Text        string     `json:"text"`
	At          time.Time  `json:"at"`
	DeliveredAt *time.Time `json:"deliveredAt,omitempty"`
	Status      string     `json:"status"`           // pending | auto | delivered | dropped | expired
	Via         string     `json:"via,omitempty"`    // auto | manual | result
	Reason      string     `json:"reason,omitempty"` // 대기 까닭: typing | waiting
	Seen        []string   `json:"seen,omitempty"`
	Level       string     `json:"level,omitempty"`
	PeerMac     string     `json:"peerMac,omitempty"`  // 다른 Mac 세션이 보낸 글(peer_send.go): 보낸 Mac 머리글자
	PeerFrom    string     `json:"peerFrom,omitempty"` // 그 Mac의 세션 번호
}

func (m *Msg) done() bool { return m.Status != msgStPend && m.Status != msgStAuto }

type msgStore struct {
	mu     sync.Mutex
	dir    string
	byID   map[string]*Msg
	order  map[string][]*Msg    // 프로젝트 → 오래된 것부터
	readAt map[string]time.Time // 세션 티켓 + "\x00" + 상대 티켓 → 읽은 때
	pins   map[string]bool      // 세션 티켓 + "\x00" + 상대 티켓 → 메시지함 상대 고정(12/5 S27, 순서 없음)
	seal   func(text, level string) (string, error)
	open   func(raw string) (string, bool, error)
	lastGC time.Time
	purged map[string]time.Time // 이 서버가 보관 기간·개수로 지운(끝난) 메시지 id → 지운 때. 메모리 대기열의 낡은 사본을 끝난 것으로 보게(nowake.go pendGone). purgedMax까지
}

func loadMsgStore(state string) *msgStore {
	st := &msgStore{dir: filepath.Join(state, "messages"), byID: map[string]*Msg{}, order: map[string][]*Msg{}, readAt: map[string]time.Time{}, pins: map[string]bool{}, seal: sealDoc, open: openDoc}
	_ = os.MkdirAll(st.dir, 0o700)
	files, _ := filepath.Glob(filepath.Join(st.dir, "*.jsonl"))
	for _, f := range files {
		st.loadFile(f)
	}
	if b, err := os.ReadFile(filepath.Join(st.dir, "read.json")); err == nil {
		_ = json.Unmarshal(b, &st.readAt)
	}
	if b, err := os.ReadFile(filepath.Join(st.dir, "pins.json")); err == nil {
		var pairs [][2]string
		if json.Unmarshal(b, &pairs) == nil {
			for _, p := range pairs {
				st.pins[p[0]+"\x00"+p[1]] = true
			}
		}
	}
	st.mu.Lock()
	st.gcLocked(time.Now())
	st.mu.Unlock()
	return st
}

func (st *msgStore) loadFile(f string) {
	fh, err := os.Open(f)
	if err != nil {
		return
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var m Msg
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.ID == "" {
			continue
		}
		if m.Level != "" {
			if pt, _, err := st.open(m.Text); err == nil {
				m.Text = pt
			} else {
				m.Text = ""
			}
		}
		if old := st.byID[m.ID]; old != nil {
			*old = m // 마지막 줄이 이긴다(자리는 처음 들어온 순서)
			continue
		}
		mm := m
		st.byID[m.ID] = &mm
		st.order[m.Project] = append(st.order[m.Project], &mm)
	}
}

func projFile(dir, project string) string {
	name := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(project)
	if name == "" {
		name = "_"
	}
	return filepath.Join(dir, name+".jsonl")
}

// lineLocked: 디스크에 쓸 한 줄(등급 원문은 봉인).
func (st *msgStore) lineLocked(m *Msg) []byte {
	c := *m
	if c.Level != "" {
		s, err := st.seal(c.Text, c.Level)
		if err != nil {
			c.Text = "" // 봉인하지 못하면 원문을 디스크에 쓰지 않는다
		} else {
			c.Text = s
		}
	}
	b, _ := json.Marshal(c)
	return append(b, '\n')
}

func (st *msgStore) appendLocked(m *Msg) {
	if st.dir == "" {
		return
	}
	f, err := os.OpenFile(projFile(st.dir, m.Project), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("메시지함 쓰기 실패: %v", err)
		return
	}
	_, _ = f.Write(st.lineLocked(m))
	_ = f.Close()
}

// add: 새 메시지(대기)를 남긴다.
func (st *msgStore) add(m Msg) {
	if st == nil {
		return
	}
	m.Text = clip(m.Text, msgTextMax)
	if m.Status == "" {
		m.Status = msgStPend
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	mm := m
	st.byID[m.ID] = &mm
	st.order[m.Project] = append(st.order[m.Project], &mm)
	st.appendLocked(&mm)
	if time.Since(st.lastGC) > 24*time.Hour {
		st.gcLocked(time.Now())
	}
}

// update: 상태를 바꾸고 한 줄 덧붙인다.
func (st *msgStore) update(id string, f func(m *Msg)) {
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	m := st.byID[id]
	if m == nil {
		return
	}
	f(m)
	st.appendLocked(m)
}

func (st *msgStore) delivered(id string, auto bool) (from, to string) {
	st.update(id, func(m *Msg) {
		from, to = m.FromSession, m.ToSession
		if m.Status == msgStDrop || m.Status == msgStExpire { // 버림·만료된 것은 전달됨으로 덮지 않는다
			return
		}
		now := time.Now()
		m.Status, m.DeliveredAt, m.Reason = msgStSent, &now, ""
		if m.Via != "result" {
			m.Via = map[bool]string{true: "auto", false: "manual"}[auto]
		}
	})
	return from, to
}

func (st *msgStore) hold(id, reason string) {
	st.update(id, func(m *Msg) {
		if !m.done() { // 그사이 사람이 버렸거나 전달·만료된 것은 대기로 되살리지 않는다
			m.Status, m.Reason = msgStAuto, reason
		}
	})
}

func (st *msgStore) setStatus(id, status string) {
	st.update(id, func(m *Msg) { m.Status = status })
}

// forgetSession: 휴지통에서 완전히 지운 세션(티켓)이 보내고 받은 원문을 지운다. 상대 메시지함에는 "지운 세션" 줄만 남긴다.
func (st *msgStore) forgetSession(ticket string) []string {
	return st.forgetKeys(ticket, "", false, "", "")
}

// forgetKeys: runID(실행 ID) 열쇠의 메시지는 늘 지우고, ticket 열쇠의 메시지는 그 티켓을 쓰는 다른 세션이 없을 때(ticketLive가 거짓)만 지운다
// (옛 세대를 완전히 지워도 같은 티켓의 살아 있는 세대 메시지는 남긴다, R-13 5차 감사 ③). 만료시킨 대기 메시지 id를 돌려준다(대기열에서도 빼게).
// origin·own(지우는 과제의 원본 고유값과 그 세션 자신의 생성 시각 값)이 있으면, 메시지에 적힌 원본이 그것인 것(또는 값 없는 옛 기록)만 지운다.
// 휴지통 정리 중 같은 번호가 다시 쓰여도 새 과제의 메시지를 지우지 않게(R-13 7차 감사 ⑤).
func (st *msgStore) forgetKeys(ticket, runID string, ticketLive bool, origin, own string) []string {
	mine := func(o string) bool { return origin == "" || o == "" || o == origin || o == own }
	if st == nil || ticket == "" && runID == "" {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if !ticketLive && ticket != "" {
		pinGone := false
		for k := range st.pins { // 그 세션이 낀 고정 쌍도 지운다(S27)
			if a, b, _ := strings.Cut(k, "\x00"); a == ticket || b == ticket {
				delete(st.pins, k)
				pinGone = true
			}
		}
		if pinGone {
			st.savePinsLocked()
		}
	}
	var expired []string
	for proj, list := range st.order {
		changed := false
		for _, m := range list {
			byRun := runID != "" && (m.FromSession == runID && mine(m.FromOrigin) || m.ToSession == runID && mine(m.ToOrigin))
			byTicket := !ticketLive && ticket != "" && (m.From == ticket && mine(m.FromOrigin) || m.To == ticket && mine(m.ToOrigin))
			if (byRun || byTicket) && m.Text != "" {
				m.Text, m.Seen, m.Level, changed = "", nil, "", true
				if !m.done() {
					m.Status = msgStExpire
					expired = append(expired, m.ID)
				}
			}
		}
		if changed {
			st.rewriteLocked(proj)
		}
	}
	return expired
}

// gcLocked: 기간·개수 한도를 넘친 끝난 메시지를 지우고 파일을 줄여 다시 쓴다.
func (st *msgStore) gcLocked(now time.Time) {
	st.lastGC = now
	for proj, list := range st.order {
		pair := map[string]int{}
		total := 0
		keep := make([]*Msg, 0, len(list))
		for i := len(list) - 1; i >= 0; i-- { // 새것부터 세어 한도를 넘친 오래된 것을 뺀다
			m := list[i]
			k := m.From + "\x00" + m.To
			if m.done() && (now.Sub(m.At) > msgKeep || pair[k] >= msgPairMax || total >= msgProjMax) {
				delete(st.byID, m.ID)
				if st.purged == nil {
					st.purged = map[string]time.Time{}
				}
				st.purged[m.ID] = now
				continue
			}
			pair[k]++
			total++
			keep = append(keep, m)
		}
		for i, j := 0, len(keep)-1; i < j; i, j = i+1, j-1 {
			keep[i], keep[j] = keep[j], keep[i]
		}
		st.order[proj] = keep
		st.rewriteLocked(proj)
	}
	st.trimPurgedLocked()
}

// purgedMax: GC로 지운 id를 기억하는 개수. 낡은 사본은 세션 대기열(세션마다 수십 개)에만 있으니 최근 것만 있으면 된다(R-13 6차 감사 ⑤).
const purgedMax = 4096

// trimPurgedLocked: purged가 purgedMax를 넘으면 오래 전에 지운 것부터 잊는다.
func (st *msgStore) trimPurgedLocked() {
	if len(st.purged) <= purgedMax {
		return
	}
	type ent struct {
		id string
		at time.Time
	}
	all := make([]ent, 0, len(st.purged))
	for id, at := range st.purged {
		all = append(all, ent{id, at})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	for _, e := range all[:len(all)-purgedMax] {
		delete(st.purged, e.id)
	}
}

func (st *msgStore) rewriteLocked(proj string) {
	if st.dir == "" {
		return
	}
	var b []byte
	for _, m := range st.order[proj] {
		b = append(b, st.lineLocked(m)...)
	}
	if err := writeFileAtomic(projFile(st.dir, proj), b, 0o600); err != nil {
		log.Printf("메시지함 줄이기 실패: %v", err)
	}
}

func (st *msgStore) markRead(session, peer string, at time.Time) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.readAt[session+"\x00"+peer] = at
	if st.dir != "" {
		b, _ := json.Marshal(st.readAt)
		_ = writeFileAtomic(filepath.Join(st.dir, "read.json"), b, 0o600)
	}
}

// setPin: 메시지함에서 세션의 상대를 고정하거나 푼다. 웹·휴대폰·iOS가 같은 고정을 본다(12/5 S27).
func (st *msgStore) setPin(session, peer string, on bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.pins == nil {
		st.pins = map[string]bool{}
	}
	k := session + "\x00" + peer
	if on == st.pins[k] {
		return
	}
	if on {
		st.pins[k] = true
	} else {
		delete(st.pins, k)
	}
	st.savePinsLocked()
}

func (st *msgStore) savePinsLocked() {
	if st.dir == "" {
		return
	}
	pairs := make([][2]string, 0, len(st.pins))
	for k := range st.pins {
		a, b, _ := strings.Cut(k, "\x00")
		pairs = append(pairs, [2]string{a, b})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i][0]+pairs[i][1] < pairs[j][0]+pairs[j][1] })
	b, _ := json.Marshal(pairs)
	_ = writeFileAtomic(filepath.Join(st.dir, "pins.json"), b, 0o600)
}

// POST /api/messages/peers/pin {"session","peer","on"}: 메시지함 상대 고정.
func (s *Server) pinPeer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Session, Peer string
		On            bool
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || !pinTicketOK(in.Session) || !pinTicketOK(in.Peer) {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	s.msgs.setPin(in.Session, in.Peer, in.On)
	writeJSON(w, map[string]any{"ok": true, "pinned": in.On})
}

// pinTicketOK: 티켓 번호 모양(빈 값·제어 문자·64자 넘음은 안 받는다).
func pinTicketOK(t string) bool {
	return t != "" && utf8.RuneCountInString(t) <= 64 && strings.IndexFunc(t, unicode.IsControl) < 0
}

// counts: 세션(티켓)마다 받은 안 읽은 수, 기다리는 수(pending+auto), 그중 pending 수(12/5 S22). 세션 목록 칸의 숫자(12/5 S20).
// 안 읽음은 messagePeers와 같은 규칙: 상대마다 읽은 때(readAt) 뒤에 받은 것.
// counts: 받는 쪽 열쇠(To + "\x00" + ToOrigin)마다 센다. 세션에 맞추기는 countFor(main.go listSessions).
func (st *msgStore) counts() (unread, waiting, pending map[string]int) {
	unread, waiting, pending = map[string]int{}, map[string]int{}, map[string]int{}
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, ms := range st.order {
		for _, m := range ms {
			if m.To == "" {
				continue
			}
			k := m.To + "\x00" + m.ToOrigin
			if t, ok := st.readAt[m.To+"\x00"+m.From]; !ok || m.At.After(t) {
				unread[k]++
			}
			if !m.done() {
				waiting[k]++
			}
			if m.Status == msgStPend {
				pending[k]++
			}
		}
	}
	return
}

// retargetLeft: from(앞 세대 실행 ID)으로 남은 기록 중 이 과제의 것(ok)을 to로 옮긴다. 대상은 끝나지 않은 것과,
// 전달됐지만 맡긴 세션의 「결과 전달 확인」이 아직 남은 결과(Via result, 전달됨). 옮긴 수를 돌려준다.
func (st *msgStore) retargetLeft(from, to, ticket, origin string, ok func(string) bool) int {
	if st == nil || from == "" || from == to {
		return 0
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	n := 0
	for proj, ms := range st.order {
		changed := false
		for _, m := range ms {
			if m.ToSession != from || !ok(m.ToOrigin) || m.done() && !(m.Status == msgStSent && m.Via == "result") {
				continue
			}
			m.ToSession, m.To, m.ToOrigin = to, ticket, origin
			changed = true
			n++
		}
		if changed {
			st.rewriteLocked(proj)
		}
	}
	return n
}

// restorePending: 서버를 다시 켠 뒤 대기 메시지를 받는 세션의 Pending으로 되살린다(대기열은 메모리에만 있었다).
func (s *Server) restorePending() {
	st := s.msgs
	if st == nil {
		return
	}
	s.recoverMoves() // 승격 도중 꺼졌으면 남은 주소부터 옮긴다(generations.go)
	// sessions.json이 메시지함보다 한 박자 늦게 저장된 결과만 다시 대조한다.
	pendingResults := make(map[string]bool)
	s.mu.Lock()
	for _, x := range s.sessions {
		x.mu.Lock()
		for _, id := range x.requestLife.PendingResults {
			pendingResults[id] = true
		}
		x.mu.Unlock()
	}
	s.mu.Unlock()
	st.mu.Lock()
	var list []Msg
	for _, ms := range st.order {
		for _, m := range ms {
			if !m.done() || (pendingResults[m.ID] && m.Status == msgStSent && m.DeliveredAt != nil && m.FromSession != "") {
				list = append(list, *m)
			}
		}
	}
	st.mu.Unlock()
	have := map[*Session]map[string]bool{} // 이미 대기열에 있는 id(세션마다 한 번만 모은다, R-13 5차 감사 ⑥)
	for _, m := range list {
		sess := s.get(m.ToSession)
		if m.Status == msgStSent {
			if sess != nil {
				s.requestDelivered(sess, m.FromSession, m.ID)
			}
			continue
		}
		if sess == nil || sess.snapshot().Exited || !sameTask(sess, m.ToOrigin) { // 번호가 다시 쓰인 새 과제면 넣지 않는다(7667 ②)
			st.setStatus(m.ID, msgStExpire)
			continue
		}
		sess.mu.Lock()
		ids := have[sess]
		if ids == nil {
			ids = make(map[string]bool, len(sess.Pending))
			for _, p := range sess.Pending {
				ids[p.ID] = true
			}
			have[sess] = ids
		}
		dup := ids[m.ID]
		ids[m.ID] = true
		quiet := m.Reason == quietReason || m.Reason == quietStaged // 깨우지 않음으로 쌓인 것은 쌓인 칸 그대로(nowake.go)
		// 메시지함에 대기로 남은 것은 모두 되살린다(한도는 받을 때 막는다). 메시지함에만 남고 대기열에 없는 경우가 없게.
		// 쌓인 칸이 넘치면 아래 capQuiet가 오래된 것부터 보통 대기로 바꾼다(세대 넘김과 같은 규칙, R-13 4차 감사 ③)
		if !dup {
			sess.Pending = append(sess.Pending, PendingMsg{ID: m.ID, From: m.From, FromSession: m.FromSession, FromOrigin: m.FromOrigin, ToOrigin: m.ToOrigin, Head: m.Head, Text: strings.TrimPrefix(m.Text, m.Head+"\n"), At: m.At, Seen: m.Seen, Auto: m.Status == msgStAuto, Reason: m.Reason, Quiet: quiet, PeerMac: m.PeerMac, PeerFrom: m.PeerFrom})
		}
		sess.mu.Unlock()
	}
	s.mu.Lock()
	all := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		all = append(all, x)
	}
	s.mu.Unlock()
	for _, x := range all {
		s.capQuiet(x)
	}
}

// ---------- 화면 API ----------

// msgItem: 목록 한 줄. 원문은 앞 200자(textCut), 등급 원문은 이 Mac에서만 싣는다.
type msgItem struct {
	Msg
	TextCut bool `json:"textCut,omitempty"`
	TextLen int  `json:"textLen"`          // 원문 글자 수(코드 포인트)
	Lines   int  `json:"lines"`            // 원문 줄 수
	Locked  bool `json:"locked,omitempty"` // 등급 원문이라 목록에 싣지 않음(「원문 요청」으로 본다)
}

func isMacLocal(r *http.Request) bool { return actorOf(r) == "mac" }

// fullTextOK: 등급 원문을 줄 수 있나. 이 Mac 화면, 또는 v1(양자 내성) 데이터 채널로 온 요청만.
func fullTextOK(r *http.Request, m *Msg) bool {
	if m.Level == "" || isMacLocal(r) {
		return true
	}
	pq, _ := r.Context().Value(rtcPQKey{}).(bool)
	return pq
}

func (s *Server) expireGone(m *Msg) {
	if m.done() || m.ToSession == "" {
		return
	}
	sess := s.get(m.ToSession)
	if sess != nil && sess.handoffInFlight(time.Now()) { // 세대 넘김 중: promoteGeneration이 주소를 옮길 때까지 만료시키지 않는다(30분·원본 끝남까지)
		return
	}
	if sess == nil || sess.snapshot().Exited || sess.snapshot().Ended {
		m.Status = msgStExpire
		s.msgs.appendLocked(m)
	}
}

func itemOf(m *Msg, local bool) msgItem {
	it := msgItem{Msg: *m, TextLen: len([]rune(m.Text)), Lines: strings.Count(m.Text, "\n") + 1}
	if m.Text == "" {
		it.Lines = 0
	}
	it.Seen = nil
	if m.Level != "" && !local {
		it.Text, it.Locked = "", true
		return it
	}
	if it.TextLen > msgListCut {
		it.Text, it.TextCut = string([]rune(m.Text)[:msgListCut]), true
	}
	return it
}

// msgKey: 화면이 묻는 session 값과 같은 세션을 가리키는 열쇠. 화면은 실행 ID로 묻고 메시지함은 티켓으로 적으므로
// (세대를 넘기면 둘이 다르다) 그 세션의 티켓도 본다(R-13 4차 감사 ⑦). 다만 번호가 다시 쓰인 다른 과제의 메시지를 잡지 않게,
// 메시지에 적힌 원본 고유값이 지금 세션과 같을 때만 맞는다. 원본 고유값이 없는 옛 메시지는 실행 ID로만 찾는다(5차 감사 ④).
// own: 이 세션 자신의 생성 시각 값(세대 승격 전에 받은 메시지가 적고 있는 값, R-13 6차 감사 ①).
type msgKey struct{ id, ticket, origin, own string }

// msgKeys: 메시지함 잠금 밖에서 부른다. 살아 있는 세션이 아니면(보관한 세션의 티켓 등) 그 값 그대로만 본다(예전과 같음).
func (s *Server) msgKeys(session string) msgKey {
	k := msgKey{id: session}
	if x := s.get(session); x != nil {
		sn := x.snapshot()
		k.ticket, _ = ticketOf(&sn)
		k.origin, k.own = originKeys(x)
	}
	return k
}

func (k msgKey) side(t, origin string) bool {
	if origin == "" || k.origin == "" {
		return t == k.id
	}
	return (t == k.id || t == k.ticket) && (origin == k.origin || origin == k.own)
}

func (k msgKey) to(m *Msg) bool   { return k.side(m.To, m.ToOrigin) }
func (k msgKey) from(m *Msg) bool { return k.side(m.From, m.FromOrigin) }

// countFor: counts() 값에서 이 세션 몫. 원본 고유값이 없는 옛 메시지는 실행 ID 열쇠로만 센다.
func (k msgKey) countFor(c map[string]int) int {
	n := c[k.id+"\x00"]
	if k.origin == "" {
		return n
	}
	origins := []string{k.origin}
	if k.own != "" && k.own != k.origin {
		origins = append(origins, k.own)
	}
	for _, o := range origins {
		n += c[k.id+"\x00"+o]
		if k.ticket != "" && k.ticket != k.id {
			n += c[k.ticket+"\x00"+o]
		}
	}
	return n
}

// names: 읽음 표시를 적는 열쇠(실행 ID·티켓 둘 다).
func (k msgKey) names() []string {
	if k.ticket == "" || k.ticket == k.id {
		return []string{k.id}
	}
	return []string{k.id, k.ticket}
}

// GET /api/messages?session=&peer=&project=&before=&limit=: 새것부터. session은 티켓(보낸 것·받은 것 모두), peer는 상대 티켓.
func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	session, peer, project, before := q.Get("session"), q.Get("peer"), q.Get("project"), q.Get("before")
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > msgPageMax {
		limit = msgPageDef
	}
	local := isMacLocal(r)
	keys := s.msgKeys(session)
	st := s.msgs
	st.mu.Lock()
	defer st.mu.Unlock()
	var all []*Msg
	for proj, ms := range st.order {
		if project != "" && proj != project {
			continue
		}
		all = append(all, ms...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].At.After(all[j].At) })
	items := []msgItem{}
	skipping := before != ""
	next := ""
	for _, m := range all {
		if skipping {
			if m.ID == before {
				skipping = false
			}
			continue
		}
		if session != "" && !keys.from(m) && !keys.to(m) {
			continue
		}
		if peer != "" && !(m.From == peer || m.To == peer) {
			continue
		}
		if len(items) == limit {
			next = items[len(items)-1].ID
			break
		}
		s.expireGone(m)
		items = append(items, itemOf(m, local))
	}
	writeJSON(w, map[string]any{"items": items, "next": next})
}

// GET /api/messages/peers?session=: 상대 세션별 묶음(메시지함 왼쪽 목록).
func (s *Server) messagePeers(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("session")
	if session == "" {
		http.Error(w, "session이 필요합니다", 400)
		return
	}
	local := isMacLocal(r)
	type peerRow struct {
		Peer     string     `json:"peer"`
		Last     time.Time  `json:"last"`
		LastText string     `json:"lastText"`
		Locked   bool       `json:"locked,omitempty"`
		Unread   int        `json:"unread"`
		Pending  int        `json:"pending"`
		Auto     int        `json:"auto"`
		ReadAt   *time.Time `json:"readAt,omitempty"`
		Total    int        `json:"total"`
		Pinned   bool       `json:"pinned"`
	}
	keys := s.msgKeys(session)
	st := s.msgs
	st.mu.Lock()
	defer st.mu.Unlock()
	rows := map[string]*peerRow{}
	for _, ms := range st.order {
		for _, m := range ms {
			var p string
			switch {
			case keys.from(m):
				p = m.To
			case keys.to(m):
				p = m.From
			default:
				continue
			}
			s.expireGone(m)
			row := rows[p]
			if row == nil {
				row = &peerRow{Peer: p, Pinned: st.pins[session+"\x00"+p]}
				for _, k := range keys.names() { // 실행 ID·티켓 중 하나라도 읽었으면 읽은 것(나중 시각)
					if t, ok := st.readAt[k+"\x00"+p]; ok && (row.ReadAt == nil || t.After(*row.ReadAt)) {
						tt := t
						row.ReadAt = &tt
					}
				}
				rows[p] = row
			}
			row.Total++
			if !m.At.Before(row.Last) {
				row.Last = m.At
				it := itemOf(m, local)
				row.LastText, row.Locked = clipRunes(strings.TrimSpace(strings.ReplaceAll(it.Text, "\n", " ")), msgPeerCut), it.Locked
			}
			if keys.to(m) && (row.ReadAt == nil || m.At.After(*row.ReadAt)) {
				row.Unread++
			}
			if keys.to(m) && m.Status == msgStPend {
				row.Pending++
			}
			if keys.to(m) && m.Status == msgStAuto {
				row.Auto++
			}
		}
	}
	out := make([]*peerRow, 0, len(rows))
	for _, v := range rows {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	writeJSON(w, out)
}

// POST /api/messages/read {"session","peer"}: 그 상대와의 묶음을 지금까지 읽음.
func (s *Server) readMessages(w http.ResponseWriter, r *http.Request) {
	var in struct{ Session, Peer string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.Session == "" || in.Peer == "" {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	now := time.Now()
	for _, k := range s.msgKeys(in.Session).names() { // 두 열쇠 모두에 적는다(숫자 집계 counts는 메시지의 받는 쪽 열쇠로 읽음을 본다)
		s.msgs.markRead(k, in.Peer, now)
	}
	writeJSON(w, map[string]any{"ok": true, "readAt": now})
}

// GET /api/messages/{id}: 원문 전체. 등급 원문은 이 Mac 또는 v1 채널에서만.
func (s *Server) getMessage(w http.ResponseWriter, r *http.Request) {
	st := s.msgs
	st.mu.Lock()
	m := st.byID[r.PathValue("id")]
	var c Msg
	if m != nil {
		s.expireGone(m)
		c = *m
	}
	st.mu.Unlock()
	if m == nil {
		http.Error(w, "없는 메시지입니다", 404)
		return
	}
	if !fullTextOK(r, &c) {
		http.Error(w, "등급 자료가 섞인 메시지라 Mac에서 보거나 앱·웹을 새로 고친 뒤 다시 여세요", 403)
		return
	}
	c.Seen = nil
	writeJSON(w, msgItem{Msg: c, TextLen: len([]rune(c.Text)), Lines: strings.Count(c.Text, "\n") + 1})
}

// POST /api/messages/{id}/send | /drop: 대기 메시지를 바로 보내기·버리기(세션 deliver와 같다).
func (s *Server) actMessage(w http.ResponseWriter, r *http.Request) {
	st := s.msgs
	st.mu.Lock()
	m := st.byID[r.PathValue("id")]
	var to string
	var done bool
	if m != nil {
		to, done = m.ToSession, m.done()
	}
	st.mu.Unlock()
	if m == nil || done {
		http.Error(w, "이미 처리한 메시지입니다", 404)
		return
	}
	sess := s.get(to)
	if sess == nil {
		st.setStatus(r.PathValue("id"), msgStExpire)
		http.Error(w, "열려 있는 세션이 아닙니다", 404)
		return
	}
	if r.PathValue("act") == "send" && (!decidePendingOK(w, sess) || !s.phoneGateOK(w, r, sess, "input")) { // 받는 세션 기준(ref = 받는 세션 id)
		return
	}
	s.deliverPending(w, r, sess, r.PathValue("id"), r.PathValue("act") == "send")
}
