package main

// 아티팩트 산출물 제목(12/7 S47b). 산출물 목록에 주소 끝 8자 대신 제목을 보이게 한다.
//   - 훅: PostToolUse의 tool_name이 claude-artifacts의 publish_files·publish_version·edit_version이면
//     tool_response의 url·title을 읽어 같은 아티팩트(주소 마지막 조각이 같거나 앞부분이 같음)에 제목을 채운다. 없으면 더한다.
//   - 이미 모은 것: 서버가 켜질 때 세션·보관 항목마다 한 번, Claude 대화 원문(~/.claude/projects 아래 .jsonl만,
//     validTranscript)에서 같은 도구 결과를 찾아 채운다. 원문은 앞에서 256MB까지만, 한 줄 4MB 넘으면 건너뛴다.
//   - 제목은 남이 쓴 글일 수 있다: 제어·서식 문자를 지우고 공백을 하나로, 120자까지. 로그에 남기지 않는다.
//   - 못 찾으면 비워 둔다(웹이 주소 끝 8자로 대신).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log"
	"os"
	"strings"
	"time"
	"unicode"
)

const (
	artTitleMax  = 120
	transScanMax = 256 << 20
	transLineMax = 4 << 20
)

// isArtifactPublish: 아티팩트를 만들거나 새 판을 낸 도구인가(Claude는 mcp__claude-artifacts__…, 다른 이름 꼴도 받는다).
func isArtifactPublish(tool string) bool {
	if !strings.Contains(tool, "claude-artifacts") {
		return false
	}
	for _, n := range []string{"publish_files", "publish_version", "edit_version"} {
		if strings.HasSuffix(tool, n) {
			return true
		}
	}
	return false
}

