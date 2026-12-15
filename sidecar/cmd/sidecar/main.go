package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	winbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/windows"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/model/openai"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

const shutdownTimeout = 2 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	defaults := config.Default()
	fs := flag.NewFlagSet("sidecar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	journalPath := fs.String("journal", "", "optional JSONL journal file path")
	maxSteps := fs.Int("max-steps", defaults.MaxSteps, "maximum model iterations per task")
	provider := fs.String("provider", envOrDefault("ICODE_DIVE_PROVIDER", config.Mode), "model provider: mock or openai-compatible")
	baseURL := fs.String("base-url", envOrDefault("ICODE_DIVE_BASE_URL", ""), "OpenAI-compatible base URL, e.g. http://127.0.0.1:11434/v1")
	modelName := fs.String("model", envOrDefault("ICODE_DIVE_MODEL", ""), "model name for the selected provider")
	bridgeName := fs.String("bridge", envOrDefault("ICODE_DIVE_BRIDGE", config.BridgeAuto), "desktop bridge: auto, mock, or windows")
	dataDir := fs.String("data-dir", envOrDefault("ICODE_DIVE_DATA_DIR", defaults.DataDir), "data directory for runs and frames")
	policyFlag := fs.String("policy", envOrDefault("ICODE_DIVE_POLICY", defaults.Policy), "policy mode: dry-run, review, or auto")
	maxDuration := fs.Duration("max-duration", defaults.MaxDuration, "maximum task duration (0 disables)")
	maxActions := fs.Int("max-actions", defaults.MaxActions, "maximum side-effect actions per task")
	minActionInterval := fs.Duration("min-action-interval", defaults.MinActionInterval, "minimum interval between side-effect actions")
	approvalTimeout := fs.Duration("approval-timeout", defaults.ApprovalTimeout, "time to wait for approval responses")
	contextTokens := fs.Int("context-tokens", defaults.ContextTokens, "model context token budget")
	probeDesktop := fs.Bool("probe-desktop", false, "capture the active window once, print JSON metadata, and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	policyMode, err := policy.ParseMode(*policyFlag)
	if err != nil {
		fmt.Fprintf(stderr, "policy config error: %v\n", err)
		return 2
	}
	if *maxDuration < 0 || *maxActions < 0 || *minActionInterval < 0 || *approvalTimeout < 0 || *contextTokens < 0 {
		fmt.Fprintln(stderr, "policy limits must not be negative")
		return 2
	}

	cfg := defaults
	cfg.Policy = string(policyMode)
	cfg.MaxDuration = *maxDuration
	cfg.MaxActions = *maxActions
	cfg.MinActionInterval = *minActionInterval
	cfg.ApprovalTimeout = *approvalTimeout
	cfg.ContextTokens = *contextTokens
	if *maxSteps > 0 {
		cfg.MaxSteps = *maxSteps
	}
	if dir := strings.TrimSpace(*dataDir); dir != "" {
		cfg.DataDir = dir
	}

	resolvedBridge, activeBridge, bridgeErr := resolveBridge(*bridgeName)
	if bridgeErr != nil {
		fmt.Fprintf(stderr, "bridge config error: %v\n", bridgeErr)
		return 2
	}
	cfg.Bridge = resolvedBridge

	if *probeDesktop {
		return runProbeDesktop(activeBridge, cfg.DataDir, stdout, stderr)
	}

	cfg, activeModel, err := resolveModelConfig(
		*provider,
		*baseURL,
		*modelName,
		os.Getenv("ICODE_DIVE_API_KEY"),
		cfg,
	)
	if err != nil {
		fmt.Fprintf(stderr, "model config error: %v\n", err)
		return 2
	}

	var journal store.Journal
	if *journalPath != "" {
		fileJournal, err := store.NewFileJournal(*journalPath)
		if err != nil {
			fmt.Fprintf(stderr, "failed to open journal: %v\n", err)
			return 1
		}
		defer fileJournal.Close()
		journal = fileJournal
	}

	svc := service.New(cfg, activeModel, activeBridge, journal)
	srv := buildServer(stdin, stdout, svc)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ctx)
	}()

	var serveErr error
	select {
	case serveErr = <-serveErrCh:
	case <-ctx.Done():
	}

	if err := svc.Shutdown(shutdownTimeout); err != nil {
		fmt.Fprintf(stderr, "shutdown timeout: %v\n", err)
		if serveErr == nil {
			serveErr = err
		}
	}
	if serveErr != nil {
		fmt.Fprintf(stderr, "rpc server error: %v\n", serveErr)
		return 1
	}
	return 0
}

