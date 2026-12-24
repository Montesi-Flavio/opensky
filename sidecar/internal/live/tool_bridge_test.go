package live

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

type testTool struct {
	name     string
	calls    int
	result   tools.ToolResult
	executed func()
	lastEnv  tools.ToolEnv
}

func (t *testTool) Name() string        { return t.name }
func (t *testTool) Description() string { return "test tool" }
func (t *testTool) InputSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}
func (t *testTool) Idempotent() bool { return false }
func (t *testTool) Execute(_ context.Context, _ model.ToolCall, env tools.ToolEnv) tools.ToolResult {
	t.calls++
	t.lastEnv = env
	if t.executed != nil {
		t.executed()
	}
	return t.result
}

type fakeApprover struct {
	allow      bool
	block      bool
	cancelled  bool
	request    approval.Request
	requestID  string
	mu         sync.Mutex
	prepareErr error
	onWait     func()
}

func (f *fakeApprover) Prepare(req approval.Request) (*approval.Pending, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prepareErr != nil {
		return nil, f.prepareErr
	}
	f.request = req
	if f.requestID == "" {
		f.requestID = "apr_test"
	}
	return &approval.Pending{
		RequestID: f.requestID,
		Wait: func(ctx context.Context) (approval.Decision, error) {
			if f.onWait != nil {
				f.onWait()
			}
			if f.block {
				<-ctx.Done()
				return approval.Decision{}, ctx.Err()
			}
			return approval.Decision{Allowed: f.allow, Reason: "test decision"}, nil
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

func newBridgeTest(t *testing.T, mode policy.Mode, approver ApprovalBroker, tool tools.Tool, adapter *fakeLiveSession, scheduler *FrameScheduler, journal store.Journal, setup ...func(*Dependencies, *tools.ToolEnv)) (*ToolBridge, chan Event, *tools.RunState) {
	t.Helper()
	state := tools.NewRunState()
	registry := tools.NewRegistry(tool)
	events := make(chan Event, 32)
	deps := Dependencies{
		Bridge:       desktop.NewMockBridge(),
		Tools:        registry,
		Approver:     approver,
		PolicyConfig: policy.Config{Mode: mode, MaxActions: 10},
		SettleDelay:  time.Millisecond,
	}
	env := tools.ToolEnv{Desktop: desktop.NewMockBridge(), State: state}
	for _, set := range setup {
		set(&deps, &env)
	}
	bridge := NewToolBridge(
		context.Background(),
		"live_test",
		deps,
		adapter,
		state,
		scheduler,
		env,
		func(ev Event) { events <- ev },
		journal,
	)
	t.Cleanup(func() { bridge.Close() })
	return bridge, events, state
}

func waitAdapterToolResults(t *testing.T, adapter *fakeLiveSession, count int) []ToolResult {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		adapter.mu.Lock()
		results := append([]ToolResult(nil), adapter.toolResults...)
		adapter.mu.Unlock()
		if len(results) >= count {
			return results
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d adapter tool results, got %d: %+v", count, len(results), results)
			return results
		}
		time.Sleep(time.Millisecond)
	}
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
	if result.CallID != "call_1" || result.Name != "click" || result.OK == nil || !*result.OK || !strings.Contains(result.Output, "clicked") {
		t.Fatalf("unexpected tool result: %+v", result)
	}
	if tool.calls != 1 {
		t.Fatalf("tool calls = %d", tool.calls)
	}
	window, frame := state.Observation()
	if window == nil || frame == nil {
		t.Fatalf("tool bridge should ensure observation: %+v %+v", window, frame)
	}
	results := waitAdapterToolResults(t, adapter, 1)
	if len(results) != 1 || results[0].CallID != "call_1" || !results[0].OK {
		t.Fatalf("unexpected adapter results: %+v", results)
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
	results := waitAdapterToolResults(t, adapter, 2)
	if len(results) != 2 {
		t.Fatalf("expected two tool results sent, got %d", len(results))
	}
	adapter.mu.Lock()
	defer adapter.mu.Unlock()
	if len(adapter.frames) != 1 || len(adapter.frames[0].JPEG) == 0 {
		t.Fatalf("post-action frame not sent: %d", len(adapter.frames))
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

func TestToolBridgeSendsFrameImmediatelyAfterObserve(t *testing.T) {
	frame := desktop.Frame{WindowID: "mock-win", Width: 320, Height: 180, MimeType: "image/jpeg"}
	tool := &testTool{name: "observe", result: tools.ToolResult{OK: true, Text: "observed", Frame: &frame}}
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
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_observe", Name: "observe", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_observe" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("unexpected observe result: %+v", result)
	}
	adapter.mu.Lock()
	defer adapter.mu.Unlock()
	if len(adapter.frames) != 1 || len(adapter.frames[0].JPEG) == 0 {
		t.Fatalf("observe should send an immediate frame, got %d", len(adapter.frames))
	}
}

func TestToolBridgeRequiresScreenSharingForVisionTools(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	scheduler := NewFrameScheduler(
		"live_test",
		VideoConfig{Enabled: false, FPS: 1},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 1},
		desktop.NewMockBridge(),
		tools.NewRunState(),
		adapter.SendFrame,
		nil,
	)
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, scheduler, nil)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_click", Name: "click", Arguments: json.RawMessage(`{"x":500,"y":500}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_click" })
	if result.OK == nil || *result.OK || !strings.Contains(result.Error, "screen sharing is disabled") {
		t.Fatalf("unexpected disabled-screen result: %+v", result)
	}
	if tool.calls != 0 {
		t.Fatalf("vision tool must not execute when screen sharing is disabled, calls=%d", tool.calls)
	}
}

