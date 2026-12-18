package rpc

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestClientCallNotifyAndNotification(t *testing.T) {
	clientToServerR, clientToServerW := io.Pipe()
	serverToClientR, serverToClientW := io.Pipe()
	server := NewServer(clientToServerR, serverToClientW)
	server.Handle("echo", func(_ context.Context, raw json.RawMessage) (any, *Error) {
		var p struct {
			Value string `json:"value"`
		}
		if rpcErr := DecodeParams(raw, &p); rpcErr != nil {
			return nil, rpcErr
		}
		return map[string]string{"value": p.Value}, nil
	})
	notified := make(chan struct{}, 1)
	server.Handle("note", func(_ context.Context, _ json.RawMessage) (any, *Error) {
		notified <- struct{}{}
		return map[string]bool{"ok": true}, nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Serve(ctx) }()

	client := NewClient(serverToClientR, clientToServerW)
	events := make(chan json.RawMessage, 1)
	client.OnNotification("live.event", func(raw json.RawMessage) {
		events <- raw
	})
	client.Start()

	var out struct {
		Value string `json:"value"`
	}
	if err := client.Call(ctx, "echo", map[string]string{"value": "hi"}, &out); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if out.Value != "hi" {
		t.Fatalf("echo result = %+v", out)
	}

	if err := server.Notify("live.event", map[string]string{"type": "state"}); err != nil {
		t.Fatalf("Notify from server: %v", err)
	}
	select {
	case raw := <-events:
		var ev map[string]string
		if err := json.Unmarshal(raw, &ev); err != nil || ev["type"] != "state" {
			t.Fatalf("notification = %s (%v)", raw, err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for notification")
	}

	if err := client.Notify("note", map[string]int{"x": 1}); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	select {
	case <-notified:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for server notification handler")
	}

	_ = clientToServerW.Close()
	_ = serverToClientW.Close()
	_ = clientToServerR.Close()
	_ = serverToClientR.Close()
	select {
	case <-client.Done():
	case <-time.After(time.Second):
		t.Fatal("client Done did not close after stream end")
	}
	client.Close()
}
