package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func TestRunGuardRepeatedObserve(t *testing.T) {
	guard := newRunGuard(DefaultGuardConfig())
	call := model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}
	for i := 0; i < 3; i++ {
		if sig := guard.checkBeforeCall(call); sig != nil {
			t.Fatalf("call %d guard = %+v, want nil (three calls allowed)", i+1, sig)
		}
	}
	sig := guard.checkBeforeCall(call)
	if sig == nil || sig.Reason != "repeated_call" {
		t.Fatalf("fourth call guard = %+v, want repeated_call", sig)
	}
}

func TestRunGuardAllowsRepeatedWaitForChange(t *testing.T) {
	guard := newRunGuard(DefaultGuardConfig())
	waitCall := model.ToolCall{Name: "wait_for_change", Input: json.RawMessage(`{"timeout_ms":30000}`)}
	changed := true
	for i := 0; i < 6; i++ {
		if sig := guard.checkBeforeCall(waitCall); sig != nil {
			t.Fatalf("changed wait call %d guard = %+v, want nil", i+1, sig)
		}
		if sig := guard.recordOutcome(waitCall, tools.ToolResult{Changed: &changed}); sig != nil {
			t.Fatalf("changed wait outcome %d guard = %+v, want nil", i+1, sig)
		}
	}
	unchanged := false
	for i := 0; i < 6; i++ {
		if sig := guard.checkBeforeCall(waitCall); sig != nil {
			t.Fatalf("unchanged wait call %d guard = %+v, want nil", i+1, sig)
		}
		if sig := guard.recordOutcome(waitCall, tools.ToolResult{Changed: &unchanged}); sig != nil {
			t.Fatalf("unchanged wait outcome %d guard = %+v, want nil", i+1, sig)
		}
	}
	// Other tools keep their repeated-call guard.
	observe := model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}
	for i := 0; i < 3; i++ {
		if sig := guard.checkBeforeCall(observe); sig != nil {
			t.Fatalf("observe call %d guard = %+v, want nil", i+1, sig)
		}
	}
	if sig := guard.checkBeforeCall(observe); sig == nil || sig.Reason != "repeated_call" {
		t.Fatalf("fourth observe guard = %+v, want repeated_call", sig)
	}
}

func TestRunGuardRepeatedClickCoordinates(t *testing.T) {
	guard := newRunGuard(DefaultGuardConfig())
	inputs := []string{
		`{"x":100,"y":200,"button":"left"}`,
		`{"x":100,"y":200,"button":"right"}`,
		`{"y":200,"x":100,"button":"middle"}`,
		`{"x":100,"y":200,"button":"left","count":2}`,
	}
	for i := 0; i < 3; i++ {
		if sig := guard.checkBeforeCall(model.ToolCall{Name: "click", Input: json.RawMessage(inputs[i])}); sig != nil {
			t.Fatalf("call %d guard = %+v, want nil (three clicks allowed)", i+1, sig)
		}
	}
	sig := guard.checkBeforeCall(model.ToolCall{Name: "click", Input: json.RawMessage(inputs[3])})
	if sig == nil || sig.Reason != "repeated_click" {
		t.Fatalf("fourth click guard = %+v, want repeated_click", sig)
	}
}

