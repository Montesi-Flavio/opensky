package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestPlanTool(t *testing.T) {
	env := newTestEnv(t, nil)
	result := (PlanTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "plan",
		Input: json.RawMessage(`{"items":["open app"," click button ","verify result"]}`),
	}, env)
	if !result.OK {
		t.Fatalf("plan failed: %s", result.Error)
	}
	if result.Text != "Plan updated (3 items)." {
		t.Fatalf("unexpected text: %q", result.Text)
	}
	if len(result.PlanItems) != 3 || result.PlanItems[0] != "open app" || result.PlanItems[1] != "click button" {
		t.Fatalf("unexpected plan items: %+v", result.PlanItems)
	}
	if got := env.State.Plan(); len(got) != 3 || got[2] != "verify result" {
		t.Fatalf("state plan = %+v", got)
	}

	longItem := strings.Repeat("x", 250)
	result = (PlanTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "plan",
		Input: json.RawMessage(`{"items":["` + longItem + `"]}`),
	}, env)
	if !result.OK || len([]rune(result.PlanItems[0])) != maxPlanItemLen {
		t.Fatalf("plan item was not truncated: ok=%v len=%d", result.OK, len([]rune(result.PlanItems[0])))
	}

	badInputs := []string{
		`{}`,
		`{"items":[]}`,
		`{"items":["ok","  "]}`,
		`{"items":["1","2","3","4","5","6","7","8","9","10","11","12","13"]}`,
		`not-json`,
	}
	for _, input := range badInputs {
		res := (PlanTool{}).Execute(context.Background(), model.ToolCall{Name: "plan", Input: json.RawMessage(input)}, env)
		if res.OK || res.Error == "" {
			t.Errorf("input %s: expected validation error, got %+v", input, res)
		}
	}
}

func TestMarkTool(t *testing.T) {
	env, _ := observedEnv(t)
	result := (MarkTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "mark",
		Input: json.RawMessage(`{"x":500,"y":250,"label":" target "}`),
	}, env)
	if !result.OK {
		t.Fatalf("mark failed: %s", result.Error)
	}
	if result.Mark == nil || result.Mark.FrameID != "f_1" || result.Mark.X != 500 || result.Mark.Y != 250 || result.Mark.Label != "target" {
		t.Fatalf("unexpected mark: %+v", result.Mark)
	}
	if result.Text != "Marked (500, 250): target." {
		t.Fatalf("unexpected mark text: %q", result.Text)
	}

	badInputs := []string{
		`{}`,
		`{"x":1001,"y":100}`,
		`{"x":100,"y":-1}`,
		`{"x":100,"y":100,"label":"` + strings.Repeat("a", 81) + `"}`,
	}
	for _, input := range badInputs {
		res := (MarkTool{}).Execute(context.Background(), model.ToolCall{Name: "mark", Input: json.RawMessage(input)}, env)
		if res.OK || res.Error == "" {
			t.Errorf("input %s: expected error, got %+v", input, res)
		}
	}
}

func TestDragTool(t *testing.T) {
	env, bridge := observedEnv(t)
	result := (DragTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "drag",
		Input: json.RawMessage(`{"from_x":100,"from_y":200,"to_x":500,"to_y":600}`),
	}, env)
	if !result.OK {
		t.Fatalf("drag failed: %s", result.Error)
	}
	if result.Frame == nil || result.Frame.ID != "f_2" {
		t.Fatalf("unexpected frame: %+v", result.Frame)
	}
	actions := bridge.Actions()
	if len(actions) != 1 {
		t.Fatalf("got %d actions, want 1", len(actions))
	}
	action := actions[0]
	if action.Type != "drag" || action.NormX != 100 || action.NormY != 200 || action.ToNormX != 500 || action.ToNormY != 600 ||
		action.Button != "left" || action.DurationMs != 400 || action.WindowID != "mock-win" {
		t.Fatalf("unexpected drag action: %+v", action)
	}

	env2, bridge2 := observedEnv(t)
	result = (DragTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "drag",
		Input: json.RawMessage(`{"from_x":0,"from_y":0,"to_x":1000,"to_y":1000,"button":"right","duration_ms":500}`),
	}, env2)
	if !result.OK || len(bridge2.Actions()) != 1 {
		t.Fatalf("custom drag failed: %+v", result)
	}
	if action := bridge2.Actions()[0]; action.Button != "right" || action.DurationMs != 500 {
		t.Fatalf("unexpected custom drag action: %+v", action)
	}

	env3, bridge3 := observedEnv(t)
	badInputs := []string{
		`{"from_x":100,"from_y":100}`,
		`{"from_x":-1,"from_y":100,"to_x":500,"to_y":500}`,
		`{"from_x":0,"from_y":0,"to_x":1001,"to_y":500}`,
		`{"from_x":0,"from_y":0,"to_x":100,"to_y":100,"button":"side"}`,
		`{"from_x":0,"from_y":0,"to_x":100,"to_y":100,"duration_ms":20}`,
		`{"from_x":0,"from_y":0,"to_x":100,"to_y":100,"duration_ms":6000}`,
	}
	for _, input := range badInputs {
		res := (DragTool{}).Execute(context.Background(), model.ToolCall{Name: "drag", Input: json.RawMessage(input)}, env3)
		if res.OK || res.Error == "" {
			t.Errorf("input %s: expected error, got %+v", input, res)
		}
	}
	if len(bridge3.Actions()) != 0 {
		t.Fatalf("invalid drags executed actions: %+v", bridge3.Actions())
	}
}

