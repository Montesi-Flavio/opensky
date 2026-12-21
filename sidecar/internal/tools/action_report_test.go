package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

type cursorMockBridge struct {
	*desktop.MockBridge
	x  int
	y  int
	ok bool
}

func (b *cursorMockBridge) CursorPosition(context.Context) (int, int, bool) {
	return b.x, b.y, b.ok
}

type reportCapture struct {
	bridge          *cursorMockBridge
	reports         []ActionReport
	actionsAtReport []int
}

func reportedEnv(t *testing.T) (ToolEnv, *reportCapture) {
	t.Helper()
	bridge := &cursorMockBridge{MockBridge: desktop.NewMockBridge(), x: 80, y: 90, ok: true}
	env := newTestEnv(t, bridge)
	capture := &reportCapture{bridge: bridge}
	env.ReportAction = func(report ActionReport) {
		capture.reports = append(capture.reports, report)
		capture.actionsAtReport = append(capture.actionsAtReport, len(bridge.Actions()))
	}
	result := (ObserveTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "observe",
		Input: json.RawMessage(`{}`),
	}, env)
	if !result.OK {
		t.Fatalf("initial observe failed: %s", result.Error)
	}
	return env, capture
}

func TestClickToolReportsActionBeforeExecute(t *testing.T) {
	env, capture := reportedEnv(t)
	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"point":{"x":500,"y":250}},"button":"right","count":2}`),
	}, env)
	if !result.OK {
		t.Fatalf("click failed: %s", result.Error)
	}
	if len(capture.reports) != 1 {
		t.Fatalf("reports = %d, want 1", len(capture.reports))
	}
	if capture.actionsAtReport[0] != 0 {
		t.Fatalf("action was executed before the report: actions=%d", capture.actionsAtReport[0])
	}
	if len(capture.bridge.Actions()) != 1 {
		t.Fatalf("actions = %d, want 1", len(capture.bridge.Actions()))
	}
	report := capture.reports[0]
	if report.WindowID != "mock-win" || report.WindowRect == nil || report.WindowRect.Width != 320 || report.WindowRect.Height != 180 {
		t.Fatalf("unexpected window report: %+v", report)
	}
	if report.Target == nil || report.Target.X != 500 || report.Target.Y != 250 {
		t.Fatalf("unexpected target report: %+v", report.Target)
	}
	if report.CursorStart == nil || report.CursorStart.X != 251 || report.CursorStart.Y != 503 {
		t.Fatalf("unexpected cursor start report: %+v", report.CursorStart)
	}
	if report.Button != "right" || report.Count != 2 || report.DurationMs != PointerGlideDurationMs {
		t.Fatalf("unexpected click report: %+v", report)
	}
	actions := capture.bridge.Actions()
	if actions[0].DurationMs != PointerGlideDurationMs || actions[0].Count != 2 || actions[0].Button != "right" {
		t.Fatalf("unexpected click action: %+v", actions[0])
	}
}

func TestScrollToolReportsBoundsCenterAndGlide(t *testing.T) {
	env, capture := reportedEnv(t)
	result := (ScrollTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "scroll",
		Input: json.RawMessage(`{"target":{"bounds":{"x":40,"y":20,"width":100,"height":60}},"direction":"up","amount":4}`),
	}, env)
	if !result.OK {
		t.Fatalf("scroll failed: %s", result.Error)
	}
	if len(capture.reports) != 1 || capture.actionsAtReport[0] != 0 {
		t.Fatalf("unexpected report ordering: %+v", capture.actionsAtReport)
	}
	report := capture.reports[0]
	if report.Target == nil || report.Target.X != 281 || report.Target.Y != 277 {
		t.Fatalf("unexpected scroll target: %+v", report.Target)
	}
	if report.Bounds == nil || report.Bounds.X != 40 || report.Bounds.Y != 20 || report.Bounds.Width != 100 || report.Bounds.Height != 60 {
		t.Fatalf("unexpected scroll bounds: %+v", report.Bounds)
	}
	if report.Direction != "up" || report.Amount != 4 || report.DurationMs != PointerGlideDurationMs {
		t.Fatalf("unexpected scroll report: %+v", report)
	}
	actions := capture.bridge.Actions()
	if len(actions) != 1 || actions[0].NormX != 281 || actions[0].NormY != 277 || actions[0].DurationMs != PointerGlideDurationMs {
		t.Fatalf("unexpected scroll action: %+v", actions)
	}
}

func TestDragToolReportsFromToAndDuration(t *testing.T) {
	env, capture := reportedEnv(t)
	result := (DragTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "drag",
		Input: json.RawMessage(`{"from":{"point":{"x":100,"y":100}},"to":{"point":{"x":900,"y":800}},"duration_ms":700}`),
	}, env)
	if !result.OK {
		t.Fatalf("drag failed: %s", result.Error)
	}
	if len(capture.reports) != 1 || capture.actionsAtReport[0] != 0 {
		t.Fatalf("unexpected report ordering: %+v", capture.actionsAtReport)
	}
	report := capture.reports[0]
	if report.Target == nil || report.Target.X != 100 || report.Target.Y != 100 {
		t.Fatalf("unexpected drag target: %+v", report.Target)
	}
	if report.To == nil || report.To.X != 900 || report.To.Y != 800 {
		t.Fatalf("unexpected drag destination: %+v", report.To)
	}
	if report.Button != "left" || report.DurationMs != 700 || report.GlideMs != PointerGlideDurationMs || report.WindowRect == nil {
		t.Fatalf("unexpected drag report: %+v", report)
	}
	if report.CursorStart == nil {
		t.Fatal("drag report should include cursor start when bridge supports it")
	}
	actions := capture.bridge.Actions()
	if len(actions) != 1 || actions[0].Type != "drag" || actions[0].DurationMs != 700 || actions[0].GlideMs != PointerGlideDurationMs {
		t.Fatalf("unexpected drag action: %+v", actions)
	}
}

func TestTypeAndPressToolsReportTextAndKeys(t *testing.T) {
	t.Run("type", func(t *testing.T) {
		env, capture := reportedEnv(t)
		result := (TypeTool{}).Execute(context.Background(), model.ToolCall{
			Name:  "type",
			Input: json.RawMessage(`{"text":"héllo"}`),
		}, env)
		if !result.OK {
			t.Fatalf("type failed: %s", result.Error)
		}
		if len(capture.reports) != 1 || capture.actionsAtReport[0] != 0 {
			t.Fatalf("unexpected report ordering: %+v", capture.actionsAtReport)
		}
		report := capture.reports[0]
		if report.Text != "héllo" || report.Target != nil || report.WindowRect == nil || report.CursorStart == nil {
			t.Fatalf("unexpected type report: %+v", report)
		}
	})

	t.Run("press", func(t *testing.T) {
		env, capture := reportedEnv(t)
		result := (PressTool{}).Execute(context.Background(), model.ToolCall{
			Name:  "press",
			Input: json.RawMessage(`{"keys":[" CTRL "," C "]}`),
		}, env)
		if !result.OK {
			t.Fatalf("press failed: %s", result.Error)
		}
		if len(capture.reports) != 1 || capture.actionsAtReport[0] != 0 {
			t.Fatalf("unexpected report ordering: %+v", capture.actionsAtReport)
		}
		report := capture.reports[0]
		if len(report.Keys) != 2 || report.Keys[0] != "ctrl" || report.Keys[1] != "c" {
			t.Fatalf("unexpected press report keys: %+v", report.Keys)
		}
		if report.WindowRect == nil || report.CursorStart == nil {
			t.Fatalf("unexpected press report: %+v", report)
		}
	})
}

func TestActionReportSkippedWhenObservationValidationFails(t *testing.T) {
	bridge := &cursorMockBridge{MockBridge: desktop.NewMockBridge(), x: 80, y: 90, ok: true}
	env := newTestEnv(t, bridge)
	var reports []ActionReport
	env.ReportAction = func(report ActionReport) {
		reports = append(reports, report)
	}
	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"point":{"x":500,"y":250}}}`),
	}, env)
	if result.OK {
		t.Fatalf("click without observation should fail: %+v", result)
	}
	if len(reports) != 0 {
		t.Fatalf("rejected action must not report: %+v", reports)
	}
	if len(bridge.Actions()) != 0 {
		t.Fatalf("rejected action must not execute: %+v", bridge.Actions())
	}
}

