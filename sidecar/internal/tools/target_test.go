package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestClickTargetPointAndBounds(t *testing.T) {
	env, bridge := observedEnv(t)
	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"point":{"x":250,"y":750}}}`),
	}, env)
	if !result.OK {
		t.Fatalf("point target click failed: %s", result.Error)
	}
	actions := bridge.Actions()
	if len(actions) != 1 || actions[0].NormX != 250 || actions[0].NormY != 750 {
		t.Fatalf("unexpected point action: %+v", actions)
	}

	env2, bridge2 := observedEnv(t)
	result = (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"bounds":{"x":10,"y":20,"width":100,"height":40}}}`),
	}, env2)
	if !result.OK {
		t.Fatalf("bounds target click failed: %s", result.Error)
	}
	actions = bridge2.Actions()
	if len(actions) != 1 {
		t.Fatalf("expected one bounds action, got %+v", actions)
	}
	action := actions[0]
	if action.NormX != 187 || action.NormY != 221 {
		t.Fatalf("unexpected bounds center: %+v", action)
	}
	if result.TargetROI == nil || result.TargetROI.Width != 134 || result.TargetROI.Height != 84 {
		t.Fatalf("unexpected target ROI: %+v", result.TargetROI)
	}
}

func TestTargetBoundsValidationAndQueryGrounding(t *testing.T) {
	env, bridge := observedEnv(t)
	outside := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"bounds":{"x":300,"y":0,"width":50,"height":20}}}`),
	}, env)
	if outside.OK || !strings.Contains(outside.Error, "inside the active window") {
		t.Fatalf("expected bounds rejection, got %+v", outside)
	}

	noGrounder := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"query":"Launch button"}}`),
	}, env)
	if noGrounder.OK || !strings.Contains(noGrounder.Error, "grounding_not_configured") {
		t.Fatalf("expected grounding error, got %+v", noGrounder)
	}
	if len(bridge.Actions()) != 0 {
		t.Fatalf("validation failures executed actions: %+v", bridge.Actions())
	}

	grounder := &recordingGrounder{result: grounding.Result{
		NormX: 750, NormY: 250,
		Bounds:     &desktop.Rect{X: 200, Y: 40, Width: 80, Height: 30},
		Confidence: 0.91,
		Label:      "Issues tab",
	}}
	env.Grounder = grounder
	grounded := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"query":"Issues tab"}}`),
	}, env)
	if !grounded.OK {
		t.Fatalf("grounded click failed: %s", grounded.Error)
	}
	if len(bridge.Actions()) != 1 || bridge.Actions()[0].NormX != 750 || bridge.Actions()[0].NormY != 250 {
		t.Fatalf("unexpected grounded action: %+v", bridge.Actions())
	}
	if grounded.TargetROI == nil {
		t.Fatal("grounded bounds should produce a target ROI")
	}
	if grounder.request.Query != "Issues tab" || grounder.request.Image == nil || grounder.request.Window.ID == "" {
		t.Fatalf("grounder request = %+v", grounder.request)
	}
	if grounded.Target == nil || grounded.Target.Source != "query" || grounded.Target.Label != "Issues tab" || grounded.Target.Confidence != 0.91 {
		t.Fatalf("target outcome = %+v", grounded.Target)
	}

	// Scrolling a grounded pane should use the bounds center rather than a
	// corner point returned by the grounding model.
	env.Grounder = &recordingGrounder{result: grounding.Result{
		NormX: 46, NormY: 17,
		Bounds:     &desktop.Rect{X: 0, Y: 20, Width: 160, Height: 150},
		Confidence: 0.9,
		Label:      "YouTube page",
	}}
	scrolled := (ScrollTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "scroll",
		Input: json.RawMessage(`{"target":{"query":"YouTube page"},"direction":"down","amount":3}`),
	}, env)
	if !scrolled.OK {
		t.Fatalf("grounded scroll failed: %s", scrolled.Error)
	}
	actions := bridge.Actions()
	if len(actions) != 2 {
		t.Fatalf("got %d actions, want 2: %+v", len(actions), actions)
	}
	scroll := actions[1]
	if scroll.Type != "scroll" || scroll.NormX != 249 || scroll.NormY != 528 {
		t.Fatalf("scroll should target bounds center, got %+v", scroll)
	}

	env.Grounder = fakeGrounder{err: grounding.ErrNotFound}
	notFound := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"query":"Missing button"}}`),
	}, env)
	if notFound.OK || !strings.Contains(notFound.Error, "target_not_found") {
		t.Fatalf("expected target_not_found, got %+v", notFound)
	}
	env.Grounder = fakeGrounder{err: errors.Join(grounding.ErrLowConfidence)}
	lowConfidence := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"query":"Ambiguous thing"}}`),
	}, env)
	if lowConfidence.OK || !strings.Contains(lowConfidence.Error, "target_low_confidence") {
		t.Fatalf("expected target_low_confidence, got %+v", lowConfidence)
	}
}

func TestQueryTargetResolvesAgainstAccessibilityBeforeGrounder(t *testing.T) {
	env, bridge := observedEnv(t)
	grounder := &recordingGrounder{result: grounding.Result{
		NormX: 999, NormY: 999, Confidence: 0.9, Label: "wrong visual guess",
	}}
	env.Grounder = grounder

	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"query":"Save button"}}`),
	}, env)
	if !result.OK {
		t.Fatalf("AX-first click failed: %s", result.Error)
	}
	if grounder.calls != 0 {
		t.Fatalf("visual grounder was called %d times; expected AX match", grounder.calls)
	}
	actions := bridge.Actions()
	if len(actions) != 1 || actions[0].NormX != 625 || actions[0].NormY != 209 {
		t.Fatalf("expected click at Save element center (625,209), got %+v", actions)
	}
	if result.Target == nil || result.Target.Source != "element" || !strings.Contains(result.Target.Label, "Save") {
		t.Fatalf("expected AX element target outcome, got %+v", result.Target)
	}
}

