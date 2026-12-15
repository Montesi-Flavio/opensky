package tools

import (
	"sync"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// RunState holds per-run observation state. It is intentionally isolated per
// task so tools can validate windows and frames without cross-task leakage.
type RunState struct {
	mu     sync.Mutex
	window *desktop.WindowInfo
	frame  *desktop.Frame
	thumb  *desktop.Thumbnail
	diff   *desktop.DiffResult
	plan   []string
}

func NewRunState() *RunState {
	return &RunState{}
}

func (s *RunState) SetObservation(window *desktop.WindowInfo, frame *desktop.Frame) {
	s.RecordObservation(window, frame, nil, nil)
}

func (s *RunState) RecordObservation(
	window *desktop.WindowInfo,
	frame *desktop.Frame,
	thumb *desktop.Thumbnail,
	diff *desktop.DiffResult,
) {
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
	if thumb != nil {
		copied := *thumb
		copied.Gray = append([]byte(nil), thumb.Gray...)
		s.thumb = &copied
	} else {
		s.thumb = nil
	}
	if diff != nil {
		copied := *diff
		copied.DirtyRects = append([]desktop.DirtyRect(nil), diff.DirtyRects...)
		s.diff = &copied
	} else {
		s.diff = nil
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

func (s *RunState) Thumbnail() *desktop.Thumbnail {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.thumb == nil {
		return nil
	}
	copied := *s.thumb
	copied.Gray = append([]byte(nil), s.thumb.Gray...)
	return &copied
}

func (s *RunState) LastDiff() *desktop.DiffResult {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.diff == nil {
		return nil
	}
	copied := *s.diff
	copied.DirtyRects = append([]desktop.DirtyRect(nil), s.diff.DirtyRects...)
	return &copied
}

func (s *RunState) SetPlan(items []string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plan = append([]string(nil), items...)
}

func (s *RunState) Plan() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.plan...)
}
