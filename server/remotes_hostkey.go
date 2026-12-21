package main

// 서버 키 이어받기(1.3.0, R-18 안 b·R-09 결정·R-25 감사 조건).
//   - 원격지를 만들거나(복제·새 등록·ssh config 가져오기) 주소를 바꾸거나 다시 확인할 때, 같은 known_hosts 열쇠
//     (khAddrVia: 주소·포트·점프 원격지 id)를 쓰는 「서명이 맞고 승인된」 다른 원격지의 지문이 known_hosts의
//     승인된 줄과도 같으면 그 지문을 이어받는다. 하나라도 어긋나면 「확인 필요」로 남긴다.
//     known_hosts는 서명 밖 파일이라 그것만 근거로 채우지 않는다(밖에서 심은 줄이 서명된 기록으로 세탁되지 않게).
//   - 여러 원격지가 한 줄을 쓰므로, 옛 줄 지우기는 같은 열쇠를 쓰는 다른 원격지가 없을 때만 한다.
//   - known_hosts 읽기(khMu)는 rs.mu 밖에서 한다(① 승인은 khMu를 놓은 뒤 rs.mu를 잡는다. 순서를 엇갈리지 않게).

import "log"

// remoteKnownFPFn: 그 열쇠의 known_hosts 승인 지문(① sshHostKeyFP). 시험이 바꾼다.
var remoteKnownFPFn = sshHostKeyFP

func entryKH(e *remoteEntry) string { return khAddrVia(e.Host, e.Port, e.Jump) }

// approvedSiblingLocked: e와 같은 열쇠를 쓰는 다른 원격지 가운데 서명이 맞고 지문 fp로 승인된 것이 있나.
func (rs *Remotes) approvedSiblingLocked(key []byte, e *remoteEntry, fp string) bool {
	k := entryKH(e)
	for _, x := range rs.list {
		if x.ID != e.ID && !x.NeedsHostKey && x.HostKeyFP == fp && entryKH(x) == k && remoteVerified(key, x) {
			return true
		}
	}
	return false
}

// khSharedLocked: 열쇠 k를 id 말고 서명이 맞는 다른 원격지가 쓰나(쓰면 그 줄을 지우지 않는다).
// 서명이 깨진 항목은 세지 않는다: 목록 파일에 가짜 항목을 넣어 「잊기」를 막지 못하게(⑥ 참고).
func (rs *Remotes) khSharedLocked(key []byte, k, id string) bool {
	for _, x := range rs.list {
		if x.ID != id && entryKH(x) == k && remoteVerified(key, x) {
			return true
		}
	}
	return false
}

// inheritHostKey: 저장된 id 항목이 서버 키 확인을 기다리면, 조건이 맞을 때 지문을 이어받아 다시 서명한다.
// 이어받았으면 true. 실패는 「확인 필요」로 남길 뿐이다.
func (s *Server) inheritHostKey(id string) bool {
	if remoteKnownFPFn == nil {
		return false
	}
	key, err := s.remotes.signKey()
	if err != nil {
		return false
	}
	rs := s.remotes
	rs.mu.Lock()
	e := rs.find(id)
	if e == nil || rs.broken || e.HostKeyFP != "" || !e.NeedsHostKey || !remoteVerified(key, e) {
		rs.mu.Unlock()
		return false
	}
	host, port, jump := e.Host, e.Port, e.Jump
	rs.mu.Unlock()
	fp, ok := remoteKnownFPFn(host, port, jump) // khMu: rs.mu 밖에서
	if !ok || fp == "" {
		return false
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	e = rs.find(id)
	if e == nil || rs.broken || e.Host != host || e.Port != port || e.Jump != jump || e.HostKeyFP != "" || !e.NeedsHostKey ||
		!remoteVerified(key, e) || !rs.approvedSiblingLocked(key, e, fp) {
		return false
	}
	old := *e
	e.HostKeyFP, e.NeedsHostKey = fp, false
	e.Mac = remoteSig(key, e)
	if err := rs.saveLocked(); err != nil {
		*e = old
		log.Printf("원격지 %s: 이어받은 서버 키를 저장하지 못했습니다: %v", id, err)
		return false
	}
	return true
}

// viewOf: 지금 항목의 화면 값(이어받기 뒤 응답용).
func (s *Server) remoteViewOf(id string) (remoteView, bool) {
	key, err := s.remotes.signKey()
	if err != nil {
		return remoteView{}, false
	}
	rs := s.remotes
	rs.mu.Lock()
	defer rs.mu.Unlock()
	e := rs.find(id)
	if e == nil {
		return remoteView{}, false
	}
	return rs.viewLocked(key, e), true
}
