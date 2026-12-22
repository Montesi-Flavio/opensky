package live

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func collectBridgeEventsUntilResult(t *testing.T, events <-chan Event, callID string) []Event {
	t.Helper()
	deadline := time.After(3 * time.Second)
	collected := make([]Event, 0, 8)
	for {
		select {
		case ev := <-events:
			collected = append(collected, ev)
			if ev.Type == EventToolResult && ev.CallID == callID {
				return collected
			}
		case <-deadline:
			t.Fatalf("timed out waiting for tool result %s; events=%+v", callID, collected)
			return nil
		}
	}
}

func eventIndex(events []Event, match func(Event) bool) int {
	for i, ev := range events {
		if match(ev) {
			return i
		}
	}
	return -1
}

func TestToolBridgeEmitsActionBeforeResult(t *testing.T) {
	adapter := &fakeLiveSession{}
	bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tools.ClickTool{}, adapter, nil, nil)
	args := json.RawMessage(`{"target":{"point":{"x":500,"y":250}},"button":"right","count":2}`)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_1", Name: "click", Arguments: args}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	collected := collectBridgeEventsUntilResult(t, events, "call_1")
	actionIndex := eventIndex(collected, func(ev Event) bool { return ev.Type == EventAction })
	resultIndex := eventIndex(collected, func(ev Event) bool { return ev.Type == EventToolResult })
	if actionIndex < 0 {
		t.Fatalf("missing action event: %+v", collected)
	}
	if resultIndex < 0 || actionIndex >= resultIndex {
		t.Fatalf("action event must precede tool_result: action=%d result=%d", actionIndex, resultIndex)
	}
	actionEvent := collected[actionIndex]
	if actionEvent.CallID != "call_1" || actionEvent.Name != "click" || len(actionEvent.Input) == 0 {
		t.Fatalf("unexpected action event envelope: %+v", actionEvent)
	}
	report := actionEvent.Action
	if report == nil {
		t.Fatal("action event missing action report")
	}
	if report.Name != "click" || report.WindowID != "mock-win" || report.WindowRect == nil {
		t.Fatalf("unexpected action report window fields: %+v", report)
	}
	if report.Target == nil || report.Target.X != 500 || report.Target.Y != 250 {
		t.Fatalf("unexpected action target: %+v", report.Target)
	}
	if report.Button != "right" || report.Count != 2 || report.DurationMs != tools.PointerGlideDurationMs {
		t.Fatalf("unexpected click action report: %+v", report)
	}
	resultEvent := collected[resultIndex]
	if resultEvent.OK == nil || !*resultEvent.OK {
		t.Fatalf("unexpected click result: %+v", resultEvent)
	}
}

