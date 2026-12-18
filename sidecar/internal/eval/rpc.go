package eval

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

// RPCError is a JSON-RPC error returned by the sidecar.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message)
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *RPCError       `json:"error"`
}

// SidecarOptions configures a child sidecar process. Credentials are never
// passed as arguments or written to files: real providers read the API key from
// the inherited environment variable ICODE_DIVE_LIVE_API_KEY.
type SidecarOptions struct {
	Binary    string
	Bridge    string
	Policy    string
	DataDir   string
	ExtraArgs []string
	Env       []string
	Stderr    io.Writer
}

// Client drives a sidecar child process over JSON-RPC 2.0 / NDJSON stdio.
type Client struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	events chan live.Event

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan rpcMessage
	closed  bool
	stopCh  chan struct{}
	done    chan struct{}
	readWG  sync.WaitGroup
}

// StartSidecar starts a sidecar child process and begins reading its NDJSON
// output. If Env is nil, the current process environment is inherited.
func StartSidecar(opts SidecarOptions) (*Client, error) {
	if strings.TrimSpace(opts.Binary) == "" {
		return nil, errors.New("sidecar binary path is required")
	}
	bridge := strings.TrimSpace(opts.Bridge)
	if bridge == "" {
		bridge = "auto"
	}
	policy := strings.TrimSpace(opts.Policy)
	if policy == "" {
		policy = "auto"
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		var err error
		dataDir, err = os.MkdirTemp("", "icode-dive-eval-*")
		if err != nil {
			return nil, err
		}
	}
	args := []string{"--bridge", bridge, "--policy", policy, "--data-dir", dataDir}
	args = append(args, opts.ExtraArgs...)
	cmd := exec.Command(opts.Binary, args...)
	if opts.Env != nil {
		cmd.Env = opts.Env
	} else {
		cmd.Env = os.Environ()
	}
	if opts.Stderr != nil {
		cmd.Stderr = opts.Stderr
	} else {
		cmd.Stderr = io.Discard
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Client{
		cmd:     cmd,
		stdin:   stdin,
		events:  make(chan live.Event, 4096),
		pending: make(map[int64]chan rpcMessage),
		stopCh:  make(chan struct{}),
		done:    make(chan struct{}),
	}
	c.readWG.Add(1)
	go c.readLoop(stdout)
	return c, nil
}

func (c *Client) readLoop(stdout io.Reader) {
	defer c.readWG.Done()
	defer func() {
		close(c.done)
		close(c.events)
	}()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		if msg.Method == "live.event" && len(msg.ID) == 0 {
			var ev live.Event
			if err := json.Unmarshal(msg.Params, &ev); err == nil {
				select {
				case c.events <- ev:
				case <-c.stopCh:
					return
				}
			}
			continue
		}
		if len(msg.ID) == 0 || string(msg.ID) == "null" {
			continue
		}
		var id int64
		if err := json.Unmarshal(msg.ID, &id); err != nil {
			continue
		}
		c.mu.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if ch != nil {
			ch <- msg
		}
	}
}

// Events returns the stream of live.event notifications from the sidecar.
func (c *Client) Events() <-chan live.Event { return c.events }

// Done is closed when the sidecar output stream ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Request performs one JSON-RPC request. Pass nil out to ignore the result.
func (c *Client) Request(ctx context.Context, method string, params any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("sidecar client is closed")
	}
	id := c.nextID
	c.nextID++
	ch := make(chan rpcMessage, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	removePending := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}

	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	if err := c.writeJSON(req); err != nil {
		removePending()
		return err
	}
	select {
	case <-ctx.Done():
		removePending()
		return ctx.Err()
	case <-c.done:
		removePending()
		return errors.New("sidecar exited before responding")
	case msg := <-ch:
		if msg.Error != nil {
			return msg.Error
		}
		if out != nil && len(msg.Result) > 0 {
			if err := json.Unmarshal(msg.Result, out); err != nil {
				return fmt.Errorf("decode %s result: %w", method, err)
			}
		}
		return nil
	}
}

// Notify sends a JSON-RPC notification (no response expected).
func (c *Client) Notify(method string, params any) error {
	req := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		req["params"] = params
	}
	return c.writeJSON(req)
}

