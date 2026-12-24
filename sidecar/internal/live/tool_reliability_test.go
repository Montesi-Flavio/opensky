package live

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

type stateActionTool struct {
	name   string
	result tools.ToolResult
	mutate func(*tools.RunState)
	calls  int
}

func (t *stateActionTool) Name() string        { return t.name }
func (t *stateActionTool) Description() string { return "state action test tool" }
func (t *stateActionTool) InputSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}
func (t *stateActionTool) Idempotent() bool { return false }
func (t *stateActionTool) Execute(_ context.Context, _ model.ToolCall, env tools.ToolEnv) tools.ToolResult {
	t.calls++
	if t.mutate != nil {
		t.mutate(env.State)
	}
	return t.result
}

func newBridgeTestWithBridge(t *testing.T, mode policy.Mode, approver ApprovalBroker, tool tools.Tool, adapter *fakeLiveSession, bridge desktop.Bridge, setup ...func(*Dependencies, *tools.ToolEnv)) (*ToolBridge, chan Event, *tools.RunState) {
	t.Helper()
	state := tools.NewRunState()
	events := make(chan Event, 32)
	deps := Dependencies{
		Bridge:       bridge,
		Tools:        tools.NewRegistry(tool),
		Approver:     approver,
		PolicyConfig: policy.Config{Mode: mode, MaxActions: 10},
		SettleDelay:  time.Millisecond,
	}
	env := tools.ToolEnv{Desktop: bridge, State: state}
	for _, set := range setup {
		set(&deps, &env)
	}
	tb := NewToolBridge(
		context.Background(),
		"live_test",
		deps,
		adapter,
		state,
		nil,
		env,
		func(ev Event) { events <- ev },
		nil,
	)
	t.Cleanup(func() { tb.Close() })
	return tb, events, state
}

func withTools(list ...tools.Tool) func(*Dependencies, *tools.ToolEnv) {
	return func(deps *Dependencies, _ *tools.ToolEnv) { deps.Tools = tools.NewRegistry(list...) }
}

func withGrants(grants GrantLookup) func(*Dependencies, *tools.ToolEnv) {
	return func(deps *Dependencies, _ *tools.ToolEnv) { deps.Grants = grants }
}

func withFrames(t *testing.T) func(*Dependencies, *tools.ToolEnv) {
	t.Helper()
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return func(_ *Dependencies, env *tools.ToolEnv) { env.Frames = frames }
}

// captureScreen records what bridge shows now, as the executor does.
func captureScreen(bridge desktop.Bridge, state *tools.RunState) (desktop.ObservationSnapshot, error) {
	capture, err := bridge.Capture(context.Background(), desktop.CaptureRequest{})
	if err != nil {
		return desktop.ObservationSnapshot{}, err
	}
	bounds := capture.Image.Bounds()
	thumb := desktop.ThumbnailFromImage(capture.Image)
	state.RecordObservationWithImage(&capture.Window, &desktop.Frame{
		WindowID: capture.Window.ID, MimeType: "image/jpeg", Width: bounds.Dx(), Height: bounds.Dy(),
	}, &thumb, nil, capture.Image)
	return *state.Snapshot(), nil
}

func TestToolBridgeRejectsStaleObservation(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	bridge, events, state := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	ctx := context.Background()
	window, err := desktop.NewMockBridge().ActiveWindow(ctx)
	if err != nil {
		t.Fatalf("ActiveWindow: %v", err)
	}
	state.RecordObservation(&window, &desktop.Frame{WindowID: window.ID, Width: 320, Height: 180}, &desktop.Thumbnail{Width: 2, Height: 2, Gray: []byte{1, 2, 3, 4}}, nil)
	snap := state.Snapshot()
	if snap == nil {
		t.Fatal("missing snapshot")
	}
	state.MarkSent(*snap)

	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_stale", Name: "click", Arguments: json.RawMessage(`{"x":500,"y":500}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_stale" })
	if result.OK == nil || *result.OK {
		t.Fatalf("stale observation should be rejected: %+v", result)
	}
	if result.Status != tools.StatusRejected || !strings.Contains(result.Error, "stale observation") {
		t.Fatalf("unexpected stale result: %+v", result)
	}
	if tool.calls != 0 {
		t.Fatalf("stale action must not execute, calls=%d", tool.calls)
	}
}

