package main

// 「Chrome 켜기」(1.2.0, 사용자 결정 12/10): 새 요청·다시 열기에서 claude --chrome(Claude in Chrome)으로 연다. 기본 꺼짐.
// 브라우저를 다루는 힘이라 이 Mac 화면(주 토큰·쿠키, actorOf == "mac")만 켤 수 있다.
//   - 휴대폰·주인 Mac 링크(device:…)가 켜려 하면 403 chrome-mac-only.
//   - ⑦ 휴대폰 경유는 주인의 phoneCreateKeys(아는 칸만)에서 이 칸이 빠지고, 일꾼에서는 actor가 device라 위와 같이 막힌다.
//   - 「알아서」(디스패처)는 웹이 이 Mac 화면으로 /api/sessions를 부르므로 actor로는 가를 수 없다. meta에 dispatch가 있으면 버린다.
//   - Codex·셸은 칸을 무시한다.
// 세션 상태 chrome: true, audit session-chrome(create|reopen). boundary(--strict-mcp-config)에서도 인자는 같이 붙는다.

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"
)

const chromeArg = "--chrome"

// chromeWanted: 켤지(on)와 거절 code. 거절이면 on은 false.
func chromeWanted(r *http.Request, want bool, agent string, meta json.RawMessage) (on bool, code string) {
	if !want || agent != "claude" {
		return false, ""
	}
	if actorOf(r) != "mac" {
		return false, "chrome-mac-only"
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(meta, &m) == nil {
		if _, ok := m["dispatch"]; ok {
			log.Printf("「알아서」로 연 세션이라 Chrome 켜기를 버립니다")
			return false, ""
		}
	}
	return true, ""
}

// startSessionFn: 새 세션·다시 열기가 프로그램을 띄우는 길(시험에서 인자만 받아 보고 가짜 터미널로 바꾼다).
var startSessionFn = startSession

// POST /api/sessions/{id}/relaunch {"chrome":bool} → {"id": 새 번호, "from": 옛 번호, "shelf": 보관 항목}
// 「Chrome 켜고 다시 열기…」(기획 12/10): 쉬는 중이거나 끝난 살아 있는 Claude 세션을 끝내고 보관한 뒤(대화만, 요약 없음)
// 같은 대화를 다시 열기와 같은 길(claude --resume)로 새 번호에 연다. 이 Mac 화면만(휴대폰·주인 링크 403, 경유 허용 목록에 없음).
// 일하는 중·확인 필요·줄 선 글이 있으면 409 busy. 끝내기 전에 열 수 있는지(대화 번호·프로젝트·폴더)를 먼저 본다.
func (s *Server) relaunchSession(w http.ResponseWriter, r *http.Request) {
	if actorOf(r) != "mac" {
		writeCode(w, 403, "chrome-mac-only", "Chrome 켜고 다시 열기는 이 Mac 화면에서만 할 수 있습니다", nil)
		return
	}
	sess := s.get(r.PathValue("id"))
	if sess == nil {
		writeCode(w, 404, "not-found", "없는 세션입니다", nil)
		return
	}
	if !s.easyNotShelf(w, sess) { // 다시 열기는 옛 세션을 보관함에 넣는다: 이지 비서는 막음(easy.go)
		return
	}
	var in struct {
		Chrome bool `json:"chrome"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in)
	sn := sess.snapshot()
	if sn.Agent != "claude" || sn.ClaudeSID == "" {
		writeCode(w, 400, "no-conversation", "이어 열 Claude 대화가 없습니다", nil)
		return
	}
	if done := sn.Exited || sn.Ended; !done && (sn.State != "idle" || len(sn.Pending) > 0) {
		writeCode(w, 409, "busy", "쉬는 중이거나 끝난 세션만 다시 열 수 있습니다", nil)
		return
	}
	if s.projects.IsDeleted(sn.Project) {
		writeCode(w, 400, "project-deleted", "지운 프로젝트의 세션은 다시 열 수 없습니다", nil)
		return
	}
	dir := sn.Dir
	if dir == "" {
		d, err := s.projects.Dir(sn.Project)
		if err != nil {
			writeCode(w, 400, "no-dir", err.Error(), nil)
			return
		}
		dir = d
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		writeCode(w, 400, "no-dir", "프로젝트 폴더가 없습니다", nil)
		return
	}
	// 여기서부터 옛 세션을 끝낸다(보관하기와 같은 길, 대화만 남김)
	if !sess.claimShelf() {
		writeCode(w, 409, "busy", "이미 정리 중인 세션입니다", nil)
		return
	}
	to := sess.claimReply()
	if !sn.Exited {
		sess.kill()
		time.Sleep(300 * time.Millisecond)
	}
	s.gitAutoPush(sess)
	it := itemFrom(sess)
	it.Status, it.Keep, it.Building, it.Lang, it.BuildAt = "archived", "transcript", true, langOf(r), time.Now()
	s.shelf.mu.Lock()
	s.shelf.items = append(s.shelf.items, it)
	s.shelf.saveLocked()
	s.shelf.mu.Unlock()
	s.removeSession(sess.ID) // 보관함에 넣기 전에는 다른 발권이 이 번호를 가져갈 수 없다
	if to != "" {
		go s.noticeAfterArchive(sess, to, byWho(actorOf(r))+"다시 엶", it.ID, 3*time.Minute)
	}
	s.startBuild(it, "", it.Lang)
	ns, err := s.reopen(r, it, in.Chrome, "relaunch "+it.ID)
	if err != nil { // 옛 세션은 보관함에 있다(보관함 [다시 열기]로 이어 열 수 있음)
		writeCode(w, 500, "start-failed", err.Error(), map[string]any{"shelf": it.ID})
		return
	}
	log.Printf("세션 다시 엶 %s → %s (chrome %v)", it.ID, ns.ID, in.Chrome)
	writeJSON(w, map[string]any{"id": ns.ID, "from": it.ID, "shelf": it.public(), "session": ns.snapshot()})
}