func TestRunGuardNoChangeAndReset(t *testing.T) {
	guard := newRunGuard(DefaultGuardConfig())
	call := model.ToolCall{Name: "click", Input: json.RawMessage(`{"x":10,"y":10}`)}
	no := false
	yes := true
	for i := 0; i < 2; i++ {
		if sig := guard.recordOutcome(call, tools.ToolResult{Changed: &no}); sig != nil {
			t.Fatalf("no-change guard %d = %+v", i+1, sig)
		}
	}
	// A visible change resets the counter.
	if sig := guard.recordOutcome(call, tools.ToolResult{Changed: &yes}); sig != nil {
		t.Fatalf("change guard = %+v", sig)
	}
	for i := 0; i < 3; i++ {
		if sig := guard.recordOutcome(call, tools.ToolResult{Changed: &no}); sig != nil {
			t.Fatalf("after reset guard %d = %+v", i+1, sig)
		}
	}
	sig := guard.recordOutcome(call, tools.ToolResult{Changed: &no})
	if sig == nil || sig.Reason != "no_change" || !sig.Recoverable {
		t.Fatalf("fourth no-change guard = %+v, want recoverable no_change", sig)
	}
	// The warning resets the counter so the model can recover.
	for i := 0; i < 3; i++ {
		if sig := guard.recordOutcome(call, tools.ToolResult{Changed: &no}); sig != nil {
			t.Fatalf("after warning no-change guard %d = %+v, want nil", i+1, sig)
		}
	}
	if sig := guard.recordOutcome(call, tools.ToolResult{Changed: &no}); sig == nil || sig.Reason != "no_change" {
		t.Fatalf("second no-change cycle guard = %+v, want no_change", sig)
	}

	// A read-only observation that changed also resets the counter.
	guard = newRunGuard(DefaultGuardConfig())
	for i := 0; i < 3; i++ {
		guard.recordOutcome(call, tools.ToolResult{Changed: &no})
	}
	if sig := guard.recordOutcome(model.ToolCall{Name: "observe"}, tools.ToolResult{Changed: &yes}); sig != nil {
		t.Fatalf("observe change guard = %+v", sig)
	}
	for i := 0; i < 3; i++ {
		if sig := guard.recordOutcome(call, tools.ToolResult{Changed: &no}); sig != nil {
			t.Fatalf("after observe reset guard %d = %+v", i+1, sig)
		}
	}
}

type sequenceModel struct {
	mu       sync.Mutex
	calls    []model.ToolCall
	index    int
	requests []model.ModelRequest
}

func (m *sequenceModel) Stream(ctx context.Context, req model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	m.mu.Lock()
	index := m.index
	m.index++
	m.requests = append(m.requests, req)
	var call model.ToolCall
	if index < len(m.calls) {
		call = m.calls[index]
	} else {
		call = model.ToolCall{Name: "done", Input: json.RawMessage(`{"summary":"done"}`)}
	}
	m.mu.Unlock()
	if call.ID == "" {
		call.ID = fmt.Sprintf("call_%d", index+1)
	}
	return model.ModelResponse{
		ToolCalls:    []model.ToolCall{call},
		FinishReason: "tool_call",
	}, nil
}

func (m *sequenceModel) capturedRequests() []model.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]model.ModelRequest(nil), m.requests...)
}

func newLoopWithOptions(t *testing.T, m model.Model, bridge desktop.Bridge, opts ...LoopOption) *Loop {
	t.Helper()
	registry := tools.NewRegistry(
		tools.ObserveTool{},
		tools.WaitForChangeTool{},
		tools.PlanTool{},
		tools.MarkTool{},
		tools.ClickTool{},
		tools.TypeTool{},
		tools.PressTool{},
		tools.ScrollTool{},
		tools.DragTool{},
		tools.ObserveRegionTool{},
		tools.OpenURLTool{},
		tools.OpenAppTool{},
		tools.DoneTool{},
		tools.FailTool{},
	)
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{
		Dir: filepath.Join(t.TempDir(), "frames"),
	})
	if err != nil {
		t.Fatalf("NewFileFrameStore(): %v", err)
	}
	env := tools.ToolEnv{
		Desktop: bridge,
		Frames:  frames,
		State:   tools.NewRunState(),
	}
	return NewLoop(m, registry, env, nil, 12, opts...)
}