func TestToolBridgeVerifiesActionResult(t *testing.T) {
	tool := &stateActionTool{
		name:   "click",
		result: tools.ToolResult{OK: true, Text: "clicked"},
		mutate: func(state *tools.RunState) {
			snap := state.Snapshot()
			if snap == nil {
				return
			}
			thumb := snap.Thumbnail
			thumb.Gray = append([]byte(nil), thumb.Gray...)
			for i := range thumb.Gray {
				thumb.Gray[i] = 255 - thumb.Gray[i]
			}
			frame := snap.Frame
			frame.ID = "after-1"
			state.RecordObservation(&snap.Window, &frame, &thumb, nil)
		},
	}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_ok", Name: "click", Arguments: json.RawMessage(`{"x":500,"y":500,"expected_effect":"The Save button was clicked."}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_ok" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("action should execute: %+v", result)
	}
	if result.Status != tools.StatusVerified || result.Verdict == nil || result.Verdict.Kind != verify.VerdictConfirmed {
		t.Fatalf("expected confirmed verdict, got %+v", result)
	}
	if !strings.Contains(result.Output, "clicked") {
		t.Fatalf("human output should remain available: %+v", result)
	}
	got := waitAdapterToolResults(t, adapter, 1)
	if len(got) != 1 {
		t.Fatalf("adapter results = %d want 1", len(got))
	}
	if !strings.Contains(got[0].ResultJSON, `"status":"verified"`) || !strings.Contains(got[0].ResultJSON, `"kind":"confirmed"`) {
		t.Fatalf("structured result JSON missing verdict: %s", got[0].ResultJSON)
	}
}

func TestToolBridgeMarksUnchangedActionResultContradicted(t *testing.T) {
	tool := &stateActionTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_same", Name: "click", Arguments: json.RawMessage(`{"x":500,"y":500}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_same" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("action should execute: %+v", result)
	}
	if result.Status != tools.StatusVerified || result.Verdict == nil || result.Verdict.Kind != verify.VerdictContradicted {
		t.Fatalf("expected contradicted verdict, got %+v", result)
	}
}

func TestToolBridgeReconcilesToolTextWithConfirmedVerdict(t *testing.T) {
	unchanged := false
	tool := &stateActionTool{
		name: "type",
		result: tools.ToolResult{
			OK:      true,
			Text:    "Typed 2 characters. Observed frame f_2. No visible change detected.",
			Changed: &unchanged,
		},
		mutate: func(state *tools.RunState) {
			snap := state.Snapshot()
			if snap == nil {
				return
			}
			thumb := snap.Thumbnail
			thumb.Gray = append([]byte(nil), thumb.Gray...)
			for i := range thumb.Gray {
				thumb.Gray[i] = 255 - thumb.Gray[i]
			}
			frame := snap.Frame
			frame.ID = "after-1"
			state.RecordObservation(&snap.Window, &frame, &thumb, nil)
		},
	}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_type", Name: "type", Arguments: json.RawMessage(`{"text":"长沙"}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_type" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("action should execute: %+v", result)
	}
	if result.Verdict == nil || result.Verdict.Kind != verify.VerdictConfirmed {
		t.Fatalf("expected confirmed verdict, got %+v", result.Verdict)
	}
	if result.Changed == nil || !*result.Changed {
		t.Fatalf("confirmed verdict should mark the result changed: %+v", result.Changed)
	}
	if !strings.Contains(result.Output, "Visible screen change detected.") || strings.Contains(result.Output, "No visible change detected.") {
		t.Fatalf("tool text should follow the confirmed verdict: %q", result.Output)
	}
	got := waitAdapterToolResults(t, adapter, 1)
	if len(got) != 1 || !strings.Contains(got[0].ResultJSON, `"changed":true`) || !strings.Contains(got[0].ResultJSON, `"kind":"confirmed"`) {
		t.Fatalf("adapter result JSON should agree with verdict: %+v", got)
	}
}

