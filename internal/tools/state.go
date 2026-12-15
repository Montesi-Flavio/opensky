package tools

import (
	"sync"

	"github.com/icodehq/icode-dive/internal/desktop"
)

// RunState holds per-run observation state. It is intentionally isolated per
// task so tools can validate windows and frames without cross-task leakage.
type RunState struct {
	mu     sync.Mutex
	window *desktop.WindowInfo
	frame  *desktop.Frame
}

func NewRunState() *RunState {
	return &RunState{}
}

func (s *RunState) SetObservation(window *desktop.WindowInfo, frame *desktop.Frame) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if window != nil {
		copied := *window
		s.window = &copied
	} else {
		s.window = nil
	}
	if frame != nil {
		copied := *frame
		s.frame = &copied
	} else {
		s.frame = nil
	}
}

func (s *RunState) Observation() (*desktop.WindowInfo, *desktop.Frame) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var window *desktop.WindowInfo
	var frame *desktop.Frame
	if s.window != nil {
		copied := *s.window
		window = &copied
	}
	if s.frame != nil {
		copied := *s.frame
		frame = &copied
	}
	return window, frame
}
