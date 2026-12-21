package main

// 1.2.0 ⑦ 휴대폰이 주인 Mac을 거쳐 일꾼 세션을 다룰 때의 허용 목록. 설계: 설계 문서 2·8절.
//   - 막는 목록이 아니라 허용 목록이다. 표에 없는 방법·경로는 모두 not-allowed.
//   - 주인(1차, peers_mac.go 휴대폰 입구)과 일꾼(2차, via가 붙은 요청)이 같은 함수를 쓴다.
//   - 정리: 쿼리 떼기, 끝 「/」 하나 지우기, 조각마다 퍼센트 인코딩을 한 번 풀기(한글 세션 id 「기-01」이 %EA%B8%B0-01로 온다).
//     푼 조각에 「/」「\」「%」·제어 문자가 있거나 「.」「..」·빈 조각(//)이면 거절한다. 그래서 %2F·%252F 우회는 막히고 한글 id는 지난다.
//     틀과는 대소문자까지 정확히 맞아야 한다. 세션 id 조각은 sessionIDOK(session_id.go, 검토)로 본다.
//   - 일꾼 2차 검사는 주인 코드의 실수를 막는다. 털린 주인은 via를 빼고 보낼 수 있어 막지 못한다(설계상 한계, README 보안 표).

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var (
	viaMacRe = regexp.MustCompile(`^[a-z2-7]{26}$`)        // Mac id(base32 소문자 26자, edge codes.ts·peers_mac과 같음)
	viaVerRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`) // 목록 판 ?v=
)

// viaRule: 방법 + 경로 틀. 틀의 「{id}」 조각은 sessionIDOK에 맞는 한 조각.
type viaRule struct{ method, tmpl string }

// viaAllowed: 일꾼 경로(설계 2절 표). 바꿀 때는 설계 노트 2절과 시험(via_allow_test.go)을 같이 고친다.
// 일부러 넣지 않는 것(개발총괄 12/9): 보관 archive·지우기 trash·보관함 shelf/{id}/{act}·멈춘 일 stopped/{resume|handoff|revert}·산출물 outputs/{open|check|remove}.
var viaAllowed = []viaRule{
	// 목록
	{"GET", "/api/sessions"},
	{"GET", "/api/shelf"},
	// 답하기
	{"POST", "/api/sessions/{id}/answer"},
	{"POST", "/api/sessions/{id}/ask/answer"}, // railpunch_ask(8-8, PRODUCT 결정 23)
	{"POST", "/api/plans/{id}/pick"},
	{"GET", "/api/plans/{id}"},
	{"POST", "/api/sessions/{id}/deliver"}, // 다른 세션이 걸어 둔 글 [보내기]·[버리기](개발총괄 12/9)
	// 입력
	{"POST", "/api/sessions/{id}/input"},
	// 끝내기(웹·앱은 확인 창, 주인 audit에도 남김)
	{"POST", "/api/sessions/{id}/end"},
	{"DELETE", "/api/sessions/{id}"},
	// 새 요청(본문의 경로 칸은 주인이 지우고, choices 밖 프로젝트는 주인이 막는다)
	{"GET", "/api/projects"},
	{"GET", "/api/setup"},
	{"POST", "/api/sessions"},
	{"GET", "/api/models"}, // 새 요청 고급(모델 목록, 개발총괄 12/9)
	// 그 밖: 사람 화면 꾸미기
	{"POST", "/api/sessions/{id}/title"},
	{"PUT", "/api/sessions/{id}/tags"},
	{"PATCH", "/api/sessions/{id}/mark"},
}

// viaKeepQuery: 넘길 때 남기는 쿼리(나머지는 버린다).
var viaKeepQuery = map[string][]string{"GET /api/sessions": {"v"}}

// viaClean: 쿼리를 떼고 끝 「/」 하나를 지우고, 조각마다 한 번 푼다. 우회 모양이면 ok=false. segs는 푼 조각.
func viaClean(raw string) (segs []string, q string, ok bool) {
	p, q, _ := strings.Cut(raw, "?")
	if !strings.HasPrefix(p, "/") {
		return nil, "", false
	}
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	for _, part := range strings.Split(p[1:], "/") {
		d, err := url.PathUnescape(part)
		if err != nil || d == "" || d == "." || d == ".." || strings.ContainsAny(d, "/\\%") || strings.IndexFunc(d, unicode.IsControl) >= 0 {
			return nil, "", false
		}
		segs = append(segs, d)
	}
	return segs, q, true
}

// viaJoin: 푼 조각을 다시 한 모양으로(넘길 때 쓴다).
func viaJoin(segs []string) string {
	out := make([]string, len(segs))
	for i, s := range segs {
		out[i] = url.PathEscape(s)
	}
	return "/" + strings.Join(out, "/")
}

func viaMatch(tmpl string, segs []string) bool {
	ts := strings.Split(tmpl[1:], "/")
	if len(ts) != len(segs) {
		return false
	}
	for i := range ts {
		if ts[i] == "{id}" {
			if !sessionIDOK(segs[i]) {
				return false
			}
		} else if ts[i] != segs[i] {
			return false
		}
	}
	return true
}

// allowVia: 휴대폰이 주인을 거쳐 일꾼에 보내는 요청(일꾼 쪽 경로 /api/…). fwd는 넘길 경로(남길 쿼리만 붙임).
func allowVia(method, raw string) (string, bool) {
	segs, q, ok := viaClean(raw)
	if !ok {
		return "", false
	}
	for _, r := range viaAllowed {
		if r.method != method || !viaMatch(r.tmpl, segs) {
			continue
		}
		fwd := viaJoin(segs)
		if keep := viaKeepQuery[r.method+" "+r.tmpl]; len(keep) > 0 && q != "" {
			if vals, err := url.ParseQuery(q); err == nil {
				out := url.Values{}
				for _, k := range keep {
					if v, ok := vals[k]; ok && len(v) == 1 && viaVerRe.MatchString(v[0]) {
						out.Set(k, v[0])
					}
				}
				if len(out) > 0 {
					fwd += "?" + out.Encode()
				}
			}
		}
		return fwd, true
	}
	return "", false
}

// allowPhoneMacs: 주인 쪽 휴대폰 입구(8-1). /api/macs 목록·일꾼 목록·choices·⑧ 보내기, 그리고 /api/macs/{mac}/api/{rest}는 rest를 allowVia로.
// fwd는 정리된 경로(rest면 「/api/macs/{mac}/api」 + allowVia 결과). Mac 관리(pair·confirm·PATCH·DELETE)·wiki·git·다리 웹소켓은 없다.
func allowPhoneMacs(method, raw string) (string, bool) {
	segs, q, ok := viaClean(raw)
	if !ok || len(segs) < 2 || segs[0] != "api" || segs[1] != "macs" {
		return "", false
	}
	if len(segs) == 2 {
		if method == "GET" {
			return "/api/macs", true
		}
		return "", false
	}
	mac := segs[2]
	if !viaMacRe.MatchString(mac) {
		return "", false
	}
	base, tail := "/api/macs/"+mac, segs[3:]
	switch {
	case method == "GET" && len(tail) == 1 && tail[0] == "sessions":
		if vals, err := url.ParseQuery(q); err == nil {
			if v := vals.Get("v"); v != "" && viaVerRe.MatchString(v) {
				return base + "/sessions?v=" + v, true
			}
		}
		return base + "/sessions", true
	case method == "GET" && len(tail) == 1 && tail[0] == "choices":
		return base + "/choices", true
	case method == "POST" && len(tail) == 3 && tail[0] == "sessions" && tail[2] == "message" && sessionIDOK(tail[1]):
		return base + "/sessions/" + url.PathEscape(tail[1]) + "/message", true
	case len(tail) >= 2 && tail[0] == "api":
		r := viaJoin(tail)
		if q != "" {
			r += "?" + q
		}
		if fwd, ok := allowVia(method, r); ok {
			return base + fwd, true
		}
	}
	return "", false
}

// viaSessKey: 데이터 채널 s 「<일꾼 Mac id>/<세션 id>」 엄격 검사(8-9). s는 JSON 그대로의 UTF-8이라 풀지 않는다.
// 이 주인의 일꾼인지·revoked인지는 부르는 쪽(rtc 다리, 검토)이 본다.
func viaSessKey(s string) (mac, sid string, ok bool) {
	mac, sid, found := strings.Cut(s, "/")
	if !found || !viaMacRe.MatchString(mac) || !sessionIDOK(sid) {
		return "", "", false
	}
	return mac, sid, true
}
