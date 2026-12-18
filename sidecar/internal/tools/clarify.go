package tools

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

// AskClarificationTool lets the model ask one concise question instead of
// guessing when the instruction, target, or intent is ambiguous.
type AskClarificationTool struct{}

type clarifyInput struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

func (AskClarificationTool) Name() string {
	return "ask_clarification"
}

func (AskClarificationTool) Description() string {
	return "Ask the user one concise clarifying question when the instruction, target, or intent is ambiguous or missing. Use this instead of guessing or acting. This tool only records the request: you must also speak the exact question to the user in your reply, then stop and wait for the answer."
}

func (AskClarificationTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question": map[string]any{
				"type":        "string",
				"maxLength":   300,
				"description": "One concise question for the user.",
			},
			"options": map[string]any{
				"type":        "array",
				"maxItems":    5,
				"items":       map[string]any{"type": "string", "maxLength": 80},
				"description": "Optional short answer choices.",
			},
		},
		"required":             []string{"question"},
		"additionalProperties": false,
	}
}

func (AskClarificationTool) Idempotent() bool {
	return true
}

func (AskClarificationTool) Execute(_ context.Context, call model.ToolCall, _ ToolEnv) ToolResult {
	var in clarifyInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	question := strings.TrimSpace(in.Question)
	if question == "" {
		return ToolResult{OK: false, Status: StatusRejected, Error: "question is required"}
	}
	if utf8.RuneCountInString(question) > 300 {
		return ToolResult{OK: false, Status: StatusRejected, Error: "question is too long"}
	}
	if len(in.Options) > 5 {
		return ToolResult{OK: false, Status: StatusRejected, Error: "options must contain at most 5 items"}
	}
	options := make([]string, 0, len(in.Options))
	for _, option := range in.Options {
		option = strings.TrimSpace(option)
		if option == "" {
			continue
		}
		if utf8.RuneCountInString(option) > 80 {
			return ToolResult{OK: false, Status: StatusRejected, Error: "option is too long"}
		}
		options = append(options, option)
	}
	return ToolResult{
		OK:       true,
		Status:   StatusExecuted,
		Text:     fmt.Sprintf("Clarification requested: %s. Ask the user this exact question aloud now, then stop and wait for their answer.", question),
		Question: question,
		Options:  options,
	}
}
