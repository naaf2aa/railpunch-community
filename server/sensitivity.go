package main

// 4.6 정보 흐름(개인용 Only 뒤 남긴 부분):
//   - 세션이 등급 자료(위키 노트 MCP 읽기, 표시된 경로 읽기)를 보면 그 표시 번호를 세션의 Seen에 남긴다.
//   - Seen은 퍼진다: 세션 메시지를 받은 세션, 맡긴 일의 결과를 받은 세션, 검토 세션은 보낸 쪽의 Seen을 이어받는다.
//   - Seen이 있는 세션이 쓴 위키 노트(보관 요약 포함)는 본 자료 중 가장 높은 등급이 자동으로 붙고 봉인된다.
//   - 역할별로 터미널·문서를 막던 검사(readGate)는 팀 기능과 함께 지웠다.

import (
	"log"

	"path/filepath"
	"strings"
	"time"
)

func (p *PII) markByID(id string) *PIIMark {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.Marks {
		if p.Marks[i].ID == id {
			c := p.Marks[i]
			return &c
		}
	}
	return nil
}

func addSeen(dst []string, ids ...string) []string {
	for _, id := range ids {
		dup := false
		for _, x := range dst {
			dup = dup || x == id
		}
		if !dup && id != "" {
			dst = append(dst, id)
		}
	}
	return dst
}

// taint: 세션이 등급 자료를 봤다고 남긴다.
func (sess *Session) taint(ids ...string) {
	if len(ids) == 0 {
		return
	}
	sess.mu.Lock()
	sess.Seen = addSeen(sess.Seen, ids...)
	sess.mu.Unlock()
}

// maxLevel: 본 자료 중 가장 높은 등급("": 없음).
func (s *Server) maxLevel(seen []string) string {
	best := ""
	for _, id := range seen {
		if mk := s.pii.markByID(id); mk != nil && !mk.Suggested && (best == "" || levelRank[mk.level()] > levelRank[best]) {
			best = mk.level()
		}
	}
	return best
}

// autoMark: 등급 자료를 본 세션이 쓴 노트에 그 등급을 붙이고 봉인한다(이미 더 높으면 그대로).
func (s *Server) autoMark(project, title string, seen []string, by string) {
	lv := s.maxLevel(seen)
	if lv == "" {
		return
	}
	p := s.pii
	p.mu.Lock()
	var cur *PIIMark
	for i := range p.Marks {
		if mk := &p.Marks[i]; mk.Kind == "wiki" && mk.Project == project && mk.Target == title {
			cur = mk
		}
	}
	if cur == nil {
		p.Marks = append(p.Marks, PIIMark{ID: "pm-" + randHex(4), Kind: "wiki", Project: project, Target: title, By: by, At: time.Now(), Level: lv, Why: "등급 자료를 읽은 세션이 쓴 노트(자동)"})
	} else if cur.Suggested || levelRank[cur.level()] < levelRank[lv] {
		cur.Suggested, cur.Level = false, lv
		if cur.Why == "" {
			cur.Why = "등급 자료를 읽은 세션이 쓴 노트(자동)"
		}
	} else {
		lv = cur.level()
	}
	p.saveLocked()
	p.mu.Unlock()
	if err := s.wiki.seal(project, title, lv); err != nil {
		log.Printf("자동 등급 봉인 실패 %s/%s: %v", project, title, err)
	}
}

// pathTaint: Claude·Codex 도구가 연 파일이 표시된 경로면 세션에 남긴다(PostToolUse의 tool_input).
func (s *Server) pathTaint(sess *Session, toolInput map[string]any) {
	sn := sess.snapshot()
	dir := sn.Dir
	if dir == "" {
		return
	}
	for _, k := range []string{"file_path", "path", "notebook_path"} {
		v, _ := toolInput[k].(string)
		if v == "" {
			continue
		}
		if !filepath.IsAbs(v) {
			v = filepath.Join(dir, v)
		}
		rel, err := filepath.Rel(dir, filepath.Clean(v))
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if mk := s.pii.markFor("path", sn.Project, filepath.ToSlash(rel)); mk != nil {
			sess.taint(mk.ID)
		}
	}
	// Codex: apply_patch 패치 머리줄·셸 명령 글 안 경로(codex_taint.go). 도구 이름이 아니라 입력 칸으로 본다
	if texts, wd := codexTexts(toolInput); len(texts) > 0 {
		sess.taint(codexTaintIDs(s.pii.codexPathMarks(sn.Project), dir, wd, texts)...)
	}
}

// sealExisting: 4.6 전에 붙인 표시(개인정보)의 노트도 봉인한다. 서버가 켜질 때 한 번.
func (s *Server) sealExisting() {
	s.pii.mu.Lock()
	marks := append([]PIIMark(nil), s.pii.Marks...)
	s.pii.mu.Unlock()
	n := 0
	for i := range marks {
		mk := &marks[i]
		if mk.Kind != "wiki" || mk.Suggested {
			continue
		}
		raw, err := s.wiki.tree().read(s.wiki.path(mk.Project, mk.Target))
		if err != nil || isSealed(string(raw)) {
			continue
		}
		if s.wiki.seal(mk.Project, mk.Target, mk.level()) == nil {
			n++
		}
	}
	if n > 0 {
		log.Printf("등급 노트 %d개를 봉인했습니다", n)
	}
}

// renameWiki: 노트를 옮기면 표시도 따라간다.
func (p *PII) renameWiki(project, from, to string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := false
	for i := range p.Marks {
		if mk := &p.Marks[i]; mk.Kind == "wiki" && mk.Project == project && mk.Target == from {
			mk.Target, changed = to, true
		}
	}
	if changed {
		p.saveLocked()
	}
}