func TestToolBridgeReconcilesToolTextWithContradictedVerdict(t *testing.T) {
	changed := true
	tool := &stateActionTool{
		name: "click",
		result: tools.ToolResult{
			OK:      true,
			Text:    "Clicked left at (500, 500). Observed frame f_2.",
			Changed: &changed,
		},
	}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_miss", Name: "click", Arguments: json.RawMessage(`{"x":500,"y":500}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_miss" })
	if result.OK == nil || !*result.OK {
		t.Fatalf("action should execute: %+v", result)
	}
	if result.Verdict == nil || result.Verdict.Kind != verify.VerdictContradicted {
		t.Fatalf("expected contradicted verdict, got %+v", result.Verdict)
	}
	if result.Changed == nil || *result.Changed {
		t.Fatalf("contradicted verdict should mark the result unchanged: %+v", result.Changed)
	}
	if !strings.Contains(result.Output, "No visible change detected.") {
		t.Fatalf("tool text should mention no visible change: %q", result.Output)
	}
	got := waitAdapterToolResults(t, adapter, 1)
	if len(got) != 1 || !strings.Contains(got[0].ResultJSON, `"changed":false`) || !strings.Contains(got[0].ResultJSON, `"kind":"contradicted"`) {
		t.Fatalf("adapter result JSON should agree with verdict: %+v", got)
	}
}

type changingBridge struct {
	desktop.Bridge
	mu      sync.Mutex
	changed bool
}

func (b *changingBridge) setChanged(value bool) {
	b.mu.Lock()
	b.changed = value
	b.mu.Unlock()
}

func (b *changingBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	capture, err := b.Bridge.Capture(ctx, req)
	if err != nil {
		return capture, err
	}
	b.mu.Lock()
	changed := b.changed
	b.mu.Unlock()
	if !changed || capture.Image == nil {
		return capture, nil
	}
	bounds := capture.Image.Bounds()
	blank := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			blank.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	capture.Image = blank
	return capture, nil
}

func TestToolBridgeApprovalDriftCancelsAction(t *testing.T) {
	bridgeBackend := &changingBridge{Bridge: desktop.NewMockBridge()}
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	approver := &fakeApprover{allow: true, onWait: func() { bridgeBackend.setChanged(true) }}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTestWithBridge(t, policy.ModeReview, approver, tool, adapter, bridgeBackend)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_drift", Name: "click", Arguments: json.RawMessage(`{"x":500,"y":500}`)}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventApprovalRequest && ev.CallID == "call_drift" })
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_drift" })
	if result.OK == nil || *result.OK {
		t.Fatalf("drifted approval should reject action: %+v", result)
	}
	if result.Status != tools.StatusRejected || !strings.Contains(result.Error, "screen changed while waiting for approval") {
		t.Fatalf("unexpected drift result: %+v", result)
	}
	if tool.calls != 0 {
		t.Fatalf("action must not run after drift, calls=%d", tool.calls)
	}
}

func TestFrameSchedulerMarksSentSnapshot(t *testing.T) {
	state := tools.NewRunState()
	adapter := &fakeLiveSession{}
	scheduler := NewFrameScheduler(
		"live_test",
		VideoConfig{Enabled: true, FPS: 1},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 1},
		desktop.NewMockBridge(),
		state,
		adapter.SendFrame,
		nil,
	)
	if _, err := scheduler.CaptureNow(context.Background()); err != nil {
		t.Fatalf("CaptureNow: %v", err)
	}
	sent := state.LastSent()
	if sent == nil || sent.Window.ID == "" || len(sent.Thumbnail.Gray) == 0 {
		t.Fatalf("scheduler did not mark sent snapshot: %+v", sent)
	}
	if len(adapter.frames) != 1 {
		t.Fatalf("frames sent = %d want 1", len(adapter.frames))
	}
}

