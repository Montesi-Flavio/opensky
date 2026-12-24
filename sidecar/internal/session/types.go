// Package session defines the model- and transport-neutral event contract
// shared by the turn-based agent harness and the realtime voice path.
package session

import (
	"encoding/json"

	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

// States reported by a session controller.
const (
	StateConnecting   = "connecting"
	StateReady        = "ready"
	StateListening    = "listening"
	StateTranscribing = "transcribing"
	StateSpeaking     = "speaking"
	StateThinking     = "thinking"
	StateActing       = "acting"
	StateIdle         = "idle"
	StateClosing      = "closing"
	StateClosed       = "closed"
)

// Normalized event types emitted on the live.event notification.
const (
	EventState           = "state"
	EventInputTranscript = "input_transcript"
	EventOutputText      = "output_text"
	EventOutputAudio     = "output_audio"
	EventToolCall        = "tool_call"
	EventAction          = "action"
	EventToolResult      = "tool_result"
	EventToolCancelled   = "tool_cancelled"
	EventClarification   = "clarification"
	EventApprovalRequest = "approval_request"
	EventHarnessChoice   = "harness_choice"
	EventHarnessStatus   = "harness_status"
	// EventApprovalResolved records the user's decision on an approval
	// request (or its timeout), for the UI and the run journal.
	EventApprovalResolved = "approval_resolved"
	EventTurnEnd          = "turn_end"
	EventUsage            = "usage"
	EventError            = "error"
	EventClosed           = "closed"
)

// HarnessWorkspaceOption is a short display name the user can speak to
// confirm a coding workspace. Absolute paths never cross this boundary.
type HarnessWorkspaceOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// HarnessOption describes one available or unavailable coding harness.
type HarnessOption struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// HarnessContextElement is one non-sensitive UI element shown on the handoff
// card as visual context.
type HarnessContextElement struct {
	ID   string `json:"id,omitempty"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
}

// HarnessVisualContext is the captured active-window evidence attached to a
// pending coding handoff. FramePath is local to the desktop UI and is never
// forwarded to the model.
type HarnessVisualContext struct {
	WindowID    string                  `json:"windowId,omitempty"`
	WindowTitle string                  `json:"windowTitle,omitempty"`
	ProcessName string                  `json:"processName,omitempty"`
	FrameID     string                  `json:"frameId,omitempty"`
	FramePath   string                  `json:"framePath,omitempty"`
	Elements    []HarnessContextElement `json:"elements,omitempty"`
	CapturedAt  string                  `json:"capturedAt,omitempty"`
	Source      string                  `json:"source,omitempty"`
}

// HarnessChoice is the voice/visual confirmation state for a pending coding
// task. Voice and desktop clicks resolve the same pendingId.
type HarnessChoice struct {
	Status             string                   `json:"status"`
	PendingID          string                   `json:"pendingId,omitempty"`
	Question           string                   `json:"question,omitempty"`
	OriginalText       string                   `json:"originalText,omitempty"`
	FinalPrompt        string                   `json:"finalPrompt,omitempty"`
	VisualContext      *HarnessVisualContext    `json:"visualContext,omitempty"`
	DefaultWorkspaceID string                   `json:"defaultWorkspaceId,omitempty"`
	DefaultHarness     string                   `json:"defaultHarness,omitempty"`
	Workspaces         []HarnessWorkspaceOption `json:"workspaces,omitempty"`
	Harnesses          []HarnessOption          `json:"harnesses,omitempty"`
	WorkspaceID        string                   `json:"workspaceId,omitempty"`
	WorkspaceName      string                   `json:"workspaceName,omitempty"`
	Harness            string                   `json:"harness,omitempty"`
	HarnessLabel       string                   `json:"harnessLabel,omitempty"`
	SessionID          string                   `json:"sessionId,omitempty"`
	Message            string                   `json:"message,omitempty"`
}

// HarnessStatus reports the active coding task state and binding.
type HarnessStatus struct {
	State         string `json:"state"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	WorkspaceName string `json:"workspaceName,omitempty"`
	Harness       string `json:"harness,omitempty"`
	HarnessLabel  string `json:"harnessLabel,omitempty"`
	SessionID     string `json:"sessionId,omitempty"`
	ExitCode      *int   `json:"exitCode,omitempty"`
	Error         string `json:"error,omitempty"`
}

// Normalized error categories.
const (
	ErrorAuth       = "auth"
	ErrorQuota      = "quota"
	ErrorNetwork    = "network"
	ErrorProtocol   = "protocol"
	ErrorTimeout    = "timeout"
	ErrorMedia      = "media"
	ErrorTool       = "tool"
	ErrorConnect    = "connect"
	ErrorInternal   = "internal"
	VideoModeFrames = "frames"
	VideoModeItems  = "image_items"
	VideoModeNone   = "none"
)

// Usage is the normalized per-turn/session usage report for UI and budgets.
type Usage struct {
	InputTokens      int     `json:"inputTokens,omitempty"`
	OutputTokens     int     `json:"outputTokens,omitempty"`
	AudioMs          int     `json:"audioMs,omitempty"`
	Images           int     `json:"images,omitempty"`
	EstimatedCostCny float64 `json:"estimatedCostCny,omitempty"`
}

// Event is the provider-neutral event delivered to clients as live.event.
type Event struct {
	Type          string               `json:"type"`
	SessionID     string               `json:"sessionId,omitempty"`
	Timestamp     string               `json:"timestamp,omitempty"`
	State         string               `json:"state,omitempty"`
	ItemID        string               `json:"itemId,omitempty"`
	Role          string               `json:"role,omitempty"`
	Text          string               `json:"text,omitempty"`
	Delta         string               `json:"delta,omitempty"`
	Final         bool                 `json:"final,omitempty"`
	CallID        string               `json:"callId,omitempty"`
	CallIDs       []string             `json:"callIds,omitempty"`
	Name          string               `json:"name,omitempty"`
	Arguments     json.RawMessage      `json:"arguments,omitempty"`
	BatchID       string               `json:"batchId,omitempty"`
	BatchIndex    int                  `json:"batchIndex,omitempty"`
	BatchSize     int                  `json:"batchSize,omitempty"`
	OK            *bool                `json:"ok,omitempty"`
	Output        string               `json:"output,omitempty"`
	Error         string               `json:"error,omitempty"`
	Status        string               `json:"status,omitempty"`
	ObservationID string               `json:"observationId,omitempty"`
	Verdict       *verify.Verdict      `json:"verdict,omitempty"`
	Target        *tools.TargetOutcome `json:"target,omitempty"`
	Action        *tools.ActionReport  `json:"action,omitempty"`
	Question      string               `json:"question,omitempty"`
	Options       []string             `json:"options,omitempty"`
	HarnessChoice *HarnessChoice       `json:"harnessChoice,omitempty"`
	HarnessStatus *HarnessStatus       `json:"harnessStatus,omitempty"`
	Data          map[string]any       `json:"data,omitempty"`
	Changed       *bool                `json:"changed,omitempty"`
	ChangeRatio   float64              `json:"changeRatio,omitempty"`
	ElapsedMs     int64                `json:"elapsedMs,omitempty"`
	PCM           []byte               `json:"pcm,omitempty"`
	SampleRate    int                  `json:"sampleRate,omitempty"`
	Usage         *Usage               `json:"usage,omitempty"`
	Code          string               `json:"code,omitempty"`
	Message       string               `json:"message,omitempty"`
	Retryable     bool                 `json:"retryable,omitempty"`
	Reason        string               `json:"reason,omitempty"`
	RequestID     string               `json:"requestId,omitempty"`
	Allowed       *bool                `json:"allowed,omitempty"`
	// App and AppTitle name the target application of an approval (process
	// name and window title); Grantable says the user may allow its tool in
	// that application always.
	App       string          `json:"app,omitempty"`
	AppTitle  string          `json:"appTitle,omitempty"`
	Grantable bool            `json:"grantable,omitempty"`
	GrantID   string          `json:"grantId,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`

	// Terminal metadata is internal to the sidecar (never sent on the wire).
	Terminal     bool   `json:"-"`
	FinishReason string `json:"-"`
	Summary      string `json:"-"`
}
