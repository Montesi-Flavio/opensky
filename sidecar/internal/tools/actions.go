package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	DefaultActionSettle = 150 * time.Millisecond
	// PointerGlideDurationMs is shared by the desktop cursor animation and the
	// overlay AI cursor animation so both finish together.
	PointerGlideDurationMs = 180
)

func decodeInput(call model.ToolCall, dst any) error {
	if len(call.Input) == 0 {
		return errors.New("input is required")
	}
	if err := json.Unmarshal(call.Input, dst); err != nil {
		return fmt.Errorf("invalid input: %v", err)
	}
	return nil
}

func normalizedCoordinate(value float64, field string) (int, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > desktop.MaxNormalizedCoordinate {
		return 0, fmt.Errorf("%s must be between 0 and 1000", field)
	}
	return int(math.Round(value)), nil
}

func validateActiveObservation(ctx context.Context, env ToolEnv) (desktop.WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return desktop.WindowInfo{}, err
	}
	if env.Desktop == nil {
		return desktop.WindowInfo{}, errors.New("desktop bridge is not configured")
	}
	if env.State == nil {
		return desktop.WindowInfo{}, errors.New("no current observation; call observe first")
	}
	observedWindow, observedFrame := env.State.Observation()
	if observedWindow == nil || observedFrame == nil {
		return desktop.WindowInfo{}, errors.New("no current observation; call observe first")
	}

	current, err := env.Desktop.ActiveWindow(ctx)
	if err != nil {
		return desktop.WindowInfo{}, fmt.Errorf("check active window: %w", err)
	}
	if current.ID != observedWindow.ID {
		return desktop.WindowInfo{}, fmt.Errorf("active window changed from %q to %q; call observe again before acting", observedWindow.ID, current.ID)
	}
	if current.Rect != observedWindow.Rect || current.DPIScale != observedWindow.DPIScale {
		return desktop.WindowInfo{}, errors.New("window geometry changed; call observe again before acting")
	}
	if observedFrame.WindowID != "" && observedFrame.WindowID != current.ID {
		return desktop.WindowInfo{}, errors.New("stale frame; call observe again before acting")
	}
	return current, nil
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func executeAndObserve(ctx context.Context, env ToolEnv, action desktop.Action, actionDescription string) ToolResult {
	return executeAndObserveWithDelay(ctx, env, action, actionDescription, env.SettleDelay, nil)
}

func executeAndObserveReported(
	ctx context.Context,
	env ToolEnv,
	action desktop.Action,
	actionDescription string,
	report ActionReport,
) ToolResult {
	return executeAndObserveWithDelay(ctx, env, action, actionDescription, env.SettleDelay, &report)
}

func executeAndObserveWithDelay(
	ctx context.Context,
	env ToolEnv,
	action desktop.Action,
	actionDescription string,
	settle time.Duration,
	report *ActionReport,
) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	window, err := validateActiveObservation(ctx, env)
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}

	if report != nil {
		rect := window.Rect
		report.WindowID = window.ID
		report.WindowRect = &rect
		if locator, ok := env.Desktop.(desktop.CursorLocator); ok {
			if cx, cy, ok := locator.CursorPosition(ctx); ok && window.Rect.Width > 1 && window.Rect.Height > 1 {
				normX := int(math.Round(float64(cx-window.Rect.X) * float64(desktop.MaxNormalizedCoordinate) / float64(window.Rect.Width-1)))
				normY := int(math.Round(float64(cy-window.Rect.Y) * float64(desktop.MaxNormalizedCoordinate) / float64(window.Rect.Height-1)))
				report.CursorStart = &ActionPoint{X: normX, Y: normY}
			}
		}
		env.reportAction(*report)
	}

	// Capture the pre-action baseline before execution so a concurrent frame
	// scheduler update cannot turn the post-action diff into a false no-change.
	var baseline *desktop.Thumbnail
	if env.State != nil {
		baseline = env.State.Thumbnail()
	}
	action.WindowID = window.ID
	result, err := env.Desktop.Execute(ctx, action)
	if err != nil {
		if errors.Is(err, desktop.ErrUserTakeover) {
			return ToolResult{
				OK:     false,
				Status: StatusCancelled,
				Error:  "cancelled: user took over input; stop and wait for the user's next instruction",
			}
		}
		return ToolResult{OK: false, Error: fmt.Sprintf("execute: %v", err)}
	}
	if !result.OK {
		message := result.Message
		if message == "" {
			message = "action failed"
		}
		return ToolResult{OK: false, Error: message}
	}

	if settle > 0 {
		if err := sleepContext(ctx, settle); err != nil {
			return ToolResult{
				OK:     true,
				Text:   fmt.Sprintf("%s Action executed, but post-action observation was canceled.", actionDescription),
				Window: &window,
			}
		}
	}

	outcome, err := captureFrameWithBaseline(ctx, env, baseline)
	if err != nil {
		return ToolResult{
			OK:     true,
			Text:   fmt.Sprintf("%s Action executed, but post-action observation failed: %v", actionDescription, err),
			Window: &window,
		}
	}
	snapshot := desktop.ObservationSnapshot{
		Window:     outcome.Window,
		Frame:      outcome.Frame,
		Thumbnail:  outcome.Thumb,
		CapturedAt: time.Now().UTC(),
	}
	toolResult := ToolResult{
		OK:       true,
		Text:     fmt.Sprintf("%s Observed frame %s.", actionDescription, outcome.Frame.ID),
		Frame:    &outcome.Frame,
		Window:   &outcome.Window,
		Snapshot: &snapshot,
	}
	if outcome.Diff != nil {
		changed := outcome.Diff.Changed
		toolResult.Changed = &changed
		toolResult.ChangeRatio = outcome.Diff.Ratio
		if !changed {
			toolResult.Text = fmt.Sprintf("%s Observed frame %s. No visible change detected.", actionDescription, outcome.Frame.ID)
		}
	}
	return toolResult
}

