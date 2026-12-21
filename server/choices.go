package main

// 확인 요청 선택지(12/4 밤, R-02 점검 「점검/확인 요청 선택지」).
//
//   - 권한: Claude Code가 보내는 permission_suggestions(배열)를 하나씩 선택지로 만든다. 터미널처럼 제안마다
//     버튼 하나("앞으로 이 규칙은 묻지 않기 · 범위"). 누르면 그 제안 하나만 updatedPermissions로 보낸다.
//     제안이 없으면 허락·거절 둘뿐. 거절에는 이유를 붙일 수 있다(deny message로 Claude에 간다).
//   - 질문(AskUserQuestion): 질문 도구도 권한 요청 훅을 거친다. 훅이 사람의 답을 기다렸다가
//     updatedInput.answers(질문 글 → 답, 여러 개 고르기는 배열, 직접 입력은 그 글)로 돌려준다.
//     그래서 질문이 여러 개여도, 여러 개 고르기·직접 입력이어도 키를 치지 않고 정확히 전달된다.

import (
	"encoding/json"
	"errors"
	"strings"
)

// PermOpt: 화면에 보일 제안 하나. 문구는 화면이 Kind·Items·Mode·Scope로 각 언어로 만든다. Text는 한국어(알림 본문용).
type PermOpt struct {
	Kind  string   `json:"kind"`            // rules | mode | dirs | other
	Items []string `json:"items,omitempty"` // 규칙("Bash(git push:*)")이나 폴더
	Mode  string   `json:"mode,omitempty"`  // acceptEdits | bypassPermissions | plan | default …
	Scope string   `json:"scope,omitempty"` // session | localSettings | projectSettings | userSettings | cliArg
	// 폴더 권한 기억(permdirs.go, 12/12 ③): 이 제안의 폴더가 모두 기억 가능할 때만 true. 화면은 「이 프로젝트에서 계속 허용」 단추를 이것만 보고 정한다
	Rememberable bool   `json:"rememberable,omitempty"`
	Text         string `json:"text"`
}

// Question: 질문 도구의 질문 하나.
type Question struct {
	Question string    `json:"question"`
	Header   string    `json:"header,omitempty"`
	Options  []QOption `json:"options"`
	Multi    bool      `json:"multiSelect,omitempty"`
}

type QOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

var scopeLabel = map[string]string{
	"session": "이 세션 동안", "localSettings": "이 프로젝트(내 설정)", "projectSettings": "이 프로젝트(공유 설정)",
	"userSettings": "모든 프로젝트", "cliArg": "이번 실행 동안",
}

var modeLabel = map[string]string{
	"acceptEdits": "파일 수정은 묻지 않기", "bypassPermissions": "모두 묻지 않기", "plan": "계획 모드로 바꾸기", "default": "기본 모드로 바꾸기",
}

// splitSuggestions: 제안 배열을 하나씩 나눈다(배열이 아니면 통째로 하나).
func splitSuggestions(raw json.RawMessage) []json.RawMessage {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == "[]" {
		return nil
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		return arr
	}
	return []json.RawMessage{raw}
}

// describeSuggestion: 제안 하나를 사람이 읽을 선택지로.
func describeSuggestion(raw json.RawMessage) PermOpt {
	var v struct {
		Type  string `json:"type"`
		Rules []struct {
			ToolName    string `json:"toolName"`
			RuleContent string `json:"ruleContent"`
		} `json:"rules"`
		Behavior    string   `json:"behavior"`
		Mode        string   `json:"mode"`
		Directories []string `json:"directories"`
		Destination string   `json:"destination"`
	}
	_ = json.Unmarshal(raw, &v)
	o := PermOpt{Kind: "other", Scope: v.Destination}
	switch {
	case (v.Type == "addRules" || v.Type == "replaceRules") && (v.Behavior == "" || v.Behavior == "allow") && len(v.Rules) > 0:
		o.Kind = "rules"
		for _, r := range v.Rules {
			if r.RuleContent != "" {
				o.Items = append(o.Items, r.ToolName+"("+r.RuleContent+")")
			} else {
				o.Items = append(o.Items, r.ToolName)
			}
		}
	case v.Type == "setMode" && v.Mode != "":
		o.Kind, o.Mode = "mode", v.Mode
	case v.Type == "addDirectories" && len(v.Directories) > 0:
		o.Kind, o.Items = "dirs", v.Directories
	}
	switch o.Kind {
	case "rules":
		o.Text = "앞으로 묻지 않기: " + strings.Join(o.Items, ", ")
	case "mode":
		o.Text = modeLabel[o.Mode]
		if o.Text == "" {
			o.Text = "모드 바꾸기: " + o.Mode
		}
	case "dirs":
		o.Text = "폴더도 허락: " + strings.Join(o.Items, ", ")
	default:
		o.Text = "제안대로 허락(" + v.Type + ")"
	}
	if l := scopeLabel[o.Scope]; l != "" {
		o.Text += " · " + l
	}
	return o
}

// parseQuestions: 질문 도구 입력에서 질문들을 꺼낸다.
func parseQuestions(input json.RawMessage) []Question {
	var q struct {
		Questions []Question `json:"questions"`
	}
	_ = json.Unmarshal(input, &q)
	return q.Questions
}

// questionInput: 사람의 답을 질문 도구 입력에 넣는다. 답은 질문 글 → 글(고른 이름이나 직접 쓴 글) 또는 글 배열(여러 개 고르기).
// 보인 질문(questions)은 바꾸지 않는다(Claude Code가 바뀐 걸 거절한다).
func questionInput(input json.RawMessage, qs []Question, answers map[string]any) (map[string]any, error) {
	if len(answers) == 0 {
		return nil, errors.New("답이 비어 있습니다")
	}
	byText := map[string]Question{}
	for _, q := range qs {
		byText[q.Question] = q
	}
	out := map[string]any{}
	for k, v := range answers {
		q, ok := byText[k]
		if !ok {
			return nil, errors.New("없는 질문입니다: " + clip(k, 60))
		}
		switch x := v.(type) {
		case string:
			x = strings.TrimSpace(cleanPaste(x))
			if x == "" || len(x) > 2000 {
				return nil, errors.New("답은 1~2000자입니다")
			}
			out[k] = x
		case []any:
			if !q.Multi || len(x) == 0 || len(x) > len(q.Options)+1 {
				return nil, errors.New("여러 개 고르기가 아닌 질문입니다")
			}
			var list []string
			for _, e := range x {
				s, _ := e.(string)
				s = strings.TrimSpace(cleanPaste(s))
				if s == "" || len(s) > 2000 {
					return nil, errors.New("답은 1~2000자입니다")
				}
				list = append(list, s)
			}
			out[k] = strings.Join(list, ", ") // 여러 개 고르기는 쉼표로 잇는다(질문 도구 결과 형식)
		default:
			return nil, errors.New("답 형식이 올바르지 않습니다")
		}
	}
	m := map[string]any{}
	_ = json.Unmarshal(input, &m)
	if m == nil {
		m = map[string]any{}
	}
	m["answers"] = out
	return m, nil
}
