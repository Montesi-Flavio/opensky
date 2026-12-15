package tools

import (
	"context"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

type FailTool struct{}

type failInput struct {
	Reason string `json:"reason"`
}

func (FailTool) Name() string {
	return "fail"
}

func (FailTool) Description() string {
	return "Mark the task as failed when it cannot be completed, with a short reason."
}

func (FailTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"reason": map[string]any{"type": "string"},
		},
		"required":             []string{"reason"},
		"additionalProperties": false,
	}
}

func (FailTool) Idempotent() bool {
	return true
}

func (FailTool) Execute(ctx context.Context, call model.ToolCall, _ ToolEnv) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	var in failInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return ToolResult{OK: false, Error: "reason is required"}
	}
	return ToolResult{
		OK:           false,
		Text:         "task failed",
		Error:        reason,
		Terminal:     true,
		FinishReason: "failed",
	}
}
