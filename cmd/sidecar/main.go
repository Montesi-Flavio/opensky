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
	"strings"
	"time"

	"github.com/icodehq/icode-dive/internal/agent"
	"github.com/icodehq/icode-dive/internal/config"
	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
	"github.com/icodehq/icode-dive/internal/model/openai"
	"github.com/icodehq/icode-dive/internal/rpc"
	"github.com/icodehq/icode-dive/internal/service"
	"github.com/icodehq/icode-dive/internal/store"
)

const shutdownTimeout = 2 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sidecar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	journalPath := fs.String("journal", "", "optional JSONL journal file path")
	maxSteps := fs.Int("max-steps", 8, "maximum model iterations per task")
	provider := fs.String("provider", envOrDefault("ICODE_DIVE_PROVIDER", config.Mode), "model provider: mock or openai-compatible")
	baseURL := fs.String("base-url", envOrDefault("ICODE_DIVE_BASE_URL", ""), "OpenAI-compatible base URL, e.g. http://127.0.0.1:11434/v1")
	modelName := fs.String("model", envOrDefault("ICODE_DIVE_MODEL", ""), "model name for the selected provider")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg := config.Default()
	if *maxSteps > 0 {
		cfg.MaxSteps = *maxSteps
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

	svc := service.New(cfg, activeModel, desktop.NewMockBridge(), journal)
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
		}
	}
	return &rpc.Error{
		Code:    rpc.CodeInternalError,
		Message: "internal error",
		Data:    map[string]any{"detail": err.Error()},
	}
}
