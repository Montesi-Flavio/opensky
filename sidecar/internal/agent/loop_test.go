package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func newTestLoop(t *testing.T, m model.Model, bridge desktop.Bridge, journal store.Journal, maxSteps int) *Loop {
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
	return NewLoop(m, registry, env, journal, maxSteps)
}

func runCollect(loop *Loop, ctx context.Context, task Task) (RunResult, []Event) {
	var events []Event
	result := loop.Run(ctx, task, func(ev Event) error {
		events = append(events, ev)
		return nil
	})
	return result, events
}

func assertEventTypes(t *testing.T, events []Event, want []string) {
	t.Helper()
	if len(events) != len(want) {
		t.Fatalf("got %d events, want %d: %+v", len(events), len(want), events)
	}
	for i := range want {
		if events[i].Type != want[i] {
			t.Errorf("event %d type = %q, want %q", i, events[i].Type, want[i])
		}
	}
}

func TestLoopSuccessWithMockModel(t *testing.T) {
	journal := store.NewMemoryJournal()
	loop := newTestLoop(t, model.NewMockModel(), desktop.NewMockBridge(), journal, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "do demo"})
	if result.FinishReason != FinishDone || result.Iterations != 2 || result.Summary != "demo complete" || result.Error != "" {
		t.Fatalf("unexpected result: %+v", result)
	}

	assertEventTypes(t, events, []string{
		EventState,
		EventToolCall,
		EventState,
		EventFrame,
		EventToolResult,
		EventState,
		EventToolCall,
		EventState,
		EventToolResult,
		EventState,
		EventRunEnd,
	})

	for i, ev := range events {
		if ev.TaskID != "task_1" {
			t.Errorf("event %d taskId = %q", i, ev.TaskID)
		}
	}

	if events[0].State != StatePlanning || events[2].State != StateExecuting {
		t.Fatalf("unexpected state events: %+v %+v", events[0], events[2])
	}
	if events[1].ToolCallID != "call_1" || events[1].Name != "observe" || string(events[1].Input) != "{}" {
		t.Fatalf("unexpected observe tool_call: %+v", events[1])
	}

	frame := events[3]
	if frame.FrameID != "f_1" || frame.WindowID != "mock-win" || frame.MimeType != "image/jpeg" ||
		frame.Width != 320 || frame.Height != 180 || frame.Scale != 1 || len(frame.Hash) != 64 {
		t.Fatalf("unexpected frame event: %+v", frame)
	}
	if !filepath.IsAbs(frame.Path) {
		t.Fatalf("frame path is not absolute: %q", frame.Path)
	}
	if _, err := os.Stat(frame.Path); err != nil {
		t.Fatalf("frame file missing: %v", err)
	}

	observeResult := events[4]
	if observeResult.ToolCallID != "call_1" || observeResult.Name != "observe" || observeResult.OK == nil || !*observeResult.OK {
		t.Fatalf("unexpected observe result: %+v", observeResult)
	}
	if !strings.Contains(observeResult.Text, "f_1") || observeResult.Error != "" {
		t.Fatalf("unexpected observe result text: %+v", observeResult)
	}

	if events[5].State != StatePlanning || events[7].State != StateExecuting {
		t.Fatalf("unexpected second-turn states: %+v %+v", events[5], events[7])
	}
	doneCall := events[6]
	if doneCall.ToolCallID != "call_2" || doneCall.Name != "done" {
		t.Fatalf("unexpected done tool_call: %+v", doneCall)
	}
	var doneInput struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal(doneCall.Input, &doneInput); err != nil || doneInput.Summary != "demo complete" {
		t.Fatalf("unexpected done input %s: %v", doneCall.Input, err)
	}

	doneResult := events[8]
	if doneResult.ToolCallID != "call_2" || doneResult.Name != "done" || doneResult.OK == nil || !*doneResult.OK || doneResult.Text != "done" {
		t.Fatalf("unexpected done result: %+v", doneResult)
	}
	if events[9].State != StateDone {
		t.Fatalf("unexpected final state: %+v", events[9])
	}
	runEnd := events[10]
	if runEnd.FinishReason != FinishDone || runEnd.Iterations != 2 || runEnd.Summary != "demo complete" || runEnd.Error != "" {
		t.Fatalf("unexpected run_end: %+v", runEnd)
	}

	entries := journal.Entries()
	if len(entries) != len(events) {
		t.Fatalf("journal has %d entries, want %d", len(entries), len(events))
	}
	for i, entry := range entries {
		var recorded Event
		if err := json.Unmarshal(entry, &recorded); err != nil {
			t.Fatalf("journal entry %d invalid JSON: %v", i, err)
		}
		if recorded.TaskID != "task_1" || recorded.Type != events[i].Type {
			t.Errorf("journal entry %d = %+v, want taskId/task_1 type/%s", i, recorded, events[i].Type)
		}
	}
}

