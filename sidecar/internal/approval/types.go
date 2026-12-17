package approval

import (
	"context"
	"encoding/json"
)

type Request struct {
	TaskID     string
	ToolCallID string
	ToolName   string
	Input      json.RawMessage
	Reason     string
}

type Decision struct {
	Allowed bool
	Reason  string
}

// Pending is returned by a broker after registering a pending request. Wait
// blocks until the user responds, the broker times out, or ctx is canceled.
type Pending struct {
	RequestID string
	Wait      func(ctx context.Context) (Decision, error)
	Cancel    func()
}

type Broker interface {
	Prepare(req Request) (*Pending, error)
}
