package main

// 디스패처 입력 힌트(12/6 S38c, 전략 R-15 제안). 지난 요청 비교에서 세 모델이 같은 글을 놓쳤다
// (「계획 A안 · server/README.md …」를 기본 프로젝트로). 모델보다 입력 문제로 보고, 모델을 부르기 전에
// 요청 글에서 프로젝트와 정확히 맞는 것을 찾아 hints로 넣는다. 바로 보내지는 않는다(사용자가 다른 프로젝트를 말했을 수 있음).
//   - 경로: 글에 「/」나 「.」이 든 낱말이 그 프로젝트 폴더 안에 실제로 있으면(server/README.md, ~/dev/Railpunch/web 등)
//   - 폴더 이름·프로젝트 이름·id·낱말(keywords)이 낱말 경계로 맞으면
//   - 폴더 맨 위 항목 이름(4자 이상, 흔한 이름 빼고)이 낱말로 맞으면

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

type dispatchHint struct {
	Project string   `json:"project"`
	Why     []string `json:"why"`
}

var hintTokenRe = regexp.MustCompile(`[~\p{L}\p{N}_./-]+`)

// 맨 위 항목 중 프로젝트를 가리키지 못하는 흔한 이름
var hintCommon = map[string]bool{"readme.md": true, "license": true, "makefile": true, "package.json": true, "node_modules": true,
	"docs": true, "src": true, "test": true, "tests": true, "scripts": true, "build": true, "dist": true, "public": true, "assets": true,
	"server": true, "web": true, "app": true, "lib": true, "bin": true, "config": true, "go.mod": true, "go.sum": true}

func hasWord(text, w string) bool { return len(wordSpans(text, w)) > 0 }

// wordSpans: hasWord가 맞다고 보는 자리들(소문자로 바꾼 글의 바이트 구간). 다른 프로젝트의 더 긴 일치 안에 든 짧은 일치를 가리려고 쓴다.
func wordSpans(text, w string) [][2]int {
	if len([]rune(w)) < 2 {
		return nil
	}
	var out [][2]int
	lt, lw := strings.ToLower(text), strings.ToLower(w)
	for i := 0; ; {
		j := strings.Index(lt[i:], lw)
		if j < 0 {
			return out
		}
		a, b := i+j, i+j+len(lw)
		okA := a == 0 || !isWordRune(lastRune(lt[:a]))
		// 뒤: 낱말 끝이거나, 한글 낱말 뒤(한국어는 조사가 붙는다, 「플래너에」), 아무 낱말 뒤에 한글이 바로 붙음(「blog에서」, 12/12 이지 미리보기와 같은 규칙)
		okB := b == len(lt) || !isWordRune(firstRune(lt[b:])) || unicode.Is(unicode.Hangul, lastRune(lw)) || unicode.Is(unicode.Hangul, firstRune(lt[b:]))
		if okA && okB {
			out = append(out, [2]int{a, b})
		}
		i = a + 1
	}
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}
func lastRune(s string) rune  { r := []rune(s); return r[len(r)-1] }
func firstRune(s string) rune { return []rune(s)[0] }

func dispatchHints(text string, projects []Project) []dispatchHint {
	home, _ := os.UserHomeDir()
	toks := hintTokenRe.FindAllString(text, 200)
	type ev struct {
		why   string
		spans [][2]int // 낱말 근거의 일치 자리(경로 근거는 없음)
	}
	var evs [][]ev
	var all [][3]int // 낱말 근거 일치 자리 전체 {시작, 끝, 프로젝트 차례}
	for pi, p := range projects {
		var why []ev
		addAt := func(s string, spans [][2]int) {
			for _, w := range why {
				if w.why == s {
					return
				}
			}
			if len(why) < 4 {
				why = append(why, ev{s, spans})
				for _, sp := range spans {
					all = append(all, [3]int{sp[0], sp[1], pi})
				}
			}
		}
		add := func(s string) { addAt(s, nil) }
		word := func(s, w string) {
			if sp := wordSpans(text, w); len(sp) > 0 {
				addAt(s, sp)
			}
		}
		if p.Dir != "" {
			folder := filepath.Base(p.Dir)
			for _, t := range toks {
				t = strings.Trim(t, ".")
				if !strings.ContainsAny(t, "/.") || len(t) < 3 {
					continue
				}
				cand := t
				if strings.HasPrefix(cand, "~/") {
					cand = filepath.Join(home, cand[2:])
				}
				var full string
				if filepath.IsAbs(cand) {
					full = filepath.Clean(cand)
					if full != p.Dir && !inside(p.Dir, full) {
						continue
					}
				} else {
					full = filepath.Join(p.Dir, filepath.FromSlash(cand))
					if !inside(p.Dir, full) {
						continue
					}
					if _, err := os.Stat(full); err != nil {
						continue
					}
				}
				add("경로 " + clip(t, 40))
			}
			word("폴더 이름 "+folder, folder)
			if ents, err := os.ReadDir(p.Dir); err == nil && len(ents) < 500 {
				for _, e := range ents {
					n := e.Name()
					if strings.HasPrefix(n, ".") || len([]rune(n)) < 4 || hintCommon[strings.ToLower(n)] {
						continue
					}
					word("폴더 안 "+n, n)
				}
			}
		}
		word("이름 "+p.Name, p.Name)
		word("id "+p.ID, p.ID)
		for _, k := range p.Keywords {
			word("낱말 "+k, k)
		}
		evs = append(evs, why)
	}
	// 짧은 일치가 다른 프로젝트의 더 긴 일치 안에 들면 그 근거는 뺀다(「AI비서에서」의 AI는 AI비서 프로젝트 몫, 감사 검토 F1).
	// 조사를 받으면서 생긴 경우라 특히 필요하다(「AI」 뒤의 「비」도 조사처럼 받는다).
	shadowed := func(pi int, sp [2]int) bool {
		for _, o := range all {
			if o[2] != pi && o[0] <= sp[0] && sp[1] <= o[1] && o[1]-o[0] > sp[1]-sp[0] {
				return true
			}
		}
		return false
	}
	var out []dispatchHint
	for pi, why := range evs {
		var keep []string
		for _, e := range why {
			if e.spans == nil {
				keep = append(keep, e.why)
				continue
			}
			for _, sp := range e.spans {
				if !shadowed(pi, sp) {
					keep = append(keep, e.why)
					break
				}
			}
		}
		if len(keep) > 0 {
			out = append(out, dispatchHint{projects[pi].ID, keep})
		}
	}
	return out
}
