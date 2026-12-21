package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

// 세션끼리 이야기하는 도구(MCP). Claude 세션마다 자기 훅 토큰으로 붙는다.
//   railpunch_sessions: 같은 Mac에서 도는 다른 세션 보기(이 Mac이 다루는 다른 Mac 세션은 번호·종류·상태만, peer_send.go)
//   railpunch_send: 다른 세션에 메시지 보내기 요청. 받는 세션 티켓에 '보내기' 버튼으로 걸리고, 사람이 누르면
//   맨 앞 한 줄 표식(「[보낸 곳 → 메시지]」, msgmark.go)을 붙여 입력된다(셸 세션·권한 창이 뜬 세션에는 못 보냄). 대시보드에 선으로 보여 준다.
// MCP의 Streamable HTTP 중 요청 하나에 JSON 답 하나로 끝나는 부분만 쓴다.

// Link는 세션이 다른 세션에 보낸 메시지 기록이다.
// PendingMsg는 다른 세션이 보내려고 걸어 둔 메시지다.
type PendingMsg struct {
	ID          string    `json:"id"`
	From        string    `json:"from"`
	Text        string    `json:"text"`
	At          time.Time `json:"at"`
	Seen        []string  `json:"seen,omitempty"` // 보낸 세션이 읽은 등급 자료(받으면 이어받는다, sensitivity.go)
	Auto        bool      `json:"auto,omitempty"`
	Head        string    `json:"head,omitempty"`        // 입력 맨 앞 표식(비면 「[보낸 곳 → 메시지]」, msgmark.go)
	Human       bool      `json:"human,omitempty"`       // 사람이 요청 창·휴대폰에서 보낸 입력(/input)인데 권한·질문 창이 떠 있어 줄에 둠(1.2.0). 표식 없이 그대로 넣는다
	Clear       bool      `json:"clear,omitempty"`       // human: 넣기 전에 대화 비우기(/clear)
	FromSession string    `json:"fromSession,omitempty"` // 보낸 세션의 서버 번호(깨우지 않음 판정·같은 글 묶기, nowake.go)
	FromOrigin  string    `json:"fromOrigin,omitempty"`  // 보낸 세션 과제의 원본 고유값(처음 세대의 생성 시각). 번호가 다시 쓰여도 같은 세션으로 보지 않게
	ToOrigin    string    `json:"toOrigin,omitempty"`    // 받는 세션 과제의 원본 고유값. 번호가 다시 쓰인 새 과제에 넣지 않는다(nowake.go)
	TextCut     bool      `json:"textCut,omitempty"`     // lite 목록에서 본문을 미리보기로 잘랐다(전체는 GET /api/messages/{id}, sessions_lite.go)
	Quiet       bool      `json:"quiet,omitempty"`       // 깨우지 않음으로 쌓인 메시지(nowake.go). 다음 전달 앞에 붙거나, 세션이 일하기 시작하면 들어간다
	Reason      string    `json:"reason,omitempty"`      // 대기 까닭: typing(입력창에 치던 글) | waiting(권한 창) // 자동 전달 대상인데 치는 중·권한 창이라 기다리는 중. 조건이 맞으면 서버가 넣는다(typing.go)
	// 다른 Mac 세션이 보낸 글(1.2.0 ⑧, peer_send.go): 보낸 Mac 머리글자와 그 Mac의 세션 번호. 화면은 「M1」 칩 + 「세션 R-09에서 보냄」

	PeerMac  string `json:"peerMac,omitempty"`
	PeerFrom string `json:"peerFrom,omitempty"`
}

type Link struct {
	To   string    `json:"to"` // 받은 세션의 티켓 번호
	Note string    `json:"note"`
	At   time.Time `json:"at"`
}

