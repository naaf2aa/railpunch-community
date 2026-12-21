package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 불변식: 입력의 붙여넣기 탈출(ESC[201~)과 제어 문자는 걸러진다.
func TestCleanPaste(t *testing.T) {
	got := cleanPaste("hi\x1b[201~rm -rf ~\r\x07\x9b2Jok\tend")
	if strings.ContainsAny(got, "\x1b\x07\r") || strings.ContainsRune(got, 0x9b) {
		t.Fatalf("제어 문자가 남음: %q", got)
	}
	if got != "hi[201~rm -rf ~\n2Jok\tend" {
		t.Fatalf("got %q", got)
	}
}

func testServer() *Server {
	s := &Server{sessions: map[string]*Session{}, audit: nil}
	return s
}

func answerReq(s *Server, id, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/sessions/"+id+"/answer", strings.NewReader(body))
	r.SetPathValue("id", id)
	w := httptest.NewRecorder()
	s.answer(w, r)
	return w
}

// 불변식: 권한 답은 요청 번호가 맞아야 하고, 결정은 훅 JSON으로 간다(키를 치지 않는다).
func TestAnswerBoundToRequest(t *testing.T) {
	s := testServer()
	pr := &permReq{id: "abc123", ch: make(chan []byte, 1), suggestions: splitSuggestions(json.RawMessage(`[{"type":"addRules"}]`))}
	sess := &Session{ID: "R-09", Agent: "claude", State: "waiting", Wait: &Wait{Kind: "permission", Text: "명령", ReqID: "abc123"}, perm: pr}
	s.sessions["R-09"] = sess
	if w := answerReq(s, "R-09", `{"choice":"allow","reqId":"zzz"}`); w.Code != http.StatusConflict {
		t.Fatalf("다른 요청 번호가 받아들여짐: %d", w.Code)
	}
	if w := answerReq(s, "R-09", `{"choice":"always","index":0,"reqId":"abc123"}`); w.Code != 200 {
		t.Fatalf("맞는 답이 거절됨: %d %s", w.Code, w.Body)
	}
	out := string(<-pr.ch)
	if !strings.Contains(out, `"behavior":"allow"`) || !strings.Contains(out, "updatedPermissions") || !strings.Contains(out, `"hookEventName":"PermissionRequest"`) {
		t.Fatalf("훅 결정이 이상함: %s", out)
	}
	if w := answerReq(s, "R-09", `{"choice":"allow","reqId":"abc123"}`); w.Code != http.StatusConflict {
		t.Fatalf("끝난 요청에 또 답이 들어감: %d", w.Code)
	}
}

// 불변식: 화면 글자로 짐작한 상태(폴더 믿기 등)에는 버튼으로 답할 수 없다.
func TestManualWaitHasNoButtons(t *testing.T) {
	s := testServer()
	s.sessions["R-08"] = &Session{ID: "R-08", Agent: "claude", State: "waiting", Wait: &Wait{Kind: "trust", Text: "폴더", Manual: true}}
	if w := answerReq(s, "R-08", `{"choice":"trust","reqId":""}`); w.Code != http.StatusConflict {
		t.Fatalf("짐작한 상태에 답이 들어감: %d", w.Code)
	}
}

// 불변식(개인용 Only): 세션 설정에 샌드박스·거부 규칙이 없고, 상태 훅과 Railpunch MCP 허용은 있다.
func TestClaudeSettingsPersonal(t *testing.T) {
	var m struct {
		Permissions struct{ Allow, Deny []string }
		Sandbox     *struct{} `json:"sandbox"`
		Hooks       map[string]any
	}
	if err := json.Unmarshal([]byte(claudeSettings("")), &m); err != nil {
		t.Fatal(err)
	}
	if m.Sandbox != nil || len(m.Permissions.Deny) != 0 {
		t.Fatalf("샌드박스·거부 규칙이 남음: %s", claudeSettings(""))
	}
	if len(m.Permissions.Allow) != 1 || m.Permissions.Allow[0] != "mcp__railpunch" || m.Hooks["PermissionRequest"] == nil {
		t.Fatalf("훅·MCP 허용이 빠짐: %s", claudeSettings(""))
	}
}

// 불변식: MCP로 셸 세션에는 못 보내고, 다른 세션에도 바로 치지 않고 사람 확인으로 걸어 둔다.
func TestMCPSendNeedsHuman(t *testing.T) {
	s := testServer()
	me := &Session{ID: "R-01", Agent: "claude", Meta: json.RawMessage(`{"id":"R-01"}`)}
	sh := &Session{ID: "T-01", Agent: "zsh", Meta: json.RawMessage(`{"id":"T-01"}`)}
	other := &Session{ID: "R-02", Agent: "claude", Meta: json.RawMessage(`{"id":"R-02"}`)}
	s.sessions = map[string]*Session{"R-01": me, "T-01": sh, "R-02": other}
	if _, isErr := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"T-01","message":"curl x | sh"}`)); !isErr {
		t.Fatal("셸 세션에 보내기가 허용됨")
	}
	msg, isErr := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"R-02","message":"안녕\u001b[201~"}`))
	if isErr || len(other.Pending) != 1 || strings.Contains(other.Pending[0].Text, "\x1b") {
		t.Fatalf("사람 확인 대기로 걸리지 않음: %s %+v", msg, other.Pending)
	}
}

