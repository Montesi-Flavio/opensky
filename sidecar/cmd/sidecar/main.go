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
	"strconv"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	linuxbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/linux"
	macosbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/macos"
	winbridge "github.com/icodehq/icode-dive/sidecar/internal/desktop/windows"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	liveproviders "github.com/icodehq/icode-dive/sidecar/internal/live/providers"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/model/anthropic"
	"github.com/icodehq/icode-dive/sidecar/internal/model/openai"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/voice"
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
	maxSteps := fs.Int("max-steps", defaults.MaxSteps, "maximum model iterations per task (0 = unlimited)")
	provider := fs.String("provider", envOrDefault("ICODE_DIVE_PROVIDER", config.Mode), "model provider: mock, openai-compatible, or anthropic-compatible")
	baseURL := fs.String("base-url", envOrDefault("ICODE_DIVE_BASE_URL", ""), "model API base URL, e.g. http://127.0.0.1:11434/v1 or https://api.deepseek.com/anthropic")
	modelName := fs.String("model", envOrDefault("ICODE_DIVE_MODEL", ""), "model name for the selected provider")
	apiKeyEnv := fs.String("api-key-env", envOrDefault("ICODE_DIVE_API_KEY_ENV", "ICODE_DIVE_API_KEY"), "environment variable containing the model API key")
	maxTokens := fs.Int("max-tokens", envIntOrDefault("ICODE_DIVE_MAX_TOKENS", defaults.MaxOutputTokens), "maximum model output tokens (used by anthropic-compatible provider)")
	anthropicVersion := fs.String("anthropic-version", envOrDefault("ICODE_DIVE_ANTHROPIC_VERSION", defaults.AnthropicVersion), "Anthropic-compatible API version header")
	authScheme := fs.String("auth-scheme", envOrDefault("ICODE_DIVE_AUTH_SCHEME", defaults.AuthScheme), "Anthropic-compatible auth header: x-api-key or bearer")
	sttProvider := fs.String("stt-provider", envOrDefault("ICODE_DIVE_STT_PROVIDER", defaults.STTProvider), "speech-to-text provider: mock, openai-compatible, or local-whisper")
	sttBaseURL := fs.String("stt-base-url", envOrDefault("ICODE_DIVE_STT_BASE_URL", ""), "OpenAI-compatible STT base URL, e.g. http://127.0.0.1:8080/v1")
	sttModelName := fs.String("stt-model", envOrDefault("ICODE_DIVE_STT_MODEL", ""), "speech-to-text model name")
	sttLanguage := fs.String("stt-language", envOrDefault("ICODE_DIVE_STT_LANGUAGE", ""), "optional STT language code, e.g. zh, en, or auto")
	sttTimeout := fs.Duration("stt-timeout", defaults.STTTimeout, "maximum time to wait for speech-to-text transcription")
	whisperBin := fs.String("whisper-bin", envOrDefault("ICODE_DIVE_WHISPER_BIN", ""), "path to whisper-server executable for local-whisper")
	whisperModel := fs.String("whisper-model", envOrDefault("ICODE_DIVE_WHISPER_MODEL", ""), "path to GGML model file for local-whisper")
	whisperThreads := fs.Int("whisper-threads", envIntOrDefault("ICODE_DIVE_WHISPER_THREADS", 0), "whisper-server CPU threads (0 = auto)")
	whisperStartupTimeout := fs.Duration("whisper-startup-timeout", envDurationOrDefault("ICODE_DIVE_WHISPER_STARTUP_TIMEOUT", 30*time.Second), "maximum time to wait for whisper-server startup")
	voiceMaxDuration := fs.Duration("voice-max-duration", defaults.VoiceMaxDuration, "maximum voice recording duration")
	pttEnabled := fs.Bool("ptt", false, "enable the Windows global push-to-talk keyboard hook")
	bridgeName := fs.String("bridge", envOrDefault("ICODE_DIVE_BRIDGE", config.BridgeAuto), "desktop bridge: auto, mock, windows, linux, or macos")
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
	if *maxSteps < 0 {
		fmt.Fprintln(stderr, "max-steps must not be negative")
		return 2
	}
	if *sttTimeout < 0 || *voiceMaxDuration < 0 {
		fmt.Fprintln(stderr, "voice limits must not be negative")
		return 2
	}
	if *whisperThreads < 0 || *whisperStartupTimeout < 0 {
		fmt.Fprintln(stderr, "whisper limits must not be negative")
		return 2
	}
	if *maxTokens <= 0 {
		fmt.Fprintln(stderr, "max-tokens must be positive")
		return 2
	}
	normalizedAuthScheme := strings.ToLower(strings.TrimSpace(*authScheme))
	if normalizedAuthScheme != "x-api-key" && normalizedAuthScheme != "bearer" {
		fmt.Fprintln(stderr, "auth-scheme must be x-api-key or bearer")
		return 2
	}
	normalizedAnthropicVersion := strings.TrimSpace(*anthropicVersion)
	if normalizedAnthropicVersion == "" {
		normalizedAnthropicVersion = defaults.AnthropicVersion
	}

	cfg := defaults
	cfg.Policy = string(policyMode)
	cfg.MaxDuration = *maxDuration
	cfg.MaxActions = *maxActions
	cfg.MinActionInterval = *minActionInterval
	cfg.ApprovalTimeout = *approvalTimeout
	cfg.ContextTokens = *contextTokens
	cfg.MaxOutputTokens = *maxTokens
	cfg.AnthropicVersion = normalizedAnthropicVersion
	cfg.AuthScheme = normalizedAuthScheme
	cfg.STTLanguage = strings.TrimSpace(*sttLanguage)
	cfg.STTTimeout = *sttTimeout
	cfg.VoiceMaxDuration = *voiceMaxDuration
	cfg.MaxSteps = *maxSteps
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
		apiKeyFromEnv(*apiKeyEnv),
		cfg,
	)
	if err != nil {
		fmt.Fprintf(stderr, "model config error: %v\n", err)
		return 2
	}

	cfg, activeSTT, err := resolveSTTConfig(sttOptions{
		Provider:              *sttProvider,
		BaseURL:               *sttBaseURL,
		Model:                 *sttModelName,
		APIKey:                os.Getenv("ICODE_DIVE_STT_API_KEY"),
		WhisperBin:            *whisperBin,
		WhisperModel:          *whisperModel,
		WhisperThreads:        *whisperThreads,
		WhisperStartupTimeout: *whisperStartupTimeout,
	}, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "stt config error: %v\n", err)
		return 2
	}
	if closer, ok := activeSTT.(io.Closer); ok {
		defer func() { _ = closer.Close() }()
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
	svc.RegisterLiveAdapter(liveproviders.NewQwenAdapter())
	svc.RegisterLiveAdapter(liveproviders.NewGeminiAdapter())
	svc.SetVoiceTranscriber(activeSTT)
	srv := buildServer(stdin, stdout, svc)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if *pttEnabled {
		stopPTT, pttErr := voice.StartPTT(ctx, func(ev voice.PTTEvent) {
			if ev.Action == voice.ActionStop {
				_, _ = svc.CancelVoice("")
				_, _ = svc.Stop("")
			}
			_ = srv.Notify("ptt.event", ev)
		})
		if pttErr != nil {
			fmt.Fprintf(stderr, "ptt disabled: %v\n", pttErr)
		} else {
			defer stopPTT()
		}
	}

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

func apiKeyFromEnv(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return os.Getenv(name)
}

func envIntOrDefault(key string, fallback int) int {
	value, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func envDurationOrDefault(key string, fallback time.Duration) time.Duration {
	value, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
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

	case config.ModeAnthropicCompatible:
		if baseURL == "" {
			return cfg, nil, errors.New("anthropic-compatible provider requires --base-url or ICODE_DIVE_BASE_URL")
		}
		if modelName == "" {
			return cfg, nil, errors.New("anthropic-compatible provider requires --model or ICODE_DIVE_MODEL")
		}
		client, err := anthropic.New(anthropic.Config{
			BaseURL:    baseURL,
			APIKey:     apiKey,
			Model:      modelName,
			MaxTokens:  cfg.MaxOutputTokens,
			Version:    cfg.AnthropicVersion,
			AuthScheme: cfg.AuthScheme,
		})
		if err != nil {
			return cfg, nil, err
		}
		cfg.Mode = config.ModeAnthropicCompatible
		cfg.Model = modelName
		cfg.BaseURL = baseURL
		return cfg, client, nil

	default:
		return cfg, nil, fmt.Errorf(
			"unknown provider %q (want %q, %q, or %q)",
			provider, config.Mode, config.ModeOpenAICompatible, config.ModeAnthropicCompatible,
		)
	}
}

type sttOptions struct {
	Provider              string
	BaseURL               string
	Model                 string
	APIKey                string
	WhisperBin            string
	WhisperModel          string
	WhisperThreads        int
	WhisperStartupTimeout time.Duration
}

func resolveSTTConfig(opts sttOptions, base config.Config) (config.Config, voice.Transcriber, error) {
	cfg := base
	provider := strings.ToLower(strings.TrimSpace(opts.Provider))
	baseURL := strings.TrimSpace(opts.BaseURL)
	modelName := strings.TrimSpace(opts.Model)

	switch provider {
	case config.Mode:
		if modelName == "" {
			modelName = "mock-stt"
		}
		cfg.STTProvider = config.Mode
		cfg.STTModel = modelName
		cfg.STTBaseURL = baseURL
		return cfg, voice.MockTranscriber{}, nil

	case config.ModeOpenAICompatible:
		if baseURL == "" {
			return cfg, nil, errors.New("openai-compatible stt provider requires --stt-base-url or ICODE_DIVE_STT_BASE_URL")
		}
		if modelName == "" {
			return cfg, nil, errors.New("openai-compatible stt provider requires --stt-model or ICODE_DIVE_STT_MODEL")
		}
		client, err := voice.NewOpenAIClient(voice.OpenAIConfig{
			BaseURL:  baseURL,
			APIKey:   opts.APIKey,
			Model:    modelName,
			Language: cfg.STTLanguage,
		})
		if err != nil {
			return cfg, nil, err
		}
		cfg.STTProvider = config.ModeOpenAICompatible
		cfg.STTModel = modelName
		cfg.STTBaseURL = baseURL
		return cfg, client, nil

	case config.STTModeLocalWhisper:
		whisperBin := strings.TrimSpace(opts.WhisperBin)
		whisperModel := strings.TrimSpace(opts.WhisperModel)
		if whisperBin == "" {
			return cfg, nil, errors.New("local-whisper stt provider requires --whisper-bin or ICODE_DIVE_WHISPER_BIN")
		}
		if whisperModel == "" {
			return cfg, nil, errors.New("local-whisper stt provider requires --whisper-model or ICODE_DIVE_WHISPER_MODEL")
		}
		language := strings.TrimSpace(cfg.STTLanguage)
		if language == "" {
			language = "auto"
		}
		transcriber, err := voice.NewWhisperTranscriber(voice.WhisperConfig{
			BinaryPath:     whisperBin,
			ModelPath:      whisperModel,
			Threads:        opts.WhisperThreads,
			Language:       language,
			StartupTimeout: opts.WhisperStartupTimeout,
		})
		if err != nil {
			return cfg, nil, err
		}
		cfg.STTProvider = config.STTModeLocalWhisper
		cfg.STTModel = filepath.Base(whisperModel)
		cfg.STTBaseURL = ""
		return cfg, transcriber, nil

	default:
		return cfg, nil, fmt.Errorf(
			"unknown stt provider %q (want %q, %q, or %q)",
			provider, config.Mode, config.ModeOpenAICompatible, config.STTModeLocalWhisper,
		)
	}
}

func buildServer(in io.Reader, out io.Writer, svc *service.Service) *rpc.Server {
	srv := rpc.NewServer(in, out)
	svc.SetVoiceSink(func(ev voice.Event) error {
		return srv.Notify("voice.event", ev)
	})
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

	srv.HandleAsync("model.check", func(ctx context.Context, _ json.RawMessage) (any, *rpc.Error) {
		return svc.CheckModel(ctx), nil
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

	srv.Handle("preview.start", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			Text string `json:"text"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.StartPreview(p.Text,
			func(previewID string, ev agent.Event) error {
				return srv.Notify("preview.event", service.PreviewEvent{PreviewID: previewID, Event: ev})
			},
			func(end service.PreviewEnd) {
				_ = srv.Notify("preview.end", end)
			},
		)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("preview.cancel", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			PreviewID string `json:"previewId"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.CancelPreview(p.PreviewID)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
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

	srv.Handle("voice.start", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			SampleRate int    `json:"sampleRate"`
			Channels   int    `json:"channels"`
			Format     string `json:"format"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.StartVoice(p.SampleRate, p.Channels, p.Format)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("voice.pcm", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			SessionID string `json:"sessionId"`
			Seq       int    `json:"seq"`
			PCM       string `json:"pcm"`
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
		if err := svc.AppendVoicePCM(p.SessionID, raw); err != nil {
			return nil, toRPCError(err)
		}
		return map[string]any{"ok": true}, nil
	})

	srv.Handle("voice.stop", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.StopVoice(p.SessionID)
		if err != nil {
			return nil, toRPCError(err)
		}
		return result, nil
	})

	srv.Handle("voice.cancel", func(_ context.Context, params json.RawMessage) (any, *rpc.Error) {
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if err := rpc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result, err := svc.CancelVoice(p.SessionID)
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
		case service.CodeTaskBusy:
			return &rpc.Error{Code: rpc.CodeTaskBusy, Message: svcErr.Message, Data: data}
		case service.CodeTaskNotFound:
			return &rpc.Error{Code: rpc.CodeTaskNotFound, Message: svcErr.Message, Data: data}
		case service.CodeInvalidParams:
			return &rpc.Error{Code: rpc.CodeInvalidParams, Message: svcErr.Message, Data: data}
		case service.CodeApprovalNotFound:
			return &rpc.Error{Code: rpc.CodeApprovalNotFound, Message: svcErr.Message, Data: data}
		case service.CodeVoiceBusy:
			return &rpc.Error{Code: rpc.CodeVoiceBusy, Message: svcErr.Message, Data: data}
		case service.CodeVoiceNotFound:
			return &rpc.Error{Code: rpc.CodeVoiceNotFound, Message: svcErr.Message, Data: data}
		case service.CodeLiveBusy:
			return &rpc.Error{Code: rpc.CodeLiveBusy, Message: svcErr.Message, Data: data}
		case service.CodeLiveNotFound:
			return &rpc.Error{Code: rpc.CodeLiveNotFound, Message: svcErr.Message, Data: data}
		case service.CodeRunNotFound:
			return &rpc.Error{Code: rpc.CodeRunNotFound, Message: svcErr.Message, Data: data}
		case service.CodePreviewNotFound:
			return &rpc.Error{Code: rpc.CodePreviewNotFound, Message: svcErr.Message, Data: data}
		}
	}
	return &rpc.Error{
		Code:    rpc.CodeInternalError,
		Message: "internal error",
		Data:    map[string]any{"detail": err.Error()},
	}
}
