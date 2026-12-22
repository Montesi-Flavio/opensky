package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

type ListWindowsTool struct{}

func (ListWindowsTool) Name() string { return "list_windows" }

func (ListWindowsTool) Description() string {
	return "List top-level application windows with their window_id and title. Use focus_window to switch to one."
}

func (ListWindowsTool) InputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{},
		"additionalProperties": false,
	}
}

func (ListWindowsTool) Idempotent() bool { return true }

func (ListWindowsTool) Execute(ctx context.Context, _ model.ToolCall, env ToolEnv) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if env.Desktop == nil {
		return ToolResult{OK: false, Error: "desktop bridge is not configured"}
	}
	var windows []desktop.WindowInfo
	if lister, ok := env.Desktop.(desktop.WindowLister); ok {
		list, err := lister.ListWindows(ctx)
		if err != nil {
			return ToolResult{OK: false, Error: fmt.Sprintf("list windows: %v", err)}
		}
		windows = list
	} else if active, err := env.Desktop.ActiveWindow(ctx); err == nil {
		windows = []desktop.WindowInfo{active}
	}
	if len(windows) > 50 {
		windows = windows[:50]
	}
	var lines []string
	for _, w := range windows {
		title := strings.TrimSpace(w.Title)
		if title == "" {
			title = w.ProcessName
		}
		lines = append(lines, fmt.Sprintf("%s: %s", w.ID, title))
	}
	text := "No visible application windows."
	if len(lines) > 0 {
		text = "Windows: " + strings.Join(lines, "; ")
	}
	return ToolResult{OK: true, Text: text, Windows: windows}
}

type FocusWindowTool struct{}

type focusWindowInput struct {
	WindowID string `json:"window_id,omitempty"`
	Title    string `json:"title,omitempty"`
}

func (FocusWindowTool) Name() string { return "focus_window" }

func (FocusWindowTool) Description() string {
	return "Bring a top-level window to the front by window_id (preferred, from list_windows) or a unique title substring. Returns a fresh observation frame."
}

func (FocusWindowTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"window_id": map[string]any{
				"type":        "string",
				"maxLength":   64,
				"description": "Window id from list_windows or observe.",
			},
			"title": map[string]any{
				"type":        "string",
				"maxLength":   200,
				"description": "Unique title substring; requires window enumeration on the platform.",
			},
		},
		"additionalProperties": false,
	}
}

func (FocusWindowTool) Idempotent() bool { return false }

func (FocusWindowTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in focusWindowInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if env.Desktop == nil {
		return ToolResult{OK: false, Error: "desktop bridge is not configured"}
	}
	windowID := strings.TrimSpace(in.WindowID)
	title := strings.TrimSpace(in.Title)
	if windowID == "" && title == "" {
		return ToolResult{OK: false, Status: StatusRejected, Error: "window_id or title is required"}
	}
	if windowID == "" {
		lister, ok := env.Desktop.(desktop.WindowLister)
		if !ok {
			return ToolResult{OK: false, Status: StatusRejected, Error: "title lookup is unavailable on this platform; call list_windows for a window_id"}
		}
		windows, err := lister.ListWindows(ctx)
		if err != nil {
			return ToolResult{OK: false, Error: fmt.Sprintf("list windows: %v", err)}
		}
		var matches []desktop.WindowInfo
		needle := strings.ToLower(title)
		for _, w := range windows {
			if strings.Contains(strings.ToLower(w.Title), needle) || strings.Contains(strings.ToLower(w.ProcessName), needle) {
				matches = append(matches, w)
			}
		}
		if len(matches) == 0 {
			return ToolResult{OK: false, Status: StatusRejected, Error: fmt.Sprintf("no window title matches %q", title)}
		}
		if len(matches) > 1 {
			var ids []string
			for _, w := range matches {
				ids = append(ids, fmt.Sprintf("%s (%s)", w.ID, w.Title))
			}
			return ToolResult{OK: false, Status: StatusRejected, Error: fmt.Sprintf("title %q is ambiguous; use window_id: %s", title, strings.Join(ids, ", "))}
		}
		windowID = matches[0].ID
	}
	return focusAndObserve(ctx, env, windowID, min(env.SettleDelay, 200*time.Millisecond))
}

// focusAndObserve brings a window to the front and observes it after delay.
func focusAndObserve(ctx context.Context, env ToolEnv, windowID string, delay time.Duration) ToolResult {
	if err := env.Desktop.FocusWindow(ctx, windowID); err != nil {
		return ToolResult{OK: false, Error: fmt.Sprintf("focus window: %v", err)}
	}
	if env.Frames == nil {
		active, _ := env.Desktop.ActiveWindow(ctx)
		return ToolResult{OK: true, Text: fmt.Sprintf("Focused window %s.", active.ID), Window: &active}
	}
	// Give the compositor a moment to raise the window before observing it.
	if delay > 0 {
		if err := sleepContext(ctx, delay); err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
	}
	outcome, err := captureFrame(ctx, env)
	if err != nil {
		return ToolResult{OK: true, Text: fmt.Sprintf("Focused window %s, but post-focus observation failed: %v", windowID, err)}
	}
	snapshot := desktop.ObservationSnapshot{
		Window:     outcome.Window,
		Frame:      outcome.Frame,
		Thumbnail:  outcome.Thumb,
		Image:      outcome.Image,
		CapturedAt: time.Now().UTC(),
	}
	titleText := strings.TrimSpace(outcome.Window.Title)
	if titleText == "" {
		titleText = outcome.Window.ID
	}
	return ToolResult{
		OK:       true,
		Text:     fmt.Sprintf("Focused window %q. Observed frame %s.", titleText, outcome.Frame.ID),
		Frame:    &outcome.Frame,
		Window:   &outcome.Window,
		Snapshot: &snapshot,
	}
}
