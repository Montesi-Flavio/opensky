package sidecarclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClientCallNotificationAndErrors(t *testing.T) {
	clientReader, serverWriter := io.Pipe()
	serverReader, clientWriter := io.Pipe()
	client := NewClient(clientReader, clientWriter)
	t.Cleanup(func() {
		_ = serverWriter.Close()
		_ = clientWriter.Close()
		_ = clientReader.Close()
		_ = serverReader.Close()
	})

	go func() {
		scanner := bufio.NewScanner(serverReader)
		for scanner.Scan() {
			var req requestMessage
			if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
				continue
			}
			var resp map[string]any
			switch req.Method {
			case "ping":
				resp = map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"ok": true},
				}
			case "notify":
				note, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"method":  "live.event",
					"params":  map[string]any{"n": 7},
				})
				if _, err := serverWriter.Write(append(note, '\n')); err != nil {
					return
				}
				resp = map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"notified": true},
				}
			case "fail":
				resp = map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32000, "message": "boom"},
				}
			default:
				continue
			}
			data, _ := json.Marshal(resp)
			if _, err := serverWriter.Write(append(data, '\n')); err != nil {
				return
			}
		}
	}()

	var ping struct {
		OK bool `json:"ok"`
	}
	if err := client.Call(context.Background(), "ping", nil, &ping); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if !ping.OK {
		t.Fatal("ping result was not decoded")
	}

	var notified struct {
		Notified bool `json:"notified"`
	}
	if err := client.Call(context.Background(), "notify", nil, &notified); err != nil {
		t.Fatalf("notify: %v", err)
	}
	if !notified.Notified {
		t.Fatal("notify result was not decoded")
	}
	select {
	case note := <-client.Notifications():
		if note.Method != "live.event" || !bytes.Contains(note.Params, []byte(`"n":7`)) {
			t.Fatalf("unexpected notification: %+v (%s)", note, note.Params)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for notification")
	}

	err := client.Call(context.Background(), "fail", nil, nil)
	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != -32000 || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected RPCError(-32000, boom), got %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := client.Call(ctx, "never", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}

func TestClientMatchesOutOfOrderResponses(t *testing.T) {
	clientReader, serverWriter := io.Pipe()
	serverReader, clientWriter := io.Pipe()
	client := NewClient(clientReader, clientWriter)
	t.Cleanup(func() {
		_ = serverWriter.Close()
		_ = clientWriter.Close()
		_ = clientReader.Close()
		_ = serverReader.Close()
	})

	go func() {
		scanner := bufio.NewScanner(serverReader)
		var reqs []requestMessage
		for len(reqs) < 2 && scanner.Scan() {
			var req requestMessage
			if err := json.Unmarshal(scanner.Bytes(), &req); err == nil {
				reqs = append(reqs, req)
			}
		}
		for i := len(reqs) - 1; i >= 0; i-- {
			req := reqs[i]
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"method": req.Method},
			})
			if _, err := serverWriter.Write(append(resp, '\n')); err != nil {
				return
			}
		}
	}()

	type result struct {
		Method string `json:"method"`
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	for _, method := range []string{"one", "two"} {
		method := method
		go func() {
			defer wg.Done()
			var got result
			if err := client.Call(context.Background(), method, nil, &got); err != nil {
				errs <- err
				return
			}
			if got.Method != method {
				errs <- errors.New("response matched to wrong call: got " + got.Method + " want " + method)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