func TestToolBridgeActionWaitsForApproval(t *testing.T) {
	args := json.RawMessage(`{"target":{"point":{"x":400,"y":300}}}`)

	deniedAdapter := &fakeLiveSession{}
	deniedBridge, deniedEvents, _ := newBridgeTest(t, policy.ModeReview, &fakeApprover{allow: false}, tools.ClickTool{}, deniedAdapter, nil, nil)
	if err := deniedBridge.Enqueue(Event{Type: EventToolCall, CallID: "call_deny", Name: "click", Arguments: args}); err != nil {
		t.Fatalf("Enqueue denied: %v", err)
	}
	denied := collectBridgeEventsUntilResult(t, deniedEvents, "call_deny")
	if eventIndex(denied, func(ev Event) bool { return ev.Type == EventApprovalRequest }) < 0 {
		t.Fatalf("missing approval_request: %+v", denied)
	}
	if eventIndex(denied, func(ev Event) bool { return ev.Type == EventAction }) >= 0 {
		t.Fatalf("denied action must not emit an action event: %+v", denied)
	}
	if i := eventIndex(denied, func(ev Event) bool { return ev.Type == EventApprovalResolved }); i < 0 ||
		denied[i].Allowed == nil || *denied[i].Allowed || denied[i].RequestID == "" || denied[i].CallID != "call_deny" {
		t.Fatalf("missing or wrong denied approval_resolved: %+v", denied)
	}
	deniedResult := denied[len(denied)-1]
	if deniedResult.OK == nil || *deniedResult.OK || !strings.Contains(deniedResult.Error, "approval denied") {
		t.Fatalf("unexpected denied result: %+v", deniedResult)
	}

	allowedAdapter := &fakeLiveSession{}
	allowedBridge, allowedEvents, _ := newBridgeTest(t, policy.ModeReview, &fakeApprover{allow: true}, tools.ClickTool{}, allowedAdapter, nil, nil)
	if err := allowedBridge.Enqueue(Event{Type: EventToolCall, CallID: "call_allow", Name: "click", Arguments: args}); err != nil {
		t.Fatalf("Enqueue allowed: %v", err)
	}
	allowed := collectBridgeEventsUntilResult(t, allowedEvents, "call_allow")
	approvalIndex := eventIndex(allowed, func(ev Event) bool { return ev.Type == EventApprovalRequest })
	actionIndex := eventIndex(allowed, func(ev Event) bool { return ev.Type == EventAction })
	resultIndex := eventIndex(allowed, func(ev Event) bool { return ev.Type == EventToolResult })
	if approvalIndex < 0 || actionIndex < 0 || resultIndex < 0 {
		t.Fatalf("missing approval/action/result events: %+v", allowed)
	}
	if !(approvalIndex < actionIndex && actionIndex < resultIndex) {
		t.Fatalf("unexpected event order approval=%d action=%d result=%d", approvalIndex, actionIndex, resultIndex)
	}
	resolvedIndex := eventIndex(allowed, func(ev Event) bool { return ev.Type == EventApprovalResolved })
	if resolvedIndex < approvalIndex || resolvedIndex > actionIndex || allowed[resolvedIndex].Allowed == nil || !*allowed[resolvedIndex].Allowed {
		t.Fatalf("approval_resolved must record the grant between request and action: %+v", allowed)
	}
	if recorded := consoleEventFor(allowed[resolvedIndex]); recorded == nil || recorded.Type != "approval_resolved" || recorded.Allowed == nil || !*recorded.Allowed {
		t.Fatalf("approval_resolved is not journaled: %+v", recorded)
	}
}

func TestToolBridgeStaleRejectionEmitsNoAction(t *testing.T) {
	adapter := &fakeLiveSession{}
	bridge, events, state := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tools.ClickTool{}, adapter, nil, nil)
	oldWindow := desktop.WindowInfo{ID: "mock-win", Rect: desktop.Rect{X: 0, Y: 0, Width: 100, Height: 100}}
	oldFrame := desktop.Frame{ID: "f_old", WindowID: "mock-win", Width: 100, Height: 100}
	state.RecordObservation(&oldWindow, &oldFrame, nil, nil)
	if snapshot := state.Snapshot(); snapshot != nil {
		state.MarkSent(*snapshot)
	}
	args := json.RawMessage(`{"target":{"point":{"x":500,"y":250}}}`)
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_stale", Name: "click", Arguments: args}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	collected := collectBridgeEventsUntilResult(t, events, "call_stale")
	if eventIndex(collected, func(ev Event) bool { return ev.Type == EventAction }) >= 0 {
		t.Fatalf("stale action must not emit an action event: %+v", collected)
	}
	result := collected[len(collected)-1]
	if result.OK == nil || *result.OK || !strings.Contains(result.Error, "stale observation") {
		t.Fatalf("unexpected stale result: %+v", result)
	}
}

func TestToolBridgePressAndDragEmitActionReports(t *testing.T) {
	t.Run("press", func(t *testing.T) {
		adapter := &fakeLiveSession{}
		bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tools.PressTool{}, adapter, nil, nil)
		if err := bridge.Enqueue(Event{
			Type:      EventToolCall,
			CallID:    "call_press",
			Name:      "press",
			Arguments: json.RawMessage(`{"keys":["ctrl","c"]}`),
		}); err != nil {
			t.Fatalf("Enqueue: %v", err)
		}
		collected := collectBridgeEventsUntilResult(t, events, "call_press")
		actionIndex := eventIndex(collected, func(ev Event) bool { return ev.Type == EventAction })
		if actionIndex < 0 || collected[actionIndex].Action == nil {
			t.Fatalf("missing press action event: %+v", collected)
		}
		report := collected[actionIndex].Action
		if len(report.Keys) != 2 || report.Keys[0] != "ctrl" || report.Keys[1] != "c" {
			t.Fatalf("unexpected press report: %+v", report)
		}
	})

	t.Run("drag", func(t *testing.T) {
		adapter := &fakeLiveSession{}
		bridge, events, _ := newBridgeTest(t, policy.ModeAuto, &fakeApprover{allow: true}, tools.DragTool{}, adapter, nil, nil)
		if err := bridge.Enqueue(Event{
			Type:      EventToolCall,
			CallID:    "call_drag",
			Name:      "drag",
			Arguments: json.RawMessage(`{"from":{"point":{"x":100,"y":100}},"to":{"point":{"x":900,"y":800}},"duration_ms":650}`),
		}); err != nil {
			t.Fatalf("Enqueue: %v", err)
		}
		collected := collectBridgeEventsUntilResult(t, events, "call_drag")
		actionIndex := eventIndex(collected, func(ev Event) bool { return ev.Type == EventAction })
		if actionIndex < 0 || collected[actionIndex].Action == nil {
			t.Fatalf("missing drag action event: %+v", collected)
		}
		report := collected[actionIndex].Action
		if report.Target == nil || report.To == nil || report.To.X != 900 || report.DurationMs != 650 || report.GlideMs != tools.PointerGlideDurationMs {
			t.Fatalf("unexpected drag report: %+v", report)
		}
	})
}

