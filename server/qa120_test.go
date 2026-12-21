package main

// 1.2.0 QA 서버 칸 중 실기 없이 덮을 수 있는 것(기획 12/10): a 지운 프로젝트 보관함 다시 열기, b 시간 지난 짝 번호.
// c(설치 도우미 새 셸)는 진짜 셸을 띄워서 qa120_unix_test.go에 있다.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// a. 목록에서 뺀 프로젝트의 보관함 세션은 다시 열지 못한다(400 project-deleted), 보관함 기록은 그대로.
func TestQA120ReopenDeletedProject(t *testing.T) {
	base := t.TempDir()
	reg, err := loadRegistry(base, base, base, filepath.Join(base, "기본"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "wsync")
	_ = os.MkdirAll(dir, 0o700)
	p, err := reg.Create(newProject{Name: "wsync", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	sh := loadShelf(base)
	sh.items = append(sh.items, ShelfItem{ID: "s-old", Ticket: p.Letter + "-01", Project: p.ID, Agent: "claude", ClaudeSID: "c-1", Status: "archived", Dir: dir})
	s := &Server{sessions: map[string]*Session{}, projects: reg, shelf: sh}
	if _, err := reg.Remove(p.ID); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/shelf/s-old/reopen", nil)
	r.SetPathValue("id", "s-old")
	r.SetPathValue("act", "reopen")
	w := httptest.NewRecorder()
	s.shelfAction(w, r)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "project-deleted") {
		t.Fatalf("지운 프로젝트 다시 열기: %d %s", w.Code, w.Body)
	}
	if it, ok := sh.get("s-old"); !ok || it.Status != "archived" || len(s.sessions) != 0 {
		t.Fatalf("보관함 기록이 바뀌었거나 세션이 생김: %+v %d", it, len(s.sessions))
	}
}

// b. 시간이 지난 짝 번호는 403이고 틀린 번호로 센다(개발총괄 12/10: 셈에서 빼지 않음), 쓴 번호는 지운다.
// 만료는 시계를 바꾸지 않고 r.codes에 지난 시각을 직접 넣는다(번호를 내는 pairing 쪽 변경과 엇갈리지 않게).
func TestQA120ExpiredCodeCountsAsFail(t *testing.T) {
	dir := t.TempDir()
	s := &Server{state: dir, origins: map[string]bool{}, push: loadPush(dir)}
	rc, err := loadRTC(s)
	if err != nil {
		t.Fatal(err)
	}
	s.rtc = rc
	pub := func() string {
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
		return base64.StdEncoding.EncodeToString(der)
	}
	try := func(ip, code string) int {
		r := httptest.NewRequest("POST", "/api/rtc/pair", strings.NewReader(`{"code":"`+code+`","pub":"`+pub()+`","name":"t"}`))
		r.Header.Set("Cf-Connecting-Ip", ip)
		w := httptest.NewRecorder()
		rc.pair(w, r)
		return w.Code
	}
	put := func(code string, exp time.Time) {
		rc.mu.Lock()
		rc.codes[code] = exp
		rc.mu.Unlock()
	}
	fails := func(ip string) int {
		rc.mu.Lock()
		defer rc.mu.Unlock()
		return rc.fails[ip]
	}
	put("111111", time.Now().Add(-time.Second))
	if c := try("3.3.3.3", "111111"); c != 403 {
		t.Fatalf("지난 번호: %d", c)
	}
	if fails("3.3.3.3") != 1 {
		t.Fatalf("지난 번호를 틀린 번호로 세지 않음: %d", fails("3.3.3.3"))
	}
	rc.mu.Lock()
	_, left := rc.codes["111111"]
	rc.mu.Unlock()
	if left {
		t.Fatal("지난 번호가 남음")
	}
	// 지난 번호만 다섯 번이어도 잠긴다(틀린 번호와 같은 셈)
	for i := 0; i < 4; i++ {
		code := "22222" + string(rune('0'+i))
		put(code, time.Now().Add(-time.Minute))
		if c := try("3.3.3.3", code); c != 403 {
			t.Fatalf("지난 번호 %d: %d", i, c)
		}
	}
	put("333333", time.Now().Add(time.Minute))
	if c := try("3.3.3.3", "333333"); c != 429 {
		t.Fatalf("지난 번호 다섯 번 뒤 잠기지 않음: %d", c)
	}
	// 다른 접속지의 살아 있는 번호는 그대로
	if c := try("4.4.4.4", "333333"); c != 200 {
		t.Fatalf("다른 곳의 살아 있는 번호: %d", c)
	}
}
