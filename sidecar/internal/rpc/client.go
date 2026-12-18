package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

const maxClientResponseBytes = 8 * 1024 * 1024

type clientMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *Error          `json:"error"`
}

// Client is a reusable JSON-RPC 2.0 / NDJSON client for one sidecar stream.
// Notifications can be registered with OnNotification before Start.
type Client struct {
	scanner *bufio.Scanner
	bw      *bufio.Writer

	writeMu sync.Mutex

	mu       sync.Mutex
	nextID   int64
	pending  map[int64]chan clientMessage
	handlers map[string]func(json.RawMessage)
	closed   bool

	done     chan struct{}
	doneOnce sync.Once
}

// NewClient wraps a pair of NDJSON streams. Call Start to begin reading.
func NewClient(in io.Reader, out io.Writer) *Client {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), maxClientResponseBytes)
	return &Client{
		scanner:  scanner,
		bw:       bufio.NewWriter(out),
		pending:  make(map[int64]chan clientMessage),
		handlers: make(map[string]func(json.RawMessage)),
		done:     make(chan struct{}),
	}
}

// OnNotification registers a handler for server-to-client notifications.
func (c *Client) OnNotification(method string, handler func(json.RawMessage)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if handler == nil {
		delete(c.handlers, method)
		return
	}
	c.handlers[method] = handler
}

// Start launches the reader goroutine. It must be called once.
func (c *Client) Start() {
	go c.readLoop()
}

// Done is closed when the input stream ends or Close is called.
func (c *Client) Done() <-chan struct{} {
	return c.done
}

// Call performs one JSON-RPC request and decodes the response into out.
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("rpc client is closed")
	}
	id := c.nextID
	c.nextID++
	ch := make(chan clientMessage, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	removePending := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}

	req := map[string]any{"jsonrpc": JSONRPCVersion, "id": id, "method": method}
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
		return errors.New("rpc stream closed before responding")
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

// Notify sends a JSON-RPC notification with no response expected.
func (c *Client) Notify(method string, params any) error {
	req := map[string]any{"jsonrpc": JSONRPCVersion, "method": method}
	if params != nil {
		req["params"] = params
	}
	return c.writeJSON(req)
}

// Close stops the client and unblocks pending requests. The caller owns the
// underlying reader/writer; closing them is still required to end the reader
// goroutine if it is blocked.
func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	c.closeDone()
}

func (c *Client) closeDone() {
	c.doneOnce.Do(func() { close(c.done) })
}

func (c *Client) readLoop() {
	defer c.closeDone()
	for c.scanner.Scan() {
		line := bytes.TrimSpace(c.scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg clientMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		if msg.Method != "" && len(msg.ID) == 0 {
			c.mu.Lock()
			handler := c.handlers[msg.Method]
			c.mu.Unlock()
			if handler != nil {
				handler(msg.Params)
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

func (c *Client) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := c.bw.Write(append(data, '\n')); err != nil {
		return err
	}
	return c.bw.Flush()
}
