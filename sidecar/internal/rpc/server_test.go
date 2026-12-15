package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type testResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *Error          `json:"error"`
}

func parseLines(t *testing.T, raw string) []testResponse {
	t.Helper()
	var out []testResponse
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var msg testResponse
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("unmarshal line %q: %v", line, err)
		}
		out = append(out, msg)
	}
	return out
}

func TestServerRequestsAndNotification(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":"two","method":"echo","params":{"x":7}}`,
		`{"jsonrpc":"2.0","method":"notify","params":{"v":2}}`,
	}, "\n")

	var out bytes.Buffer
	srv := NewServer(strings.NewReader(input), &out)
	notified := false

	srv.Handle("ping", func(_ context.Context, _ json.RawMessage) (any, *Error) {
		return map[string]any{"pong": true}, nil
	})
	srv.Handle("echo", func(_ context.Context, params json.RawMessage) (any, *Error) {
		var p struct {
			X int `json:"x"`
		}
		if rpcErr := DecodeParams(params, &p); rpcErr != nil {
			return nil, rpcErr
		}
		return map[string]any{"x": p.X}, nil
	})
	srv.Handle("notify", func(_ context.Context, _ json.RawMessage) (any, *Error) {
		notified = true
		return nil, nil
	})

	if err := srv.Serve(context.Background()); err != nil {
		t.Fatalf("Serve(): %v", err)
	}
	if !notified {
		t.Fatal("notification handler was not invoked")
	}

	msgs := parseLines(t, out.String())
	if len(msgs) != 2 {
		t.Fatalf("got %d response lines, want 2: %q", len(msgs), out.String())
	}
	if string(msgs[0].ID) != "1" || msgs[0].Error != nil {
		t.Fatalf("unexpected ping response: %+v", msgs[0])
	}
	var pingResult struct {
		Pong bool `json:"pong"`
	}
	if err := json.Unmarshal(msgs[0].Result, &pingResult); err != nil || !pingResult.Pong {
		t.Fatalf("unexpected ping result %s: %v", msgs[0].Result, err)
	}

	if string(msgs[1].ID) != `"two"` || msgs[1].Error != nil {
		t.Fatalf("unexpected echo response: %+v", msgs[1])
	}
	var echoResult struct {
		X int `json:"x"`
	}
	if err := json.Unmarshal(msgs[1].Result, &echoResult); err != nil || echoResult.X != 7 {
		t.Fatalf("unexpected echo result %s: %v", msgs[1].Result, err)
	}

	before := out.Len()
	if err := srv.Notify("event", map[string]any{"type": "state", "state": "planning"}); err != nil {
		t.Fatalf("Notify(): %v", err)
	}
	notifications := parseLines(t, out.String()[before:])
	if len(notifications) != 1 {
		t.Fatalf("got %d notifications, want 1", len(notifications))
	}
	n := notifications[0]
	if n.JSONRPC != JSONRPCVersion || n.Method != "event" || len(n.ID) != 0 {
		t.Fatalf("unexpected notification: %+v", n)
	}
	var payload map[string]any
	if err := json.Unmarshal(n.Params, &payload); err != nil {
		t.Fatalf("unmarshal notification params: %v", err)
	}
	if payload["type"] != "state" || payload["state"] != "planning" {
		t.Fatalf("unexpected notification payload: %#v", payload)
	}
}

func TestServerProtocolErrors(t *testing.T) {
	input := strings.Join([]string{
		`not json`,
		`{"jsonrpc":"1.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":4,"method":"missing"}`,
		`{"jsonrpc":"2.0","id":5,"method":"strict","params":"oops"}`,
		`{"jsonrpc":"2.0","id":6,"method":"panic"}`,
	}, "\n")

	var out bytes.Buffer
	srv := NewServer(strings.NewReader(input), &out)
	srv.Handle("ping", func(_ context.Context, _ json.RawMessage) (any, *Error) {
		return map[string]any{"pong": true}, nil
	})
	srv.Handle("strict", func(_ context.Context, params json.RawMessage) (any, *Error) {
		var p struct {
			N int `json:"n"`
		}
		if rpcErr := DecodeParams(params, &p); rpcErr != nil {
			return nil, rpcErr
		}
		return p, nil
	})
	srv.Handle("panic", func(_ context.Context, _ json.RawMessage) (any, *Error) {
		panic("boom")
	})

	if err := srv.Serve(context.Background()); err != nil {
		t.Fatalf("Serve(): %v", err)
	}

	msgs := parseLines(t, out.String())
	if len(msgs) != 5 {
		t.Fatalf("got %d responses, want 5: %s", len(msgs), out.String())
	}
	wantIDs := []string{"null", "3", "4", "5", "6"}
	wantCodes := []int{CodeParseError, CodeInvalidRequest, CodeMethodNotFound, CodeInvalidParams, CodeInternalError}
	for i, msg := range msgs {
		if string(msg.ID) != wantIDs[i] {
			t.Errorf("response %d ID = %s, want %s", i, msg.ID, wantIDs[i])
		}
		if msg.Error == nil {
			t.Errorf("response %d missing error", i)
			continue
		}
		if msg.Error.Code != wantCodes[i] {
			t.Errorf("response %d error code = %d, want %d", i, msg.Error.Code, wantCodes[i])
		}
	}
}

func TestDecodeParamsOptionalNull(t *testing.T) {
	var p struct {
		Text string `json:"text"`
	}
	p.Text = "kept"
	if rpcErr := DecodeParams(nil, &p); rpcErr != nil {
		t.Fatalf("nil params: %v", rpcErr)
	}
	if rpcErr := DecodeParams(json.RawMessage("null"), &p); rpcErr != nil {
		t.Fatalf("null params: %v", rpcErr)
	}
	if p.Text != "kept" {
		t.Fatalf("optional params mutated destination: %q", p.Text)
	}
}
