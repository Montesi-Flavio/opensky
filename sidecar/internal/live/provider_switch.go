package live

import (
	"context"
	"sync"
)

// switchingSession is the provider-neutral Session handed to the runtime.
// It forwards every call to the current underlying provider connection so the
// manager can replace the connection (stateless step sessions, listener reset)
// without rewiring ToolBridge, FrameScheduler or the audio pump.
type switchingSession struct {
	mu              sync.RWMutex
	current         Session
	approvalPending bool
}

func newSwitchingSession(initial Session) *switchingSession {
	return &switchingSession{current: initial}
}

func (s *switchingSession) Swap(next Session) Session {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	old := s.current
	s.current = next
	pending := s.approvalPending
	s.mu.Unlock()
	if pending {
		if aware, ok := next.(ApprovalModeSession); ok {
			aware.SetApprovalPending(true)
		}
	}
	return old
}

func (s *switchingSession) Current() Session {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

func (s *switchingSession) with(fn func(Session) error) error {
	if s == nil {
		return ErrClosed
	}
	s.mu.RLock()
	current := s.current
	s.mu.RUnlock()
	if current == nil {
		return ErrClosed
	}
	return fn(current)
}

func (s *switchingSession) SendAudio(ctx context.Context, frame AudioFrame) error {
	return s.with(func(session Session) error { return session.SendAudio(ctx, frame) })
}

func (s *switchingSession) SendFrame(ctx context.Context, frame ImageFrame) error {
	return s.with(func(session Session) error { return session.SendFrame(ctx, frame) })
}

func (s *switchingSession) SendText(ctx context.Context, text string) error {
	return s.with(func(session Session) error { return session.SendText(ctx, text) })
}

func (s *switchingSession) SendToolResult(ctx context.Context, result ToolResult) error {
	return s.with(func(session Session) error { return session.SendToolResult(ctx, result) })
}

func (s *switchingSession) Interrupt(ctx context.Context) error {
	return s.with(func(session Session) error { return session.Interrupt(ctx) })
}

func (s *switchingSession) Close(ctx context.Context) error {
	return s.with(func(session Session) error { return session.Close(ctx) })
}

func (s *switchingSession) SetApprovalPending(pending bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.approvalPending = pending
	current := s.current
	s.mu.Unlock()
	if aware, ok := current.(ApprovalModeSession); ok {
		aware.SetApprovalPending(pending)
	}
}
