package main

// 위키·경로 민감도 등급(4.6, 2026-12-04 밤 개인용 Only로 줄임).
//
//   - 표시(mark): 위키 노트(제목)나 프로젝트 안 경로(파일·폴더)에 등급을 붙인다.
//     위키에 전화번호·주민등록번호·이메일 같은 것이 쓰이면 서버가 표시를 제안한다(제안은 막지 않는다).
//   - 등급이 붙은 위키 노트는 봉인(암호화)해 둔다(wiki_seal.go). 혼자 써도 디스크·백업에 개인정보를 평문으로 두지 않으려고 남겼다.
//   - 역할별 열람·승인·열람 기록은 팀 기능과 함께 지웠다(태그 team-archive-2026-12).
//   - ~/.hatch/pii.json

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type PIIMark struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // wiki | path
	Project   string    `json:"project"`
	Target    string    `json:"target"` // 위키 제목 또는 프로젝트 안 상대 경로
	By        string    `json:"by"`
	At        time.Time `json:"at"`
	Suggested bool      `json:"suggested,omitempty"` // 서버가 제안한 것(확인 전에는 봉인하지 않음)
	Why       string    `json:"why,omitempty"`
	Level     string    `json:"level,omitempty"` // internal | restricted | pii (비면 pii: 4.6 전 표시)
}

// 민감도 등급. 일반(표시 없음) < 내부 < 제한 < 개인정보.
var levelRank = map[string]int{"": 3, "internal": 1, "restricted": 2, "pii": 3}
var levelLabel = map[string]string{"internal": "내부", "restricted": "제한", "pii": "개인정보", "": "개인정보"}

func (mk *PIIMark) level() string {
	if mk.Level == "" {
		return "pii"
	}
	return mk.Level
}

type PII struct {
	mu    sync.Mutex
	path  string
	Marks []PIIMark `json:"marks"`
}

func loadPII(state string) *PII {
	p := &PII{path: filepath.Join(state, "pii.json")}
	if b, err := os.ReadFile(p.path); err == nil {
		_ = json.Unmarshal(b, p)
	}
	return p
}

func (p *PII) saveLocked() {
	b, _ := json.MarshalIndent(p, "", "  ")
	tmp := p.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, p.path)
	}
}

func cleanRel(rel string) string {
	rel = filepath.ToSlash(filepath.Clean("/" + strings.TrimSpace(rel)))
	return strings.TrimPrefix(rel, "/")
}

