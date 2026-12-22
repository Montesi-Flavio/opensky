package live

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

// States reported by the live controller.
const (
	StateConnecting = "connecting"
	StateReady      = "ready"
	StateListening  = "listening"
	StateSpeaking   = "speaking"
	StateThinking   = "thinking"
	StateActing     = "acting"
	StateIdle       = "idle"
	StateClosing    = "closing"
	StateClosed     = "closed"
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
// forwarded to the realtime model.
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

var (
	ErrBusy        = errors.New("live: a session is already active")
	ErrNotFound    = errors.New("live: session not found")
	ErrInvalid     = errors.New("live: invalid configuration")
	ErrUnsupported = errors.New("live: unsupported capability")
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

// AudioFrame is canonical microphone audio: PCM16 mono 16 kHz, usually 20 ms.
type AudioFrame struct {
	PCM         []byte
	SampleRate  int
	Channels    int
	Seq         int
	TimestampMs int64
}

// ImageFrame is a canonical JPEG screen frame produced by the sidecar.
type ImageFrame struct {
	JPEG        []byte
	Width       int
	Height      int
	TimestampMs int64
	WindowID    string
	Hash        string
}

// ToolResult is the provider-neutral tool result matched back by CallID.
type ToolResult struct {
	CallID        string               `json:"callId"`
	Name          string               `json:"name,omitempty"`
	OK            bool                 `json:"ok"`
	Output        string               `json:"output,omitempty"`
	ResultJSON    string               `json:"resultJson,omitempty"`
	Error         string               `json:"error,omitempty"`
	Status        string               `json:"status,omitempty"`
	ObservationID string               `json:"observationId,omitempty"`
	Verdict       *verify.Verdict      `json:"verdict,omitempty"`
	Target        *tools.TargetOutcome `json:"target,omitempty"`
	Question      string               `json:"question,omitempty"`
	Options       []string             `json:"options,omitempty"`
	Changed       *bool                `json:"changed,omitempty"`
	ChangeRatio   float64              `json:"changeRatio,omitempty"`
	ElapsedMs     int64                `json:"elapsedMs,omitempty"`
}

// VideoConfig controls screen frame scheduling for a live session.
type VideoConfig struct {
	Enabled  bool    `json:"enabled"`
	FPS      float64 `json:"fps,omitempty"`
	MaxWidth int     `json:"maxWidth,omitempty"`
	Quality  int     `json:"quality,omitempty"`
}

// Config is the provider-neutral live session configuration.
type Config struct {
	Provider          string                  `json:"provider"`
	Model             string                  `json:"model,omitempty"`
	Region            string                  `json:"region,omitempty"`
	WorkspaceID       string                  `json:"workspaceId,omitempty"`
	BaseURL           string                  `json:"-"`
	APIKey            string                  `json:"-"`
	Instructions      string                  `json:"instructions,omitempty"`
	Tools             []model.ToolDefinition  `json:"-"`
	Grounder          grounding.Grounder      `json:"-"`
	DefinitionOptions tools.DefinitionOptions `json:"-"`
	VADMode           string                  `json:"vadMode,omitempty"`
	OutputAudio       bool                    `json:"outputAudio,omitempty"`
	FileSearch        bool                    `json:"fileSearch,omitempty"`
	// SaveTranscript journals what the user and the model say, so a later
	// session can continue the conversation.
	SaveTranscript bool `json:"-"`
	// ContinuedFrom is the saved run this session carries on; Conversation is
	// its record, added to the instructions.
	ContinuedFrom string        `json:"-"`
	Conversation  string        `json:"-"`
	Video         VideoConfig   `json:"video,omitempty"`
	MaxDuration   time.Duration `json:"-"`
}

// ModelInfo describes one model exposed by a provider.
type ModelInfo struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	Default bool   `json:"default,omitempty"`
}

// Capabilities is the provider-neutral feature/isolation descriptor used by the
// controller and UI to decide scheduling, controls and limits.
type Capabilities struct {
	Transports        []string `json:"transports,omitempty"`
	AudioInRates      []int    `json:"audioInRates,omitempty"`
	AudioOut          bool     `json:"audioOut,omitempty"`
	VideoMode         string   `json:"videoMode,omitempty"`
	MaxFPS            float64  `json:"maxFps,omitempty"`
	MaxImages         int      `json:"maxImages,omitempty"`
	ToolCalling       bool     `json:"toolCalling,omitempty"`
	ParallelTools     bool     `json:"parallelTools,omitempty"`
	VADModes          []string `json:"vadModes,omitempty"`
	MaxContext        int      `json:"maxContext,omitempty"`
	InactivityLimitMs int64    `json:"inactivityLimitMs,omitempty"`
	KeepAlive         string   `json:"keepAlive,omitempty"`
}

// ProviderInfo is returned by live.providers.list and used by Settings/onboarding.
type ProviderInfo struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Region       string       `json:"region,omitempty"`
	Models       []ModelInfo  `json:"models"`
	Capabilities Capabilities `json:"capabilities"`
	DocsURL      string       `json:"docsUrl,omitempty"`
	ConsoleURL   string       `json:"consoleUrl,omitempty"`
	Experimental bool         `json:"experimental,omitempty"`
}

// StartResult is returned by live.start.
type StartResult struct {
	SessionID string `json:"sessionId"`
	Provider  string `json:"provider"`
	Model     string `json:"model,omitempty"`
	State     string `json:"state"`
	// ContinuedFrom is the saved run this session carries on, if any.
	ContinuedFrom string       `json:"continuedFrom,omitempty"`
	Capabilities  Capabilities `json:"capabilities"`
}

// OpenError lets an adapter report a normalized connect/handshake failure.
type OpenError struct {
	Code      string
	Message   string
	Retryable bool
}

func (e *OpenError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

func (e *OpenError) ErrorCode() string {
	if e == nil {
		return ""
	}
	return e.Code
}
