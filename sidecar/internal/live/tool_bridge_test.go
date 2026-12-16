package live

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type testTool struct {
	name     string
	calls    int
	result   tools.ToolResult
	executed func()
}

func (t *testTool) Name() string        { return t.name }
func (t *testTool) Description() string { return "test tool" }
func (t *testTool) InputSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}
func (t *testTool) Idempotent() bool { return false }
func (t *testTool) Execute(_ context.Context, _ model.ToolCall, _ tools.ToolEnv) tools.ToolResult {
	t.calls++
	if t.executed != nil {
		t.executed()
	}
	return t.result
}

type fakeApprover struct {
	allow      bool
	block      bool
	cancelled  bool
	request    agent.ApprovalRequest
	requestID  string
	mu         sync.Mutex
	prepareErr error
}

func (f *fakeApprover) Prepare(req agent.ApprovalRequest) (*agent.PendingApproval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prepareErr != nil {
		return nil, f.prepareErr
	}
	f.request = req
	if f.requestID == "" {
		f.requestID = "apr_test"
	}
	return &agent.PendingApproval{
		RequestID: f.requestID,
		Wait: func(ctx context.Context) (agent.ApprovalDecision, error) {
			if f.block {
				<-ctx.Done()
				return agent.ApprovalDecision{}, ctx.Err()
			}
			return agent.ApprovalDecision{Allowed: f.allow, Reason: "test decision"}, nil
		},
		Cancel: func() {
			f.mu.Lock()
			f.cancelled = true
			f.mu.Unlock()
		},
	}, nil
}

func (f *fakeApprover) ClearTask(string) {}

type fakeLiveSession struct {
	mu          sync.Mutex
	toolResults []ToolResult
	frames      []ImageFrame
	texts       []string
	closed      bool
}

func (f *fakeLiveSession) SendAudio(context.Context, AudioFrame) error { return nil }
func (f *fakeLiveSession) SendFrame(_ context.Context, frame ImageFrame) error {
	f.mu.Lock()
	f.frames = append(f.frames, frame)
	f.mu.Unlock()
	return nil
}
func (f *fakeLiveSession) SendText(_ context.Context, text string) error {
	f.mu.Lock()
	f.texts = append(f.texts, text)
	f.mu.Unlock()
	return nil
}
func (f *fakeLiveSession) SendToolResult(_ context.Context, result ToolResult) error {
	f.mu.Lock()
	f.toolResults = append(f.toolResults, result)
	f.mu.Unlock()
	return nil
}
func (f *fakeLiveSession) Interrupt(context.Context) error { return nil }
func (f *fakeLiveSession) Close(context.Context) error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func newBridgeTest(t *testing.T, mode policy.Mode, approver ApprovalBroker, tool tools.Tool, adapter *fakeLiveSession, scheduler *FrameScheduler, journal store.Journal) (*ToolBridge, chan Event, *tools.RunState) {
	t.Helper()
	state := tools.NewRunState()
	registry := tools.NewRegistry(tool)
	events := make(chan Event, 32)
	bridge := NewToolBridge(
		context.Background(),
		"live_test",
		Dependencies{
			Bridge:       desktop.NewMockBridge(),
			Tools:        registry,
			Approver:     approver,
			PolicyConfig: policy.Config{Mode: mode, MaxActions: 10},
			SettleDelay:  time.Millisecond,
		},
		adapter,
		state,
		scheduler,
		tools.ToolEnv{Desktop: desktop.NewMockBridge(), State: state},
		func(ev Event) { events <- ev },
		journal,
	)
	t.Cleanup(func() { bridge.Close() })
	return bridge, events, state
}

func waitBridgeEvent(t *testing.T, events <-chan Event, match func(Event) bool) Event {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-events:
			if match(ev) {
				return ev
			}
		case <-deadline:
			t.Fatal("timed out waiting for bridge event")
			return Event{}
		}
	}
}

func TestToolBridgeAutoAllowAndSendResult(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	journal := store.NewMemoryJournal()
	bridge, events, state := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, journal)

	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_1", Name: "click", Arguments: json.RawMessage(`{"x":100,"y":200}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult })
	if result.CallID != "call_1" || result.Name != "click" || result.OK == nil || !*result.OK || result.Output != "clicked" {
		t.Fatalf("unexpected tool result: %+v", result)
	}
	if tool.calls != 1 {
		t.Fatalf("tool calls = %d", tool.calls)
	}
	window, frame := state.Observation()
	if window == nil || frame == nil {
		t.Fatalf("tool bridge should ensure observation: %+v %+v", window, frame)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		adapter.mu.Lock()
		results := append([]ToolResult(nil), adapter.toolResults...)
		adapter.mu.Unlock()
		if len(results) == 1 {
			if results[0].CallID != "call_1" || !results[0].OK {
				t.Fatalf("unexpected adapter results: %+v", results)
			}
			break
		}
		if len(results) > 1 {
			t.Fatalf("unexpected adapter results: %+v", results)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for adapter tool result: %+v", results)
		}
		time.Sleep(time.Millisecond)
	}
	if len(journal.Entries()) == 0 {
		t.Fatal("tool bridge should journal the result")
	}
}