type blockingModel struct {
	started chan struct{}
	once    sync.Once
}

func (m *blockingModel) Stream(ctx context.Context, _ model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	m.once.Do(func() { close(m.started) })
	<-ctx.Done()
	return model.ModelResponse{}, ctx.Err()
}

func TestLoopStoppedByContextCancel(t *testing.T) {
	blocking := &blockingModel{started: make(chan struct{})}
	loop := newTestLoop(t, blocking, desktop.NewMockBridge(), nil, 8)

	ctx, cancel := context.WithCancel(context.Background())
	var events []Event
	done := make(chan RunResult, 1)
	go func() {
		done <- loop.Run(ctx, Task{ID: "task_1", Text: "slow"}, func(ev Event) error {
			events = append(events, ev)
			return nil
		})
	}()

	select {
	case <-blocking.started:
	case <-time.After(time.Second):
		t.Fatal("model did not start")
	}
	cancel()

	var result RunResult
	select {
	case result = <-done:
	case <-time.After(time.Second):
		t.Fatal("loop did not stop after cancel")
	}

	if result.FinishReason != FinishStopped || result.Iterations != 1 || result.Error != "" {
		t.Fatalf("unexpected result: %+v", result)
	}
	assertEventTypes(t, events, []string{EventState, EventState, EventRunEnd})
	if events[0].State != StatePlanning || events[1].State != StateStopped {
		t.Fatalf("unexpected state events: %+v", events)
	}
	if events[2].FinishReason != FinishStopped || events[2].Iterations != 1 {
		t.Fatalf("unexpected run_end: %+v", events[2])
	}
}

type scriptedToolFailureModel struct {
	mu       sync.Mutex
	calls    int
	requests []model.ModelRequest
}

func (m *scriptedToolFailureModel) Stream(ctx context.Context, req model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	m.mu.Lock()
	call := m.calls
	m.calls++
	m.requests = append(m.requests, req)
	m.mu.Unlock()

	if call == 0 {
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_1", Name: "missing_tool", Input: json.RawMessage(`{}`)}},
			FinishReason: "tool_call",
		}, nil
	}
	return model.ModelResponse{
		ToolCalls:    []model.ToolCall{{ID: "call_2", Name: "done", Input: json.RawMessage(`{"summary":"recovered"}`)}},
		FinishReason: "tool_call",
	}, nil
}

