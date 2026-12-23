package tools

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"sync"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestObserveReturnsElementsAndElementTargetClicks(t *testing.T) {
	env, bridge := observedEnv(t)
	observed := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !observed.OK {
		t.Fatalf("observe failed: %s", observed.Error)
	}
	if len(observed.Elements) < 3 || observed.Elements[0].ID != "e1" {
		t.Fatalf("unexpected elements: %+v", observed.Elements)
	}
	if !strings.Contains(observed.Text, "Accessibility table") {
		t.Fatalf("observe text did not mention elements: %q", observed.Text)
	}
	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"element_id":"e2"}}`),
	}, env)
	if !result.OK {
		t.Fatalf("element click failed: %s", result.Error)
	}
	if result.Target == nil || result.Target.Source != "element" || !strings.Contains(result.Target.Label, "Save") {
		t.Fatalf("unexpected target outcome: %+v", result.Target)
	}
	actions := bridge.Actions()
	if len(actions) != 1 || actions[0].Type != "click" {
		t.Fatalf("unexpected actions: %+v", actions)
	}
	if result.TargetROI == nil {
		t.Fatal("element target should carry a target ROI")
	}
}

type changingElementBridge struct {
	*desktop.MockBridge
	mu    sync.Mutex
	calls int
}

func (b *changingElementBridge) ListElements(ctx context.Context, window desktop.WindowInfo, limit int) ([]desktop.Element, error) {
	b.mu.Lock()
	calls := b.calls
	b.calls++
	b.mu.Unlock()
	if calls == 0 {
		return b.MockBridge.ListElements(ctx, window, limit)
	}
	return []desktop.Element{{Role: "button", Name: "Other", Rect: desktop.Rect{X: 1, Y: 1, Width: 10, Height: 10}, Enabled: true}}, nil
}

func TestStaleElementTargetRejected(t *testing.T) {
	base := desktop.NewMockBridge()
	env := newTestEnv(t, &changingElementBridge{MockBridge: base})
	if res := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env); !res.OK {
		t.Fatalf("observe failed: %s", res.Error)
	}
	res := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"element_id":"e2"}}`),
	}, env)
	if res.OK || res.Status != StatusRejected || !strings.Contains(res.Error, "stale_target") {
		t.Fatalf("expected stale element rejection, got %+v", res)
	}
	if len(base.Actions()) != 0 {
		t.Fatalf("stale element executed: %+v", base.Actions())
	}
}

type changingTargetImageBridge struct {
	*desktop.MockBridge
	mu    sync.Mutex
	calls int
}

func (b *changingTargetImageBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	res, err := b.MockBridge.Capture(ctx, req)
	if err != nil {
		return res, err
	}
	b.mu.Lock()
	calls := b.calls
	b.calls++
	b.mu.Unlock()
	if calls == 0 || res.Image == nil {
		return res, nil
	}
	bounds := res.Image.Bounds()
	img := image.NewRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 250, G: 20, B: 20, A: 255})
		}
	}
	res.Image = img
	return res, nil
}

func TestTargetPointAreaChangeRejected(t *testing.T) {
	env := newTestEnv(t, &changingTargetImageBridge{MockBridge: desktop.NewMockBridge()})
	if res := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env); !res.OK {
		t.Fatalf("observe failed: %s", res.Error)
	}
	res := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"point":{"x":500,"y":500}}}`),
	}, env)
	if res.OK || !strings.Contains(res.Error, "stale_target") {
		t.Fatalf("expected target-local stale rejection, got %+v", res)
	}
}

func TestObserveRegionFrameIDMapsToFullWindow(t *testing.T) {
	env, bridge := observedEnv(t)
	crop := (ObserveRegionTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "observe_region",
		Input: json.RawMessage(`{"x":0,"y":0,"width":500,"height":500}`),
	}, env)
	if !crop.OK || crop.Frame == nil || crop.Frame.Crop == nil {
		t.Fatalf("observe_region failed: %+v", crop)
	}
	if c := *crop.Frame.Crop; c.X != 0 || c.Y != 0 || c.Width != 500 || c.Height != 500 {
		t.Fatalf("unexpected crop metadata: %+v", c)
	}
	res := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"frame_id":"` + crop.Frame.ID + `","point":{"x":500,"y":500}}}`),
	}, env)
	if !res.OK {
		t.Fatalf("crop target click failed: %s", res.Error)
	}
	actions := bridge.Actions()
	if len(actions) != 1 || actions[0].NormX != 250 || actions[0].NormY != 250 {
		t.Fatalf("crop point was not mapped to full window: %+v", actions)
	}
}

