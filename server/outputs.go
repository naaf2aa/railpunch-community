package main

// 세션 산출물(12/7 S47). 세션 출력과 작업 폴더에서 「이 세션이 만든 것」을 모은다.
//   - 종류: artifact(Claude 아티팩트) | pr(GitHub·GitLab·Bitbucket 병합 요청) | deploy(배포 주소) | file(세션 폴더 안 결과 파일).
//   - 기준은 README 「산출물」 표와 outputs_test.go가 고정한다.
//   - 비밀 막기: 주소의 userinfo가 있으면 버리고, 쿼리·조각(#)은 떼고 저장한다. 배포 주소에 토큰처럼 보이는 경로 조각
//     (영숫자·-·_ 40자 이상)이 있으면 버린다. 로그에 주소 원문을 남기지 않는다.
//   - 한도: 종류마다 최근 20개, 같은 주소·경로는 하나(시각만 갱신), 전체 50개.
//   - 옛 Session.Artifacts는 읽을 때 Outputs(kind artifact)로 옮긴다. API에는 둘 다 한동안 싣는다(웹 W69 뒤 Artifacts 정리).

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Output struct {
	Kind  string    `json:"kind"`            // artifact | pr | deploy | file
	URL   string    `json:"url,omitempty"`   // artifact·pr·deploy
	Path  string    `json:"path,omitempty"`  // file: 세션 폴더 기준 상대 경로(/로 나눔)
	Title string    `json:"title,omitempty"` // 있으면(PR 번호 등)
	At    time.Time `json:"at"`
}

const (
	outPerKind  = 20
	outTotal    = 50
	outFileMax  = 50 << 20
	outTailSize = 600 // 배포 신호를 앞 2줄까지 보려고 남기는 출력 꼬리
)

