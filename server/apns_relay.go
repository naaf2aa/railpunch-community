package main

// iPhone 앱 알림 중계(1.4.0, 설계 문서, 감사 반영).
// ~/.hatch/apns.json 직접 보내기(개발용)가 없으면, Mac마다 안내 서버 연결(edge.go call, rid·10초)로 {t:"push"}를 보낸다.
// Worker(edge/src/pushrelay.ts)가 문구·topic·collapse-id를 정하고 .p8을 가진다. Mac은 토큰·kind·lang·cat·tag·ticket·sealed만 준다.
//   - 토큰은 소문자로 바꿔 보내고, 64자 미만 옛 토큰은 보내지 않는다(Worker는 ^[0-9a-f]{64,200}$만 받음).
//   - tag·ticket이 Worker 꼴(^[A-Za-z0-9._:·-]{0,64}$, 한글 세션 id 등)에 맞지 않으면 tag는 sha256 앞 16자로 바꾸고 ticket은 비운다
//     (감싼 안쪽 ticket은 그대로라 앱은 풀면 바로 연다).
//   - 답: gone이면 토큰을 지운다. off(Worker에 열쇠 없음)는 한 번만 로그. 나머지는 로그 한 줄이고 다시 보내지 않는다(1.4.0).
//   - Live Activity(activity.go)는 1.4.1까지 직접 보내기만.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"regexp"
	"strings"
	"sync"
)

var relayTagRe = regexp.MustCompile(`^[A-Za-z0-9._:·-]{0,64}$`)

var relayLangs = map[string]bool{"ko": true, "en": true, "ja": true, "zh-Hans": true, "zh-Hant": true, "es": true, "fr": true}
var relayKinds = map[string]bool{"ask": true, "done": true, "ticket": true, "device": true, "health": true}

// relayTag: Worker 꼴이 아니면 sha256 앞 16자(같은 tag는 같은 값이라 묶음·겹치기는 그대로).
func relayTag(t string) string {
	if relayTagRe.MatchString(t) {
		return t
	}
	h := sha256.Sum256([]byte(t))
	return "h-" + hex.EncodeToString(h[:8])
}

func relayTicket(t string) string {
	if relayTagRe.MatchString(t) {
		return t
	}
	return ""
}

// relayFrame: 기기 하나에 보낼 프레임. ok=false면 보내지 않는다(옛 토큰).
func relayFrame(t apnsTarget, m pushMsg) (map[string]any, bool) {
	tok := strings.ToLower(t.d.Token)
	if len(tok) < 64 {
		return nil, false
	}
	lang := t.d.Lang
	if lang == "" {
		lang = "ko"
	}
	if !relayLangs[lang] {
		lang = "en"
	}
	kind := m.Kind
	if !relayKinds[kind] {
		kind = "other"
	}
	tag := relayTag(m.Tag)
	sl := sealPush(t.key, tag, apnsInner(m, t.d.Lang)) // AAD도 바깥에 실을 tag로: 앱은 바깥 tag로 푼다(PushSeal.swift:80, 검토·검토 ①)
	f := map[string]any{"t": "push", "plat": "apns", "env": t.d.Env, "token": tok, "kind": kind, "lang": lang,
		"cat": apnsCategory(m, sl != nil), "tag": tag, "ticket": relayTicket(m.Ticket)}
	if f["env"] != "sandbox" {
		f["env"] = "production"
	}
	if sl != nil {
		f["sealed"] = map[string]any{"v": sl.V, "kid": sl.Kid, "n": sl.N, "e": sl.E}
	}
	return f, true
}

func (p *Push) relayCall() func(map[string]any) ([]byte, error) {
	if p == nil || p.relay == nil {
		return nil
	}
	return p.relay()
}

var relayShortOnce sync.Map // 옛 토큰 끝 8자 → 로그 한 번

// relayAPNs: 기기마다 안내 서버에 보내고, 사라진 토큰을 돌려준다.
func (p *Push) relayAPNs(call func(map[string]any) ([]byte, error), devs []apnsTarget, m pushMsg) (dead []string) {
	for _, t := range devs {
		tail := t.d.Token
		if len(tail) > 8 {
			tail = tail[len(tail)-8:]
		}
		f, ok := relayFrame(t, m)
		if !ok {
			if _, seen := relayShortOnce.LoadOrStore(tail, true); !seen {
				log.Printf("앱 알림 중계 건너뜀 …%s: 옛 기기 토큰(64자 미만)", tail)
			}
			continue
		}
		data, err := call(f)
		if err != nil {
			log.Printf("앱 알림 중계 실패 …%s(%s): %v", tail, t.d.Env, err)
			continue
		}
		var r struct {
			OK         bool   `json:"ok"`
			Code       string `json:"code"`
			RetryAfter int    `json:"retryAfter"`
			Reason     string `json:"reason"`
		}
		if json.Unmarshal(data, &r) != nil {
			log.Printf("앱 알림 중계 답을 읽지 못함 …%s", tail)
			continue
		}
		switch {
		case r.OK:
			p.relayOff.Store(false)
			log.Printf("앱 알림 중계 보냄 …%s(%s)", tail, t.d.Env)
		case r.Code == "gone":
			log.Printf("앱 알림 중계: 사라진 기기 …%s(%s) %s", tail, t.d.Env, clip(r.Reason, 40))
			dead = append(dead, t.d.Token)
		case r.Code == "off":
			if !p.relayOff.Swap(true) {
				log.Printf("앱 알림 꺼짐: 안내 서버에 앱 알림 열쇠가 없습니다(중계 없음)")
			}
			return dead // 다른 기기도 같은 답
		default:
			log.Printf("앱 알림 중계 실패 …%s(%s): %s %s", tail, t.d.Env, clip(r.Code, 20), clip(r.Reason, 40))
		}
	}
	return dead
}