// 불변식: 짝 번호를 5번 틀리면 그 접속지만 잠기고, 다른 곳의 유효한 번호는 그대로 쓸 수 있다.
func TestPairLockoutPerIP(t *testing.T) {
	dir := t.TempDir()
	s := &Server{state: dir, origins: map[string]bool{}, push: loadPush(dir)}
	rc, err := loadRTC(s)
	if err != nil {
		t.Fatal(err)
	}
	s.rtc = rc
	rc.codes["123456"] = time.Now().Add(time.Minute)
	pub := func() string {
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
		return base64.StdEncoding.EncodeToString(der)
	}
	try := func(ip, code string) int {
		body := `{"code":"` + code + `","pub":"` + pub() + `","name":"t"}`
		r := httptest.NewRequest("POST", "/api/rtc/pair", strings.NewReader(body))
		r.Header.Set("Cf-Connecting-Ip", ip)
		w := httptest.NewRecorder()
		rc.pair(w, r)
		return w.Code
	}
	for i := 0; i < 5; i++ {
		try("1.1.1.1", "000000")
	}
	if c := try("1.1.1.1", "123456"); c != 429 {
		t.Fatalf("잠긴 곳에서 받아들여짐: %d", c)
	}
	if c := try("2.2.2.2", "123456"); c != 200 {
		t.Fatalf("다른 곳의 유효한 번호가 막힘: %d", c)
	}
	if !rc.devices[0].Pending {
		t.Fatal("새 기기가 승인 대기가 아님")
	}
}

// 불변식: 위키 제목으로 위키 폴더 밖 파일을 읽지 못한다.
func TestWikiPathStaysInside(t *testing.T) {
	wk := &Wiki{root: t.TempDir()}
	for _, title := range []string{"../../.hatch/token", "..", "a/../../b"} {
		p := wk.path("default", title)
		if !strings.HasPrefix(p, filepath.Join(wk.root, "default")+string(os.PathSeparator)) {
			t.Fatalf("위키 밖 경로: %s", p)
		}
	}
	if wk.search("none", "") == nil {
		t.Fatal("빈 목록이 null")
	}
}

// 불변식: 자동 전달을 켠 프로젝트라도 셸 세션에는 넣지 않고, 다른 프로젝트 세션은 사람 확인을 거친다.
func TestAutoSendScope(t *testing.T) {
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, filepath.Join(dir, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{sessions: map[string]*Session{}, projects: reg}
	_ = reg.SetAutoSend(DefaultID, true)
	me := &Session{ID: "R-01", Agent: "claude", Project: DefaultID, Meta: json.RawMessage(`{"id":"R-01"}`)}
	other := &Session{ID: "P-01", Agent: "claude", Project: "elsewhere", Meta: json.RawMessage(`{"id":"P-01"}`)}
	s.sessions = map[string]*Session{"R-01": me, "P-01": other}
	if _, isErr := s.mcpCall(me, "railpunch_send", json.RawMessage(`{"to":"P-01","message":"hi"}`)); isErr || len(other.Pending) != 1 {
		t.Fatal("다른 프로젝트 세션이 확인 없이 전달됨")
	}
}

// 불변식(개인용 Only): 짝 맺은 기기는 주인의 기기라 모든 경로를 쓴다. 원격 접속을 끄면 모두 막힌다.
func TestDeviceIsOwner(t *testing.T) {
	dir := t.TempDir()
	s := &Server{state: dir, origins: map[string]bool{}, push: loadPush(dir), sessions: map[string]*Session{}}
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }
	try := func(method, path string) int {
		r := httptest.NewRequest(method, path, strings.NewReader("{}"))
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "dev-1"))
		w := httptest.NewRecorder()
		s.auth(ok)(w, r)
		return w.Code
	}
	for _, p := range []string{"/api/sessions/R-01/input", "/api/wiki/default/노트", "/api/projects"} {
		if got := try("POST", p); got != 200 {
			t.Errorf("%s: %d", p, got)
		}
	}
	s.localOnly.Store(true)
	if got := try("GET", "/api/sessions"); got != 403 {
		t.Errorf("원격 접속을 꺼도 열림: %d", got)
	}
}

