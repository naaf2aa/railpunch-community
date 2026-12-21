//go:build windows

package main

import "net/http"

// 1.3.0 ③ 원격 첨부: SSH 보관 프로세스가 유닉스에만 있어 Windows에서는 쓸 수 없다.
func init() {
	remoteRouteFns = append(remoteRouteFns, func(s *Server) []route {
		return []route{{Pattern: "POST /api/sessions/{id}/remote-attach", H: func(w http.ResponseWriter, r *http.Request) {
			writeJSONStatus(w, http.StatusNotImplemented, map[string]string{"error": "이 Mac에서는 원격 첨부를 쓸 수 없습니다", "code": "remote-attach-unsupported"})
		}}}
	})
}