type blockingTool struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
}

func (t *blockingTool) Name() string        { return "click" }
func (t *blockingTool) Description() string { return "blocking click" }
func (t *blockingTool) InputSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": true}
}
func (t *blockingTool) Idempotent() bool { return false }
func (t *blockingTool) Execute(ctx context.Context, _ model.ToolCall, _ tools.ToolEnv) tools.ToolResult {
	t.mu.Lock()
	t.calls++
	call := t.calls
	t.mu.Unlock()
	if call == 1 {
		close(t.started)
	}
	select {
	case <-ctx.Done():
		return tools.ToolResult{OK: false, Error: ctx.Err().Error()}
	case <-t.release:
		return tools.ToolResult{OK: true, Text: "released"}
	}
}

func TestToolBridgeCancelPendingStopsQueuedCalls(t *testing.T) {
	tool := &blockingTool{started: make(chan struct{}), release: make(chan struct{})}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_1", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue call_1: %v", err)
	}
	select {
	case <-tool.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first tool call did not start")
	}
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_2", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("Enqueue call_2: %v", err)
	}
	bridge.CancelPending("interrupted")
	seen := make(map[string]Event)
	deadline := time.After(2 * time.Second)
	for len(seen) < 2 {
		select {
		case ev := <-events:
			if ev.Type == EventToolResult && (ev.CallID == "call_1" || ev.CallID == "call_2") {
				seen[ev.CallID] = ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for cancelled call results, saw %+v", seen)
		}
	}
	for _, id := range []string{"call_1", "call_2"} {
		if seen[id].Status != tools.StatusCancelled {
			t.Fatalf("%s should be cancelled: %+v", id, seen[id])
		}
	}
	tool.mu.Lock()
	calls := tool.calls
	tool.mu.Unlock()
	if calls != 1 {
		t.Fatalf("queued call must not execute after cancellation, calls=%d", calls)
	}
}

func TestToolBridgeRejectsInvalidBatchAtomically(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	err := bridge.EnqueueBatch([]Event{
		{Type: EventToolCall, CallID: "call_ok", Name: "click", Arguments: json.RawMessage(`{}`)},
		{Type: EventToolCall, CallID: "call_bad", Name: "click", Arguments: json.RawMessage(`not-json`)},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid tool batch") {
		t.Fatalf("expected batch validation error, got %v", err)
	}
	select {
	case ev := <-events:
		t.Fatalf("invalid batch must not emit/execute any call: %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
	if tool.calls != 0 {
		t.Fatalf("invalid batch executed %d calls", tool.calls)
	}
}

func TestToolBridgeRejectsDuplicateCallID(t *testing.T) {
	tool := &blockingTool{started: make(chan struct{}), release: make(chan struct{})}
	adapter := &fakeLiveSession{}
	bridge, _, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "dup", Name: "click", Arguments: json.RawMessage(`{}`)}); err != nil {
		t.Fatalf("first Enqueue: %v", err)
	}
	select {
	case <-tool.started:
	case <-time.After(2 * time.Second):
		t.Fatal("tool did not start")
	}
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "dup", Name: "click", Arguments: json.RawMessage(`{}`)}); err == nil || !strings.Contains(err.Error(), "duplicate tool call id") {
		t.Fatalf("expected duplicate id error, got %v", err)
	}
	bridge.CancelPending("cleanup")
}

