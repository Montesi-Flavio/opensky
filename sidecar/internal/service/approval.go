package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
)

type approvalBroker struct {
	mu      sync.Mutex
	next    int
	timeout time.Duration
	pending map[string]*pendingApproval
	// grants holds the user's standing "always allow" answers; nil disables
	// them.
	grants *approval.GrantStore
}

type pendingApproval struct {
	taskID   string
	request  approval.Request
	decision chan approval.Decision
}

func newApprovalBroker(timeout time.Duration) *approvalBroker {
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	return &approvalBroker{
		timeout: timeout,
		pending: make(map[string]*pendingApproval),
	}
}

// Lookup reports a standing grant for tool in app (live.GrantLookup).
func (b *approvalBroker) Lookup(tool, app string) (approval.Grant, bool) {
	return b.grants.Lookup(tool, app)
}

func (b *approvalBroker) Prepare(req approval.Request) (*approval.Pending, error) {
	b.mu.Lock()
	b.next++
	id := fmt.Sprintf("apr_%d", b.next)
	pending := &pendingApproval{
		taskID:   req.TaskID,
		request:  req,
		decision: make(chan approval.Decision, 1),
	}
	b.pending[id] = pending
	b.mu.Unlock()

	wait := func(ctx context.Context) (approval.Decision, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		defer b.remove(id)
		timer := time.NewTimer(b.timeout)
		defer timer.Stop()
		select {
		case decision := <-pending.decision:
			return decision, nil
		case <-ctx.Done():
			return approval.Decision{}, ctx.Err()
		case <-timer.C:
			return approval.Decision{
				Allowed: false,
				Reason:  "approval timed out",
			}, nil
		}
	}
	cancel := func() {
		b.remove(id)
	}
	return &approval.Pending{
		RequestID: id,
		Wait:      wait,
		Cancel:    cancel,
	}, nil
}

// Confirm answers a pending request. With always, an allowed grantable
// request also saves a standing grant for its tool in its application, which
// is returned; a request that cannot be granted is allowed once.
func (b *approvalBroker) Confirm(requestID string, allow, always bool) (*approval.Grant, error) {
	b.mu.Lock()
	pending, ok := b.pending[requestID]
	if ok {
		delete(b.pending, requestID)
	}
	b.mu.Unlock()
	if !ok {
		return nil, &Error{
			Code:    CodeApprovalNotFound,
			Message: fmt.Sprintf("approval request %q not found", requestID),
		}
	}
	decision := approval.Decision{Allowed: allow}
	if !allow {
		decision.Reason = "user denied the action"
	}
	req := pending.request
	if allow && always && req.Grantable && req.App != "" && b.grants != nil {
		if grant, err := b.grants.Add(req.ToolName, req.App, req.Title); err == nil {
			decision.Grant = &grant
			decision.Reason = "always allowed from now on"
		}
	}
	pending.decision <- decision
	return decision.Grant, nil
}

func (b *approvalBroker) remove(requestID string) {
	b.mu.Lock()
	delete(b.pending, requestID)
	b.mu.Unlock()
}

func (b *approvalBroker) ClearTask(taskID string) {
	b.mu.Lock()
	for id, pending := range b.pending {
		if pending.taskID == taskID {
			delete(b.pending, id)
		}
	}
	b.mu.Unlock()
}
