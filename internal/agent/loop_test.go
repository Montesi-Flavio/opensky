package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
	"github.com/icodehq/icode-dive/internal/store"
	"github.com/icodehq/icode-dive/internal/tools"
)

func newTestLoop(m model.Model, bridge desktop.Bridge, journal store.Journal, maxSteps int) *Loop {
	registry := tools.NewRegistry(tools.ObserveTool{}, tools.DoneTool{})
	return NewLoop(m, registry, tools.ToolEnv{Desktop: bridge}, journal, maxSteps)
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
	loop := newTestLoop(model.NewMockModel(), desktop.NewMockBridge(), journal, 8)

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
	if frame.FrameID != "f_1" || frame.WindowID != "mock-win" || frame.Path != "mock://f_1" ||
		frame.Width != 1280 || frame.Height != 720 || frame.Scale != 1 || frame.Hash != "mock-hash-f_1" {
		t.Fatalf("unexpected frame event: %+v", frame)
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
	loop := newTestLoop(blocking, desktop.NewMockBridge(), nil, 8)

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
	loop := newTestLoop(scripted, desktop.NewMockBridge(), nil, 8)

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
	if len(requests[0].Tools) != 2 {
		t.Fatalf("first request had %d tools, want 2", len(requests[0].Tools))
	}
	secondMessages := requests[1].Messages
	if len(secondMessages) != 3 {
		t.Fatalf("second request has %d messages, want 3: %+v", len(secondMessages), secondMessages)
	}
	last := secondMessages[2]
	if last.Role != model.RoleTool || len(last.Parts) != 1 || last.Parts[0].Type != "tool_result" {
		t.Fatalf("unexpected second request tool message: %+v", last)
	}
	if last.Parts[0].Name != "missing_tool" || last.Parts[0].OK == nil || *last.Parts[0].OK || !strings.HasPrefix(last.Parts[0].Output, "error:") {
		t.Fatalf("unexpected tool result part: %+v", last.Parts[0])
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
	loop := newTestLoop(always, desktop.NewMockBridge(), nil, 2)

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

type errorModel struct {
	err error
}

func (m errorModel) Stream(context.Context, model.ModelRequest, func(model.ModelEvent) error) (model.ModelResponse, error) {
	return model.ModelResponse{}, m.err
}

func TestLoopModelError(t *testing.T) {
	loop := newTestLoop(errorModel{err: errors.New("boom")}, desktop.NewMockBridge(), nil, 8)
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
