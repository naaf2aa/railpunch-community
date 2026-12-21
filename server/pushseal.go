package main

// 4.7 ② 푸시 본문 감싸기(B-1, 2026-12-05 사용자 결정). 설계: 설계 문서 확정 칸.
//
//   - 기기(rtc device id)마다 무작위 32B 푸시 열쇠와 kid를 둔다(~/.hatch/push.json keys, 0600).
//   - 열쇠는 v1(rp-pq1) 채널이 열릴 때마다 같은 값으로 {"t":"pushkey","k","id"}를 보낸다(rtc.go). v0 채널로는 보내지 않는다.
//     그래서 열쇠 전달도 양자 내성이고, 기기 저장소가 비워져도 다음 연결에서 저절로 돌아온다.
//   - 알림 내용 {title, body, ticket, kind, ans}를 AES-256-GCM(nonce 12B 무작위, AAD "railpunch-push1\n<kid>\n<tag>")으로 감싼다.
//     웹 푸시·APNs의 바깥에는 일반 문구, tag·ticket·kind(와 APNs category)만 평문으로 남는다.
//   - 열쇠가 없는 구독(v1으로 붙기 전, Mac 로컬 창에서 켠 구독)에는 일반 문구만 보낸다. 내용을 평문으로 되돌리지 않는다.
//   - 짝을 끊으면 열쇠와 그 기기에 이어진 구독을 지운다(dropDevice).

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"time"
)

type pushKey struct {
	K     string    `json:"k"`  // base64 32B
	ID    int64     `json:"id"` // kid
	Added time.Time `json:"added"`
}

// pushInner: 감싸는 알림 내용. 앱·웹이 풀어 같은 키 이름으로 읽는다.
type pushInner struct {
	SID    string `json:"sid,omitempty"`
	ReqID  string `json:"reqId,omitempty"`
	Opts   int    `json:"opts,omitempty"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Ticket string `json:"ticket,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Ans    string `json:"ans,omitempty"`   // perm(허용·거절 버튼) | text(글 답하기) | 없음
	AskID  string `json:"askId,omitempty"` // railpunch_ask 질문 id(바깥 평문에는 싣지 않음, 알림 판 F1)
	// 이지 작업 세션 알림만(easy_push.go): 그 일(카드) ticket·일 이름·카드 기준 본문, 소리 없이 바꿔 끼우기
	Card      string `json:"card,omitempty"`
	CardTitle string `json:"cardTitle,omitempty"`
	CardText  string `json:"cardText,omitempty"`
	CardQuiet bool   `json:"cardQuiet,omitempty"`
}

// pushSealed: 바깥에 싣는 감싼 값.
type pushSealed struct {
	V   int    `json:"v"`
	Kid int64  `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

const (
	pushTitleMax = 120 // 글자 수. 감싸기 전 평문이 2.5KB를 넘지 않게(한글 3바이트 기준)
	pushBodyMax  = 500
)

// keyFor: 잠금을 잡은 채 부른다. 기기의 푸시 열쇠(없으면 만들어 저장).
func (p *Push) keyFor(device string) *pushKey {
	if device == "" {
		return nil
	}
	if p.Keys == nil {
		p.Keys = map[string]*pushKey{}
	}
	if k := p.Keys[device]; k != nil {
		return k
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil
	}
	k := &pushKey{K: base64.StdEncoding.EncodeToString(b), ID: time.Now().UnixMilli(), Added: time.Now()}
	p.Keys[device] = k
	p.save()
	return k
}

// pushKeyMsg: v1 채널로 보낼 열쇠 메시지(rtc.go). 열쇠가 없으면 만든다.
func (p *Push) pushKeyMsg(device string) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := p.keyFor(device)
	if k == nil {
		return nil
	}
	return map[string]any{"t": "pushkey", "k": k.K, "id": k.ID}
}

// dropDevice: 짝을 끊은 기기의 열쇠와 그 기기에서 켠 웹 푸시 구독·앱 기기 토큰(APNs·FCM)을 지운다.
func (p *Push) dropDevice(device string) {
	if device == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.Keys, device)
	keep := p.Subs[:0]
	for _, s := range p.Subs {
		if p.SubDev[s.Endpoint] == device {
			delete(p.SubDev, s.Endpoint)
			delete(p.Langs, s.Endpoint)
			continue
		}
		keep = append(keep, s)
	}
	p.Subs = keep
	apps := p.APNs[:0]
	for _, d := range p.APNs {
		if d.Device != device {
			apps = append(apps, d)
		}
	}
	p.APNs = apps
	droids := p.FCM[:0]
	for _, d := range p.FCM {
		if d.Device != device {
			droids = append(droids, d)
		}
	}
	p.FCM = droids
	p.save()
}

func pushAAD(kid int64, tag string) []byte {
	return []byte("railpunch-push1\n" + strconv.FormatInt(kid, 10) + "\n" + tag)
}

// sealPush: 내용을 기기 열쇠로 감싼다. 열쇠가 없거나 실패하면 nil(일반 문구만 보낸다).
func sealPush(k *pushKey, tag string, in pushInner) *pushSealed {
	if k == nil {
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(k.K)
	if err != nil || len(key) != 32 {
		return nil
	}
	defer clear(key)
	in.Title, in.Body = clipRunes(in.Title, pushTitleMax), clipRunes(in.Body, pushBodyMax)
	pt, _ := json.Marshal(in)
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil
	}
	n := make([]byte, 12)
	if _, err := rand.Read(n); err != nil {
		return nil
	}
	e := g.Seal(nil, n, pt, pushAAD(k.ID, tag))
	return &pushSealed{V: 1, Kid: k.ID, N: base64.StdEncoding.EncodeToString(n), E: base64.StdEncoding.EncodeToString(e)}
}

// openPush: 시험용(앱·웹이 하는 일과 같다).
func openPush(k *pushKey, tag string, s *pushSealed) (pushInner, error) {
	var out pushInner
	key, _ := base64.StdEncoding.DecodeString(k.K)
	n, _ := base64.StdEncoding.DecodeString(s.N)
	e, _ := base64.StdEncoding.DecodeString(s.E)
	blk, err := aes.NewCipher(key)
	if err != nil {
		return out, err
	}
	g, _ := cipher.NewGCM(blk)
	pt, err := g.Open(nil, n, e, pushAAD(s.Kid, tag))
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(pt, &out)
	return out, err
}

// pushGeneric: 바깥에 보이는 일반 문구(종류별). 화면 언어로 옮긴다.
func pushGeneric(lang, kind string) (title, body string) {
	switch kind {
	case "ask":
		body = "확인할 일이 있습니다"
	case "done":
		body = "답을 마친 세션이 있습니다"
	case "ticket":
		body = "새 티켓이 있습니다"
	case "device":
		body = "새 기기 승인이 필요합니다"
	case "health":
		body = "Mac 상태 확인이 필요합니다"
	default:
		body = "새 알림이 있습니다"
	}
	return "Railpunch", tr(lang, body)
}

// pushAns: 답을 기다리는 내용의 종류 → 앱 버튼 모양.
func pushAns(w *Wait) string {
	if w == nil || w.Manual {
		return ""
	}
	switch w.Kind {
	case "permission", "trust", "hooks":
		return "perm"
	case "question":
		return "text"
	}
	return ""
}