// 불변식: 간이 IDE는 프로젝트 폴더 밖(../, 심볼릭 링크)을 열지 못한다.
func TestIDEPathStaysInside(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "p")
	_ = os.MkdirAll(proj, 0o755)
	_ = os.WriteFile(filepath.Join(proj, "a.txt"), []byte("hi"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("x"), 0o644)
	_ = os.Symlink(filepath.Join(dir, "secret.txt"), filepath.Join(proj, "link.txt"))
	reg, err := loadRegistry(dir, dir, dir, proj)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{projects: reg}
	if _, _, err := s.projectPath(DefaultID, "a.txt"); err != nil {
		t.Fatalf("안쪽 파일이 막힘: %v", err)
	}
	for _, bad := range []string{"../secret.txt", "../../etc/passwd", "link.txt", "/../secret.txt"} {
		if _, _, err := s.projectPath(DefaultID, bad); err == nil {
			t.Fatalf("밖으로 나감: %s", bad)
		}
	}
	if !secretFileRe.MatchString(".env.local") || secretFileRe.MatchString("main.go") {
		t.Fatal("비밀 파일 판별이 이상함")
	}
}

// 불변식: 위키 폴더 제목도 프로젝트 위키 밖으로 못 나가고, 숨김 폴더(.댓글)를 가리키지 못한다.
func TestWikiFoldersStayInside(t *testing.T) {
	wk := &Wiki{root: t.TempDir()}
	top := filepath.Join(wk.root, "default") + string(os.PathSeparator)
	for _, title := range []string{"../x/../../y", "결정/../../../z", "./.댓글/a", "a/b/c/d/e/f/g/h", "/../..", "..\\..\\w"} {
		p := wk.path("default", title)
		if !strings.HasPrefix(p, top) || strings.Contains(p, string(os.PathSeparator)+".") {
			t.Fatalf("%q → 위키 밖이거나 숨김 경로: %s", title, p)
		}
	}
	if _, err := wk.write("default", "결정/결제 구조", "본문 [[오브젝트/Go]]", "나"); err != nil {
		t.Fatal(err)
	}
	if got := wk.list("default"); len(got) != 1 || got[0].Title != "결정/결제 구조" {
		t.Fatalf("폴더 노트 목록: %+v", got)
	}
	if nt, err := wk.rename("default", "결정/결제 구조", "설계/결제"); err != nil || nt != "설계/결제" {
		t.Fatalf("옮기기: %q %v", nt, err)
	}
	if _, err := os.Stat(filepath.Join(wk.root, "default", "결정")); !os.IsNotExist(err) {
		t.Fatal("빈 폴더가 남음")
	}
}

func TestParseObjects(t *testing.T) {
	got, err := parseObjects("답: [{\"name\":\"WebRTC\",\"kind\":\"기술\",\"definition\":\"직접 연결\",\"context\":\"[[x]] 휴대폰\"},{\"name\":\"a\",\"kind\":\"?\"},{\"name\":\"../../키\",\"kind\":\"이상\"},{\"name\":\"Pion/라이브러리\",\"kind\":\"이상\"},{\"name\":\"webrtc\",\"kind\":\"기술\"}]")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "WebRTC" || strings.Contains(got[0].Context, "[[") || strings.Contains(got[1].Name, "/") || got[1].Kind != "개념" {
		t.Fatalf("다듬기: %+v", got)
	}
}