var (
	prRe = regexp.MustCompile(`https://(?:github\.com/[\w.-]+/[\w.-]+/pull/\d+|[\w.-]+/(?:[\w.-]+/)+-/merge_requests/\d+|bitbucket\.org/[\w.-]+/[\w.-]+/pull-requests/\d+)`)
	// 주소 후보: 공백·따옴표·꺾쇠·괄호에서 끊는다. 끝의 문장 부호는 trimURL이 뗀다
	httpsRe     = regexp.MustCompile("https://[^\\s\"'<>()\\[\\]{}`|\\\\^]+")
	deploySigRe = regexp.MustCompile(`(?i)(\bdeployed\b|\bpublished\b|\bproduction:|\bpreview:|deployment complete|배포)`)
	tokenSegRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{40,}$`)
	fileRe      = regexp.MustCompile(`(?i)[\w\-.~/가-힣]+\.(?:html|pdf|png|jpe?g|gif|webp|svg)\b`)
	// docRe: 이지 세션(비서·비서가 연 작업 세션)에서만 더 잡는 문서 꼴(개발총괄 12/13 밤). 개발 세션 출력에는 .md 경로가 수없이 나와 넣지 않는다
	docRe     = regexp.MustCompile(`(?i)[\w\-.~/가-힣]+\.(?:md|txt|docx|xlsx|pptx|csv)\b`)
	lineSplit = regexp.MustCompile(`\r\n|\r|\n`)
)

// 배포 플랫폼 호스트(이 호스트들의 하위 주소는 신호 없이도 배포로 본다)
var deployHosts = []string{"workers.dev", "pages.dev", "vercel.app", "netlify.app", "fly.dev", "github.io", "onrender.com", "railway.app"}

func isDeployHost(h string) bool {
	for _, d := range deployHosts {
		if strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// 배포로 보지 않는 호스트(다른 종류로 잡거나 문서·코드 저장소라 결과물이 아님)
func notDeployHost(h string) bool {
	switch h {
	case "claude.ai", "github.com", "gitlab.com", "bitbucket.org", "railpun.ch", "www.railpun.ch":
		return true
	}
	return false
}

// trimURL: 주소 끝에 붙은 문장 부호를 뗀다.
func trimURL(u string) string {
	return strings.TrimRight(u, ".,;:!?*'\"")
}

// cleanURL: 저장할 모양(https, userinfo 없음, 쿼리·조각 뗌). 못 쓰면 빈 값.
func cleanURL(raw string, deploy bool) string {
	u, err := url.Parse(trimURL(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
	u.Host = strings.ToLower(u.Host)
	if deploy {
		for _, seg := range strings.Split(u.Path, "/") {
			if tokenSegRe.MatchString(seg) {
				return ""
			}
		}
	}
	return strings.TrimRight(u.String(), "/")
}

func hasOutput(list []Output, kind, u string) bool {
	for _, o := range list {
		if o.Kind == kind && (o.URL == u || kind == "artifact" && strings.HasPrefix(o.URL, u)) {
			return true
		}
	}
	return false
}

func outKey(o Output) string { return o.Kind + "\x00" + o.URL + "\x00" + o.Path }

// addOutput: 같은 것은 시각만 갱신, 종류마다 20개·전체 50개(오래된 것부터 뺌).
// artifact는 화면이 다시 그려지며 잘린 주소가 먼저 올 수 있어, 앞부분이 같은 주소는 긴 쪽 하나만 남긴다(addArtifact와 같은 규칙).
func addOutput(list []Output, o Output) []Output {
	for i := range list {
		if outKey(list[i]) == outKey(o) {
			list[i].At = o.At
			if o.Title != "" {
				list[i].Title = o.Title
			}
			return list
		}
		if o.Kind == "artifact" && list[i].Kind == "artifact" {
			if strings.HasPrefix(list[i].URL, o.URL) {
				return list
			}
			if strings.HasPrefix(o.URL, list[i].URL) {
				list[i].URL, list[i].At = o.URL, o.At
				return list
			}
		}
	}
	list = append(list, o)
	n := 0
	for _, x := range list {
		if x.Kind == o.Kind {
			n++
		}
	}
	if n > outPerKind {
		list = dropOldest(list, func(x Output) bool { return x.Kind == o.Kind })
	}
	if len(list) > outTotal {
		list = dropOldest(list, func(Output) bool { return true })
	}
	return list
}

func dropOldest(list []Output, match func(Output) bool) []Output {
	at := -1
	for i, x := range list {
		if match(x) && (at < 0 || x.At.Before(list[at].At)) {
			at = i
		}
	}
	if at < 0 {
		return list
	}
	return append(list[:at:at], list[at+1:]...)
}

// migrateOutputs: 옛 Artifacts를 Outputs로 옮긴다(이미 있으면 그대로).
func migrateOutputs(outs []Output, arts []string, at time.Time) []Output {
	for _, a := range arts {
		outs = addOutput(outs, Output{Kind: "artifact", URL: a, At: at})
	}
	return outs
}

// scanOutputs: 출력 글(제어 문자 뗀 꼬리+새 조각)에서 PR·배포 주소와 파일 경로 후보를 찾는다.
// 글 끝에 걸린 주소는 아직 덜 나온 것일 수 있어 건너뛴다(다음 조각에서 다시 본다).
func scanOutputs(text string, now time.Time) (found []Output, files []string) {
	lines := lineSplit.Split(text, -1)
	pos := 0
	for i, line := range lines {
		start := pos
		pos += len(line) + 1
		for _, loc := range prRe.FindAllStringIndex(line, -1) {
			if start+loc[1] >= len(text) {
				continue
			}
			next := byte(' ')
			if loc[1] < len(line) {
				next = line[loc[1]]
			}
			if next >= '0' && next <= '9' || next == '_' || next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z' {
				continue // /pull/12abc 같은 것
			}
			if u := cleanURL(line[loc[0]:loc[1]], false); u != "" {
				found = append(found, Output{Kind: "pr", URL: u, Title: "#" + u[strings.LastIndex(u, "/")+1:], At: now})
			}
		}
		for _, loc := range httpsRe.FindAllStringIndex(line, -1) {
			if start+loc[1] >= len(text) {
				continue
			}
			raw := line[loc[0]:loc[1]]
			if prRe.MatchString(raw) || artifactRe.MatchString(raw) {
				continue
			}
			pu, err := url.Parse(trimURL(raw))
			if err != nil {
				continue
			}
			h := strings.ToLower(pu.Hostname())
			if notDeployHost(h) {
				continue
			}
			ok := isDeployHost(h)
			for j := max(0, i-2); !ok && j <= i; j++ {
				ok = deploySigRe.MatchString(lines[j])
			}
			if !ok {
				continue
			}
			if u := cleanURL(raw, true); u != "" {
				found = append(found, Output{Kind: "deploy", URL: u, At: now})
			}
		}
		for _, loc := range fileRe.FindAllStringIndex(line, -1) {
			if start+loc[1] >= len(text) {
				continue
			}
			// 주소의 일부(https://…/a.png)는 파일이 아니다: 앞쪽 공백까지의 낱말에 ://가 있으면 뺀다
			w := line[:loc[0]]
			if k := strings.LastIndexAny(w, " \t\"'`("); k >= 0 {
				w = w[k+1:]
			}
			if strings.Contains(w+line[loc[0]:loc[1]], "://") {
				continue
			}
			files = append(files, strings.TrimRight(line[loc[0]:loc[1]], "."))
		}
	}
	return found, files
}

