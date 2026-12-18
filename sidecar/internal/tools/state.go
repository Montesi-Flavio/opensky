package tools

import (
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// RunState holds per-run observation state. It is intentionally isolated per
// task so tools can validate windows and frames without cross-task leakage.
type RunState struct {
	mu         sync.Mutex
	window     *desktop.WindowInfo
	frame      *desktop.Frame
	thumb      *desktop.Thumbnail
	diff       *desktop.DiffResult
	plan       []string
	revision   uint64
	capturedAt time.Time
	lastSent   *desktop.ObservationSnapshot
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
	s.revision++
	s.capturedAt = time.Now().UTC()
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

// Snapshot returns the current observation together with its revision.
func (s *RunState) Snapshot() *desktop.ObservationSnapshot {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.window == nil || s.frame == nil {
		return nil
	}
	return &desktop.ObservationSnapshot{
		Window:     *s.window,
		Frame:      *s.frame,
		Thumbnail:  cloneThumbnail(s.thumb),
		CapturedAt: s.capturedAt,
		Revision:   s.revision,
	}
}

// MarkSent records the exact screen snapshot that was forwarded to the model.
func (s *RunState) MarkSent(snapshot desktop.ObservationSnapshot) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := snapshot
	copied.Thumbnail = cloneThumbnail(&snapshot.Thumbnail)
	s.lastSent = &copied
}

// LastSent returns the latest screen snapshot sent to the model, if any.
func (s *RunState) LastSent() *desktop.ObservationSnapshot {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastSent == nil {
		return nil
	}
	copied := *s.lastSent
	copied.Thumbnail = cloneThumbnail(&s.lastSent.Thumbnail)
	return &copied
}

func cloneThumbnail(thumb *desktop.Thumbnail) desktop.Thumbnail {
	if thumb == nil {
		return desktop.Thumbnail{}
	}
	copied := *thumb
	copied.Gray = append([]byte(nil), thumb.Gray...)
	return copied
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
