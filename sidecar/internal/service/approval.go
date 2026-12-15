package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
)

type approvalBroker struct {
	mu      sync.Mutex
	next    int
	timeout time.Duration
	pending map[string]*pendingApproval
}

type pendingApproval struct {
	taskID   string
	decision chan agent.ApprovalDecision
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

func (b *approvalBroker) Prepare(req agent.ApprovalRequest) (*agent.PendingApproval, error) {
	b.mu.Lock()
	b.next++
	id := fmt.Sprintf("apr_%d", b.next)
	pending := &pendingApproval{
		taskID:   req.TaskID,
		decision: make(chan agent.ApprovalDecision, 1),
	}
	b.pending[id] = pending
	b.mu.Unlock()

	wait := func(ctx context.Context) (agent.ApprovalDecision, error) {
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
			return agent.ApprovalDecision{}, ctx.Err()
		case <-timer.C:
			return agent.ApprovalDecision{
				Allowed: false,
				Reason:  "approval timed out",
			}, nil
		}
	}
	cancel := func() {
		b.remove(id)
	}
	return &agent.PendingApproval{
		RequestID: id,
		Wait:      wait,
		Cancel:    cancel,
	}, nil
}

func (b *approvalBroker) Confirm(requestID string, allow bool) error {
	b.mu.Lock()
	pending, ok := b.pending[requestID]
	if ok {
		delete(b.pending, requestID)
	}
	b.mu.Unlock()
	if !ok {
		return &Error{
			Code:    CodeApprovalNotFound,
			Message: fmt.Sprintf("approval request %q not found", requestID),
		}
	}
	decision := agent.ApprovalDecision{Allowed: allow}
	if !allow {
		decision.Reason = "user denied the action"
	}
	pending.decision <- decision
	return nil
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
