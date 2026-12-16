package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/voice"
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

type ConfirmResult struct {
	OK bool `json:"ok"`
}

type RunListResult struct {
	Runs []store.RunMeta `json:"runs"`
}

type RunGetResult struct {
	Meta   store.RunMeta     `json:"meta"`
	Events []json.RawMessage `json:"events"`
}

type RunsClearResult struct {
	OK bool `json:"ok"`
}

type activeTask struct {
	id     string
	runID  string
	cancel context.CancelFunc
}

type Service struct {
	cfg         config.Config
	modelClient model.Model
	registry    *tools.Registry
	bridge      desktop.Bridge
	journal     store.Journal
	approver    *approvalBroker
	voice       *voiceManager
	live        *live.Manager

	baseCtx    context.Context
	baseCancel context.CancelFunc

	mu          sync.Mutex
	active      *activeTask
	preview     *activeTask
	nextTask    int
	nextPreview int
	wg          sync.WaitGroup
}

func New(cfg config.Config, m model.Model, bridge desktop.Bridge, journal store.Journal) *Service {
	if strings.TrimSpace(cfg.Policy) == "" {
		cfg.Policy = config.PolicyReview
	}
	if cfg.MaxActions <= 0 {
		cfg.MaxActions = 50
	}
	if cfg.ApprovalTimeout <= 0 {
		cfg.ApprovalTimeout = 5 * time.Minute
	}
	if cfg.ContextTokens <= 0 {
		cfg.ContextTokens = agent.DefaultContextTokens
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = config.DefaultDataDir()
	}
	registry := tools.NewRegistry(
		tools.ObserveTool{},
		tools.WaitForChangeTool{},
		tools.PlanTool{},
		tools.MarkTool{},
		tools.ClickTool{},
		tools.TypeTool{},
		tools.PressTool{},
		tools.ScrollTool{},
		tools.DragTool{},
		tools.ObserveRegionTool{},
		tools.OpenURLTool{},
		tools.OpenAppTool{},
		tools.DoneTool{},
		tools.FailTool{},
	)
	baseCtx, baseCancel := context.WithCancel(context.Background())

	svc := &Service{
		cfg:         cfg,
		modelClient: m,
		registry:    registry,
		bridge:      bridge,
		journal:     journal,
		approver:    newApprovalBroker(cfg.ApprovalTimeout),
		baseCtx:     baseCtx,
		baseCancel:  baseCancel,
	}
	svc.voice = newVoiceManager(cfg, baseCtx)
	svc.live = live.NewManager(
		live.NewRegistry(live.NewMockAdapter()),
		baseCtx,
		live.WithDependencies(live.Dependencies{
			Bridge:   bridge,
			Tools:    registry,
			Approver: svc.approver,
			PolicyConfig: policy.Config{
				Mode:              policy.Mode(cfg.Policy),
				MaxActions:        cfg.MaxActions,
				MinActionInterval: cfg.MinActionInterval,
			},
			DataDir:     cfg.DataDir,
			SettleDelay: tools.DefaultActionSettle,
		}),
	)
	return svc
}

func (s *Service) Ping() PingResult {
	return PingResult{Pong: true, Version: s.cfg.Version}
}

// ActiveWindow reports the current foreground desktop window.
func (s *Service) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return s.bridge.ActiveWindow(ctx)
}

// FocusWindow brings a desktop window back to the foreground.
func (s *Service) FocusWindow(ctx context.Context, windowID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return s.bridge.FocusWindow(ctx, windowID)
}

func (s *Service) Config() config.Config {
	return s.cfg
}

// CheckModel runs the provider's optional connectivity/capability check.
// API keys are never included in the result.
func (s *Service) CheckModel(ctx context.Context) model.CheckResult {
	if ctx == nil {
		ctx = context.Background()
	}
	if checker, ok := s.modelClient.(model.Checker); ok {
		result := checker.Check(ctx)
		if result.Provider == "" {
			result.Provider = s.cfg.Mode
		}
		if result.Model == "" {
			result.Model = s.cfg.Model
		}
		if result.BaseURL == "" {
			result.BaseURL = s.cfg.BaseURL
		}
		return result
	}
	return model.CheckResult{
		OK:        true,
		Provider:  s.cfg.Mode,
		Model:     s.cfg.Model,
		BaseURL:   s.cfg.BaseURL,
		Available: true,
	}
}

