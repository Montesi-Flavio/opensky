package main

import (
	"context"
	"encoding/base64"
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

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	linuxbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/linux"
	macosbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/macos"
	winbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/windows"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	liveproviders "github.com/icodehq/icode-dive/sidecar/internal/live/providers"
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
	bridgeName := fs.String("bridge", envOrDefault("ICODE_DIVE_BRIDGE", config.BridgeAuto), "desktop bridge: auto, mock, windows, linux, or macos")
	dataDir := fs.String("data-dir", envOrDefault("ICODE_DIVE_DATA_DIR", defaults.DataDir), "data directory for runs and frames")
	policyFlag := fs.String("policy", envOrDefault("ICODE_DIVE_POLICY", defaults.Policy), "policy mode: dry-run, review, or auto")
	maxDuration := fs.Duration("max-duration", defaults.MaxDuration, "maximum realtime session duration (0 disables)")
	maxActions := fs.Int("max-actions", defaults.MaxActions, "maximum side-effect actions per session")
	minActionInterval := fs.Duration("min-action-interval", defaults.MinActionInterval, "minimum interval between side-effect actions")
	approvalTimeout := fs.Duration("approval-timeout", defaults.ApprovalTimeout, "time to wait for approval responses")
	probeDesktop := fs.Bool("probe-desktop", false, "capture the active window once, print JSON metadata, and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	policyMode, err := policy.ParseMode(*policyFlag)
	if err != nil {
		fmt.Fprintf(stderr, "policy config error: %v\n", err)
		return 2
	}
	if *maxDuration < 0 || *maxActions < 0 || *minActionInterval < 0 || *approvalTimeout < 0 {
		fmt.Fprintln(stderr, "policy limits must not be negative")
		return 2
	}

	cfg := defaults
	cfg.Policy = string(policyMode)
	cfg.MaxDuration = *maxDuration
	cfg.MaxActions = *maxActions
	cfg.MinActionInterval = *minActionInterval
	cfg.ApprovalTimeout = *approvalTimeout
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

	svc := service.New(cfg, activeBridge)
	svc.RegisterLiveAdapter(liveproviders.NewQwenAdapter())
	svc.RegisterLiveAdapter(liveproviders.NewGeminiAdapter())
	svc.RegisterLiveAdapter(liveproviders.NewClaudeAdapter())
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
		switch runtime.GOOS {
		case "windows":
			return resolveBridge(config.BridgeWindows)
		case "linux":
			return resolveBridge(config.BridgeLinux)
		case "darwin":
			return resolveBridge(config.BridgeMacOS)
		default:
			return "", nil, fmt.Errorf("%w: no automatic desktop bridge for %s", desktop.ErrUnsupportedPlatform, runtime.GOOS)
		}
	case config.BridgeMock:
		return config.BridgeMock, desktop.NewMockBridge(), nil
	case config.BridgeWindows:
		bridge, err := winbridge.New()
		if err != nil {
			return "", nil, err
		}
		return config.BridgeWindows, bridge, nil
	case config.BridgeLinux:
		bridge, err := linuxbridge.New()
		if err != nil {
			return "", nil, err
		}
		return config.BridgeLinux, bridge, nil
	case config.BridgeMacOS:
		bridge, err := macosbridge.New()
		if err != nil {
			return "", nil, err
		}
		return config.BridgeMacOS, bridge, nil
	default:
		return "", nil, fmt.Errorf("unknown bridge %q (want %q, %q, %q, %q, or %q)", name, config.BridgeAuto, config.BridgeMock, config.BridgeWindows, config.BridgeLinux, config.BridgeMacOS)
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

func buildServer(in io.Reader, out io.Writer, svc *service.Service) *rpc.Server {
	srv := rpc.NewServer(in, out)
	svc.SetLiveSink(func(ev live.Event) error {
		return srv.Notify("live.event", ev)
	})

	srv.Handle("ping", func(_ context.Context, _ json.RawMessage) (any, *rpc.Error) {
		return svc.Ping(), nil
	})

	srv.Handle("config.get", func(_ context.Context, _ json.RawMessage) (any, *rpc.Error) {
		return svc.Config(), nil
	})

	srv.Handle("window.active", func(ctx context.Context, _ json.RawMessage) (any, *rpc.Error) {
		window, err := svc.ActiveWindow(ctx)
		if err != nil {
			return nil, toRPCError(err)
		}
		return window, nil
	})

	srv.Handle("window.focus", func(ctx context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			WindowID string `json:"windowId"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.WindowID) == "" {
			return nil, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "windowId is required"}
		}
		if err := svc.FocusWindow(ctx, p.WindowID); err != nil {
			return nil, toRPCError(err)
		}
		return map[string]bool{"ok": true}, nil
	})

	srv.Handle("runs.list", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			Limit int `json:"limit"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.ListRuns(p.Limit)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("runs.get", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			RunID string `json:"runId"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.GetRun(p.RunID)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("runs.clear", func(_ context.Context, _ json.RawMessage) (any, *rpc.Error) {
		result, err := svc.ClearRuns()
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("live.providers.list", func(_ context.Context, _ json.RawMessage) (any, *rpc.Error) {
		return map[string]any{"providers": svc.ListLiveProviders()}, nil
	})

	srv.Handle("live.start", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			Provider     string `json:"provider"`
			Model        string `json:"model"`
			Region       string `json:"region"`
			WorkspaceID  string `json:"workspaceId"`
			Instructions string `json:"instructions"`
			VADMode      string `json:"vadMode"`
			OutputAudio  bool   `json:"outputAudio"`
			Video        struct {
				Enabled  bool    `json:"enabled"`
				FPS      float64 `json:"fps"`
				MaxWidth int     `json:"maxWidth"`
				Quality  int     `json:"quality"`
			} `json:"video"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.StartLive(live.Config{
			Provider:     p.Provider,
			Model:        p.Model,
			Region:       p.Region,
			WorkspaceID:  p.WorkspaceID,
			APIKey:       os.Getenv("ICODE_DIVE_LIVE_API_KEY"),
			Instructions: p.Instructions,
			VADMode:      p.VADMode,
			OutputAudio:  p.OutputAudio,
			Video: live.VideoConfig{
				Enabled:  p.Video.Enabled,
				FPS:      p.Video.FPS,
				MaxWidth: p.Video.MaxWidth,
				Quality:  p.Video.Quality,
			},
		})
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("live.audio", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			SessionID   string `json:"sessionId"`
			Seq         int    `json:"seq"`
			PCM         string `json:"pcm"`
			SampleRate  int    `json:"sampleRate"`
			TimestampMs int64  `json:"timestampMs"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if strings.TrimSpace(p.SessionID) == "" {
			return nil, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "sessionId is required"}
		}
		raw, err := base64.StdEncoding.DecodeString(p.PCM)
		if err != nil {
			return nil, &rpc.Error{Code: rpc.CodeInvalidParams, Message: "pcm must be base64"}
		}
		if err := svc.AppendLiveAudio(p.SessionID, p.Seq, raw, p.SampleRate, p.TimestampMs); err != nil {
			return nil, toRPCError(err)
		}
		return map[string]any{"ok": true}, nil
	})

	srv.Handle("live.text", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			SessionID string `json:"sessionId"`
			Text      string `json:"text"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if err := svc.SendLiveText(p.SessionID, p.Text); err != nil {
			return nil, toRPCError(err)
		}
		return map[string]any{"ok": true}, nil
	})

	srv.Handle("live.interrupt", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if err := svc.InterruptLive(p.SessionID); err != nil {
			return nil, toRPCError(err)
		}
		return map[string]any{"ok": true}, nil
	})

	srv.Handle("live.stop", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.StopLive(p.SessionID)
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
		case service.CodeInvalidParams:
			return &rpc.Error{Code: rpc.CodeInvalidParams, Message: svcErr.Message, Data: data}
		case service.CodeApprovalNotFound:
			return &rpc.Error{Code: rpc.CodeApprovalNotFound, Message: svcErr.Message, Data: data}
		case service.CodeLiveBusy:
			return &rpc.Error{Code: rpc.CodeLiveBusy, Message: svcErr.Message, Data: data}
		case service.CodeLiveNotFound:
			return &rpc.Error{Code: rpc.CodeLiveNotFound, Message: svcErr.Message, Data: data}
		case service.CodeRunNotFound:
			return &rpc.Error{Code: rpc.CodeRunNotFound, Message: svcErr.Message, Data: data}
		}
	}
	return &rpc.Error{
		Code:    rpc.CodeInternalError,
		Message: "internal error",
		Data:    map[string]any{"detail": err.Error()},
	}
}
