package live

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/execution"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func newActBridge(t *testing.T) (*ToolBridge, *desktop.MockBridge, *fakeLiveSession, *tools.RunState, chan Event) {
	t.Helper()
	bridge := desktop.NewMockBridge()
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: filepath.Join(t.TempDir(), "frames")})
	if err != nil {
		t.Fatalf("frame store: %v", err)
	}
	state := tools.NewRunState()
	env := tools.ToolEnv{Desktop: bridge, Frames: frames, State: state}
	observed := (tools.ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !observed.OK {
		t.Fatalf("observe: %s", observed.Error)
	}
	registry := tools.NewRegistry(tools.ActTool{}, tools.ClickTool{}, tools.TypeTool{}, tools.ObserveTool{}, tools.ListWindowsTool{})
	adapter := &fakeLiveSession{}
	events := make(chan Event, 32)
	tb := NewToolBridge(
		context.Background(),
		"live_act_test",
		Dependencies{
			Bridge:       bridge,
			Tools:        registry,
			Approver:     &fakeApprover{allow: true},
			PolicyConfig: policy.Config{Mode: policy.ModeAuto, MaxActions: 10},
			SettleDelay:  time.Millisecond,
		},
		adapter,
		state,
		nil,
		env,
		func(ev Event) { events <- ev },
		nil,
	)
	t.Cleanup(func() { tb.Close() })
	return tb, bridge, adapter, state, events
}

func TestActRunsStepsThroughPolicyAndVerification(t *testing.T) {
	tb, bridge, adapter, _, events := newActBridge(t)
	if err := tb.Enqueue(Event{
		Type:      EventToolCall,
		CallID:    "act_1",
		Name:      "act",
		Arguments: json.RawMessage(`{"steps":[{"tool":"click","input":{"target":{"element_id":"e2"}}},{"tool":"type","input":{"text":"hello"}}]}`),
	}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	ev := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "act_1" })
	if ev.OK == nil || !*ev.OK {
		t.Fatalf("act failed: %+v", ev)
	}
	if !strings.Contains(ev.Output, "Executed 2 steps") {
		t.Fatalf("unexpected act output: %q", ev.Output)
	}
	actions := bridge.Actions()
	if len(actions) != 2 || actions[0].Type != "click" || actions[1].Type != "type" || actions[1].Text != "hello" {
		t.Fatalf("unexpected actions: %+v", actions)
	}
	results := waitAdapterToolResults(t, adapter, 1)
	if len(results) != 1 || !strings.Contains(results[0].ResultJSON, `"steps"`) || !strings.Contains(results[0].ResultJSON, `"type"`) {
		t.Fatalf("act result JSON missing steps: %+v", results)
	}
}

func TestActStopsOnFirstFailedStep(t *testing.T) {
	tb, bridge, _, _, events := newActBridge(t)
	if err := tb.Enqueue(Event{
		Type:      EventToolCall,
		CallID:    "act_2",
		Name:      "act",
		Arguments: json.RawMessage(`{"steps":[{"tool":"click","input":{"target":{"element_id":"e99"}}},{"tool":"type","input":{"text":"hello"}}]}`),
	}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	ev := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "act_2" })
	if ev.OK == nil || *ev.OK {
		t.Fatalf("act should fail: %+v", ev)
	}
	if !strings.Contains(ev.Error, "step 1") || !strings.Contains(ev.Error, "stale_element") {
		t.Fatalf("unexpected error: %q", ev.Error)
	}
	if len(bridge.Actions()) != 0 {
		t.Fatalf("later steps must not execute: %+v", bridge.Actions())
	}
}

func TestIsActStepOf(t *testing.T) {
	for _, tt := range []struct {
		call, act string
		want      bool
	}{
		{"call_1-3", "call_1", true},
		{"call_1", "call_1", false},
		{"call_12-3", "call_1", false},
		{"call_1-x", "call_1", false},
		{"-3", "", false},
	} {
		if got := execution.IsActStepOf(tt.call, tt.act); got != tt.want {
			t.Errorf("isActStepOf(%q, %q) = %v, want %v", tt.call, tt.act, got, tt.want)
		}
	}
}
