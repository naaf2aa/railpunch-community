package main

// 원격지 마지막 접속 결과(1.3.0 다음 판, 원격지 상태 점, R-09 설계 → ⑥ 합의).
// 보관 프로세스(hold-ssh)가 접속 결과를 한 번 'c' 조각 {"r":갈래,"at":유닉스 초}로 알린다. 서버는 그 세션의 원격지에
// lastOK 또는 lastFail·lastFailKind만 적는다. 원격 오류 글 원문·주소는 적지 않는다. 서명(HMAC) 밖 값이다(LastUsed와 같음).
// 옛 보관은 'c'를 보내지 않아 기록이 남지 않을 뿐이고, 옛 서버는 모르는 조각을 버린다.

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// sshFailKinds: 실패 갈래(정해진 낱말만 파일·화면에 나간다).
var sshFailKinds = []string{"auth", "unreachable", "hostkey", "hostkey-wait", "jump-denied", "mac-key", "other"}

func sshResultKindOK(k string) bool { return k == "ok" || slices.Contains(sshFailKinds, k) }

type sshResultMsg struct {
	R  string `json:"r"`
	At int64  `json:"at"`
}

func sshResultFrame(kind string, at time.Time) []byte {
	b, _ := json.Marshal(sshResultMsg{R: kind, At: at.Unix()})
	return b
}

// sshResultParse: 갈래가 목록에 없으면 거절. 시각이 비었거나 앞으로 1분보다 뒤면 받은 때로.
func sshResultParse(b []byte, now time.Time) (string, time.Time, bool) {
	var m sshResultMsg
	if len(b) > 256 || json.Unmarshal(b, &m) != nil || !sshResultKindOK(m.R) {
		return "", time.Time{}, false
	}
	at := time.Unix(m.At, 0)
	if m.At <= 0 || at.After(now.Add(time.Minute)) {
		at = now
	}
	return m.R, at, true
}

// sshFailKindOf: 끝 이유(접속 전에 끝남)에서 갈래.
func sshFailKindOf(reason string) string {
	switch {
	case reason == "hostkey-changed" || reason == "hostkey-revoked":
		return "hostkey"
	case reason == "hostkey-wait":
		return "hostkey-wait"
	case reason == "jump-forward-denied":
		return "jump-denied"
	case strings.HasPrefix(reason, "se-"):
		return "mac-key"
	}
	return "other"
}

// sshDialFailKind: 접속 오류(connect-failed)를 갈래로. 인증 거부와 닿지 못함만 가르고 나머지는 other.
func sshDialFailKind(err error) string {
	if err == nil {
		return "other"
	}
	if strings.Contains(err.Error(), "ssh: unable to authenticate") { // x/crypto client_auth.go(모든 방법이 거절됨)
		return "auth"
	}
	var oce *ssh.OpenChannelError
	if errors.As(err, &oce) && oce.Reason == ssh.ConnectionFailed { // 점프 홉이 대상에 닿지 못함
		return "unreachable"
	}
	var ne net.Error
	var oe *net.OpError
	var de *net.DNSError
	if errors.As(err, &oe) || errors.As(err, &de) || (errors.As(err, &ne) && ne.Timeout()) {
		return "unreachable"
	}
	return "other"
}

// noteResult: 세션 원격지에 접속 결과를 적는다(서명 대상 아님). 같은 결과를 두 번 받아도(다시 붙음) 같게 늦은 시각만 남긴다.
// born = 그 세션을 만든 시각. 원격지를 고쳐 결과를 비운 뒤(ResultFrom)보다 먼저 만든 세션의 결과는 옛 주소의 결과라 버린다
// (다시 켠 서버가 받은 옛 'c', 접속하는 동안 고침 — 검토 고칠 것 1).
func (rs *Remotes) noteResult(id, kind string, at, born time.Time) {
	if !sshResultKindOK(kind) {
		return
	}
	ts := at.UTC().Format(time.RFC3339)
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.broken {
		return
	}
	e := rs.find(id)
	if e == nil {
		return
	}
	if from, err := time.Parse(time.RFC3339Nano, e.ResultFrom); err == nil && born.Before(from) {
		return
	}
	if kind == "ok" {
		if !remoteTimeAfter(ts, e.LastOK) {
			return
		}
		e.LastOK = ts
	} else {
		if !remoteTimeAfter(ts, e.LastFail) {
			return
		}
		e.LastFail, e.LastFailKind = ts, kind
	}
	if err := rs.saveLocked(); err != nil {
		log.Printf("원격지 목록을 저장하지 못했습니다: %v", err)
	}
}