func TestToolBridgeApprovalDenyAllowAndEvents(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	approver := &fakeApprover{allow: false}
	bridge, events, _ := newBridgeTest(t, policy.ModeReview, approver, tool, adapter, nil, nil)

	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_1", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	approvalEvent := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventApprovalRequest })
	if approvalEvent.RequestID != "apr_test" || approvalEvent.CallID != "call_1" || approvalEvent.Name != "click" {
		t.Fatalf("unexpected approval event: %+v", approvalEvent)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult })
	if result.OK == nil || *result.OK || !strings.Contains(result.Error, "approval denied") {
		t.Fatalf("unexpected denied result: %+v", result)
	}
	if tool.calls != 0 {
		t.Fatal("tool must not execute when denied")
	}
	approver.mu.Lock()
	if approver.request.TaskID != "live_test" || approver.request.ToolCallID != "call_1" || approver.request.ToolName != "click" {
		t.Fatalf("unexpected approval request: %+v", approver.request)
	}
	approver.mu.Unlock()

	approver.allow = true
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_2", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue second: %v", err)
	}
	waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventApprovalRequest && ev.CallID == "call_2" })
	result = waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_2" })
	if result.OK == nil || !*result.OK || tool.calls != 1 {
		t.Fatalf("expected allowed second call: result=%+v calls=%d", result, tool.calls)
	}
}

func TestToolBridgeApprovalTimeoutAndDryRun(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	approver := &fakeApprover{block: true}
	bridge, events, _ := newBridgeTest(t, policy.ModeReview, approver, tool, adapter, nil, nil)
	bridge.approvalTimeout = 30 * time.Millisecond
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_1", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventApprovalRequest })
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult })
	if result.OK == nil || *result.OK || !strings.Contains(result.Error, "timed out") {
		t.Fatalf("unexpected timeout result: %+v", result)
	}
	approver.mu.Lock()
	cancelled := approver.cancelled
	approver.mu.Unlock()
	if !cancelled {
		t.Fatal("timed-out approval should be cancelled")
	}

	// dry-run denies without asking for approval.
	dryTool := &testTool{name: "click", result: tools.ToolResult{OK: true}}
	dryAdapter := &fakeLiveSession{}
	dryBridge, dryEvents, _ := newBridgeTest(t, policy.ModeDryRun, &fakeApprover{allow: true}, dryTool, dryAdapter, nil, nil)
	if err := dryBridge.Enqueue(Event{Type: EventToolCall, CallID: "call_2", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue dry: %v", err)
	}
	dryResult := waitBridgeEvent(t, dryEvents, func(ev Event) bool { return ev.Type == EventToolResult })
	if dryResult.OK == nil || *dryResult.OK || !strings.Contains(dryResult.Error, "policy denied") {
		t.Fatalf("unexpected dry-run result: %+v", dryResult)
	}
	if dryTool.calls != 0 {
		t.Fatal("dry-run must not execute tool")
	}
}

func TestToolBridgeUnknownToolAndPostActionFrame(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	scheduler := NewFrameScheduler(
		"live_test",
		VideoConfig{Enabled: true, FPS: 1},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 1},
		desktop.NewMockBridge(),
		tools.NewRunState(),
		adapter.SendFrame,
		nil,
	)
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, scheduler, nil)

	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_missing", Name: "nope", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue unknown: %v", err)
	}
	missing := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_missing" })
	if missing.OK == nil || *missing.OK || !strings.Contains(missing.Error, "unknown tool") {
		t.Fatalf("unexpected unknown tool result: %+v", missing)
	}

	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_click", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue click: %v", err)
	}
	okResult := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_click" })
	if okResult.OK == nil || !*okResult.OK {
		t.Fatalf("unexpected click result: %+v", okResult)
	}
	adapter.mu.Lock()
	defer adapter.mu.Unlock()
	if len(adapter.frames) != 1 || len(adapter.frames[0].JPEG) == 0 {
		t.Fatalf("post-action frame not sent: %d", len(adapter.frames))
	}
	if len(adapter.toolResults) != 2 {
		t.Fatalf("expected two tool results sent, got %d", len(adapter.toolResults))
	}
}

func TestToolBridgeApproverError(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true}}
	adapter := &fakeLiveSession{}
	approver := &fakeApprover{prepareErr: errors.New("broker failure")}
	bridge, events, _ := newBridgeTest(t, policy.ModeReview, approver, tool, adapter, nil, nil)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_1", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult })
	if result.OK == nil || *result.OK || !strings.Contains(result.Error, "approval error") {
		t.Fatalf("unexpected approver error result: %+v", result)
	}
}
