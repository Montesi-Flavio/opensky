// Package harnessdispatch connects voice-driven Harness requests to workspace
// selection, durable session mapping and the independent Agent Host.
package harnessdispatch

import (
	"context"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agenthost"
)

// Host is the subset of the Agent Host supervisor used by the coordinator.
// Tests inject a fake implementation.
type Host interface {
	ListHarnesses(ctx context.Context) ([]agenthost.HarnessSummary, error)
	DetectHarnesses(ctx context.Context, harness string) ([]agenthost.HarnessDetection, error)
	CreateOrAttach(ctx context.Context, params agenthost.CreateOrAttachParams) (agenthost.CreateOrAttachPayload, error)
	Kill(ctx context.Context, sessionID, incarnationID string) (agenthost.KillPayload, error)
	SessionSnapshot(ctx context.Context, sessionID string) (agenthost.SessionSnapshotPayload, error)
}

type Options struct {
	Host           Host
	DataDir        string
	PolicyMode     string
	PermissionMode string
	Now            func() time.Time
	PendingTTL     time.Duration
	DetectTTL      time.Duration
	EmitChoice     func(ChoiceEvent)
	EmitStatus     func(StatusEvent)
}

type WorkspaceOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type HarnessOption struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// ContextElement is a compact, non-sensitive UI element summary attached to a
// handoff for review. Raw accessibility values never cross this boundary.
type ContextElement struct {
	ID   string `json:"id,omitempty"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
}

// VisualContext is the active-window evidence captured when a voice request is
// turned into a coding handoff. It is shown on the confirmation card and
// summarized into the final prompt; it is never accepted back from the model.
type VisualContext struct {
	WindowID    string           `json:"windowId,omitempty"`
	WindowTitle string           `json:"windowTitle,omitempty"`
	ProcessName string           `json:"processName,omitempty"`
	FrameID     string           `json:"frameId,omitempty"`
	FramePath   string           `json:"framePath,omitempty"`
	Elements    []ContextElement `json:"elements,omitempty"`
	CapturedAt  string           `json:"capturedAt,omitempty"`
	Source      string           `json:"source,omitempty"`
}

// ChoiceEvent is emitted over live.event so the Orb can show the same
// short-name options that the model speaks.
type ChoiceEvent struct {
	Status             string            `json:"status"`
	PendingID          string            `json:"pendingId,omitempty"`
	Question           string            `json:"question,omitempty"`
	OriginalText       string            `json:"originalText,omitempty"`
	FinalPrompt        string            `json:"finalPrompt,omitempty"`
	VisualContext      *VisualContext    `json:"visualContext,omitempty"`
	DefaultWorkspaceID string            `json:"defaultWorkspaceId,omitempty"`
	DefaultHarness     string            `json:"defaultHarness,omitempty"`
	Workspaces         []WorkspaceOption `json:"workspaces,omitempty"`
	Harnesses          []HarnessOption   `json:"harnesses,omitempty"`
	WorkspaceID        string            `json:"workspaceId,omitempty"`
	WorkspaceName      string            `json:"workspaceName,omitempty"`
	Harness            string            `json:"harness,omitempty"`
	HarnessLabel       string            `json:"harnessLabel,omitempty"`
	SessionID          string            `json:"sessionId,omitempty"`
	Message            string            `json:"message,omitempty"`
}

type StatusEvent struct {
	State         string `json:"state"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	WorkspaceName string `json:"workspaceName,omitempty"`
	Harness       string `json:"harness,omitempty"`
	HarnessLabel  string `json:"harnessLabel,omitempty"`
	SessionID     string `json:"sessionId,omitempty"`
	ExitCode      *int   `json:"exitCode,omitempty"`
	Error         string `json:"error,omitempty"`
}

