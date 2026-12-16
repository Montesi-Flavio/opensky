package agent

type Task struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	DryRun bool   `json:"dryRun,omitempty"`
}

type State string

const (
	StateIdle      State = "idle"
	StatePlanning  State = "planning"
	StateExecuting State = "executing"
	StateReviewing State = "reviewing"
	StateDone      State = "done"
	StateStopped   State = "stopped"
	StateError     State = "error"
)

func (s State) Terminal() bool {
	return s == StateDone || s == StateStopped || s == StateError
}

type FinishReason string

const (
	FinishDone     FinishReason = "done"
	FinishStopped  FinishReason = "stopped"
	FinishError    FinishReason = "error"
	FinishMaxSteps FinishReason = "max_steps"
	FinishFailed   FinishReason = "failed"
	FinishTimeout  FinishReason = "timeout"
	FinishGuard    FinishReason = "guard"
)

type RunResult struct {
	TaskID       string
	FinishReason FinishReason
	Iterations   int
	Summary      string
	Error        string
	DryRun       bool
	PlannedCount int
}

type EventSink func(Event) error
