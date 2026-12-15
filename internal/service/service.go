package service

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/internal/agent"
	"github.com/icodehq/icode-dive/internal/config"
	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
	"github.com/icodehq/icode-dive/internal/store"
	"github.com/icodehq/icode-dive/internal/tools"
)

type PingResult struct {
	Pong    bool   `json:"pong"`
	Version string `json:"version"`
}

type SubmitResult struct {
	TaskID   string `json:"taskId"`
	Accepted bool   `json:"accepted"`
}

type StopResult struct {
	OK bool `json:"ok"`
}

type activeTask struct {
	id     string
	cancel context.CancelFunc
}

type Service struct {
	cfg         config.Config
	modelClient model.Model
	registry    *tools.Registry
	bridge      desktop.Bridge
	journal     store.Journal

	baseCtx    context.Context
	baseCancel context.CancelFunc

	mu       sync.Mutex
	active   *activeTask
	nextTask int
	wg       sync.WaitGroup
}

func New(cfg config.Config, m model.Model, bridge desktop.Bridge, journal store.Journal) *Service {
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = 8
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = config.DefaultDataDir()
	}
	registry := tools.NewRegistry(
		tools.ObserveTool{},
		tools.ClickTool{},
		tools.TypeTool{},
		tools.PressTool{},
		tools.ScrollTool{},
		tools.DoneTool{},
		tools.FailTool{},
	)
	baseCtx, baseCancel := context.WithCancel(context.Background())

	return &Service{
		cfg:         cfg,
		modelClient: m,
		registry:    registry,
		bridge:      bridge,
		journal:     journal,
		baseCtx:     baseCtx,
		baseCancel:  baseCancel,
	}
}

func (s *Service) Ping() PingResult {
	return PingResult{Pong: true, Version: s.cfg.Version}
}

func (s *Service) Config() config.Config {
	return s.cfg
}

// SubmitTask starts a run asynchronously. Phase 0B allows one active task at a
// time; a second submit returns CodeTaskBusy.
func (s *Service) SubmitTask(text string, sink agent.EventSink) (SubmitResult, error) {
	if strings.TrimSpace(text) == "" {
		return SubmitResult{}, &Error{Code: CodeInvalidParams, Message: "text is required"}
	}

	s.mu.Lock()
	if s.active != nil {
		s.mu.Unlock()
		return SubmitResult{}, &Error{Code: CodeTaskBusy, Message: "a task is already running"}
	}

	taskID := fmt.Sprintf("task_%d", s.nextTask+1)
	runID := fmt.Sprintf("%s-%d", taskID, time.Now().UnixMilli())
	framesDir := filepath.Join(s.cfg.DataDir, "runs", runID, "frames")
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: framesDir})
	if err != nil {
		s.mu.Unlock()
		return SubmitResult{}, fmt.Errorf("create frame store: %w", err)
	}

	s.nextTask++
	ctx, cancel := context.WithCancel(s.baseCtx)
	active := &activeTask{id: taskID, cancel: cancel}
	s.active = active
	s.wg.Add(1)

	env := tools.ToolEnv{
		Desktop:     s.bridge,
		Frames:      frames,
		State:       tools.NewRunState(),
		SettleDelay: tools.DefaultActionSettle,
	}
	loop := agent.NewLoop(s.modelClient, s.registry, env, s.journal, s.cfg.MaxSteps)
	s.mu.Unlock()

	wrapped := func(ev agent.Event) error {
		if ev.Type == agent.EventRunEnd {
			s.clearActive(active)
		}
		if sink != nil {
			return sink(ev)
		}
		return nil
	}

	go func() {
		defer s.wg.Done()
		defer cancel()
		_ = loop.Run(ctx, agent.Task{ID: taskID, Text: text}, wrapped)
		s.clearActive(active)
	}()

	return SubmitResult{TaskID: taskID, Accepted: true}, nil
}

// Stop cancels the active task. An empty taskID targets the active task; when
// nothing is running it is an idempotent no-op.
func (s *Service) Stop(taskID string) (StopResult, error) {
	s.mu.Lock()
	active := s.active
	if active == nil {
		s.mu.Unlock()
		return StopResult{OK: true}, nil
	}
	if taskID != "" && taskID != active.id {
		s.mu.Unlock()
		return StopResult{}, &Error{
			Code:    CodeTaskNotFound,
			Message: fmt.Sprintf("task %q is not running", taskID),
		}
	}
	cancel := active.cancel
	s.mu.Unlock()

	cancel()
	return StopResult{OK: true}, nil
}

func (s *Service) Shutdown(timeout time.Duration) error {
	s.baseCancel()
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(timeout):
		return context.DeadlineExceeded
	}
}

func (s *Service) clearActive(active *activeTask) {
	s.mu.Lock()
	if s.active == active {
		s.active = nil
	}
	s.mu.Unlock()
}
