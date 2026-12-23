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
	Desktop     desktop.Bridge
	Frames      store.FrameStore
	State       *RunState
	SettleDelay time.Duration
	// SettleMax, when greater than SettleDelay, lets action tools keep polling
	// for a post-action frame change/stability up to this total delay.
	SettleMax         time.Duration
	Grounder          grounding.Grounder
	DefinitionOptions DefinitionOptions
	ReportAction      ActionReporter
	// UserTurns counts finalized user turns observed by the live tool bridge.
	UserTurns uint64
	// SkipReadBack turns off reading typed text back from the focused field.
	SkipReadBack bool
	// Scene is the screen a target must still match, when that is not the last
	// one sent to the model: a stroke may start on the one drawn just before.
	Scene *desktop.ObservationSnapshot
	// SeenElements is the element table the model had when it made the call. Its
	// ids say something else in a newer table. Empty means the last one.
	SeenElements []desktop.Element
	// anyContent: the target need not look as it did, for a scroll over a video.
	anyContent bool
	// ScreenHidden: the user does not share the screen, so results must not
	// quote what it shows.
	ScreenHidden bool
	// afterExecute runs between an action and its post-action capture.
	afterExecute func(context.Context)
	// UserText is the latest finalized user utterance, used for the handoff
	// card's "You said" quote.
	UserText string
}

// ActionPoint is a window-normalized 0..1000 point used by the UI action layer.
type ActionPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// ActionReport describes a side effect right before it executes so the desktop
// overlay can show the AI cursor, keyboard HUD and action outcome in sync.
type ActionReport struct {
	Name       string        `json:"name,omitempty"`
	WindowID   string        `json:"windowId,omitempty"`
	WindowRect *desktop.Rect `json:"windowRect,omitempty"`
	Target     *ActionPoint  `json:"target,omitempty"`
	To         *ActionPoint  `json:"to,omitempty"`
	// Path lists a drag's waypoints between Target and To (normalized 0-1000).
	Path        []ActionPoint `json:"path,omitempty"`
	CursorStart *ActionPoint  `json:"cursorStart,omitempty"`
	Bounds      *desktop.Rect `json:"bounds,omitempty"`
	Button      string        `json:"button,omitempty"`
	Count       int           `json:"count,omitempty"`
	Direction   string        `json:"direction,omitempty"`
	Amount      int           `json:"amount,omitempty"`
	Keys        []string      `json:"keys,omitempty"`
	Text        string        `json:"text,omitempty"`
	DurationMs  int           `json:"durationMs,omitempty"`
	GlideMs     int           `json:"glideMs,omitempty"`
}

type ActionReporter func(ActionReport)

func (e ToolEnv) reportAction(report ActionReport) {
	if e.ReportAction != nil {
		e.ReportAction(report)
	}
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
	Elements       []ElementInfo
	Windows        []desktop.WindowInfo
	Steps          []StepResult
	// TextMismatch: the field read back after typing does not hold the text.
	TextMismatch bool
	Terminal     bool
	FinishReason string
	Summary      string
	// Data is an optional structured payload returned verbatim to the model
	// (for example harness target choices) and UI consumers.
	Data map[string]any
}

// ElementInfo is the compact model-facing view of an accessibility element.
type ElementInfo struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	Name        string `json:"name,omitempty"`
	Value       string `json:"value,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Focused     bool   `json:"focused,omitempty"`
	Layer       string `json:"layer,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
	X           int    `json:"x"`
	Y           int    `json:"y"`
}

// StepResult reports one step of an act batch.
type StepResult struct {
	Tool          string          `json:"tool"`
	OK            bool            `json:"ok"`
	Status        string          `json:"status,omitempty"`
	Text          string          `json:"text,omitempty"`
	Error         string          `json:"error,omitempty"`
	ObservationID string          `json:"observation_id,omitempty"`
	Verdict       *verify.Verdict `json:"verdict,omitempty"`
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
	// FileSearch is set when the user allowed the model to search file and
	// folder names on the local disks (find_files, open_app path hints).
	FileSearch bool
}

// ToolOptionsProvider is implemented by tools whose description/schema wording
// depends on configured capabilities such as an active grounding model.
type ToolOptionsProvider interface {
	DescriptionWithOptions(opts DefinitionOptions) string
	InputSchemaWithOptions(opts DefinitionOptions) map[string]any
}
