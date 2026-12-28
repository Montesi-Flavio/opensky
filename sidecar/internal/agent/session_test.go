package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/execution"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/session"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type scriptedPlanner struct {
	mu        sync.Mutex
	responses []planner.Response
	requests  []planner.Request
}

func (p *scriptedPlanner) Complete(_ context.Context, req planner.Request) (planner.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	if len(p.responses) == 0 {
		return planner.Response{}, fmt.Errorf("no scripted response")
	}
	resp := p.responses[0]
	p.responses = p.responses[1:]
	return resp, nil
}

type testTool struct {
	name   string
	calls  int
	result tools.ToolResult
}

func (t *testTool) Name() string        { return t.name }
func (t *testTool) Description() string { return "test tool" }
func (t *testTool) InputSchema() map[string]any {
	return map[string]any{"type": "object"}
}
func (t *testTool) Idempotent() bool { return false }
func (t *testTool) Execute(_ context.Context, _ model.ToolCall, _ tools.ToolEnv) tools.ToolResult {
	t.calls++
	return t.result
}

type testApprover struct {
	allow bool
	reqs  int
	mu    sync.Mutex
}

func (a *testApprover) Prepare(approval.Request) (*approval.Pending, error) {
	a.mu.Lock()
	a.reqs++
	a.mu.Unlock()
	return &approval.Pending{
		RequestID: "apr_agent",
		Wait: func(context.Context) (approval.Decision, error) {
			return approval.Decision{Allowed: a.allow}, nil
		},
	}, nil
}
func (a *testApprover) ClearTask(string) {}

func newAgentForTest(t *testing.T, p planner.Planner, mode policy.Mode, tool tools.Tool, approver execution.ApprovalBroker, maxSteps int) (*Session, chan session.Event, *tools.RunState) {
	t.Helper()
	state := tools.NewRunState()
	bridge := desktop.NewMockBridge()
	events := make(chan session.Event, 64)
	registry := tools.NewRegistry(tool, tools.DoneTool{})
	exec := execution.NewExecutor("agent_test", execution.Dependencies{
		Bridge:          bridge,
		Tools:           registry,
		Approver:        approver,
		PolicyConfig:    policy.Config{Mode: mode, MaxActions: 10},
		DisableStale:    true,
		DisableVerifier: true,
	}, state, tools.ToolEnv{Desktop: bridge, State: state}, func(ev session.Event) {
		events <- ev
	}, execution.Options{})
	sess, err := NewSession(Config{
		SessionID:    "agent_test",
		Instructions: "test instructions",
		Planner:      p,
		Executor:     exec,
		Tools:        registry,
		State:        state,
		Emit:         func(ev session.Event) { events <- ev },
		MaxSteps:     maxSteps,
	})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return sess, events, state
}

func drainEvents(ch chan session.Event) []session.Event {
	var out []session.Event
	for {
		select {
		case ev := <-ch:
			out = append(out, ev)
		default:
			return out
		}
	}
}

func TestAgentLoopToolThenDone(t *testing.T) {
	tool := &testTool{name: "probe", result: tools.ToolResult{OK: true, Text: "probed"}}
	p := &scriptedPlanner{responses: []planner.Response{
		{Text: "checking", ToolCalls: []model.ToolCall{{ID: "c1", Name: "probe", Input: json.RawMessage(`{}`)}}},
		{ToolCalls: []model.ToolCall{{ID: "c2", Name: "done", Input: json.RawMessage(`{"summary":"finished"}`)}}},
	}}
	sess, events, _ := newAgentForTest(t, p, policy.ModeAuto, tool, &testApprover{allow: true}, 8)
	if err := sess.SubmitUserText(context.Background(), "do the task"); err != nil {
		t.Fatalf("SubmitUserText: %v", err)
	}
	if tool.calls != 1 {
		t.Fatalf("tool calls = %d, want 1", tool.calls)
	}
	if len(p.requests) != 2 {
		t.Fatalf("planner requests = %d, want 2", len(p.requests))
	}
	if len(p.requests[0].Messages) != 1 || p.requests[0].Messages[0].Role != planner.RoleUser {
		t.Fatalf("unexpected first request messages: %+v", p.requests[0].Messages)
	}
	second := p.requests[1].Messages
	if len(second) != 3 || second[1].Role != planner.RoleAssistant || len(second[1].ToolCalls) != 1 || second[2].Role != planner.RoleTool {
		t.Fatalf("unexpected second request messages: %+v", second)
	}
	if !strings.Contains(second[2].Text, `"ok":true`) {
		t.Fatalf("expected tool result JSON, got %q", second[2].Text)
	}
	evs := drainEvents(events)
	var toolCall, toolResult, output, turnEnd bool
	for _, ev := range evs {
		switch ev.Type {
		case session.EventToolCall:
			toolCall = true
		case session.EventToolResult:
			toolResult = true
		case session.EventOutputText:
			output = output || ev.Final
		case session.EventTurnEnd:
			turnEnd = true
		}
	}
	if !toolCall || !toolResult || !output || !turnEnd {
		t.Fatalf("missing events: call=%v result=%v output=%v end=%v all=%+v", toolCall, toolResult, output, turnEnd, evs)
	}
}

