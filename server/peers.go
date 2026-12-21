package main

// Claude Code 자체의 세션 간 메시지(SendMessage → <cross-session-message>)도 대시보드 선으로 잇는다.
//
// 셸 세션에서 사람이 직접 띄운 claude는 Railpunch 도구(railpunch_send)를 거치지 않고 Claude Code에 들어 있는
// 세션 간 메시지로 이야기한다. 그래도 어느 세션끼리 주고받았는지 보이게:
//   1. 10초마다 프로세스 계보를 본다: Railpunch 세션의 holder → zsh → claude.
//      claude 프로세스마다 ~/.claude/sessions/<pid>.json 에 그 대화 번호(sessionId)·이름·메시지 소켓이 있다(.key 파일은 읽지 않는다).
//   2. 받는 쪽 대화 기록(~/.claude/projects/*/<sessionId>.jsonl)에서 새로 붙은 줄만 읽어
//      <cross-session-message from="uds:/tmp/cc-socks/<보낸 pid>.sock" ...>를 찾는다.
//   3. 보낸 pid가 어느 Railpunch 세션인지 찾아 그 세션의 Links에 남긴다(railpunch_send로 전달한 것과 같은 자리).
// 화면은 Links를 2시간 동안 선으로 그린다.
//
// 같은 대화 기록으로 '끝났습니다' 알림도 보낸다: 셸 세션에서 사람이 띄운 claude에는 Railpunch 훅이 없어서
// (훅은 Railpunch가 직접 띄운 claude에만 --settings로 건다) 일을 마쳐도 알림이 오지 않았다.
// Claude Code는 한 턴을 마치면 {"type":"system","subtype":"turn_duration"} 줄을 남긴다. 그 줄이 새로 붙으면 알린다.

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type claudeProc struct {
	SessionID string `json:"sessionId"`
	Name      string `json:"name"` // 세션 간 메시지 주소. Claude가 '실행한 폴더 이름-두 자리 수'로 붙인다(홈에서 띄우면 qa-29)
}

type peerWatch struct {
	offsets map[string]int64 // 대화 기록 → 다 읽은 위치
	pidSess map[int]string   // claude pid → Railpunch 세션 ID(끝난 뒤에도 잠시 기억)
	seen    map[string]bool  // 같은 메시지를 두 번 남기지 않게
}

var crossRe = regexp.MustCompile(`(?s)<cross-session-message from="([^"]*)"(?: from-name="([^"]*)")?[^>]*>\s*(.*?)\s*</cross-session-message>`)
var sockPidRe = regexp.MustCompile(`/(\d+)\.sock$`)

func (s *Server) peerLoop() {
	pw := &peerWatch{offsets: map[string]int64{}, pidSess: map[int]string{}, seen: map[string]bool{}}
	for {
		s.scanPeers(pw)
		time.Sleep(5 * time.Second) // 끝남 알림이 너무 늦지 않게
	}
}

// processTree: pid → 자식들, pid → 명령줄
func processTree() (map[int][]int, map[int]string) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,command=").Output()
	kids, cmds := map[int][]int{}, map[int]string{}
	if err != nil {
		return kids, cmds
	}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil {
			continue
		}
		kids[ppid] = append(kids[ppid], pid)
		cmds[pid] = strings.Join(f[2:], " ")
	}
	return kids, cmds
}