func TestObserveRegionTool(t *testing.T) {
	env := newTestEnv(t, nil)
	result := (ObserveRegionTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "observe_region",
		Input: json.RawMessage(`{"x":0,"y":0,"width":500,"height":500}`),
	}, env)
	if !result.OK {
		t.Fatalf("observe_region failed: %s", result.Error)
	}
	if result.Frame == nil || result.Frame.ID != "f_1" || result.Frame.Width != 160 || result.Frame.Height != 90 {
		t.Fatalf("unexpected crop frame: %+v", result.Frame)
	}
	if _, err := os.Stat(result.Frame.Path); err != nil {
		t.Fatalf("crop frame file missing: %v", err)
	}
	if !strings.Contains(result.Text, "Cropped inspection frame f_1") || !strings.Contains(result.Text, "Action coordinates remain normalized") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
	window, frame := env.State.Observation()
	if window != nil || frame != nil {
		t.Fatalf("observe_region should not update RunState: window=%+v frame=%+v", window, frame)
	}

	for _, input := range []string{
		`{"x":0,"y":0,"width":0,"height":100}`,
		`{"x":600,"y":0,"width":500,"height":100}`,
		`{"x":0,"y":0,"width":100}`,
		`not-json`,
	} {
		res := (ObserveRegionTool{}).Execute(context.Background(), model.ToolCall{Name: "observe_region", Input: json.RawMessage(input)}, env)
		if res.OK || res.Error == "" {
			t.Errorf("input %s: expected error, got %+v", input, res)
		}
	}
}

func TestOpenURLAndOpenAppTools(t *testing.T) {
	t.Run("open_url", func(t *testing.T) {
		env, bridge := observedEnv(t)
		result := (OpenURLTool{}).Execute(context.Background(), model.ToolCall{
			Name:  "open_url",
			Input: json.RawMessage(`{"url":"https://example.com/path"}`),
		}, env)
		if !result.OK {
			t.Fatalf("open_url failed: %s", result.Error)
		}
		actions := bridge.Actions()
		if len(actions) != 1 || actions[0].Type != "open_url" || actions[0].Text != "https://example.com/path" {
			t.Fatalf("unexpected open_url action: %+v", actions)
		}
		for _, input := range []string{
			`{}`,
			`{"url":""}`,
			`{"url":"ftp://example.com"}`,
			`{"url":"file:///c:/secret"}`,
			`{"url":"javascript:alert(1)"}`,
			`{"url":"https://"}`,
		} {
			res := (OpenURLTool{}).Execute(context.Background(), model.ToolCall{Name: "open_url", Input: json.RawMessage(input)}, env)
			if res.OK || res.Error == "" {
				t.Errorf("input %s: expected error, got %+v", input, res)
			}
		}
		if len(bridge.Actions()) != 1 {
			t.Fatalf("invalid URLs executed actions: %+v", bridge.Actions())
		}
	})

	t.Run("open_app", func(t *testing.T) {
		env, bridge := observedEnv(t)
		exeName := "demo"
		mode := os.FileMode(0o755)
		if runtime.GOOS == "windows" {
			exeName = "demo.exe"
			mode = 0o644
		}
		exePath := filepath.Join(t.TempDir(), exeName)
		if err := os.WriteFile(exePath, []byte("MZ"), mode); err != nil {
			t.Fatalf("write demo exe: %v", err)
		}
		input, _ := json.Marshal(map[string]any{"path": exePath, "args": []string{"--foo", "bar baz"}})
		result := (OpenAppTool{}).Execute(context.Background(), model.ToolCall{Name: "open_app", Input: input}, env)
		if !result.OK {
			t.Fatalf("open_app failed: %s", result.Error)
		}
		actions := bridge.Actions()
		if len(actions) != 1 || actions[0].Type != "open_app" || actions[0].Text != exePath {
			t.Fatalf("unexpected open_app action: %+v", actions)
		}
		if len(actions[0].Args) != 2 || actions[0].Args[1] != "bar baz" {
			t.Fatalf("unexpected open_app args: %+v", actions[0].Args)
		}

		txtPath := filepath.Join(t.TempDir(), "notepad.txt")
		_ = os.WriteFile(txtPath, []byte("x"), 0o644)
		dirExePath := filepath.Join(t.TempDir(), "folder.exe")
		_ = os.Mkdir(dirExePath, 0o755)
		badInputs := []string{
			`{}`,
			`{"path":"relative.exe"}`,
			`{"path":"` + strings.ReplaceAll(txtPath, `\`, `\\`) + `"}`,
			`{"path":"` + strings.ReplaceAll(filepath.Join(t.TempDir(), "missing.exe"), `\`, `\\`) + `"}`,
			`{"path":"` + strings.ReplaceAll(dirExePath, `\`, `\\`) + `"}`,
		}
		for _, bad := range badInputs {
			res := (OpenAppTool{}).Execute(context.Background(), model.ToolCall{Name: "open_app", Input: json.RawMessage(bad)}, env)
			if res.OK || res.Error == "" {
				t.Errorf("input %s: expected error, got %+v", bad, res)
			}
		}
		if len(bridge.Actions()) != 1 {
			t.Fatalf("invalid open_app executed actions: %+v", bridge.Actions())
		}
	})
}
