package protocol

import (
	"encoding/json"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

// EmptyParams is the params type for methods without parameters.
type EmptyParams struct{}

// OkResult is the common acknowledgement result.
type OkResult struct {
	OK bool `json:"ok"`
}

// PingResult is returned by ping.
type PingResult struct {
	Pong            bool   `json:"pong"`
	Version         string `json:"version"`
	ProtocolVersion int    `json:"protocolVersion,omitempty"`
}

// ConfigResult is the non-secret sidecar configuration returned by config.get.
type ConfigResult struct {
	Version string `json:"version"`
	Bridge  string `json:"bridge,omitempty"`
	Policy  string `json:"policy"`
}

// WindowInfo is the active-window observation returned by window.active.
type WindowInfo = desktop.WindowInfo

// WindowFocusParams focuses a window before an approval resumes.
type WindowFocusParams struct {
	WindowID string `json:"windowId"`
}

// RunsListParams limits the saved run list.
type RunsListParams struct {
	Limit int `json:"limit"`
}

// RunsListResult is returned by runs.list.
type RunsListResult struct {
	Runs []store.RunMeta `json:"runs"`
}

// RunsGetParams selects a saved run.
type RunsGetParams struct {
	RunID string `json:"runId"`
}

// RunsGetResult is returned by runs.get.
type RunsGetResult struct {
	Meta   store.RunMeta     `json:"meta"`
	Events []json.RawMessage `json:"events"`
}

// RunsClearResult is returned by runs.clear.
type RunsClearResult struct {
	OK bool `json:"ok"`
}

// LiveProvidersListResult lists registered realtime providers.
type LiveProvidersListResult struct {
	Providers []live.ProviderInfo `json:"providers"`
}

// LiveStartParams starts one realtime session. The provider API key is read
// from the sidecar process environment by the handler and never crosses RPC.
type LiveStartParams struct {
	Provider     string `json:"provider"`
	Model        string `json:"model,omitempty"`
	Region       string `json:"region,omitempty"`
	WorkspaceID  string `json:"workspaceId,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	VADMode      string `json:"vadMode,omitempty"`
	OutputAudio  bool   `json:"outputAudio,omitempty"`
	// FileSearch enables the find_files tool (search file and folder names on
	// the local disks) for this session. Off unless the user turned it on.
	FileSearch bool `json:"fileSearch,omitempty"`
	// SaveTranscript saves what the user and the model say in the run journal,
	// so a later session can continue the conversation.
	SaveTranscript bool `json:"saveTranscript,omitempty"`
	// ContinueRunID gives the model the conversation of this saved run.
	ContinueRunID string `json:"continueRunId,omitempty"`
	// ContinueRecent does the same with the latest run, if it was with the
	// same provider and ended a short while ago. ContinueRunID wins.
	ContinueRecent bool             `json:"continueRecent,omitempty"`
	Video          live.VideoConfig `json:"video,omitempty"`
}

// LiveStartResult is returned by live.start.
type LiveStartResult = live.StartResult

// LiveAudioParams appends one 16 kHz mono PCM16 microphone chunk.
type LiveAudioParams struct {
	SessionID   string `json:"sessionId"`
	Seq         int    `json:"seq"`
	PCM         string `json:"pcm"`
	SampleRate  int    `json:"sampleRate"`
	TimestampMs int64  `json:"timestampMs"`
}

// LiveTextParams sends typed user text to the active session.
type LiveTextParams struct {
	SessionID string `json:"sessionId"`
	Text      string `json:"text"`
}

// LiveInterruptParams interrupts the current model response.
type LiveInterruptParams struct {
	SessionID string `json:"sessionId"`
}

// LiveStopParams ends the active session.
type LiveStopParams struct {
	SessionID string `json:"sessionId"`
}

// LiveStopResult is returned by live.stop.
type LiveStopResult struct {
	OK        bool   `json:"ok"`
	SessionID string `json:"sessionId,omitempty"`
}

// AgentStartParams starts one turn-based agent session. The planner API key is
// read from the sidecar environment by the handler and never crosses RPC.
type AgentStartParams struct {
	Planner      string `json:"planner"`
	Model        string `json:"model,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	// The same as in LiveStartParams. ContinueRecent looks for an agent run.
	FileSearch     bool   `json:"fileSearch,omitempty"`
	SaveTranscript bool   `json:"saveTranscript,omitempty"`
	ContinueRunID  string `json:"continueRunId,omitempty"`
	ContinueRecent bool   `json:"continueRecent,omitempty"`
}

// AgentStartResult is returned by agent.start.
type AgentStartResult struct {
	SessionID string `json:"sessionId"`
	Mode      string `json:"mode"`
	Planner   string `json:"planner"`
	Model     string `json:"model,omitempty"`
	State     string `json:"state"`
	// ContinuedFrom is the saved run whose conversation the model was given.
	ContinuedFrom string `json:"continuedFrom,omitempty"`
}

// AgentTextParams sends one user message to the active agent session.
type AgentTextParams struct {
	SessionID string `json:"sessionId"`
	Text      string `json:"text"`
}

// AgentAudioParams appends one push-to-talk PCM16 microphone chunk to the
// active agent session. Audio is buffered until agent.audio.commit.
type AgentAudioParams struct {
	SessionID   string `json:"sessionId"`
	Seq         int    `json:"seq"`
	PCM         string `json:"pcm"`
	SampleRate  int    `json:"sampleRate"`
	TimestampMs int64  `json:"timestampMs"`
}

// AgentAudioCommitParams ends the current utterance and triggers transcription.
type AgentAudioCommitParams struct {
	SessionID string `json:"sessionId"`
}

// AgentAudioCommitResult is returned by agent.audio.commit.
type AgentAudioCommitResult struct {
	OK         bool   `json:"ok"`
	SessionID  string `json:"sessionId,omitempty"`
	Transcript string `json:"transcript,omitempty"`
}

// AgentInterruptParams cancels the current planner/tool turn.
type AgentInterruptParams struct {
	SessionID string `json:"sessionId"`
}

// AgentStopParams ends the active agent session.
type AgentStopParams struct {
	SessionID string `json:"sessionId"`
}

// AgentStopResult is returned by agent.stop.
type AgentStopResult struct {
	OK        bool   `json:"ok"`
	SessionID string `json:"sessionId,omitempty"`
}

// ConfirmParams answers an approval request by single-use request ID.
type ConfirmParams struct {
	RequestID string `json:"requestId"`
	Allow     *bool  `json:"allow"`
	// Always, with allow, also allows this kind of action in this application
	// from now on, when the request is grantable (approval_request
	// grantable). Otherwise the action is allowed once.
	Always bool `json:"always,omitempty"`
}

// ConfirmResult is returned by confirm.response.
type ConfirmResult struct {
	OK bool `json:"ok"`
	// GrantID names the standing grant saved for an always answer.
	GrantID string `json:"grantId,omitempty"`
}

// GrantInfo is one standing "always allow": a tool (click, type, press,
// scroll, drag, ...) in an application, keyed by its process name.
type GrantInfo struct {
	ID         string `json:"id"`
	Tool       string `json:"tool"`
	App        string `json:"app"`
	Title      string `json:"title,omitempty"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
	Uses       int    `json:"uses,omitempty"`
}

// GrantsListResult is returned by approvals.grants.list.
type GrantsListResult struct {
	Grants []GrantInfo `json:"grants"`
}

// GrantsRevokeParams revokes one grant by id, or every grant with all.
type GrantsRevokeParams struct {
	ID  string `json:"id,omitempty"`
	All bool   `json:"all,omitempty"`
}

// GrantsRevokeResult is returned by approvals.grants.revoke.
type GrantsRevokeResult struct {
	OK      bool `json:"ok"`
	Revoked int  `json:"revoked"`
}

// HarnessChoiceResolveParams answers a pending coding-harness target choice.
// Path is accepted only from the trusted desktop folder picker; voice/model
// tools cannot submit filesystem paths.
type HarnessChoiceResolveParams struct {
	PendingID   string `json:"pendingId"`
	Action      string `json:"action"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	Harness     string `json:"harness,omitempty"`
	// Prompt replaces the pending final prompt from the trusted desktop handoff
	// card after the user edits it.
	Prompt string `json:"prompt,omitempty"`
	Path   string `json:"path,omitempty"`
}

// HarnessChoiceResolveResult reports the outcome of resolving a pending
// Harness target choice.
type HarnessChoiceResolveResult struct {
	OK             bool   `json:"ok"`
	Status         string `json:"status"`
	PendingID      string `json:"pendingId,omitempty"`
	Question       string `json:"question,omitempty"`
	RequiresFolder bool   `json:"requiresFolder,omitempty"`
	Started        bool   `json:"started,omitempty"`
	WorkspaceID    string `json:"workspaceId,omitempty"`
	WorkspaceName  string `json:"workspaceName,omitempty"`
	Harness        string `json:"harness,omitempty"`
	HarnessLabel   string `json:"harnessLabel,omitempty"`
	SessionID      string `json:"sessionId,omitempty"`
	Message        string `json:"message,omitempty"`
}
