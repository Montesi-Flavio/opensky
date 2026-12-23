package live

import (
	"fmt"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

func TestTaskStateRenderIsCompactAndBounded(t *testing.T) {
	state := NewTaskState()
	state.RecordUserText("打开谷歌地图并搜索帝国大厦")
	for i := 0; i < 30; i++ {
		state.RecordToolResult("click", tools.ToolResult{
			OK:     true,
			Status: tools.StatusExecuted,
			Text:   fmt.Sprintf("clicked button %d with a long explanation that should be truncated", i),
		})
	}
	state.RecordToolResult("type", tools.ToolResult{
		OK:    false,
		Error: "stale_target: element no longer present",
	})
	state.RecordToolResult("plan", tools.ToolResult{
		OK:        true,
		Status:    tools.StatusExecuted,
		PlanItems: []string{"open maps", "search Empire State"},
	})
	state.AddNote("search box is at the top left")

	out := state.Render()
	if !strings.Contains(out, "Goal: 打开谷歌地图并搜索帝国大厦") {
		t.Fatalf("goal missing from snapshot:\n%s", out)
	}
	if !strings.Contains(out, "Step: 32/16") {
		t.Fatalf("step summary missing:\n%s", out)
	}
	if !strings.Contains(out, "Plan: open maps | search Empire State") {
		t.Fatalf("plan missing:\n%s", out)
	}
	if !strings.Contains(out, "earlier summarized") {
		t.Fatalf("earlier steps should be summarized, not replayed:\n%s", out)
	}
	if !strings.Contains(out, "stale_target") {
		t.Fatalf("recent failure missing:\n%s", out)
	}
	if len([]rune(out)) > taskStateMaxRenderLen+1 {
		t.Fatalf("snapshot exceeds bound: %d runes", len([]rune(out)))
	}
	if strings.Count(out, "\n- ") > taskStateMaxCompleted {
		t.Fatalf("too many recent actions retained:\n%s", out)
	}

	state.Reset("新任务")
	reset := state.Render()
	if !strings.Contains(reset, "Goal: 新任务") || strings.Contains(reset, "stale_target") || strings.Contains(reset, "Recent actions:") {
		t.Fatalf("unexpected reset snapshot:\n%s", reset)
	}
}

func TestEncodeToolResultJSONIsCompact(t *testing.T) {
	changed := true
	elements := make([]tools.ElementInfo, 0, 24)
	for i := 0; i < 24; i++ {
		elements = append(elements, tools.ElementInfo{
			ID:          fmt.Sprintf("e%d", i+1),
			Role:        "button",
			Name:        strings.Repeat("长", 80),
			Description: strings.Repeat("x", 200),
			Value:       strings.Repeat("v", 100),
			Enabled:     true,
			X:           100,
			Y:           200,
		})
	}
	window := desktop.WindowInfo{ID: "win_1", Title: "Google Maps", ProcessID: 42, ProcessName: "chrome", Rect: desktop.Rect{X: 0, Y: 0, Width: 1280, Height: 720}}
	result := tools.ToolResult{
		Status:        tools.StatusVerified,
		OK:            true,
		Text:          "clicked e1. Visible screen change detected.",
		Changed:       &changed,
		ChangeRatio:   0.42,
		ElapsedMs:     1234,
		Window:        &window,
		Elements:      elements,
		ObservationID: "obs_1",
		Verdict: &verify.Verdict{
			Kind:       verify.VerdictConfirmed,
			Source:     "os",
			Reason:     strings.Repeat("reason ", 80),
			Confidence: 0.99,
			ElapsedMs:  55,
		},
	}
	encoded := encodeToolResultJSON(result, "Goal: test\nStep: 1/16")
	if len(encoded) > 6144 {
		t.Fatalf("encoded tool result too large: %d bytes\n%s", len(encoded), encoded)
	}
	for _, unwanted := range []string{"processId", "processName", "elapsed_ms", "confidence", "change_ratio", "expected_effect", "source", "description", `"value"`} {
		if strings.Contains(encoded, unwanted) {
			t.Fatalf("encoded tool result retained %q: %s", unwanted, encoded)
		}
	}
	if !strings.Contains(encoded, `"kind":"confirmed"`) {
		t.Fatalf("compact verdict missing: %s", encoded)
	}
	if !strings.Contains(encoded, `"progress":"Goal: test`) {
		t.Fatalf("progress missing: %s", encoded)
	}

	unchanged := false
	result.Changed = &unchanged
	encoded = encodeToolResultJSON(result, "")
	if strings.Contains(encoded, `"elements"`) {
		t.Fatalf("no-change result should omit elements: %s", encoded)
	}
}

func TestTaskStateStepLimit(t *testing.T) {
	state := NewTaskState()
	for i := 0; i < taskStateDefaultSteps-1; i++ {
		state.RecordToolResult("click", tools.ToolResult{OK: true})
	}
	if state.StepLimitReached() {
		t.Fatal("step limit reached too early")
	}
	state.RecordToolResult("click", tools.ToolResult{OK: true})
	if !state.StepLimitReached() {
		t.Fatal("step limit not reached")
	}
	state.Reset("next")
	if state.StepLimitReached() {
		t.Fatal("reset should clear step count")
	}
}