// SubmitTask starts a run asynchronously. Phase 0B allows one active task at a
// time; a second submit returns CodeTaskBusy.
func (s *Service) SubmitTask(text string, sink agent.EventSink) (SubmitResult, error) {
	if strings.TrimSpace(text) == "" {
		return SubmitResult{}, &Error{Code: CodeInvalidParams, Message: "text is required"}
	}

	s.mu.Lock()
	if s.active != nil || s.preview != nil || (s.live != nil && s.live.Active()) {
		s.mu.Unlock()
		return SubmitResult{}, &Error{Code: CodeTaskBusy, Message: "a task is already running"}
	}

	taskID := fmt.Sprintf("task_%d", s.nextTask+1)
	runID := fmt.Sprintf("%s-%d", taskID, time.Now().UnixMilli())
	runDir := filepath.Join(s.cfg.DataDir, "runs", runID)
	framesDir := filepath.Join(runDir, "frames")
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: framesDir})
	if err != nil {
		s.mu.Unlock()
		return SubmitResult{}, fmt.Errorf("create frame store: %w", err)
	}
	runJournal, err := store.NewFileJournal(filepath.Join(runDir, "journal.jsonl"))
	if err != nil {
		s.mu.Unlock()
		return SubmitResult{}, fmt.Errorf("create run journal: %w", err)
	}
	meta := store.RunMeta{
		RunID:     runID,
		TaskID:    taskID,
		Text:      text,
		StartedAt: time.Now().UTC(),
		Policy:    s.cfg.Policy,
		Mode:      s.cfg.Mode,
		Model:     s.cfg.Model,
	}
	if err := store.WriteRunMeta(runDir, meta); err != nil {
		_ = runJournal.Close()
		s.mu.Unlock()
		return SubmitResult{}, fmt.Errorf("write run metadata: %w", err)
	}
	var taskJournal store.Journal = runJournal
	if s.journal != nil {
		taskJournal = store.NewMultiJournal(runJournal, s.journal)
	}

	s.nextTask++
	var (
		ctx    context.Context
		cancel context.CancelFunc
	)
	if s.cfg.MaxDuration > 0 {
		ctx, cancel = context.WithTimeout(s.baseCtx, s.cfg.MaxDuration)
	} else {
		ctx, cancel = context.WithCancel(s.baseCtx)
	}
	active := &activeTask{id: taskID, runID: runID, cancel: cancel}
	s.active = active
	s.wg.Add(1)

	env := tools.ToolEnv{
		Desktop:     s.bridge,
		Frames:      frames,
		State:       tools.NewRunState(),
		SettleDelay: tools.DefaultActionSettle,
	}
	engine := policy.New(policy.Config{
		Mode:              policy.Mode(s.cfg.Policy),
		MaxActions:        s.cfg.MaxActions,
		MinActionInterval: s.cfg.MinActionInterval,
	})
	loop := agent.NewLoop(
		s.modelClient,
		s.registry,
		env,
		taskJournal,
		s.cfg.MaxSteps,
		agent.WithPolicy(engine, s.approver),
		agent.WithContext(agent.ContextConfig{
			MaxTokens:       s.cfg.ContextTokens,
			KeepRecentUnits: agent.DefaultKeepRecentUnits,
		}),
	)
	s.mu.Unlock()

	wrapped := func(ev agent.Event) error {
		if ev.Type == agent.EventRunEnd {
			finishedAt := time.Now().UTC()
			meta.FinishedAt = &finishedAt
			meta.FinishReason = string(ev.FinishReason)
			meta.Summary = ev.Summary
			meta.Error = ev.Error
			meta.Iterations = ev.Iterations
			_ = store.WriteRunMeta(runDir, meta)
			// Clear active only after the final metadata write so ClearRuns
			// cannot treat the run as finished before its directory is finalized.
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
		defer s.approver.ClearTask(taskID)
		defer runJournal.Close()
		_ = loop.Run(ctx, agent.Task{ID: taskID, Text: text}, wrapped)
		if meta.FinishedAt == nil {
			finishedAt := time.Now().UTC()
			meta.FinishedAt = &finishedAt
			if meta.FinishReason == "" {
				meta.FinishReason = "error"
			}
			_ = store.WriteRunMeta(runDir, meta)
		}
		s.clearActive(active)
	}()

	return SubmitResult{TaskID: taskID, Accepted: true}, nil
}

