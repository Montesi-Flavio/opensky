package tools

import (
	"image"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// RunState holds per-run observation state. It is intentionally isolated per
// task so tools can validate windows and frames without cross-task leakage.
type RunState struct {
	mu             sync.Mutex
	window         *desktop.WindowInfo
	frame          *desktop.Frame
	thumb          *desktop.Thumbnail
	diff           *desktop.DiffResult
	img            image.Image
	elements       []desktop.Element
	elementFrameID string
	crops          map[string]desktop.Rect
	cropOrder      []string
	plan           []string
	revision       uint64
	capturedAt     time.Time
	lastSent       *desktop.ObservationSnapshot
	lastDrawing    *drawFrame
}

func NewRunState() *RunState {
	return &RunState{}
}

func (s *RunState) SetObservation(window *desktop.WindowInfo, frame *desktop.Frame) {
	s.RecordObservation(window, frame, nil, nil)
	if s == nil {
		return
	}
	s.mu.Lock()
	s.elements = nil
	s.elementFrameID = ""
	s.crops = nil
	s.cropOrder = nil
	s.mu.Unlock()
}

func (s *RunState) RecordObservation(
	window *desktop.WindowInfo,
	frame *desktop.Frame,
	thumb *desktop.Thumbnail,
	diff *desktop.DiffResult,
) {
	s.RecordObservationWithImage(window, frame, thumb, diff, nil)
}

// RecordObservationWithImage records an observation and the raw captured
// image used for target-local verification and precise post-action diffs.
func (s *RunState) RecordObservationWithImage(
	window *desktop.WindowInfo,
	frame *desktop.Frame,
	thumb *desktop.Thumbnail,
	diff *desktop.DiffResult,
	img image.Image,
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
		copied.Crop = cloneRectPtr(frame.Crop)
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
	s.img = img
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
		copied.Crop = cloneRectPtr(s.frame.Crop)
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
	frame := *s.frame
	frame.Crop = cloneRectPtr(s.frame.Crop)
	return &desktop.ObservationSnapshot{
		Window:     *s.window,
		Frame:      frame,
		Thumbnail:  cloneThumbnail(s.thumb),
		Image:      s.img,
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
	copied.Frame.Crop = cloneRectPtr(snapshot.Frame.Crop)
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
	copied.Frame.Crop = cloneRectPtr(s.lastSent.Frame.Crop)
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

// setDrawing remembers where the last figure was drawn, to add to it.
func (s *RunState) setDrawing(frame *drawFrame) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastDrawing = frame
}

func (s *RunState) drawing() *drawFrame {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastDrawing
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

func cloneRectPtr(r *desktop.Rect) *desktop.Rect {
	if r == nil {
		return nil
	}
	copied := *r
	return &copied
}

// Image returns the raw captured image for the current observation, if any.
func (s *RunState) Image() image.Image {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.img
}

// SetElements installs the accessibility element table for frameID.
func (s *RunState) SetElements(frameID string, elements []desktop.Element) {
	if s == nil {
		return
	}
	copied := make([]desktop.Element, len(elements))
	copy(copied, elements)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.elementFrameID = frameID
	s.elements = copied
}

// Elements returns the most recent accessibility element table and its frame.
func (s *RunState) Elements() (string, []desktop.Element) {
	if s == nil {
		return "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.elementFrameID, append([]desktop.Element(nil), s.elements...)
}

// RecordCrop registers a cropped inspection frame's normalized full-window
// region so targets can address coordinates inside that crop by frame_id.
func (s *RunState) RecordCrop(frameID string, crop desktop.Rect) {
	if s == nil || frameID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.crops == nil {
		s.crops = make(map[string]desktop.Rect)
	}
	if _, exists := s.crops[frameID]; !exists {
		s.cropOrder = append(s.cropOrder, frameID)
	}
	s.crops[frameID] = crop
	for len(s.cropOrder) > 8 {
		oldest := s.cropOrder[0]
		s.cropOrder = s.cropOrder[1:]
		delete(s.crops, oldest)
	}
}

// Crop returns the normalized region for a cropped inspection frame.
func (s *RunState) Crop(frameID string) (desktop.Rect, bool) {
	if s == nil {
		return desktop.Rect{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.crops == nil {
		return desktop.Rect{}, false
	}
	crop, ok := s.crops[frameID]
	return crop, ok
}
