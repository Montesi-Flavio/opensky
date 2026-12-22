package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

func newTestEnv(t *testing.T, bridge desktop.Bridge) ToolEnv {
	t.Helper()
	if bridge == nil {
		bridge = desktop.NewMockBridge()
	}
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{
		Dir: filepath.Join(t.TempDir(), "frames"),
	})
	if err != nil {
		t.Fatalf("NewFileFrameStore(): %v", err)
	}
	return ToolEnv{
		Desktop: bridge,
		Frames:  frames,
		State:   NewRunState(),
	}
}

func TestObserveToolSuccess(t *testing.T) {
	env := newTestEnv(t, nil)
	result := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !result.OK {
		t.Fatalf("observe failed: %s", result.Error)
	}
	if result.Frame == nil || result.Frame.ID != "f_1" || result.Frame.WindowID != "mock-win" {
		t.Fatalf("unexpected frame: %+v", result.Frame)
	}
	if result.Frame.MimeType != "image/jpeg" || result.Frame.Width != 320 || result.Frame.Height != 180 || result.Frame.Scale != 1 {
		t.Fatalf("unexpected frame metadata: %+v", result.Frame)
	}
	if len(result.Frame.Hash) != 64 || !filepath.IsAbs(result.Frame.Path) {
		t.Fatalf("unexpected frame path/hash: %+v", result.Frame)
	}
	if _, err := os.Stat(result.Frame.Path); err != nil {
		t.Fatalf("saved frame missing: %v", err)
	}
	if result.Window == nil || result.Window.ID != "mock-win" || result.Window.Title != "Mock Window" {
		t.Fatalf("unexpected window: %+v", result.Window)
	}
	if !strings.Contains(result.Text, "f_1") || !strings.Contains(result.Text, "Mock Window") {
		t.Fatalf("unexpected tool text: %q", result.Text)
	}
	if result.Terminal {
		t.Fatal("observe must not be terminal")
	}
	if !(ObserveTool{}).Idempotent() {
		t.Fatal("observe should be idempotent")
	}

	window, frame := env.State.Observation()
	if window == nil || window.ID != "mock-win" || frame == nil || frame.ID != "f_1" {
		t.Fatalf("run state was not updated: window=%+v frame=%+v", window, frame)
	}
}

func TestObserveToolWithoutDesktop(t *testing.T) {
	result := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe"}, ToolEnv{})
	if result.OK {
		t.Fatal("observe should fail without a desktop bridge")
	}
	if result.Error == "" {
		t.Fatal("expected an error message")
	}
}

func TestObserveToolWithoutFrameStore(t *testing.T) {
	env := ToolEnv{Desktop: desktop.NewMockBridge(), State: NewRunState()}
	result := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe"}, env)
	if result.OK {
		t.Fatal("observe should fail without a frame store")
	}
	if !strings.Contains(result.Error, "frame store") {
		t.Fatalf("unexpected error: %q", result.Error)
	}
}

