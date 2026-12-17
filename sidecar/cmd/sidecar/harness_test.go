package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

type wireMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *rpc.Error      `json:"error"`
}

type harness struct {
	t        *testing.T
	inW      *io.PipeWriter
	lines    chan string
	svc      *service.Service
	serveErr chan error
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc := service.New(cfg, desktop.NewMockBridge())
	svc.RegisterLiveAdapter(live.NewMockAdapter())

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	srv := buildServer(inR, outW, svc)
	lines := make(chan string, 1024)
	serveErr := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		scanner := bufio.NewScanner(outR)
		scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()
	go func() {
		serveErr <- srv.Serve(ctx)
	}()

	h := &harness{t: t, inW: inW, lines: lines, svc: svc, serveErr: serveErr}
	t.Cleanup(func() {
		_ = inW.Close()
		select {
		case <-serveErr:
		case <-time.After(2 * time.Second):
		}
		_ = svc.Shutdown(2 * time.Second)
		cancel()
		_ = outW.Close()
		_ = outR.Close()
	})
	return h
}

func (h *harness) send(v any) {
	h.t.Helper()
	line, err := json.Marshal(v)
	if err != nil {
		h.t.Fatalf("marshal request: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := io.WriteString(h.inW, string(line)+"\n")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			h.t.Fatalf("write request: %v", err)
		}
	case <-time.After(2 * time.Second):
		h.t.Fatalf("timed out writing request: %s", line)
	}
}

func (h *harness) nextMessage() wireMessage {
	h.t.Helper()
	select {
	case line, ok := <-h.lines:
		if !ok {
			h.t.Fatal("output stream closed")
		}
		var msg wireMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			h.t.Fatalf("unmarshal output line %q: %v", line, err)
		}
		return msg
	case <-time.After(2 * time.Second):
		h.t.Fatal("timed out waiting for sidecar output")
		return wireMessage{}
	}
}

func resultMap(t *testing.T, msg wireMessage) map[string]any {
	t.Helper()
	if msg.Error != nil {
		t.Fatalf("unexpected RPC error: %+v", msg.Error)
	}
	var result map[string]any
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("unmarshal result %s: %v", msg.Result, err)
	}
	return result
}
