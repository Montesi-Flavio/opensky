package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	DefaultActionSettle    = 150 * time.Millisecond
	DefaultActionSettleMax = 1200 * time.Millisecond
	actionWaitPoll         = 100 * time.Millisecond
	actionWaitStabilize    = 100 * time.Millisecond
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

// opensWindow reports whether action needs no window to act in.
func opensWindow(action desktop.Action) bool {
	return action.Type == "open_app" || action.Type == "open_url"
}

func onBareDesktop(ctx context.Context, env ToolEnv) bool {
	if env.Desktop == nil {
		return false
	}
	_, err := env.Desktop.ActiveWindow(ctx)
	return errors.Is(err, desktop.ErrNoAppWindow)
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
	if err != nil && !(opensWindow(action) && onBareDesktop(ctx, env)) {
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
	var baselineImage image.Image
	if env.State != nil {
		baseline = env.State.Thumbnail()
		baselineImage = env.State.Image()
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

	if env.afterExecute != nil {
		env.afterExecute(ctx)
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

	outcome, err := capturePostAction(ctx, env, baseline, baselineImage, settle)
	if err != nil {
		if ctx.Err() != nil {
			return ToolResult{
				OK:     true,
				Text:   fmt.Sprintf("%s Action executed, but post-action observation was canceled.", actionDescription),
				Window: &window,
			}
		}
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
		Image:      outcome.Image,
		CapturedAt: time.Now().UTC(),
	}
	toolResult := ToolResult{
		OK:       true,
		Text:     fmt.Sprintf("%s Observed frame %s.", actionDescription, outcome.Frame.ID),
		Frame:    &outcome.Frame,
		Window:   &outcome.Window,
		Snapshot: &snapshot,
	}
	// Refresh the accessibility element table for the post-action frame. A
	// fresh table lets the model target controls with element_id instead of
	// guessing coordinates or falling back to a visual grounder. The table
	// quotes the screen, so it is left out when the user does not share it.
	if env.State != nil {
		env.State.SetElements(outcome.Frame.ID, nil)
		if !env.ScreenHidden {
			if elements, ok := inspectElements(ctx, env, outcome.Window); ok && len(elements) > 0 {
				env.State.SetElements(outcome.Frame.ID, elements)
				toolResult.Elements = actionElementInfoList(elements, outcome.Window)
			}
		}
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

func capturePostAction(
	ctx context.Context,
	env ToolEnv,
	baseline *desktop.Thumbnail,
	baselineImage image.Image,
	settle time.Duration,
) (captureOutcome, error) {
	if env.SettleMax <= settle {
		return captureFrameWithBaseline(ctx, env, baseline)
	}
	if baseline == nil && baselineImage == nil {
		capture, thumb, err := captureDesktop(ctx, env)
		if err != nil {
			return captureOutcome{}, err
		}
		return savePostActionCapture(env, capture, thumb, nil)
	}
	deadline := time.Now().Add(env.SettleMax - settle)
	for {
		capture, thumb, err := captureDesktop(ctx, env)
		if err != nil {
			return captureOutcome{}, err
		}
		changed := postActionChanged(baseline, baselineImage, thumb, capture)
		if changed {
			remaining := time.Until(deadline)
			if remaining > 0 {
				stabilize := actionWaitStabilize
				if remaining < stabilize {
					stabilize = remaining
				}
				if err := sleepContext(ctx, stabilize); err != nil {
					return captureOutcome{}, err
				}
				finalCapture, finalThumb, err := captureDesktop(ctx, env)
				if err == nil {
					capture, thumb = finalCapture, finalThumb
				}
			}
			return savePostActionCapture(env, capture, thumb, baseline)
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return savePostActionCapture(env, capture, thumb, baseline)
		}
		wait := actionWaitPoll
		if remaining < wait {
			wait = remaining
		}
		if err := sleepContext(ctx, wait); err != nil {
			return captureOutcome{}, err
		}
	}
}

func postActionChanged(baseline *desktop.Thumbnail, baselineImage image.Image, current desktop.Thumbnail, capture desktop.CaptureResult) bool {
	if baseline != nil {
		diff := desktop.CompareThumbnails(*baseline, current, desktop.DefaultDiffOptions())
		return diff.Changed
	}
	if baselineImage != nil && capture.Image != nil {
		win := capture.Window
		diff := desktop.CompareImageRegions(baselineImage, capture.Image, win, win, nil, desktop.DefaultRegionDiffOptions())
		return diff.Comparable && diff.Changed
	}
	return false
}

func savePostActionCapture(
	env ToolEnv,
	capture desktop.CaptureResult,
	thumb desktop.Thumbnail,
	baseline *desktop.Thumbnail,
) (captureOutcome, error) {
	var diff *desktop.DiffResult
	if baseline != nil {
		result := desktop.CompareThumbnails(*baseline, thumb, desktop.DefaultDiffOptions())
		diff = &result
	}
	window, frame, err := saveCapture(env, capture, thumb, diff)
	if err != nil {
		return captureOutcome{}, err
	}
	return captureOutcome{
		Window: window,
		Frame:  frame,
		Thumb:  thumb,
		Diff:   diff,
		Image:  capture.Image,
	}, nil
}

func focusResolvedTarget(ctx context.Context, env ToolEnv, resolved ResolvedTarget, window desktop.WindowInfo) error {
	if env.Desktop == nil {
		return errors.New("desktop bridge is not configured")
	}
	if resolved.Element != nil && resolved.Element.Focused {
		// A click could only do harm: move the caret, press the button.
		return nil
	}
	result, err := env.Desktop.Execute(ctx, desktop.Action{
		Type:       "click",
		WindowID:   window.ID,
		NormX:      resolved.NormX,
		NormY:      resolved.NormY,
		Button:     "left",
		Count:      1,
		DurationMs: PointerGlideDurationMs,
	})
	if err != nil {
		return err
	}
	if !result.OK {
		if strings.TrimSpace(result.Message) != "" {
			return errors.New(result.Message)
		}
		return errors.New("focus click failed")
	}
	delay := env.SettleDelay
	if delay > 100*time.Millisecond {
		delay = 100 * time.Millisecond
	}
	if delay > 0 {
		return sleepContext(ctx, delay)
	}
	return nil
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
		return "Click a visible target. Prefer target.element_id when the latest observe returned an element table; otherwise a grounding model is active and target.query is required: provide the control's visible label copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\") and let the harness locate it; point/bounds are not available in this mode. If the target is absent or ambiguous, call ask_clarification or explain without acting. After clicking, inspect the returned frame and verification verdict before deciding the next step."
	}
	if opts.Grounding {
		return "Click a visible target. Prefer target.element_id when the latest observe returned an element table. Otherwise use target.query with the control's visible label copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\") for any labeled control and let the harness locate it; do not estimate target.point coordinates for a labeled target. Use target.point with normalized 0-1000 coordinates or target.bounds with desktop pixels only when the target is unlabeled or you already know the exact position. If the target is absent, obscured or ambiguous, call ask_clarification or explain without acting; never guess its position. After clicking, inspect the returned frame and verification verdict before deciding the next step."
	}
	return "Click a visible target. Prefer target.element_id when the latest observe returned an element table; otherwise use target.point with normalized 0-1000 coordinates from the latest frame, or target.bounds with desktop pixels; target.query requires a configured grounding model. If the target is absent, obscured or ambiguous, call ask_clarification or explain without acting; never guess its position. After clicking, inspect the returned frame and verification verdict before deciding the next step."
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
	if err := checkNotWholeList(env, resolved); err != nil {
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
		if result.TargetROI == nil {
			result.TargetROI = resolved.CheckRect
		}
		result.Target = targetOutcome(resolved)
	}
	return result
}

type TypeTool struct{}

type typeInput struct {
	Text   *string `json:"text"`
	Target *Target `json:"target,omitempty"`
}

func (TypeTool) Name() string {
	return "type"
}

func (TypeTool) Description() string {
	return "Type text into the focused control of the active window. If target is provided, focus that element/point first, then type. Returns a new observation frame."
}

func (TypeTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"text":   map[string]any{"type": "string"},
			"target": targetSchema(DefinitionOptions{}),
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
	var resolved *ResolvedTarget
	if in.Target != nil {
		r, err := resolveToolTarget(ctx, in.Target, nil, nil, env)
		if err != nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
		}
		window, err := validateActiveObservation(ctx, env)
		if err != nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
		}
		if err := focusResolvedTarget(ctx, env, r, window); err != nil {
			return ToolResult{OK: false, Status: StatusFailed, Error: "focus target: " + err.Error()}
		}
		resolved = &r
	}
	description := fmt.Sprintf("Typed %d characters.", utf8.RuneCountInString(text))
	var check typedTextCheck
	readBack := startTypedTextCheck(ctx, env, text)
	if readBack.focusedElsewhere(resolved) {
		return ToolResult{OK: false, Status: StatusRejected, Error: fmt.Sprintf(
			"nothing was typed: the focus is on a %s, not on the text field, probably because a popup opened. Call observe, close the popup, then type again", readBack.before.Role)}
	}
	shown := startShownTextCheck(ctx, env, readBack)
	if readBack != nil {
		// Before the capture, so that the frame shows the finished text.
		env.afterExecute = func(ctx context.Context) { check = readBack.check(ctx) }
	}
	result := executeAndObserveReported(ctx, env, desktop.Action{
		Type: "type",
		Text: text,
	}, description, ActionReport{Text: text})
	check.apply(&result)
	shown.report(ctx, &result)
	if result.OK && resolved != nil {
		result.TargetROI = resolved.ROI
		if result.TargetROI == nil {
			result.TargetROI = resolved.CheckRect
		}
		result.Target = targetOutcome(*resolved)
	}
	return result
}

type PressTool struct{}

type pressInput struct {
	Keys   []string `json:"keys"`
	Target *Target  `json:"target,omitempty"`
}

func (PressTool) Name() string {
	return "press"
}

func (PressTool) Description() string {
	return "Press a key or key chord in the active window, for example [\"ctrl\",\"c\"]. If target is provided, focus that element/point first, then press. Use [\"pageup\"] or [\"pagedown\"] to scroll about one page, or [\"end\"]/ [\"home\"] to jump to the bottom or top. Returns a new observation frame."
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
			"target": targetSchema(DefinitionOptions{}),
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
	var resolved *ResolvedTarget
	if in.Target != nil {
		r, err := resolveToolTarget(ctx, in.Target, nil, nil, env)
		if err != nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
		}
		window, err := validateActiveObservation(ctx, env)
		if err != nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
		}
		if err := focusResolvedTarget(ctx, env, r, window); err != nil {
			return ToolResult{OK: false, Status: StatusFailed, Error: "focus target: " + err.Error()}
		}
		resolved = &r
	}
	description := fmt.Sprintf("Pressed %s.", strings.Join(keys, "+"))
	var shown *shownTextReader
	if len(keys) == 1 && (keys[0] == "enter" || keys[0] == "return") {
		shown = startShownTextCheck(ctx, env, startTypedTextCheck(ctx, env, ""))
	}
	result := executeAndObserveReported(ctx, env, desktop.Action{
		Type: "press",
		Keys: keys,
	}, description, ActionReport{Keys: append([]string(nil), keys...)})
	shown.report(ctx, &result)
	if result.OK && resolved != nil {
		result.TargetROI = resolved.ROI
		if result.TargetROI == nil {
			result.TargetROI = resolved.CheckRect
		}
		result.Target = targetOutcome(*resolved)
	}
	return result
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
		return "Scroll a target in the active window. A grounding model is active and target.query is required: provide a short 2-4 word visible label (for example, \"scroll area\") and let the grounding model locate it; point/bounds are not available in this mode. amount is wheel notches (1-10; about one page is 10 notches). Repeat until the requested distance is covered, or use press [\"pageup\"]/[\"pagedown\"] for whole pages and [\"end\"]/[\"home\"] for top/bottom. If scrolling is ambiguous or the target is not visible, call ask_clarification or explain without acting. Inspect the returned frame and verification verdict before scrolling again."
	}
	if opts.Grounding {
		return "Scroll a target in the active window. For scrolling a whole page or a main pane, ALWAYS use target.point with normalized 0-1000 coordinates near its center (for example {\"x\":500,\"y\":500}, or {\"x\":250,\"y\":500} for the left half of a split window); this is immediate and avoids a slow grounding call. A grounding model is configured: use target.query only for a specific small labeled scrollable control or pane when you are unsure where it is. Use target.bounds (desktop pixels) only when the position is already known. amount is wheel notches (1-10; about one page is 10 notches). Repeat until the requested distance is covered, or use press [\"pageup\"]/[\"pagedown\"] for whole pages and [\"end\"]/[\"home\"] for top/bottom. If scrolling is ambiguous or the target is not visible, call ask_clarification or explain without acting. Inspect the returned frame and verification verdict before scrolling again."
	}
	return "Scroll a target in the active window. Prefer target.element_id for a listed scrollable control, otherwise use target.point (normalized 0-1000) near the page center or target.bounds (desktop pixels); target.query is a fallback and requires a configured grounding model. amount is wheel notches (1-10; about one page is 10 notches). Repeat until the requested distance is covered, or use press [\"pageup\"]/[\"pagedown\"] for whole pages and [\"end\"]/[\"home\"] for top/bottom. If scrolling is ambiguous or the target is not visible, call ask_clarification or explain without acting. Inspect the returned frame and verification verdict before scrolling again."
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
	env.anyContent = true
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
