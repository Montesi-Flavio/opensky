package live

import (
	"context"
	"strings"
	"sync"
)

const (
	mockModelID        = "mock-live"
	mockAudioFrameGoal = 25 // 500 ms at 20 ms frames
	mockPartialFrame   = 10
)

// MockAdapter is a deterministic in-process provider used by tests and by the
// UI before a real provider key is configured.
type MockAdapter struct {
	script mockScript
}

func NewMockAdapter() *MockAdapter { return &MockAdapter{} }

func (a *MockAdapter) Info() ProviderInfo {
	return ProviderInfo{
		ID:     "mock",
		Name:   "Mock Live",
		Region: "local",
		Models: []ModelInfo{{ID: mockModelID, Label: "Mock Live", Default: true}},
		Capabilities: Capabilities{
			Transports:   []string{"local"},
			AudioInRates: []int{16000},
			AudioOut:     true,
			VideoMode:    VideoModeFrames,
			MaxFPS:       1,
			ToolCalling:  true,
			VADModes:     []string{"local"},
			MaxContext:   32000,
			KeepAlive:    "none",
		},
	}
}

func (a *MockAdapter) Open(ctx context.Context, cfg Config, sink Sink) (Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cfg.Model == "" {
		cfg.Model = mockModelID
	}
	return &mockSession{ctx: ctx, cfg: cfg, sink: sink, script: a.script}, nil
}

type mockSession struct {
	ctx  context.Context
	cfg  Config
	sink Sink

	mu          sync.Mutex
	closed      bool
	frames      int
	partialSent bool
	imagesSeen  int

	script   mockScript
	steps    []mockStep // still to do
	waiting  map[string]bool
	elements []mockElement
	batches  int
}

func (s *mockSession) emit(ev Event) {
	if s.sink != nil {
		s.sink.Emit(ev)
	}
}

func (s *mockSession) SendAudio(ctx context.Context, frame AudioFrame) error {
	if err := mockCheckOpen(s, ctx); err != nil {
		return err
	}
	s.mu.Lock()
	s.frames++
	frames := s.frames
	partial := false
	if frames == mockPartialFrame && !s.partialSent {
		s.partialSent = true
		partial = true
	}
	finish := frames >= mockAudioFrameGoal
	if finish {
		s.frames = 0
		s.partialSent = false
	}
	s.mu.Unlock()

	if partial {
		s.emit(Event{
			Type:   EventInputTranscript,
			ItemID: "mock-input",
			Role:   "user",
			Text:   "mock live",
			Final:  false,
		})
	}
	if finish {
		s.emit(Event{
			Type:   EventInputTranscript,
			ItemID: "mock-input",
			Role:   "user",
			Text:   "mock live transcript",
			Final:  true,
		})
		s.emitReply("Mock live reply.")
	}
	return nil
}

func (s *mockSession) SendFrame(ctx context.Context, frame ImageFrame) error {
	if err := mockCheckOpen(s, ctx); err != nil {
		return err
	}
	if len(frame.JPEG) == 0 {
		return nil
	}
	s.mu.Lock()
	s.imagesSeen++
	s.mu.Unlock()
	return nil
}

func (s *mockSession) SendText(ctx context.Context, text string) error {
	if err := mockCheckOpen(s, ctx); err != nil {
		return err
	}
	s.emit(Event{
		Type:   EventInputTranscript,
		ItemID: "mock-input",
		Role:   "user",
		Text:   text,
		Final:  true,
	})
	if s.startScript(text) {
		return nil
	}
	s.emitReply("Mock live reply to: " + text)
	return nil
}

func (s *mockSession) SendToolResult(ctx context.Context, result ToolResult) error {
	if err := mockCheckOpen(s, ctx); err != nil {
		return err
	}
	if s.scriptResult(result) {
		return nil
	}
	ok := result.OK
	output := result.Output
	if strings.TrimSpace(result.ResultJSON) != "" {
		output = result.ResultJSON
	}
	s.emit(Event{
		Type:          EventToolResult,
		CallID:        result.CallID,
		Name:          result.Name,
		OK:            &ok,
		Output:        output,
		Error:         result.Error,
		Status:        result.Status,
		ObservationID: result.ObservationID,
		Verdict:       result.Verdict,
		Target:        result.Target,
		Question:      result.Question,
		Options:       result.Options,
		Changed:       result.Changed,
		ChangeRatio:   result.ChangeRatio,
		ElapsedMs:     result.ElapsedMs,
	})
	return nil
}

func (s *mockSession) Interrupt(ctx context.Context) error {
	if err := mockCheckOpen(s, ctx); err != nil {
		return err
	}
	s.emit(Event{Type: EventTurnEnd, Reason: "interrupted"})
	return nil
}

func (s *mockSession) Close(_ context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func (s *mockSession) emitReply(text string) {
	const prefix = "Mock live "
	s.emit(Event{Type: EventOutputText, ItemID: "mock-output", Delta: prefix})
	if rest := strings.TrimPrefix(text, prefix); rest != "" {
		s.emit(Event{Type: EventOutputText, ItemID: "mock-output", Delta: rest})
	}
	if s.cfg.OutputAudio {
		s.emit(Event{
			Type:       EventOutputAudio,
			ItemID:     "mock-output",
			PCM:        []byte{0, 0, 0, 0},
			SampleRate: 24000,
			Final:      true,
		})
	}
	s.emit(Event{
		Type:  EventUsage,
		Usage: &Usage{InputTokens: 8, OutputTokens: 4, AudioMs: 500},
	})
	s.emit(Event{Type: EventTurnEnd, Reason: "completed"})
}

func mockCheckOpen(s *mockSession, ctx context.Context) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return context.Canceled
	}
	return nil
}
