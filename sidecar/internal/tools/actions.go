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

const DefaultActionSettle = 150 * time.Millisecond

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
	return executeAndObserveWithDelay(ctx, env, action, actionDescription, env.SettleDelay)
}

func executeAndObserveWithDelay(
	ctx context.Context,
	env ToolEnv,
	action desktop.Action,
	actionDescription string,
	settle time.Duration,
) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	window, err := validateActiveObservation(ctx, env)
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}

	action.WindowID = window.ID
	result, err := env.Desktop.Execute(ctx, action)
	if err != nil {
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

	outcome, err := captureFrame(ctx, env)
	if err != nil {
		return ToolResult{
			OK:     true,
			Text:   fmt.Sprintf("%s Action executed, but post-action observation failed: %v", actionDescription, err),
			Window: &window,
		}
	}
	toolResult := ToolResult{
		OK:     true,
		Text:   fmt.Sprintf("%s Observed frame %s.", actionDescription, outcome.Frame.ID),
		Frame:  &outcome.Frame,
		Window: &outcome.Window,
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
	X      *float64 `json:"x"`
	Y      *float64 `json:"y"`
	Button string   `json:"button"`
	Count  *int     `json:"count"`
}

func (ClickTool) Name() string {
	return "click"
}

func (ClickTool) Description() string {
	return "Click in the active window using normalized 0-1000 coordinates relative to the latest observed frame. Returns a new observation frame."
}

func (ClickTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"x": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"y": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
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
		},
		"required":             []string{"x", "y"},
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
	if in.X == nil || in.Y == nil {
		return ToolResult{OK: false, Error: "x and y are required"}
	}
	normX, err := normalizedCoordinate(*in.X, "x")
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	normY, err := normalizedCoordinate(*in.Y, "y")
	if err != nil {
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

	verb := "Clicked"
	if count == 2 {
		verb = "Double-clicked"
	}
	description := fmt.Sprintf("%s %s at (%d, %d).", verb, button, normX, normY)
	return executeAndObserve(ctx, env, desktop.Action{
		Type:   "click",
		NormX:  normX,
		NormY:  normY,
		Button: button,
		Count:  count,
	}, description)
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
	return executeAndObserve(ctx, env, desktop.Action{
		Type: "type",
		Text: text,
	}, description)
}

type PressTool struct{}

type pressInput struct {
	Keys []string `json:"keys"`
}

func (PressTool) Name() string {
	return "press"
}

func (PressTool) Description() string {
	return "Press a key or key chord in the active window, for example [\"ctrl\",\"c\"]. Returns a new observation frame."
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
	return executeAndObserve(ctx, env, desktop.Action{
		Type: "press",
		Keys: keys,
	}, description)
}

type ScrollTool struct{}

type scrollInput struct {
	X         *float64 `json:"x"`
	Y         *float64 `json:"y"`
	Direction string   `json:"direction"`
	Amount    *int     `json:"amount"`
}

func (ScrollTool) Name() string {
	return "scroll"
}

func (ScrollTool) Description() string {
	return "Scroll at normalized 0-1000 coordinates inside the active window. Returns a new observation frame."
}

func (ScrollTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"x": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"y": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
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
		},
		"required":             []string{"x", "y", "direction"},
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
	if in.X == nil || in.Y == nil {
		return ToolResult{OK: false, Error: "x and y are required"}
	}
	normX, err := normalizedCoordinate(*in.X, "x")
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	normY, err := normalizedCoordinate(*in.Y, "y")
	if err != nil {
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
	description := fmt.Sprintf("Scrolled %s by %d at (%d, %d).", direction, amount, normX, normY)
	return executeAndObserve(ctx, env, desktop.Action{
		Type:      "scroll",
		NormX:     normX,
		NormY:     normY,
		Direction: direction,
		Amount:    amount,
	}, description)
}
