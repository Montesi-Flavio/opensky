package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
	"github.com/icodehq/icode-dive/internal/store"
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
	state.SetObservation(&window, &frame)

	window.ID = "mutated"
	frame.ID = "mutated"

	gotWindow, gotFrame := state.Observation()
	if gotWindow == nil || gotWindow.ID != "w1" || gotFrame == nil || gotFrame.ID != "f1" {
		t.Fatalf("state did not copy inputs: window=%+v frame=%+v", gotWindow, gotFrame)
	}
	gotWindow.ID = "changed-again"
	gotFrame.ID = "changed-again"
	againWindow, againFrame := state.Observation()
	if againWindow.ID != "w1" || againFrame.ID != "f1" {
		t.Fatalf("state returned internal alias: window=%+v frame=%+v", againWindow, againFrame)
	}

	var nilState *RunState
	nilWindow, nilFrame := nilState.Observation()
	if nilWindow != nil || nilFrame != nil {
		t.Fatalf("nil state returned values: %+v %+v", nilWindow, nilFrame)
	}
	nilState.SetObservation(&window, &frame)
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
	registry := NewRegistry(ObserveTool{}, DoneTool{})
	defs := registry.Definitions()
	if len(defs) != 2 || defs[0].Name != "observe" || defs[1].Name != "done" {
		t.Fatalf("unexpected definitions: %+v", defs)
	}
	for _, name := range []string{"observe", "done"} {
		if _, ok := registry.Get(name); !ok {
			t.Errorf("tool %q not found", name)
		}
	}
	if _, ok := registry.Get("missing"); ok {
		t.Fatal("unexpected tool found")
	}
	names := registry.Names()
	if len(names) != 2 || names[0] != "observe" || names[1] != "done" {
		t.Fatalf("unexpected names: %v", names)
	}
}
