package main

// Secure Enclave SSH 키 Mac 화면 API(1.3.0 ⑧). 모두 Mac 화면만(sshMacOnly) — 휴대폰·hook·MCP는 403.
//   - GET /api/ssh/key 답의 se 칸(sshSEViewNow)
//   - POST /api/ssh/se/create {presence} — 없을 때만(있으면 409 se-exists)
//   - POST /api/ssh/se/regenerate {presence} — 갈아 끼움, 옛 줄(old) 함께
// 키 덩어리는 답·로그·audit에 싣지 않는다.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"golang.org/x/crypto/ssh"
)

type sshSEView struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"` // available=false·키 못 읽음일 때: se-unavailable | se-helper-missing | keychain-denied …
	Line      string `json:"line,omitempty"`
	Public    string `json:"public,omitempty"`
	FP        string `json:"fp,omitempty"`
	Created   string `json:"created,omitempty"`
	Mac       string `json:"mac,omitempty"`
	Presence  bool   `json:"presence,omitempty"` // 서명마다 Touch ID
	Remove    string `json:"remove,omitempty"`
}

var sshSEAvailableFn = seAvailable // 시험에서 바꿔 끼운다

func sshSEKeyView(k sshSEInfo) sshSEView {
	fp := ""
	if pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.Public)); err == nil {
		fp = ssh.FingerprintSHA256(pk)
	}
	return sshSEView{
		Available: true, Line: k.line(), Public: k.Public, FP: fp, Created: k.Created, Mac: k.Mac, Presence: k.Presence,
		Remove: "원격 서버의 ~/.ssh/authorized_keys에서 「" + k.comment() + "」로 끝나는 줄을 지우면 이 Mac의 Secure Enclave 키 접속이 끊깁니다.",
	}
}

func seCodeOf(err error) string {
	var se *seError
	switch {
	case errors.As(err, &se):
		if se.Code == "se-unavailable" || se.Code == "se-helper-missing" || se.Code == "se-exists" {
			return se.Code
		}
		return seReason(err)
	case errors.Is(err, errKCDenied):
		return "keychain-denied"
	case errors.Is(err, errKCWaiting):
		return "keychain-waiting"
	case errors.Is(err, errKCUnavailable):
		return "se-unavailable"
	}
	return "se-key-invalid"
}

// sshSEViewNow: 화면 표시. SE가 없거나 도우미가 없으면 available=false와 이유.
func sshSEViewNow(state string) sshSEView {
	ok, err := sshSEAvailableFn()
	if err != nil {
		return sshSEView{Reason: seCodeOf(err)}
	}
	if !ok {
		return sshSEView{Reason: "se-unavailable"}
	}
	k, have, err := sshSEGetFn(state)
	if err != nil {
		return sshSEView{Available: true, Reason: seCodeOf(err)}
	}
	if !have {
		return sshSEView{Available: true}
	}
	return sshSEKeyView(k)
}

var (
	sshSEGetFn    = sshSEGet
	sshSECreateFn = sshSECreate
)

func (s *Server) sshSECreateH(w http.ResponseWriter, r *http.Request)     { s.sshSEMake(w, r, false) }
func (s *Server) sshSERegenerateH(w http.ResponseWriter, r *http.Request) { s.sshSEMake(w, r, true) }

func (s *Server) sshSEMake(w http.ResponseWriter, r *http.Request, replace bool) {
	if !sshMacOnly(w, r) {
		return
	}
	var req struct {
		Presence bool `json:"presence"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil && err != io.EOF {
		writeCode(w, http.StatusBadRequest, "bad-request", "요청 모양이 맞지 않습니다", nil)
		return
	}
	if ok, err := sshSEAvailableFn(); err != nil || !ok {
		code := "se-unavailable"
		if err != nil {
			code = seCodeOf(err)
		}
		writeCode(w, http.StatusConflict, code, seMessage(code), nil)
		return
	}
	k, old, err := sshSECreateFn(s.state, req.Presence, replace)
	if err != nil {
		if code := seCodeOf(err); code == "keychain-denied" || code == "keychain-waiting" {
			sshKCError(w, err)
		} else {
			writeCode(w, http.StatusConflict, code, seMessage(code), nil)
		}
		return
	}
	out := map[string]any{"se": sshSEKeyView(k)}
	if old != nil && old.Public != k.Public {
		out["old"] = sshSEKeyView(*old)
	}
	act := "ssh-se-create"
	if replace {
		act = "ssh-se-regenerate"
	}
	detail := "presence=false"
	if k.Presence {
		detail = "presence=true"
	}
	s.audit.log(actorOf(r), act, "", detail)
	writeJSON(w, out)
}
