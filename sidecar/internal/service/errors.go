package service

const (
	CodeTaskBusy         = "task_busy"
	CodeTaskNotFound     = "task_not_found"
	CodeInvalidParams    = "invalid_params"
	CodeApprovalNotFound = "approval_not_found"
	CodeVoiceBusy        = "voice_busy"
	CodeVoiceNotFound    = "voice_not_found"
	CodeLiveBusy         = "live_busy"
	CodeLiveNotFound     = "live_not_found"
	CodeRunNotFound      = "run_not_found"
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
