package live

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func newClarifyBridge(t *testing.T, mode clarification.Mode, analyzer clarification.Analyzer, tool tools.Tool) (*ToolBridge, chan Event, *fakeLiveSession) {
	t.Helper()
	state := tools.NewRunState()
	events := make(chan Event, 32)
	adapter := &fakeLiveSession{}
	bridge := NewToolBridge(
		context.Background(),
		"live_test",
		Dependencies{
			Bridge:          desktop.NewMockBridge(),
			Tools:           tools.NewRegistry(tool),
			PolicyConfig:    policy.Config{Mode: policy.ModeAuto, MaxActions: 10},
			SettleDelay:     time.Millisecond,
			ClarifyMode:     mode,
			ClarifyAnalyzer: analyzer,
		},
		adapter,
		state,
		nil,
		tools.ToolEnv{Desktop: desktop.NewMockBridge(), State: state},
		func(ev Event) { events <- ev },
		nil,
	)
	t.Cleanup(func() { bridge.Close() })
	return bridge, events, adapter
}

func TestClarificationGateEnforceBlocksAmbiguousAction(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	bridge, events, _ := newClarifyBridge(t, clarification.ModeEnforce, clarification.Rules{}, tool)
	bridge.RecordUserText("Click the button.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_amb", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	var clarificationEvent *Event
	deadline := time.After(2 * time.Second)
	var result Event
	for {
		select {
		case ev := <-events:
			if ev.Type == EventClarification && ev.CallID == "call_amb" {
				copied := ev
				clarificationEvent = &copied
			}
			if ev.Type == EventToolResult && ev.CallID == "call_amb" {
				result = ev
				goto done
			}
		case <-deadline:
			t.Fatal("timed out waiting for clarification result")
		}
	}
done:
	if clarificationEvent == nil || clarificationEvent.Status != "required" || clarificationEvent.Question == "" {
		t.Fatalf("missing clarification event: %+v", clarificationEvent)
	}
	if result.OK == nil || *result.OK {
		t.Fatalf("ambiguous action must be rejected: %+v", result)
	}
	if result.Status != tools.StatusRejected || !strings.Contains(result.Error, "clarification_required") {
		t.Fatalf("unexpected clarification rejection: %+v", result)
	}
	if result.Question != "Which button do you mean?" {
		t.Fatalf("question = %q", result.Question)
	}
	if tool.calls != 0 {
		t.Fatalf("ambiguous action executed %d times", tool.calls)
	}
}

func TestClarificationGateShadowOnlyObserves(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	bridge, events, _ := newClarifyBridge(t, clarification.ModeShadow, clarification.Rules{}, tool)
	bridge.RecordUserText("Click the button.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_shadow", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_shadow" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("shadow mode must not block: %+v", result)
	}
	if tool.calls != 1 {
		t.Fatalf("shadow mode calls = %d want 1", tool.calls)
	}
}

func TestClarificationGateAllowsClearInstructionAndResetsOnNewTurn(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	bridge, events, _ := newClarifyBridge(t, clarification.ModeEnforce, clarification.Rules{}, tool)
	bridge.RecordUserText("Click the button.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_blocked", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue blocked: %v", err)
	}
	blocked := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_blocked" })
	if blocked.Status != tools.StatusRejected {
		t.Fatalf("expected block, got %+v", blocked)
	}
	bridge.RecordUserText("Click the Issues button.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_clear", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue clear: %v", err)
	}
	clear := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_clear" })
	if clear.OK == nil || !*clear.OK {
		t.Fatalf("clear follow-up should execute: %+v", clear)
	}
	if tool.calls != 1 {
		t.Fatalf("tool calls = %d want 1", tool.calls)
	}
}

func TestClarificationGateUsesPartialTranscriptBeforeFinal(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	bridge, events, _ := newClarifyBridge(t, clarification.ModeEnforce, clarification.Rules{}, tool)
	bridge.RecordTranscriptDelta("Click the ")
	bridge.RecordTranscriptDelta("button.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_partial", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_partial" })
	if result.Status != tools.StatusRejected || !strings.Contains(result.Error, "clarification_required") {
		t.Fatalf("partial transcript should gate the action: %+v", result)
	}
	// A final transcript replaces the accumulated partial text.
	bridge.RecordUserText("Click the Issues button.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_final", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue final: %v", err)
	}
	result = waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_final" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("final clear transcript should execute: %+v", result)
	}
}

func TestClarificationGateBlocksAmbiguousDoneUntilClarification(t *testing.T) {
	tool := &testTool{name: "done", result: tools.ToolResult{OK: true, Text: "done", Terminal: true}}
	bridge, events, _ := newClarifyBridge(t, clarification.ModeEnforce, clarification.Rules{}, tool)
	bridge.RecordUserText("Move to Australia.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_done", Name: "done", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_done" })
	if result.Status != tools.StatusRejected || !strings.Contains(result.Error, "clarification_required") {
		t.Fatalf("ambiguous done should be rejected: %+v", result)
	}
	if tool.calls != 0 {
		t.Fatalf("ambiguous done executed %d times", tool.calls)
	}
	bridge.RecordUserText("Open Google Maps and search for Australia.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_done_clear", Name: "done", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue clear: %v", err)
	}
	clear := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_done_clear" })
	if clear.OK == nil || !*clear.OK {
		t.Fatalf("clear done should execute: %+v", clear)
	}
}

type failingAnalyzer struct{}

func (failingAnalyzer) Assess(context.Context, clarification.Input) (clarification.Decision, error) {
	return clarification.Decision{}, errors.New("analyzer unavailable")
}

func TestClarificationGateFailsOpenOnAnalyzerError(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	bridge, events, _ := newClarifyBridge(t, clarification.ModeEnforce, failingAnalyzer{}, tool)
	bridge.RecordUserText("Click the button.")
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_failopen", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_failopen" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("analyzer failure should fail open: %+v", result)
	}
}

func TestAskClarificationToolEmitsEventAndStructuredResult(t *testing.T) {
	tool := tools.AskClarificationTool{}
	bridge, events, adapter := newClarifyBridge(t, clarification.ModeOff, nil, tool)
	if err := bridge.Enqueue(Event{
		Type:      EventToolCall,
		CallID:    "call_ask",
		Name:      "ask_clarification",
		Arguments: json.RawMessage(`{"question":"Which button do you mean?","options":["Issues","Documentation"]}`),
	}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	var sawEvent bool
	var result Event
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type == EventClarification && ev.CallID == "call_ask" && ev.Status == "asked" {
				sawEvent = true
			}
			if ev.Type == EventToolResult && ev.CallID == "call_ask" {
				result = ev
				goto done
			}
		case <-deadline:
			t.Fatal("timed out waiting for ask_clarification result")
		}
	}
done:
	if !sawEvent {
		t.Fatal("missing clarification asked event")
	}
	if result.OK == nil || !*result.OK || result.Question != "Which button do you mean?" || len(result.Options) != 2 {
		t.Fatalf("unexpected ask_clarification result: %+v", result)
	}
	adapter.mu.Lock()
	results := append([]ToolResult(nil), adapter.toolResults...)
	adapter.mu.Unlock()
	if len(results) != 1 || !strings.Contains(results[0].ResultJSON, `"question":"Which button do you mean?"`) {
		t.Fatalf("structured result missing question: %+v", results)
	}
}
