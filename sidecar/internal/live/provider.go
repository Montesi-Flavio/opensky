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

// ApprovalAnswerSession is optionally implemented by provider sessions that
// treat speech differently until the user decided on the pending approval. The
// approval stays pending (SetApprovalPending) until its tool call ends.
type ApprovalAnswerSession interface {
	ApprovalAnswered()
}
