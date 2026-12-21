package main

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// 원문은 시작 훅 처리 중에만 사용하고, 완료 훅까지는 예상 Git 지문만 보관한다.
func predictedBlob(mode, text string) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d%c", len(text), 0)
	io.WriteString(h, text)
	return fmt.Sprintf("%s %x", mode, h.Sum(nil))
}

func predictEdit(p, before, tool string, input json.RawMessage, section string) string {
	if before == "" {
		return ""
	}
	mode := "100644"
	exists := before != "deleted"
	var original string
	if exists {
		mode, _, _ = strings.Cut(before, " ")
		// 지문을 뜬 직후 변경된 파일도 받아들이지 않는다.
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			return ""
		}
		file, err := os.Open(p)
		if err != nil {
			return ""
		}
		defer file.Close()
		fi, err := file.Stat()
		if err != nil || !os.SameFile(info, fi) {
			return ""
		}
		data, err := io.ReadAll(io.LimitReader(file, snapFileMax+1))
		if err != nil || int64(len(data)) > snapFileMax {
			return ""
		}
		original = string(data)
		if predictedBlob(mode, original) != before {
			return ""
		}
	}
	var text string
	var ok bool
	if tool == "apply_patch" {
		header, body, _ := strings.Cut(section, "\n")
		switch {
		case strings.HasPrefix(header, "*** Delete File: ") && exists && body == "":
			return "deleted"
		case strings.HasPrefix(header, "*** Add File: ") && !exists:
			var out strings.Builder
			for line := range strings.SplitSeq(body, "\n") {
				if !strings.HasPrefix(line, "+") {
					return ""
				}
				out.WriteString(line[1:])
				out.WriteByte('\n')
			}
			text, ok = out.String(), true
		case strings.HasPrefix(header, "*** Update File: ") && exists:
			text, ok = applyRecoveryHunks(original, body)
		}
	} else {
		text, ok = predictClaudeEdit(original, exists, tool, input)
	}
	if !ok || int64(len(text)) > snapFileMax {
		return ""
	}
	return predictedBlob(mode, text)
}

type recoveryReplacement struct {
	Old *string `json:"old_string"`
	New *string `json:"new_string"`
	All bool    `json:"replace_all"`
}

func predictClaudeEdit(text string, exists bool, tool string, input json.RawMessage) (string, bool) {
	var in struct {
		recoveryReplacement
		Content *string               `json:"content"`
		Edits   []recoveryReplacement `json:"edits"`
	}
	if json.Unmarshal(input, &in) != nil {
		return "", false
	}
	switch tool {
	case "Write":
		if in.Content == nil {
			return "", false
		}
		return *in.Content, true
	case "Edit":
		in.Edits = []recoveryReplacement{in.recoveryReplacement}
	case "MultiEdit":
		if len(in.Edits) == 0 {
			return "", false
		}
	default:
		return "", false
	}
	for _, edit := range in.Edits {
		if edit.Old == nil || edit.New == nil {
			return "", false
		}
		old, newText := *edit.Old, *edit.New
		if old == "" {
			if exists {
				return "", false
			}
			text, exists = newText, true
			continue
		}
		n := strings.Count(text, old)
		if n == 0 || (!edit.All && n != 1) || int64(len(text))+int64(n)*int64(len(newText)-len(old)) > snapFileMax {
			return "", false
		}
		text = strings.ReplaceAll(text, old, newText)
	}
	return text, true
}

// 명령·예시가 아닌 실제 패치의 머리줄 순서가 경로 해석 결과와 일치할 때만 연결한다.
func recoverySections(input json.RawMessage, paths []string) map[string]string {
	var patch string
	if json.Unmarshal(input, &patch) != nil {
		var in struct{ Input, Patch string }
		if json.Unmarshal(input, &in) != nil {
			return nil
		}
		patch = in.Input
		if patch == "" {
			patch = in.Patch
		}
	}
	patch = strings.TrimSpace(strings.ReplaceAll(patch, "\r\n", "\n"))
	patch, ok := strings.CutSuffix(patch, "\n*** End Patch")
	if !ok || strings.Contains(patch, "\n*** Move to:") {
		return nil
	}
	heads := patchHeadRe.FindAllStringIndex(patch, -1)
	if len(heads) != len(paths) || len(heads) == 0 || patch[:heads[0][0]] != "*** Begin Patch\n" {
		return nil
	}
	sections := make(map[string]string, len(paths))
	for i, p := range paths {
		if _, duplicate := sections[p]; duplicate {
			return nil
		}
		end := len(patch)
		if i+1 < len(heads) {
			end = heads[i+1][0] - 1
		}
		sections[p] = patch[heads[i][0]:end]
	}
	return sections
}

// 각 변경 구간의 원래 줄이 유일하게 일치해야 한다. 공백 보정이나 추측이 필요하면 보호한다.
func applyRecoveryHunks(original, body string) (string, bool) {
	if original != "" && !strings.HasSuffix(original, "\n") {
		original += "\n"
	}
	remaining := "\n" + original
	var out strings.Builder
	lines := strings.Split(body, "\n")
	for i := 0; i < len(lines); {
		if lines[i] != "@@" && !strings.HasPrefix(lines[i], "@@ ") {
			return "", false
		}
		i++
		var old, next strings.Builder
		for i < len(lines) && !strings.HasPrefix(lines[i], "@@") {
			line := lines[i]
			i++
			if line == "*** End of File" && i == len(lines) {
				break
			}
			if line == "" {
				line = " "
			}
			switch line[0] {
			case ' ', '-', '+':
				if line[0] != '+' {
					old.WriteString(line[1:])
					old.WriteByte('\n')
				}
				if line[0] != '-' {
					next.WriteString(line[1:])
					next.WriteByte('\n')
				}
			default:
				return "", false
			}
		}
		if old.Len() == 0 {
			return "", false
		}
		pattern := "\n" + old.String()
		at := strings.Index(remaining, pattern)
		if at < 0 || strings.Index(remaining[at+1:], pattern) >= 0 {
			return "", false
		}
		out.WriteString(remaining[1 : at+1])
		out.WriteString(next.String())
		remaining = remaining[at+old.Len():]
	}
	out.WriteString(remaining[1:])
	return out.String(), true
}
