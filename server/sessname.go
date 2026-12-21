package main

// 세션 이름(12/5 사용자 요청): 티켓 번호(R-07, D-01)는 Railpunch 앱과 MCP가 쓰는 식별 코드로 그대로 두고,
// Claude 세션에 붙인 이름(Claude에서 /rename으로 붙인 것, 예: dg01)을 티켓에 같이 보인다.
// Claude는 이름을 대화 원문(jsonl)에 {"type":"custom-title","customTitle":"…"} 줄로 남긴다. 훅이 올 때마다 새로 붙은 부분만 읽는다.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var customTitleMark = []byte(`"custom-title"`)

// codexNameIndex: Codex가 /rename 이름을 {"id":<uuid>,"thread_name":…,"updated_at":…} 줄로 덧붙이는 파일(0.174 rollout/session_index.rs).
// 훅이 준 경로가 아니라 서버가 정한 고정 경로만 읽는다(「Codex를 Claude만큼」 6).
func codexNameIndex() string { return filepath.Join(codexHome(), "session_index.jsonl") }

// codexNameLine: 이 대화 번호의 이름 줄이면 이름. 같은 번호가 여러 번 나오면 뒤 줄이 이긴다(부르는 쪽이 끝까지 읽음).
func codexNameLine(line []byte, sid string) (string, bool) {
	if !bytes.Contains(line, []byte(sid)) {
		return "", false
	}
	var m struct {
		ID   string  `json:"id"`
		Name *string `json:"thread_name"`
	}
	if json.Unmarshal(line, &m) != nil || m.ID != sid || m.Name == nil {
		return "", false
	}
	return strings.TrimSpace(*m.Name), true
}

// refreshName: 잠금 없이 부른다(파일을 읽는 동안 세션을 잡지 않는다).
func (s *Session) refreshName() {
	s.mu.Lock()
	if s.naming { // 훅이 몰려 와도 한 번에 하나만 읽는다
		s.mu.Unlock()
		return
	}
	s.naming = true
	defer func() { s.mu.Lock(); s.naming = false; s.mu.Unlock() }()
	path, off := s.Transcript, s.nameOff
	codexSID := ""
	if s.Agent == "codex" { // Codex는 이름을 원문이 아니라 $CODEX_HOME/session_index.jsonl에 남긴다(아래 codexNameIndex)
		path, codexSID = codexNameIndex(), s.CodexSID
	}
	if path != s.namePath { // 원문이 바뀌면(/clear 등) 처음부터
		off = 0
	}
	s.mu.Unlock()
	if codexSID != "" {
		if !uuidRe.MatchString(codexSID) {
			return
		}
	} else if path == "" || !validTranscript(path) {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return
	}
	if st.Size() < off { // 다시 쓰였으면(Codex가 목록을 정리) 처음부터
		off = 0
	}
	if st.Size() <= off {
		return
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return
	}
	name, found := "", false
	r := bufio.NewReaderSize(f, 256<<10)
	read := off
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			read += int64(len(line))
			if codexSID != "" {
				if t, ok := codexNameLine(line, codexSID); ok {
					name, found = t, true
				}
			} else if bytes.Contains(line, customTitleMark) {
				var m struct {
					Type  string `json:"type"`
					Title string `json:"customTitle"`
				}
				if json.Unmarshal(line, &m) == nil && m.Type == "custom-title" {
					name, found = strings.TrimSpace(m.Title), true
				}
			}
		}
		if err != nil {
			break // 끝(마지막 줄이 아직 덜 써졌으면 다음에 다시 읽는다)
		}
	}
	s.mu.Lock()
	if s.Transcript == path || (codexSID != "" && s.CodexSID == codexSID) {
		s.namePath, s.nameOff = path, read
		// Codex가 첫 메시지에서 만든 제목은 인계받은 이름을 덮지 않는다.
		autoTitle := codexSID != "" && s.handoff.Source != "" && strings.HasPrefix(name, msgHead(PendingMsg{From: s.handoff.Source}))
		if found && !autoTitle {
			s.Name = clipRunes(name, 40)
		}
	}
	s.mu.Unlock()
}