func TestCursorPositionOmittedWhenBridgeDoesNotLocate(t *testing.T) {
	env, bridge := observedEnv(t)
	var reports []ActionReport
	env.ReportAction = func(report ActionReport) {
		reports = append(reports, report)
	}
	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"point":{"x":500,"y":250}}}`),
	}, env)
	if !result.OK {
		t.Fatalf("click failed: %s", result.Error)
	}
	if len(reports) != 1 {
		t.Fatalf("reports = %d, want 1", len(reports))
	}
	if reports[0].CursorStart != nil {
		t.Fatalf("expected no cursor start without CursorLocator: %+v", reports[0].CursorStart)
	}
	if len(bridge.Actions()) != 1 {
		t.Fatalf("actions = %d, want 1", len(bridge.Actions()))
	}
}

type takeoverBridge struct {
	*desktop.MockBridge
}

func (b *takeoverBridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.ActionResult{}, err
	}
	return desktop.ActionResult{}, fmt.Errorf("%w: pointer moved", desktop.ErrUserTakeover)
}

func TestActionToolsMapUserTakeoverToCancelled(t *testing.T) {
	tests := []struct {
		name  string
		tool  Tool
		input string
	}{
		{"click", ClickTool{}, `{"target":{"point":{"x":500,"y":250}}}`},
		{"scroll", ScrollTool{}, `{"target":{"point":{"x":500,"y":500}},"direction":"down"}`},
		{"drag", DragTool{}, `{"from":{"point":{"x":100,"y":100}},"to":{"point":{"x":900,"y":800}}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bridge := &takeoverBridge{MockBridge: desktop.NewMockBridge()}
			env := newTestEnv(t, bridge)
			if result := (ObserveTool{}).Execute(context.Background(), model.ToolCall{
				Name:  "observe",
				Input: json.RawMessage(`{}`),
			}, env); !result.OK {
				t.Fatalf("observe failed: %s", result.Error)
			}
			result := tc.tool.Execute(context.Background(), model.ToolCall{
				Name:  tc.name,
				Input: json.RawMessage(tc.input),
			}, env)
			if result.OK || result.Status != StatusCancelled {
				t.Fatalf("takeover result = %+v, want cancelled", result)
			}
			if !strings.Contains(result.Error, "user took over input") ||
				!strings.Contains(result.Error, "wait for the user's next instruction") {
				t.Fatalf("unexpected takeover error: %q", result.Error)
			}
			if result.Frame != nil || result.Snapshot != nil {
				t.Fatalf("cancelled takeover must not observe after action: %+v", result)
			}
		})
	}
}
