package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func newPolicyTestLoop(
	t *testing.T,
	m model.Model,
	bridge desktop.Bridge,
	engine *policy.Engine,
	broker ApprovalBroker,
	maxSteps int,
) *Loop {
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
	var opts []LoopOption
	if engine != nil {
		opts = append(opts, WithPolicy(engine, broker))
	}
	return NewLoop(m, registry, env, nil, maxSteps, opts...)
}

type fakeApprovalBroker struct {
	mu           sync.Mutex
	next         int
	allow        bool
	reason       string
	block        bool
	prepared     chan struct{}
	preparedOnce sync.Once
	requests     []ApprovalRequest
}

func (b *fakeApprovalBroker) Prepare(req ApprovalRequest) (*PendingApproval, error) {
	b.mu.Lock()
	b.next++
	id := fmt.Sprintf("apr_%d", b.next)
	b.requests = append(b.requests, req)
	b.mu.Unlock()
	if b.prepared != nil {
		b.preparedOnce.Do(func() { close(b.prepared) })
	}

	pending := &PendingApproval{
		RequestID: id,
		Cancel:    func() {},
	}
	if b.block {
		pending.Wait = func(ctx context.Context) (ApprovalDecision, error) {
			<-ctx.Done()
			return ApprovalDecision{}, ctx.Err()
		}
		return pending, nil
	}
	allowed := b.allow
	reason := b.reason
	pending.Wait = func(context.Context) (ApprovalDecision, error) {
		return ApprovalDecision{Allowed: allowed, Reason: reason}, nil
	}
	return pending, nil
}

func (b *fakeApprovalBroker) capturedRequests() []ApprovalRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]ApprovalRequest(nil), b.requests...)
}

func findEventIndex(events []Event, pred func(Event) bool) int {
	for i, ev := range events {
		if pred(ev) {
			return i
		}
	}
	return -1
}

