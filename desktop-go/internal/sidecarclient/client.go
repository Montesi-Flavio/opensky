// Package sidecarclient implements a small NDJSON JSON-RPC 2.0 client and
// child-process supervisor for the existing iCode Dive Go sidecar.
package sidecarclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
)

// RPCError is a JSON-RPC error object returned by the sidecar.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != 0 {
		return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message)
	}
	return e.Message
}

type wireMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type requestMessage struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// Notification is a server-initiated JSON-RPC notification (for example a
// live.event forwarded by the sidecar).
type Notification struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Client speaks newline-delimited JSON-RPC over a reader/writer pair.
type Client struct {
	r io.Reader
	w io.Writer

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  atomic.Int64
	pending map[string]chan wireMessage
	readErr error
	done    chan struct{}
	once    sync.Once

	notifications chan Notification
}

func NewClient(r io.Reader, w io.Writer) *Client {
	c := &Client{
		r:             r,
		w:             w,
		pending:       make(map[string]chan wireMessage),
		done:          make(chan struct{}),
		notifications: make(chan Notification, 64),
	}
	if r != nil {
		go c.readLoop()
	} else {
		c.fail(errors.New("sidecar stdout is nil"))
	}
	return c
}

// Notifications returns sidecar-initiated notifications in arrival order.
func (c *Client) Notifications() <-chan Notification {
	return c.notifications
}

// Done closes when the read side ends or fails.
func (c *Client) Done() <-chan struct{} {
	return c.done
}

// Call sends one JSON-RPC request and waits for its matching response. When
// out is non-nil, the result object is decoded into it.
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-c.done:
		return c.readFailure()
	default:
	}

	id := c.nextID.Add(1)
	key := strconv.FormatInt(id, 10)
	ch := make(chan wireMessage, 1)
	c.mu.Lock()
	c.pending[key] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
	}()

	data, err := json.Marshal(requestMessage{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return fmt.Errorf("encode %s request: %w", method, err)
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	_, writeErr := c.w.Write(data)
	c.writeMu.Unlock()
	if writeErr != nil {
		return fmt.Errorf("write %s request: %w", method, writeErr)
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return c.readFailure()
	case resp := <-ch:
		if resp.Error != nil {
			return resp.Error
		}
		if out != nil && len(resp.Result) > 0 && string(resp.Result) != "null" {
			if err := json.Unmarshal(resp.Result, out); err != nil {
				return fmt.Errorf("decode %s result: %w", method, err)
			}
		}
		return nil
	}
}

// Notify sends one JSON-RPC notification (no id, no response expected).
func (c *Client) Notify(method string, params any) error {
	select {
	case <-c.done:
		return c.readFailure()
	default:
	}
	data, err := json.Marshal(requestMessage{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return fmt.Errorf("encode %s notification: %w", method, err)
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	_, writeErr := c.w.Write(data)
	c.writeMu.Unlock()
	if writeErr != nil {
		return fmt.Errorf("write %s notification: %w", method, writeErr)
	}
	return nil
}

func (c *Client) readLoop() {
	scanner := bufio.NewScanner(c.r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg wireMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			c.fail(fmt.Errorf("decode sidecar message: %w", err))
			return
		}
		if msg.Method != "" {
			notification := Notification{
				Method: msg.Method,
				Params: append(json.RawMessage(nil), msg.Params...),
			}
			select {
			case c.notifications <- notification:
			default:
				// Keep draining stdout even if a probe stops consuming events.
			}
			continue
		}
		key := messageIDKey(msg.ID)
		c.mu.Lock()
		ch := c.pending[key]
		delete(c.pending, key)
		c.mu.Unlock()
		if ch != nil {
			ch <- msg
		}
	}
	if err := scanner.Err(); err != nil {
		c.fail(fmt.Errorf("read sidecar stdout: %w", err))
		return
	}
	c.fail(io.EOF)
}

func messageIDKey(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var n int64
	if err := json.Unmarshal(trimmed, &n); err == nil {
		return strconv.FormatInt(n, 10)
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s
	}
	return string(trimmed)
}

func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.readErr == nil {
		c.readErr = err
	}
	c.mu.Unlock()
	c.once.Do(func() { close(c.done) })
}

func (c *Client) readFailure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr != nil {
		return fmt.Errorf("sidecar rpc unavailable: %w", c.readErr)
	}
	return errors.New("sidecar rpc unavailable")
}