// markFor: 그 대상에 걸린 표시(확인된 것만). 경로는 폴더 표시가 그 아래 파일에도 걸린다.
func (p *PII) markFor(kind, project, target string) *PIIMark {
	if p == nil {
		return nil
	}
	if kind == "path" {
		target = cleanRel(target)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.Marks {
		m := &p.Marks[i]
		if m.Suggested || m.Kind != kind || m.Project != project {
			continue
		}
		if m.Target == target || (kind == "path" && (m.Target == "" || strings.HasPrefix(target, m.Target+"/"))) {
			c := *m
			return &c
		}
	}
	return nil
}

// markNotes: 위키 목록에 표시 여부를 붙인다.
func (p *PII) markNotes(list []WikiNote) []WikiNote {
	if p == nil {
		return list
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range list {
		for _, m := range p.Marks {
			if m.Kind == "wiki" && m.Project == list[i].Project && m.Target == list[i].Title {
				if m.Suggested {
					list[i].PIISuggest = m.ID
				} else {
					list[i].PII, list[i].Level = m.ID, m.level()
				}
			}
		}
	}
	return list
}

var piiPatterns = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`\b\d{6}-?[1-4]\d{6}\b`), "주민등록번호 같은 숫자"},
	{regexp.MustCompile(`\b01[016789][- .]?\d{3,4}[- .]?\d{4}\b`), "휴대폰 번호"},
	{regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`), "이메일 주소"},
	{regexp.MustCompile(`\b\d{3,6}-\d{2,6}-\d{4,8}\b`), "계좌번호 같은 숫자"},
}

// scan: 위키에 쓴 글에서 개인정보처럼 보이는 것을 찾으면 표시를 제안한다.
func (p *PII) scan(project, title, body string) {
	if p == nil {
		return
	}
	why := ""
	for _, pt := range piiPatterns {
		if pt.re.MatchString(body) {
			why = pt.why
			break
		}
	}
	if why == "" {
		return
	}
	p.mu.Lock()
	for _, m := range p.Marks {
		if m.Kind == "wiki" && m.Project == project && m.Target == title {
			p.mu.Unlock()
			return
		}
	}
	p.Marks = append(p.Marks, PIIMark{ID: "pm-" + randHex(4), Kind: "wiki", Project: project, Target: title, By: "자동 감지", At: time.Now(), Suggested: true, Why: why})
	p.saveLocked()
	p.mu.Unlock()
}

// ---- API ----

// GET /api/pii: 표시 목록.
func (s *Server) piiList(w http.ResponseWriter, r *http.Request) {
	p := s.pii
	p.mu.Lock()
	defer p.mu.Unlock()
	marks := append([]PIIMark{}, p.Marks...)
	writeJSON(w, map[string]any{"marks": marks})
}

// POST /api/pii/marks {kind, project, target, level}: 표시 붙이기·등급 바꾸기.
// POST /api/pii/marks/{id}/confirm: 제안을 표시로. DELETE /api/pii/marks/{id}: 표시 떼기.
func (s *Server) piiMark(w http.ResponseWriter, r *http.Request) {
	p := s.pii
	who := s.ownerName()
	id := r.PathValue("id")
	switch {
	case r.Method == http.MethodPost && id == "":
		var in struct{ Kind, Project, Target, Level string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil || (in.Kind != "wiki" && in.Kind != "path") {
			http.Error(w, "요청 형식이 올바르지 않습니다", 400)
			return
		}
		if in.Kind == "path" {
			in.Target = cleanRel(in.Target)
		}
		if in.Level == "" {
			in.Level = "pii"
		}
		if _, ok := levelRank[in.Level]; !ok {
			http.Error(w, "등급은 internal·restricted·pii 중에서 고릅니다", 400)
			return
		}
		p.mu.Lock()
		var out *PIIMark
		for i, mk := range p.Marks {
			if mk.Kind == in.Kind && mk.Project == in.Project && mk.Target == in.Target {
				p.Marks[i].Suggested, p.Marks[i].Level = false, in.Level
				c := p.Marks[i]
				out = &c
				break
			}
		}
		if out == nil {
			mk := PIIMark{ID: "pm-" + randHex(4), Kind: in.Kind, Project: in.Project, Target: clip(in.Target, 300), By: who, At: time.Now(), Level: in.Level}
			p.Marks = append(p.Marks, mk)
			out = &mk
		}
		p.saveLocked()
		p.mu.Unlock()
		if out.Kind == "wiki" {
			if err := s.wiki.seal(out.Project, out.Target, out.level()); err != nil && !os.IsNotExist(err) {
				log.Printf("노트 봉인 실패 %s/%s: %v", out.Project, out.Target, err)
			}
		}
		s.audit.log(actorOf(r), "pii-mark", in.Project+"/"+in.Target, in.Level)
		writeJSON(w, out)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/confirm"):
		p.mu.Lock()
		defer p.mu.Unlock()
		for i := range p.Marks {
			if p.Marks[i].ID == id {
				p.Marks[i].Suggested = false
				p.Marks[i].By = who
				p.saveLocked()
				mk := p.Marks[i]
				if mk.Kind == "wiki" {
					go func() { _ = s.wiki.seal(mk.Project, mk.Target, mk.level()) }()
				}
				writeJSON(w, mk)
				return
			}
		}
		http.Error(w, "없는 표시입니다", 404)
	case r.Method == http.MethodDelete:
		p.mu.Lock()
		keep := p.Marks[:0]
		var gone *PIIMark
		for _, mk := range p.Marks {
			if mk.ID == id {
				c := mk
				gone = &c
				continue
			}
			keep = append(keep, mk)
		}
		p.Marks = keep
		p.saveLocked()
		p.mu.Unlock()
		if gone != nil {
			if gone.Kind == "wiki" {
				_ = s.wiki.unseal(gone.Project, gone.Target)
			}
			s.audit.log(actorOf(r), "pii-unmark", gone.Project+"/"+gone.Target, "")
		}
		writeJSON(w, map[string]bool{"ok": true})
	default:
		http.Error(w, "모르는 요청입니다", 405)
	}
}
