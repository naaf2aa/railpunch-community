package main

// 1.3.0 짝 기기 구분(R-09 12/10, 실기에서 짝 기기를 가리지 못함): 짝 맺을 때 기기가 보내는 설명(client: OS·브라우저 이름만),
// 사용자가 Mac 화면에서 붙이는 이름(label), 내보낼 때만 계산하는 「시험 주소」 표시(testOrigin).
// 설명은 정해진 이름만 받는다 — 판 번호·기기 모델·아무 글이나 줄에 보이지 않게. 옛 기록은 칸이 없어 빈 값으로 읽힌다.

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// devClient: 짝 맺은 기기의 OS·브라우저 이름(앱은 browser 없음)과 홈 화면 앱 여부(웹만, 검토 12/10). 모두 비면 기록에 남기지 않는다.
type devClient struct {
	OS      string `json:"os,omitempty"`
	Browser string `json:"browser,omitempty"`
	Home    bool   `json:"home,omitempty"` // 웹이 홈 화면 앱(display-mode standalone)으로 짝 맺음. bool만 받는다
}

var (
	clientOSNames      = []string{"iOS", "iPadOS", "Android", "macOS", "Windows", "Linux", "ChromeOS"}
	clientBrowserNames = []string{"Safari", "Chrome", "Firefox", "Edge", "Samsung Internet", "Opera", "Whale"}
)

// pickName: 대소문자를 무시하고 목록에 있는 이름이면 목록의 표기로, 아니면 빈 값.
func pickName(v string, names []string) string {
	v = strings.TrimSpace(v)
	for _, n := range names {
		if strings.EqualFold(v, n) {
			return n
		}
	}
	return ""
}

// cleanClient: 기기가 보낸 설명을 정해진 이름으로만 남긴다. 앱·Mac은 브라우저·홈 화면 표시를 버린다.
func cleanClient(in *devClient, kind string) *devClient {
	if in == nil {
		return nil
	}
	c := devClient{OS: pickName(in.OS, clientOSNames), Browser: pickName(in.Browser, clientBrowserNames), Home: in.Home}
	if kind == "app" || kind == "mac" {
		c.Browser, c.Home = "", false
	}
	if c == (devClient{}) {
		return nil
	}
	return &c
}

// uaClient: Mac에 바로 온 짝 요청(안내 서버를 거치지 않음)에서 기기가 설명을 보내지 않았을 때만 UA로 가린다.
// 이름만 뽑는다(판 번호·모델은 버림). 가리지 못하면 빈 값.
func uaClient(ua string) devClient {
	var c devClient
	switch {
	case strings.Contains(ua, "iPad"):
		c.OS = "iPadOS"
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPod"):
		c.OS = "iOS"
	case strings.Contains(ua, "Android"):
		c.OS = "Android"
	case strings.Contains(ua, "CrOS"):
		c.OS = "ChromeOS"
	case strings.Contains(ua, "Windows"):
		c.OS = "Windows"
	case strings.Contains(ua, "Macintosh"), strings.Contains(ua, "Mac OS X"):
		c.OS = "macOS"
	case strings.Contains(ua, "Linux"):
		c.OS = "Linux"
	}
	if !strings.HasPrefix(ua, "Mozilla/") { // 앱(URLSession)·도구는 브라우저가 아니다
		return c
	}
	switch {
	case strings.Contains(ua, "SamsungBrowser/"):
		c.Browser = "Samsung Internet"
	case strings.Contains(ua, "Whale/"):
		c.Browser = "Whale"
	case strings.Contains(ua, "Edg/"), strings.Contains(ua, "EdgA/"), strings.Contains(ua, "EdgiOS/"):
		c.Browser = "Edge"
	case strings.Contains(ua, "OPR/"), strings.Contains(ua, "OPT/"):
		c.Browser = "Opera"
	case strings.Contains(ua, "Firefox/"), strings.Contains(ua, "FxiOS/"):
		c.Browser = "Firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS/"):
		c.Browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		c.Browser = "Safari"
	}
	return c
}

// pairClient: 짝 맺기 요청의 설명. 본문 client가 있으면 그것(정해진 이름만, 꼴이 틀리면 설명만 버리고 짝은 그대로),
// 없고 Mac에 바로 온 요청이면 UA. 안내 서버를 거친 요청(X-Railpunch-Client-Ip)은 UA가 안내 서버의 것이라 쓰지 않는다.
func pairClient(raw json.RawMessage, kind string, req *http.Request) *devClient {
	if len(raw) > 0 && string(raw) != "null" {
		var in devClient
		if json.Unmarshal(raw, &in) != nil {
			return nil
		}
		return cleanClient(&in, kind)
	}
	if req.Header.Get("X-Railpunch-Client-Ip") != "" {
		return nil
	}
	c := uaClient(req.UserAgent())
	return cleanClient(&c, kind)
}

// testOrigin: 짝 맺은 화면 주소가 railpun.ch(·*.railpun.ch)가 아니면 시험 주소. 옛 기록(빈 값)은 운영으로 본다.
func testOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return true
	}
	h := strings.ToLower(u.Hostname())
	return !(u.Scheme == "https" && (h == "railpun.ch" || strings.HasSuffix(h, ".railpun.ch")))
}

const (
	labelMax         = 40
	labelTooLongMsg  = "기기 이름은 40자까지 쓸 수 있습니다"
	labelBadCharsMsg = "기기 이름에 쓸 수 없는 글자가 있습니다"
)

// cleanLabel: 앞뒤 빈칸을 자르고, 제어·서식(방향 바꾸기 등) 글자와 줄바꿈이 있으면 거절, 40자 넘으면 거절.
func cleanLabel(s string) (string, string) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) {
		return "", "bad-label"
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == ' ' || r == ' ' {
			return "", "bad-label"
		}
	}
	if utf8.RuneCountInString(s) > labelMax {
		return "", "label-too-long"
	}
	return s, ""
}

// POST /api/rtc/devices/{id}/label (Mac 화면 토큰만): 짝 기기에 사용자가 이름을 붙인다. 빈 값이면 지워 원래 이름으로.
func (r *RTC) setLabel(w http.ResponseWriter, req *http.Request) {
	lang := langOf(req)
	if actorOf(req) != "mac" {
		writeCode(w, 403, "mac-only", tr(lang, "이 Mac 화면에서만 바꿀 수 있습니다"), nil)
		return
	}
	var in struct {
		Label *string `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<10)).Decode(&in) != nil || in.Label == nil {
		writeCode(w, 400, "bad-request", tr(lang, "요청 형식이 올바르지 않습니다"), nil)
		return
	}
	label, bad := cleanLabel(*in.Label)
	switch bad {
	case "label-too-long":
		writeCode(w, 400, bad, tr(lang, labelTooLongMsg), map[string]any{"max": labelMax})
		return
	case "bad-label":
		writeCode(w, 400, bad, tr(lang, labelBadCharsMsg), nil)
		return
	}
	id := req.PathValue("id")
	r.mu.Lock()
	d := r.device(id)
	if d != nil {
		d.Label = label
		r.save()
	}
	r.mu.Unlock()
	if d == nil {
		writeCode(w, 404, "no-device", tr(lang, "없는 기기입니다"), nil)
		return
	}
	r.s.audit.log("mac", "device-label", id, label)
	log.Printf("짝 기기 이름 바꿈: %s → %q", id, label)
	writeJSON(w, map[string]any{"ok": true, "id": id, "label": label})
}
