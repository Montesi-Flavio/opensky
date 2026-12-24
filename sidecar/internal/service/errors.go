package service

const (
	CodeInvalidParams     = "invalid_params"
	CodeApprovalNotFound  = "approval_not_found"
	CodeLiveBusy          = "live_busy"
	CodeLiveNotFound      = "live_not_found"
	CodeAgentBusy         = "agent_busy"
	CodeAgentNotFound     = "agent_not_found"
	CodeSpeechUnavailable = "speech_unavailable"
	CodeRunNotFound       = "run_not_found"
)

type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}