type ClickTool struct{}

type clickInput struct {
	Target         *Target  `json:"target"`
	X              *float64 `json:"x"`
	Y              *float64 `json:"y"`
	Button         string   `json:"button"`
	Count          *int     `json:"count"`
	ExpectedEffect string   `json:"expected_effect"`
}

func (ClickTool) Name() string {
	return "click"
}

func (ClickTool) Description() string {
	return (ClickTool{}).DescriptionWithOptions(DefinitionOptions{})
}

func (ClickTool) DescriptionWithOptions(opts DefinitionOptions) string {
	if opts.Grounding && opts.GroundingRequireQuery {
		return "Click a visible target. A grounding model is active and target.query is required: provide the target's visible label copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\") and let the harness locate it; point/bounds are not available in this mode. If the target is absent or ambiguous, call ask_clarification or explain without acting. After clicking, inspect the returned frame and verification verdict before deciding the next step."
	}
	if opts.Grounding {
		return "Click a visible target. A target locator is configured: use target.query with the control's visible label copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\") for any labeled control and let the harness locate it; do not estimate target.point coordinates for a labeled target. Use target.point with normalized 0-1000 coordinates or target.bounds with desktop pixels only when the target is unlabeled or you already know the exact position. If the target is absent, obscured or ambiguous, call ask_clarification or explain without acting; never guess its position. After clicking, inspect the returned frame and verification verdict before deciding the next step."
	}
	return "Click a visible target. Use target.point with normalized 0-1000 coordinates from the latest frame, or target.bounds with desktop pixels; target.query requires a configured grounding model. If the target is absent, obscured or ambiguous, call ask_clarification or explain without acting; never guess its position. After clicking, inspect the returned frame and verification verdict before deciding the next step."
}

func (ClickTool) InputSchema() map[string]any {
	return (ClickTool{}).InputSchemaWithOptions(DefinitionOptions{})
}

func (ClickTool) InputSchemaWithOptions(opts DefinitionOptions) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"target": targetSchema(opts),
			"button": map[string]any{
				"type":    "string",
				"enum":    []string{"left", "right", "middle"},
				"default": "left",
			},
			"count": map[string]any{
				"type":    "integer",
				"minimum": 1,
				"maximum": 2,
				"default": 1,
			},
			"expected_effect": map[string]any{
				"type":        "string",
				"maxLength":   300,
				"description": "Briefly describe the visible change expected after this click; used by the verifier.",
			},
		},
		"required":             []string{"target"},
		"additionalProperties": false,
	}
}

func (ClickTool) Idempotent() bool {
	return false
}

