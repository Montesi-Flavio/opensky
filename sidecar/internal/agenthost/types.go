// Package agenthost is the Go client and supervisor for the independent
// iCode Dive Agent Host (agent-host/). It speaks the versioned NDJSON
// protocol over the profile-scoped local socket or Windows named pipe.
package agenthost

import (
	"encoding/json"
	"fmt"
)

const ProtocolVersion = 2

type HarnessCapabilities struct {
	PromptInput     string   `json:"promptInput"`
	Streaming       bool     `json:"streaming"`
	ToolEvents      bool     `json:"toolEvents"`
	Resume          string   `json:"resume"`
	PermissionModes []string `json:"permissionModes"`
	Cancel          string   `json:"cancel"`
}

type HarnessSummary struct {
	ID                 string              `json:"id"`
	Label              string              `json:"label"`
	Command            string              `json:"command"`
	Resumable          bool                `json:"resumable"`
	SupportsUnattended bool                `json:"supportsUnattended"`
	Tier               string              `json:"tier"`
	Capabilities       HarnessCapabilities `json:"capabilities"`
}

type HarnessDetection struct {
	Harness string `json:"harness"`
	Status  string `json:"status"`
	Command string `json:"command,omitempty"`
	Version string `json:"version,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

type HarnessDetectionPayload struct {
	Results []HarnessDetection `json:"results"`
}

type ListHarnessesPayload struct {
	Harnesses []HarnessSummary `json:"harnesses"`
}

type CreateOrAttachParams struct {
	SessionID       string            `json:"sessionId"`
	Harness         string            `json:"harness"`
	Cwd             string            `json:"cwd"`
	Prompt          string            `json:"prompt,omitempty"`
	ResumeSessionID string            `json:"resumeSessionId,omitempty"`
	PermissionMode  string            `json:"permissionMode,omitempty"`
	Env             map[string]string `json:"env,omitempty"`
	AttachOnly      bool              `json:"attachOnly,omitempty"`
}

type AgentEventPayload struct {
	Kind            string `json:"kind"`
	Text            string `json:"text,omitempty"`
	Name            string `json:"name,omitempty"`
	Detail          string `json:"detail,omitempty"`
	NativeSessionID string `json:"nativeSessionId,omitempty"`
}

type AgentEventRecord struct {
	Seq     int64             `json:"seq"`
	Payload AgentEventPayload `json:"payload"`
}

type SessionSnapshot struct {
	NextSeq   int64              `json:"nextSeq"`
	Events    []AgentEventRecord `json:"events"`
	Truncated bool               `json:"truncated"`
}

type SessionInfo struct {
	SessionID       string  `json:"sessionId"`
	IncarnationID   string  `json:"incarnationId"`
	Harness         string  `json:"harness"`
	PermissionMode  string  `json:"permissionMode"`
	Cwd             string  `json:"cwd"`
	Pid             int     `json:"pid"`
	Status          string  `json:"status"`
	ExitCode        *int    `json:"exitCode"`
	NativeSessionID *string `json:"nativeSessionId"`
	StopRequested   bool    `json:"stopRequested"`
	CreatedAt       int64   `json:"createdAt"`
	StartedAt       *int64  `json:"startedAt"`
	FinishedAt      *int64  `json:"finishedAt"`
	Error           *string `json:"error"`
}

type CreateOrAttachPayload struct {
	SessionInfo
	Created  bool            `json:"created"`
	Snapshot SessionSnapshot `json:"snapshot"`
}

type SessionSnapshotPayload struct {
	SessionInfo
	Snapshot SessionSnapshot `json:"snapshot"`
}

type KillPayload struct {
	Signaled bool `json:"signaled"`
}

type ShutdownIfIdlePayload struct {
	Shutdown         bool   `json:"shutdown"`
	Reason           string `json:"reason,omitempty"`
	LiveSessions     int    `json:"liveSessions"`
	ConnectedClients int    `json:"connectedClients"`
}

// Event is one server-pushed host event, normalized for the sidecar.
type Event struct {
	Type          string
	SessionID     string
	IncarnationID string
	Pid           int
	Seq           int64
	Payload       *AgentEventPayload
	ExitCode      *int
	Signal        *int
	Requested     bool
	Status        string
	FromSeq       int64
	ToSeq         int64
	Message       string
}

type HostError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

func (e *HostError) Error() string {
	if e == nil {
		return "agent host error"
	}
	if e.Detail != "" {
		return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Detail)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

type wireMessage struct {
	Type            string          `json:"type"`
	ID              string          `json:"id"`
	Ok              *bool           `json:"ok"`
	ProtocolVersion int             `json:"protocolVersion"`
	HostPid         int             `json:"hostPid"`
	StartedAt       int64           `json:"startedAt"`
	HostVersion     string          `json:"hostVersion"`
	Error           *HostError      `json:"error"`
	Payload         json.RawMessage `json:"payload"`
	Event           string          `json:"event"`
	SessionID       string          `json:"sessionId"`
	IncarnationID   string          `json:"incarnationId"`
	Pid             int             `json:"pid"`
	Seq             int64           `json:"seq"`
	ExitCode        *int            `json:"exitCode"`
	Signal          *int            `json:"signal"`
	Requested       bool            `json:"requested"`
	Status          string          `json:"status"`
	FromSeq         int64           `json:"fromSeq"`
	ToSeq           int64           `json:"toSeq"`
	Message         string          `json:"message"`
}

type HostMeta struct {
	Pid             int    `json:"pid"`
	StartedAt       int64  `json:"startedAt"`
	ProtocolVersion int    `json:"protocolVersion"`
	HostVersion     string `json:"hostVersion"`
	Socket          string `json:"socket"`
	TokenFile       string `json:"tokenFile"`
}
