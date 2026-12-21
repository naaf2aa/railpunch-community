package main

// 1.2.0 웹 노트 본문 고치기(검토 계약, 설계 문서와 별개).
//   - GET 노트에 rev(평문 파일 전체의 sha256 앞 16자). PUT {body, replace:true, base}로 본문 전체를 바꾼다.
//   - 머리(title·project·created 등)는 서버가 지키고 author만 바꾼 쪽으로. 봉인 노트는 같은 등급으로 다시 봉인.
//   - base가 지금 rev와 다르면 409 conflict {rev, by, body}. 덮어쓰기 플래그는 없다(새 rev로 다시 보내면 된다).
//   - 일꾼 Mac의 사본 프로젝트: 자기 사본에 먼저 쓰지 않고 주인 ack를 기다린다(주인이 base를 본다). 끊겼거나
//     보낼 일이 밀려 있으면 503 offline, 15초 안에 답이 없어도 503 offline(일은 줄에 남아 뒤에 적용될 수 있다).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	wikiReplaceMax  = 60000 // 바이트. 요청 한도(128KB) 안
	wikiReplaceWait = 15 * time.Second
)

var (
	errNoteMissing  = errors.New("노트가 없습니다")
	errFrontMatter  = errors.New("본문에 머리(---)를 넣지 마세요. 머리는 서버가 지킵니다")
	errBaseRequired = errors.New("base(읽을 때 받은 rev)가 필요합니다")
	errReplaceBig   = fmt.Errorf("노트가 너무 깁니다(%d바이트까지)", wikiReplaceMax)
)

type wikiConflict struct{ Rev, By, Body string }

func (e *wikiConflict) Error() string { return "다른 쪽이 먼저 고쳤습니다" }

// wikiNoKey: 봉인 노트인데 열쇠를 못 씀. reason: missing | denied | waiting
type wikiNoKey struct{ reason string }

func (e *wikiNoKey) Error() string {
	switch e.reason {
	case "denied":
		return errKCDenied.Error()
	case "waiting":
		return errKCWaiting.Error()
	}
	return "이 Mac에 이 노트를 열 열쇠가 없습니다"
}

func noKeyOf(err error) *wikiNoKey {
	switch {
	case errors.Is(err, errKCDenied):
		return &wikiNoKey{"denied"}
	case errors.Is(err, errKCWaiting):
		return &wikiNoKey{"waiting"}
	}
	return &wikiNoKey{"missing"}
}

type wikiOffline struct{ name string }

func (e *wikiOffline) Error() string {
	return fmt.Sprintf("‘%s’ 연결이 끊겼거나 답이 늦습니다. 다시 연결된 뒤 노트를 다시 열어 확인해 주세요", e.name)
}

func docRev(doc string) string {
	h := sha256.Sum256([]byte(doc))
	return hex.EncodeToString(h[:8])
}

// setFront: 머리 칸 하나를 바꾸거나 더한다.
func setFront(front, key, val string) string {
	lines := strings.Split(front, "\n")
	for i, l := range lines {
		if k, _, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == key {
			lines[i] = key + ": " + val
			return strings.Join(lines, "\n")
		}
	}
	return strings.Join(append(lines, key+": "+val), "\n")
}

// replace: 본문 전체 바꾸기(사람 화면). 돌려주는 것은 제목과 새 rev.
func (wk *Wiki) replace(project, title, body, base, author string) (string, string, error) {
	title = strings.TrimSpace(oneLine(title))
	body = strings.TrimSpace(cleanPasteKeepNewlines(body))
	switch {
	case title == "" || body == "":
		return "", "", fmt.Errorf("제목과 내용이 필요합니다")
	case strings.HasPrefix(body, "---"):
		return "", "", errFrontMatter
	case len(body) > wikiReplaceMax:
		return "", "", errReplaceBig
	case base == "":
		return "", "", errBaseRequired
	}
	if wk.divertReplace != nil {
		if rev, err, ok := wk.divertReplace(&wikiOp{Op: "replace", Project: project, Title: title, Body: body, Base: base, Author: author}); ok {
			return title, rev, err
		}
	}
	return wk.replaceNow(project, title, body, base, author)
}