type DispatchInput struct {
	Prompt        string         `json:"prompt"`
	Workspace     string         `json:"workspace,omitempty"`
	Harness       string         `json:"harness,omitempty"`
	NewSession    bool           `json:"new_session,omitempty"`
	OriginalText  string         `json:"original_text,omitempty"`
	VisualContext *VisualContext `json:"visual_context,omitempty"`
	// RequireConfirmation forces a pending handoff card even when an active
	// workspace + harness binding could start directly.
	RequireConfirmation bool `json:"require_confirmation,omitempty"`
	// UserTurn is the live bridge's finalized-user-turn counter. It lets a
	// model-mediated confirmation require a later user turn; the desktop UI
	// sets TrustedUI instead.
	UserTurn uint64 `json:"-"`
}

type ResolveInput struct {
	PendingID   string `json:"pending_id"`
	Action      string `json:"action"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	Harness     string `json:"harness,omitempty"`
	// Prompt replaces the pending final prompt from the trusted desktop handoff
	// card. Voice/model tools cannot edit the final prompt this way.
	Prompt string `json:"prompt,omitempty"`
	// Path is accepted only from trusted desktop UI folder selection, never
	// from the realtime model tool schema.
	Path      string `json:"path,omitempty"`
	UserTurn  uint64 `json:"-"`
	TrustedUI bool   `json:"-"`
}

type DispatchResult struct {
	Status             string            `json:"status"`
	PendingID          string            `json:"pendingId,omitempty"`
	Question           string            `json:"question,omitempty"`
	DefaultWorkspaceID string            `json:"defaultWorkspaceId,omitempty"`
	DefaultHarness     string            `json:"defaultHarness,omitempty"`
	Workspaces         []WorkspaceOption `json:"workspaces,omitempty"`
	Harnesses          []HarnessOption   `json:"harnesses,omitempty"`
	WorkspaceID        string            `json:"workspaceId,omitempty"`
	WorkspaceName      string            `json:"workspaceName,omitempty"`
	Harness            string            `json:"harness,omitempty"`
	HarnessLabel       string            `json:"harnessLabel,omitempty"`
	SessionID          string            `json:"sessionId,omitempty"`
	Message            string            `json:"message,omitempty"`
	RequiresFolder     bool              `json:"requiresFolder,omitempty"`
	Started            bool              `json:"started,omitempty"`
}

type StatusResult struct {
	State         string `json:"state"`
	Active        bool   `json:"active"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	WorkspaceName string `json:"workspaceName,omitempty"`
	Harness       string `json:"harness,omitempty"`
	HarnessLabel  string `json:"harnessLabel,omitempty"`
	SessionID     string `json:"sessionId,omitempty"`
	ExitCode      *int   `json:"exitCode,omitempty"`
	Error         string `json:"error,omitempty"`
}

// Bounds kept intentionally small: one voice target at a time, no task queue.
const (
	maxPromptRunes         = 20_000
	maxWorkspaceCandidates = 5
	defaultPendingTTL      = 2 * time.Minute
	defaultDetectTTL       = 30 * time.Second
	stateFileName          = "harness-state.json"
)

type Workspace struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	LastUsedAt  int64  `json:"lastUsedAt"`
	LastHarness string `json:"lastHarness,omitempty"`
}

type Binding struct {
	WorkspaceID string `json:"workspaceId"`
	Harness     string `json:"harness"`
	SessionID   string `json:"sessionId"`
}

type SessionRecord struct {
	SessionID       string `json:"sessionId"`
	NativeSessionID string `json:"nativeSessionId,omitempty"`
}

type persistedState struct {
	Active     *Binding                 `json:"active,omitempty"`
	Workspaces []Workspace              `json:"workspaces,omitempty"`
	Sessions   map[string]SessionRecord `json:"sessions,omitempty"`
}

type Pending struct {
	ID                 string
	Prompt             string
	OriginalText       string
	VisualContext      *VisualContext
	Status             string
	Question           string
	DefaultWorkspaceID string
	DefaultHarness     string
	Workspaces         []WorkspaceOption
	Harnesses          []HarnessOption
	CreatedAt          int64
	ExpiresAt          int64
	UserTurn           uint64
}

type activeTurn struct {
	SessionID     string
	IncarnationID string
	WorkspaceID   string
	Harness       string
	Status        string
	ExitCode      *int
	Error         string
}
