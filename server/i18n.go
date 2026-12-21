package main

// 서버가 내는 한국어 문구(오류, 알림, 권한 이름, 세션 확인 문구)를 요청한 언어로 바꾼다.
// 사전: i18n/<언어>.json = { "한국어 원문": "번역" }. 원문의 {}는 아무 값(Sprintf의 %s·%d 자리)이다.
// 코드는 한국어 그대로 두고, 나가는 길(오류 응답·푸시·JSON 일부)에서만 바꾼다.
// 원문 목록은 scripts/i18n-server.sh가 코드에서 뽑는다(로그·에이전트 프롬프트는 빼고).

import (
	"bytes"
	"embed"
	"encoding/json"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
)

//go:embed i18n/*.json
var i18nFS embed.FS

type i18nDict struct {
	exact map[string]string
	tpls  []i18nTpl // {}가 든 원문(긴 것부터)
}
type i18nTpl struct {
	re  *regexp.Regexp
	out string
}

var i18nDicts = loadI18n()

func loadI18n() map[string]*i18nDict {
	out := map[string]*i18nDict{}
	files, _ := i18nFS.ReadDir("i18n")
	for _, f := range files {
		lang := strings.TrimSuffix(f.Name(), ".json")
		if lang == "ko" {
			continue
		}
		b, err := i18nFS.ReadFile(path.Join("i18n", f.Name()))
		if err != nil {
			continue
		}
		m := map[string]string{}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		d := &i18nDict{exact: map[string]string{}}
		keys := make([]string, 0, len(m))
		for k, v := range m {
			if v == "" {
				continue
			}
			if strings.Contains(k, "{}") {
				keys = append(keys, k)
			} else {
				d.exact[k] = v
			}
		}
		sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
		for _, k := range keys {
			parts := strings.Split(k, "{}")
			for i := range parts {
				parts[i] = regexp.QuoteMeta(parts[i])
			}
			d.tpls = append(d.tpls, i18nTpl{re: regexp.MustCompile(`^(?s)` + strings.Join(parts, `(.*?)`) + `$`), out: m[k]})
		}
		out[lang] = d
	}
	return out
}

// langOf: 요청의 X-Lang(웹이 고른 언어). 없거나 모르는 언어면 ko(그대로).
func langOf(r *http.Request) string {
	if r == nil {
		return "ko"
	}
	l := r.Header.Get("X-Lang")
	if _, ok := i18nDicts[l]; ok {
		return l
	}
	return "ko"
}

// tr은 한 문구를 바꾼다. 맞는 원문이 없으면 그대로. "원문: 자세한 내용"처럼 뒤에 붙은 것은 앞만 바꾼다.
func tr(lang, s string) string {
	d := i18nDicts[lang]
	if d == nil || s == "" {
		return s
	}
	t := strings.TrimSpace(s)
	if v, ok := d.exact[t]; ok {
		return v
	}
	for _, tp := range d.tpls {
		if m := tp.re.FindStringSubmatch(t); m != nil {
			parts := strings.Split(tp.out, "{}")
			var b strings.Builder
			for i, p := range parts {
				b.WriteString(p)
				if i+1 < len(parts) && i+1 < len(m) {
					b.WriteString(tr(lang, m[i+1])) // 원문 자리 순서대로. 자리 값이 사전에 있는 말(권한 이름 등)이면 그것도 바꾼다
				}
			}
			return b.String()
		}
	}
	if i := strings.Index(t, ": "); i > 0 {
		if v, ok := d.exact[t[:i+1]]; ok {
			return v + " " + t[i+2:]
		}
		if v, ok := d.exact[t[:i]]; ok {
			return v + ": " + t[i+2:]
		}
	}
	return s
}

// trParts: "D-01 · 확인 필요"처럼 · 로 이은 문구는 조각마다 바꾼다(푸시 제목 등).
func trParts(lang, s string) string {
	if lang == "ko" {
		return s
	}
	if v := tr(lang, s); v != s {
		return v
	}
	ps := strings.Split(s, " · ")
	for i, p := range ps {
		ps[i] = tr(lang, p)
	}
	return strings.Join(ps, " · ")
}

// trSnap: 세션 상태의 확인 문구를 바꾼 사본으로 바꾼다(원래 세션은 건드리지 않는다).
func trSnap(lang string, sn *Session) {
	if lang == "ko" || sn.Wait == nil {
		return
	}
	w := *sn.Wait
	w.Text = tr(lang, w.Text)
	sn.Wait = &w
}

// i18nErrors: 오류 응답(400 이상, 글자)의 본문을 요청 언어로 바꾼다. 웹소켓·스트림은 건드리지 않는다.
func i18nErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lang := langOf(r)
		if lang == "ko" || r.Header.Get("Upgrade") != "" {
			next.ServeHTTP(w, r)
			return
		}
		ew := &errWriter{ResponseWriter: w, lang: lang}
		next.ServeHTTP(ew, r)
		ew.finish()
	})
}

type errWriter struct {
	http.ResponseWriter
	lang string
	code int
	buf  bytes.Buffer
}

func (e *errWriter) WriteHeader(code int) {
	e.code = code
	if code < 400 || !strings.HasPrefix(e.Header().Get("Content-Type"), "text/plain") {
		e.ResponseWriter.WriteHeader(code)
		e.code = -code // 그대로 흘려보낸다
	}
}
func (e *errWriter) Write(b []byte) (int, error) {
	if e.code >= 400 {
		return e.buf.Write(b)
	}
	return e.ResponseWriter.Write(b)
}
func (e *errWriter) Flush() {
	if f, ok := e.ResponseWriter.(http.Flusher); ok && e.code < 400 {
		f.Flush()
	}
}

// FlushError: http.ResponseController가 쓴다. 안쪽 ResponseWriter의 내보내기 오류를 그대로 넘긴다(MCP 권고 기록, mcp.go).
// 오류 응답(400 이상)은 finish에서 한 번에 쓰므로 여기서는 내보내지 않는다.
func (e *errWriter) FlushError() error {
	if e.code >= 400 {
		return nil
	}
	return http.NewResponseController(e.ResponseWriter).Flush()
}
func (e *errWriter) Unwrap() http.ResponseWriter { return e.ResponseWriter }
func (e *errWriter) finish() {
	if e.code < 400 {
		return
	}
	out := tr(e.lang, strings.TrimSpace(e.buf.String())) + "\n"
	e.Header().Del("Content-Length")
	e.ResponseWriter.WriteHeader(e.code)
	_, _ = e.ResponseWriter.Write([]byte(out))
}

var langEnglishName = map[string]string{"en": "English", "ja": "Japanese", "zh-Hans": "Simplified Chinese", "zh-Hant": "Traditional Chinese (Taiwan)", "es": "Spanish", "fr": "French"}

// langRule: 에이전트에게 주는 한국어 프롬프트 끝에 붙여, 답을 화면 언어로 쓰게 한다(머리글까지 옮긴다).
func langRule(lang string) string {
	name, ok := langEnglishName[lang]
	if !ok {
		return ""
	}
	return "\n\nIMPORTANT: Write the entire answer in " + name + ", including the bold headings (translate them) and the word for \"none\"."
}
