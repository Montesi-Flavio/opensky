package tools

import (
	"context"

	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
)

type ToolEnv struct {
	Desktop desktop.Bridge
}

type ToolResult struct {
	OK           bool
	Text         string
	Error        string
	Frame        *desktop.Frame
	Window       *desktop.WindowInfo
	Terminal     bool
	FinishReason string
	Summary      string
}

type Tool interface {
	Name() string
	Description() string
	InputSchema() map[string]any
	Idempotent() bool
	Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult
}
