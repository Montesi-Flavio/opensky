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

func TestToolBridgeDisableStaleAndVerifier(t *testing.T) {
	state := tools.NewRunState()
	events := make(chan Event, 16)
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	bridge := NewToolBridge(
		context.Background(),
		"live_test",
		Dependencies{
			Bridge:          desktop.NewMockBridge(),
			Tools:           tools.NewRegistry(tool),
			PolicyConfig:    policy.Config{Mode: policy.ModeAuto, MaxActions: 10},
			SettleDelay:     time.Millisecond,
			DisableStale:    true,
			DisableVerifier: true,
		},
		adapter,
		state,
		nil,
		tools.ToolEnv{Desktop: desktop.NewMockBridge(), State: state},
		func(ev Event) { events <- ev },
		nil,
	)
	t.Cleanup(func() { bridge.Close() })

	ctx := context.Background()
	window, err := desktop.NewMockBridge().ActiveWindow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state.RecordObservation(&window, &desktop.Frame{WindowID: window.ID, Width: 320, Height: 180}, &desktop.Thumbnail{Width: 2, Height: 2, Gray: []byte{1, 2, 3, 4}}, nil)
	snap := state.Snapshot()
	state.MarkSent(*snap)

	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_ablate", Name: "click", Arguments: json.RawMessage(`{"x":500,"y":500}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_ablate" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("stale check was disabled but action failed: %+v", result)
	}
	if result.Status != tools.StatusExecuted || result.Verdict != nil {
		t.Fatalf("verifier was disabled but result was verified: %+v", result)
	}
	if tool.calls != 1 {
		t.Fatalf("tool calls = %d want 1", tool.calls)
	}
}