func TestVagueQueryTargetsRejectedBeforeGrounder(t *testing.T) {
	env, bridge := observedEnv(t)
	grounder := &recordingGrounder{result: grounding.Result{NormX: 500, NormY: 500, Confidence: 0.9}}
	env.Grounder = grounder
	for _, query := range []string{"当前鼠标位置", "current mouse position", "button", "按钮"} {
		result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
			Name:  "click",
			Input: json.RawMessage(`{"target":{"query":"` + query + `"}}`),
		}, env)
		if result.OK || !strings.Contains(result.Error, "target_invalid") {
			t.Fatalf("query %q: expected target_invalid, got %+v", query, result)
		}
	}
	if grounder.calls != 0 {
		t.Fatalf("vague queries invoked grounder %d times, want 0", grounder.calls)
	}
	if len(bridge.Actions()) != 0 {
		t.Fatalf("vague queries executed actions: %+v", bridge.Actions())
	}
}

type staticElementBridge struct {
	*desktop.MockBridge
	elements []desktop.Element
}

func (b *staticElementBridge) ListElements(_ context.Context, _ desktop.WindowInfo, _ int) ([]desktop.Element, error) {
	return append([]desktop.Element(nil), b.elements...), nil
}

func TestQueryTargetMatchingSpecificChineseLabel(t *testing.T) {
	base := desktop.NewMockBridge()
	bridge := &staticElementBridge{MockBridge: base, elements: []desktop.Element{
		{Role: "button", Name: "赞同数", Rect: desktop.Rect{X: 200, Y: 100, Width: 60, Height: 24}, Enabled: true},
		{Role: "menuitem", Name: "内容管理", Rect: desktop.Rect{X: 12, Y: 120, Width: 140, Height: 32}, Enabled: true},
	}}
	env := newTestEnv(t, bridge)
	if res := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env); !res.OK {
		t.Fatalf("observe failed: %s", res.Error)
	}
	result := (ClickTool{}).Execute(context.Background(), model.ToolCall{
		Name:  "click",
		Input: json.RawMessage(`{"target":{"query":"赞同数按钮"}}`),
	}, env)
	if !result.OK {
		t.Fatalf("Chinese AX query failed: %s", result.Error)
	}
	actions := base.Actions()
	if len(actions) != 1 {
		t.Fatalf("expected one action, got %+v", actions)
	}
	if actions[0].NormX != 719 || actions[0].NormY != 623 {
		t.Fatalf("expected click around the 赞同数 element, got %+v", actions[0])
	}
}

func TestGroundingAwareDefinitions(t *testing.T) {
	registry := NewRegistry(ClickTool{}, ScrollTool{}, ObserveTool{})
	plain := registry.Definitions()
	grounded := registry.Definitions(DefinitionOptions{Grounding: true})
	if len(plain) != len(grounded) {
		t.Fatalf("definition counts differ")
	}
	var plainClick, groundedClick, plainScroll, groundedScroll string
	for _, def := range plain {
		if def.Name == "click" {
			plainClick = def.Description
		}
		if def.Name == "scroll" {
			plainScroll = def.Description
		}
	}
	for _, def := range grounded {
		if def.Name == "click" {
			groundedClick = def.Description
		}
		if def.Name == "scroll" {
			groundedScroll = def.Description
		}
	}
	if !strings.Contains(groundedClick, "use target.query") || !strings.Contains(groundedScroll, "use target.query") {
		t.Fatalf("grounding descriptions missing preference: %q %q", groundedClick, groundedScroll)
	}
	if strings.Contains(plainClick, "use target.query") || strings.Contains(plainScroll, "use target.query") {
		t.Fatalf("plain descriptions should not prefer query: %q %q", plainClick, plainScroll)
	}
}