// claudeMCP는 --mcp-config로 넘길 설정. 토큰은 명령줄에 남기지 않고 세션 환경 변수에서 읽게 한다.
// 자료 경계가 꺼져 있으면 사용자 MCP가 그대로 붙으므로 Railpunch MCP만 더한다(허용 목록은 경계가 켜졌을 때만 쓴다).
func claudeMCP(boundary bool) string {
	servers := map[string]any{"railpunch": map[string]any{
		"type":    "http",
		"url":     "${HATCH_MCP_URL}",
		"headers": map[string]string{"Authorization": "Bearer ${HATCH_HOOK_TOKEN}"},
	}}
	if boundary {
		for name, sv := range allowedExternalMCP() { // 주인이 허용한 바깥 기록 도구(boundary.go)
			servers[name] = sv
		}
	}
	b, _ := json.Marshal(map[string]any{"mcpServers": servers})
	return string(b)
}

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" { // 브라우저에서 오는 요청은 받지 않는다
		http.Error(w, "허용하지 않은 출처입니다", http.StatusForbidden)
		return
	}
	me := s.get(r.PathValue("id"))
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if me == nil || subtle.ConstantTimeCompare([]byte(got), []byte(me.hookToken)) != 1 {
		s.authFails.record()
		http.Error(w, "토큰이 맞지 않습니다", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST만 받습니다", http.StatusMethodNotAllowed)
		return
	}
	var req rpcReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "요청 형식이 올바르지 않습니다", 400)
		return
	}
	if len(req.ID) == 0 { // 알림(notifications/initialized 등)은 답하지 않는다
		w.WriteHeader(http.StatusAccepted)
		return
	}
	reply := func(result any, rpcErr map[string]any) {
		m := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		if rpcErr != nil {
			m["error"] = rpcErr
		} else {
			m["result"] = result
		}
		writeJSON(w, m)
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		reply(map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "railpunch", "version": "0.1"},
			"instructions":    "Railpunch에서 같이 도는 다른 세션과 이야기하고(sessions·send), 일을 맡기고(request), 다른 에이전트에게 검토·계획 비교를 받는다(review). 다른 세션의 도움이 필요하거나 알려야 할 결과가 있을 때, 중요한 변경 앞에서만 쓴다. 사용자에게 결정·확인을 물을 때는 평문 대신 railpunch_ask를 쓴다. 답을 기다리는 동안 다른 일을 할 수 있으면 계속한다.",
		}, nil)
	case "ping":
		reply(map[string]any{}, nil)
	case "tools/list":
		tools := append([]map[string]any{
			{
				"name":        "railpunch_sessions",
				"description": "내 완료 차례 수와 터미널 출력량(대화 크기 참고용), Railpunch에서 지금 도는 다른 세션 목록(티켓 번호, 프로젝트, 상태, 맡은 일)을 본다. 이 Mac이 다루는 다른 Mac의 세션은 「M2·S-17」처럼 번호·종류·상태만 보인다.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
			},
			{
				"name":        "railpunch_send",
				"description": "다른 세션에 메시지를 보내 달라고 요청한다. 같은 프로젝트에서 자동 전달을 켰으면 바로 들어가고, 아니면 사용자가 확인하고 '보내기'를 눌러야 전달된다. 받는 세션에는 출처가 표시된 메시지로 들어간다. 그 세션이 바로 이해할 수 있게 완결된 문장으로 쓴다. no_wake를 켜면 받는 세션이 쉬는 중일 때 깨우지 않고 쌓아 두었다가, 그 세션이 다음 일(다른 메시지·맡긴 일 결과·사람 입력)로 깨어날 때 함께 넣는다(일하는 중이면 보통처럼 다음 차례에). 셸 세션에는 보낼 수 없다. 다른 Mac 세션(「M2·S-17」)에도 보낼 수 있는데, 늘 그 Mac에서 사람이 확인해야 들어간다(no_wake 없음). 답을 기다리지 않는다. " + sendPrompt,
				"inputSchema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"to":      map[string]any{"type": "string", "description": "받을 세션의 티켓 번호(예: D-03, 다른 Mac은 M2·S-17)"},
						"message": map[string]any{"type": "string", "description": "보낼 내용"},
						"no_wake": map[string]any{"type": "boolean", "description": "깨우지 않음. 급하지 않은 참고나 상대가 다음 일 때 보면 되는 소식이면 true(쉬는 세션을 깨우지 않고 쌓아 둠)"},
					},
					"required": []string{"to", "message"},
				},
			},
			askTool, closeTool, handoffTool,
		}, append(agentTools, wikiTools...)...)
		if me.kind() == easyKind { // 이지 비서 전용 도구(easy_decide.go). 다른 세션 목록에는 싣지 않는다
			tools = append(tools, statusTool)
			if s.easyOn { // 1.4.0은 결정 카드를 끈다(easy.go easyEnabled)
				tools = append(tools, decideTool)
			}
		}
		reply(map[string]any{"tools": tools}, nil)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &p)
		text, isErr := s.mcpCall(me, p.Name, p.Arguments)
		// 대화가 길면 넘기기 권고 한 줄(dispatch_size.go). 응답을 쓰고 내보낸 뒤에만 전달 끝으로 기록한다(감사 검토 ②)
		advice, adviceDone := "", func(bool) {}
		if !isErr {
			advice, adviceDone = s.handoffAdvice(me)
		}
		defer adviceDone(false)
		m := map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"content": []map[string]any{{"type": "text", "text": text + advice}}, "isError": isErr}}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if json.NewEncoder(w).Encode(m) == nil && http.NewResponseController(w).Flush() == nil {
			adviceDone(true)
		}
	default:
		reply(nil, map[string]any{"code": -32601, "message": "모르는 요청: " + req.Method})
	}
}