func (ClickTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in clickInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	button := strings.ToLower(strings.TrimSpace(in.Button))
	if button == "" {
		button = "left"
	}
	switch button {
	case "left", "right", "middle":
	default:
		return ToolResult{OK: false, Error: fmt.Sprintf("unsupported button %q", in.Button)}
	}

	count := 1
	if in.Count != nil {
		count = *in.Count
	}
	if count != 1 && count != 2 {
		return ToolResult{OK: false, Error: "count must be 1 or 2"}
	}

	resolved, err := resolveToolTarget(ctx, in.Target, in.X, in.Y, env)
	if err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	normX, normY := resolved.NormX, resolved.NormY

	verb := "Clicked"
	if count == 2 {
		verb = "Double-clicked"
	}
	description := fmt.Sprintf("%s %s at (%d, %d).", verb, button, normX, normY)
	action := desktop.Action{
		Type:       "click",
		NormX:      normX,
		NormY:      normY,
		Button:     button,
		Count:      count,
		DurationMs: PointerGlideDurationMs,
	}
	result := executeAndObserveReported(ctx, env, action, description, ActionReport{
		Target:     &ActionPoint{X: normX, Y: normY},
		Bounds:     resolved.Bounds,
		Button:     button,
		Count:      count,
		DurationMs: PointerGlideDurationMs,
	})
	if result.OK {
		result.TargetROI = resolved.ROI
		result.Target = targetOutcome(resolved)
	}
	return result
}

type TypeTool struct{}

type typeInput struct {
	Text *string `json:"text"`
}

func (TypeTool) Name() string {
	return "type"
}

func (TypeTool) Description() string {
	return "Type text into the focused control of the active window. Returns a new observation frame."
}

func (TypeTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"text": map[string]any{"type": "string"},
			"expected_effect": map[string]any{
				"type":        "string",
				"maxLength":   300,
				"description": "Briefly describe the visible change expected after typing; used by the verifier.",
			},
		},
		"required":             []string{"text"},
		"additionalProperties": false,
	}
}

func (TypeTool) Idempotent() bool {
	return false
}

func (TypeTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in typeInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if in.Text == nil || *in.Text == "" {
		return ToolResult{OK: false, Error: "text is required"}
	}
	text := *in.Text
	description := fmt.Sprintf("Typed %d characters.", utf8.RuneCountInString(text))
	return executeAndObserveReported(ctx, env, desktop.Action{
		Type: "type",
		Text: text,
	}, description, ActionReport{Text: text})
}

type PressTool struct{}

type pressInput struct {
	Keys []string `json:"keys"`
}

func (PressTool) Name() string {
	return "press"
}

func (PressTool) Description() string {
	return "Press a key or key chord in the active window, for example [\"ctrl\",\"c\"]. Use [\"end\"] or [\"home\"] to jump to the bottom or top of a scrollable page; if the page does not react, click its content first. Returns a new observation frame."
}

func (PressTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"keys": map[string]any{
				"type":     "array",
				"items":    map[string]any{"type": "string"},
				"minItems": 1,
				"maxItems": 5,
			},
			"expected_effect": map[string]any{
				"type":        "string",
				"maxLength":   300,
				"description": "Briefly describe the visible change expected after the key or shortcut; used by the verifier.",
			},
		},
		"required":             []string{"keys"},
		"additionalProperties": false,
	}
}

func (PressTool) Idempotent() bool {
	return false
}

func (PressTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in pressInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if len(in.Keys) < 1 || len(in.Keys) > 5 {
		return ToolResult{OK: false, Error: "keys must contain between 1 and 5 key names"}
	}
	keys := make([]string, 0, len(in.Keys))
	for _, key := range in.Keys {
		normalized := strings.ToLower(strings.TrimSpace(key))
		if normalized == "" {
			return ToolResult{OK: false, Error: "key names must not be empty"}
		}
		keys = append(keys, normalized)
	}
	description := fmt.Sprintf("Pressed %s.", strings.Join(keys, "+"))
	return executeAndObserveReported(ctx, env, desktop.Action{
		Type: "press",
		Keys: keys,
	}, description, ActionReport{Keys: append([]string(nil), keys...)})
}

type ScrollTool struct{}

type scrollInput struct {
	Target         *Target  `json:"target"`
	X              *float64 `json:"x"`
	Y              *float64 `json:"y"`
	Direction      string   `json:"direction"`
	Amount         *int     `json:"amount"`
	ExpectedEffect string   `json:"expected_effect"`
}

func (ScrollTool) Name() string {
	return "scroll"
}