// Confirm resolves a pending approval request created by review policy.
func (s *Service) Confirm(requestID string, allow bool) (ConfirmResult, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return ConfirmResult{}, &Error{Code: CodeInvalidParams, Message: "requestId is required"}
	}
	if err := s.approver.Confirm(requestID, allow); err != nil {
		return ConfirmResult{}, err
	}
	return ConfirmResult{OK: true}, nil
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

func (s *Service) ListRuns(limit int) (RunListResult, error) {
	runs, err := store.ListRuns(filepath.Join(s.cfg.DataDir, "runs"), limit)
	if err != nil {
		return RunListResult{}, fmt.Errorf("list runs: %w", err)
	}
	return RunListResult{Runs: runs}, nil
}

func (s *Service) GetRun(runID string) (RunGetResult, error) {
	runID = strings.TrimSpace(runID)
	if !store.ValidRunID(runID) {
		return RunGetResult{}, &Error{Code: CodeInvalidParams, Message: "invalid runId"}
	}
	runDir := filepath.Join(s.cfg.DataDir, "runs", runID)
	meta, err := store.ReadRunMeta(runDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RunGetResult{}, &Error{Code: CodeRunNotFound, Message: "run not found"}
		}
		return RunGetResult{}, &Error{Code: CodeRunNotFound, Message: "run metadata is unreadable"}
	}
	events, err := store.ReadRunEvents(runDir)
	if err != nil {
		return RunGetResult{}, fmt.Errorf("read run events: %w", err)
	}
	return RunGetResult{Meta: meta, Events: events}, nil
}

func (s *Service) ClearRuns() (RunsClearResult, error) {
	// Hold the lock so a task cannot start or finish while history is cleared,
	// and keep the directory of the run that is still in progress.
	s.mu.Lock()
	defer s.mu.Unlock()
	var keep []string
	if s.active != nil {
		keep = append(keep, s.active.runID)
	}
	if err := store.ClearRuns(filepath.Join(s.cfg.DataDir, "runs"), keep...); err != nil {
		return RunsClearResult{}, fmt.Errorf("clear runs: %w", err)
	}
	return RunsClearResult{OK: true}, nil
}

func (s *Service) Shutdown(timeout time.Duration) error {
	s.baseCancel()
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		if s.voice != nil {
			s.voice.Wait()
		}
		if s.live != nil {
			s.live.Wait()
		}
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

func (s *Service) SetVoiceTranscriber(t voice.Transcriber) {
	if s.voice != nil {
		s.voice.SetTranscriber(t)
	}
}

func (s *Service) SetVoiceSink(sink func(voice.Event) error) {
	if s.voice != nil {
		s.voice.SetSink(sink)
	}
}

func (s *Service) StartVoice(sampleRate, channels int, format string) (VoiceStartResult, error) {
	return s.voice.Start(sampleRate, channels, format)
}

func (s *Service) AppendVoicePCM(sessionID string, pcm []byte) error {
	return s.voice.AppendPCM(sessionID, pcm)
}

func (s *Service) StopVoice(sessionID string) (VoiceStopResult, error) {
	return s.voice.Stop(sessionID)
}

func (s *Service) CancelVoice(sessionID string) (VoiceCancelResult, error) {
	return s.voice.Cancel(sessionID)
}