func TestLoopToolFailureContinuesToModel(t *testing.T) {
	scripted := &scriptedToolFailureModel{}
	loop := newTestLoop(t, scripted, desktop.NewMockBridge(), nil, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "do demo"})
	if result.FinishReason != FinishDone || result.Iterations != 2 || result.Summary != "recovered" {
		t.Fatalf("unexpected result: %+v", result)
	}

	foundFailedResult := false
	for _, ev := range events {
		if ev.Type == EventToolResult && ev.Name == "missing_tool" {
			foundFailedResult = true
			if ev.OK == nil || *ev.OK || !strings.Contains(ev.Error, "unknown tool") {
				t.Fatalf("unexpected failed tool_result: %+v", ev)
			}
		}
	}
	if !foundFailedResult {
		t.Fatal("missing failed tool_result event")
	}

	scripted.mu.Lock()
	requests := append([]model.ModelRequest(nil), scripted.requests...)
	scripted.mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("model received %d requests, want 2", len(requests))
	}
	if len(requests[0].Tools) != 14 {
		t.Fatalf("first request had %d tools, want 14", len(requests[0].Tools))
	}
	secondMessages := requests[1].Messages
	if len(secondMessages) != 4 {
		t.Fatalf("second request has %d messages, want 4: %+v", len(secondMessages), secondMessages)
	}
	last := secondMessages[3]
	if last.Role != model.RoleTool || len(last.Parts) != 1 || last.Parts[0].Type != "tool_result" {
		t.Fatalf("unexpected second request tool message: %+v", last)
	}
	if last.Parts[0].Name != "missing_tool" || last.Parts[0].OK == nil || *last.Parts[0].OK || !strings.HasPrefix(last.Parts[0].Output, "error:") {
		t.Fatalf("unexpected tool result part: %+v", last.Parts[0])
	}
}

func TestLoopSendsComputerUseSystemPrompt(t *testing.T) {
	scripted := &sequenceModel{calls: []model.ToolCall{
		{Name: "observe", Input: json.RawMessage(`{}`)},
		{Name: "done", Input: json.RawMessage(`{"summary":"ok"}`)},
	}}
	loop := newTestLoop(t, scripted, desktop.NewMockBridge(), nil, 0)

	result, _ := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "open settings"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	requests := scripted.capturedRequests()
	if len(requests) == 0 {
		t.Fatal("model received no requests")
	}
	messages := requests[0].Messages
	if len(messages) < 2 || messages[0].Role != model.RoleSystem || messages[1].Role != model.RoleUser {
		t.Fatalf("unexpected initial messages: %+v", messages)
	}
	system := messages[0].Parts[0].Text
	for _, want := range []string{"0-1000", "observe_region", "No visible change detected", "done", "fail"} {
		if !strings.Contains(system, want) {
			t.Fatalf("system prompt missing %q: %q", want, system)
		}
	}
	if messages[1].Parts[0].Text != "open settings" {
		t.Fatalf("unexpected task message: %+v", messages[1])
	}
}

type alwaysObserveModel struct {
	calls int
}

func (m *alwaysObserveModel) Stream(ctx context.Context, _ model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	m.calls++
	return model.ModelResponse{
		ToolCalls: []model.ToolCall{{
			ID:    fmt.Sprintf("call_%d", m.calls),
			Name:  "observe",
			Input: json.RawMessage(`{}`),
		}},
		FinishReason: "tool_call",
	}, nil
}

func TestLoopMaxSteps(t *testing.T) {
	always := &alwaysObserveModel{}
	loop := newTestLoop(t, always, desktop.NewMockBridge(), nil, 2)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "loop forever"})
	if result.FinishReason != FinishMaxSteps || result.Iterations != 2 || !strings.Contains(result.Error, "max steps") {
		t.Fatalf("unexpected result: %+v", result)
	}
	if always.calls != 2 {
		t.Fatalf("model called %d times, want 2", always.calls)
	}

	frames, calls := 0, 0
	for _, ev := range events {
		switch ev.Type {
		case EventFrame:
			frames++
		case EventToolCall:
			calls++
		}
	}
	if frames != 2 || calls != 2 {
		t.Fatalf("got %d frames / %d tool calls, want 2 / 2", frames, calls)
	}
	if len(events) < 2 {
		t.Fatalf("not enough events: %+v", events)
	}
	end := events[len(events)-1]
	state := events[len(events)-2]
	if state.Type != EventState || state.State != StateError {
		t.Fatalf("unexpected terminal state event: %+v", state)
	}
	if end.Type != EventRunEnd || end.FinishReason != FinishMaxSteps || end.Iterations != 2 {
		t.Fatalf("unexpected run_end: %+v", end)
	}
}

