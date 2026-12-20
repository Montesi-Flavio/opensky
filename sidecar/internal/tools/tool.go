package tools

import (
	"context"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

type ToolEnv struct {
	Desktop           desktop.Bridge
	Frames            store.FrameStore
	State             *RunState
	SettleDelay       time.Duration
	Grounder          grounding.Grounder
	DefinitionOptions DefinitionOptions
}

// TargetOutcome records how a click/scroll/drag target was resolved.
type TargetOutcome struct {
	Source     string  `json:"source,omitempty"`
	Label      string  `json:"label,omitempty"`
	Confidence float64 `json:"confidence,omitempty"`
}

const (
	StatusExecuted  = "executed"
	StatusVerified  = "verified"
	StatusRejected  = "rejected"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

type ToolResult struct {
	OK             bool
	Status         string
	Text           string
	Error          string
	Frame          *desktop.Frame
	Window         *desktop.WindowInfo
	Snapshot       *desktop.ObservationSnapshot
	ObservationID  string
	ExpectedEffect string
	Verdict        *verify.Verdict
	Target         *TargetOutcome
	TargetROI      *desktop.Rect
	Question       string
	Options        []string
	Changed        *bool
	ChangeRatio    float64
	ElapsedMs      int64
	PlanItems      []string
	Mark           *MarkSpec
	Terminal       bool
	FinishReason   string
	Summary        string
}

type Tool interface {
	Name() string
	Description() string
	InputSchema() map[string]any
	Idempotent() bool
	Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult
}

// DefinitionOptions lets the registry tailor model-facing guidance to the
// configured harness capabilities without changing input validation.
type DefinitionOptions struct {
	Grounding             bool
	GroundingRequireQuery bool
}

// ToolOptionsProvider is implemented by tools whose description/schema wording
// depends on configured capabilities such as an active grounding model.
type ToolOptionsProvider interface {
	DescriptionWithOptions(opts DefinitionOptions) string
	InputSchemaWithOptions(opts DefinitionOptions) map[string]any
}
