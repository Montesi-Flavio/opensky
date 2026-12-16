package live

import (
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

// ApprovalBroker is the subset of the service approval broker the live
// controller needs. The service approver implements it.
type ApprovalBroker interface {
	Prepare(req agent.ApprovalRequest) (*agent.PendingApproval, error)
	ClearTask(taskID string)
}

// Dependencies are shared runtime services injected into live sessions.
type Dependencies struct {
	Bridge       desktop.Bridge
	Tools        *tools.Registry
	Approver     ApprovalBroker
	PolicyConfig policy.Config
	DataDir      string
	SettleDelay  time.Duration
}

func (d Dependencies) withDefaults() Dependencies {
	if d.SettleDelay <= 0 {
		d.SettleDelay = tools.DefaultActionSettle
	}
	return d
}
