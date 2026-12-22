package tools

import (
	"context"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const maxActSteps = 8

// ActTool is a model-facing batch envelope. The live ToolBridge expands each
// step into a normal tool call so policy, approval, target checks and
// verification run per step. Execute is a defensive fallback for callers that
// bypass the bridge.
type ActTool struct{}

func (ActTool) Name() string { return "act" }

func (ActTool) Description() string {
	return "Execute 1-8 desktop tools in order in one call. Each step is {tool, input}; every step still goes through policy, approval, target verification and post-action verification. Stops on the first failed step. Use for short sequences (for example focus a field, type, press enter); observe again when a step changes the screen and the next step needs new coordinates."
}

func (ActTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"steps": map[string]any{
				"type":     "array",
				"minItems": 1,
				"maxItems": maxActSteps,
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"tool":  map[string]any{"type": "string", "maxLength": 40},
						"input": map[string]any{"type": "object"},
					},
					"required":             []string{"tool", "input"},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"steps"},
		"additionalProperties": false,
	}
}

func (ActTool) Idempotent() bool { return false }

func (ActTool) Execute(_ context.Context, _ model.ToolCall, _ ToolEnv) ToolResult {
	return ToolResult{OK: false, Status: StatusRejected, Error: "act is only available through the live tool bridge"}
}
