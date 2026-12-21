package main

// 위키 고정(12/5 S12 ②, 위키 첫 화면 A: 고정·최근). 고정은 기기 공통이라 서버에 둔다(~/.hatch/wiki-pins.json).
// 「최근」은 목록이 이미 updated(파일 수정 시각) 새것 순이다. 옮기기·이름 바꾸기는 고정을 따라 옮기고, 지우면 뺀다.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type wikiPins struct {
	mu   sync.Mutex
	path string
	M    map[string]map[string]time.Time `json:"pins"` // 프로젝트 → 제목 → 고정한 때
}

func loadWikiPins(state string) *wikiPins {
	p := &wikiPins{path: filepath.Join(state, "wiki-pins.json"), M: map[string]map[string]time.Time{}}
	if b, err := os.ReadFile(p.path); err == nil {
		_ = json.Unmarshal(b, p)
		if p.M == nil {
			p.M = map[string]map[string]time.Time{}
		}
	}
	return p
}

func (p *wikiPins) saveLocked() {
	if p.path == "" {
		return
	}
	b, _ := json.MarshalIndent(p, "", "  ")
	_ = writeFileAtomic(p.path, b, 0o600)
}

func (p *wikiPins) set(project, title string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		if p.M[project] == nil {
			p.M[project] = map[string]time.Time{}
		}
		if _, ok := p.M[project][title]; !ok {
			p.M[project][title] = time.Now()
		}
	} else {
		delete(p.M[project], title)
	}
	p.saveLocked()
}

func (p *wikiPins) pinnedAt(project, title string) (time.Time, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t, ok := p.M[project][title]
	return t, ok
}

func (p *wikiPins) rename(project, from, to string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t, ok := p.M[project][from]; ok {
		delete(p.M[project], from)
		p.M[project][to] = t
		p.saveLocked()
	}
}

// mark: 목록에 pinned·pinnedAt을 붙인다.
func (p *wikiPins) mark(list []WikiNote) []WikiNote {
	for i := range list {
		if t, ok := p.pinnedAt(list[i].Project, list[i].Title); ok {
			list[i].Pinned, list[i].PinnedAt = true, &t
		}
	}
	return list
}

// POST /api/wiki/{project}/{title}/pin {"on":bool}
func (s *Server) wikiPin(w http.ResponseWriter, r *http.Request) {
	project, title := r.PathValue("project"), r.PathValue("title")
	var in struct{ On bool }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	n, err := s.wiki.read(project, title)
	if err != nil && in.On {
		http.Error(w, err.Error(), 404)
		return
	}
	if err == nil {
		title = n.Title
	}
	s.pins.set(project, title, in.On)
	s.audit.log(actorOf(r), map[bool]string{true: "wiki-pin", false: "wiki-unpin"}[in.On], project+"/"+title, "")
	writeJSON(w, map[string]any{"ok": true, "pinned": in.On})
}

// writeFileAtomic: 임시 파일에 쓰고 바꿔 끼운다(쓰다가 꺼져도 반쪽 파일이 남지 않게).
func writeFileAtomic(path string, b []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