func envOrDefault(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func resolveBridge(name string) (string, desktop.Bridge, error) {
	normalized := strings.ToLower(strings.TrimSpace(name))
	switch normalized {
	case config.BridgeAuto:
		if runtime.GOOS == "windows" {
			return resolveBridge(config.BridgeWindows)
		}
		return config.BridgeMock, desktop.NewMockBridge(), nil
	case config.BridgeMock:
		return config.BridgeMock, desktop.NewMockBridge(), nil
	case config.BridgeWindows:
		bridge, err := winbridge.New()
		if err != nil {
			return "", nil, err
		}
		return config.BridgeWindows, bridge, nil
	default:
		return "", nil, fmt.Errorf("unknown bridge %q (want %q, %q, or %q)", name, config.BridgeAuto, config.BridgeMock, config.BridgeWindows)
	}
}

func runProbeDesktop(bridge desktop.Bridge, dataDir string, stdout, stderr io.Writer) int {
	ctx := context.Background()
	window, err := bridge.ActiveWindow(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "probe active window: %v\n", err)
		return 1
	}
	capture, err := bridge.Capture(ctx, desktop.CaptureRequest{WindowID: window.ID})
	if err != nil {
		fmt.Fprintf(stderr, "probe capture: %v\n", err)
		return 1
	}
	if capture.Window.ID == "" {
		capture.Window = window
	}

	runID := fmt.Sprintf("probe-%d", time.Now().UnixMilli())
	framesDir := filepath.Join(dataDir, "runs", runID, "frames")
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: framesDir})
	if err != nil {
		fmt.Fprintf(stderr, "probe frame store: %v\n", err)
		return 1
	}
	frame, err := frames.Save(store.FrameMeta{
		WindowID: capture.Window.ID,
		Scale:    capture.Window.DPIScale,
	}, capture.Image)
	if err != nil {
		fmt.Fprintf(stderr, "probe save frame: %v\n", err)
		return 1
	}

	payload := struct {
		Window desktop.WindowInfo `json:"window"`
		Frame  desktop.Frame      `json:"frame"`
	}{
		Window: capture.Window,
		Frame:  frame,
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		fmt.Fprintf(stderr, "probe output: %v\n", err)
		return 1
	}
	return 0
}

func resolveModelConfig(provider, baseURL, modelName, apiKey string, base config.Config) (config.Config, model.Model, error) {
	cfg := base
	provider = strings.ToLower(strings.TrimSpace(provider))
	baseURL = strings.TrimSpace(baseURL)
	modelName = strings.TrimSpace(modelName)

	switch provider {
	case config.Mode:
		if modelName != "" {
			cfg.Model = modelName
		}
		cfg.BaseURL = baseURL
		return cfg, model.NewMockModel(), nil

	case config.ModeOpenAICompatible:
		if baseURL == "" {
			return cfg, nil, errors.New("openai-compatible provider requires --base-url or ICODE_DIVE_BASE_URL")
		}
		if modelName == "" {
			return cfg, nil, errors.New("openai-compatible provider requires --model or ICODE_DIVE_MODEL")
		}
		client, err := openai.New(openai.Config{
			BaseURL: baseURL,
			APIKey:  apiKey,
			Model:   modelName,
		})
		if err != nil {
			return cfg, nil, err
		}
		cfg.Mode = config.ModeOpenAICompatible
		cfg.Model = modelName
		cfg.BaseURL = baseURL
		return cfg, client, nil

	default:
		return cfg, nil, fmt.Errorf("unknown provider %q (want %q or %q)", provider, config.Mode, config.ModeOpenAICompatible)
	}
}

func buildServer(in io.Reader, out io.Writer, svc *service.Service) *rpc.Server {
	srv := rpc.NewServer(in, out)

	srv.Handle("ping", func(_ context.Context, _ json.RawMessage) (any, *rpc.Error) {
		return svc.Ping(), nil
	})

	srv.Handle("config.get", func(_ context.Context, _ json.RawMessage) (any, *rpc.Error) {
		return svc.Config(), nil
	})

	srv.Handle("task.submit", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			Text string `json:"text"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.SubmitTask(p.Text, func(ev agent.Event) error {
			return srv.Notify("event", ev)
		})
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("stop", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			TaskID string `json:"taskId"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.Stop(p.TaskID)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("confirm.response", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			RequestID string `json:"requestId"`
			Allow     *bool  `json:"allow"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if p.Allow == nil {
			return nil, &rpc.Error{
				Code:    rpc.CodeInvalidParams,
				Message: "allow is required",
			}
		}
		result, err := svc.Confirm(p.RequestID, *p.Allow)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	return srv
}

func toRPCError(err error) *rpc.Error {
	var svcErr *service.Error
	if errors.As(err, &svcErr) {
		data := map[string]any{"code": svcErr.Code}
		switch svcErr.Code {
		case service.CodeTaskBusy:
			return &rpc.Error{Code: rpc.CodeTaskBusy, Message: svcErr.Message, Data: data}
		case service.CodeTaskNotFound:
			return &rpc.Error{Code: rpc.CodeTaskNotFound, Message: svcErr.Message, Data: data}
		case service.CodeInvalidParams:
			return &rpc.Error{Code: rpc.CodeInvalidParams, Message: svcErr.Message, Data: data}
		case service.CodeApprovalNotFound:
			return &rpc.Error{Code: rpc.CodeApprovalNotFound, Message: svcErr.Message, Data: data}
		}
	}
	return &rpc.Error{
		Code:    rpc.CodeInternalError,
		Message: "internal error",
		Data:    map[string]any{"detail": err.Error()},
	}
}
