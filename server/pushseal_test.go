package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// 불변식(4.7 ② B-1): 푸시 바깥에는 일반 문구·tag·ticket·kind만 평문이고, 제목·본문은 기기 열쇠로 감싼다.
// 열쇠가 없으면 일반 문구만 간다(내용을 평문으로 되돌리지 않는다). 다른 알림(tag)의 암호문으로 바꿔 끼우면 열리지 않는다.
func TestPushSealedBodies(t *testing.T) {
	p := loadPush(t.TempDir())
	p.mu.Lock()
	k := p.keyFor("dev-1")
	p.mu.Unlock()
	if k == nil || k.ID == 0 {
		t.Fatal("열쇠를 만들지 못함")
	}
	secret := "rm -rf 해도 될까요? 고객 전화번호 010-1234-5678"
	m := pushMsg{Title: "R-03 · 확인 필요", Body: secret, Tag: "s1", Ticket: "R-03", Kind: "ask", Ans: "perm"}

	// 열쇠 없음: 일반 문구만
	var plain map[string]any
	nb := webPushBody(m, "", nil)
	_ = json.Unmarshal(nb, &plain)
	if strings.Contains(string(nb), "010-1234") || strings.Contains(string(nb), "확인 필요") || plain["e"] != nil || plain["title"] != "Railpunch" || plain["ticket"] != "R-03" {
		t.Fatalf("열쇠 없는 본문에 내용이 새거나 형식이 틀림: %s", nb)
	}

	// 웹 푸시: 감싼 값을 풀면 내용이 그대로
	wb := webPushBody(m, "", k)
	if strings.Contains(string(wb), "010-1234") {
		t.Fatalf("웹 푸시 바깥에 내용이 샘: %s", wb)
	}
	var w struct {
		Title, Body, Tag, Ticket, Kind string
		pushSealed
	}
	_ = json.Unmarshal(wb, &w)
	if w.Title != "Railpunch" || w.Body != "확인할 일이 있습니다" || w.V != 1 || w.Kid != k.ID {
		t.Fatalf("웹 푸시 바깥 형식이 틀림: %s", wb)
	}
	in, err := openPush(k, "s1", &w.pushSealed)
	if err != nil || in.Title != "R-03 · 확인 필요" || in.Body != secret || in.Ticket != "R-03" || in.Kind != "ask" || in.Ans != "perm" {
		t.Fatalf("감싼 내용이 틀림: %+v %v", in, err)
	}
	if _, err := openPush(k, "s2", &w.pushSealed); err == nil {
		t.Fatal("다른 tag로도 열림(AAD 묶기 없음)")
	}

	// APNs: alert는 일반 문구, mutable-content, category는 평문, 내용은 감쌈
	ab := apnsPayload(m, "en", k)
	if strings.Contains(string(ab), "010-1234") {
		t.Fatalf("APNs 바깥에 내용이 샘: %s", ab)
	}
	var a struct {
		Aps map[string]any `json:"aps"`
		pushSealed
		Ticket string `json:"ticket"`
	}
	_ = json.Unmarshal(ab, &a)
	al, _ := a.Aps["alert"].(map[string]any)
	if a.Aps["mutable-content"] != float64(1) || a.Aps["category"] != "ASK" || a.Ticket != "R-03" || al["title"] != "Railpunch" || al["body"] == "확인할 일이 있습니다" {
		t.Fatalf("APNs 형식이 틀림(영어 일반 문구여야 함): %s", ab)
	}
	if in, err := openPush(k, "s1", &a.pushSealed); err != nil || in.Body != secret || in.Title != "R-03 · Needs attention" {
		t.Fatalf("APNs 감싼 내용이 틀림: %+v %v", in, err)
	}

	// 긴 본문은 잘라서 감싸고, 전체가 4KB 안
	m.Body = strings.Repeat("가나다라마바사", 400)
	if b := apnsPayload(m, "", k); len(b) > 4096 {
		t.Fatalf("APNs 본문이 4KB를 넘음: %d", len(b))
	}
	if b := webPushBody(m, "", k); len(b) > 4096 {
		t.Fatalf("웹 푸시 본문이 4KB를 넘음: %d", len(b))
	}
}