// remoteTimeAfter: a가 b보다 늦거나 b가 시각이 아니면 참.
func remoteTimeAfter(a, b string) bool {
	tb, err := time.Parse(time.RFC3339, b)
	if err != nil {
		return true
	}
	ta, _ := time.Parse(time.RFC3339, a)
	return ta.After(tb)
}

// remoteResultClean: 화면에 내기 전에 거른다(파일을 고쳐 꾸민 값이 나가지 않게). 틀린 칸은 비운다.
func remoteResultClean(e *remoteEntry) {
	ok := func(s string) bool { _, err := time.Parse(time.RFC3339, s); return err == nil && len(s) <= 40 }
	if !ok(e.LastOK) {
		e.LastOK = ""
	}
	if !ok(e.LastFail) || !slices.Contains(sshFailKinds, e.LastFailKind) {
		e.LastFail, e.LastFailKind = "", ""
	}
	e.ResultFrom = ""
}

// remoteResultReset: 접속에 쓰이는 칸이 바뀌면 옛 결과를 비우고 비운 시각을 남긴다(그 전 세션의 결과는 받지 않는다).
func remoteResultReset(old, n *remoteEntry) {
	if old.Host != n.Host || old.Port != n.Port || old.User != n.User || old.Auth != n.Auth || old.Jump != n.Jump {
		n.LastOK, n.LastFail, n.LastFailKind = "", "", ""
		n.ResultFrom = time.Now().UTC().Format(time.RFC3339Nano)
	}
}

// ── 세션 쪽: 보관이 알린 결과를 원격지 기록으로 넘긴다 ──

// pollRemoteResult: pump가 Read마다 부른다(heldTerm만 TakeResult가 있다, 같은 고루틴).
// 받는 곳(onRemote)이 아직 없으면(다시 켠 서버가 pump를 먼저 띄움) 넣어 둔다.
func (s *Session) pollRemoteResult() {
	rt, ok := s.getTerm().(interface {
		TakeResult() (string, time.Time, bool)
	})
	if !ok {
		return
	}
	k, at, ok := rt.TakeResult()
	if !ok {
		return
	}
	s.mu.Lock()
	f := s.onRemote
	if f == nil {
		s.resKind, s.resAt = k, at
	}
	s.mu.Unlock()
	if f != nil {
		f(k, at)
	}
}

// setOnRemote: 받는 곳을 넣고, 그사이 넣어 둔 결과가 있으면 넘긴다.
func (s *Session) setOnRemote(f func(kind string, at time.Time)) {
	s.mu.Lock()
	s.onRemote = f
	k, at := s.resKind, s.resAt
	s.resKind = ""
	s.mu.Unlock()
	if k != "" && f != nil {
		f(k, at)
	}
}

// ── 점프용 줄 요약(GET /api/remotes, Mac만) ──

// remoteJL: 점프용 줄 상태만(줄·permit·sum은 싣지 않는다). gone = 확인했던 점프가 더는 점프가 아님.
type remoteJL struct {
	Pending bool `json:"pending"`
	Changed bool `json:"changed"`
	Gone    bool `json:"gone"`
}

// remoteJLs: sshJumpLines를 키 없이 부른다(키를 만들지도 읽지도 않음, jumplines.json만 읽는다). rs.mu 밖에서 부른다.
func (s *Server) remoteJLs() map[string]*remoteJL {
	m := map[string]*remoteJL{}
	for _, v := range s.sshJumpLines("", "") {
		gone := len(v.Permit) == 0 && v.Recheck == 0 && v.BadHost == 0
		m[v.ID] = &remoteJL{Pending: v.Pending, Changed: v.Changed, Gone: gone}
	}
	return m
}