func TestRequireQueryDefinitionsAndValidation(t *testing.T) {
	registry := NewRegistry(ClickTool{}, ScrollTool{}, DragTool{})
	registry.SetDefinitionOptions(DefinitionOptions{Grounding: true, GroundingRequireQuery: true})
	for _, def := range registry.Definitions() {
		if def.Name != "click" && def.Name != "scroll" && def.Name != "drag" {
			continue
		}
		var target map[string]any
		if def.Name == "drag" {
			target, _ = def.InputSchema["properties"].(map[string]any)["from"].(map[string]any)
		} else {
			target, _ = def.InputSchema["properties"].(map[string]any)["target"].(map[string]any)
		}
		props, _ := target["properties"].(map[string]any)
		if _, ok := props["query"]; !ok {
			t.Fatalf("%s require mode missing query property", def.Name)
		}
		if _, ok := props["point"]; ok {
			t.Fatalf("%s require mode must not expose point", def.Name)
		}
		if _, ok := props["bounds"]; ok {
			t.Fatalf("%s require mode must not expose bounds", def.Name)
		}
	}
	if err := registry.ValidateCall(model.ToolCall{Name: "click", Input: json.RawMessage(`{"target":{"query":"Launch button"}}`)}); err != nil {
		t.Fatalf("query target rejected: %v", err)
	}
	if err := registry.ValidateCall(model.ToolCall{Name: "click", Input: json.RawMessage(`{"target":{"point":{"x":100,"y":200}}}`)}); err == nil {
		t.Fatal("point target should be rejected in require mode")
	}
}

func TestSchemaAcceptsTargetAndLegacyAndScrollDragTargets(t *testing.T) {
	registry := NewRegistry(ClickTool{}, ScrollTool{}, DragTool{})
	valid := []model.ToolCall{
		{Name: "click", Input: json.RawMessage(`{"target":{"point":{"x":100,"y":200}}}`)},
		{Name: "scroll", Input: json.RawMessage(`{"target":{"bounds":{"x":0,"y":0,"width":100,"height":100}},"direction":"down"}`)},
		{Name: "drag", Input: json.RawMessage(`{"from":{"point":{"x":100,"y":100}},"to":{"point":{"x":200,"y":200}}}`)},
	}
	for _, call := range valid {
		if err := registry.ValidateCall(call); err != nil {
			t.Errorf("valid call %s %s rejected: %v", call.Name, call.Input, err)
		}
	}
	invalid := []model.ToolCall{
		{Name: "click", Input: json.RawMessage(`{}`)},
		{Name: "click", Input: json.RawMessage(`{"x":100,"y":200}`)},
		{Name: "click", Input: json.RawMessage(`{"target":{"point":{"x":100}}}`)},
		{Name: "scroll", Input: json.RawMessage(`{"target":{"point":{"x":100,"y":200}}}`)},
		{Name: "drag", Input: json.RawMessage(`{"from":{"point":{"x":100,"y":100}}}`)},
	}
	for _, call := range invalid {
		if err := registry.ValidateCall(call); err == nil {
			t.Errorf("invalid call %s %s was accepted", call.Name, call.Input)
		}
	}
}

type fakeGrounder struct {
	err error
}

func (f fakeGrounder) Locate(context.Context, grounding.Request) (grounding.Result, error) {
	return grounding.Result{}, f.err
}

type recordingGrounder struct {
	calls   int
	request grounding.Request
	result  grounding.Result
	err     error
}

func (g *recordingGrounder) Locate(_ context.Context, req grounding.Request) (grounding.Result, error) {
	g.calls++
	g.request = req
	return g.result, g.err
}

func TestInvalidArgumentsDoNotInvokeGrounder(t *testing.T) {
	env, bridge := observedEnv(t)
	grounder := &recordingGrounder{result: grounding.Result{NormX: 500, NormY: 500, Confidence: 0.9, Label: "Save button"}}
	env.Grounder = grounder

	cases := []struct {
		name    string
		tool    Tool
		input   string
		wantErr string
	}{
		{"click bad button", ClickTool{}, `{"target":{"query":"Save button"},"button":"back"}`, "unsupported button"},
		{"click bad count", ClickTool{}, `{"target":{"query":"Save button"},"count":3}`, "count must be 1 or 2"},
		{"scroll bad direction", ScrollTool{}, `{"target":{"query":"Save button"},"direction":"diagonal"}`, "unsupported scroll direction"},
		{"scroll bad amount", ScrollTool{}, `{"target":{"query":"Save button"},"direction":"down","amount":11}`, "amount must be between 1 and 10"},
		{"drag bad button", DragTool{}, `{"from":{"query":"Save button"},"to":{"query":"Cancel button"},"button":"back"}`, "unsupported button"},
		{"drag bad duration", DragTool{}, `{"from":{"query":"Save button"},"to":{"query":"Cancel button"},"duration_ms":10}`, "duration_ms must be between 50 and 5000"},
	}
	for _, tc := range cases {
		result := tc.tool.Execute(context.Background(), model.ToolCall{Name: tc.tool.Name(), Input: json.RawMessage(tc.input)}, env)
		if result.OK || !strings.Contains(result.Error, tc.wantErr) {
			t.Errorf("%s: expected error containing %q, got %+v", tc.name, tc.wantErr, result)
		}
	}
	if grounder.calls != 0 {
		t.Fatalf("grounder invoked %d times for invalid arguments, want 0", grounder.calls)
	}
	if len(bridge.Actions()) != 0 {
		t.Fatalf("invalid arguments executed actions: %+v", bridge.Actions())
	}
}

func floatPtr(v float64) *float64 { return &v }
