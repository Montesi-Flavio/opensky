package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
)

func TestObserveToolSuccess(t *testing.T) {
	env := ToolEnv{Desktop: desktop.NewMockBridge()}
	result := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !result.OK {
		t.Fatalf("observe failed: %s", result.Error)
	}
	if result.Frame == nil || result.Frame.ID != "f_1" || result.Frame.WindowID != "mock-win" {
		t.Fatalf("unexpected frame: %+v", result.Frame)
	}
	if result.Window == nil || result.Window.ID != "mock-win" {
		t.Fatalf("unexpected window: %+v", result.Window)
	}
	if !strings.Contains(result.Text, "f_1") {
		t.Fatalf("tool text does not mention frame id: %q", result.Text)
	}
	if result.Terminal {
		t.Fatal("observe must not be terminal")
	}
	if !(ObserveTool{}).Idempotent() {
		t.Fatal("observe should be idempotent")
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
