package main

// 1.3.0 원격지 목록과 ① SSH·③ 관문을 잇는 자리(설계/1.3.0 원격지 목록).
// 컴파일 순서가 서로 묶이지 않게 ①·③은 자기 파일 init()에서 아래 변수를 채운다.
// 비어 있으면: 열기 501 ssh-unavailable, 휴대폰 열기 꺼짐(403 phone-ssh-off), 호스트 키 줄 지우기는 건너뜀.

import "net/http"

// route: ①·③이 내는 경로. 등록은 main.go 한 곳에서 하고, 모두 s.auth로 감싼다(권한 검사는 각 핸들러 안).
type route struct {
	Pattern string
	H       http.HandlerFunc
}

// RemoteTarget: 서명이 맞는 원격지 항목만 ①에 넘긴다.
// Dir는 날것(①이 `cd -- '<dir>'`로 감쌈), Cmd는 최종 명령(시작 명령, 없으면 claude·codex, 셸이면 빈 값 = 로그인 셸).
// Project가 비면 ①이 기본 프로젝트를 쓴다. Auth: railpunch(기본) | agent | both | se(이 Mac의 Secure Enclave 키만).
type RemoteTarget struct {
	ID, Name, Host string
	Port           int
	User           string
	Dir, Cmd       string
	Agent          string
	Auth           string
	HostKeyFP      string
	Project        string
	Jump           *RemoteTarget // 점프 홉(깊이 1: Jump.Jump는 늘 nil, Dir·Cmd 비움). 없으면 nil
}

var (
	remoteOpenFn          func(s *Server, r *http.Request, t RemoteTarget) (sessionID string, err error) // ① sshOpen
	remoteForgetHostKeyFn func(host string, port int, via string) error                                  // ① sshForgetHostKey(via = 점프 원격지 id, 없으면 "")
	remoteGatePassFn      func(s *Server, r *http.Request, kind string, action []byte) error             // ③ gatePass
	remoteGateIsOff       func(err error) bool                                                           // ③ errors.Is(err, errGateOff)
	remoteRouteFns        []func(s *Server) []route                                                      // ① sshRoutes, ③ gateRoutes

	remoteSetHostKeyFn   func(s *Server, id, fp string) error                     // ②가 채움(remotes.go init). ①이 Mac 화면 승인 뒤 부른다
	remoteClearHostKeyFn func(s *Server, host string, port int, via string) error // ②가 채움. ①이 Mac 화면 「저장한 서버 키 지우기」에서 known_hosts 줄보다 먼저 부른다
)

// remoteRoutes: /api/remotes 경로와 ①·③이 낸 경로 모두.
func (s *Server) remoteRoutes() []route {
	rs := []route{
		{"GET /api/remotes", s.remotesList},
		{"POST /api/remotes", s.remotesCreate},
		{"PATCH /api/remotes/{id}", s.remotesEdit},
		{"DELETE /api/remotes/{id}", s.remotesDelete},
		{"POST /api/remotes/{id}/confirm", s.remotesConfirm},
		{"POST /api/remotes/{id}/open", s.remotesOpen},
		{"GET /api/remotes/sshconfig", s.remotesSSHConfig},
		{"POST /api/remotes/import", s.remotesImport},
		{"POST /api/remote-groups", s.remoteGroupsCreate},
		{"PATCH /api/remote-groups/{id}", s.remoteGroupsEdit},
		{"DELETE /api/remote-groups/{id}", s.remoteGroupsDelete},
		{"POST /api/remote-groups/{id}/confirm", s.remoteGroupsConfirm},
		{"POST /api/remote-groups/{id}/open", s.remoteGroupsOpen},
	}
	for _, f := range remoteRouteFns {
		rs = append(rs, f(s)...)
	}
	return rs
}
