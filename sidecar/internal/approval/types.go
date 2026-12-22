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
	// App is the target window's process name and Title its title; with
	// Grantable, the user may answer "always allow ToolName in App".
	App       string
	Title     string
	Grantable bool
}

type Decision struct {
	Allowed bool
	Reason  string
	// Grant is set when the user allowed always and the grant was saved.
	Grant *Grant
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
