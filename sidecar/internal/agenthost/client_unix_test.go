//go:build !windows

package agenthost

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func shortSocketPath(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "darwin" {
		// macOS TMPDIR paths can exceed the 104-byte sun_path limit once the
		// test name is appended. Use /tmp for Unix sockets.
		short, err := os.MkdirTemp("/tmp", "dive-host-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(short) })
		dir = short
	}
	return filepath.Join(dir, name)
}

func TestClientHandshakeRequestsAndEvents(t *testing.T) {
	dir := t.TempDir()
	socketPath := shortSocketPath(t, "host.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	token := strings.Repeat("a", 64)
	serverDone := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		readLine := func() (map[string]any, error) {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return nil, err
			}
			var value map[string]any
			if err := json.Unmarshal(line, &value); err != nil {
				return nil, err
			}
			return value, nil
		}
		write := func(value any) error {
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			_, err = conn.Write(append(raw, '\n'))
			return err
		}
		hello, err := readLine()
		if err != nil {
			serverDone <- err
			return
		}
		if hello["type"] != "hello" || hello["token"] != token {
			serverDone <- &HostError{Code: "AUTH_FAILED", Message: "bad hello"}
			return
		}
		if err := write(map[string]any{
			"type":            "hello",
			"ok":              true,
			"protocolVersion": ProtocolVersion,
			"hostPid":         1234,
			"startedAt":       1,
			"hostVersion":     "test",
		}); err != nil {
			serverDone <- err
			return
		}
		for {
			msg, err := readLine()
			if err != nil {
				serverDone <- nil
				return
			}
			id, _ := msg["id"].(string)
			method, _ := msg["method"].(string)
			switch method {
			case "ping":
				_ = write(map[string]any{"type": "response", "id": id, "ok": true, "payload": map[string]any{"hostPid": 1234}})
			case "listHarnesses":
				_ = write(map[string]any{
					"type": "response",
					"id":   id,
					"ok":   true,
					"payload": map[string]any{
						"harnesses": []map[string]any{{
							"id": "claude", "label": "Claude Code", "command": "claude",
							"resumable": true, "supportsUnattended": true, "tier": "structured",
							"capabilities": map[string]any{
								"promptInput": "stdin", "streaming": true, "toolEvents": true,
								"resume": "explicit", "permissionModes": []string{"read_only", "workspace_write"},
								"cancel": "process-tree",
							},
						}},
					},
				})
			case "createOrAttach":
				_ = write(map[string]any{
					"type": "response", "id": id, "ok": true,
					"payload": map[string]any{
						"sessionId": "ses_test", "incarnationId": "inc_12345678",
						"harness": "claude", "permissionMode": "workspace_write", "cwd": dir,
						"pid": 99, "status": "live", "exitCode": nil, "nativeSessionId": nil,
						"stopRequested": false, "createdAt": 1, "startedAt": 2, "finishedAt": nil,
						"error": nil, "created": true,
						"snapshot": map[string]any{"nextSeq": 0, "events": []any{}, "truncated": false},
					},
				})
				_ = write(map[string]any{
					"type": "event", "event": "agent-event", "sessionId": "ses_test",
					"incarnationId": "inc_12345678", "seq": 0,
					"payload": map[string]any{"kind": "native_session", "nativeSessionId": "native_1"},
				})
			case "kill":
				_ = write(map[string]any{"type": "response", "id": id, "ok": true, "payload": map[string]any{"signaled": true}})
			case "sessionSnapshot":
				_ = write(map[string]any{
					"type": "response", "id": id, "ok": true,
					"payload": map[string]any{
						"sessionId": "ses_test", "incarnationId": "inc_12345678", "harness": "claude",
						"permissionMode": "workspace_write", "cwd": dir, "pid": 99, "status": "completed",
						"exitCode": 0, "nativeSessionId": "native_1", "stopRequested": false,
						"createdAt": 1, "startedAt": 2, "finishedAt": 3, "error": nil,
						"snapshot": map[string]any{"nextSeq": 1, "events": []any{}, "truncated": false},
					},
				})
			default:
				_ = write(map[string]any{
					"type": "response", "id": id, "ok": false,
					"error": map[string]any{"code": "BAD_REQUEST", "message": "unsupported method"},
				})
			}
		}
	}()

	events := make(chan Event, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	client, err := Dial(ctx, socketPath, token, func(event Event) { events <- event })
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	pid, err := client.Ping(ctx)
	if err != nil || pid != 1234 {
		t.Fatalf("ping pid=%d err=%v", pid, err)
	}
	harnesses, err := client.ListHarnesses(ctx)
	if err != nil || len(harnesses) != 1 || harnesses[0].ID != "claude" {
		t.Fatalf("harnesses=%+v err=%v", harnesses, err)
	}
	if harnesses[0].Capabilities.Resume != "explicit" {
		t.Fatalf("capabilities=%+v", harnesses[0].Capabilities)
	}
	created, err := client.CreateOrAttach(ctx, CreateOrAttachParams{
		SessionID: "ses_test", Harness: "claude", Cwd: dir, Prompt: "hello",
		PermissionMode: "workspace_write",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.SessionID != "ses_test" || created.IncarnationID != "inc_12345678" || !created.Created {
		t.Fatalf("created=%+v", created)
	}
	select {
	case event := <-events:
		if event.Type != "agent-event" || event.Payload == nil || event.Payload.NativeSessionID != "native_1" {
			t.Fatalf("event=%+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for host event")
	}
	snapshot, err := client.SessionSnapshot(ctx, "ses_test")
	if err != nil || snapshot.Status != "completed" || snapshot.NativeSessionID == nil || *snapshot.NativeSessionID != "native_1" {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
	killed, err := client.Kill(ctx, "ses_test", "inc_12345678")
	if err != nil || !killed.Signaled {
		t.Fatalf("kill=%+v err=%v", killed, err)
	}
	_ = serverDone
}

func TestClientRejectsWrongTokenAndVersion(t *testing.T) {
	socketPath := shortSocketPath(t, "host.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		_, _ = reader.ReadBytes('\n')
		response, _ := json.Marshal(map[string]any{
			"type": "hello", "ok": false,
			"error": map[string]any{"code": "AUTH_FAILED", "message": "bad token"},
		})
		_, _ = conn.Write(append(response, '\n'))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = Dial(ctx, socketPath, "wrong", nil)
	if err == nil {
		t.Fatal("expected auth error")
	}
	if hostErr, ok := err.(*HostError); !ok || hostErr.Code != "AUTH_FAILED" {
		t.Fatalf("err=%v", err)
	}
}