func TestRunStateCopiesObservation(t *testing.T) {
	state := NewRunState()
	window := desktop.WindowInfo{ID: "w1", Title: "Window"}
	frame := desktop.Frame{ID: "f1", WindowID: "w1"}
	thumb := desktop.Thumbnail{Width: 2, Height: 1, Gray: []byte{10, 20}}
	diff := desktop.DiffResult{Changed: true, Ratio: 0.5, DirtyRects: []desktop.DirtyRect{{X: 0, Y: 0, Width: 100, Height: 100}}}
	state.RecordObservation(&window, &frame, &thumb, &diff)

	window.ID = "mutated"
	frame.ID = "mutated"
	thumb.Gray[0] = 99
	diff.DirtyRects[0].X = 999

	gotWindow, gotFrame := state.Observation()
	if gotWindow == nil || gotWindow.ID != "w1" || gotFrame == nil || gotFrame.ID != "f1" {
		t.Fatalf("state did not copy inputs: window=%+v frame=%+v", gotWindow, gotFrame)
	}
	gotThumb := state.Thumbnail()
	if gotThumb == nil || gotThumb.Gray[0] != 10 {
		t.Fatalf("state did not copy thumbnail: %+v", gotThumb)
	}
	gotDiff := state.LastDiff()
	if gotDiff == nil || !gotDiff.Changed || gotDiff.DirtyRects[0].X != 0 {
		t.Fatalf("state did not copy diff: %+v", gotDiff)
	}
	gotThumb.Gray[0] = 55
	gotDiff.DirtyRects[0].X = 777
	if state.Thumbnail().Gray[0] != 10 || state.LastDiff().DirtyRects[0].X != 0 {
		t.Fatal("state returned internal aliases")
	}

	gotWindow.ID = "changed-again"
	gotFrame.ID = "changed-again"
	againWindow, againFrame := state.Observation()
	if againWindow.ID != "w1" || againFrame.ID != "f1" {
		t.Fatalf("state returned internal alias: window=%+v frame=%+v", againWindow, againFrame)
	}

	state.SetObservation(&window, &frame)
	if state.Thumbnail() != nil || state.LastDiff() != nil {
		t.Fatal("SetObservation should clear thumbnail and diff")
	}

	var nilState *RunState
	nilWindow, nilFrame := nilState.Observation()
	if nilWindow != nil || nilFrame != nil {
		t.Fatalf("nil state returned values: %+v %+v", nilWindow, nilFrame)
	}
	nilState.SetObservation(&window, &frame)
	if nilState.Thumbnail() != nil || nilState.LastDiff() != nil {
		t.Fatal("nil state should return nil diagnostics")
	}
}

func TestDoneToolValidation(t *testing.T) {
	tool := DoneTool{}
	ctx := context.Background()

	ok := tool.Execute(ctx, model.ToolCall{
		Name:  "done",
		Input: json.RawMessage(`{"summary":"  shipped  "}`),
	}, ToolEnv{})
	if !ok.OK || !ok.Terminal || ok.FinishReason != "done" || ok.Summary != "shipped" {
		t.Fatalf("unexpected done result: %+v", ok)
	}

	badInputs := []json.RawMessage{
		nil,
		json.RawMessage(`not-json`),
		json.RawMessage(`{}`),
		json.RawMessage(`{"summary":"   "}`),
	}
	for _, input := range badInputs {
		result := tool.Execute(ctx, model.ToolCall{Name: "done", Input: input}, ToolEnv{})
		if result.OK || result.Terminal || result.Error == "" {
			t.Errorf("input %q: expected validation failure, got %+v", string(input), result)
		}
	}
}

func TestRegistryDefinitionsOrderAndLookup(t *testing.T) {
	registry := NewRegistry(
		ObserveTool{},
		WaitForChangeTool{},
		PlanTool{},
		MarkTool{},
		ClickTool{},
		TypeTool{},
		PressTool{},
		ScrollTool{},
		DragTool{},
		ObserveRegionTool{},
		OpenURLTool{},
		OpenAppTool{},
		DoneTool{},
		FailTool{},
	)
	wantNames := []string{
		"observe", "wait_for_change", "plan", "mark", "click", "type",
		"press", "scroll", "drag", "observe_region", "open_url", "open_app",
		"done", "fail",
	}
	names := registry.Names()
	if len(names) != len(wantNames) {
		t.Fatalf("unexpected names: %v", names)
	}
	for i, want := range wantNames {
		if names[i] != want {
			t.Errorf("names[%d] = %q, want %q", i, names[i], want)
		}
		if _, ok := registry.Get(want); !ok {
			t.Errorf("tool %q not found", want)
		}
	}
	if _, ok := registry.Get("missing"); ok {
		t.Fatal("unexpected tool found")
	}
	defs := registry.Definitions()
	if len(defs) != len(wantNames) {
		t.Fatalf("got %d definitions, want %d", len(defs), len(wantNames))
	}
	for i, want := range wantNames {
		if defs[i].Name != want {
			t.Errorf("defs[%d].Name = %q, want %q", i, defs[i].Name, want)
		}
	}
}

func observedEnv(t *testing.T) (ToolEnv, *desktop.MockBridge) {
	t.Helper()
	bridge := desktop.NewMockBridge()
	env := newTestEnv(t, bridge)
	result := (ObserveTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "observe",
		Input: json.RawMessage(`{}`),
	}, env)
	if !result.OK {
		t.Fatalf("initial observe failed: %s", result.Error)
	}
	return env, bridge
}

