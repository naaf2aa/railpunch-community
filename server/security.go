package main

// 보안 도우미: 입력 거르기, 감사 기록, 요청한 쪽 알아내기.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// cleanPaste는 붙여넣기로 보낼 글에서 제어 문자를 지운다. ESC가 없으면 붙여넣기 끝 표시(ESC[201~)를
// 흉내 내 붙여넣기 구간을 빠져나올 수 없다. 줄바꿈·탭만 남긴다(C0, DEL, C1 모두 제거).
func cleanPaste(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\r':
			b.WriteRune('\n')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == utf8.RuneError:
			// 버림(깨진 UTF-8 바이트도)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// 요청한 쪽: 이 Mac(토큰), 짝 맺은 기기(WebRTC), Cloudflare 로그인, 세션 안의 에이전트(훅 토큰).
type actorKey struct{}

func actorOf(r *http.Request) string {
	if v, ok := r.Context().Value(rtcAuthKey{}).(string); ok {
		return "device:" + v
	}
	if v, ok := r.Context().Value(actorKey{}).(string); ok {
		return v
	}
	return "unknown"
}

// 감사 기록: ~/.hatch/audit.log 에 한 줄씩 덧붙인다(누가, 무엇을, 어느 세션에).
type audit struct {
	mu   sync.Mutex
	path string
}

func (a *audit) log(actor, action, target, detail string) {
	if a == nil {
		return
	}
	b, _ := json.Marshal(map[string]string{"at": time.Now().Format(time.RFC3339), "actor": actor, "action": action, "target": target, "detail": clip(detail, 200)})
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

func newAudit(state string) *audit { return &audit{path: filepath.Join(state, "audit.log")} }
