package main

import (
	"strings"
	"testing"
	"time"
)

func TestClaudePermissionCompletion(t *testing.T) {
	for _, tc := range []struct{ name, request, completion string }{
		{"main", "", "Stop"},
		{"tool", `,"tool_use_id":"same"`, `PostToolUse","tool_use_id":"same`},
		{"worker", `,"agent_id":"worker"`, `SubagentStop","agent_id":"worker`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, x, hook := codexPermServer(t)
			x.mu.Lock()
			ft := &fakeTerm{}
			x.Agent, x.term = "claude", ft
			x.mu.Unlock()
			done := hookDone(t, x, hook(`{"hook_event_name":"PermissionRequest","tool_name":"Bash"`+tc.request+`}`))
			if !waitUntil(func() bool { return x.snapshot().Wait != nil }) {
				t.Fatal("no card")
			}
			<-hook(`{"hook_event_name":"PostToolUse","tool_name":"Bash"}`)
			if tc.name == "worker" {
				<-hook(`{"hook_event_name":"Stop"}`)
			}
			if x.snapshot().Wait == nil {
				t.Fatal("unrelated event cleared permission")
			}
			if queued, _, err := x.queueHuman("answer", false); !queued || err != nil {
				t.Fatal("not queued")
			}
			<-hook(`{"hook_event_name":"` + tc.completion + `"}`)
			if x.snapshot().Wait != nil {
				t.Fatal("stale card")
			}
			if _, err := x.pasteState(false); err != nil {
				t.Fatal(err)
			}
			if len(done()) != 0 {
				t.Fatal("returned a decision")
			}
			if len(x.snapshot().Pending) != 1 {
				t.Fatal("lost answer")
			}
			x.mu.Lock()
			x.StateAt = time.Now().Add(-2 * humanSettle)
			x.mu.Unlock()
			s.flushPending(time.Now())
			s.flushPending(time.Now())
			ft.mu.Lock()
			defer ft.mu.Unlock()
			if strings.Count(ft.buf.String(), "answer") != 1 || len(x.snapshot().Pending) != 0 {
				t.Fatal("answer not delivered exactly once")
			}
		})
	}
}
