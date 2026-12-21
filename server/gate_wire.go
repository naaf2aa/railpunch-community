package main

// 1.3.0 ③ 관문 ↔ ② 원격지 연결(② remotes_hooks.go의 함수 변수). main.go에 ③ 줄을 두지 않는다.

import (
	"errors"
	"net/http"
)

func init() {
	remoteGatePassFn = func(s *Server, r *http.Request, kind string, action []byte) error { return s.gatePass(r, kind, action) }
	remoteGateIsOff = func(e error) bool { return errors.Is(e, errGateOff) }
	remoteRouteFns = append(remoteRouteFns, (*Server).gateRoutes)
	gateDescribers["ssh-open"] = (*Server).remoteActionText
	gateDescribers["ssh-open-group"] = (*Server).remoteGroupActionText
}