func TestLoopUnlimitedSteps(t *testing.T) {
	calls := make([]model.ToolCall, 0, 10)
	for i := 0; i < 10; i++ {
		items, err := json.Marshal(map[string]any{"items": []string{fmt.Sprintf("step %d", i+1)}})
		if err != nil {
			t.Fatal(err)
		}
		calls = append(calls, model.ToolCall{Name: "plan", Input: items})
	}
	scripted := &sequenceModel{calls: calls}
	loop := newTestLoop(t, scripted, desktop.NewMockBridge(), nil, 0)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "complex task"})
	if result.FinishReason != FinishDone || result.Iterations != len(calls)+1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if findEventIndex(events, func(ev Event) bool { return ev.Type == EventGuard }) >= 0 {
		t.Fatalf("unexpected guard event: %+v", events)
	}
}

type errorModel struct {
	err error
}

func (m errorModel) Stream(context.Context, model.ModelRequest, func(model.ModelEvent) error) (model.ModelResponse, error) {
	return model.ModelResponse{}, m.err
}

func TestLoopModelError(t *testing.T) {
	loop := newTestLoop(t, errorModel{err: errors.New("boom")}, desktop.NewMockBridge(), nil, 8)
	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "fail"})
	if result.FinishReason != FinishError || result.Iterations != 1 || !strings.Contains(result.Error, "model error: boom") {
		t.Fatalf("unexpected result: %+v", result)
	}
	assertEventTypes(t, events, []string{EventState, EventState, EventRunEnd})
	if events[1].State != StateError {
		t.Fatalf("unexpected state: %+v", events[1])
	}
	end := events[2]
	if end.FinishReason != FinishError || end.Iterations != 1 || !strings.Contains(end.Error, "model error: boom") {
		t.Fatalf("unexpected run_end: %+v", end)
	}
}

type frameInspectingModel struct {
	mu       sync.Mutex
	calls    int
	requests []model.ModelRequest
}

func (m *frameInspectingModel) Stream(ctx context.Context, req model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	m.mu.Lock()
	call := m.calls
	m.calls++
	m.requests = append(m.requests, req)
	m.mu.Unlock()

	switch call {
	case 0:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_1", Name: "observe", Input: json.RawMessage(`{}`)}},
			FinishReason: "tool_call",
		}, nil
	case 1:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_2", Name: "observe", Input: json.RawMessage(`{}`)}},
			FinishReason: "tool_call",
		}, nil
	default:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_3", Name: "done", Input: json.RawMessage(`{"summary":"saw frames"}`)}},
			FinishReason: "tool_call",
		}, nil
	}
}

func imageParts(messages []model.Message) []model.ContentPart {
	var images []model.ContentPart
	for _, msg := range messages {
		for _, part := range msg.Parts {
			if part.Type == "image" {
				images = append(images, part)
			}
		}
	}
	return images
}

func hasTextPart(messages []model.Message, substr string) bool {
	for _, msg := range messages {
		for _, part := range msg.Parts {
			if part.Type == "text" && strings.Contains(part.Text, substr) {
				return true
			}
		}
	}
	return false
}