func TestLoopPolicyReviewApprove(t *testing.T) {
	engine := policy.New(policy.Config{Mode: policy.ModeReview})
	broker := &fakeApprovalBroker{allow: true}
	bridge := desktop.NewMockBridge()
	scripted := &actionFlowModel{}
	loop := newPolicyTestLoop(t, scripted, bridge, engine, broker, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click it"})
	if result.FinishReason != FinishDone || result.Iterations != 3 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if actions := bridge.Actions(); len(actions) != 1 || actions[0].Type != "click" {
		t.Fatalf("unexpected actions: %+v", actions)
	}

	requests := broker.capturedRequests()
	if len(requests) != 1 {
		t.Fatalf("got %d approval requests, want 1: %+v", len(requests), requests)
	}
	if requests[0].ToolName != "click" || requests[0].ToolCallID != "call_2" || !strings.Contains(requests[0].Reason, "review mode") {
		t.Fatalf("unexpected approval request: %+v", requests[0])
	}

	approvalReqIdx := findEventIndex(events, func(ev Event) bool { return ev.Type == EventApprovalRequest })
	reviewingIdx := findEventIndex(events, func(ev Event) bool { return ev.Type == EventState && ev.State == StateReviewing })
	approvalResIdx := findEventIndex(events, func(ev Event) bool { return ev.Type == EventApprovalResolved })
	if approvalReqIdx < 0 || reviewingIdx < 0 || approvalResIdx < 0 {
		t.Fatalf("missing approval events in sequence: %+v", events)
	}
	executingIdx := -1
	for i := approvalResIdx + 1; i < len(events); i++ {
		if events[i].Type == EventState && events[i].State == StateExecuting {
			executingIdx = i
			break
		}
	}
	if executingIdx < 0 {
		t.Fatalf("missing executing state after approval: %+v", events)
	}
	if !(approvalReqIdx < reviewingIdx && reviewingIdx < approvalResIdx && approvalResIdx < executingIdx) {
		t.Fatalf("unexpected approval ordering: req=%d reviewing=%d resolved=%d executing=%d", approvalReqIdx, reviewingIdx, approvalResIdx, executingIdx)
	}

	reqEvent := events[approvalReqIdx]
	if reqEvent.RequestID != "apr_1" || reqEvent.Name != "click" || reqEvent.ToolCallID != "call_2" || !strings.Contains(reqEvent.Reason, "review mode") {
		t.Fatalf("unexpected approval_request event: %+v", reqEvent)
	}
	resEvent := events[approvalResIdx]
	if resEvent.RequestID != "apr_1" || resEvent.Allowed == nil || !*resEvent.Allowed {
		t.Fatalf("unexpected approval_resolved event: %+v", resEvent)
	}
	// Only the side-effect click should require approval; observe and done are
	// read-only and must not generate approval events.
	countApprovalRequests := 0
	for _, ev := range events {
		if ev.Type == EventApprovalRequest {
			countApprovalRequests++
		}
	}
	if countApprovalRequests != 1 {
		t.Fatalf("got %d approval_request events, want 1", countApprovalRequests)
	}
}

func TestLoopPolicyReviewDeny(t *testing.T) {
	engine := policy.New(policy.Config{Mode: policy.ModeReview})
	broker := &fakeApprovalBroker{allow: false, reason: "user denied the action"}
	bridge := desktop.NewMockBridge()
	scripted := &actionFlowModel{}
	loop := newPolicyTestLoop(t, scripted, bridge, engine, broker, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click it"})
	if result.FinishReason != FinishDone || result.Iterations != 3 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if actions := bridge.Actions(); len(actions) != 0 {
		t.Fatalf("denied action was executed: %+v", actions)
	}

	foundDenied := false
	for _, ev := range events {
		if ev.Type == EventApprovalResolved {
			if ev.Allowed == nil || *ev.Allowed {
				t.Fatalf("unexpected resolved event: %+v", ev)
			}
		}
		if ev.Type == EventToolResult && ev.Name == "click" {
			foundDenied = true
			if ev.OK == nil || *ev.OK || !strings.Contains(ev.Error, "approval denied") {
				t.Fatalf("unexpected click tool_result: %+v", ev)
			}
		}
	}
	if !foundDenied {
		t.Fatal("missing denied click tool_result event")
	}

	scripted.mu.Lock()
	requests := append([]model.ModelRequest(nil), scripted.requests...)
	scripted.mu.Unlock()
	if len(requests) != 3 {
		t.Fatalf("model received %d requests, want 3", len(requests))
	}
	foundErrorInHistory := false
	for _, msg := range requests[2].Messages {
		for _, part := range msg.Parts {
			if part.Type == "tool_result" && part.Name == "click" && strings.Contains(part.Output, "approval denied") {
				foundErrorInHistory = true
			}
		}
	}
	if !foundErrorInHistory {
		t.Fatal("denied tool result was not returned to the model")
	}
}

func TestLoopPolicyDryRun(t *testing.T) {
	engine := policy.New(policy.Config{Mode: policy.ModeDryRun})
	bridge := desktop.NewMockBridge()
	scripted := &actionFlowModel{}
	loop := newPolicyTestLoop(t, scripted, bridge, engine, nil, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click it"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	if actions := bridge.Actions(); len(actions) != 0 {
		t.Fatalf("dry-run executed actions: %+v", actions)
	}
	if findEventIndex(events, func(ev Event) bool { return ev.Type == EventApprovalRequest }) >= 0 {
		t.Fatal("dry-run should not request approval")
	}
	foundDryRunError := false
	for _, ev := range events {
		if ev.Type == EventToolResult && ev.Name == "click" {
			if ev.OK == nil || *ev.OK || !strings.Contains(ev.Error, "dry-run") {
				t.Fatalf("unexpected click tool_result: %+v", ev)
			}
			foundDryRunError = true
		}
	}
	if !foundDryRunError {
		t.Fatal("missing dry-run click tool_result")
	}
}

func TestLoopPolicyAutoExecutesWithoutApproval(t *testing.T) {
	engine := policy.New(policy.Config{Mode: policy.ModeAuto})
	bridge := desktop.NewMockBridge()
	scripted := &actionFlowModel{}
	loop := newPolicyTestLoop(t, scripted, bridge, engine, nil, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click it"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	if actions := bridge.Actions(); len(actions) != 1 {
		t.Fatalf("got %d actions, want 1", len(actions))
	}
	if findEventIndex(events, func(ev Event) bool { return ev.Type == EventApprovalRequest }) >= 0 {
		t.Fatal("auto mode should not request approval for normal click")
	}
}

type pressFlowModel struct {
	mu       sync.Mutex
	calls    int
	requests []model.ModelRequest
}

func (m *pressFlowModel) Stream(ctx context.Context, req model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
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
			ToolCalls:    []model.ToolCall{{ID: "call_2", Name: "press", Input: json.RawMessage(`{"keys":["win","r"]}`)}},
			FinishReason: "tool_call",
		}, nil
	default:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_3", Name: "done", Input: json.RawMessage(`{"summary":"done"}`)}},
			FinishReason: "tool_call",
		}, nil
	}
}

