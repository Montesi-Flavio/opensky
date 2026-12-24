package live

import (
	"errors"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	sessiontypes "github.com/icodehq/icode-dive/sidecar/internal/session"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

// Shared session event/state/error contract. Kept aliased here so existing
// realtime adapters and callers continue to use live.Event without depending on
// the concrete session implementation.
type Usage = sessiontypes.Usage
type HarnessWorkspaceOption = sessiontypes.HarnessWorkspaceOption
type HarnessOption = sessiontypes.HarnessOption
type HarnessContextElement = sessiontypes.HarnessContextElement
type HarnessVisualContext = sessiontypes.HarnessVisualContext
type HarnessChoice = sessiontypes.HarnessChoice
type HarnessStatus = sessiontypes.HarnessStatus
type Event = sessiontypes.Event

const (
	StateConnecting   = sessiontypes.StateConnecting
	StateReady        = sessiontypes.StateReady
	StateListening    = sessiontypes.StateListening
	StateTranscribing = sessiontypes.StateTranscribing
	StateSpeaking     = sessiontypes.StateSpeaking
	StateThinking     = sessiontypes.StateThinking
	StateActing       = sessiontypes.StateActing
	StateIdle         = sessiontypes.StateIdle
	StateClosing      = sessiontypes.StateClosing
	StateClosed       = sessiontypes.StateClosed
)

const (
	EventState           = sessiontypes.EventState
	EventInputTranscript = sessiontypes.EventInputTranscript
	EventOutputText      = sessiontypes.EventOutputText
	EventOutputAudio     = sessiontypes.EventOutputAudio
	EventToolCall        = sessiontypes.EventToolCall
	EventAction          = sessiontypes.EventAction
	EventToolResult      = sessiontypes.EventToolResult
	EventToolCancelled   = sessiontypes.EventToolCancelled
	EventClarification   = sessiontypes.EventClarification
	EventApprovalRequest = sessiontypes.EventApprovalRequest
	EventHarnessChoice   = sessiontypes.EventHarnessChoice
	EventHarnessStatus   = sessiontypes.EventHarnessStatus
	// EventApprovalResolved records the user's decision on an approval
	// request (or its timeout), for the UI and the run journal.
	EventApprovalResolved = sessiontypes.EventApprovalResolved
	EventTurnEnd          = sessiontypes.EventTurnEnd
	EventUsage            = sessiontypes.EventUsage
	EventError            = sessiontypes.EventError
	EventClosed           = sessiontypes.EventClosed
)

const (
	ErrorAuth       = sessiontypes.ErrorAuth
	ErrorQuota      = sessiontypes.ErrorQuota
	ErrorNetwork    = sessiontypes.ErrorNetwork
	ErrorProtocol   = sessiontypes.ErrorProtocol
	ErrorTimeout    = sessiontypes.ErrorTimeout
	ErrorMedia      = sessiontypes.ErrorMedia
	ErrorTool       = sessiontypes.ErrorTool
	ErrorConnect    = sessiontypes.ErrorConnect
	ErrorInternal   = sessiontypes.ErrorInternal
	VideoModeFrames = sessiontypes.VideoModeFrames
	VideoModeItems  = sessiontypes.VideoModeItems
	VideoModeNone   = sessiontypes.VideoModeNone
)

var (
	ErrBusy        = errors.New("live: a session is already active")
	ErrNotFound    = errors.New("live: session not found")
	ErrInvalid     = errors.New("live: invalid configuration")
	ErrUnsupported = errors.New("live: unsupported capability")
)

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

// VideoConfig controls screen frame scheduling for a live sessiontypes.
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