func TestLoopAttachesOnlyLatestFrameToModelContext(t *testing.T) {
	inspector := &frameInspectingModel{}
	loop := newTestLoop(t, inspector, desktop.NewMockBridge(), nil, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "look twice"})
	if result.FinishReason != FinishDone || result.Iterations != 3 || result.Summary != "saw frames" {
		t.Fatalf("unexpected result: %+v", result)
	}

	var frameEvents []Event
	for _, ev := range events {
		if ev.Type == EventFrame {
			frameEvents = append(frameEvents, ev)
		}
	}
	if len(frameEvents) != 2 {
		t.Fatalf("got %d frame events, want 2", len(frameEvents))
	}
	if frameEvents[0].FrameID != "f_1" || frameEvents[0].MimeType != "image/jpeg" {
		t.Fatalf("unexpected first frame event: %+v", frameEvents[0])
	}
	if frameEvents[1].FrameID != "f_2" || frameEvents[1].MimeType != "image/jpeg" {
		t.Fatalf("unexpected second frame event: %+v", frameEvents[1])
	}

	inspector.mu.Lock()
	requests := append([]model.ModelRequest(nil), inspector.requests...)
	inspector.mu.Unlock()
	if len(requests) != 3 {
		t.Fatalf("model received %d requests, want 3", len(requests))
	}

	if images := imageParts(requests[0].Messages); len(images) != 0 {
		t.Fatalf("first request unexpectedly had images: %+v", images)
	}

	firstImages := imageParts(requests[1].Messages)
	if len(firstImages) != 1 {
		t.Fatalf("second request has %d images, want 1: %+v", len(firstImages), firstImages)
	}
	if firstImages[0].FrameID != "f_1" || firstImages[0].Path != frameEvents[0].Path || firstImages[0].MimeType != "image/jpeg" {
		t.Fatalf("unexpected first observation image: %+v", firstImages[0])
	}
	if _, err := os.Stat(firstImages[0].Path); err != nil {
		t.Fatalf("first observation frame file missing: %v", err)
	}
	if !hasTextPart(requests[1].Messages, "Current observation: frame f_1") {
		t.Fatalf("second request missing observation text: %+v", requests[1].Messages)
	}

	secondImages := imageParts(requests[2].Messages)
	if len(secondImages) != 1 {
		t.Fatalf("third request has %d images, want 1: %+v", len(secondImages), secondImages)
	}
	if secondImages[0].FrameID != "f_2" || secondImages[0].Path != frameEvents[1].Path {
		t.Fatalf("third request image = %+v, want f_2 at %s", secondImages[0], frameEvents[1].Path)
	}
	if !hasTextPart(requests[2].Messages, "[frame f_1 image omitted]") {
		t.Fatalf("third request missing demoted frame placeholder: %+v", requests[2].Messages)
	}
}

type actionFlowModel struct {
	mu       sync.Mutex
	calls    int
	requests []model.ModelRequest
}

func (m *actionFlowModel) Stream(ctx context.Context, req model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	m.mu.Lock()
	call := m.calls
	m.calls++
	m.requests = append(m.requests, req)
	m.mu.Unlock()

	switch call {
	case 0:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_1", Name: "observe", Input: json.RawMessage(`{}`)}},
			FinishReason: "tool_call",
		}, nil
	case 1:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_2", Name: "click", Input: json.RawMessage(`{"x":500,"y":400}`)}},
			FinishReason: "tool_call",
		}, nil
	default:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_3", Name: "done", Input: json.RawMessage(`{"summary":"clicked"}`)}},
			FinishReason: "tool_call",
		}, nil
	}
}

