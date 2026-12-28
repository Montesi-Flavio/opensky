// Package agent implements the turn-based computer-use agent harness:
// messages, planner calls, the tool-call loop and normalized session events.
// Tool execution, policy, approvals and verification are delegated to the
// shared execution core.
package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/execution"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/session"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

const defaultMaxSteps = 24

// Config configures one turn-based agent session.
type Config struct {
	SessionID    string
	Instructions string
	Planner      planner.Planner
	Executor     *execution.Executor
	Tools        *tools.Registry
	ToolOptions  tools.DefinitionOptions
	State        *tools.RunState
	Emit         func(session.Event)
	MaxSteps     int
	// ImageLoader loads a captured frame for the next planner request. When
	// nil, frames are loaded from their local Path when present.
	ImageLoader func(desktop.Frame) (planner.Image, error)
}

// Session is one turn-based agent session. A session can receive multiple user
// messages; the planner remains stateless and the session owns the messages.
type Session struct {
	id           string
	instructions string
	planner      planner.Planner
	executor     *execution.Executor
	tools        *tools.Registry
	toolOptions  tools.DefinitionOptions
	state        *tools.RunState
	emit         func(session.Event)
	maxSteps     int
	imageLoader  func(desktop.Frame) (planner.Image, error)

	mu       sync.Mutex
	messages []planner.Message
	nextCall int

	turnMu     sync.Mutex
	turnCancel context.CancelFunc
	closed     bool
}

// NewSession validates and builds an agent session.
func NewSession(cfg Config) (*Session, error) {
	if cfg.Planner == nil {
		return nil, errors.New("agent: planner is required")
	}
	if cfg.Executor == nil {
		return nil, errors.New("agent: executor is required")
	}
	state := cfg.State
	if state == nil {
		state = tools.NewRunState()
	}
	maxSteps := cfg.MaxSteps
	if maxSteps <= 0 {
		maxSteps = defaultMaxSteps
	}
	id := strings.TrimSpace(cfg.SessionID)
	if id == "" {
		id = fmt.Sprintf("agent-%d", time.Now().UnixMilli())
	}
	return &Session{
		id:           id,
		instructions: cfg.Instructions,
		planner:      cfg.Planner,
		executor:     cfg.Executor,
		tools:        cfg.Tools,
		toolOptions:  cfg.ToolOptions,
		state:        state,
		emit:         cfg.Emit,
		maxSteps:     maxSteps,
		imageLoader:  cfg.ImageLoader,
	}, nil
}

// ID returns the session id.
func (s *Session) ID() string { return s.id }

// Messages returns a copy of the current planner conversation.
func (s *Session) Messages() []planner.Message {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]planner.Message(nil), s.messages...)
}

