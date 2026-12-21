package main

import (
	"context"
	"testing"
	"time"
)

// 같은 세션에서 두 도구가 나란히 요청하고 뒤 요청만 취소해도 앞 카드의 응답 통로가 살아 있어야 한다.
func TestParallelPermissionCancelKeepsFirst(t *testing.T) {
	s, x, _ := codexPermServer(t)
	a, stopA := context.WithCancel(context.Background())
	defer stopA()
	first := hookCtx(s, a, permShell)
	if !waitUntil(func() bool { return x.snapshot().Wait != nil }) {
		t.Fatal("첫 요청 없음")
	}
	old := x.snapshot().Wait
	b, stopB := context.WithCancel(context.Background())
	defer stopB()
	second := hookCtx(s, b, permShell)
	settle()
	stopB()
	select {
	case <-second:
	case <-time.After(time.Second):
		t.Fatal("취소가 반영되지 않음")
	}
	x.mu.Lock()
	live := x.Wait == old && x.perm != nil && x.perm.id == old.ReqID
	x.mu.Unlock()
	stopA()
	<-first
	if !live {
		t.Error("화면에는 첫 카드가 남고 답할 요청은 사라짐")
	}
	if x.snapshot().Wait != nil {
		t.Error("두 요청 모두 취소된 뒤 대기가 남음")
	}
}

// 보이기 전 같은 권한 창을 알리는 Notification이 도착해도 카드와 알림을 앞당기지 않는다.
func TestPromptDuringHiddenPermission(t *testing.T) {
	s, x, hook := codexPermServer(t)
	x.mu.Lock()
	x.Agent = "claude"
	x.perm = &permReq{id: "pending"}
	x.mu.Unlock()
	<-hook(`{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"x"}`)
	settle()
	s.push.mu.Lock()
	defer s.push.mu.Unlock()
	if x.snapshot().Wait != nil || len(s.push.last) > 0 {
		t.Error("숨은 권한 요청이 수동 대기와 알림으로 새어 나감")
	}
}

func TestParallelPermissionAnswersStayBound(t *testing.T) {
	s, x, _ := codexPermServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := hookCtx(s, ctx, permShell)
	if !waitUntil(func() bool { return x.snapshot().Wait != nil }) {
		t.Fatal("첫 카드 없음")
	}
	old := x.snapshot().Wait
	second := hookCtx(s, ctx, permShell)
	settle()
	deny := func(id string) int { return answerReq(s, x.ID, `{"choice":"deny","reqId":"`+id+`"}`).Code }
	if deny(old.ReqID) != 200 {
		t.Fatal("첫 요청이 바뀜")
	}
	select {
	case <-first:
	case <-time.After(time.Second):
		t.Fatal("첫 훅이 끝나지 않음")
	}
	if !waitUntil(func() bool { w := x.snapshot().Wait; return w != nil && w.ReqID != old.ReqID }) {
		t.Fatal("다음 카드 없음")
	}
	next := x.snapshot().Wait
	if deny(old.ReqID) != 409 || deny(next.ReqID) != 200 {
		t.Fatal("요청 번호 구분 실패")
	}
	select {
	case <-second:
	case <-time.After(time.Second):
		t.Fatal("다음 훅이 끝나지 않음")
	}
	if x.snapshot().Wait != nil {
		t.Fatal("답한 뒤 대기가 남음")
	}
}

func TestStaleWaitNotification(t *testing.T) {
	s, x, _ := codexPermServer(t)
	old := &Wait{Kind: "permission", ReqID: "old", Text: "same"}
	x.mu.Lock()
	x.State, x.Wait = "waiting", &Wait{Kind: "permission", ReqID: "new", Text: "same"}
	x.mu.Unlock()
	s.notifyWait(x, old)
	settle()
	s.push.mu.Lock()
	n := len(s.push.last)
	s.push.mu.Unlock()
	if n != 0 {
		t.Fatal("교체된 이전 카드 알림이 나감")
	}
	s.notifyWait(x, x.snapshot().Wait)
	if !waitUntil(func() bool { s.push.mu.Lock(); defer s.push.mu.Unlock(); return len(s.push.last) == 1 }) {
		t.Fatal("새 카드 알림이 없음")
	}
}