func TestLoopGuardNoChange(t *testing.T) {
	bridge := desktop.NewMockBridge()
	scripted := &sequenceModel{calls: []model.ToolCall{
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "click", Input: json.RawMessage(`{"x":100,"y":100}`)},
		{Name: "click", Input: json.RawMessage(`{"x":200,"y":200}`)},
		{Name: "click", Input: json.RawMessage(`{"x":300,"y":300}`)},
		{Name: "click", Input: json.RawMessage(`{"x":400,"y":400}`)},
		{Name: "done", Input: json.RawMessage(`{"summary":"done"}`)},
	}}
	loop := newLoopWithOptions(t, scripted, bridge)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click around"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	if actions := bridge.Actions(); len(actions) != 4 {
		t.Fatalf("got %d actions, want 4", len(actions))
	}
	guardIdx := findEventIndex(events, func(ev Event) bool {
		return ev.Type == EventGuard && ev.Reason == "no_change"
	})
	if guardIdx < 0 {
		t.Fatalf("missing no_change guard event: %+v", events)
	}
	if events[len(events)-1].Type != EventRunEnd || events[len(events)-1].FinishReason != FinishDone {
		t.Fatalf("unexpected final events: %+v", events[len(events)-2:])
	}
	requests := scripted.capturedRequests()
	if len(requests) < 6 || !hasTextPart(requests[5].Messages, "Guard warning:") {
		t.Fatalf("model did not receive the no-change recovery hint: %+v", requests)
	}
}

func TestLoopGuardRepeatedCall(t *testing.T) {
	bridge := desktop.NewMockBridge()
	scripted := &sequenceModel{calls: []model.ToolCall{
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "observe", Input: json.RawMessage(`{}`)},
	}}
	loop := newLoopWithOptions(t, scripted, bridge)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "observe loop"})
	if result.FinishReason != FinishGuard || result.Iterations != 4 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if !strings.Contains(result.Error, "repeated tool call") {
		t.Fatalf("unexpected error: %q", result.Error)
	}
	frameCount := 0
	for _, ev := range events {
		if ev.Type == EventFrame {
			frameCount++
		}
	}
	if frameCount != 3 {
		t.Fatalf("got %d frame events, want 3", frameCount)
	}
	if findEventIndex(events, func(ev Event) bool {
		return ev.Type == EventGuard && ev.Reason == "repeated_call"
	}) < 0 {
		t.Fatalf("missing repeated_call guard event: %+v", events)
	}
}

func TestLoopGuardRepeatedWaitForChange(t *testing.T) {
	bridge := desktop.NewMockBridge()
	waitInput := json.RawMessage(`{"timeout_ms":100}`)
	scripted := &sequenceModel{calls: []model.ToolCall{
		{Name: "wait_for_change", Input: waitInput},
		{Name: "wait_for_change", Input: waitInput},
		{Name: "wait_for_change", Input: waitInput},
		{Name: "wait_for_change", Input: waitInput},
		{Name: "done", Input: json.RawMessage(`{"summary":"waited"}`)},
	}}
	loop := newLoopWithOptions(t, scripted, bridge)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "wait for the build"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	waitResults := 0
	for _, ev := range events {
		if ev.Type == EventToolResult && ev.Name == "wait_for_change" {
			waitResults++
		}
	}
	if waitResults != 4 {
		t.Fatalf("got %d wait_for_change results, want 4", waitResults)
	}
	if findEventIndex(events, func(ev Event) bool {
		return ev.Type == EventGuard
	}) >= 0 {
		t.Fatalf("unexpected guard event: %+v", events)
	}
}

func TestLoopGuardRepeatedClick(t *testing.T) {
	bridge := desktop.NewMockBridge()
	scripted := &sequenceModel{calls: []model.ToolCall{
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "click", Input: json.RawMessage(`{"x":100,"y":100,"button":"left"}`)},
		{Name: "click", Input: json.RawMessage(`{"x":100,"y":100,"button":"right"}`)},
		{Name: "click", Input: json.RawMessage(`{"x":100,"y":100,"button":"middle"}`)},
		{Name: "click", Input: json.RawMessage(`{"x":100,"y":100,"button":"left"}`)},
	}}
	loop := newLoopWithOptions(t, scripted, bridge, WithGuard(GuardConfig{
		NoChangeThreshold:    10,
		RepeatClickThreshold: 4,
		RepeatCallThreshold:  10,
	}))

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click loop"})
	if result.FinishReason != FinishGuard {
		t.Fatalf("unexpected result: %+v", result)
	}
	if actions := bridge.Actions(); len(actions) != 3 {
		t.Fatalf("got %d actions, want 3", len(actions))
	}
	if findEventIndex(events, func(ev Event) bool {
		return ev.Type == EventGuard && ev.Reason == "repeated_click"
	}) < 0 {
		t.Fatalf("missing repeated_click guard event: %+v", events)
	}
}

