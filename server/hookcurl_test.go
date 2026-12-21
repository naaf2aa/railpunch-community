package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// 예전 꼴(12/12 전 상수)과 바이트까지 같아야 한다: Codex 신뢰 해시가 이 글에 걸려 있다.
var oldHookCmds = map[string]string{
	"permHookCmd":    `curl -s -m 600 -X POST -H "Authorization: Bearer $HATCH_HOOK_TOKEN" -H "Content-Type: application/json" --data-binary @- "$HATCH_HOOK_URL?wait=1" 2>/dev/null || true`,
	"hookCmd":        `curl -s -m 2 -X POST -H "Authorization: Bearer $HATCH_HOOK_TOKEN" -H "Content-Type: application/json" --data-binary @- "$HATCH_HOOK_URL" >/dev/null 2>&1 || true`,
	"statusCmd":      `curl -s -m 1 -X POST -H "Authorization: Bearer $HATCH_HOOK_TOKEN" -H "Content-Type: application/json" --data-binary @- "$HATCH_HOOK_URL?status=1" >/dev/null 2>&1; true`,
	"codexNotify":    `curl -s -m 2 -X POST -H "Authorization: Bearer $HATCH_HOOK_TOKEN" -H "Content-Type: application/json" --data-binary "$1" "$HATCH_HOOK_URL" >/dev/null 2>&1 || true`,
	"preToolHookCmd": `out=$(curl -sf -m 330 -X POST -H "Authorization: Bearer $HATCH_HOOK_TOKEN" -H "Content-Type: application/json" --data-binary @- "$HATCH_HOOK_URL?decide=1") || { [ "$HATCH_GATE" = 1 ] || exit 0; echo "Railpunch 관문 서버에 닿지 않아 막았습니다" >&2; exit 2; }; printf %s "$out"`,
}

func TestHookCmdsOldFormUnchanged(t *testing.T) {
	c := buildHookCmds(false)
	got := map[string]string{"hookCmd": c.hook, "permHookCmd": c.perm, "statusCmd": c.status, "codexNotify": c.notify, "preToolHookCmd": c.preTool}
	for k, want := range oldHookCmds {
		if got[k] != want {
			t.Fatalf("%s 예전 꼴이 바뀜\n got: %s\nwant: %s", k, got[k], want)
		}
	}
	// Codex -c hooks는 서버가 무엇을 골랐든 예전 꼴(안 1)
	if codexHookCmd != oldHookCmds["hookCmd"] || codexPermHookCmd != oldHookCmds["permHookCmd"] || codexPreToolHookCmd != oldHookCmds["preToolHookCmd"] {
		t.Fatal("Codex 훅 정의가 바뀌면 /hooks에서 다시 믿어야 한다")
	}
	args := strings.Join(codexArgs(false), "\x00")
	for _, k := range []string{"hookCmd", "permHookCmd", "preToolHookCmd"} {
		if q, _ := jsonQuote(oldHookCmds[k]); !strings.Contains(args, q) {
			t.Fatalf("codexArgs에 예전 %s가 없음", k)
		}
	}
}

func TestHookCmdsNewForm(t *testing.T) {
	c := buildHookCmds(true)
	for name, s := range map[string]string{"hook": c.hook, "perm": c.perm, "status": c.status, "notify": c.notify, "preTool": c.preTool} {
		if strings.Contains(s, "$HATCH_HOOK_TOKEN") || !strings.Contains(s, "/usr/bin/curl -s") || !strings.Contains(s, `--variable %HATCH_HOOK_TOKEN --expand-header "Authorization: Bearer {{HATCH_HOOK_TOKEN}}"`) {
			t.Fatalf("%s 새 꼴: %s", name, s)
		}
		// 토큰 말고는 예전과 같은 글(뒷부분·시간 제한·출력 버리기)
		old := map[string]string{"hook": "hookCmd", "perm": "permHookCmd", "status": "statusCmd", "notify": "codexNotify", "preTool": "preToolHookCmd"}[name]
		conv := strings.Replace(strings.Replace(oldHookCmds[old], `-H "Authorization: Bearer $HATCH_HOOK_TOKEN"`, curlNewAuth, 1), "curl -s", "/usr/bin/curl -s", 1)
		if s != conv {
			t.Fatalf("%s 토큰 말고 다른 곳이 바뀜\n got: %s\nwant: %s", name, s, conv)
		}
	}
	if !strings.HasPrefix(c.preTool, `out=$(/usr/bin/curl -sf -m 330 `) {
		t.Fatalf("preTool: %s", c.preTool)
	}
}

func TestCurlVersionOK(t *testing.T) {
	for in, want := range map[string]bool{
		"curl 8.7.1 (x86_64-apple-darwin26.0) libcurl/8.7.1": true,
		"curl 8.3.0 (x86_64-pc-linux-gnu)":                   true,
		"curl 8.2.1 (x86_64-pc-linux-gnu)":                   false,
		"curl 7.88.1 (x86_64-pc-linux-gnu)":                  false,
		"curl 10.0.0":                                        true,
		"":                                                   false,
		"not curl 9.0":                                       false,
	} {
		if curlVersionOK(in) != want {
			t.Fatalf("%q → %v", in, !want)
		}
	}
}

// 서버가 고른 꼴이 Claude 설정·statusLine·Codex notify에 실린다.
func TestHookCmdsWired(t *testing.T) {
	defer setHookCmds(sysCurlNew())
	for _, nw := range []bool{false, true} {
		setHookCmds(nw)
		st := claudeSettings("")
		c := buildHookCmds(nw)
		for _, s := range []string{c.hook, c.perm, c.preTool} {
			b, _ := jsonQuote(s)
			if !strings.Contains(st, b) {
				t.Fatalf("new=%v Claude 설정에 명령이 없음: %s", nw, s)
			}
		}
		if statusCmd != c.status || codexNotify != c.notify {
			t.Fatalf("new=%v status·notify", nw)
		}
		if codexHookCmd != oldHookCmds["hookCmd"] {
			t.Fatalf("new=%v Codex 훅이 바뀜", nw)
		}
	}
}

func jsonQuote(s string) (string, error) {
	b, err := json.Marshal(s) // claudeSettings와 같은 이스케이프(> & 등)
	return strings.Trim(string(b), `"`), err
}