type fakeGrants struct {
	tool, app string
	lookups   []string
}

func (f *fakeGrants) Lookup(tool, app string) (approval.Grant, bool) {
	f.lookups = append(f.lookups, tool+"@"+app)
	if tool == f.tool && approval.NormalizeApp(app) == f.app {
		return approval.Grant{ID: "grant_1", Tool: tool, App: f.app}, true
	}
	return approval.Grant{}, false
}

func TestToolBridgeStandingGrantSkipsApproval(t *testing.T) {
	args := json.RawMessage(`{"target":{"point":{"x":400,"y":300}}}`)
	approver := &fakeApprover{allow: false}
	bridge, events, _ := newBridgeTest(t, policy.ModeReview, approver, tools.ClickTool{}, &fakeLiveSession{}, nil, nil)
	grants := &fakeGrants{tool: "click", app: "mock-app.exe"}
	bridge.deps.Grants = grants

	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_granted", Name: "click", Arguments: args}); err != nil {
		t.Fatal(err)
	}
	got := collectBridgeEventsUntilResult(t, events, "call_granted")
	if eventIndex(got, func(ev Event) bool { return ev.Type == EventApprovalRequest }) >= 0 {
		t.Fatalf("a granted action asked for approval: %+v", got)
	}
	i := eventIndex(got, func(ev Event) bool { return ev.Type == EventApprovalResolved })
	if i < 0 || got[i].GrantID != "grant_1" || got[i].Allowed == nil || !*got[i].Allowed {
		t.Fatalf("missing grant approval_resolved: %+v", got)
	}
	if res := got[len(got)-1]; res.OK == nil || !*res.OK {
		t.Fatalf("granted click did not run: %+v", res)
	}

	// Once only another tool is granted, a click asks again, offering the
	// grant. (The bridge reads grants on its own goroutine: change it before
	// enqueueing.)
	grants.tool = "scroll"
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_scroll", Name: "click", Arguments: json.RawMessage(`{"target":{"point":{"x":10,"y":10}}}`)}); err != nil {
		t.Fatal(err)
	}
	got = collectBridgeEventsUntilResult(t, events, "call_scroll")
	i = eventIndex(got, func(ev Event) bool { return ev.Type == EventApprovalRequest })
	if i < 0 || !got[i].Grantable || got[i].App == "" {
		t.Fatalf("ungranted action must ask with a grantable app: %+v", got)
	}
	if approver.request.App == "" || !approver.request.Grantable {
		t.Fatalf("approval request lacks its app: %+v", approver.request)
	}
}

func TestToolBridgeSensitiveActionIgnoresGrant(t *testing.T) {
	approver := &fakeApprover{allow: false}
	bridge, events, _ := newBridgeTest(t, policy.ModeReview, approver, tools.PressTool{}, &fakeLiveSession{}, nil, nil)
	bridge.deps.Grants = &fakeGrants{tool: "press", app: "mock-app.exe"}
	if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: "call_win", Name: "press", Arguments: json.RawMessage(`{"keys":["win"]}`)}); err != nil {
		t.Fatal(err)
	}
	got := collectBridgeEventsUntilResult(t, events, "call_win")
	i := eventIndex(got, func(ev Event) bool { return ev.Type == EventApprovalRequest })
	if i < 0 || got[i].Grantable {
		t.Fatalf("a sensitive action must ask and not be grantable: %+v", got)
	}
}