func (s *Server) scanPeers(pw *peerWatch) {
	home, _ := os.UserHomeDir()
	kids, cmds := processTree()
	holder := map[string]int{} // sock → holder pid
	for pid, c := range cmds {
		if i := strings.Index(c, " hold "); i >= 0 {
			if f := strings.Fields(c[i+6:]); len(f) > 0 {
				holder[f[0]] = pid
			}
		}
	}
	type watched struct{ sess, transcript string }
	var watch []watched
	s.mu.Lock()
	ids := make([]string, 0, len(s.sessions))
	for id := range s.sessions {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	peer := map[string]string{} // Railpunch 세션 → 그 안에서 도는 claude의 세션 간 메시지 주소
	for _, id := range ids {
		root, ok := holder[sockPath(s.state, id)]
		if !ok {
			continue
		}
		// holder 밑의 모든 자손에서 claude 프로세스를 찾는다
		stack := append([]int(nil), kids[root]...)
		for n := 0; len(stack) > 0 && n < 200; n++ {
			pid := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			stack = append(stack, kids[pid]...)
			b, err := os.ReadFile(filepath.Join(home, ".claude", "sessions", strconv.Itoa(pid)+".json"))
			if err != nil {
				continue
			}
			var cp claudeProc
			if json.Unmarshal(b, &cp) != nil || !uuidRe.MatchString(cp.SessionID) {
				continue
			}
			pw.pidSess[pid] = id
			peer[id] = clipRunes(strings.TrimSpace(cp.Name), 60)
			// 같은 대화 번호의 기록이 여러 폴더에 있을 수 있다(폴더를 옮기며 대화를 복사한 경우).
			// 지금 쓰이는 것은 가장 최근에 고친 파일이다(예전엔 이름순 첫 파일이라 옛 사본을 보고 있었다).
			m, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", cp.SessionID+".jsonl"))
			best, bestT := "", time.Time{}
			for _, p := range m {
				if fi, err := os.Stat(p); err == nil && fi.ModTime().After(bestT) {
					best, bestT = p, fi.ModTime()
				}
			}
			if best != "" {
				watch = append(watch, watched{id, best})
			}
		}
	}
	// 주소를 세션에 적는다. claude가 끝나면(등록 파일이 없어지면) 지운다.
	for _, id := range ids {
		s.mu.Lock()
		sess := s.sessions[id]
		s.mu.Unlock()
		if sess == nil {
			continue
		}
		sess.mu.Lock()
		sess.Peer = peer[id]
		sess.mu.Unlock()
	}
	for _, w := range watch {
		s.readCross(pw, w.sess, w.transcript)
	}
	if len(pw.pidSess) > 500 { // 오래된 pid는 버린다
		pw.pidSess = map[int]string{}
	}
}

// readCross: 대화 기록에서 새로 붙은 줄만 읽어 받은 세션 간 메시지를 찾는다.
func (s *Server) readCross(pw *peerWatch, recvID, path string) {
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	off, ok := pw.offsets[path]
	if !ok {
		log.Printf("대화 기록 감시: %s → %s", recvID, filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path))
	}
	if !ok || off > fi.Size() {
		off = max(0, fi.Size()-16<<20) // 처음 볼 때는 끝부분만(2시간 안의 것이면 충분)
	}
	if off == fi.Size() {
		pw.offsets[path] = off
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return
	}
	buf, _ := io.ReadAll(io.LimitReader(f, 32<<20))
	end := bytes.LastIndexByte(buf, '\n')
	if end < 0 {
		return
	}
	pw.offsets[path] = off + int64(end) + 1
	shell := false
	if sess := s.get(recvID); sess != nil {
		snap := sess.snapshot()
		shell = snap.Agent != "claude" && snap.Agent != "codex" && !sess.hookedRecently() // 훅이 있는 세션(대리 파일로 띄운 claude 포함)은 훅이 알린다
	}
	for _, line := range bytes.Split(buf[:end], []byte("\n")) {
		if ok && shell && bytes.Contains(line, []byte(`"subtype":"turn_duration"`)) && bytes.Contains(line, []byte(`"type":"system"`)) {
			var l struct {
				Timestamp time.Time `json:"timestamp"`
			}
			_ = json.Unmarshal(line, &l)
			key := "done\x00" + path + "\x00" + l.Timestamp.String()
			if !pw.seen[key] && time.Since(l.Timestamp) < 5*time.Minute {
				pw.seen[key] = true
				if sess := s.get(recvID); sess != nil {
					go s.notify(sess, "답을 마쳤습니다", "")
				}
			}
			continue
		}
		if !bytes.Contains(line, []byte("cross-session-message")) || !bytes.Contains(line, []byte(`"type":"user"`)) {
			continue
		}
		var l struct {
			Type      string    `json:"type"`
			Timestamp time.Time `json:"timestamp"`
			Message   struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &l) != nil || l.Type != "user" {
			continue
		}
		text := contentText(l.Message.Content)
		for _, m := range crossRe.FindAllStringSubmatch(text, -1) {
			pm := sockPidRe.FindStringSubmatch(m[1])
			if pm == nil {
				continue
			}
			pid, _ := strconv.Atoi(pm[1])
			fromID, ok := pw.pidSess[pid]
			if !ok || fromID == recvID {
				continue
			}
			key := fromID + "\x00" + recvID + "\x00" + l.Timestamp.String()
			if pw.seen[key] {
				continue
			}
			pw.seen[key] = true
			s.addLink(fromID, recvID, oneLine(cleanPaste(m[3])), l.Timestamp)
		}
	}
}

func contentText(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &parts)
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			b.WriteString(p.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// addLink: 보낸 세션의 Links에 남긴다(대시보드의 점선). 같은 받은 세션·같은 시각이면 한 번만.
func (s *Server) addLink(fromID, toSessID, note string, at time.Time) {
	from, to := s.get(fromID), s.get(toSessID)
	if from == nil || to == nil {
		return
	}
	tsn := to.snapshot()
	toTicket, _ := ticketOf(&tsn)
	from.mu.Lock()
	defer from.mu.Unlock()
	for _, l := range from.Links {
		if l.To == toTicket && l.At.Equal(at) {
			return
		}
	}
	from.Links = append(from.Links, Link{To: toTicket, Note: clip(note, 60), At: at})
	if len(from.Links) > 50 {
		from.Links = from.Links[len(from.Links)-50:]
	}
}
