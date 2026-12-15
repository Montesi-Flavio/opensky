package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	maxPlanItems   = 12
	maxPlanItemLen = 200
)

type PlanTool struct{}

type planInput struct {
	Items []string `json:"items"`
}

func (PlanTool) Name() string {
	return "plan"
}

func (PlanTool) Description() string {
	return "Update the visible task plan with a short list of steps."
}

func (PlanTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"items": map[string]any{
				"type":     "array",
				"minItems": 1,
				"maxItems": maxPlanItems,
				"items": map[string]any{
					"type":      "string",
					"minLength": 1,
					"maxLength": maxPlanItemLen,
				},
			},
		},
		"required":             []string{"items"},
		"additionalProperties": false,
	}
}

func (PlanTool) Idempotent() bool {
	return true
}

func (PlanTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	var in planInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if len(in.Items) < 1 || len(in.Items) > maxPlanItems {
		return ToolResult{OK: false, Error: fmt.Sprintf("items must contain between 1 and %d entries", maxPlanItems)}
	}
	items := make([]string, 0, len(in.Items))
	for _, item := range in.Items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			return ToolResult{OK: false, Error: "plan items must not be empty"}
		}
		items = append(items, truncatePlanItem(trimmed, maxPlanItemLen))
	}
	if env.State != nil {
		env.State.SetPlan(items)
	}
	return ToolResult{
		OK:        true,
		Text:      fmt.Sprintf("Plan updated (%d items).", len(items)),
		PlanItems: items,
	}
}

func truncatePlanItem(text string, limit int) string {
	if limit <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