func (ScrollTool) Description() string {
	return (ScrollTool{}).DescriptionWithOptions(DefinitionOptions{})
}

func (ScrollTool) DescriptionWithOptions(opts DefinitionOptions) string {
	if opts.Grounding && opts.GroundingRequireQuery {
		return "Scroll a target in the active window. A grounding model is active and target.query is required: provide a short 2-4 word visible label (for example, \"scroll area\") and let the grounding model locate it; point/bounds are not available in this mode. amount is wheel notches (1-10); repeat if more scrolling is needed, or press [\"end\"]/[\"home\"] to jump to the bottom/top of a page. If scrolling is ambiguous or the target is not visible, call ask_clarification or explain without acting. Inspect the returned frame and verification verdict before scrolling again."
	}
	if opts.Grounding {
		return "Scroll a target in the active window. For scrolling a whole page or a main pane, ALWAYS use target.point with normalized 0-1000 coordinates near its center (for example {\"x\":500,\"y\":500}, or {\"x\":250,\"y\":500} for the left half of a split window); this is immediate and avoids a slow grounding call. A grounding model is configured: use target.query only for a specific small labeled scrollable control or pane when you are unsure where it is. Use target.bounds (desktop pixels) only when the position is already known. amount is wheel notches (1-10); repeat if more scrolling is needed, or press [\"end\"]/[\"home\"] to jump to the bottom/top of a page. If scrolling is ambiguous or the target is not visible, call ask_clarification or explain without acting. Inspect the returned frame and verification verdict before scrolling again."
	}
	return "Scroll a target in the active window. Use target.point (normalized 0-1000) or target.bounds (desktop pixels); target.query requires a configured grounding model. amount is wheel notches (1-10); repeat if more scrolling is needed, or press [\"end\"]/[\"home\"] to jump to the bottom/top of a page. If scrolling is ambiguous or the target is not visible, call ask_clarification or explain without acting. Inspect the returned frame and verification verdict before scrolling again."
}

func (ScrollTool) InputSchema() map[string]any {
	return (ScrollTool{}).InputSchemaWithOptions(DefinitionOptions{})
}

func (ScrollTool) InputSchemaWithOptions(opts DefinitionOptions) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"target": targetSchema(opts),
			"direction": map[string]any{
				"type": "string",
				"enum": []string{"up", "down", "left", "right"},
			},
			"amount": map[string]any{
				"type":    "integer",
				"minimum": 1,
				"maximum": 10,
				"default": 3,
			},
			"expected_effect": map[string]any{
				"type":        "string",
				"maxLength":   300,
				"description": "Briefly describe the visible change expected after scrolling; used by the verifier.",
			},
		},
		"required":             []string{"target", "direction"},
		"additionalProperties": false,
	}
}

func (ScrollTool) Idempotent() bool {
	return false
}

func (ScrollTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in scrollInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	direction := strings.ToLower(strings.TrimSpace(in.Direction))
	switch direction {
	case "up", "down", "left", "right":
	default:
		return ToolResult{OK: false, Error: fmt.Sprintf("unsupported scroll direction %q", in.Direction)}
	}
	amount := 3
	if in.Amount != nil {
		amount = *in.Amount
	}
	if amount < 1 || amount > 10 {
		return ToolResult{OK: false, Error: "amount must be between 1 and 10"}
	}
	resolved, err := resolveToolTarget(ctx, in.Target, in.X, in.Y, env)
	if err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	normX, normY := resolved.NormX, resolved.NormY
	if resolved.Bounds != nil && env.State != nil {
		if window, _ := env.State.Observation(); window != nil {
			normX, normY = boundsCenterNormalized(*resolved.Bounds, window.Rect)
		}
	}
	description := fmt.Sprintf("Scrolled %s by %d at (%d, %d).", direction, amount, normX, normY)
	action := desktop.Action{
		Type:       "scroll",
		NormX:      normX,
		NormY:      normY,
		Direction:  direction,
		Amount:     amount,
		DurationMs: PointerGlideDurationMs,
	}
	result := executeAndObserveReported(ctx, env, action, description, ActionReport{
		Target:     &ActionPoint{X: normX, Y: normY},
		Bounds:     resolved.Bounds,
		Direction:  direction,
		Amount:     amount,
		DurationMs: PointerGlideDurationMs,
	})
	if result.OK {
		result.TargetROI = resolved.ROI
		result.Target = targetOutcome(resolved)
	}
	return result
}
