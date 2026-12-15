package tools

import (
	"context"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

type ToolEnv struct {
	Desktop     desktop.Bridge
	Frames      store.FrameStore
	State       *RunState
	SettleDelay time.Duration
}

type ToolResult struct {
	OK           bool
	Text         string
	Error        string
	Frame        *desktop.Frame
	Window       *desktop.WindowInfo
	Changed      *bool
	ChangeRatio  float64
	PlanItems    []string
	Mark         *MarkSpec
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
