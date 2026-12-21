package main

import (
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// S42: QR 기본 주소는 app.railpun.ch, 새 주소에서 짝 맺은 기기를 승인하면 옛 주소 기기의 웹 푸시 구독을 지운다.
func TestAppOriginPair(t *testing.T) {
	s, err := newServer(serverCfg{Addr: "127.0.0.1:4317", Origins: "http://localhost:5179," + appOrigin + ",https://railpun.ch", Root: t.TempDir(), Home: t.TempDir(), State: t.TempDir(), DefDir: t.TempDir()})
	if err != nil || s.rtc == nil {
		t.Fatal(err)
	}
	if s.pubBase != appOrigin {
		t.Fatalf("QR 기본 주소: %q", s.pubBase)
	}
	r := s.rtc
	r.mu.Lock()
	r.devices = append(r.devices,
		rtcDevice{ID: "dev-old", Kind: "web"},                                // 출처 기록 없는 옛 기기
		rtcDevice{ID: "dev-old2", Kind: "web", Origin: "https://railpun.ch"}, // 옛 주소
		rtcDevice{ID: "dev-new", Kind: "web", Origin: appOrigin, Pending: true})
	r.mu.Unlock()
	p := s.push
	p.mu.Lock()
	for _, e := range []string{"https://push/old", "https://push/old2", "https://push/mac", "https://push/new"} {
		p.Subs = append(p.Subs, webpush.Subscription{Endpoint: e})
	}
	p.setSubDev("https://push/old", "dev-old")
	p.setSubDev("https://push/old2", "dev-old2")
	p.setSubDev("https://push/new", "dev-new")
	p.mu.Unlock()
	r.dropOldOriginPush()
	var left []string
	for _, x := range p.Subs {
		left = append(left, x.Endpoint)
	}
	if strings.Join(left, ",") != "https://push/mac,https://push/new" {
		t.Fatalf("남은 구독: %v", left)
	}
}