func TestOpenAppByNameAndWindowsTools(t *testing.T) {
	// Without shortcut folders (macOS, Linux) the bridge resolves the name.
	old := installedAppRootsFunc
	installedAppRootsFunc = func() []string { return nil }
	defer func() { installedAppRootsFunc = old }()
	env, bridge := observedEnv(t)
	res := (OpenAppTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "open_app",
		Input: json.RawMessage(`{"name":"Safari"}`),
	}, env)
	if !res.OK {
		t.Fatalf("open_app name failed: %s", res.Error)
	}
	actions := bridge.Actions()
	if len(actions) != 1 || actions[0].Type != "open_app" || !actions[0].NameLookup || actions[0].Text != "Safari" {
		t.Fatalf("unexpected open_app action: %+v", actions)
	}
	if bad := (OpenAppTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "open_app",
		Input: json.RawMessage(`{"name":"../evil"}`),
	}, env); bad.OK {
		t.Fatal("path-like app name should be rejected")
	}

	list := (ListWindowsTool{}).Execute(context.Background(), model.ToolCall{Name: "list_windows", Input: json.RawMessage(`{}`)}, env)
	if !list.OK || len(list.Windows) != 1 || list.Windows[0].ID != "mock-win" {
		t.Fatalf("list_windows failed: %+v", list)
	}
	focus := (FocusWindowTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "focus_window",
		Input: json.RawMessage(`{"window_id":"mock-win"}`),
	}, env)
	if !focus.OK || focus.Frame == nil {
		t.Fatalf("focus_window failed: %+v", focus)
	}
}

// A click on the field that has the focus could close the dialog it is in.
func TestFocusedElementIsNotClicked(t *testing.T) {
	env, bridge := observedEnv(t)
	window, _ := bridge.ActiveWindow(context.Background())
	for _, focused := range []bool{true, false} {
		before := len(bridge.Actions())
		err := focusResolvedTarget(context.Background(), env, ResolvedTarget{NormX: 5, NormY: 5, Element: &desktop.Element{Role: "textfield", Focused: focused}}, window)
		if clicks := len(bridge.Actions()) - before; err != nil || (clicks == 0) != focused {
			t.Errorf("focused %v: %d clicks, %v", focused, clicks, err)
		}
	}
}

// "Focus the message list" opened the mail in the middle of it.
func TestClickOnAWholeListIsRefused(t *testing.T) {
	list := desktop.Element{Role: "tree", Name: "Messages", Rect: desktop.Rect{X: 100, Y: 20, Width: 100, Height: 150}}
	inner := desktop.Element{Role: "table", Name: "Messages", Rect: desktop.Rect{X: 100, Y: 22, Width: 100, Height: 146}}
	row := func(y int) desktop.Element {
		return desktop.Element{Role: "treeitem", Name: "Mail", Rect: desktop.Rect{X: 100, Y: y, Width: 100, Height: 30}}
	}
	for name, tc := range map[string]struct {
		elements []desktop.Element
		id       string
		ok       bool
	}{
		"list":                  {[]desktop.Element{list, inner, row(50), row(80)}, "e1", false},
		"list inside a list":    {[]desktop.Element{list, inner, row(50), row(80)}, "e2", false},
		"item":                  {[]desktop.Element{list, inner, row(50), row(80)}, "e4", true},
		"nothing in the middle": {[]desktop.Element{list, row(30)}, "e1", true},
	} {
		bridge := &staticElementBridge{MockBridge: desktop.NewMockBridge(), elements: tc.elements}
		env := newTestEnv(t, bridge)
		if seen := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env); !seen.OK {
			t.Fatal(seen.Error)
		}
		result := (ClickTool{}).Execute(context.Background(), model.ToolCall{Name: "click", Input: json.RawMessage(`{"target":{"element_id":"` + tc.id + `"}}`)}, env)
		if result.OK != tc.ok || (len(bridge.Actions()) == 1) != tc.ok || (!tc.ok && !strings.Contains(result.Error, "is the whole")) {
			t.Errorf("%s: %+v", name, result)
		}
	}
}