func TestToolBridgeMalformedCallLimit(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	for i := 1; i <= 3; i++ {
		id := "bad_" + string(rune('0'+i))
		if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: id, Name: "click", Arguments: json.RawMessage(`not-json`)}); err != nil {
			t.Fatalf("Enqueue bad %d: %v", i, err)
		}
		res := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == id })
		if res.Status != tools.StatusRejected {
			t.Fatalf("bad call %d result = %+v", i, res)
		}
		if i == 3 && !strings.Contains(res.Error, "malformed tool-call limit") {
			t.Fatalf("third malformed call should report limit: %+v", res)
		}
	}
	if tool.calls != 0 {
		t.Fatalf("malformed calls executed %d tools", tool.calls)
	}
}

func TestToolBridgeTruncatedStringArgumentsReturnRetryHint(t *testing.T) {
	tool := &testTool{name: "scroll", result: tools.ToolResult{OK: true, Text: "scrolled"}}
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, adapter, nil, nil)
	truncated := `{"amount": 3, "direction": "down", "target": {"point": {"x": 50`
	raw, err := json.Marshal(truncated)
	if err != nil {
		t.Fatal(err)
	}
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_truncated", Name: "scroll", Arguments: raw}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	result := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "call_truncated" })
	if result.Status != tools.StatusRejected {
		t.Fatalf("truncated arguments should be rejected: %+v", result)
	}
	if !strings.Contains(result.Error, "truncated or malformed") || !strings.Contains(result.Error, "retry") {
		t.Fatalf("error should give a clear retry hint: %q", result.Error)
	}
	if tool.calls != 0 {
		t.Fatalf("truncated call must not execute, calls=%d", tool.calls)
	}
}

func TestSceneFreshAllowsDifferentCaptureScales(t *testing.T) {
	window, err := desktop.NewMockBridge().ActiveWindow(context.Background())
	if err != nil {
		t.Fatalf("ActiveWindow: %v", err)
	}
	thumb := desktop.Thumbnail{Width: 2, Height: 2, Gray: []byte{10, 20, 30, 40}}
	before := desktop.ObservationSnapshot{
		Window:    window,
		Frame:     desktop.Frame{WindowID: window.ID, Width: 1280, Height: 758},
		Thumbnail: thumb,
	}
	current := before
	current.Frame = desktop.Frame{WindowID: window.ID, Width: 1536, Height: 910}
	if !sceneFresh(before, current) {
		t.Fatal("same screen at a different capture scale should be fresh")
	}

	changed := current
	changed.Thumbnail = desktop.Thumbnail{Width: 2, Height: 2, Gray: []byte{200, 200, 200, 200}}
	if sceneFresh(before, changed) {
		t.Fatal("changed screen content should be stale")
	}

	moved := before
	moved.Window.Rect.X++
	if sceneFresh(before, moved) {
		t.Fatal("moved window should be stale")
	}
}

func TestNormalizeToolInputUnwrapsDoubleEncodedArguments(t *testing.T) {
	raw := json.RawMessage(`"{\"target\":{\"point\":{\"x\":100,\"y\":200}},\"direction\":\"down\"}"`)
	got := normalizeToolInput(raw)
	if !json.Valid(got) || !strings.Contains(string(got), `"direction":"down"`) {
		t.Fatalf("normalized input = %s", got)
	}
	var decoded map[string]any
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("normalized input is not an object: %v", err)
	}
}

func TestNormalizeToolInputExtractsEmbeddedObject(t *testing.T) {
	wrapped := json.RawMessage(`"prefix {\"direction\":\"down\",\"target\":{\"point\":{\"x\":500,\"y\":500}}} suffix"`)
	got := normalizeToolInput(wrapped)
	var decoded map[string]any
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("normalized input = %s: %v", got, err)
	}
	if decoded["direction"] != "down" {
		t.Fatalf("decoded = %v", decoded)
	}
	arrayInput := json.RawMessage(`[{"direction":"up","target":{"point":{"x":1,"y":2}}}]`)
	gotArray := normalizeToolInput(arrayInput)
	var decodedArray map[string]any
	if err := json.Unmarshal(gotArray, &decodedArray); err != nil || decodedArray["direction"] != "up" {
		t.Fatalf("array-unwrapped input = %s (%v)", gotArray, err)
	}
}

