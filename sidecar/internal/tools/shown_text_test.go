package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

// calculatorBridge shows typed keys in a label, as a calculator does.
type calculatorBridge struct {
	*desktop.MockBridge
	focused desktop.FocusedText
	shown   string
}

func (b *calculatorBridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	b.shown = "Converti da 1.258 Ore"
	return b.MockBridge.Execute(ctx, action)
}

func (b *calculatorBridge) ReadFocusedText(context.Context, desktop.WindowInfo, int) (desktop.FocusedText, error) {
	return b.focused, nil
}

func (b *calculatorBridge) ListElements(context.Context, desktop.WindowInfo, int) ([]desktop.Element, error) {
	return []desktop.Element{
		{Role: "text", Name: "Orario"}, {Role: "text", Name: b.shown}, {Role: "button", Name: b.shown + "!"},
		{Role: "text", Name: b.shown + " secret", Sensitive: true},
	}, nil
}

func TestKeysReportTheTextTheyProduced(t *testing.T) {
	typed := model.ToolCall{Name: "type", Input: json.RawMessage(`{"text":"125*8"}`)}
	enter := model.ToolCall{Name: "press", Input: json.RawMessage(`{"keys":["Return"]}`)}
	left := model.ToolCall{Name: "press", Input: json.RawMessage(`{"keys":["left"]}`)}
	for name, tc := range map[string]struct {
		call    model.ToolCall
		focused desktop.FocusedText
		hidden  bool
		want    bool
	}{
		"typed":         {typed, desktop.FocusedText{Role: "group"}, false, true},
		"enter":         {enter, desktop.FocusedText{Role: "button"}, false, true},
		"other key":     {left, desktop.FocusedText{Role: "group"}, false, false},
		"text field":    {enter, desktop.FocusedText{Role: "textfield"}, false, false},
		"password":      {typed, desktop.FocusedText{Role: "custom", Sensitive: true}, false, false},
		"screen hidden": {typed, desktop.FocusedText{Role: "group"}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			bridge := &calculatorBridge{MockBridge: desktop.NewMockBridge(), focused: tc.focused}
			env := newTestEnv(t, bridge)
			env.ScreenHidden = tc.hidden
			if seen := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env); !seen.OK {
				t.Fatalf("observe: %+v", seen)
			}
			var tool Tool = TypeTool{}
			if tc.call.Name == "press" {
				tool = PressTool{}
			}
			result := tool.Execute(context.Background(), tc.call, env)
			if !result.OK {
				t.Fatalf("%+v", result)
			}
			if got := strings.Contains(result.Text, `appeared in the window: "Converti da 1.258 Ore". `); got != tc.want {
				t.Fatalf("reported %v: %s", got, result.Text)
			}
			if tc.want && (!*result.Changed || strings.Contains(result.Text, "No visible change") || result.Verdict == nil) {
				t.Fatalf("contradicts itself: %+v", result)
			}
		})
	}
}
