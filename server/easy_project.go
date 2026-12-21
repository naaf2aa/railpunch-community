package main

// 이지 「새 프로젝트 만들기」 카드(1.4.1, 사용자 12/13 밤 「응」, 개발총괄 계약).
//   - 비서가 railpunch_ask에 newProject를 주면 서버가 이름을 미리 보고(folderName·같은 이름 프로젝트·같은 이름 폴더) 선택지 끝에
//     「새 프로젝트 『{이름}』 만들기」를 붙인다. SessionAsk.create{name, choice, dir}.
//   - 사람이 그 줄을 고르면(ask/answer, name으로 이름을 고칠 수 있음) 답을 넣기 전에 Registry.Create로 root(~/dev) 아래 새 폴더를 만든다.
//     비서 혼자는 만들 수 없다. 있는 폴더 고르기는 없다(이지).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const easyProjNameMax = 40 // 선택지 글(60자) 안에 들어가게

// askCreate: 새 프로젝트 만들기 줄.
type askCreate struct {
	Name   string `json:"name"`   // 비서가 권한 이름
	Choice int    `json:"choice"` // 그 선택지 번호(0부터)
	Dir    string `json:"dir"`    // 만들 경로(보이는 꼴, 홈은 ~): Finder에서 찾을 수 있게
}

// easyProjCheck: 새 프로젝트 이름을 미리 본다. 돌려주는 code는 bad-name | project-exists.
func (s *Server) easyProjCheck(name string) (clean, dir, code string, err error) {
	n, err := folderName(name)
	if err == nil && utf8.RuneCountInString(n) > easyProjNameMax {
		err = fmt.Errorf("프로젝트 이름은 %d자까지입니다", easyProjNameMax)
	}
	if err != nil {
		return "", "", "bad-name", err
	}
	r := s.projects
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.list {
		if p.DeletedAt == nil && strings.EqualFold(p.Name, n) {
			return "", "", "project-exists", fmt.Errorf("'%s' 프로젝트가 이미 있습니다", n)
		}
	}
	full := filepath.Join(r.root, n)
	if _, err := os.Lstat(full); err == nil { // 있는 폴더를 말없이 프로젝트로 삼지 않는다
		return "", "", "project-exists", fmt.Errorf("'%s' 폴더가 이미 있습니다", n)
	}
	show := full
	if r.home != "" && strings.HasPrefix(full, r.home+string(filepath.Separator)) {
		show = "~" + strings.TrimPrefix(full, r.home)
	}
	return n, show, "", nil
}

// easyProjLabel: 선택지 글.
func easyProjLabel(name string) string { return "새 프로젝트 『" + name + "』 만들기" }

// easyProjCreate: 사람이 만들기 줄을 골랐을 때. 이름을 다시 보고 만든다.
func (s *Server) easyProjCreate(name string) (Project, string, error) {
	n, _, code, err := s.easyProjCheck(name)
	if err != nil {
		return Project{}, code, err
	}
	p, err := s.projects.Create(newProject{Name: n})
	if err != nil {
		if strings.Contains(err.Error(), "이미") {
			return Project{}, "project-exists", err
		}
		return Project{}, "create-failed", err
	}
	return p, "", nil
}
