package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestMatchElementByQueryOnlyTakesTheNamedControl(t *testing.T) {
	at := func(role, name string, x int) desktop.Element {
		return desktop.Element{Role: role, Name: name, Rect: desktop.Rect{X: x, Y: 10, Width: 50, Height: 20}, Enabled: true}
	}
	document := at("document", "Editor", 0)
	document.Value = "Appunti: premere Pausa alle 17"
	for name, tc := range map[string]struct {
		query    string
		elements []desktop.Element
		want     string
	}{
		"same label":              {"Pausa", []desktop.Element{at("button", "Riprendi · In pausa dalle 17:01", 0), at("button", "Pausa", 100)}, "Pausa"},
		"role word":               {"Save button", []desktop.Element{at("button", "Save", 0)}, "Save"},
		"italian role word":       {"pulsante Salva", []desktop.Element{at("button", "Salva", 0)}, "Salva"},
		"role word without space": {"赞同数按钮", []desktop.Element{at("button", "赞同数", 0)}, "赞同数"},
		"part of another label":   {"Pausa", []desktop.Element{at("button", "Riprendi · In pausa dalle 17:01", 0)}, ""},
		"shorter label":           {"Salva con nome", []desktop.Element{at("button", "Salva", 0)}, ""},
		"text of a document":      {"Pausa", []desktop.Element{document}, ""},
		"two on screen":           {"Elimina", []desktop.Element{at("button", "Elimina", 0), at("button", "Elimina", 100)}, ""},
		"control and its text":    {"Elimina", []desktop.Element{at("button", "Elimina", 0), at("text", "Elimina", 2)}, "Elimina"},
	} {
		t.Run(name, func(t *testing.T) {
			got, _, ok := matchElementByQuery(tc.elements, tc.query)
			if ok != (tc.want != "") || got.Name != tc.want {
				t.Fatalf("matched %v %q, want %q", ok, got.Name, tc.want)
			}
		})
	}
}

func TestQueryTargetKeepsToTheROI(t *testing.T) {
	bridge := desktop.NewMockBridge()
	env := newTestEnv(t, bridge)
	env.Grounder = &recordingGrounder{result: grounding.Result{NormX: 10, NormY: 10, Confidence: 0.9}}
	seen := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !seen.OK {
		t.Fatalf("observe: %+v", seen)
	}
	window := seen.Window.Rect
	roi := &desktop.Rect{X: window.X, Y: window.Y, Width: 20, Height: 20}
	resolved, err := resolveToolTarget(context.Background(), &Target{Query: "Save", ROI: roi}, nil, nil, env)
	if err != nil || resolved.Source != "query" {
		t.Fatalf("a control outside the ROI was chosen: %+v, %v", resolved, err)
	}
}

func TestActionsKeepTheElementTableWhenTheScreenIsHidden(t *testing.T) {
	env, _ := observedEnv(t)
	env.ScreenHidden = true
	result := (ScrollTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "scroll",
		Input: json.RawMessage(`{"target":{"point":{"x":500,"y":500}},"direction":"down","amount":1}`),
	}, env)
	if !result.OK {
		t.Fatalf("scroll: %+v", result)
	}
	if len(result.Elements) != 0 {
		t.Fatalf("the result lists %d elements of a screen that is not shared", len(result.Elements))
	}
}
