package agent

import "encoding/json"

const (
	EventState            = "state"
	EventToolCall         = "tool_call"
	EventToolResult       = "tool_result"
	EventFrame            = "frame"
	EventRunEnd           = "run_end"
	EventApprovalRequest  = "approval_request"
	EventApprovalResolved = "approval_resolved"
	EventGuard            = "guard"
	EventContextCompacted = "context_compacted"
	EventPlanUpdated      = "plan_updated"
	EventMark             = "mark"
)

// Event is the flattened Phase 0A event envelope. Fields are omitted when not
// relevant to the event type.
type Event struct {
	Type            string          `json:"type"`
	TaskID          string          `json:"taskId"`
	Timestamp       string          `json:"timestamp,omitempty"`
	State           State           `json:"state,omitempty"`
	ToolCallID      string          `json:"toolCallId,omitempty"`
	RequestID       string          `json:"requestId,omitempty"`
	Name            string          `json:"name,omitempty"`
	Input           json.RawMessage `json:"input,omitempty"`
	OK              *bool           `json:"ok,omitempty"`
	Allowed         *bool           `json:"allowed,omitempty"`
	Reason          string          `json:"reason,omitempty"`
	Text            string          `json:"text,omitempty"`
	Error           string          `json:"error,omitempty"`
	FrameID         string          `json:"frameId,omitempty"`
	WindowID        string          `json:"windowId,omitempty"`
	Path            string          `json:"path,omitempty"`
	MimeType        string          `json:"mimeType,omitempty"`
	Width           int             `json:"width,omitempty"`
	Height          int             `json:"height,omitempty"`
	Scale           float64         `json:"scale,omitempty"`
	Hash            string          `json:"hash,omitempty"`
	FinishReason    FinishReason    `json:"finishReason,omitempty"`
	Iterations      int             `json:"iterations,omitempty"`
	Summary         string          `json:"summary,omitempty"`
	DroppedMessages int             `json:"droppedMessages,omitempty"`
	EstimatedTokens int             `json:"estimatedTokens,omitempty"`
	Items           []string        `json:"items,omitempty"`
	X               *int            `json:"x,omitempty"`
	Y               *int            `json:"y,omitempty"`
	Label           string          `json:"label,omitempty"`
	DryRun          bool            `json:"dryRun,omitempty"`
	Planned         bool            `json:"planned,omitempty"`
	PlannedCount    int             `json:"plannedCount,omitempty"`
}
