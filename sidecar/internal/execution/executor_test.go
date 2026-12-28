package execution

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/session"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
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
	return map[string]any{"type": "object"}
}
func (t *testTool) Idempotent() bool { return false }
func (t *testTool) Execute(_ context.Context, _ model.ToolCall, env tools.ToolEnv) tools.ToolResult {
	t.calls++
	if env.ReportAction != nil {
		env.ReportAction(tools.ActionReport{WindowID: "w1"})
	}
	if t.executed != nil {
		t.executed()
	}
	return t.result
}

type testApprover struct {
	allow bool
	reqs  int
	mu    sync.Mutex
}

func (a *testApprover) Prepare(req approval.Request) (*approval.Pending, error) {
	a.mu.Lock()
	a.reqs++
	a.mu.Unlock()
	return &approval.Pending{
		RequestID: "apr_test",
		Wait: func(context.Context) (approval.Decision, error) {
			return approval.Decision{Allowed: a.allow}, nil
		},
	}, nil
}
func (a *testApprover) ClearTask(string) {}

func newTestExecutor(t *testing.T, mode policy.Mode, tool tools.Tool, approver ApprovalBroker) (*Executor, chan session.Event) {
	t.Helper()
	state := tools.NewRunState()
	bridge := desktop.NewMockBridge()
	events := make(chan session.Event, 16)
	exec := NewExecutor("test_session", Dependencies{
		Bridge:          bridge,
		Tools:           tools.NewRegistry(tool),
		Approver:        approver,
		PolicyConfig:    policy.Config{Mode: mode, MaxActions: 10},
		DisableStale:    true,
		DisableVerifier: true,
	}, state, tools.ToolEnv{Desktop: bridge, State: state}, func(ev session.Event) {
		events <- ev
	}, Options{})
	return exec, events
}

func TestExecutorRunsToolAndEmitsAction(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Text: "clicked"}}
	exec, events := newTestExecutor(t, policy.ModeAuto, tool, &testApprover{allow: true})
	result := exec.Execute(context.Background(), Request{
		Call: model.ToolCall{ID: "c1", Name: "click", Input: json.RawMessage(`{}`)},
	})
	if !result.OK || result.Status != tools.StatusExecuted {
		t.Fatalf("unexpected result: %+v", result)
	}
	if tool.calls != 1 {
		t.Fatalf("calls = %d, want 1", tool.calls)
	}
	select {
	case ev := <-events:
		if ev.Type != session.EventAction || ev.CallID != "c1" || ev.Name != "click" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	default:
		t.Fatal("expected action event")
	}
}

func TestExecutorApprovalDenySkipsTool(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true}}
	approver := &testApprover{allow: false}
	exec, events := newTestExecutor(t, policy.ModeReview, tool, approver)
	result := exec.Execute(context.Background(), Request{
		Call: model.ToolCall{ID: "c2", Name: "click", Input: json.RawMessage(`{}`)},
	})
	if result.OK || !strings.Contains(result.Error, "approval denied") {
		t.Fatalf("unexpected result: %+v", result)
	}
	if tool.calls != 0 {
		t.Fatalf("calls = %d, want 0", tool.calls)
	}
	select {
	case ev := <-events:
		if ev.Type != session.EventApprovalRequest || ev.CallID != "c2" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	default:
		t.Fatal("expected approval request event")
	}
}

func TestExecutorFenceCancelsBeforeExecution(t *testing.T) {
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true}}
	exec, _ := newTestExecutor(t, policy.ModeAuto, tool, &testApprover{allow: true})
	result := exec.Execute(context.Background(), Request{
		Call:  model.ToolCall{ID: "c3", Name: "click", Input: json.RawMessage(`{}`)},
		Fence: func() bool { return false },
	})
	if result.OK || result.Status != tools.StatusCancelled {
		t.Fatalf("unexpected result: %+v", result)
	}
	if tool.calls != 0 {
		t.Fatalf("calls = %d, want 0", tool.calls)
	}
}

