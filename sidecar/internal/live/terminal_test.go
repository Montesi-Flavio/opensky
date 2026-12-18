package live

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func TestManagerTerminalDoneEndsSession(t *testing.T) {
	adapter := &voiceTestAdapter{opened: make(chan *voiceTestSession, 1)}
	sink := newRecordingSink()
	mgr := NewManager(NewRegistry(adapter), context.Background(), WithDependencies(Dependencies{
		Bridge:       desktop.NewMockBridge(),
		Tools:        tools.NewRegistry(tools.DoneTool{}, tools.FailTool{}),
		PolicyConfig: policy.Config{Mode: policy.ModeAuto},
	}))
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer func() {
		_ = mgr.Stop("")
		mgr.Wait()
	}()
	if _, err := mgr.Start(Config{Provider: "voice-test"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var session *voiceTestSession
	select {
	case session = <-adapter.opened:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for session")
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})
	session.emit(Event{
		Type:      EventToolCall,
		CallID:    "call_done",
		Name:      "done",
		Arguments: json.RawMessage(`{"summary":"closed two tabs"}`),
	})
	result := sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventToolResult && ev.CallID == "call_done"
	})
	if !result.Terminal || result.Summary != "closed two tabs" || result.OK == nil || !*result.OK {
		t.Fatalf("unexpected terminal done result: %+v", result)
	}
	closed := sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventClosed
	})
	if closed.Reason != "completed" {
		t.Fatalf("closed reason = %q, want completed", closed.Reason)
	}
}

func TestManagerTerminalFailEndsSession(t *testing.T) {
	adapter := &voiceTestAdapter{opened: make(chan *voiceTestSession, 1)}
	sink := newRecordingSink()
	mgr := NewManager(NewRegistry(adapter), context.Background(), WithDependencies(Dependencies{
		Bridge:       desktop.NewMockBridge(),
		Tools:        tools.NewRegistry(tools.DoneTool{}, tools.FailTool{}),
		PolicyConfig: policy.Config{Mode: policy.ModeAuto},
	}))
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer func() {
		_ = mgr.Stop("")
		mgr.Wait()
	}()
	if _, err := mgr.Start(Config{Provider: "voice-test"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var session *voiceTestSession
	select {
	case session = <-adapter.opened:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for session")
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})
	session.emit(Event{
		Type:      EventToolCall,
		CallID:    "call_fail",
		Name:      "fail",
		Arguments: json.RawMessage(`{"reason":"target not visible"}`),
	})
	result := sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventToolResult && ev.CallID == "call_fail"
	})
	if !result.Terminal || result.Error != "target not visible" {
		t.Fatalf("unexpected terminal fail result: %+v", result)
	}
	closed := sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventClosed
	})
	if closed.Reason != "failed" {
		t.Fatalf("closed reason = %q, want failed", closed.Reason)
	}
}