func TestLoopPolicyAutoSensitivePressRequiresApproval(t *testing.T) {
	engine := policy.New(policy.Config{Mode: policy.ModeAuto})
	broker := &fakeApprovalBroker{allow: true}
	bridge := desktop.NewMockBridge()
	scripted := &pressFlowModel{}
	loop := newPolicyTestLoop(t, scripted, bridge, engine, broker, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "open run dialog"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	requests := broker.capturedRequests()
	if len(requests) != 1 || requests[0].ToolName != "press" || !strings.Contains(requests[0].Reason, "Win key") {
		t.Fatalf("unexpected approval requests: %+v", requests)
	}
	actions := bridge.Actions()
	if len(actions) != 1 || actions[0].Type != "press" || len(actions[0].Keys) != 2 || actions[0].Keys[0] != "win" {
		t.Fatalf("unexpected actions: %+v", actions)
	}
	if findEventIndex(events, func(ev Event) bool { return ev.Type == EventApprovalResolved }) < 0 {
		t.Fatal("missing approval_resolved event")
	}
}

func TestLoopPolicyRequiresApprovalWithoutBroker(t *testing.T) {
	engine := policy.New(policy.Config{Mode: policy.ModeReview})
	bridge := desktop.NewMockBridge()
	scripted := &actionFlowModel{}
	loop := newPolicyTestLoop(t, scripted, bridge, engine, nil, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click it"})
	if result.FinishReason != FinishDone {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(bridge.Actions()) != 0 {
		t.Fatal("action executed without approval handler")
	}
	found := false
	for _, ev := range events {
		if ev.Type == EventToolResult && ev.Name == "click" {
			if ev.OK == nil || *ev.OK || !strings.Contains(ev.Error, "no approval handler") {
				t.Fatalf("unexpected click tool_result: %+v", ev)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("missing blocked click tool_result")
	}
}

type clickTwiceFlowModel struct {
	calls int
}

func (m *clickTwiceFlowModel) Stream(ctx context.Context, _ model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	m.calls++
	switch m.calls {
	case 1:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_1", Name: "observe", Input: json.RawMessage(`{}`)}},
			FinishReason: "tool_call",
		}, nil
	case 2:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_2", Name: "click", Input: json.RawMessage(`{"x":100,"y":100}`)}},
			FinishReason: "tool_call",
		}, nil
	case 3:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_3", Name: "click", Input: json.RawMessage(`{"x":100,"y":100}`)}},
			FinishReason: "tool_call",
		}, nil
	default:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_4", Name: "done", Input: json.RawMessage(`{"summary":"done"}`)}},
			FinishReason: "tool_call",
		}, nil
	}
}

func TestLoopPolicyActionLimit(t *testing.T) {
	engine := policy.New(policy.Config{Mode: policy.ModeAuto, MaxActions: 1})
	bridge := desktop.NewMockBridge()
	scripted := &clickTwiceFlowModel{}
	loop := newPolicyTestLoop(t, scripted, bridge, engine, nil, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "task_1", Text: "click twice"})
	if result.FinishReason != FinishDone || result.Iterations != 4 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if actions := bridge.Actions(); len(actions) != 1 {
		t.Fatalf("got %d actions, want 1: %+v", len(actions), actions)
	}
	foundLimitError := false
	for _, ev := range events {
		if ev.Type == EventToolResult && ev.Name == "click" && ev.OK != nil && !*ev.OK {
			if strings.Contains(ev.Error, "action limit reached") {
				foundLimitError = true
			}
		}
	}
	if !foundLimitError {
		t.Fatalf("missing action limit error in events: %+v", events)
	}
}

