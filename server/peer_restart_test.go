package main

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestMacRestartBeforeCreate(t *testing.T) {
	owner, worker, id, dev := pairOnline(t)
	var creates atomic.Int32
	// 실제 셸을 띄우지 않고 일꾼 HTTP 처리기에 도달한 횟수를 센다.
	worker.mux.HandleFunc("POST railpunch.local/api/sessions", func(w http.ResponseWriter, r *http.Request) {
		creates.Add(1)
		writeJSON(w, map[string]string{"id": "A-1"})
	})
	// 재시작으로 응답이 끊겼지만 주인에게는 아직 닫힘이 전달되지 않았다.
	// 다음 프레임이 도착할 때 옛 연결을 닫아 이 구간을 결정적으로 만든다.
	worker.rtc.mu.Lock()
	old := worker.rtc.conns[dev]
	worker.rtc.mu.Unlock()
	if old == nil || !old.dcOK.Load() {
		t.Fatal("일꾼 채널 없음")
	}
	old.dc.OnMessage(func(webrtc.DataChannelMessage) { go old.close() })
	var views []macView
	if err := json.Unmarshal(do(owner, "GET", "/api/macs", nil).Body.Bytes(), &views); err != nil || len(views) != 1 {
		t.Fatalf("목록: %v %v", views, err)
	}
	if views[0].State != linkOffline {
		t.Fatalf("응답 없는 옛 연결의 상태: %s", views[0].State)
	}
	waitState(t, owner, linkOnline, 20*time.Second)
	r := do(owner, "POST", "/api/macs/"+id+"/api/sessions", map[string]string{"agent": "shell"})
	if r.Code != 200 || creates.Load() != 1 {
		t.Fatalf("online 직후 첫 POST: %d, 생성 %d회", r.Code, creates.Load())
	}
}

// 일꾼이 생성까지 마친 뒤 응답만 잃으면 주인은 성공 여부를 모른다.
// 재연결되더라도 같은 POST를 다시 보내지 않는다.
func TestMacCreateLostReply(t *testing.T) {
	owner, worker, id, _ := pairOnline(t)
	var creates atomic.Int32
	worker.mux.HandleFunc("POST railpunch.local/api/sessions", func(w http.ResponseWriter, r *http.Request) {
		if creates.Add(1) == 1 {
			worker.rtc.closeAll()
		}
		writeJSON(w, map[string]string{"id": "A-1"})
	})
	r := do(owner, "POST", "/api/macs/"+id+"/api/sessions", map[string]string{"agent": "shell"})
	if r.Code != http.StatusServiceUnavailable || codeOf(r) != "offline" {
		t.Fatalf("응답 유실: %d %s", r.Code, r.Body)
	}
	waitState(t, owner, linkOnline, 20*time.Second)
	if n := creates.Load(); n != 1 {
		t.Fatalf("응답 유실 뒤 생성 %d회", n)
	}
}