// 불변식: 채널로 들어온 구독·앱 토큰은 그 기기에 이어지고, 짝을 끊으면 열쇠·구독·토큰이 함께 지워진다. 로컬 창 구독은 잇지 않는다.
func TestPushDeviceLinkAndDrop(t *testing.T) {
	s := &Server{push: loadPush(t.TempDir())}
	sub := func(endpoint, dev string) {
		b, _ := json.Marshal(webpush.Subscription{Endpoint: endpoint})
		r := httptest.NewRequest("POST", "/api/push/subscribe", strings.NewReader(string(b)))
		if dev != "" {
			r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, dev))
		}
		s.pushSubscribe(httptest.NewRecorder(), r)
	}
	sub("https://push.example/a", "dev-1")
	sub("https://push.example/b", "")
	r := httptest.NewRequest("POST", "/api/push/apns", strings.NewReader(`{"token":"`+strings.Repeat("ab", 32)+`","env":"sandbox"}`))
	r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "dev-1"))
	s.pushAPNs(httptest.NewRecorder(), r)
	p := s.push
	if p.SubDev["https://push.example/a"] != "dev-1" || p.SubDev["https://push.example/b"] != "" || len(p.APNs) != 1 || p.APNs[0].Device != "dev-1" {
		t.Fatalf("구독·토큰이 기기에 이어지지 않음: %v %+v", p.SubDev, p.APNs)
	}
	if m := p.pushKeyMsg("dev-1"); m == nil || m["t"] != "pushkey" {
		t.Fatal("pushkey 메시지가 없음")
	}
	first := p.Keys["dev-1"].K
	if m := p.pushKeyMsg("dev-1"); m["k"] != first {
		t.Fatal("연결마다 같은 열쇠를 다시 보내야 함")
	}
	p.dropDevice("dev-1")
	if p.Keys["dev-1"] != nil || len(p.Subs) != 1 || p.Subs[0].Endpoint != "https://push.example/b" || len(p.APNs) != 0 {
		t.Fatalf("짝 끊기 뒤 남음: keys=%v subs=%v apns=%v", p.Keys, p.Subs, p.APNs)
	}
}

func TestPushAns(t *testing.T) {
	cases := map[string]*Wait{"perm": {Kind: "permission"}, "text": {Kind: "question"}, "": {Kind: "permission", Manual: true}}
	for want, w := range cases {
		if got := pushAns(w); got != want {
			t.Errorf("%+v → %q, 기대 %q", w, got, want)
		}
	}
	if pushAns(nil) != "" {
		t.Error("nil → 빈 값이어야 함")
	}
}

// S13: 쉬는 중이 된 알림은 「번호 · 답을 마쳤습니다」, 본문 「이름(또는 요청 글) · 다음 지시를 기다립니다」. 세션 '끝남'과 겹치지 않는다.
func TestNotifyDoneWording(t *testing.T) {
	sn := &Session{ID: "s1", Name: "위젯 손보기", Prompt: "첫 요청", Meta: json.RawMessage(`{"id":"R-03","text":"위젯 만들기"}`)}
	m := notifyMsg(sn, "답을 마쳤습니다", "")
	if m.Title != "R-03 · 답을 마쳤습니다" || m.Body != "위젯 손보기 · 다음 지시를 기다립니다" || m.Kind != "done" {
		t.Fatalf("문구가 틀림: %+v", m)
	}
	sn.Name = ""
	if m := notifyMsg(sn, "답을 마쳤습니다", ""); m.Body != "위젯 만들기 · 다음 지시를 기다립니다" {
		t.Fatalf("이름 없을 때 요청 글이 아님: %q", m.Body)
	}
	if m := notifyMsg(&Session{ID: "s2"}, "답을 마쳤습니다", ""); m.Body != "다음 지시를 기다립니다" {
		t.Fatalf("빈 이름 처리: %q", m.Body)
	}
	if trParts("en", "R-03 · 답을 마쳤습니다") != "R-03 · Finished replying" || trParts("en", "위젯 · 다음 지시를 기다립니다") != "위젯 · Waiting for your next instruction" {
		t.Fatal("영어 번역이 빠짐")
	}
	if _, b := pushGeneric("", "done"); b != "답을 마친 세션이 있습니다" {
		t.Fatalf("바깥 일반 문구: %q", b)
	}
}

// S21: 구독을 기기에 이을 때 로그 한 줄(봉인 여부). endpoint 전체·열쇠는 찍지 않는다.
func TestSubDevLog(t *testing.T) {
	h := host("https://web.push.apple.com/QGBkNZbSECRETPATH")
	for _, c := range []struct {
		dev  string
		key  bool
		want string
	}{
		{"", false, "기기 채널 밖에서 옴(봉인하지 않음)"},
		{"dev-1", false, "기기 dev-1에 이음(아직 푸시 열쇠 없음, 봉인하지 않음)"},
		{"dev-1", true, "기기 dev-1에 이음(봉인함)"},
	} {
		got := subDevLog(h, c.dev, c.key)
		if !strings.HasSuffix(got, c.want) || strings.Contains(got, "SECRETPATH") {
			t.Fatalf("%q", got)
		}
	}
}

// S21 감사: 채널로 오는 구독(Keys 읽기)과 v1 채널이 열릴 때 열쇠 만들기(Keys 쓰기)가 동시에 와도 맵 경합이 없다(-race로 확인).
func TestSubscribeKeyForConcurrent(t *testing.T) {
	s := &Server{push: loadPush(t.TempDir())}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			s.push.mu.Lock()
			s.push.keyFor("dev-" + string(rune('a'+i%26)) + string(rune('a'+i/26)))
			s.push.mu.Unlock()
		}
	}()
	for i := 0; i < 50; i++ {
		r := httptest.NewRequest("POST", "/api/push/subscribe", strings.NewReader(`{"endpoint":"https://web.push.apple.com/x`+string(rune('a'+i%26))+`","keys":{"p256dh":"a","auth":"b"}}`))
		r = r.WithContext(context.WithValue(r.Context(), rtcAuthKey{}, "dev-aa"))
		s.pushSubscribe(httptest.NewRecorder(), r)
	}
	<-done
}