func TestAgentApprovalDeniedIsFedBackToPlanner(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true}}
	approver := &testApprover{allow: false}
	p := &scriptedPlanner{responses: []planner.Response{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "click", Input: json.RawMessage(`{}`)}}},
		{Text: "I stopped because approval was denied."},
	}}
	sess, events, _ := newAgentForTest(t, p, policy.ModeReview, tool, approver, 8)
	if err := sess.SubmitUserText(context.Background(), "click it"); err != nil {
		t.Fatalf("SubmitUserText: %v", err)
	}
	if tool.calls != 0 {
		t.Fatalf("tool calls = %d, want 0", tool.calls)
	}
	if approver.reqs != 1 {
		t.Fatalf("approval requests = %d, want 1", approver.reqs)
	}
	if len(p.requests) != 2 || len(p.requests[1].Messages) != 3 {
		t.Fatalf("unexpected planner requests: %+v", p.requests)
	}
	toolMsg := p.requests[1].Messages[2]
	if !strings.Contains(toolMsg.Text, "approval denied") {
		t.Fatalf("expected approval denial in tool message, got %q", toolMsg.Text)
	}
	var sawApproval bool
	for _, ev := range drainEvents(events) {
		if ev.Type == session.EventApprovalRequest {
			sawApproval = true
		}
	}
	if !sawApproval {
		t.Fatal("expected approval request event")
	}
}

func TestAgentMaxStepsEmitsError(t *testing.T) {
	tool := &testTool{name: "probe", result: tools.ToolResult{OK: true}}
	p := &scriptedPlanner{responses: []planner.Response{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "probe", Input: json.RawMessage(`{}`)}}},
		{ToolCalls: []model.ToolCall{{ID: "c2", Name: "probe", Input: json.RawMessage(`{}`)}}},
	}}
	sess, events, _ := newAgentForTest(t, p, policy.ModeAuto, tool, &testApprover{allow: true}, 2)
	err := sess.SubmitUserText(context.Background(), "loop")
	if err == nil || !strings.Contains(err.Error(), "max steps") {
		t.Fatalf("expected max steps error, got %v", err)
	}
	var sawError bool
	for _, ev := range drainEvents(events) {
		if ev.Type == session.EventError {
			sawError = true
		}
	}
	if !sawError {
		t.Fatal("expected error event")
	}
}

func TestAgentCarriesProviderStateIntoAssistantHistory(t *testing.T) {
	tool := &testTool{name: "probe", result: tools.ToolResult{OK: true, Text: "probed"}}
	opaque := "opaque-claude-thinking-state"
	p := &scriptedPlanner{responses: []planner.Response{
		{
			Text:          "checking",
			ProviderState: opaque,
			ToolCalls:     []model.ToolCall{{ID: "c1", Name: "probe", Input: json.RawMessage(`{}`)}},
		},
		{Text: "done"},
	}}
	sess, _, _ := newAgentForTest(t, p, policy.ModeAuto, tool, &testApprover{allow: true}, 8)
	if err := sess.SubmitUserText(context.Background(), "do the task"); err != nil {
		t.Fatalf("SubmitUserText: %v", err)
	}
	if len(p.requests) != 2 {
		t.Fatalf("planner requests = %d, want 2", len(p.requests))
	}
	assistant := p.requests[1].Messages[1]
	if assistant.Role != planner.RoleAssistant || assistant.ProviderState != opaque {
		t.Fatalf("assistant message did not preserve provider state: %+v", assistant)
	}
	if messages := sess.Messages(); len(messages) != 4 || messages[1].ProviderState != opaque {
		t.Fatalf("session messages did not preserve provider state: %+v", messages)
	}
}
