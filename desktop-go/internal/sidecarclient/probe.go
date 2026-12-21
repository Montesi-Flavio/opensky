package sidecarclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"
)

type ProbeOptions struct {
	Binary          string
	Bridge          string
	DataDir         string
	ExtraArgs       []string
	Stderr          io.Writer
	CallTimeout     time.Duration
	ShutdownTimeout time.Duration
}

type ProbeResult struct {
	Binary        string           `json:"binary"`
	Bridge        string           `json:"bridge"`
	Args          []string         `json:"args"`
	Ping          json.RawMessage  `json:"ping,omitempty"`
	Config        json.RawMessage  `json:"config,omitempty"`
	ActiveWindow  json.RawMessage  `json:"activeWindow,omitempty"`
	CallElapsedMs map[string]int64 `json:"callElapsedMs,omitempty"`
	ShutdownMs    int64            `json:"shutdownMs"`
}

// Probe spawns the existing sidecar binary with the mock desktop bridge and
// exercises ping, config.get and window.active over NDJSON JSON-RPC.
func Probe(ctx context.Context, opts ProbeOptions) (res ProbeResult, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dataDir := opts.DataDir
	if dataDir == "" {
		dir, tempErr := os.MkdirTemp("", "icode-dive-probe-")
		if tempErr != nil {
			return res, fmt.Errorf("create probe data dir: %w", tempErr)
		}
		dataDir = dir
		defer os.RemoveAll(dir)
	}
	bridge := opts.Bridge
	if bridge == "" {
		bridge = "mock"
	}
	args := []string{"--bridge", bridge, "--data-dir", dataDir}
	args = append(args, opts.ExtraArgs...)
	res = ProbeResult{
		Binary:        opts.Binary,
		Bridge:        bridge,
		Args:          args,
		CallElapsedMs: map[string]int64{},
	}

	p, err := StartProcess(ctx, ProcessOptions{
		Binary: opts.Binary,
		Args:   args,
		Stderr: opts.Stderr,
	})
	if err != nil {
		return res, fmt.Errorf("start sidecar: %w", err)
	}
	defer func() {
		started := time.Now()
		shutdownErr := p.Shutdown(opts.ShutdownTimeout)
		res.ShutdownMs = time.Since(started).Milliseconds()
		if err == nil && shutdownErr != nil {
			err = fmt.Errorf("shutdown sidecar: %w", shutdownErr)
		}
	}()

	call := func(method string, out *json.RawMessage) error {
		timeout := opts.CallTimeout
		if timeout <= 0 {
			timeout = 5 * time.Second
		}
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		started := time.Now()
		var raw json.RawMessage
		if err := p.Client().Call(callCtx, method, nil, &raw); err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		res.CallElapsedMs[method] = time.Since(started).Milliseconds()
		*out = append(json.RawMessage(nil), raw...)
		return nil
	}
	if err := call("ping", &res.Ping); err != nil {
		return res, err
	}
	if err := call("config.get", &res.Config); err != nil {
		return res, err
	}
	if err := call("window.active", &res.ActiveWindow); err != nil {
		return res, err
	}
	return res, nil
}