// outFile: 세션 폴더 dir 안의 결과 파일이면 dir 기준 상대 경로(/로). 폴더 밖(심볼릭 링크 포함)·숨김 폴더·
// node_modules·.git·.build·50MB 넘음·일반 파일이 아님이면 빈 값.
func outFile(dir, p string) string { return outFileAs(dir, p, false) }

// outFileAs: docs면 문서 꼴(docRe)도 받는다(이지 세션만).
func outFileAs(dir, p string, docs bool) string {
	if dir == "" || p == "" {
		return ""
	}
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, p[2:])
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(realDir, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ""
	}
	for _, c := range strings.Split(rel, string(filepath.Separator)) {
		if c == "node_modules" || strings.HasPrefix(c, ".") {
			return "" // .git·.build·숨김 폴더·숨김 파일
		}
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() || st.Size() > outFileMax {
		return ""
	}
	if !fileRe.MatchString(filepath.Base(rel)) && !(docs && docRe.MatchString(filepath.Base(rel))) {
		return ""
	}
	return filepath.ToSlash(rel)
}

// findOutputs: 새 출력 조각에서 산출물을 모은다. s.mu를 잡은 채로 부르고, 확인할 파일 경로 후보를 돌려준다
// (파일 확인은 잠금을 놓은 뒤 addFiles로).
func (s *Session) findOutputs(chunk []byte) []string {
	text := string(csiRe.ReplaceAll(append(append([]byte(nil), s.otail...), chunk...), nil))
	now := time.Now()
	for _, a := range s.Artifacts { // findArtifacts가 이미 거른 아티팩트 주소. 새로 생긴 것만(있는 것의 시각은 그대로)
		if !hasOutput(s.Outputs, "artifact", a) {
			s.Outputs = addOutput(s.Outputs, Output{Kind: "artifact", URL: a, At: now})
		}
	}
	found, files := scanOutputs(text, now)
	if s.Kind == easyKind || s.EasyWork {
		files = append(files, scanDocs(text)...)
	}
	for _, o := range found {
		s.Outputs = addOutput(s.Outputs, o)
	}
	if len(text) > outTailSize {
		text = text[len(text)-outTailSize:]
	}
	s.otail = []byte(text)
	// 이미 아는 경로는 다시 확인하지 않는다
	var cand []string
	for _, f := range files {
		known := false
		for _, o := range s.Outputs {
			if o.Kind == "file" && (o.Path == f || strings.HasSuffix(f, "/"+o.Path)) {
				known = true
				break
			}
		}
		if !known && len(cand) < 10 {
			cand = append(cand, f)
		}
	}
	return cand
}

// addFiles: 후보 경로를 확인해 결과 파일로 더한다(잠금 밖에서 부른다).
func (s *Session) addFiles(cands []string) {
	if len(cands) == 0 {
		return
	}
	s.mu.Lock()
	dir, docs := s.Dir, s.Kind == easyKind || s.EasyWork
	s.mu.Unlock()
	var ok []string
	for _, c := range cands {
		if rel := outFileAs(dir, c, docs); rel != "" {
			ok = append(ok, rel)
		}
	}
	if len(ok) == 0 {
		return
	}
	now := time.Now()
	s.mu.Lock()
	for _, rel := range ok {
		s.Outputs = addOutput(s.Outputs, Output{Kind: "file", Path: rel, At: now})
	}
	s.mu.Unlock()
}

