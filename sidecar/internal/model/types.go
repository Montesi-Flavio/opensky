package model

import "encoding/json"

// ToolCall is one provider-neutral tool invocation requested by a realtime
// model and executed by the harness.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ToolDefinition describes a harness tool exposed to a realtime model.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}
