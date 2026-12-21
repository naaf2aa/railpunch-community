package main

// OutputBytes는 마지막 본 턴까지의 터미널 출력량이다. 토큰 수와는 단위가 다르다.
type TaskLifeView struct {
	History       []string `json:"history,omitempty"`
	Origin        string   `json:"origin,omitempty"`
	Ticket        string   `json:"ticket,omitempty"`
	Generation    int      `json:"generation,omitempty"`
	Once          bool     `json:"once,omitempty"`
	Turns         int      `json:"turns"`
	OutputBytes   int64    `json:"outputBytes"`
	ContinuedFrom string   `json:"continuedFrom,omitempty"`
}

func (sess *Session) taskLifeLocked() TaskLifeView {
	view := sess.TaskLife
	view.Once = sess.requestLife.Once
	return view
}

var closeTool = map[string]any{
	"name":        "railpunch_close",
	"description": "직접 맡긴 과제의 결과를 받은 뒤 쉬는 자식 세션을 보관한다. 사람이 직접 입력한 적이 없으면 휴지통으로도 옮길 수 있다.",
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"ticket": map[string]any{"type": "string"},
			"mode":   map[string]any{"type": "string", "enum": []string{"archive", "trash"}},
		},
		"required": []string{"ticket", "mode"},
	},
}

var handoffTool = map[string]any{
	"name":        "railpunch_handoff",
	"description": "대화가 길어지면 이 과제를 새 세션에 넘긴다. 이어갈 목표와 진행 상황을 적고, 성공하면 현재 차례를 마친다.",
	"inputSchema": map[string]any{
		"type":       "object",
		"properties": map[string]any{"note": map[string]any{"type": "string", "maxLength": 4000}},
		"required":   []string{"note"},
	},
}
