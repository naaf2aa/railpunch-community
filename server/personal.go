package main

// 개인용 Only(2026-12-04 밤 결정): 이 Mac 주인 한 사람만 쓴다. 휴대폰·아이패드도 모두 주인의 기기다.
// 팀(구성원·역할·자원 한도·계정 연결·열람 승인) 코드는 태그·브랜치 team-archive-2026-12에 보관했다.

import (
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// macUserName: 이 Mac 계정의 이름(없으면 계정 아이디). 위키 글쓴이·세션 만든 사람으로 남는다.
func macUserName() string {
	if u, err := user.Current(); err == nil {
		if n := strings.TrimSpace(u.Name); n != "" {
			return clip(n, 30)
		}
		if u.Username != "" {
			return u.Username
		}
	}
	return "Owner"
}

// ownerID: 알림 설정·앱 토큰처럼 사람별로 저장하던 값의 열쇠. 팀 기능 전과 같은 값이라 저장된 파일이 그대로 읽힌다.
const ownerID = "owner"

func (s *Server) ownerName() string { return macUserName() }

// archiveTeamFiles: 팀 기능 때 쓰던 파일을 ~/.hatch/team-archive-<날짜>/로 옮긴다(한 번만, 지우지 않음).
// 서버는 이 파일들이 없어도 개인용으로 켜진다. pii.json은 등급 표시가 남아 있어 사본만 둔다.
func archiveTeamFiles(state string) {
	move := []string{"team.json", "usage.json", "ops.json", "accounts"}
	var found []string
	for _, n := range move {
		if _, err := os.Stat(filepath.Join(state, n)); err == nil {
			found = append(found, n)
		}
	}
	if len(found) == 0 {
		return
	}
	dst := filepath.Join(state, "team-archive-"+time.Now().Format("20060102-150405"))
	if os.MkdirAll(dst, 0o700) != nil {
		return
	}
	for _, n := range found {
		_ = os.Rename(filepath.Join(state, n), filepath.Join(dst, n))
	}
	if b, err := os.ReadFile(filepath.Join(state, "pii.json")); err == nil {
		_ = os.WriteFile(filepath.Join(dst, "pii.json"), b, 0o600)
	}
}

// GET /api/me: 화면이 보여 줄 주인 이름.
// home: 화면이 폴더 경로를 ~로 줄여 보이려고 읽는 이 Mac의 홈(끝 / 없음, 12/12 ③ P3). 허브를 거친 요청(via)에는 싣지 않는다
// (위성의 홈이 허브 화면에 보이지 않게. /api/me는 via 허용 목록에도 없다).
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	// os: 이 호스트의 OS(darwin|linux|windows, 12/18 R35 B7). 휴대폰·허브 화면은 빌드 속성이 없어 이 값으로 셸 선택지와 「이 Mac」 문구를 정한다.
	// 옛 서버에는 없다(웹은 그때 빌드 속성, 없으면 Mac으로 본다).
	out := map[string]any{"name": s.ownerName(), "owner": true, "os": runtime.GOOS}
	if v, ok := r.Context().Value(viaCtxKey{}).(*viaTag); !ok || v == nil {
		if h := strings.TrimRight(s.homeDir(), "/"); h != "" {
			out["home"] = h
		}
	}
	writeJSON(w, out)
}
