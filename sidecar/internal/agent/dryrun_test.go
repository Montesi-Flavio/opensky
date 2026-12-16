package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func TestLoopDryRunPreviewPlansWithoutExecuting(t *testing.T) {
	modelUnderTest := &actionFlowModel{}
	bridge := desktop.NewMockBridge()
	loop := newTestLoop(t, modelUnderTest, bridge, nil, 8)

	result, events := runCollect(loop, context.Background(), Task{ID: "preview_1", Text: "click it", DryRun: true})
	if result.FinishReason != FinishDone || result.Iterations != 3 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if !result.DryRun || result.PlannedCount != 1 {
		t.Fatalf("result dry-run fields: %+v", result)
	}
	if result.Summary != "Planned 1 step. Nothing was clicked or typed." {
		t.Fatalf("unexpected summary: %q", result.Summary)
	}
	if actions := bridge.Actions(); len(actions) != 0 {
		t.Fatalf("dry run executed %d actions: %+v", len(actions), actions)
	}

	var plannedCall, plannedResult, runEnd *Event
	approvalCount := 0
	for i := range events {
		ev := &events[i]
		if ev.Type == EventApprovalRequest || ev.Type == EventApprovalResolved {
			approvalCount++
		}
		if !ev.DryRun {
			t.Errorf("event %s missing dryRun marker", ev.Type)
		}
		if ev.Type == EventToolCall && ev.Planned {
			plannedCall = ev
		}
		if ev.Type == EventToolResult && ev.Planned {
			plannedResult = ev
		}
		if ev.Type == EventRunEnd {
			runEnd = ev
		}
	}
	if approvalCount != 0 {
		t.Fatalf("dry run emitted %d approval events", approvalCount)
	}
	if plannedCall == nil || plannedCall.Name != "click" || !strings.Contains(string(plannedCall.Input), `"x":500`) {
		t.Fatalf("missing planned click tool_call: %+v", plannedCall)
	}
	if plannedResult == nil || plannedResult.OK == nil || !*plannedResult.OK || !strings.Contains(plannedResult.Text, "Dry run: would click") {
		t.Fatalf("unexpected planned click tool_result: %+v", plannedResult)
	}
	if runEnd == nil || !runEnd.DryRun || runEnd.PlannedCount != 1 || runEnd.Summary != result.Summary {
		t.Fatalf("unexpected run_end: %+v", runEnd)
	}
}
