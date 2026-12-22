package agenthost

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxFrameBytes = 4*1024*1024 + 1024

type response struct {
	ok      bool
	payload json.RawMessage
	err     *HostError
}

// Client is one authenticated connection to an Agent Host process.
type Client struct {
	conn        net.Conn
	reader      *bufio.Reader
	writeMu     sync.Mutex
	nextID      atomic.Uint64
	pending     map[string]chan response
	pendingMu   sync.Mutex
	closed      chan struct{}
	closeOnce   sync.Once
	events      func(Event)
	hostPid     int
	hostVersion string

	closeErrMu sync.Mutex
	closeErr   error
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "0000000000000000"
	}
	return hex.EncodeToString(buf)
}

func Dial(ctx context.Context, socketPath, token string, events func(Event)) (*Client, error) {
	if strings.TrimSpace(socketPath) == "" {
		return nil, errors.New("agent host socket path is empty")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("agent host token is empty")
	}
	conn, err := dialEndpoint(ctx, socketPath)
	if err != nil {
		return nil, fmt.Errorf("connect agent host: %w", err)
	}
	client := &Client{
		conn:    conn,
		reader:  bufio.NewReaderSize(conn, 64*1024),
		pending: make(map[string]chan response),
		closed:  make(chan struct{}),
		events:  events,
	}

	hello := map[string]any{
		"type":            "hello",
		"protocolVersion": ProtocolVersion,
		"token":           token,
		"clientId":        fmt.Sprintf("sidecar-%d-%s", time.Now().UnixNano(), randomHex(4)),
	}
	if err := client.writeJSON(hello); err != nil {
		client.closeWithErr(err)
		return nil, fmt.Errorf("send agent host hello: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetReadDeadline(deadline)
	} else {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	}
	line, err := client.reader.ReadBytes('\n')
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		client.closeWithErr(err)
		return nil, fmt.Errorf("read agent host hello: %w", err)
	}
	var helloResp wireMessage
	if err := json.Unmarshal(bytesTrimSpace(line), &helloResp); err != nil {
		client.closeWithErr(err)
		return nil, fmt.Errorf("decode agent host hello: %w", err)
	}
	if helloResp.Type != "hello" {
		client.closeWithErr(fmt.Errorf("unexpected hello response type %q", helloResp.Type))
		return nil, fmt.Errorf("unexpected agent host hello response type %q", helloResp.Type)
	}
	if helloResp.Ok == nil || !*helloResp.Ok {
		hostErr := helloResp.Error
		if hostErr == nil {
			hostErr = &HostError{Code: "AUTH_FAILED", Message: "agent host rejected hello"}
		}
		client.closeWithErr(hostErr)
		return nil, hostErr
	}
	if helloResp.ProtocolVersion != ProtocolVersion {
		err := &HostError{
			Code:    "UNSUPPORTED_VERSION",
			Message: fmt.Sprintf("agent host protocol is v%d, sidecar expects v%d", helloResp.ProtocolVersion, ProtocolVersion),
		}
		client.closeWithErr(err)
		return nil, err
	}
	client.hostPid = helloResp.HostPid
	client.hostVersion = helloResp.HostVersion

	go client.readLoop()
	return client, nil
}

func bytesTrimSpace(value []byte) []byte {
	start := 0
	end := len(value)
	for start < end {
		switch value[start] {
		case ' ', '\t', '\r', '\n':
			start++
		default:
			goto startDone
		}
	}
startDone:
	for end > start {
		switch value[end-1] {
		case ' ', '\t', '\r', '\n':
			end--
		default:
			goto endDone
		}
	}
endDone:
	return value[start:end]
}

func (c *Client) writeJSON(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > maxFrameBytes {
		return &HostError{Code: "FRAME_TOO_LARGE", Message: "outbound frame exceeds limit"}
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.conn.Write(append(data, '\n'))
	return err
}

func (c *Client) Closed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

func (c *Client) readLoop() {
	for {
		line, err := c.reader.ReadBytes('\n')
		if len(line) > 0 {
			c.handleLine(bytesTrimSpace(line))
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				c.closeWithErr(errors.New("agent host connection closed"))
			} else {
				c.closeWithErr(err)
			}
			return
		}
	}
}

func (c *Client) handleLine(line []byte) {
	if len(line) == 0 {
		return
	}
	if len(line) > maxFrameBytes {
		c.closeWithErr(errors.New("agent host frame exceeds limit"))
		return
	}
	var message wireMessage
	if err := json.Unmarshal(line, &message); err != nil {
		return
	}
	switch message.Type {
	case "response":
		ch := c.takePending(message.ID)
		if ch == nil {
			return
		}
		if message.Ok != nil && *message.Ok {
			ch <- response{ok: true, payload: message.Payload}
		} else {
			hostErr := message.Error
			if hostErr == nil {
				hostErr = &HostError{Code: "INTERNAL", Message: "agent host returned an error"}
			}
			ch <- response{ok: false, err: hostErr}
		}
	case "event":
		event := Event{
			Type:          message.Event,
			SessionID:     message.SessionID,
			IncarnationID: message.IncarnationID,
			Pid:           message.Pid,
			Seq:           message.Seq,
			ExitCode:      message.ExitCode,
			Signal:        message.Signal,
			Requested:     message.Requested,
			Status:        message.Status,
			FromSeq:       message.FromSeq,
			ToSeq:         message.ToSeq,
			Message:       message.Message,
		}
		if message.Event == "agent-event" && len(message.Payload) > 0 {
			var payload AgentEventPayload
			if err := json.Unmarshal(message.Payload, &payload); err == nil {
				event.Payload = &payload
			}
		}
		if c.events != nil {
			func() {
				defer func() { _ = recover() }()
				c.events(event)
			}()
		}
	}
}

