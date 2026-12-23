package live

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live/media"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

const (
	frameHeartbeat   = 15 * time.Second
	frameMaxFailures = 3
)

// FrameScheduler captures the active window at a capability-bounded rate,
// encodes JPEG frames in memory, updates tool observation state and sends
// frames to the active adapter. It never writes captured frames to disk.
type FrameScheduler struct {
	sessionID string
	cfg       VideoConfig
	caps      Capabilities
	bridge    desktop.Bridge
	state     *tools.RunState
	send      func(context.Context, ImageFrame) error
	onEvent   func(Event)

	interval time.Duration
	lastHash string
	lastSent time.Time
	failures int
	degraded atomic.Bool

	sending atomic.Bool
	paused  atomic.Bool

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewFrameScheduler(
	sessionID string,
	cfg VideoConfig,
	caps Capabilities,
	bridge desktop.Bridge,
	state *tools.RunState,
	send func(context.Context, ImageFrame) error,
	onEvent func(Event),
) *FrameScheduler {
	fps := cfg.FPS
	if fps <= 0 {
		fps = 1
	}
	if caps.MaxFPS > 0 && fps > caps.MaxFPS {
		fps = caps.MaxFPS
	}
	interval := time.Duration(float64(time.Second) / fps)
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	return &FrameScheduler{
		sessionID: sessionID,
		cfg:       cfg,
		caps:      caps,
		bridge:    bridge,
		state:     state,
		send:      send,
		onEvent:   onEvent,
		interval:  interval,
	}
}

func (s *FrameScheduler) enabled() bool {
	if s == nil || s.bridge == nil || s.state == nil || s.send == nil {
		return false
	}
	if !s.cfg.Enabled || s.caps.VideoMode != VideoModeFrames || s.degraded.Load() {
		return false
	}
	return true
}

// Enabled reports whether this scheduler will send screen frames.
func (s *FrameScheduler) Enabled() bool {
	return s.enabled()
}

// ScreenSharingEnabled reports whether the user enabled screen sharing for this
// session and the provider supports image frames. It stays true if frame
// sending later degrades so tools can report the underlying capture error
// instead of a configuration error.
func (s *FrameScheduler) ScreenSharingEnabled() bool {
	return s != nil && s.cfg.Enabled && s.caps.VideoMode == VideoModeFrames
}

func (s *FrameScheduler) Start(ctx context.Context) {
	if !s.enabled() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.wg.Add(1)
	go s.loop(runCtx)
}

func (s *FrameScheduler) loop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.captureOnce(ctx, false, true); err != nil {
				if errors.Is(err, ErrUnsupported) {
					s.degrade(err)
					return
				}
				s.failures++
				if s.failures >= frameMaxFailures {
					s.degrade(err)
					return
				}
			}
		}
	}
}

// CaptureNow forces a capture and updates observation state. When video is
// enabled, the frame is also sent to the adapter.
func (s *FrameScheduler) CaptureNow(ctx context.Context) (ImageFrame, error) {
	if s == nil || s.bridge == nil || s.state == nil {
		return ImageFrame{}, errors.New("live: screen capture unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.captureOnce(ctx, true, s.enabled())
}

// SnapshotNow captures the latest frame and updates observation state without
// sending it to the provider. Step-session handoffs send it directly to the
// fresh provider connection under their own synchronization.
func (s *FrameScheduler) SnapshotNow(ctx context.Context) (ImageFrame, error) {
	if s == nil || s.bridge == nil || s.state == nil {
		return ImageFrame{}, errors.New("live: screen capture unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.captureOnce(ctx, true, false)
}

// SetPaused suspends automatic periodic frame uploads while the model is
// thinking, acting or speaking. Forced captures (CaptureNow, used after a
// tool action and before a typed turn) still send one fresh frame.
func (s *FrameScheduler) SetPaused(paused bool) {
	if s != nil {
		s.paused.Store(paused)
	}
}

func (s *FrameScheduler) captureOnce(ctx context.Context, force, send bool) (ImageFrame, error) {
	capture, err := s.bridge.Capture(ctx, desktop.CaptureRequest{})
	if err != nil {
		return ImageFrame{}, fmt.Errorf("capture active window: %w", err)
	}
	if capture.Image == nil {
		return ImageFrame{}, errors.New("capture returned no image")
	}
	encoded, err := media.EncodeFrame(capture.Image, media.FrameOptions{
		MaxDimension: s.cfg.MaxWidth,
		Quality:      s.cfg.Quality,
	})
	if err != nil {
		return ImageFrame{}, fmt.Errorf("encode frame: %w", err)
	}
	frame := ImageFrame{
		JPEG:        encoded.JPEG,
		Width:       encoded.Width,
		Height:      encoded.Height,
		TimestampMs: time.Now().UnixMilli(),
		WindowID:    capture.Window.ID,
		Hash:        encoded.Hash,
	}
	// A successful capture breaks any run of consecutive failures, even if
	// the frame is then deduplicated or not sent.
	s.failures = 0
	var sceneSnapshot *desktop.ObservationSnapshot
	if s.state != nil {
		window := capture.Window
		thumbnail := desktop.ThumbnailFromImage(capture.Image)
		observation := desktop.Frame{
			WindowID: window.ID,
			MimeType: "image/jpeg",
			Width:    encoded.Width,
			Height:   encoded.Height,
			Hash:     encoded.Hash,
		}
		s.state.RecordObservationWithImage(&window, &observation, &thumbnail, nil, capture.Image)
		sceneSnapshot = s.state.Snapshot()
	}
	if !send || !s.enabled() {
		return frame, nil
	}
	if !force && s.paused.Load() {
		return frame, nil
	}
	if !force && s.lastHash == frame.Hash && time.Since(s.lastSent) < frameHeartbeat {
		return frame, nil
	}
	if !s.acquireSendSlot(ctx, force) {
		return frame, nil
	}
	defer s.sending.Store(false)
	if err := s.send(ctx, frame); err != nil {
		return frame, err
	}
	if sceneSnapshot != nil {
		s.state.MarkSent(*sceneSnapshot)
	}
	s.lastHash = frame.Hash
	s.lastSent = time.Now()
	return frame, nil
}

func (s *FrameScheduler) acquireSendSlot(ctx context.Context, force bool) bool {
	if s.sending.CompareAndSwap(false, true) {
		return true
	}
	if !force {
		return false
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if s.sending.CompareAndSwap(false, true) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(10 * time.Millisecond):
		}
	}
	return false
}

func (s *FrameScheduler) degrade(err error) {
	if !s.degraded.CompareAndSwap(false, true) {
		return
	}
	if s.onEvent != nil {
		s.onEvent(Event{
			Type:      EventError,
			Code:      ErrorMedia,
			Message:   "screen capture unavailable: " + err.Error(),
			Retryable: true,
		})
	}
}

func (s *FrameScheduler) Stop() {
	if s == nil {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}