func TestToolBridgeLoopGuardBlocksRepeatedNoChangeActions(t *testing.T) {
	unchanged := false
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked", Changed: &unchanged}}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)

	enqueueAndWait := func(callID, args string) Event {
		t.Helper()
		if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: callID, Name: "click", Arguments: json.RawMessage(args)}); err != nil {
			t.Fatalf("Enqueue %s: %v", callID, err)
		}
		return waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == callID })
	}

	first := enqueueAndWait("call_1", `{"x":569,"y":128,"expected_effect":"Save is clicked"}`)
	second := enqueueAndWait("call_2", `{"y":128,"x":569,"expected_effect":"The dialog opened"}`)
	if first.OK == nil || !*first.OK || second.OK == nil || !*second.OK {
		t.Fatalf("first two attempts should execute: %+v %+v", first, second)
	}
	third := enqueueAndWait("call_3", `{"x":569,"y":128,"expected_effect":"Something else"}`)
	if third.OK == nil || *third.OK || !strings.Contains(third.Error, "loop guard") {
		t.Fatalf("third identical no-change click should be blocked: %+v", third)
	}
	if tool.calls != 2 {
		t.Fatalf("blocked click must not execute, calls=%d", tool.calls)
	}

	fourth := enqueueAndWait("call_4", `{"x":600,"y":400}`)
	if fourth.OK == nil || !*fourth.OK {
		t.Fatalf("a different target should execute: %+v", fourth)
	}
	if tool.calls != 3 {
		t.Fatalf("different target calls=%d, want 3", tool.calls)
	}
}

func TestToolBridgeLoopGuardTracksNoChangeAcrossInterveningActions(t *testing.T) {
	unchanged := false
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked", Changed: &unchanged}}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)

	enqueueAndWait := func(callID, args string) Event {
		t.Helper()
		if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: callID, Name: "click", Arguments: json.RawMessage(args)}); err != nil {
			t.Fatalf("Enqueue %s: %v", callID, err)
		}
		return waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == callID })
	}

	first := enqueueAndWait("call_1", `{"x":569,"y":128}`)
	other := enqueueAndWait("call_2", `{"x":100,"y":100}`)
	second := enqueueAndWait("call_3", `{"x":569,"y":128}`)
	if first.OK == nil || !*first.OK || other.OK == nil || !*other.OK || second.OK == nil || !*second.OK {
		t.Fatalf("first attempts should execute: %+v %+v %+v", first, other, second)
	}
	third := enqueueAndWait("call_4", `{"x":569,"y":128}`)
	if third.OK == nil || *third.OK || !strings.Contains(third.Error, "loop guard") {
		t.Fatalf("third identical no-change click should be blocked despite intervening action: %+v", third)
	}
	if tool.calls != 3 {
		t.Fatalf("blocked click must not execute, calls=%d", tool.calls)
	}

	bridge.RecordUserText("try the search again")
	fourth := enqueueAndWait("call_5", `{"x":569,"y":128}`)
	if fourth.OK == nil || !*fourth.OK {
		t.Fatalf("a new user turn should reset loop guard history: %+v", fourth)
	}
	if tool.calls != 4 {
		t.Fatalf("reset click calls=%d, want 4", tool.calls)
	}
}