func TestExecutorLoopGuardBlocksRepeatedNoChange(t *testing.T) {
	changed := false
	tool := &testTool{name: "click", result: tools.ToolResult{OK: true, Changed: &changed}}
	exec, _ := newTestExecutor(t, policy.ModeAuto, tool, &testApprover{allow: true})
	call := model.ToolCall{ID: "c4", Name: "click", Input: json.RawMessage(`{}`)}
	for i := 0; i < 2; i++ {
		if res := exec.Execute(context.Background(), Request{Call: call}); !res.OK {
			t.Fatalf("call %d failed: %+v", i, res)
		}
	}
	res := exec.Execute(context.Background(), Request{Call: call})
	if res.OK || res.Status != tools.StatusRejected || !strings.Contains(res.Error, "loop guard") {
		t.Fatalf("expected loop guard rejection, got %+v", res)
	}
	if tool.calls != 2 {
		t.Fatalf("calls = %d, want 2", tool.calls)
	}
}

func newDoneGateExecutor(t *testing.T, click *testTool) *Executor {
	t.Helper()
	state := tools.NewRunState()
	bridge := desktop.NewMockBridge()
	return NewExecutor("test_session", Dependencies{
		Bridge:          bridge,
		Tools:           tools.NewRegistry(click, tools.DoneTool{}),
		PolicyConfig:    policy.Config{Mode: policy.ModeAuto, MaxActions: 10},
		DisableStale:    true,
		DisableVerifier: true,
	}, state, tools.ToolEnv{Desktop: bridge, State: state}, func(session.Event) {}, Options{})
}

func TestExecutorRejectsDoneAfterFailedSideEffect(t *testing.T) {
	click := &testTool{name: "click", result: tools.ToolResult{OK: false, Error: "action failed"}}
	exec := newDoneGateExecutor(t, click)
	ctx := context.Background()

	if res := exec.Execute(ctx, Request{Call: model.ToolCall{ID: "c1", Name: "click", Input: json.RawMessage(`{}`)}}); res.OK {
		t.Fatalf("click should fail: %+v", res)
	}
	doneCall := model.ToolCall{ID: "c2", Name: "done", Input: json.RawMessage(`{"summary":"closed"}`)}
	done := exec.Execute(ctx, Request{Call: doneCall})
	if done.OK || done.Terminal || !strings.Contains(done.Error, "done rejected") {
		t.Fatalf("done should be rejected after failed action: %+v", done)
	}

	click.result = tools.ToolResult{OK: true, Text: "clicked"}
	if res := exec.Execute(ctx, Request{Call: model.ToolCall{ID: "c3", Name: "click", Input: json.RawMessage(`{}`)}}); !res.OK {
		t.Fatalf("click retry should succeed: %+v", res)
	}
	done = exec.Execute(ctx, Request{Call: doneCall})
	if !done.OK || !done.Terminal || done.FinishReason != "done" {
		t.Fatalf("done should succeed after a successful side effect: %+v", done)
	}
}

func TestExecutorRejectsDoneAfterContradictedSideEffect(t *testing.T) {
	click := &testTool{name: "click", result: tools.ToolResult{
		OK:      true,
		Text:    "clicked",
		Verdict: &verify.Verdict{Kind: verify.VerdictContradicted},
	}}
	exec := newDoneGateExecutor(t, click)
	ctx := context.Background()
	if res := exec.Execute(ctx, Request{Call: model.ToolCall{ID: "c1", Name: "click", Input: json.RawMessage(`{}`)}}); !res.OK {
		t.Fatalf("click should execute: %+v", res)
	}
	done := exec.Execute(ctx, Request{Call: model.ToolCall{ID: "c2", Name: "done", Input: json.RawMessage(`{"summary":"clicked"}`)}})
	if done.OK || done.Terminal || !strings.Contains(done.Error, "done rejected") {
		t.Fatalf("done should be rejected after contradicted action: %+v", done)
	}
}

func TestExecutorResetsDoneGateOnNewUserTurn(t *testing.T) {
	click := &testTool{name: "click", result: tools.ToolResult{OK: false, Error: "action failed"}}
	exec := newDoneGateExecutor(t, click)
	ctx := context.Background()
	_ = exec.Execute(ctx, Request{Call: model.ToolCall{ID: "c1", Name: "click", Input: json.RawMessage(`{}`)}})
	exec.RecordUserText("that is enough, report back")
	done := exec.Execute(ctx, Request{Call: model.ToolCall{ID: "c2", Name: "done", Input: json.RawMessage(`{"summary":"could not close it"}`)}})
	if !done.OK || !done.Terminal {
		t.Fatalf("new user turn should clear the previous failure gate: %+v", done)
	}
}