// replaceNow: 이 Mac 파일에 바로. base가 비면 판 확인 없이(일꾼이 주인 ack 뒤 자기 사본을 맞출 때만).
func (wk *Wiki) replaceNow(project, title, body, base, author string) (written, rev string, err error) {
	defer func() {
		if written != "" {
			wk.queueObjects([]WikiNote{{Project: project, Title: written}})
		}
	}()
	wk.mu.Lock()
	defer wk.mu.Unlock()
	p := wk.path(project, title)
	raw, err := wk.tree().read(p)
	if os.IsNotExist(err) {
		return "", "", errNoteMissing
	} else if err != nil {
		return "", "", err
	}
	old, sealed, err := openDoc(string(raw))
	if err != nil {
		if isSealed(string(raw)) {
			return "", "", noKeyOf(err)
		}
		return "", "", err
	}
	if base != "" && docRev(old) != base {
		return "", "", &wikiConflict{Rev: docRev(old), By: frontValue(old, "author"), Body: old}
	}
	front := ""
	if strings.HasPrefix(old, "---\n") {
		if end := strings.Index(old[4:], "\n---"); end >= 0 {
			front = old[4 : 4+end]
		}
	}
	if front == "" {
		front = fmt.Sprintf("title: %s\nproject: %s\ncreated: %s", title, project, time.Now().Format("2006-01-02 15:04"))
	}
	out := "---\n" + setFront(front, "author", author) + "\n---\n\n" + body + "\n"
	level := ""
	if sealed {
		level = wk.levelOf(p)
	}
	if err := wk.store(p, out, sealed, level); err != nil {
		return "", "", err
	}
	t := wk.titleOf(project, p)
	return t, docRev(out), nil
}

// wikiReplaceHTTP: PUT {body, replace:true, base}. 오류는 모두 JSON {code, error}.
func (s *Server) wikiReplaceHTTP(w http.ResponseWriter, r *http.Request, project, title, body, base string) {
	if len(body) > wikiReplaceMax {
		writeCode(w, 413, "too-big", errReplaceBig.Error(), nil)
		return
	}
	t, rev, err := s.wiki.replace(project, title, body, base, s.ownerName())
	var c *wikiConflict
	var nk *wikiNoKey
	var off *wikiOffline
	switch {
	case err == nil:
	case errors.As(err, &c):
		writeCode(w, 409, "conflict", c.Error(), map[string]any{"rev": c.Rev, "by": c.By, "body": c.Body})
		return
	case errors.As(err, &nk):
		writeCode(w, 403, "no-key", nk.Error(), map[string]any{"reason": nk.reason})
		return
	case errors.As(err, &off):
		writeCode(w, 503, "offline", off.Error(), nil)
		return
	case errors.Is(err, errNoteMissing):
		writeCode(w, 404, "not-found", err.Error(), nil)
		return
	case errors.Is(err, errBaseRequired):
		writeCode(w, 400, "base-required", err.Error(), nil)
		return
	case errors.Is(err, errFrontMatter):
		writeCode(w, 400, "front-matter", err.Error(), nil)
		return
	case errors.Is(err, errReplaceBig):
		writeCode(w, 413, "too-big", err.Error(), nil)
		return
	default:
		writeCode(w, 400, "error", err.Error(), nil)
		return
	}
	s.pii.scan(project, t, body)
	s.audit.log(actorOf(r), "wiki-replace", project+"/"+t, "")
	writeJSON(w, map[string]any{"ok": true, "title": t, "rev": rev})
}

