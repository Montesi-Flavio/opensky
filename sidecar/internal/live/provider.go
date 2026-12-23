package live

import "context"

// Sink receives normalized events from an adapter. Implementations must be safe
// for concurrent calls from adapter goroutines.
type Sink interface {
	Emit(Event)
}

// SinkFunc adapts a function to Sink.
type SinkFunc func(Event)

func (f SinkFunc) Emit(ev Event) {
	if f != nil {
		f(ev)
	}
}

// Adapter is implemented once per realtime provider. Adapters own the wire
// protocol, authentication, provider event names and provider-specific media
// encodings; callers only speak the normalized Event/AudioFrame/ImageFrame types.
type Adapter interface {
	Info() ProviderInfo
	Open(ctx context.Context, cfg Config, sink Sink) (Session, error)
}

// Session is one live connection to a provider.
type Session interface {
	SendAudio(ctx context.Context, frame AudioFrame) error
	SendFrame(ctx context.Context, frame ImageFrame) error
	SendText(ctx context.Context, text string) error
	SendToolResult(ctx context.Context, result ToolResult) error
	Interrupt(ctx context.Context) error
	Close(ctx context.Context) error
}

// ApprovalModeSession is optionally implemented by provider sessions that can
// suppress model responses while a side-effect approval is pending, so spoken
// approval words are transcribed for local confirmation without also turning
// into a model turn.
type ApprovalModeSession interface {
	SetApprovalPending(pending bool)
}

// StepContextSession is an optional interface for adapters that can deliver a
// screenshot and text handoff as one user turn (for example Gemini
// clientContent). When implemented, step sessions use it instead of separate
// SendFrame + SendText calls.
type StepContextSession interface {
	SendStepContext(ctx context.Context, text string, frame *ImageFrame) error
}

// StepSessionAdapter is implemented by adapters that support opening a fresh
// manual-mode session per Computer Use step so context never grows across
// action turns.
type StepSessionAdapter interface {
	SupportsStepSessions() bool
}
