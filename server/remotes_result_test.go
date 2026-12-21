package main

// 원격지 마지막 접속 결과·점프용 줄 요약(remotes_result.go)의 서버 쪽 시험. 보관 프로세스 쪽은 ssh_result_test.go.

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestSSHResultParseAndKinds(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, c := range []struct {
		in   string
		ok   bool
		kind string
		at   int64
	}{
		{`{"r":"ok","at":1799999000}`, true, "ok", 1799999000},
		{`{"r":"auth","at":1799999000}`, true, "auth", 1799999000},
		{`{"r":"auth","at":1900000000}`, true, "auth", 1800000000}, // 앞날 시각은 받은 때로
		{`{"r":"auth"}`, true, "auth", 1800000000},
		{`{"r":"evil","at":1}`, false, "", 0},
		{`{"r":"ok‮","at":1}`, false, "", 0},
		{`not json`, false, "", 0},
		{`{"r":"ok","at":1,"x":"` + strings.Repeat("a", 300) + `"}`, false, "", 0},
	} {
		k, at, ok := sshResultParse([]byte(c.in), now)
		if ok != c.ok || k != c.kind || (ok && at.Unix() != c.at) {
			t.Fatalf("%s → %q %v %v", c.in, k, at.Unix(), ok)
		}
	}
	for reason, want := range map[string]string{
		"hostkey-changed": "hostkey", "hostkey-revoked": "hostkey", "hostkey-wait": "hostkey-wait",
		"jump-forward-denied": "jump-denied", "se-denied": "mac-key", "se-key-none": "mac-key", "connect-failed": "other", "x": "other",
	} {
		if got := sshFailKindOf(reason); got != want {
			t.Fatalf("%s → %s, 원함 %s", reason, got, want)
		}
	}
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New("ssh: handshake failed: ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain"), "auth"},
		{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, "unreachable"},
		{&net.DNSError{Err: "no such host", Name: "nowhere.invalid"}, "unreachable"},
		{&ssh.OpenChannelError{Reason: ssh.ConnectionFailed, Message: "connect failed"}, "unreachable"},
		{&ssh.OpenChannelError{Reason: ssh.Prohibited}, "other"},
		{errors.New("ssh: handshake failed: EOF"), "other"},
		{nil, "other"},
	} {
		if got := sshDialFailKind(c.err); got != c.want {
			t.Fatalf("%v → %s, 원함 %s", c.err, got, c.want)
		}
	}
}

