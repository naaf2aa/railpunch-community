package main

import (
	"fmt"
	"log"
	"regexp"
	"strings"
	"unicode/utf8"
)

var archiveSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?is)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`),
	regexp.MustCompile(`(?i)\b(?:(?:bearer|basic)[ \t]+[a-z0-9._~+/=-]+|session[ \t]+[a-z0-9._~+/=-]{12,})`),
	regexp.MustCompile(`(?i)\b(?:https?://)?hooks\.slack\.com/services/[a-z0-9_/-]+`),
	regexp.MustCompile(`\b(?:sk_|npm_)[A-Za-z0-9_-]+|AIza[A-Za-z0-9_-]{35}`),
	regexp.MustCompile(`(?i)\b(?:sk-(?:ant-|proj-)?[a-z0-9_-]{16,}|xox[a-z]-[a-z0-9-]{10,}|(?:AKIA|ASIA)[A-Z0-9]{16}|[a-f0-9]{48}|[a-f0-9]{64})\b`),
	regexp.MustCompile(`(?i)\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`),
}
var archiveSecretAssignment = regexp.MustCompile(`(?im)((?:비밀번호|암호|토큰|\b[a-z0-9_.-]*(?:token|secret|password|passphrase|passwd|api[_-]?key|private[_-]?key|access[_-]?key|client[_-]?secret|authorization))["']?[ \t]*[:=][ \t]*)(?:"(?:\\.|[^"\r\n])*"|'(?:\\.|[^'\r\n])*'|[^ \t\r\n,;}]+)`)
var archiveSecretQuery = regexp.MustCompile(`(?i)([?&](?:token|session|ticket|api[_-]?key|access[_-]?token|password|secret)=)[^&#\s"'<>]+`)

func (s *Server) redactArchiveInput(text string) string {
	if s.token != "" {
		text = strings.ReplaceAll(text, s.token, "***")
	}
	text = redactGit(text)
	for _, pattern := range archiveSecretPatterns {
		text = pattern.ReplaceAllString(text, "***")
	}
	text = archiveSecretQuery.ReplaceAllString(text, "${1}***")
	return archiveSecretAssignment.ReplaceAllString(text, "${1}***")
}

func (s *Server) archiveSummaryInput(it ShelfItem, conv string) string {
	meta := s.redactArchiveInput(fmt.Sprintf("티켓: %s\n프로젝트: %s\n요청: %s", it.Ticket, it.Project, it.Title))
	return meta + "\n\n<transcript>\n" + clipTail(s.redactArchiveInput(conv), 150_000) + "\n</transcript>"
}

// 짧은 대화(없으면 화면 기록)는 비밀값을 가린 전문을 요약으로 쓴다.
// 마지막 반환값은 위키에 보낼 요약이 있는지다.
const shortArchiveChars = 1200

func (s *Server) archiveSummary(it ShelfItem, conv, lang string, call func(ShelfItem, string, string) (string, error)) (string, string, bool) {
	if it.Keep == "transcript" {
		return it.Summary, "", false
	}
	if strings.TrimSpace(conv) == "" {
		// 원문이 없는 경우에는 기존 복구 오류를 유지하고 절약 횟수에서 뺀다.
		title, _, _ := strings.Cut(strings.TrimSpace(s.redactArchiveInput(it.Title)), "\n")
		if title == "" {
			title = strings.TrimSpace(it.Ticket)
		}
		if title == "" {
			title = "보관한 세션"
		}
		return clip(title, 160), "요약할 대화가 없습니다", false
	}
	if utf8.RuneCountInString(strings.TrimSpace(conv)) <= shortArchiveChars {
		bgAdd("summary", bgAgg{Skipped: 1})
		return s.redactArchiveInput(conv), "", true
	}
	sum, err := call(it, conv, lang)
	if err != nil {
		log.Printf("보관 요약 실패 %s: %v", it.ID, err)
		return it.Summary, "요약을 만들지 못했습니다: " + err.Error(), false
	}
	return sum, "", true
}