func TestTypePressFocusElementTarget(t *testing.T) {
	env, bridge := observedEnv(t)
	res := (TypeTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "type",
		Input: json.RawMessage(`{"text":"hello","target":{"element_id":"e1"}}`),
	}, env)
	if !res.OK {
		t.Fatalf("type with target failed: %s", res.Error)
	}
	actions := bridge.Actions()
	if len(actions) != 2 || actions[0].Type != "click" || actions[1].Type != "type" || actions[1].Text != "hello" {
		t.Fatalf("unexpected typed actions: %+v", actions)
	}
	if res.Target == nil || res.Target.Source != "element" {
		t.Fatalf("missing target outcome: %+v", res.Target)
	}
}

func TestActionRefreshesAccessibilityElementTable(t *testing.T) {
	env, _ := observedEnv(t)
	result := (ScrollTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "scroll",
		Input: json.RawMessage(`{"target":{"point":{"x":500,"y":500}},"direction":"down","amount":1}`),
	}, env)
	if !result.OK || result.Frame == nil {
		t.Fatalf("scroll failed: %+v", result)
	}
	if len(result.Elements) == 0 {
		t.Fatal("post-action tool result should include refreshed accessibility elements")
	}
	frameID, elements := env.State.Elements()
	if frameID != result.Frame.ID || len(elements) == 0 {
		t.Fatalf("state elements were not refreshed for %s: frame=%q count=%d", result.Frame.ID, frameID, len(elements))
	}
}

func TestActionElementResultIsCompact(t *testing.T) {
	elements := make([]desktop.Element, 0, 120)
	for i := 0; i < 120; i++ {
		role := "button"
		if i%2 == 0 {
			role = "text"
		}
		elements = append(elements, desktop.Element{
			Role:    role,
			Name:    strings.Repeat("x", 120),
			Rect:    desktop.Rect{X: 10 + (i%10)*20, Y: 10 + (i/10)*10, Width: 16, Height: 8},
			Enabled: true,
		})
	}
	base := desktop.NewMockBridge()
	bridge := &staticElementBridge{MockBridge: base, elements: elements}
	env := newTestEnv(t, bridge)
	if res := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env); !res.OK {
		t.Fatalf("observe failed: %s", res.Error)
	}
	result := (ScrollTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "scroll",
		Input: json.RawMessage(`{"target":{"point":{"x":500,"y":500}},"direction":"down","amount":1}`),
	}, env)
	if !result.OK {
		t.Fatalf("scroll failed: %+v", result)
	}
	if len(result.Elements) == 0 || len(result.Elements) > maxActionElements {
		t.Fatalf("post-action elements = %d, want 1..%d", len(result.Elements), maxActionElements)
	}
	for _, el := range result.Elements {
		if el.Role == "text" {
			t.Fatalf("non-actionable text element included: %+v", el)
		}
		if len([]rune(el.Name)) > 81 {
			t.Fatalf("element name was not truncated: %d runes", len([]rune(el.Name)))
		}
	}
}