// Calls sent together with the one that switched windows are refused, and done
// cannot announce their outcome.
func TestToolBridgeRefusesDoneAfterAFailedAction(t *testing.T) {
	tool := &testTool{name: "type", result: tools.ToolResult{OK: true, Text: "typed"}}
	bridge, events, state := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tool, &fakeLiveSession{}, nil, nil, withTools(tool, tools.DoneTool{}))
	window, err := desktop.NewMockBridge().ActiveWindow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	window.ID = "other-window"
	state.RecordObservation(&window, &desktop.Frame{WindowID: window.ID, Width: 320, Height: 180}, nil, nil)
	state.MarkSent(*state.Snapshot())
	call := func(id, name, input string) Event {
		t.Helper()
		if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: id, Name: name, Arguments: json.RawMessage(input)}); err != nil {
			t.Fatal(err)
		}
		return waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == id })
	}
	if got := call("c1", "type", `{"text":"x"}`); *got.OK || !strings.Contains(got.Error, "have not seen its content") || tool.calls != 0 {
		t.Fatalf("type in an unseen window: %+v", got)
	}
	if got := call("c2", "done", `{"summary":"written"}`); *got.OK || got.Terminal || !strings.Contains(got.Error, "your last type did not succeed") {
		t.Fatalf("done after a failure: %+v", got)
	}
	if got := call("c3", "done", `{"summary":"written"}`); *got.OK || !strings.Contains(got.Error, `{"text":"x"}`) {
		t.Fatalf("done again with nothing done since: %+v", got)
	}
	if got := call("c4", "done", `{"summary":"it was there already"}`); !*got.OK || !got.Terminal {
		t.Fatalf("done the third time: %+v", got)
	}
}

// repaintedBridge shows a screen that tools can repaint, resize or replace.
type repaintedBridge struct {
	*desktop.MockBridge
	mu     sync.Mutex
	shade  uint8
	window string
}

func (b *repaintedBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	res, err := b.MockBridge.Capture(ctx, req)
	b.mu.Lock()
	defer b.mu.Unlock()
	img := image.NewGray(image.Rect(0, 0, 320, 180))
	for i := range img.Pix {
		img.Pix[i] = b.shade
	}
	res.Image = img
	res.Window.ID = b.window
	return res, err
}

func (b *repaintedBridge) show(shade uint8, window string) {
	b.mu.Lock()
	b.shade, b.window = shade, window
	b.mu.Unlock()
}