// newFilesSince: 요청 시작점 뒤 새로 생긴 결과 파일(git일 때). 지금 추적 안 된 파일 중 시작점에 없던 것 +
// 시작점 뒤 새로 추적된 파일. 저장소를 쓰지 않는다(읽기만).
func newFilesSince(dir, base string) []string {
	top := gitTop(dir)
	if top == "" || base == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(strings.TrimRight(s, "\x00"), "\x00")
	}
	inBase := map[string]bool{}
	if out, err := gitRun(ctx, top, nil, nil, "ls-tree", "-r", "--name-only", "-z", base); err == nil {
		for _, p := range split(out) {
			inBase[p] = true
		}
	} else {
		return nil
	}
	var cand []string
	if out, err := gitRun(ctx, top, nil, nil, "ls-files", "--others", "--exclude-standard", "-z"); err == nil {
		for _, p := range split(out) {
			if !inBase[p] {
				cand = append(cand, p)
			}
		}
	}
	if out, err := gitRun(ctx, top, nil, nil, "diff", "--name-only", "--diff-filter=A", "--no-renames", "-z", base); err == nil {
		cand = append(cand, split(out)...)
	}
	var rels []string
	seen := map[string]bool{}
	for _, p := range cand {
		if sensitiveName(p) || !fileRe.MatchString(p) || seen[p] {
			continue
		}
		seen[p] = true
		if rel := outFile(dir, filepath.Join(top, p)); rel != "" {
			rels = append(rels, rel)
			if len(rels) >= outPerKind {
				break
			}
		}
	}
	return rels
}

// collectNewFiles: 한 차례 일이 끝났을 때(훅 idle) 시작점 뒤 새 결과 파일을 더한다.
func (s *Server) collectNewFiles(sess *Session) {
	sess.mu.Lock()
	dir, base := sess.Dir, ""
	if sess.Check != nil {
		base = sess.Check.Start
	}
	sess.mu.Unlock()
	rels := newFilesSince(dir, base)
	if len(rels) == 0 {
		return
	}
	now := time.Now()
	sess.mu.Lock()
	for _, rel := range rels {
		sess.Outputs = addOutput(sess.Outputs, Output{Kind: "file", Path: rel, At: now})
	}
	sess.mu.Unlock()
}

// outputsDoc: 보관 문서의 「산출물」 목록.
func outputsDoc(outs []Output) string {
	if len(outs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## 산출물\n\n")
	n := 0
	for _, o := range outs {
		switch o.Kind {
		case "artifact":
			n++
			b.WriteString("- 아티팩트: [아티팩트 " + strconv.Itoa(n) + "](" + o.URL + ")\n")
		case "pr":
			b.WriteString("- PR " + o.Title + ": " + o.URL + "\n")
		case "deploy":
			b.WriteString("- 배포: " + o.URL + "\n")
		case "file":
			b.WriteString("- 파일: `" + o.Path + "`\n")
		}
	}
	return b.String()
}

// scanDocs: 출력 글에서 문서 꼴(docRe) 파일 경로 후보. 주소의 일부와 글 끝에 걸린 것(덜 나옴)은 뺀다(scanOutputs 파일 갈래와 같은 규칙).
func scanDocs(text string) []string {
	var files []string
	pos := 0
	for _, line := range lineSplit.Split(text, -1) {
		start := pos
		pos += len(line) + 1
		for _, loc := range docRe.FindAllStringIndex(line, -1) {
			if start+loc[1] >= len(text) {
				continue
			}
			w := line[:loc[0]]
			if k := strings.LastIndexAny(w, " \t\"'`("); k >= 0 {
				w = w[k+1:]
			}
			if strings.Contains(w+line[loc[0]:loc[1]], "://") {
				continue
			}
			files = append(files, strings.TrimRight(line[loc[0]:loc[1]], "."))
		}
	}
	return files
}
