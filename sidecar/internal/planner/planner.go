// Package planner defines the model-agnostic contract for turn-based
// computer-use planners. Provider clients translate these canonical messages
// and tool definitions into their wire format.
package planner

import (
	"context"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/session"
)

// Role identifies the author of a planner message.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Image is a visual observation attached to a message.
type Image struct {
	ID     string `json:"id,omitempty"`
	MIME   string `json:"mime,omitempty"`
	Data   []byte `json:"-"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// Message is one canonical turn in the planner conversation.
type Message struct {
	Role       Role
	Text       string
	Reasoning  string
	Images     []Image
	ToolCalls  []model.ToolCall
	ToolCallID string
	ToolName   string
	IsError    bool
	// ProviderState is opaque provider-specific assistant state (for example,
	// signed thinking blocks). Only the planner that produced it consumes it;
	// other planners and the harness ignore it. It is kept in memory and is not
	// persisted or logged.
	ProviderState any
}

// Request is one stateless planner call. The harness owns conversation state
// and rebuilds this request for every model turn.
type Request struct {
	Instructions string
	Messages     []Message
	Tools        []model.ToolDefinition
}

// Response is the planner's proposed next step. A response with no tool calls
// is treated as the assistant's user-facing final text for this turn.
type Response struct {
	Text          string
	Reasoning     string
	ToolCalls     []model.ToolCall
	StopReason    string
	Usage         session.Usage
	ProviderState any
}

// Planner is a turn-based planner model client.
type Planner interface {
	Complete(ctx context.Context, req Request) (Response, error)
}