// A model often sends a click, the text and Enter together.
func TestToolBridgeRunsKeyboardInputSentTogether(t *testing.T) {
	for name, tc := range map[string]struct {
		clickOK bool
		after   func(*repaintedBridge) // what else happens once the click is done
		next    string
		runs    bool
		reason  string
	}{
		"same window":        {true, nil, "type", true, ""},
		"another window":     {true, func(b *repaintedBridge) { b.show(200, "w2") }, "type", false, "have not seen its content"},
		"other change":       {true, func(b *repaintedBridge) { b.show(90, "w1") }, "press", false, "stale observation"},
		"failed click":       {false, nil, "press", false, "the click you sent just before did not succeed"},
		"pointer after that": {true, nil, "scroll", false, "stale observation"},
	} {
		t.Run(name, func(t *testing.T) {
			screen := &repaintedBridge{MockBridge: desktop.NewMockBridge(), window: "w1"}
			click := &stateActionTool{name: "click", result: tools.ToolResult{OK: tc.clickOK, Error: "missed"}}
			next := &stateActionTool{name: tc.next, result: tools.ToolResult{OK: true}}
			bridge, events, state := newBridgeTestWithBridge(t, policy.ModeAuto, &fakeApprover{allow: true}, click, &fakeLiveSession{}, screen, withTools(click, next))
			snapshot, err := captureScreen(screen, state)
			if err != nil {
				t.Fatal(err)
			}
			state.MarkSent(snapshot)
			click.mutate = func(*tools.RunState) {
				if tc.clickOK {
					screen.show(200, "w1")
				}
				seen, err := captureScreen(screen, state)
				if err != nil {
					t.Error(err)
				}
				click.result.Snapshot = &seen
				if tc.after != nil {
					tc.after(screen)
				}
			}
			if err := bridge.EnqueueBatch([]Event{
				{Type: EventToolCall, CallID: "c1", Name: "click", Arguments: json.RawMessage(`{}`)},
				{Type: EventToolCall, CallID: "c2", Name: tc.next, Arguments: json.RawMessage(`{}`)},
			}); err != nil {
				t.Fatal(err)
			}
			got := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "c2" })
			if *got.OK != tc.runs || (next.calls == 1) != tc.runs || !strings.Contains(got.Error, tc.reason) {
				t.Fatalf("ran %d times: %+v", next.calls, got)
			}
		})
	}
}

// bareDesktopBridge has no window in front until something is opened.
type bareDesktopBridge struct {
	*desktop.MockBridge
	opened atomic.Bool
}

func (b *bareDesktopBridge) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	if !b.opened.Load() {
		return desktop.WindowInfo{}, desktop.ErrNoAppWindow
	}
	return b.MockBridge.ActiveWindow(ctx)
}

func (b *bareDesktopBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	if !b.opened.Load() {
		return desktop.CaptureResult{}, desktop.ErrNoAppWindow
	}
	return b.MockBridge.Capture(ctx, req)
}

func (b *bareDesktopBridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	b.opened.Store(true)
	return b.MockBridge.Execute(ctx, action)
}

func TestToolBridgeOpensFromTheBareDesktop(t *testing.T) {
	for _, mode := range []policy.Mode{policy.ModeAuto, policy.ModeReview} { // without and with approval
		screen := &bareDesktopBridge{MockBridge: desktop.NewMockBridge()}
		bridge, events, _ := newBridgeTestWithBridge(t, mode, &fakeApprover{allow: true}, tools.OpenURLTool{}, &fakeLiveSession{}, screen, withTools(tools.OpenURLTool{}, tools.PressTool{}))
		call := func(id, name, input string) Event {
			t.Helper()
			if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: id, Name: name, Arguments: json.RawMessage(input)}); err != nil {
				t.Fatal(err)
			}
			return waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == id })
		}
		if got := call("c1", "press", `{"keys":["enter"]}`); *got.OK || !strings.Contains(got.Error, "open the application with open_app") {
			t.Fatalf("%s: press on the desktop: %+v", mode, got)
		}
		if got := call("c2", "open_url", `{"url":"https://example.com"}`); !*got.OK || len(screen.Actions()) != 1 {
			t.Fatalf("%s: open_url from the desktop: %+v", mode, got)
		}
	}
}

func TestFrameSchedulerWaitsOutTheBareDesktop(t *testing.T) {
	screen := &bareDesktopBridge{MockBridge: desktop.NewMockBridge()}
	sent := make(chan struct{}, 8)
	scheduler := NewFrameScheduler("live_1", VideoConfig{Enabled: true, FPS: 10},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 10}, screen, tools.NewRunState(),
		func(context.Context, ImageFrame) error { sent <- struct{}{}; return nil }, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scheduler.Start(ctx)
	time.Sleep(600 * time.Millisecond) // more captures than the failure limit
	screen.opened.Store(true)
	select {
	case <-sent:
	case <-time.After(2 * time.Second):
		t.Fatal("no frame once a window was open")
	}
}