func (c *Client) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(append(data, '\n'))
	return err
}

// Close stops the child process and releases resources.
func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.stopCh)
	c.mu.Unlock()

	_ = c.stdin.Close()
	waitDone := make(chan struct{})
	go func() {
		_ = c.cmd.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		_ = c.cmd.Process.Kill()
		<-waitDone
	}
	// The read loop closes done/events when stdout reaches EOF. Bound the wait
	// in case a grandchild kept the pipe open.
	select {
	case <-c.done:
	case <-time.After(time.Second):
	}
	c.readWG.Wait()
}

// PingResult is returned by ping.
type PingResult struct {
	Pong    bool   `json:"pong"`
	Version string `json:"version"`
}

func (c *Client) Ping(ctx context.Context) (PingResult, error) {
	var out PingResult
	err := c.Request(ctx, "ping", nil, &out)
	return out, err
}

func (c *Client) ListProviders(ctx context.Context) ([]live.ProviderInfo, error) {
	var out struct {
		Providers []live.ProviderInfo `json:"providers"`
	}
	err := c.Request(ctx, "live.providers.list", nil, &out)
	return out.Providers, err
}

func (c *Client) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	var out desktop.WindowInfo
	err := c.Request(ctx, "window.active", nil, &out)
	return out, err
}

func (c *Client) StartLive(ctx context.Context, params map[string]any) (live.StartResult, error) {
	var out live.StartResult
	err := c.Request(ctx, "live.start", params, &out)
	return out, err
}

func (c *Client) SendText(ctx context.Context, sessionID, text string) error {
	var out map[string]any
	return c.Request(ctx, "live.text", map[string]any{"sessionId": sessionID, "text": text}, &out)
}

func (c *Client) SendAudio(ctx context.Context, sessionID string, seq int, pcm []byte, sampleRate int, timestampMs int64) error {
	var out map[string]any
	return c.Request(ctx, "live.audio", map[string]any{
		"sessionId":   sessionID,
		"seq":         seq,
		"pcm":         base64.StdEncoding.EncodeToString(pcm),
		"sampleRate":  sampleRate,
		"timestampMs": timestampMs,
	}, &out)
}

// NotifyAudio sends a fire-and-forget live.audio notification.
func (c *Client) NotifyAudio(sessionID string, seq int, pcm []byte, sampleRate int, timestampMs int64) error {
	return c.Notify("live.audio", map[string]any{
		"sessionId":   sessionID,
		"seq":         seq,
		"pcm":         base64.StdEncoding.EncodeToString(pcm),
		"sampleRate":  sampleRate,
		"timestampMs": timestampMs,
	})
}

func (c *Client) Interrupt(ctx context.Context, sessionID string) error {
	var out map[string]any
	return c.Request(ctx, "live.interrupt", map[string]any{"sessionId": sessionID}, &out)
}

func (c *Client) Stop(ctx context.Context, sessionID string) error {
	var out map[string]any
	return c.Request(ctx, "live.stop", map[string]any{"sessionId": sessionID}, &out)
}

func (c *Client) Confirm(ctx context.Context, requestID string, allow bool) error {
	var out map[string]any
	return c.Request(ctx, "confirm.response", map[string]any{"requestId": requestID, "allow": allow}, &out)
}

// FindSidecarBinary locates the built sidecar executable. Set
// ICODE_DIVE_SIDECAR_BIN to override.
func FindSidecarBinary() (string, error) {
	name := "icode-dive-sidecar"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var candidates []string
	if env := strings.TrimSpace(os.Getenv("ICODE_DIVE_SIDECAR_BIN")); env != "" {
		candidates = append(candidates, env)
	}
	candidates = append(candidates,
		filepath.Join("bin", name),
		filepath.Join("sidecar", "bin", name),
		filepath.Join("..", "sidecar", "bin", name),
		filepath.Join("..", "bin", name),
	)
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("sidecar binary %s not found; build it with `go build -o bin/%s ./cmd/sidecar` or set ICODE_DIVE_SIDECAR_BIN", name, name)
}