func (s *Server) mcpCall(me *Session, name string, args json.RawMessage) (string, bool) {
	mine := me.snapshot()
	myID, _ := ticketOf(&mine)
	if strings.HasPrefix(name, "railpunch_wiki_") {
		return s.wikiCall(me, name, args)
	}
	if name == "railpunch_request" || name == "railpunch_review" {
		return s.mcpAgents(me, name, args)
	}
	switch name {
	case "railpunch_close":
		return s.mcpClose(me, args)
	case "railpunch_handoff":
		return s.mcpHandoff(me, args)
	case "railpunch_ask":
		return s.askCall(me, args)
	case "railpunch_status": // 이지 비서 전용(easy_decide.go)
		return s.easyStatusCall(me, args)
	case "railpunch_decide":
		return s.easyDecideCall(me, args)
	case "railpunch_sessions":
		s.mu.Lock()
		list := make([]Session, 0, len(s.sessions))
		for _, x := range s.sessions {
			list = append(list, x.snapshot())
		}
		s.mu.Unlock()
		var b strings.Builder
		fmt.Fprintf(&b, "내 세션 %s · 완료 %d회 · 터미널 출력 %d바이트(대화 크기 참고용)\n", myID, mine.TaskLife.Turns, mine.OutBytes)
		for i := range list {
			x := &list[i]
			id, what := ticketOf(x)
			if id == myID || x.Exited || x.Kind == easyKind { // 이지 비서 세션은 목록에서 뺀다(easy.go)
				continue
			}
			st := map[string]string{"working": "일하는 중", "waiting": "사람 답 기다림", "idle": "쉬는 중", "": "셸"}[x.State]
			fmt.Fprintf(&b, "- %s · 프로젝트 %s · %s · %s · %s\n", id, x.Project, x.Agent, st, clip(what, 80))
		}
		if s.multiMac() {
			b.WriteString(s.otherMacSessionLines()) // 다른 Mac 세션: 번호·종류·상태만(peer_send.go)
		}
		if mine.Kind == easyKind { // 이지 비서는 「어디서」를 고르므로 프로젝트 목록도 본다(easy.go)
			b.WriteString(s.easyProjectLines())
		}
		return b.String(), false
	case "railpunch_send":
		var a struct {
			To, Message string
			NoWake      bool `json:"no_wake"`
		}
		_ = json.Unmarshal(args, &a)
		a.Message = strings.TrimSpace(a.Message)
		if a.To == "" || a.Message == "" {
			return "to와 message가 필요합니다.", true
		}
		target := s.ticketSession(a.To)
		if target == nil {
			// 옛 화면 번호만 있는 세션도 지원한다.
			s.mu.Lock()
			for _, x := range s.sessions {
				sn := x.snapshot()
				if id, _ := ticketOf(&sn); id == a.To && !sn.Ended && !sn.Exited {
					if target != nil {
						target = nil
						break
					}
					target = x
				}
			}
			s.mu.Unlock()
		}
		if target == nil && otherMacTicket(a.To) { // 여러 Mac 1.2.0 ⑧: 주인 → 일꾼 세션, 늘 그 Mac 사람 확인(peer_send.go)
			return s.sendOtherMac(me, myID, a.To, a.Message)
		}
		if target == nil || target.snapshot().Exited {
			return a.To + " 세션이 없거나 끝났습니다. railpunch_sessions로 목록을 보세요.", true
		}
		tsn := target.snapshot()
		toID, _ := ticketOf(&tsn)
		if toID == myID {
			return "자기 자신에게는 보낼 수 없습니다.", true
		}
		// 셸에는 보낼 수 없다(받은 글이 곧 명령 실행이 된다).
		if shellKinds[tsn.Agent] || tsn.Agent == sshAgentKind { // 원격 SSH 세션도(1.3.0 ①)
			return toID + "은 셸 세션이라 메시지를 보낼 수 없습니다.", true
		}
		mySeen := me.snapshot().Seen // 받는 세션이 이어받는다(sensitivity.go)
		// 바로 치지 않는다. 받는 세션의 티켓에 '보내기' 버튼으로 걸어 두고 사람이 확인하면 전달한다.
		msg := PendingMsg{ID: randHex(4), From: myID, Text: clip(cleanPaste(a.Message), 4000), At: time.Now(), Seen: mySeen}
		// 깨우지 않음: 받는 세션이 쉬는 중이면 쌓아 둔다(nowake.go). 일하는 중·권한 창이면 보통 send와 같다.
		msg.FromSession, msg.FromOrigin, msg.ToOrigin = me.ID, originKey(me), originKey(target)
		autoOK := mine.Project == tsn.Project && s.projects.AutoSend(tsn.Project) && tsn.gateAutoOK() // 사람 확인 없이 넣어도 되나(아래 자동 전달과 같은 조건)
		// check: 받을 수 있나(대기 한도 포함). 메시지함 기록 앞뒤로 두 번 본다.
		check := func() string {
			if target.handoffPending {
				return errHandoff.Error()
			}
			if target.Ended || target.Exited || target.shelving {
				return "이미 끝난 세션입니다."
			}
			normal, quiet := target.pendingCountsLocked()
			if msg.Quiet && quiet >= quietMax {
				return toID + "에 깨우지 않고 쌓아 둔 메시지가 너무 많습니다(10개). 급하면 no_wake 없이 보내세요."
			}
			if !msg.Quiet && normal >= pendingMax {
				return toID + "에 확인을 기다리는 메시지가 너무 많습니다."
			}
			return ""
		}
		target.mu.Lock()
		msg.Quiet = a.NoWake && quietTarget(&tsn) && target.State != "waiting" && target.Wait == nil
		msg.Auto = msg.Quiet && autoOK // 화면 표시용. 넣을 때는 그때 값으로 다시 판정한다(nowake.go quietAutoOK)
		if bad := check(); bad != "" {
			target.mu.Unlock()
			return bad, true
		}
		target.mu.Unlock()
		// 메시지함에 먼저 남긴다: 대기열에 오르자마자 다른 전달이 넣어도 전달 기록이 남도록(감사 ⑦)
		stored := Msg{ID: msg.ID, Project: tsn.Project, From: myID, To: toID, FromSession: me.ID, FromOrigin: msg.FromOrigin, ToSession: target.ID, ToOrigin: msg.ToOrigin, Text: msg.Text, At: msg.At, Seen: mySeen, Level: s.maxLevel(mySeen)}
		if msg.Quiet { // 서버를 다시 켜도 쌓인 채로 되살린다(restorePending)
			stored.Reason, msg.Reason = quietReason, quietReason
			if msg.Auto {
				stored.Status = msgStAuto
			}
		}
		s.msgs.add(stored)
		target.mu.Lock()
		if bad := check(); bad != "" {
			target.mu.Unlock()
			s.msgs.setStatus(msg.ID, msgStDrop)
			return bad, true
		}
		target.Pending = append(target.Pending, msg)
		notify := target.notify
		target.mu.Unlock()
		if target.ID == mine.ReplyTo && !msg.Quiet { // 쌓인 send는 아직 들어가지 않았으므로 자동 회신 생략에 세지 않는다(감사 ②)
			me.mu.Lock()
			if me.askBack == askTurn { // 후속 턴에서 부모에게 직접 보낸 메시지도 전달 완료를 기다린다.
				me.trackResultLocked(msg.ID)
				me.askBack, me.requestLife.Followup = askNone, askNone
			}
			me.mu.Unlock()
		}
		if msg.Quiet {
			s.audit.log("hook:"+me.ID, "send-quiet", target.ID, msg.Text)
			log.Printf("세션 메시지 쌓음(깨우지 않음) %s → %s (자동=%v)", myID, toID, msg.Auto)
			if msg.Auto {
				return toID + " 세션이 쉬는 중이라 깨우지 않고 쌓아 두었습니다. 그 세션이 다음 일로 깨어날 때 함께 들어갑니다.", false
			}
			return toID + " 세션이 쉬는 중이라 깨우지 않고 걸어 두었습니다(알림 없음). 이 프로젝트는 자동 전달이 아니라, 사용자가 '보내기'를 눌러야 들어갑니다.", false
		}
		// 같은 프로젝트에서 자동 전달을 켰으면 바로 넣는다(셸·권한 창이 뜬 세션은 deliverNow가 막고, 그때는 확인 대기로 남는다).
		if autoOK { // 결정 훅 설정과 확인 상태를 보고 자동 전달(decide.go)
			err := s.deliverNow(target, msg, true)
			if err == nil {
				s.audit.log("hook:"+me.ID, "send-auto", target.ID, msg.Text)
				log.Printf("세션 메시지 자동 전달 %s → %s", myID, toID)
				return toID + " 세션에 바로 전달했습니다(이 프로젝트는 자동 전달).", false
			}
			if !errors.Is(err, errStaged) && holdReason(err) != "" {
				target.setPendingAuto(msg.ID, holdReason(err), true)
				s.msgs.hold(msg.ID, holdReason(err))
				s.audit.log("hook:"+me.ID, "send-hold", target.ID, msg.Text)
				log.Printf("세션 메시지 대기 %s → %s (%v)", myID, toID, err)
				why := "사람이 터미널 입력 줄에 치는 중이라"
				if errors.Is(err, errWaiting) {
					why = waitingWhy(target)
				} else if errors.Is(err, errInitPrompt) {
					why = "아직 첫 지시문을 넣기 전이라"
				}
				return toID + " 세션에 " + why + " 대기에 두었습니다. 끝나고 쉬는 중이 되면 자동으로 들어갑니다.", false
			}
		}
		if notify != nil {
			go notify("메시지 확인 필요", fmt.Sprintf("%s에서 %s에 보내려 합니다: %s", myID, toID, clip(msg.Text, 80)))
		}
		s.audit.log("hook:"+me.ID, "send-request", target.ID, msg.Text)
		log.Printf("세션 메시지 요청 %s → %s (사람 확인 대기)", myID, toID)
		return toID + " 세션에 보낼 메시지를 걸어 두었습니다. 사용자가 '보내기'를 누르면 전달됩니다(바로 전달되지 않음).", false
	}
	return "모르는 도구입니다: " + name, true
}

// waitingWhy: errWaiting으로 대기에 둘 때 안내할 까닭. errWaiting은 권한 창 말고도(확인 상태·결정 대기·붙여넣기 사이 상태 바뀜 등)
// 붙여넣기를 막는 경우에 두루 나오므로, 권한 창이 실제로 떠 있을 때만 그렇게 말한다(검토 오표시).
func waitingWhy(target *Session) string {
	target.mu.Lock()
	perm := target.State == "waiting" || target.Wait != nil || target.approvalHiddenLocked()
	target.mu.Unlock()
	if perm {
		return "권한 창이 떠 있어"
	}
	return "지금은 입력을 받을 수 없는 상태라"
}