func writeCode(w http.ResponseWriter, status int, code, msg string, extra map[string]any) {
	out := map[string]any{"code": code, "error": msg}
	for k, v := range extra {
		out[k] = v
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}

// ---------- 일꾼: 주인 ack를 기다리는 바꾸기 ----------

type wsAckRes struct {
	OK               bool
	Code, Rev, By, A string
}

// divertReplace: 사본 프로젝트면 주인에게 보내고 ack를 기다린다. 자기 사본은 ack가 ok일 때만 주인과 같은 author로 맞춘다.
func (ws *wikiSync) divertReplace(op *wikiOp) (string, error, bool) {
	ws.mu.Lock()
	if !ws.isMirrorLocked(op.Project) {
		ws.mu.Unlock()
		return "", nil, false
	}
	name := ws.wcfg.Master.Name
	if ws.conn == nil || len(ws.outbox) > 0 {
		ws.mu.Unlock()
		return "", &wikiOffline{name}, true
	}
	op.ID, op.At = wsID(), time.Now()
	ch := make(chan wsAckRes, 1)
	if ws.waiters == nil {
		ws.waiters = map[string]chan wsAckRes{}
	}
	ws.waiters[op.ID] = ch
	ws.outbox = append(ws.outbox, *op)
	ws.saveOutboxLocked()
	ws.mu.Unlock()
	go ws.flush()
	var res wsAckRes
	select {
	case res = <-ch:
	case <-time.After(wikiReplaceWait):
		ws.mu.Lock()
		delete(ws.waiters, op.ID)
		ws.mu.Unlock()
		return "", &wikiOffline{name}, true
	}
	wk := ws.s.wiki
	switch {
	case res.OK:
		author := res.A
		if author == "" {
			author = op.Author
		}
		_, rev, err := wk.replaceNow(op.Project, op.Title, op.Body, "", author)
		if res.Rev != "" {
			rev = res.Rev
		}
		return rev, err, true
	case res.Code == "conflict":
		// 주인의 새 내용은 맞추기로 곧 온다. 그때까지 body는 이 Mac 사본(오래됐을 수 있음), rev·by는 주인 것.
		// 이 Mac 사본을 못 풀면(봉인·열쇠 없음) 빈 body 대신 no-key를 먼저 준다.
		local, err := wk.read(op.Project, op.Title)
		if err != nil {
			if raw, rerr := wk.tree().read(wk.path(op.Project, op.Title)); rerr == nil && isSealed(string(raw)) {
				return "", noKeyOf(err), true
			}
			return "", err, true
		}
		return "", &wikiConflict{Rev: res.Rev, By: res.By, Body: local.Body}, true
	case res.Code == "missing" || res.Code == "gone":
		return "", errNoteMissing, true
	case res.Code == "no-key":
		return "", &wikiNoKey{"missing"}, true
	}
	return "", fmt.Errorf("‘%s’에서 바꾸지 못했습니다(%s)", name, res.Code), true
}

// ackWaiter: w.ack을 받아 줄에서 뺀 일이 기다리는 바꾸기면 알려 준다(ws.mu를 잡은 채로 부른다).
func (ws *wikiSync) ackWaiterLocked(opID string, res wsAckRes) {
	if ch := ws.waiters[opID]; ch != nil {
		delete(ws.waiters, opID)
		ch <- res
	}
}

// applyReplace: 주인 쪽. 일꾼이 보낸 base를 이 Mac 파일과 견준다.
func applyReplace(wk *Wiki, op *wikiOp, author string) map[string]any {
	if op.Base == "" { // 빈 base는 판 확인 없이 덮어쓰기라 일꾼에게서는 받지 않는다
		return map[string]any{"ok": false, "code": "base-required"}
	}
	_, rev, err := wk.replaceNow(op.Project, op.Title, op.Body, op.Base, author)
	var c *wikiConflict
	var nk *wikiNoKey
	switch {
	case err == nil:
		return map[string]any{"ok": true, "title": op.Title, "rev": rev, "author": author}
	case errors.As(err, &c):
		return map[string]any{"ok": false, "code": "conflict", "rev": c.Rev, "by": c.By}
	case errors.As(err, &nk):
		return map[string]any{"ok": false, "code": "no-key"}
	case errors.Is(err, errNoteMissing):
		return map[string]any{"ok": false, "code": "missing"}
	}
	return map[string]any{"ok": false, "code": "error"}
}

// noKey: 읽기가 실패했고 그 파일이 봉인돼 있으면 열쇠 문제(reason). 아니면 nil.
func (wk *Wiki) noKey(project, title string, err error) *wikiNoKey {
	if err == nil {
		return nil
	}
	raw, rerr := wk.tree().read(wk.path(project, title))
	if rerr != nil || !isSealed(string(raw)) {
		return nil
	}
	return noKeyOf(err)
}
