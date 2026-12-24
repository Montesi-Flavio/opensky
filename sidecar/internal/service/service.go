package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	localgrounding "github.com/icodehq/icode-dive/sidecar/internal/grounding/local"
	"github.com/icodehq/icode-dive/sidecar/internal/harnessdispatch"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	liveproviders "github.com/icodehq/icode-dive/sidecar/internal/live/providers"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/speech"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type Service struct {
	cfg      config.Config
	registry *tools.Registry
	bridge   desktop.Bridge
	approver *approvalBroker
	live     *live.Manager
	grounder grounding.Grounder
	// localGrounder finds labels with UI Automation and OCR (Windows).
	localGrounder grounding.Grounder
	harness       *harnessdispatch.Coordinator

	sessionMu   sync.Mutex
	activeAgent *activeAgentSession

	sinkMu sync.RWMutex
	sink   func(live.Event) error

	plannersMu sync.RWMutex
	planners   map[string]planner.Planner

	clarifyMode     clarification.Mode
	clarifyAnalyzer clarification.Analyzer
	features        config.Features

	transcriberMu sync.RWMutex
	transcriber   speech.Transcriber

	synthesizerMu sync.RWMutex
	synthesizer   speech.Synthesizer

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
	harnessCoordinator := newHarnessCoordinator(cfg)
	registry := tools.NewRegistry(
		tools.ObserveTool{},
		tools.WaitForChangeTool{},
		tools.PlanTool{},
		tools.MarkTool{},
		tools.ActTool{},
		tools.ClickTool{},
		tools.TypeTool{},
		tools.PressTool{},
		tools.ScrollTool{},
		tools.DragTool{},
		tools.DrawTool{},
		tools.ObserveRegionTool{},
		tools.OpenURLTool{},
		tools.OpenAppTool{},
		tools.FindFilesTool{},
		tools.FocusWindowTool{},
		tools.ListWindowsTool{},
		tools.AskClarificationTool{},
		tools.DispatchHarnessTool{Coordinator: harnessCoordinator},
		tools.ResolveHarnessChoiceTool{Coordinator: harnessCoordinator},
		tools.GetHarnessTaskStatusTool{Coordinator: harnessCoordinator},
		tools.StopHarnessTaskTool{Coordinator: harnessCoordinator},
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
	var localGrounder grounding.Grounder
	if cfg.LocalGrounding && cfg.Bridge == config.BridgeWindows {
		localGrounder = localgrounding.New()
	}
	approver := newApprovalBroker(cfg.ApprovalTimeout)
	grantsPath := ""
	if strings.TrimSpace(cfg.DataDir) != "" {
		grantsPath = filepath.Join(cfg.DataDir, approval.GrantsFile)
	}
	// An unreadable grants file grants nothing: every action asks again.
	approver.grants, _ = approval.OpenGrantStore(grantsPath)
	var analyzer clarification.Analyzer = clarification.Rules{}
	if strings.TrimSpace(cfg.ClarifyURL) != "" && strings.TrimSpace(cfg.ClarifyModel) != "" {
		if modelAnalyzer, err := clarification.NewOpenAI(clarification.OpenAIConfig{
			BaseURL: cfg.ClarifyURL,
			Model:   cfg.ClarifyModel,
			APIKey:  os.Getenv(cfg.ClarifyAPIKeyEnv),
			Timeout: cfg.ClarifyTimeout,

			Logprobs:  cfg.ClarifyLogprobs,
			Threshold: cfg.ClarifyThreshold,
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

	svc := &Service{
		cfg:             cfg,
		registry:        registry,
		bridge:          bridge,
		approver:        approver,
		baseCtx:         baseCtx,
		baseCancel:      baseCancel,
		grounder:        grounder,
		localGrounder:   localGrounder,
		harness:         harnessCoordinator,
		planners:        make(map[string]planner.Planner),
		clarifyMode:     clarifyMode,
		clarifyAnalyzer: analyzer,
		features:        features,
	}

	svc.live = live.NewManager(
		live.NewRegistry(),
		baseCtx,
		live.WithDependencies(live.Dependencies{
			Bridge:   bridge,
			Tools:    registry,
			Approver: svc.approver,
			Grants:   svc.approver,
			PolicyConfig: policy.Config{
				Mode:              policy.Mode(cfg.Policy),
				MaxActions:        cfg.MaxActions,
				MinActionInterval: cfg.MinActionInterval,
				SkipRiskClass:     !features.RiskGate,
			},
			DataDir:         cfg.DataDir,
			SettleDelay:     tools.DefaultActionSettle,
			SettleMax:       tools.DefaultActionSettleMax,
			Grounder:        grounding.Chain(localGrounder, grounder),
			ClarifyMode:     clarifyMode,
			ClarifyAnalyzer: analyzer,
			DisableStale:    !features.StaleCheck,
			DisableVerifier: !features.Verifier,
			DisableFencing:  !features.Fencing,
		}),
	)
	svc.attachHarnessEmitters()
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
	// Local grounding reads labels only, so a query-only schema
	// (GroundingRequire) needs a vision model that can also find icons.
	chained := grounding.Chain(s.localGrounder, g)
	if chained == nil {
		return nil, tools.DefinitionOptions{}
	}
	return chained, tools.DefinitionOptions{
		Grounding:             true,
		GroundingRequireQuery: mode == config.GroundingRequire && g != nil,
	}
}

func (s *Service) Ping() protocol.PingResult {
	return protocol.PingResult{Pong: true, Version: s.cfg.Version, ProtocolVersion: protocol.ProtocolVersion}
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

func (s *Service) Confirm(requestID string, allow, always bool) (protocol.ConfirmResult, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return protocol.ConfirmResult{}, &Error{Code: CodeInvalidParams, Message: "requestId is required"}
	}
	grant, err := s.approver.Confirm(requestID, allow, always)
	if err != nil {
		return protocol.ConfirmResult{}, err
	}
	result := protocol.ConfirmResult{OK: true}
	if grant != nil {
		result.GrantID = grant.ID
	}
	return result, nil
}

// ListGrants returns the standing "always allow" grants, newest first.
func (s *Service) ListGrants() protocol.GrantsListResult {
	grants := s.approver.grants.List()
	out := protocol.GrantsListResult{Grants: make([]protocol.GrantInfo, 0, len(grants))}
	for _, g := range grants {
		info := protocol.GrantInfo{
			ID:        g.ID,
			Tool:      g.Tool,
			App:       g.App,
			Title:     g.Title,
			CreatedAt: g.CreatedAt.Format(time.RFC3339),
			Uses:      g.Uses,
		}
		if !g.LastUsedAt.IsZero() {
			info.LastUsedAt = g.LastUsedAt.Format(time.RFC3339)
		}
		out.Grants = append(out.Grants, info)
	}
	return out
}

// RevokeGrants removes one grant, or all of them with all set.
func (s *Service) RevokeGrants(id string, all bool) (protocol.GrantsRevokeResult, error) {
	id = strings.TrimSpace(id)
	if id == "" && !all {
		return protocol.GrantsRevokeResult{}, &Error{Code: CodeInvalidParams, Message: "id or all is required"}
	}
	if all {
		id = ""
	}
	removed, err := s.approver.grants.Revoke(id)
	if err != nil {
		return protocol.GrantsRevokeResult{}, fmt.Errorf("revoke grants: %w", err)
	}
	return protocol.GrantsRevokeResult{OK: true, Revoked: removed}, nil
}

func (s *Service) ListRuns(limit int) (protocol.RunsListResult, error) {
	runs, err := store.ListRuns(filepath.Join(s.cfg.DataDir, "runs"), limit)
	if err != nil {
		return protocol.RunsListResult{}, fmt.Errorf("list runs: %w", err)
	}
	return protocol.RunsListResult{Runs: runs}, nil
}

func (s *Service) GetRun(runID string) (protocol.RunsGetResult, error) {
	runID = strings.TrimSpace(runID)
	if !store.ValidRunID(runID) {
		return protocol.RunsGetResult{}, &Error{Code: CodeInvalidParams, Message: "invalid runId"}
	}
	runDir := filepath.Join(s.cfg.DataDir, "runs", runID)
	meta, err := store.ReadRunMeta(runDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return protocol.RunsGetResult{}, &Error{Code: CodeRunNotFound, Message: "run not found"}
		}
		return protocol.RunsGetResult{}, &Error{Code: CodeRunNotFound, Message: "run metadata is unreadable"}
	}
	events, err := store.ReadRunEvents(runDir)
	if err != nil {
		return protocol.RunsGetResult{}, fmt.Errorf("read run events: %w", err)
	}
	return protocol.RunsGetResult{Meta: meta, Events: events}, nil
}

func (s *Service) ClearRuns() (protocol.RunsClearResult, error) {
	var keep []string
	if s.live != nil {
		if runID := s.live.ActiveRunID(); runID != "" {
			keep = append(keep, runID)
		}
	}
	if runID := s.activeAgentRunID(); runID != "" {
		keep = append(keep, runID)
	}
	if err := store.ClearRuns(filepath.Join(s.cfg.DataDir, "runs"), keep...); err != nil {
		return protocol.RunsClearResult{}, fmt.Errorf("clear runs: %w", err)
	}
	return protocol.RunsClearResult{OK: true}, nil
}

func (s *Service) Shutdown(timeout time.Duration) error {
	s.sessionMu.Lock()
	activeAgent := s.activeAgent
	s.activeAgent = nil
	s.sessionMu.Unlock()
	if activeAgent != nil {
		s.finishAgent(activeAgent, "shutdown")
	}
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
		if s.harness != nil {
			_ = s.harness.Close()
		}
		return nil
	case <-time.After(timeout):
		return context.DeadlineExceeded
	}
}
