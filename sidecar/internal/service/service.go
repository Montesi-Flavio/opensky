package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	liveproviders "github.com/icodehq/icode-dive/sidecar/internal/live/providers"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type PingResult struct {
	Pong    bool   `json:"pong"`
	Version string `json:"version"`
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

type Service struct {
	cfg      config.Config
	registry *tools.Registry
	bridge   desktop.Bridge
	approver *approvalBroker
	live     *live.Manager
	grounder grounding.Grounder

	baseCtx    context.Context
	baseCancel context.CancelFunc
}

// New creates the realtime-only harness service. The realtime model is the
// sole model backend; desktop tools, policy, approvals and history stay in the
// sidecar.
func New(cfg config.Config, bridge desktop.Bridge) *Service {
	if strings.TrimSpace(cfg.Policy) == "" {
		cfg.Policy = config.PolicyReview
	}
	if cfg.MaxActions <= 0 {
		cfg.MaxActions = 50
	}
	if cfg.ApprovalTimeout <= 0 {
		cfg.ApprovalTimeout = 5 * time.Minute
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = config.DefaultDataDir()
	}
	if strings.TrimSpace(cfg.GroundingMode) == "" {
		cfg.GroundingMode = config.GroundingPrefer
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
		tools.AskClarificationTool{},
		tools.DoneTool{},
		tools.FailTool{},
	)
	baseCtx, baseCancel := context.WithCancel(context.Background())

	var grounder grounding.Grounder
	if strings.TrimSpace(cfg.GroundingURL) != "" && strings.TrimSpace(cfg.GroundingModel) != "" {
		if g, err := grounding.NewOpenAI(grounding.OpenAIConfig{
			BaseURL:       cfg.GroundingURL,
			Model:         cfg.GroundingModel,
			APIKey:        os.Getenv(cfg.GroundingAPIKeyEnv),
			Timeout:       cfg.GroundingTimeout,
			MinConfidence: cfg.GroundingMinConfidence,
			MaxWidth:      cfg.GroundingMaxWidth,
		}); err == nil {
			grounder = g
		}
	}
	svc := &Service{
		cfg:        cfg,
		registry:   registry,
		bridge:     bridge,
		approver:   newApprovalBroker(cfg.ApprovalTimeout),
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
		grounder:   grounder,
	}
	var analyzer clarification.Analyzer = clarification.Rules{}
	if strings.TrimSpace(cfg.ClarifyURL) != "" && strings.TrimSpace(cfg.ClarifyModel) != "" {
		if modelAnalyzer, err := clarification.NewOpenAI(clarification.OpenAIConfig{
			BaseURL: cfg.ClarifyURL,
			Model:   cfg.ClarifyModel,
			APIKey:  os.Getenv(cfg.ClarifyAPIKeyEnv),
			Timeout: cfg.ClarifyTimeout,
		}); err == nil {
			analyzer = clarification.NewComposite(clarification.Rules{}, modelAnalyzer)
		}
	}
	clarifyMode, err := clarification.ParseMode(cfg.ClarifyGate)
	if err != nil {
		clarifyMode = clarification.ModeOff
	}
	features := config.DefaultFeatures()
	if cfg.Features != nil {
		features = *cfg.Features
	}

	svc.live = live.NewManager(
		live.NewRegistry(),
		baseCtx,
		live.WithDependencies(live.Dependencies{
			Bridge:   bridge,
			Tools:    registry,
			Approver: svc.approver,
			PolicyConfig: policy.Config{
				Mode:              policy.Mode(cfg.Policy),
				MaxActions:        cfg.MaxActions,
				MinActionInterval: cfg.MinActionInterval,
				SkipRiskClass:     !features.RiskGate,
			},
			DataDir:         cfg.DataDir,
			SettleDelay:     tools.DefaultActionSettle,
			Grounder:        grounder,
			ClarifyMode:     clarifyMode,
			ClarifyAnalyzer: analyzer,
			DisableStale:    !features.StaleCheck,
			DisableVerifier: !features.Verifier,
			DisableFencing:  !features.Fencing,
		}),
	)
	return svc
}

// groundingForSession returns the grounder and model-facing tool options for a
// session. A static grounding endpoint wins; otherwise Qwen sessions with a
// workspace and API key automatically use the compatible vision endpoint so
// grounding is available without extra configuration.
func (s *Service) groundingForSession(cfg live.Config) (grounding.Grounder, tools.DefinitionOptions) {
	mode := strings.ToLower(strings.TrimSpace(s.cfg.GroundingMode))
	if mode == "" {
		mode = config.GroundingPrefer
	}
	if mode == config.GroundingOff {
		return nil, tools.DefinitionOptions{}
	}
	g := s.grounder
	if g == nil && strings.EqualFold(strings.TrimSpace(cfg.Provider), "qwen") &&
		strings.TrimSpace(cfg.APIKey) != "" && strings.TrimSpace(cfg.WorkspaceID) != "" {
		if baseURL, err := liveproviders.QwenCompatibleBaseURL(cfg.Region, cfg.WorkspaceID); err == nil {
			model := strings.TrimSpace(s.cfg.GroundingModel)
			if model == "" {
				model = "qwen3.8-omni-flash"
			}
			if made, err := grounding.NewOpenAI(grounding.OpenAIConfig{
				BaseURL:       baseURL,
				Model:         model,
				APIKey:        cfg.APIKey,
				Timeout:       s.cfg.GroundingTimeout,
				MinConfidence: s.cfg.GroundingMinConfidence,
				MaxWidth:      s.cfg.GroundingMaxWidth,
			}); err == nil {
				g = made
			}
		}
	}
	if g == nil {
		return nil, tools.DefinitionOptions{}
	}
	return g, tools.DefinitionOptions{
		Grounding:             true,
		GroundingRequireQuery: mode == config.GroundingRequire,
	}
}

func (s *Service) Ping() PingResult {
	return PingResult{Pong: true, Version: s.cfg.Version}
}

func (s *Service) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return s.bridge.ActiveWindow(ctx)
}

func (s *Service) FocusWindow(ctx context.Context, windowID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return s.bridge.FocusWindow(ctx, windowID)
}

func (s *Service) Config() config.Config {
	return s.cfg
}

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
	var keep []string
	if s.live != nil {
		if runID := s.live.ActiveRunID(); runID != "" {
			keep = append(keep, runID)
		}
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
