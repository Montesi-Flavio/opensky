package live

import (
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

// ApprovalBroker is the subset of the service approval broker the live
// controller needs. The service approver implements it.
type ApprovalBroker interface {
	Prepare(req approval.Request) (*approval.Pending, error)
	ClearTask(taskID string)
}

// GrantLookup finds the user's standing "always allow" for a tool in an
// application (by process name). The service approval broker implements it.
type GrantLookup interface {
	Lookup(tool, app string) (approval.Grant, bool)
}

// Dependencies are shared runtime services injected into live sessions.
type Dependencies struct {
	Bridge          desktop.Bridge
	Tools           *tools.Registry
	Approver        ApprovalBroker
	Grants          GrantLookup
	PolicyConfig    policy.Config
	DataDir         string
	SettleDelay     time.Duration
	SettleMax       time.Duration
	Verifier        verify.Verifier
	Grounder        grounding.Grounder
	ClarifyMode     clarification.Mode
	ClarifyAnalyzer clarification.Analyzer
	DisableStale    bool
	DisableVerifier bool
	DisableFencing  bool
}

func (d Dependencies) withDefaults() Dependencies {
	if d.SettleDelay <= 0 {
		d.SettleDelay = tools.DefaultActionSettle
	}
	if d.Verifier == nil {
		d.Verifier = verify.NewOS()
	}
	return d
}