func TestActionHadNoVisibleChange(t *testing.T) {
	unchanged := false
	changed := true
	cases := []struct {
		name   string
		result tools.ToolResult
		want   bool
	}{
		{"unchanged", tools.ToolResult{OK: true, Changed: &unchanged}, true},
		{"changed", tools.ToolResult{OK: true, Changed: &changed}, false},
		{"contradicted", tools.ToolResult{OK: true, Changed: &changed, Verdict: &verify.Verdict{Kind: verify.VerdictContradicted}}, true},
		{"confirmed", tools.ToolResult{OK: true, Changed: &changed, Verdict: &verify.Verdict{Kind: verify.VerdictConfirmed}}, false},
		{"confirmed_overrides_unchanged", tools.ToolResult{OK: true, Changed: &unchanged, Verdict: &verify.Verdict{Kind: verify.VerdictConfirmed}}, false},
		{"contradicted_overrides_changed", tools.ToolResult{OK: true, Changed: &changed, Verdict: &verify.Verdict{Kind: verify.VerdictContradicted}}, true},
		{"uncertain_uses_changed", tools.ToolResult{OK: true, Changed: &unchanged, Verdict: &verify.Verdict{Kind: verify.VerdictUncertain}}, true},
		{"failed", tools.ToolResult{OK: false, Changed: &unchanged}, false},
	}
	for _, tc := range cases {
		if got := actionHadNoVisibleChange(tc.result); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHarnessToolsBypassDesktopApprovalAndEncodeData(t *testing.T) {
	tool := &testTool{
		name: "dispatch_harness_task",
		result: tools.ToolResult{
			OK:   true,
			Text: "Target confirmation required.",
			Data: map[string]any{
				"status":     "needs_choice",
				"pending_id": "choice_1",
				"question":   "Use skydive with Claude Code?",
			},
		},
	}
	adapter := &fakeLiveSession{}
	approver := &fakeApprover{allow: false}
	bridge, events, _ := newBridgeTest(t, policy.ModeReview, approver, tool, adapter, nil, nil)
	if err := bridge.Enqueue(Event{
		Type: EventToolCall, CallID: "call_harness", Name: "dispatch_harness_task",
		Arguments: json.RawMessage(`{"prompt":"fix it"}`),
	}); err != nil {
		t.Fatal(err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool {
		return ev.Type == EventToolResult && ev.CallID == "call_harness"
	})
	if result.OK == nil || !*result.OK {
		t.Fatalf("result = %+v", result)
	}
	if result.Data["pending_id"] != "choice_1" {
		t.Fatalf("event data = %+v", result.Data)
	}
	adapter.mu.Lock()
	payload := adapter.toolResults
	adapter.mu.Unlock()
	if len(payload) != 1 || !strings.Contains(payload[0].ResultJSON, `"pending_id":"choice_1"`) {
		t.Fatalf("adapter tool result = %+v", payload)
	}
	approver.mu.Lock()
	prepared := approver.request.ToolName
	approver.mu.Unlock()
	if prepared != "" {
		t.Fatalf("harness confirmation tool must not raise desktop approval, got %q", prepared)
	}
}

func TestToolBridgePassesUserTextForHandoffQuote(t *testing.T) {
	tool := &testTool{name: "dispatch_harness_task", result: tools.ToolResult{OK: true, Text: "Target confirmation required."}}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, &fakeLiveSession{}, nil, nil)

	bridge.RecordTranscriptDelta("move the button")
	if err := bridge.Enqueue(Event{
		Type: EventToolCall, CallID: "call_handoff_1", Name: "dispatch_harness_task",
		Arguments: json.RawMessage(`{"prompt":"Fix the error."}`),
	}); err != nil {
		t.Fatal(err)
	}
	waitBridgeEvent(t, events, func(ev Event) bool {
		return ev.Type == EventToolResult && ev.CallID == "call_handoff_1"
	})
	if tool.lastEnv.UserText != "move the button" {
		t.Fatalf("UserText = %q, want in-flight transcript", tool.lastEnv.UserText)
	}

	bridge.RecordUserText("move the button to the right")
	if err := bridge.Enqueue(Event{
		Type: EventToolCall, CallID: "call_handoff_2", Name: "dispatch_harness_task",
		Arguments: json.RawMessage(`{"prompt":"Fix the error."}`),
	}); err != nil {
		t.Fatal(err)
	}
	waitBridgeEvent(t, events, func(ev Event) bool {
		return ev.Type == EventToolResult && ev.CallID == "call_handoff_2"
	})
	if tool.lastEnv.UserText != "move the button to the right" {
		t.Fatalf("UserText = %q, want finalized user turn", tool.lastEnv.UserText)
	}
	if tool.lastEnv.UserTurns != 1 {
		t.Fatalf("UserTurns = %d, want 1", tool.lastEnv.UserTurns)
	}
}