// cleanTitle: 제어·서식 문자(방향 바꾸기 포함)를 지우고 공백을 하나로, 120자까지.
func cleanTitle(s string) string {
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			continue
		}
		if space {
			if n+1 >= artTitleMax {
				break
			}
			b.WriteByte(' ')
			n++
			space = false
		}
		if n >= artTitleMax {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// publishResult: 도구 결과에서 아티팩트 주소와 제목. 결과는 {url,title} 객체이거나, 그런 JSON을 text로 담은
// 내용 조각 목록([{type:text,text:"{…}"}])이거나, {content:[…]}이거나, JSON 글자일 수 있다.
func publishResult(raw json.RawMessage) (u, title string) {
	var obj struct {
		URL     string          `json:"url"`
		Title   string          `json:"title"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if obj.URL != "" {
			return obj.URL, obj.Title
		}
		if len(obj.Content) > 0 {
			return publishResult(obj.Content)
		}
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		for _, p := range parts {
			if u, t := publishResult(json.RawMessage(p.Text)); u != "" {
				return u, t
			}
		}
	}
	var str string
	if json.Unmarshal(raw, &str) == nil && strings.HasPrefix(strings.TrimSpace(str), "{") {
		return publishResult(json.RawMessage(str))
	}
	return "", ""
}

// artifactID: 주소 마지막 조각(아티팩트 아이디). 아티팩트 주소가 아니면 빈 값.
func artifactID(u string) string {
	if !artifactRe.MatchString(u) {
		return ""
	}
	u = strings.TrimRight(u, "/")
	return u[strings.LastIndex(u, "/")+1:]
}

func sameArtifact(a, b string) bool {
	x, y := artifactID(a), artifactID(b)
	return x != "" && y != "" && (strings.HasPrefix(x, y) || strings.HasPrefix(y, x))
}

// setArtifactTitle: 같은 아티팩트가 있으면 제목을 채우고(addNew면 없을 때 더함), 바뀌었으면 true.
func setArtifactTitle(list []Output, u, title string, at time.Time, addNew bool) ([]Output, bool) {
	title = cleanTitle(title)
	for i := range list {
		if list[i].Kind == "artifact" && sameArtifact(list[i].URL, u) {
			if title == "" || list[i].Title == title {
				return list, false
			}
			list[i].Title = title
			return list, true
		}
	}
	if !addNew {
		return list, false
	}
	clean := cleanURL(u, false)
	if artifactID(clean) == "" {
		return list, false
	}
	return addOutput(list, Output{Kind: "artifact", URL: clean, Title: title, At: at}), true
}

// hookArtifactTitle: PostToolUse 훅에서 부른다(sess.mu를 잡은 채).
func (sess *Session) hookArtifactTitle(tool string, resp json.RawMessage) {
	if !isArtifactPublish(tool) || len(resp) == 0 {
		return
	}
	if u, t := publishResult(resp); u != "" {
		sess.Outputs, _ = setArtifactTitle(sess.Outputs, u, t, time.Now(), true)
	}
}

// transcriptTitles: 대화 원문에서 아티팩트 발행 결과의 아이디→제목(나중 것이 이김).
func transcriptTitles(path string) map[string]string {
	if !validTranscript(path) {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	r := bufio.NewReaderSize(io.LimitReader(f, transScanMax), 1<<20)
	tools := map[string]bool{} // 발행 도구 호출 id
	titles := map[string]string{}
	var line []byte
	skip := false // 너무 긴 줄: 끝까지 버린다
	for {
		chunk, isPrefix, err := r.ReadLine()
		if !skip && len(line)+len(chunk) <= transLineMax {
			line = append(line, chunk...)
		} else {
			skip, line = true, line[:0]
		}
		if isPrefix && err == nil {
			continue
		}
		if !skip && (bytes.Contains(line, []byte("claude-artifacts")) || bytes.Contains(line, []byte("tool_result"))) {
			scanTranscriptLine(line, tools, titles)
		}
		line, skip = line[:0], false
		if err != nil {
			break
		}
	}
	return titles
}

func scanTranscriptLine(line []byte, tools map[string]bool, titles map[string]string) {
	var o struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &o) != nil {
		return
	}
	var blocks []struct {
		Type      string          `json:"type"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		ToolUseID string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(o.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch b.Type {
		case "tool_use":
			if isArtifactPublish(b.Name) {
				tools[b.ID] = true
			}
		case "tool_result":
			if !tools[b.ToolUseID] {
				continue
			}
			if u, t := publishResult(b.Content); u != "" {
				if id, t := artifactID(u), cleanTitle(t); id != "" && t != "" {
					titles[id] = t
				}
			}
		}
	}
}

// fillTitles: 제목 없는 아티팩트에 원문에서 찾은 제목을 채운다. 바뀐 수.
func fillTitles(list []Output, titles map[string]string) int {
	n := 0
	for i := range list {
		if list[i].Kind != "artifact" || list[i].Title != "" {
			continue
		}
		for id, t := range titles {
			if sameArtifact(list[i].URL, "https://claude.ai/artifact/"+id) {
				list[i].Title = t
				n++
				break
			}
		}
	}
	return n
}

func needTitles(list []Output) bool {
	for _, o := range list {
		if o.Kind == "artifact" && o.Title == "" {
			return true
		}
	}
	return false
}

// backfillTitles: 서버가 켜질 때 한 번. 세션·보관 항목마다 한 번만 훑는다(TitleScan을 남김).
func (s *Server) backfillTitles() {
	s.mu.Lock()
	list := make([]*Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		list = append(list, x)
	}
	s.mu.Unlock()
	sessN, shelfN, filled := 0, 0, 0
	for _, x := range list {
		x.mu.Lock()
		path, need := x.Transcript, !x.titleScan && needTitles(x.Outputs)
		x.mu.Unlock()
		if !need {
			continue
		}
		titles := transcriptTitles(path)
		x.mu.Lock()
		filled += fillTitles(x.Outputs, titles)
		x.titleScan = true
		x.mu.Unlock()
		sessN++
	}
	if s.shelf != nil {
		s.shelf.mu.Lock()
		type job struct {
			id, path string
		}
		var jobs []job
		for _, it := range s.shelf.items {
			if !it.TitleScan && needTitles(it.Outputs) {
				jobs = append(jobs, job{it.ID, it.TransPath})
			}
		}
		s.shelf.mu.Unlock()
		found := map[string]map[string]string{}
		for _, j := range jobs {
			found[j.id] = transcriptTitles(j.path)
		}
		if len(jobs) > 0 {
			s.shelf.mu.Lock()
			for i := range s.shelf.items {
				it := &s.shelf.items[i]
				if titles, ok := found[it.ID]; ok && !it.TitleScan {
					filled += fillTitles(it.Outputs, titles)
					it.TitleScan = true
					shelfN++
				}
			}
			s.shelf.saveLocked()
			s.shelf.mu.Unlock()
		}
	}
	if sessN+shelfN > 0 {
		log.Printf("아티팩트 제목 채움: 세션 %d개·보관 %d개를 훑어 %d개", sessN, shelfN, filled)
	}
}
