package agent

import (
	"context"
	"encoding/json"
)

type ApprovalRequest struct {
	TaskID     string
	ToolCallID string
	ToolName   string
	Input      json.RawMessage
	Reason     string
}

type ApprovalDecision struct {
	Allowed bool
	Reason  string
}

// PendingApproval is returned by an ApprovalBroker after registering a pending
// request. Wait blocks until the user responds, the broker times out, or ctx is
// canceled. Cancel removes the pending request if it was never awaited.
type PendingApproval struct {
	RequestID string
	Wait      func(ctx context.Context) (ApprovalDecision, error)
	Cancel    func()
}

type ApprovalBroker interface {
	Prepare(req ApprovalRequest) (*PendingApproval, error)
}
