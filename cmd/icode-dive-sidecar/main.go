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
	"time"

	"github.com/icodehq/icode-dive/internal/agent"
	"github.com/icodehq/icode-dive/internal/config"
	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
	"github.com/icodehq/icode-dive/internal/rpc"
	"github.com/icodehq/icode-dive/internal/service"
	"github.com/icodehq/icode-dive/internal/store"
)

const shutdownTimeout = 2 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("icode-dive-sidecar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	journalPath := fs.String("journal", "", "optional JSONL journal file path")
	maxSteps := fs.Int("max-steps", 8, "maximum model iterations per task")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg := config.Default()
	if *maxSteps > 0 {
		cfg.MaxSteps = *maxSteps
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

	svc := service.New(cfg, model.NewMockModel(), desktop.NewMockBridge(), journal)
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