func (c *Client) takePending(id string) chan response {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	ch := c.pending[id]
	delete(c.pending, id)
	return ch
}

func (c *Client) closeWithErr(err error) {
	c.closeOnce.Do(func() {
		c.closeErrMu.Lock()
		c.closeErr = err
		c.closeErrMu.Unlock()
		close(c.closed)
		_ = c.conn.Close()
		c.pendingMu.Lock()
		for id, ch := range c.pending {
			delete(c.pending, id)
			select {
			case ch <- response{ok: false, err: &HostError{Code: "INTERNAL", Message: err.Error()}}:
			default:
			}
		}
		c.pendingMu.Unlock()
	})
}

func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		c.closeErrMu.Lock()
		c.closeErr = errors.New("client closed")
		c.closeErrMu.Unlock()
		close(c.closed)
		_ = c.conn.Close()
		c.pendingMu.Lock()
		for id, ch := range c.pending {
			delete(c.pending, id)
			select {
			case ch <- response{ok: false, err: &HostError{Code: "INTERNAL", Message: "agent host client closed"}}:
			default:
			}
		}
		c.pendingMu.Unlock()
	})
	return nil
}

func (c *Client) request(ctx context.Context, method string, params any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.Closed() {
		return errors.New("agent host connection is closed")
	}
	if params == nil {
		params = map[string]any{}
	}
	id := fmt.Sprintf("req_%d", c.nextID.Add(1))
	ch := make(chan response, 1)
	c.pendingMu.Lock()
	if c.Closed() {
		c.pendingMu.Unlock()
		return errors.New("agent host connection is closed")
	}
	c.pending[id] = ch
	c.pendingMu.Unlock()
	if err := c.writeJSON(map[string]any{
		"type":   "request",
		"id":     id,
		"method": method,
		"params": params,
	}); err != nil {
		c.takePending(id)
		return err
	}
	select {
	case <-ctx.Done():
		c.takePending(id)
		return ctx.Err()
	case <-c.closed:
		c.closeErrMu.Lock()
		err := c.closeErr
		c.closeErrMu.Unlock()
		if err == nil {
			err = errors.New("agent host connection closed")
		}
		return err
	case resp := <-ch:
		if !resp.ok {
			if resp.err == nil {
				return &HostError{Code: "INTERNAL", Message: "agent host request failed"}
			}
			return resp.err
		}
		if out != nil && len(resp.payload) > 0 {
			if err := json.Unmarshal(resp.payload, out); err != nil {
				return fmt.Errorf("decode agent host %s response: %w", method, err)
			}
		}
		return nil
	}
}

func (c *Client) ListHarnesses(ctx context.Context) ([]HarnessSummary, error) {
	var payload ListHarnessesPayload
	if err := c.request(ctx, "listHarnesses", nil, &payload); err != nil {
		return nil, err
	}
	return payload.Harnesses, nil
}

func (c *Client) DetectHarnesses(ctx context.Context, harness string) ([]HarnessDetection, error) {
	params := map[string]any{}
	if strings.TrimSpace(harness) != "" {
		params["harness"] = strings.TrimSpace(harness)
	}
	var payload HarnessDetectionPayload
	if err := c.request(ctx, "detectHarnesses", params, &payload); err != nil {
		return nil, err
	}
	return payload.Results, nil
}

func (c *Client) CreateOrAttach(ctx context.Context, params CreateOrAttachParams) (CreateOrAttachPayload, error) {
	var payload CreateOrAttachPayload
	if err := c.request(ctx, "createOrAttach", params, &payload); err != nil {
		return CreateOrAttachPayload{}, err
	}
	return payload, nil
}

func (c *Client) Kill(ctx context.Context, sessionID, incarnationID string) (KillPayload, error) {
	var payload KillPayload
	if err := c.request(ctx, "kill", map[string]any{
		"sessionId":     sessionID,
		"incarnationId": incarnationID,
	}, &payload); err != nil {
		return KillPayload{}, err
	}
	return payload, nil
}

func (c *Client) SessionSnapshot(ctx context.Context, sessionID string) (SessionSnapshotPayload, error) {
	var payload SessionSnapshotPayload
	if err := c.request(ctx, "sessionSnapshot", map[string]any{"sessionId": sessionID}, &payload); err != nil {
		return SessionSnapshotPayload{}, err
	}
	return payload, nil
}

func (c *Client) ShutdownIfIdle(ctx context.Context) (ShutdownIfIdlePayload, error) {
	var payload ShutdownIfIdlePayload
	if err := c.request(ctx, "shutdownIfIdle", nil, &payload); err != nil {
		return ShutdownIfIdlePayload{}, err
	}
	return payload, nil
}

func (c *Client) Ping(ctx context.Context) (int, error) {
	var payload struct {
		HostPid int `json:"hostPid"`
	}
	if err := c.request(ctx, "ping", nil, &payload); err != nil {
		return 0, err
	}
	return payload.HostPid, nil
}

func (c *Client) Shutdown(ctx context.Context) error {
	return c.request(ctx, "shutdown", nil, nil)
}
