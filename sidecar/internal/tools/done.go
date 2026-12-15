package tools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

type DoneTool struct{}

type doneInput struct {
	Summary string `json:"summary"`
}

func (DoneTool) Name() string {
	return "done"
}

func (DoneTool) Description() string {
	return "Mark the task as completed and return a concise summary."
}

func (DoneTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"summary": map[string]any{
				"type":        "string",
				"description": "Concise summary of what was accomplished.",
			},
		},
		"required":             []string{"summary"},
		"additionalProperties": false,
	}
}

func (DoneTool) Idempotent() bool {
	return true
}

func (DoneTool) Execute(ctx context.Context, call model.ToolCall, _ ToolEnv) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if len(call.Input) == 0 {
		return ToolResult{OK: false, Error: "summary is required"}
	}
	var in doneInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return ToolResult{OK: false, Error: "invalid done input: " + err.Error()}
	}
	summary := strings.TrimSpace(in.Summary)
	if summary == "" {
		return ToolResult{OK: false, Error: "summary is required"}
	}
	return ToolResult{
		OK:           true,
		Text:         "done",
		Terminal:     true,
		FinishReason: "done",
		Summary:      summary,
	}
}