func TestRemotesLastResult(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	id := remotesAdd(t, h, s, airBody).ID
	t0 := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	born := t0.Add(-time.Minute) // 세션을 만든 때

	s.remotes.noteResult(id, "auth", t0, born)
	s.remotes.noteResult(id, "ok", t0.Add(time.Minute), born)
	s.remotes.noteResult(id, "unreachable", t0.Add(-time.Minute), born) // 더 이른 실패는 덮지 않는다(다시 붙어 받은 옛 결과)
	s.remotes.noteResult(id, "evil", t0.Add(time.Hour), born)           // 목록 밖 낱말은 적지 않는다
	s.remotes.noteResult("ffffffffffffffff", "ok", t0, born)            // 없는 원격지
	for _, actor := range []string{"mac", "device:phone1"} {            // 휴대폰에도 같게
		l := remotesListOf(t, h, s, actor)
		if len(l) != 1 || l[0]["lastOK"] != t0.Add(time.Minute).Format(time.RFC3339) || l[0]["lastFail"] != t0.Format(time.RFC3339) || l[0]["lastFailKind"] != "auth" || l[0]["verified"] != true {
			t.Fatalf("%s: 목록 %v", actor, l)
		}
	}

	// 이름만 고치면 남고, 주소를 고치면 비운다.
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"name":"Air2"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if l := remotesListOf(t, h, s, "mac"); l[0]["lastFailKind"] != "auth" {
		t.Fatalf("이름 고침에 결과가 지워짐: %v", l[0])
	}
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"user":"other"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if l := remotesListOf(t, h, s, "mac"); l[0]["lastOK"] != nil || l[0]["lastFail"] != nil || l[0]["lastFailKind"] != nil || l[0]["resultFrom"] != nil {
		t.Fatalf("사용자를 고쳤는데 옛 결과가 남음: %v", l[0])
	}
	// 고치기 전에 만든 세션의 결과(다시 켠 서버가 다시 받은 'c', 접속하는 동안 고침)는 버린다(검토 고칠 것 1).
	s.remotes.noteResult(id, "ok", time.Now(), born)
	s.remotes.noteResult(id, "auth", time.Now(), time.Now().Add(-time.Second))
	if l := remotesListOf(t, h, s, "mac"); l[0]["lastOK"] != nil || l[0]["lastFail"] != nil {
		t.Fatalf("고친 원격지에 옛 세션 결과가 다시 적힘: %v", l[0])
	}
	born = time.Now() // 고친 뒤에 만든 세션

	// 파일을 고쳐 꾸민 값(서명 밖)은 내보내지 않는다. 서명은 그대로 맞다.
	s.remotes.noteResult(id, "hostkey", t0, born)
	p := filepath.Join(dir, "remotes.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(b), `"lastFailKind": "hostkey"`, `"lastFailKind": "서버가 ‮ 해킹됨"`, 1)
	if bad == string(b) {
		t.Fatalf("파일 꼴이 예상과 다름:\n%s", b)
	}
	bad = strings.Replace(bad, `"lastFail": "`, `"lastOK": "어제", "lastFail": "`, 1)
	if err := os.WriteFile(p, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	s.remotes = loadRemotes(dir)
	l := remotesListOf(t, h, s, "device:phone1")
	if l[0]["lastFailKind"] != nil || l[0]["lastFail"] != nil || l[0]["lastOK"] != nil || l[0]["verified"] != true {
		t.Fatalf("꾸민 값이 나감: %v", l[0])
	}
}

func TestRemotesJumpLineSummary(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	oldEnsure := sshEnsureKeyFn
	t.Cleanup(func() { sshEnsureKeyFn = oldEnsure })
	sshEnsureKeyFn = func(string) (sshKeyInfo, error) { // 목록은 키를 만들거나 읽지 않는다
		t.Error("목록이 SSH 키를 불렀음")
		return sshKeyInfo{}, errors.New("no")
	}
	j := remotesAdd(t, h, s, `{"name":"J","host":"jump.example","port":22,"user":"qa","agent":"shell","auth":"railpunch"}`).ID
	tg := remotesAdd(t, h, s, `{"name":"T","host":"10.0.0.5","port":22,"user":"qa","agent":"shell","auth":"railpunch","jump":"`+j+`"}`).ID
	byID := func(l []map[string]any) map[string]map[string]any {
		m := map[string]map[string]any{}
		for _, v := range l {
			m[v["id"].(string)] = v
		}
		return m
	}
	m := byID(remotesListOf(t, h, s, "mac"))
	jl, _ := m[j]["jl"].(map[string]any)
	if jl == nil || jl["pending"] != true || jl["changed"] != false || jl["gone"] != false {
		t.Fatalf("점프 원격지 jl %v", m[j])
	}
	if _, ok := m[tg]["jl"]; ok {
		t.Fatalf("점프가 아닌 원격지에 jl: %v", m[tg])
	}
	raw := remotesDo(h, s, "mac", "GET", "/api/remotes", "").Body.String()
	for _, leak := range []string{"permitopen", "permit", `"sum"`, `"opts"`, `"line"`} {
		if strings.Contains(raw, leak) {
			t.Fatalf("목록에 점프용 줄 내용 %s가 실림", leak)
		}
	}
	for _, l := range remotesListOf(t, h, s, "device:phone1") { // 휴대폰에는 jl이 없다
		if _, ok := l["jl"]; ok {
			t.Fatalf("휴대폰 목록에 jl: %v", l)
		}
	}

	// 확인 → 대상 주소 바뀜(changed) → 대상을 빼면 gone.
	var sum string
	for _, v := range s.sshJumpLines("", "") {
		if v.ID == j {
			sum = v.Sum
		}
	}
	_ = os.MkdirAll(sshDir(s.state), 0o700)
	ack, _ := json.Marshal(map[string]string{j: sum})
	_ = writeFile0600(sshJumpAckPath(s.state), ack)
	if jl := byID(remotesListOf(t, h, s, "mac"))[j]["jl"].(map[string]any); jl["pending"] != false || jl["changed"] != false || jl["gone"] != false {
		t.Fatalf("확인 뒤 jl %v", jl)
	}
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+tg, `{"host":"10.0.0.6"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if jl := byID(remotesListOf(t, h, s, "mac"))[j]["jl"].(map[string]any); jl["pending"] != true || jl["changed"] != true || jl["gone"] != false {
		t.Fatalf("대상 주소를 바꾼 뒤 jl %v", jl)
	}
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+tg, `{"jump":""}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if jl := byID(remotesListOf(t, h, s, "mac"))[j]["jl"].(map[string]any); jl["gone"] != true {
		t.Fatalf("점프를 뺀 뒤 jl %v", jl)
	}
}

// 다시 켠 서버: pump가 받는 곳보다 먼저 결과를 받아도 넣어 두었다가 넘긴다.
func TestSessionRemoteResultBeforeSink(t *testing.T) {
	ft := &resultTerm{kind: "auth", at: time.Unix(1_700_000_000, 0)}
	s := &Session{term: ft}
	s.pollRemoteResult()
	var got []string
	s.setOnRemote(func(k string, at time.Time) { got = append(got, k+"@"+at.UTC().Format(time.RFC3339)) })
	s.pollRemoteResult() // 한 번만 넘긴다
	s.setOnRemote(func(k string, _ time.Time) { got = append(got, "again:"+k) })
	if len(got) != 1 || got[0] != "auth@2023-11-14T22:13:20Z" {
		t.Fatalf("넘긴 결과 %v", got)
	}
	// 결과를 모르는 터미널(셸 보관·옛 보관)은 아무것도 하지 않는다.
	s2 := &Session{term: plainTerm{}}
	s2.setOnRemote(func(string, time.Time) { t.Fatal("결과 없는데 불림") })
	s2.pollRemoteResult()
}

type plainTerm struct{ Terminal } // 메서드는 부르지 않는다(형 확인만)

type resultTerm struct {
	Terminal
	kind string
	at   time.Time
	done bool
}

func (r *resultTerm) TakeResult() (string, time.Time, bool) {
	if r.done {
		return "", time.Time{}, false
	}
	r.done = true
	return r.kind, r.at, true
}
