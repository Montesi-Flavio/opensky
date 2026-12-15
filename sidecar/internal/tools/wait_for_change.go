package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	defaultWaitTimeoutMs = 3000
	minWaitTimeoutMs     = 100
	maxWaitTimeoutMs     = 30000
	defaultWaitThreshold = 0.001
	minWaitThreshold     = 0.001
	maxWaitThreshold     = 0.2
	waitPollInterval     = 250 * time.Millisecond
)

type WaitForChangeTool struct{}

type waitForChangeInput struct {
	TimeoutMs *int     `json:"timeout_ms"`
	Threshold *float64 `json:"threshold"`
}

func (WaitForChangeTool) Name() string {
	return "wait_for_change"
}

func (WaitForChangeTool) Description() string {
	return "Wait until the active window changes visibly, or until timeout. Returns a new observation frame when a change is detected."
}

func (WaitForChangeTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"timeout_ms": map[string]any{
				"type":    "integer",
				"minimum": minWaitTimeoutMs,
				"maximum": maxWaitTimeoutMs,
				"default": defaultWaitTimeoutMs,
			},
			"threshold": map[string]any{
				"type":    "number",
				"minimum": minWaitThreshold,
				"maximum": maxWaitThreshold,
				"default": defaultWaitThreshold,
			},
		},
		"additionalProperties": false,
	}
}

func (WaitForChangeTool) Idempotent() bool {
	return true
}

func (WaitForChangeTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if env.Desktop == nil {
		return ToolResult{OK: false, Error: "desktop bridge is not configured"}
	}
	if env.Frames == nil {
		return ToolResult{OK: false, Error: "frame store is not configured"}
	}

	var in waitForChangeInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	timeoutMs := defaultWaitTimeoutMs
	if in.TimeoutMs != nil {
		timeoutMs = *in.TimeoutMs
	}
	if timeoutMs < minWaitTimeoutMs || timeoutMs > maxWaitTimeoutMs {
		return ToolResult{OK: false, Error: fmt.Sprintf("timeout_ms must be between %d and %d", minWaitTimeoutMs, maxWaitTimeoutMs)}
	}
	threshold := defaultWaitThreshold
	if in.Threshold != nil {
		threshold = *in.Threshold
	}
	if threshold < minWaitThreshold || threshold > maxWaitThreshold {
		return ToolResult{OK: false, Error: fmt.Sprintf("threshold must be between %g and %g", minWaitThreshold, maxWaitThreshold)}
	}

	opts := desktop.DefaultDiffOptions()
	opts.ChangeThreshold = threshold

	var baseline *desktop.Thumbnail
	if env.State != nil {
		baseline = env.State.Thumbnail()
	}
	if baseline == nil {
		outcome, err := captureFrame(ctx, env)
		if err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
		baseline = &outcome.Thumb
	}

	timeout := time.Duration(timeoutMs) * time.Millisecond
	deadline := time.Now().Add(timeout)
	lastRatio := 0.0

	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		wait := waitPollInterval
		if remaining < wait {
			wait = remaining
		}
		if err := sleepContext(ctx, wait); err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}

		capture, thumb, err := captureDesktop(ctx, env)
		if err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
		diff := desktop.CompareThumbnails(*baseline, thumb, opts)
		lastRatio = diff.Ratio
		if diff.Changed {
			window, frame, err := saveCapture(env, capture, thumb, &diff)
			if err != nil {
				return ToolResult{OK: false, Error: err.Error()}
			}
			changed := true
			return ToolResult{
				OK:          true,
				Text:        fmt.Sprintf("Screen changed (%.2f%%); observed frame %s.", diff.Ratio*100, frame.ID),
				Frame:       &frame,
				Window:      &window,
				Changed:     &changed,
				ChangeRatio: diff.Ratio,
			}
		}
		if !time.Now().Before(deadline) {
			break
		}
	}

	changed := false
	return ToolResult{
		OK:          true,
		Text:        fmt.Sprintf("No visible change detected within %dms.", timeoutMs),
		Changed:     &changed,
		ChangeRatio: lastRatio,
	}
}