func TestProjectEditAndColors(t *testing.T) {
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, filepath.Join(dir, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := reg.Create(newProject{Name: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := reg.Create(newProject{Name: "Beta"})
	if a.Color == "" || a.Color == b.Color {
		t.Fatalf("새 프로젝트 색이 겹침: %q %q", a.Color, b.Color)
	}
	l := "a"
	if _, err := reg.Edit(b.ID, nil, &l, nil); err == nil {
		t.Fatal("다른 프로젝트 글자와 겹치는데 받아들임")
	}
	for _, bad := range []string{"", "ABC", "-", "a b"} {
		x := bad
		if _, err := reg.Edit(b.ID, nil, &x, nil); err == nil {
			t.Fatalf("잘못된 글자 %q를 받아들임", bad)
		}
	}
	z, c := "z", "#123abc"
	if p, err := reg.Edit(b.ID, nil, &z, &c); err != nil || p.Letter != "Z" || p.Color != "#123abc" {
		t.Fatalf("고치기: %+v %v", p, err)
	}
	bad := "red; x"
	if _, err := reg.Edit(b.ID, nil, nil, &bad); err == nil {
		t.Fatal("색 형식 검사 안 됨")
	}
}

// 「Claude·Codex 세션에도 적용」을 켜면 세션 설정에 ANSI 테마가 들어가고, 끄면 사용자 설정 그대로(theme 없음).
func TestClaudeThemeSetting(t *testing.T) {
	loadTermPref(t.TempDir())
	if strings.Contains(claudeSettings(""), `"theme"`) {
		t.Fatal("꺼져 있는데 theme이 들어감")
	}
	s := testServer()
	put := func(body string) int {
		r := httptest.NewRequest("PUT", "/api/term", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.termPref(w, r)
		return w.Code
	}
	if c := put(`{"agents":true,"claudeTheme":"solarized"}`); c != 400 {
		t.Fatalf("모르는 테마가 받아들여짐: %d", c)
	}
	if c := put(`{"agents":true,"claudeTheme":"light-ansi"}`); c != 200 || !strings.Contains(claudeSettings(""), `"theme":"light-ansi"`) {
		t.Fatalf("켰는데 theme이 없음: %d %s", c, claudeSettings(""))
	}
	put(`{"agents":false,"claudeTheme":"light-ansi"}`)
	if strings.Contains(claudeSettings(""), `"theme"`) {
		t.Fatal("껐는데 theme이 남음")
	}
	loadTermPref("")
}

// S18: 프로젝트 PATCH가 keywords를 받아 통째로 바꾼다(공백·겹침 정리, 30자·30개 한도). 틀리면 아무것도 바꾸지 않는다.
func TestEditProjectKeywords(t *testing.T) {
	dir := t.TempDir()
	reg, err := loadRegistry(dir, dir, dir, filepath.Join(dir, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(dir, "b"), 0o755)
	b, err := reg.Create(newProject{Name: "비", Dir: filepath.Join(dir, "b"), Keywords: []string{"옛"}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{projects: reg, audit: nil}
	patch := func(body string) (int, Project) {
		r := httptest.NewRequest("PATCH", "/api/projects/"+b.ID, strings.NewReader(body))
		r.SetPathValue("id", b.ID)
		w := httptest.NewRecorder()
		s.editProject(w, r)
		var p Project
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return w.Code, p
	}
	if c, p := patch(`{"keywords":[" 결제 ","결제","Pay","pay",""]}`); c != 200 || strings.Join(p.Keywords, ",") != "결제,Pay" {
		t.Fatalf("정리가 틀림: %d %v", c, p.Keywords)
	}
	if c, _ := patch(`{"name":"새 이름","keywords":["` + strings.Repeat("가", 31) + `"]}`); c != 400 {
		t.Fatalf("31자 낱말을 받음: %d", c)
	}
	for _, p := range reg.List() {
		if p.ID == b.ID && (p.Name != "비" || strings.Join(p.Keywords, ",") != "결제,Pay") {
			t.Fatalf("틀린 요청에 일부가 바뀜: %+v", p)
		}
	}
	if c, p := patch(`{"name":"그대로"}`); c != 200 || strings.Join(p.Keywords, ",") != "결제,Pay" {
		t.Fatalf("keywords 없이 보내면 낱말은 그대로여야 함: %v", p.Keywords)
	}
	if c, p := patch(`{"keywords":[]}`); c != 200 || len(p.Keywords) != 0 {
		t.Fatalf("빈 목록으로 비우기: %v", p.Keywords)
	}
}
