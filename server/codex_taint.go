package main

// 「Codex를 Claude만큼」 8(1.2.0): Codex 도구가 읽거나 고친 파일도 등급 자료 표시(Seen)에 남긴다.
// Claude 도구는 file_path 칸이 있지만 Codex는 apply_patch(패치 본문)와 셸(명령 글)로 파일을 다룬다.
// 도구 이름(0.174 훅 tool_name)에 기대지 않고 입력 칸 내용으로 본다. 보수적으로: 놓치는 것보다 더 표시하는 쪽을 고른다.
//   - 패치: 「*** Add File: / Update File: / Delete File: / Move to: <경로>」 머리줄의 경로.
//   - 셸: 명령 글 안에 표시된 경로(상대·절대)나 그 파일 이름이 보이면, 낱말이 표시된 경로의 상위 폴더(., 폴더 이름)거나
//     와일드카드가 그 경로에 맞으면 표시. 프로젝트 전체 표시("")면 셸 명령 하나로도 표시.
//   - 못 막는 것(받아들인 위험): 변수·명령 치환·다른 폴더로 cd한 뒤 상대 경로를 이어 붙인 것. README 보안 표에 적는다.

import (
	"path/filepath"
	"regexp"
	"strings"
)

// codexTextKeys: Codex 도구 입력에서 명령·패치 글이 오는 칸.
var codexTextKeys = []string{"command", "cmd", "input", "patch"}

var patchHeadRe = regexp.MustCompile(`(?m)^\*\*\* (?:Add File|Update File|Delete File|Move to): *(.+?) *$`)

// codexTexts: 입력의 명령·패치 글(문자열이거나 문자열 배열이면 한 줄로 이어 붙임)과 작업 폴더(workdir·cwd).
func codexTexts(toolInput map[string]any) (texts []string, workdir string) {
	for _, k := range codexTextKeys {
		switch v := toolInput[k].(type) {
		case string:
			texts = append(texts, v)
		case []any:
			var parts []string
			for _, x := range v {
				if s, ok := x.(string); ok {
					parts = append(parts, s)
				}
			}
			texts = append(texts, strings.Join(parts, " "))
		}
	}
	for _, k := range []string{"workdir", "cwd"} {
		if s, _ := toolInput[k].(string); s != "" {
			workdir = s
		}
	}
	return texts, workdir
}

// codexPathMarks: 이 프로젝트의 확인된 경로 표시(상대 경로, ""는 프로젝트 전체).
func (p *PII) codexPathMarks(project string) []PIIMark {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []PIIMark
	for _, m := range p.Marks {
		if m.Kind == "path" && m.Project == project && !m.Suggested {
			out = append(out, m)
		}
	}
	return out
}

// codexTaintIDs: 명령·패치 글에서 닿은 표시 번호. dir은 세션 폴더, workdir은 도구가 준 작업 폴더(세션 폴더 안일 때만 씀).
func codexTaintIDs(marks []PIIMark, dir, workdir string, texts []string) []string {
	if len(marks) == 0 || len(texts) == 0 {
		return nil
	}
	base := dir
	if workdir != "" {
		w := workdir
		if !filepath.IsAbs(w) {
			w = filepath.Join(dir, w)
		}
		if rel, err := filepath.Rel(dir, filepath.Clean(w)); err == nil && !strings.HasPrefix(rel, "..") {
			base = filepath.Clean(w)
		}
	}
	var ids []string
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			continue
		}
		var rels []string // 이 글이 가리키는 프로젝트 안 상대 경로들
		heads := patchHeadRe.FindAllStringSubmatch(text, -1)
		for _, h := range heads {
			rels = append(rels, relIn(dir, base, h[1]))
		}
		shell := len(heads) == 0 // 패치가 아니면 셸 명령으로 본다(패치 본문 글은 낱말로 보지 않는다)
		if shell {
			for _, tok := range shellWords(text) {
				rels = append(rels, relIn(dir, base, tok))
			}
		}
		for _, m := range marks {
			if m.Target == "" { // 프로젝트 전체가 등급 자료
				if shell || len(heads) > 0 {
					ids = addSeen(ids, m.ID)
				}
				continue
			}
			if markTouched(m.Target, rels) || (shell && nameIn(text, m.Target)) {
				ids = addSeen(ids, m.ID)
			}
		}
	}
	return ids
}

// relIn: 낱말을 세션 폴더 기준 상대 경로로(작업 폴더 기준으로 풀어서). 폴더 밖이면 "".
func relIn(dir, base, p string) string {
	p = strings.Trim(strings.TrimSpace(p), `"'`)
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	rel, err := filepath.Rel(dir, filepath.Clean(p))
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// markTouched: 상대 경로 중 하나가 표시된 경로 자체·그 안 파일·그 상위 폴더(.)·와일드카드로 맞는지.
func markTouched(target string, rels []string) bool {
	target = cleanRel(target)
	for _, r := range rels {
		if r == "" {
			continue
		}
		if strings.ContainsAny(r, "*?[") && globTouches(r, target) {
			return true
		}
		if r == "." || r == target || strings.HasPrefix(r, target+"/") || strings.HasPrefix(target, r+"/") {
			return true
		}
	}
	return false
}

// globTouches: 와일드카드를 마디마다 표시 경로에 맞춰 본다. 짧은 쪽 길이까지 모두 맞으면 닿음
// (mem*/*.csv는 members 폴더 표시에, * 는 무엇에나, *.txt는 members에 안 닿음). 잘못된 패턴은 닿음으로 친다(보수적).
func globTouches(pattern, target string) bool {
	ps, ts := strings.Split(pattern, "/"), strings.Split(target, "/")
	for i := 0; i < len(ps) && i < len(ts); i++ {
		if ps[i] == "**" {
			return true
		}
		ok, err := filepath.Match(ps[i], ts[i])
		if err != nil {
			return true
		}
		if !ok {
			return false
		}
	}
	return true
}

// nameIn: 명령 글에 표시 경로의 파일 이름이 낱말로 보이는지(cd한 뒤 이름만 쓴 경우). 너무 짧은 이름(3자 미만)은 보지 않는다.
func nameIn(text, target string) bool {
	name := filepath.Base(target)
	if len([]rune(name)) < 3 {
		return false
	}
	for _, w := range shellWords(text) {
		if filepath.Base(w) == name {
			return true
		}
	}
	return false
}

// shellWords: 명령 글을 낱말로 자른다(따옴표 안 공백은 보존하지 않고 잘라도 됨: 보수적으로 더 많이 맞추는 쪽).
func shellWords(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', ';', '|', '&', '<', '>', '(', ')', '`', '"', '\'', '=', ',', '{', '}':
			return true
		}
		return false
	})
}