// SubmitUserText appends a user turn and runs the planner/tool loop until the
// planner returns a final text response, a terminal tool runs, or an error
// occurs.
func (s *Session) SubmitUserText(ctx context.Context, text string) error {
	if s == nil {
		return errors.New("agent: nil session")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("agent: empty user message")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.turnMu.Lock()
	if s.closed {
		s.turnMu.Unlock()
		return errors.New("agent: session is closed")
	}
	turnCtx, cancel := context.WithCancel(ctx)
	s.turnCancel = cancel
	s.turnMu.Unlock()
	defer func() {
		s.turnMu.Lock()
		s.turnCancel = nil
		s.turnMu.Unlock()
		cancel()
	}()

	s.messages = append(s.messages, planner.Message{Role: planner.RoleUser, Text: text})
	s.executor.RecordUserText(text)
	s.emitEvent(session.Event{Type: session.EventInputTranscript, Text: text, Final: true})
	s.emitState(session.StateThinking)

	if err := s.runLoop(turnCtx); err != nil {
		if errors.Is(err, context.Canceled) {
			s.emitState(session.StateReady)
			return err
		}
		s.emitEvent(session.Event{
			Type:      session.EventError,
			Code:      session.ErrorInternal,
			Message:   err.Error(),
			Retryable: false,
		})
		s.emitState(session.StateReady)
		return err
	}
	s.emitState(session.StateReady)
	return nil
}

func (s *Session) runLoop(ctx context.Context) error {
	var defs []model.ToolDefinition
	if s.tools != nil {
		defs = s.tools.Definitions(s.toolOptions)
	}
	for step := 0; step < s.maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		resp, err := s.planner.Complete(ctx, planner.Request{
			Instructions: s.instructions,
			Messages:     append([]planner.Message(nil), s.messages...),
			Tools:        defs,
		})
		if err != nil {
			return fmt.Errorf("planner: %w", err)
		}
		calls := s.normalizeCalls(resp.ToolCalls)
		s.messages = append(s.messages, planner.Message{
			Role:          planner.RoleAssistant,
			Text:          resp.Text,
			Reasoning:     resp.Reasoning,
			ToolCalls:     calls,
			ProviderState: resp.ProviderState,
		})
		if strings.TrimSpace(resp.Text) != "" {
			s.emitEvent(session.Event{
				Type:  session.EventOutputText,
				Text:  resp.Text,
				Final: true,
				Data:  map[string]any{"speak": len(calls) == 0},
			})
			s.executor.RecordAssistantText(resp.Text)
		}
		if resp.Usage != (session.Usage{}) {
			usage := resp.Usage
			s.emitEvent(session.Event{Type: session.EventUsage, Usage: &usage})
		}
		if len(calls) == 0 {
			s.emitEvent(session.Event{Type: session.EventTurnEnd})
			return nil
		}

		s.emitState(session.StateActing)
		// The model wrote all these calls from the same screen and element table.
		seen, elements, sentAt := s.state.LastSent(), s.executor.SentElements(), time.Now()
		for _, call := range calls {
			if err := ctx.Err(); err != nil {
				return err
			}
			s.emitEvent(session.Event{
				Type:      session.EventToolCall,
				CallID:    call.ID,
				Name:      call.Name,
				Arguments: append([]byte(nil), call.Input...),
			})
			scene := seen
			if scene == nil {
				scene = s.state.LastSent()
			}
			result := s.executor.Execute(ctx, execution.Request{Call: call, Scene: scene, Elements: elements, SentAt: sentAt})
			s.emitEvent(execution.ToolResultEvent(call, result))
			s.executor.NoteSent(result)

			message := planner.Message{
				Role:       planner.RoleTool,
				ToolCallID: call.ID,
				ToolName:   call.Name,
				Text:       execution.EncodeToolResultJSON(result),
				IsError:    !result.OK,
			}
			if image, ok := s.frameImage(result); ok {
				message.Images = append(message.Images, image)
			}
			if result.Frame != nil {
				if snapshot := s.snapshotFor(result); snapshot != nil {
					s.state.MarkSent(*snapshot)
				}
			}
			s.messages = append(s.messages, message)
			if result.Terminal {
				s.emitEvent(session.Event{Type: session.EventTurnEnd})
				return nil
			}
		}
		s.emitState(session.StateThinking)
	}
	return fmt.Errorf("agent: max steps (%d) exceeded", s.maxSteps)
}

func (s *Session) normalizeCalls(calls []model.ToolCall) []model.ToolCall {
	out := make([]model.ToolCall, len(calls))
	seen := make(map[string]bool, len(calls))
	for i, call := range calls {
		call.Input = execution.NormalizeToolInput(call.Input)
		if strings.TrimSpace(call.ID) == "" || seen[call.ID] {
			s.nextCall++
			call.ID = fmt.Sprintf("call_%d", s.nextCall)
		}
		seen[call.ID] = true
		out[i] = call
	}
	return out
}

func (s *Session) frameImage(result tools.ToolResult) (planner.Image, bool) {
	if result.Frame == nil {
		return planner.Image{}, false
	}
	loader := s.imageLoader
	if loader == nil {
		loader = loadFrameImage
	}
	image, err := loader(*result.Frame)
	if err != nil {
		return planner.Image{}, false
	}
	return image, true
}

func loadFrameImage(frame desktop.Frame) (planner.Image, error) {
	path := strings.TrimSpace(frame.Path)
	if path == "" {
		return planner.Image{}, errors.New("frame has no path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return planner.Image{}, err
	}
	mime := strings.TrimSpace(frame.MimeType)
	if mime == "" {
		mime = "image/jpeg"
	}
	return planner.Image{
		ID:     frame.ID,
		MIME:   mime,
		Data:   data,
		Width:  frame.Width,
		Height: frame.Height,
	}, nil
}

func (s *Session) snapshotFor(result tools.ToolResult) *desktop.ObservationSnapshot {
	if result.Snapshot != nil {
		return result.Snapshot
	}
	if s.state == nil {
		return nil
	}
	return s.state.Snapshot()
}

func (s *Session) emitState(state string) {
	s.emitEvent(session.Event{Type: session.EventState, State: state})
}

func (s *Session) emitEvent(ev session.Event) {
	if ev.SessionID == "" {
		ev.SessionID = s.id
	}
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if s.emit != nil {
		s.emit(ev)
	}
}

// Interrupt cancels the currently running planner/tool turn.
func (s *Session) Interrupt() {
	if s == nil {
		return
	}
	s.turnMu.Lock()
	cancel := s.turnCancel
	s.turnMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Close prevents new turns and cancels any active turn.
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.turnMu.Lock()
	s.closed = true
	cancel := s.turnCancel
	s.turnMu.Unlock()
	if cancel != nil {
		cancel()
	}
}