func TestClickToolExecutesAndAutoObserves(t *testing.T) {
	env, bridge := observedEnv(t)
	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"x":512.4,"y":300,"button":"right","count":2}`),
	}, env)
	if !result.OK {
		t.Fatalf("click failed: %s", result.Error)
	}
	if result.Frame == nil || result.Frame.ID != "f_2" || result.Frame.WindowID != "mock-win" {
		t.Fatalf("unexpected post-click frame: %+v", result.Frame)
	}
	if _, err := os.Stat(result.Frame.Path); err != nil {
		t.Fatalf("post-click frame file missing: %v", err)
	}
	if !strings.Contains(result.Text, "Double-clicked") || !strings.Contains(result.Text, "f_2") {
		t.Fatalf("unexpected click text: %q", result.Text)
	}

	actions := bridge.Actions()
	if len(actions) != 1 {
		t.Fatalf("got %d actions, want 1", len(actions))
	}
	action := actions[0]
	if action.Type != "click" || action.WindowID != "mock-win" || action.NormX != 512 || action.NormY != 300 ||
		action.Button != "right" || action.Count != 2 {
		t.Fatalf("unexpected recorded click action: %+v", action)
	}

	window, frame := env.State.Observation()
	if window == nil || window.ID != "mock-win" || frame == nil || frame.ID != "f_2" {
		t.Fatalf("state was not updated after click: window=%+v frame=%+v", window, frame)
	}
}

func TestTypePressScrollTools(t *testing.T) {
	t.Run("type", func(t *testing.T) {
		env, bridge := observedEnv(t)
		result := (TypeTool{}).Execute(context.Background(), model.ToolCall{
			Name:  "type",
			Input: json.RawMessage(`{"text":"héllo"}`),
		}, env)
		if !result.OK {
			t.Fatalf("type failed: %s", result.Error)
		}
		if result.Frame == nil || result.Frame.ID != "f_2" {
			t.Fatalf("unexpected frame: %+v", result.Frame)
		}
		if result.Text != "Typed 5 characters. Observed frame f_2. No visible change detected." {
			t.Fatalf("unexpected type text: %q", result.Text)
		}
		if result.Changed == nil || *result.Changed {
			t.Fatalf("expected unchanged diff on mock bridge: %+v", result.Changed)
		}
		if result.Snapshot == nil || result.Snapshot.Window.ID != "mock-win" ||
			result.Snapshot.Frame.ID != "f_2" || len(result.Snapshot.Thumbnail.Gray) == 0 {
			t.Fatalf("missing action snapshot: %+v", result.Snapshot)
		}
		actions := bridge.Actions()
		if len(actions) != 1 || actions[0].Type != "type" || actions[0].Text != "héllo" || actions[0].WindowID != "mock-win" {
			t.Fatalf("unexpected recorded type action: %+v", actions)
		}
	})

	t.Run("press", func(t *testing.T) {
		env, bridge := observedEnv(t)
		result := (PressTool{}).Execute(context.Background(), model.ToolCall{
			Name:  "press",
			Input: json.RawMessage(`{"keys":[" CTRL "," C "]}`),
		}, env)
		if !result.OK {
			t.Fatalf("press failed: %s", result.Error)
		}
		if result.Text != "Pressed ctrl+c. Observed frame f_2. No visible change detected." {
			t.Fatalf("unexpected press text: %q", result.Text)
		}
		actions := bridge.Actions()
		if len(actions) != 1 || actions[0].Type != "press" {
			t.Fatalf("unexpected recorded press action: %+v", actions)
		}
		if len(actions[0].Keys) != 2 || actions[0].Keys[0] != "ctrl" || actions[0].Keys[1] != "c" {
			t.Fatalf("unexpected press keys: %+v", actions[0].Keys)
		}
	})

	t.Run("scroll defaults", func(t *testing.T) {
		env, bridge := observedEnv(t)
		result := (ScrollTool{}).Execute(context.Background(), model.ToolCall{
			Name:  "scroll",
			Input: json.RawMessage(`{"x":250,"y":750,"direction":"DOWN"}`),
		}, env)
		if !result.OK {
			t.Fatalf("scroll failed: %s", result.Error)
		}
		if result.Text != "Scrolled down by 3 at (250, 750). Observed frame f_2. No visible change detected." {
			t.Fatalf("unexpected scroll text: %q", result.Text)
		}
		actions := bridge.Actions()
		if len(actions) != 1 {
			t.Fatalf("got %d actions, want 1", len(actions))
		}
		action := actions[0]
		if action.Type != "scroll" || action.NormX != 250 || action.NormY != 750 || action.Direction != "down" || action.Amount != 3 {
			t.Fatalf("unexpected scroll action: %+v", action)
		}
	})
}

func TestInputToolsValidationAndStaleChecks(t *testing.T) {
	ctx := context.Background()

	t.Run("no observation", func(t *testing.T) {
		bridge := desktop.NewMockBridge()
		env := newTestEnv(t, bridge)
		result := (ClickTool{}).Execute(ctx, model.ToolCall{
			Name:  "click",
			Input: json.RawMessage(`{"x":500,"y":500}`),
		}, env)
		if result.OK || !strings.Contains(result.Error, "observe") {
			t.Fatalf("expected observe-first error, got %+v", result)
		}
		if len(bridge.Actions()) != 0 {
			t.Fatal("action was executed without observation")
		}
	})

	t.Run("stale window", func(t *testing.T) {
		bridge := desktop.NewMockBridge()
		env := newTestEnv(t, bridge)
		env.State.SetObservation(
			&desktop.WindowInfo{ID: "other-window", Rect: desktop.Rect{Width: 320, Height: 180}, DPIScale: 1},
			&desktop.Frame{ID: "f_1", WindowID: "other-window"},
		)
		result := (ClickTool{}).Execute(ctx, model.ToolCall{
			Name:  "click",
			Input: json.RawMessage(`{"x":500,"y":500}`),
		}, env)
		if result.OK || !strings.Contains(result.Error, "active window changed") {
			t.Fatalf("expected stale window error, got %+v", result)
		}
		if len(bridge.Actions()) != 0 {
			t.Fatal("action was executed for a stale window")
		}
	})

	t.Run("window geometry changed", func(t *testing.T) {
		bridge := desktop.NewMockBridge()
		env := newTestEnv(t, bridge)
		env.State.SetObservation(
			&desktop.WindowInfo{ID: "mock-win", Rect: desktop.Rect{Width: 999, Height: 180}, DPIScale: 1},
			&desktop.Frame{ID: "f_1", WindowID: "mock-win"},
		)
		result := (ClickTool{}).Execute(ctx, model.ToolCall{
			Name:  "click",
			Input: json.RawMessage(`{"x":500,"y":500}`),
		}, env)
		if result.OK || !strings.Contains(result.Error, "geometry changed") {
			t.Fatalf("expected geometry changed error, got %+v", result)
		}
		if len(bridge.Actions()) != 0 {
			t.Fatal("action was executed for stale geometry")
		}
	})

	t.Run("stale frame", func(t *testing.T) {
		bridge := desktop.NewMockBridge()
		env := newTestEnv(t, bridge)
		window, _ := bridge.ActiveWindow(ctx)
		env.State.SetObservation(&window, &desktop.Frame{ID: "f_1", WindowID: "different-window"})
		result := (ClickTool{}).Execute(ctx, model.ToolCall{
			Name:  "click",
			Input: json.RawMessage(`{"x":500,"y":500}`),
		}, env)
		if result.OK || !strings.Contains(result.Error, "stale frame") {
			t.Fatalf("expected stale frame error, got %+v", result)
		}
	})

	t.Run("invalid inputs execute nothing", func(t *testing.T) {
		env, bridge := observedEnv(t)
		cases := []struct {
			name string
			tool Tool
			call model.ToolCall
		}{
			{
				name: "click missing y",
				tool: ClickTool{},
				call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"x":100}`)},
			},
			{
				name: "click out of range",
				tool: ClickTool{},
				call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"x":1001,"y":100}`)},
			},
			{
				name: "click bad button",
				tool: ClickTool{},
				call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"x":100,"y":100,"button":"side"}`)},
			},
			{
				name: "click bad count",
				tool: ClickTool{},
				call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"x":100,"y":100,"count":3}`)},
			},
			{
				name: "type empty",
				tool: TypeTool{},
				call: model.ToolCall{Name: "type", Input: json.RawMessage(`{"text":""}`)},
			},
			{
				name: "press empty",
				tool: PressTool{},
				call: model.ToolCall{Name: "press", Input: json.RawMessage(`{"keys":[]}`)},
			},
			{
				name: "press blank key",
				tool: PressTool{},
				call: model.ToolCall{Name: "press", Input: json.RawMessage(`{"keys":["  "]}`)},
			},
			{
				name: "scroll bad direction",
				tool: ScrollTool{},
				call: model.ToolCall{Name: "scroll", Input: json.RawMessage(`{"x":100,"y":100,"direction":"sideways"}`)},
			},
			{
				name: "scroll bad amount",
				tool: ScrollTool{},
				call: model.ToolCall{Name: "scroll", Input: json.RawMessage(`{"x":100,"y":100,"direction":"up","amount":11}`)},
			},
			{
				name: "invalid json",
				tool: ClickTool{},
				call: model.ToolCall{Name: "click", Input: json.RawMessage(`not-json`)},
			},
		}
		for _, tc := range cases {
			result := tc.tool.Execute(ctx, tc.call, env)
			if result.OK || result.Error == "" {
				t.Errorf("%s: expected validation error, got %+v", tc.name, result)
			}
		}
		if len(bridge.Actions()) != 0 {
			t.Fatalf("invalid tools executed %d actions", len(bridge.Actions()))
		}
	})
}

type failAfterFirstCaptureBridge struct {
	*desktop.MockBridge
	captures int
}

func (b *failAfterFirstCaptureBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	// First capture is observe, second is the target-local freshness guard;
	// the post-action observation is the one that fails.
	if b.captures >= 2 {
		return desktop.CaptureResult{}, errors.New("capture offline")
	}
	b.captures++
	return b.MockBridge.Capture(ctx, req)
}

func TestActionSucceedsWhenPostObservationFails(t *testing.T) {
	base := desktop.NewMockBridge()
	env := newTestEnv(t, &failAfterFirstCaptureBridge{MockBridge: base})
	observed := (ObserveTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "observe",
		Input: json.RawMessage(`{}`),
	}, env)
	if !observed.OK {
		t.Fatalf("observe failed: %s", observed.Error)
	}

	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"x":500,"y":500}`),
	}, env)
	if !result.OK {
		t.Fatalf("action should still report success: %+v", result)
	}
	if result.Frame != nil {
		t.Fatalf("expected no frame when post-observation fails: %+v", result.Frame)
	}
	if !strings.Contains(result.Text, "post-action observation failed") {
		t.Fatalf("unexpected result text: %q", result.Text)
	}
	if actions := base.Actions(); len(actions) != 1 {
		t.Fatalf("got %d actions, want 1", len(actions))
	}
}

func TestFailTool(t *testing.T) {
	result := (FailTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "fail",
		Input: json.RawMessage(`{"reason":"  button not found  "}`),
	}, ToolEnv{})
	if result.OK || !result.Terminal || result.FinishReason != "failed" {
		t.Fatalf("unexpected fail result: %+v", result)
	}
	if result.Error != "button not found" || result.Text != "task failed" {
		t.Fatalf("unexpected fail details: %+v", result)
	}

	badInputs := []json.RawMessage{
		nil,
		json.RawMessage(`not-json`),
		json.RawMessage(`{}`),
		json.RawMessage(`{"reason":"   "}`),
	}
	for _, input := range badInputs {
		res := (FailTool{}).Execute(context.Background(), model.ToolCall{Name: "fail", Input: input}, ToolEnv{})
		if res.OK || res.Terminal || res.Error == "" {
			t.Errorf("input %q: expected validation failure, got %+v", string(input), res)
		}
	}
}