func TestLoopObserveClickDone(t *testing.T) {
	modelUnderTest := &actionFlowModel{}
	bridge := desktop.NewMockBridge()
	loop := newTestLoop(t, modelUnderTest, bridge, nil, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click it"})
	if result.FinishReason != FinishDone || result.Iterations != 3 || result.Summary != "clicked" {
		t.Fatalf("unexpected result: %+v", result)
	}

	actions := bridge.Actions()
	if len(actions) != 1 {
		t.Fatalf("got %d actions, want 1", len(actions))
	}
	if actions[0].Type != "click" || actions[0].WindowID != "mock-win" || actions[0].NormX != 500 || actions[0].NormY != 400 {
		t.Fatalf("unexpected click action: %+v", actions[0])
	}

	var frameEvents []Event
	for _, ev := range events {
		if ev.Type == EventFrame {
			frameEvents = append(frameEvents, ev)
		}
	}
	if len(frameEvents) != 2 || frameEvents[0].FrameID != "f_1" || frameEvents[1].FrameID != "f_2" {
		t.Fatalf("unexpected frame events: %+v", frameEvents)
	}
	for _, frame := range frameEvents {
		if _, err := os.Stat(frame.Path); err != nil {
			t.Fatalf("frame file %q missing: %v", frame.Path, err)
		}
	}

	modelUnderTest.mu.Lock()
	requests := append([]model.ModelRequest(nil), modelUnderTest.requests...)
	modelUnderTest.mu.Unlock()
	if len(requests) != 3 {
		t.Fatalf("model received %d requests, want 3", len(requests))
	}
	lastImages := imageParts(requests[2].Messages)
	if len(lastImages) != 1 || lastImages[0].FrameID != "f_2" {
		t.Fatalf("third request images = %+v, want only f_2", lastImages)
	}
	if !hasTextPart(requests[2].Messages, "[frame f_1 image omitted]") {
		t.Fatalf("third request missing demoted f_1 placeholder")
	}
}

type failCallModel struct{}

func (failCallModel) Stream(ctx context.Context, _ model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	return model.ModelResponse{
		ToolCalls:    []model.ToolCall{{ID: "call_1", Name: "fail", Input: json.RawMessage(`{"reason":"cannot find button"}`)}},
		FinishReason: "tool_call",
	}, nil
}

func TestLoopFailTool(t *testing.T) {
	loop := newTestLoop(t, failCallModel{}, desktop.NewMockBridge(), nil, 8)
	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "fail it"})
	if result.FinishReason != FinishFailed || result.Iterations != 1 || !strings.Contains(result.Error, "cannot find button") {
		t.Fatalf("unexpected result: %+v", result)
	}

	foundFailResult := false
	for _, ev := range events {
		if ev.Type == EventToolResult && ev.Name == "fail" {
			foundFailResult = true
			if ev.OK == nil || *ev.OK || !strings.Contains(ev.Error, "cannot find button") {
				t.Fatalf("unexpected fail tool_result: %+v", ev)
			}
		}
	}
	if !foundFailResult {
		t.Fatal("missing fail tool_result event")
	}
	if len(events) < 2 {
		t.Fatalf("not enough events: %+v", events)
	}
	stateEvent := events[len(events)-2]
	endEvent := events[len(events)-1]
	if stateEvent.Type != EventState || stateEvent.State != StateError {
		t.Fatalf("unexpected terminal state: %+v", stateEvent)
	}
	if endEvent.Type != EventRunEnd || endEvent.FinishReason != FinishFailed || !strings.Contains(endEvent.Error, "cannot find button") {
		t.Fatalf("unexpected run_end: %+v", endEvent)
	}
}

type finishOnlyModel struct{ finishReason string }

func (m finishOnlyModel) Stream(context.Context, model.ModelRequest, func(model.ModelEvent) error) (model.ModelResponse, error) {
	return model.ModelResponse{FinishReason: m.finishReason}, nil
}

func TestLoopCutOffReplyIsNotDone(t *testing.T) {
	for _, reason := range []string{"length", "content_filter", "refusal", "model_context_window_exceeded"} {
		t.Run(reason, func(t *testing.T) {
			loop := newTestLoop(t, finishOnlyModel{finishReason: reason}, desktop.NewMockBridge(), nil, 8)
			result, _ := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "answer"})
			if result.FinishReason != FinishError || !strings.Contains(result.Error, reason) {
				t.Fatalf("unexpected result: %+v", result)
			}
		})
	}
	loop := newTestLoop(t, finishOnlyModel{finishReason: "stop"}, desktop.NewMockBridge(), nil, 8)
	result, _ := runCollect(loop, context.Background(), Task{ID: "task_2", Text: "answer"})
	if result.FinishReason != FinishDone {
		t.Fatalf("a normal stop must still be done: %+v", result)
	}
}