func TestLoopApprovalStopDoesNotExecute(t *testing.T) {
	engine := policy.New(policy.Config{Mode: policy.ModeReview})
	broker := &fakeApprovalBroker{block: true, prepared: make(chan struct{})}
	bridge := desktop.NewMockBridge()
	scripted := &actionFlowModel{}
	loop := newPolicyTestLoop(t, scripted, bridge, engine, broker, 8)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var events []Event
	approvalSeen := make(chan struct{})
	var once sync.Once
	sink := func(ev Event) error {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		if ev.Type == EventApprovalRequest {
			once.Do(func() { close(approvalSeen) })
		}
		return nil
	}
	resultCh := make(chan RunResult, 1)
	go func() {
		resultCh <- loop.Run(ctx, Task{ID: "task_1", Text: "click it"}, sink)
	}()

	select {
	case <-approvalSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("approval request was not emitted")
	}
	cancel()

	var result RunResult
	select {
	case result = <-resultCh:
	case <-time.After(2 * time.Second):
		t.Fatal("loop did not stop while awaiting approval")
	}
	if result.FinishReason != FinishStopped {
		t.Fatalf("unexpected result: %+v", result)
	}
	if actions := bridge.Actions(); len(actions) != 0 {
		t.Fatalf("action was executed after stop: %+v", actions)
	}

	mu.Lock()
	captured := append([]Event(nil), events...)
	mu.Unlock()
	if findEventIndex(captured, func(ev Event) bool {
		return ev.Type == EventApprovalResolved && ev.Allowed != nil && !*ev.Allowed
	}) < 0 {
		t.Fatalf("expected denied approval_resolved event: %+v", captured)
	}
	if findEventIndex(captured, func(ev Event) bool { return ev.Type == EventToolResult && ev.Name == "click" }) >= 0 {
		t.Fatalf("stopped approval should not emit click tool_result: %+v", captured)
	}
}

func TestLoopTimeout(t *testing.T) {
	blocking := &blockingModel{started: make(chan struct{})}
	loop := newTestLoop(t, blocking, desktop.NewMockBridge(), nil, 8)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	result, events := runCollect(loop, ctx, Task{ID: "task_1", Text: "slow"})
	if result.FinishReason != FinishTimeout || result.Error == "" || !strings.Contains(result.Error, "timed out") {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(events) < 2 {
		t.Fatalf("not enough events: %+v", events)
	}
	stateEvent := events[len(events)-2]
	endEvent := events[len(events)-1]
	if stateEvent.Type != EventState || stateEvent.State != StateError {
		t.Fatalf("unexpected timeout state: %+v", stateEvent)
	}
	if endEvent.Type != EventRunEnd || endEvent.FinishReason != FinishTimeout {
		t.Fatalf("unexpected timeout run_end: %+v", endEvent)
	}
}
