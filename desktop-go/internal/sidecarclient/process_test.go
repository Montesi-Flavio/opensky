package sidecarclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_HELPER_SIDECAR") == "1" {
		runHelperSidecar()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runHelperSidecar emulates the subset of sidecar JSON-RPC used by Probe. It
// runs inside a copy of the test binary before the testing flag parser sees
// the sidecar's --bridge/--data-dir arguments.
func runHelperSidecar() {
	scanner := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var req requestMessage
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		var result any
		switch req.Method {
		case "ping":
			result = map[string]any{"ok": true, "version": "helper-sidecar"}
		case "config.get":
			result = map[string]any{"configVersion": 1, "policy": "mock"}
		case "window.active":
			result = map[string]any{"id": "mock-win", "title": "Mock Window"}
		default:
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   map[string]any{"code": -32601, "message": "method not found"},
			})
			continue
		}
		_ = enc.Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		})
		if req.Method == "ping" {
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0",
				"method":  "live.event",
				"params":  map[string]any{"type": "state", "state": "ready"},
			})
		}
	}
}

func TestProbeRunsSidecarJSONRPC(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_SIDECAR", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	var stderr bytes.Buffer
	res, err := Probe(context.Background(), ProbeOptions{
		Binary: exe,
		Stderr: &stderr,
	})
	if err != nil {
		t.Fatalf("Probe: %v (stderr=%q)", err, stderr.String())
	}
	if !strings.Contains(string(res.Ping), "helper-sidecar") {
		t.Fatalf("ping = %s", res.Ping)
	}
	if !strings.Contains(string(res.Config), `"policy":"mock"`) {
		t.Fatalf("config = %s", res.Config)
	}
	if !strings.Contains(string(res.ActiveWindow), "mock-win") {
		t.Fatalf("activeWindow = %s", res.ActiveWindow)
	}
	if res.ShutdownMs < 0 {
		t.Fatalf("shutdownMs = %d", res.ShutdownMs)
	}
}