func TestLoopPlanAndMarkEvents(t *testing.T) {
	bridge := desktop.NewMockBridge()
	scripted := &sequenceModel{calls: []model.ToolCall{
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "plan", Input: json.RawMessage(`{"items":["step one","step two"]}`)},
		{Name: "mark", Input: json.RawMessage(`{"x":250,"y":300,"label":"target"}`)},
		{Name: "done", Input: json.RawMessage(`{"summary":"done"}`)},
	}}
	loop := newLoopWithOptions(t, scripted, bridge)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "plan and mark"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	planIdx := findEventIndex(events, func(ev Event) bool { return ev.Type == EventPlanUpdated })
	if planIdx < 0 {
		t.Fatalf("missing plan_updated event: %+v", events)
	}
	planEvent := events[planIdx]
	if len(planEvent.Items) != 2 || planEvent.Items[0] != "step one" || planEvent.Items[1] != "step two" {
		t.Fatalf("unexpected plan event: %+v", planEvent)
	}
	markIdx := findEventIndex(events, func(ev Event) bool { return ev.Type == EventMark })
	if markIdx < 0 {
		t.Fatalf("missing mark event: %+v", events)
	}
	markEvent := events[markIdx]
	if markEvent.FrameID != "f_1" || markEvent.X == nil || *markEvent.X != 250 || markEvent.Y == nil || *markEvent.Y != 300 || markEvent.Label != "target" {
		t.Fatalf("unexpected mark event: %+v", markEvent)
	}
}

func TestLoopContextCompaction(t *testing.T) {
	bridge := desktop.NewMockBridge()
	longText := strings.Repeat("long typed text ", 80)
	typeInput, _ := json.Marshal(map[string]string{"text": longText})
	scripted := &sequenceModel{calls: []model.ToolCall{
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "type", Input: typeInput},
		{Name: "done", Input: json.RawMessage(`{"summary":"done"}`)},
	}}
	loop := newLoopWithOptions(t, scripted, bridge, WithContext(ContextConfig{
		MaxTokens:       500,
		KeepRecentUnits: 1,
	}))

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "compact me"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	compactedIdx := findEventIndex(events, func(ev Event) bool {
		return ev.Type == EventContextCompacted && ev.DroppedMessages > 0
	})
	if compactedIdx < 0 {
		t.Fatalf("missing context_compacted event: %+v", events)
	}
	requests := scripted.capturedRequests()
	if len(requests) != 3 {
		t.Fatalf("model received %d requests, want 3", len(requests))
	}
	finalMessages := requests[2].Messages
	hasSummary := false
	for _, msg := range finalMessages {
		for _, part := range msg.Parts {
			if part.Type == "text" && strings.Contains(part.Text, "[Compacted history:") {
				hasSummary = true
			}
		}
	}
	if !hasSummary {
		t.Fatalf("final request missing compacted summary: %+v", finalMessages)
	}
	lastImages := imageParts(finalMessages)
	if len(lastImages) != 1 || lastImages[0].FrameID != "f_2" {
		t.Fatalf("final request images = %+v, want only f_2", lastImages)
	}
}

func TestLoopMarkEventKeepsZeroCoordinates(t *testing.T) {
	scripted := &sequenceModel{calls: []model.ToolCall{
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "mark", Input: json.RawMessage(`{"x":0,"y":0,"label":"corner"}`)},
		{Name: "done", Input: json.RawMessage(`{"summary":"done"}`)},
	}}
	loop := newLoopWithOptions(t, scripted, desktop.NewMockBridge())

	_, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "mark the corner"})
	markIdx := findEventIndex(events, func(ev Event) bool { return ev.Type == EventMark })
	if markIdx < 0 {
		t.Fatalf("missing mark event: %+v", events)
	}
	raw, err := json.Marshal(events[markIdx])
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		X *int `json:"x"`
		Y *int `json:"y"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.X == nil || decoded.Y == nil || *decoded.X != 0 || *decoded.Y != 0 {
		t.Fatalf("mark event at (0, 0) lost its coordinates: %s", raw)
	}
}
