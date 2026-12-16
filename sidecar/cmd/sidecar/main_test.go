package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/service"
)

type wireMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *rpc.Error      `json:"error"`
}

type harness struct {
	t        *testing.T
	inW      *io.PipeWriter
	lines    chan string
	svc      *service.Service
	serveErr chan error
}

func newHarness(t *testing.T, m model.Model, bridge desktop.Bridge) *harness {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	return newHarnessWithConfig(t, cfg, m, bridge)
}

func newHarnessWithConfig(t *testing.T, cfg config.Config, m model.Model, bridge desktop.Bridge) *harness {
	t.Helper()
	if cfg.DataDir == "" {
		cfg.DataDir = t.TempDir()
	}
	svc := service.New(cfg, m, bridge, nil)

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	srv := buildServer(inR, outW, svc)
	lines := make(chan string, 1024)
	serveErr := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		scanner := bufio.NewScanner(outR)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()
	go func() {
		serveErr <- srv.Serve(ctx)
	}()

	h := &harness{
		t:        t,
		inW:      inW,
		lines:    lines,
		svc:      svc,
		serveErr: serveErr,
	}
	t.Cleanup(func() {
		_ = inW.Close()
		select {
		case <-serveErr:
		case <-time.After(2 * time.Second):
		}
		_ = svc.Shutdown(2 * time.Second)
		cancel()
		_ = outW.Close()
		_ = outR.Close()
	})
	return h
}

func (h *harness) send(v any) {
	h.t.Helper()
	line, err := json.Marshal(v)
	if err != nil {
		h.t.Fatalf("marshal request: %v", err)
	}
	h.sendRaw(string(line))
}

func (h *harness) sendRaw(line string) {
	h.t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := io.WriteString(h.inW, line+"\n")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			h.t.Fatalf("write request: %v", err)
		}
	case <-time.After(2 * time.Second):
		h.t.Fatalf("timed out writing request: %s", line)
	}
}

func (h *harness) nextMessage() wireMessage {
	h.t.Helper()
	select {
	case line, ok := <-h.lines:
		if !ok {
			h.t.Fatal("output stream closed")
		}
		var msg wireMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			h.t.Fatalf("unmarshal output line %q: %v", line, err)
		}
		return msg
	case <-time.After(2 * time.Second):
		h.t.Fatal("timed out waiting for sidecar output")
		return wireMessage{}
	}
}

func decodeEvent(t *testing.T, msg wireMessage) agent.Event {
	t.Helper()
	if msg.JSONRPC != rpc.JSONRPCVersion || msg.Method != "event" || len(msg.ID) != 0 {
		t.Fatalf("unexpected event notification: %+v", msg)
	}
	var ev agent.Event
	if err := json.Unmarshal(msg.Params, &ev); err != nil {
		t.Fatalf("unmarshal event params: %v", err)
	}
	return ev
}

func parseWireLines(t *testing.T, raw string) []wireMessage {
	t.Helper()
	var msgs []wireMessage
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var msg wireMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("unmarshal output line %q: %v", line, err)
		}
		msgs = append(msgs, msg)
	}
	return msgs
}

func resultMap(t *testing.T, msg wireMessage) map[string]any {
	t.Helper()
	if msg.Error != nil {
		t.Fatalf("unexpected RPC error: %+v", msg.Error)
	}
	var result map[string]any
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		t.Fatalf("unmarshal result %s: %v", msg.Result, err)
	}
	return result
}

func errorDataCode(t *testing.T, rpcErr *rpc.Error) string {
	t.Helper()
	if rpcErr == nil {
		t.Fatal("expected an RPC error")
	}
	data, ok := rpcErr.Data.(map[string]any)
	if !ok {
		t.Fatalf("unexpected error data: %#v", rpcErr.Data)
	}
	code, _ := data["code"].(string)
	return code
}

func TestSidecarMockFlow(t *testing.T) {
	h := newHarness(t, model.NewMockModel(), desktop.NewMockBridge())

	h.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	resp := h.nextMessage()
	if string(resp.ID) != "1" || resp.Error != nil {
		t.Fatalf("unexpected ping response: %+v", resp)
	}
	var pingResult struct {
		Pong    bool   `json:"pong"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(resp.Result, &pingResult); err != nil {
		t.Fatalf("unmarshal ping result: %v", err)
	}
	if !pingResult.Pong || pingResult.Version != config.Version {
		t.Fatalf("unexpected ping result: %+v", pingResult)
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": "cfg", "method": "config.get"})
	resp = h.nextMessage()
	if string(resp.ID) != `"cfg"` {
		t.Fatalf("unexpected config.get response: %+v", resp)
	}
	cfgResult := resultMap(t, resp)
	if cfgResult["version"] != config.Version || cfgResult["mode"] != config.Mode || cfgResult["model"] != config.Model {
		t.Fatalf("unexpected config.get result: %#v", cfgResult)
	}
	if cfgResult["policy"] != config.PolicyReview {
		t.Fatalf("unexpected default policy: %#v", cfgResult)
	}
	if _, exists := cfgResult["maxSteps"]; exists {
		t.Fatalf("config.get leaked internal maxSteps: %#v", cfgResult)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "task.submit",
		"params":  map[string]any{"text": "export the demo"},
	})

	var taskResp struct {
		TaskID   string `json:"taskId"`
		Accepted bool   `json:"accepted"`
	}
	responseSeen := false
	var events []agent.Event
	deadline := time.Now().Add(2 * time.Second)
	for !responseSeen || len(events) == 0 || events[len(events)-1].Type != agent.EventRunEnd {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for mock task; events=%+v", events)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "3" {
				t.Fatalf("unexpected response id %s", msg.ID)
			}
			if msg.Error != nil {
				t.Fatalf("task.submit failed: %+v", msg.Error)
			}
			if err := json.Unmarshal(msg.Result, &taskResp); err != nil {
				t.Fatalf("unmarshal task.submit result: %v", err)
			}
			responseSeen = true
			continue
		}
		events = append(events, decodeEvent(t, msg))
	}
	if !taskResp.Accepted || taskResp.TaskID != "task_1" {
		t.Fatalf("unexpected task.submit result: %+v", taskResp)
	}

	wantTypes := []string{
		agent.EventState,
		agent.EventToolCall,
		agent.EventState,
		agent.EventFrame,
		agent.EventToolResult,
		agent.EventState,
		agent.EventToolCall,
		agent.EventState,
		agent.EventToolResult,
		agent.EventState,
		agent.EventRunEnd,
	}
	if len(events) != len(wantTypes) {
		t.Fatalf("got %d events, want %d: %+v", len(events), len(wantTypes), events)
	}
	for i, want := range wantTypes {
		if events[i].Type != want {
			t.Errorf("event %d type = %q, want %q", i, events[i].Type, want)
		}
		if events[i].TaskID != "task_1" {
			t.Errorf("event %d taskId = %q", i, events[i].TaskID)
		}
	}
	if events[0].State != agent.StatePlanning || events[2].State != agent.StateExecuting || events[5].State != agent.StatePlanning ||
		events[7].State != agent.StateExecuting || events[9].State != agent.StateDone {
		t.Fatalf("unexpected state sequence: %+v", events)
	}
	if events[1].ToolCallID != "call_1" || events[1].Name != "observe" || string(events[1].Input) != "{}" {
		t.Fatalf("unexpected observe tool_call: %+v", events[1])
	}
	frame := events[3]
	if frame.FrameID != "f_1" || frame.WindowID != "mock-win" || frame.MimeType != "image/jpeg" ||
		frame.Width != 320 || frame.Height != 180 || frame.Scale != 1 || len(frame.Hash) != 64 {
		t.Fatalf("unexpected frame event: %+v", frame)
	}
	if _, err := os.Stat(frame.Path); err != nil {
		t.Fatalf("frame file missing: %v", err)
	}
	if events[4].OK == nil || !*events[4].OK || !strings.Contains(events[4].Text, "f_1") {
		t.Fatalf("unexpected observe tool_result: %+v", events[4])
	}
	if events[6].ToolCallID != "call_2" || events[6].Name != "done" {
		t.Fatalf("unexpected done tool_call: %+v", events[6])
	}
	if events[8].OK == nil || !*events[8].OK || events[8].Text != "done" {
		t.Fatalf("unexpected done tool_result: %+v", events[8])
	}
	end := events[10]
	if end.FinishReason != agent.FinishDone || end.Iterations != 2 || end.Summary != "demo complete" || end.Error != "" {
		t.Fatalf("unexpected run_end: %+v", end)
	}

	// The active task must be cleared before run_end is delivered, so a second
	// submit immediately after run_end is accepted as task_2.
	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "task.submit",
		"params":  map[string]any{"text": "second demo"},
	})
	secondRespSeen := false
	var secondEnd *agent.Event
	deadline = time.Now().Add(2 * time.Second)
	for !secondRespSeen || secondEnd == nil {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for second task")
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "4" {
				t.Fatalf("unexpected second task response id %s", msg.ID)
			}
			if msg.Error != nil {
				t.Fatalf("second task.submit failed: %+v", msg.Error)
			}
			var res struct {
				TaskID   string `json:"taskId"`
				Accepted bool   `json:"accepted"`
			}
			if err := json.Unmarshal(msg.Result, &res); err != nil {
				t.Fatalf("unmarshal second task result: %v", err)
			}
			if !res.Accepted || res.TaskID != "task_2" {
				t.Fatalf("unexpected second task result: %+v", res)
			}
			secondRespSeen = true
			continue
		}
		ev := decodeEvent(t, msg)
		if ev.TaskID != "task_2" {
			t.Fatalf("unexpected event taskId for second task: %+v", ev)
		}
		if ev.Type == agent.EventRunEnd {
			copied := ev
			secondEnd = &copied
		}
	}
	if secondEnd.FinishReason != agent.FinishDone || secondEnd.Summary != "demo complete" {
		t.Fatalf("unexpected second run_end: %+v", *secondEnd)
	}
}

func TestSidecarRPCMethodsAndErrors(t *testing.T) {
	svc := service.New(config.Default(), model.NewMockModel(), desktop.NewMockBridge(), nil)
	defer svc.Shutdown(time.Second)

	input := strings.Join([]string{
		`{bad json`,
		`[1,2]`,
		`{"jsonrpc":"1.0","id":10,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":11,"method":"missing"}`,
		`{"jsonrpc":"2.0","id":12,"method":"task.submit","params":{"text":123}}`,
		`{"jsonrpc":"2.0","id":13,"method":"task.submit","params":{"text":"  "}}`,
		`{"jsonrpc":"2.0","method":"ping"}`,
		`{"jsonrpc":"2.0","id":14,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":15,"method":"config.get"}`,
		`{"jsonrpc":"2.0","id":16,"method":"stop"}`,
	}, "\n")

	var out bytes.Buffer
	srv := buildServer(strings.NewReader(input), &out, svc)
	if err := srv.Serve(context.Background()); err != nil {
		t.Fatalf("Serve(): %v", err)
	}

	msgs := parseWireLines(t, out.String())
	if len(msgs) != 9 {
		t.Fatalf("got %d response lines, want 9: %s", len(msgs), out.String())
	}

	checkError := func(idx int, wantID string, wantCode int) *rpc.Error {
		t.Helper()
		msg := msgs[idx]
		if string(msg.ID) != wantID {
			t.Errorf("response %d ID = %s, want %s", idx, msg.ID, wantID)
		}
		if msg.Error == nil {
			t.Fatalf("response %d missing error", idx)
		}
		if msg.Error.Code != wantCode {
			t.Errorf("response %d error code = %d, want %d", idx, msg.Error.Code, wantCode)
		}
		return msg.Error
	}

	checkError(0, "null", rpc.CodeParseError)
	checkError(1, "null", rpc.CodeInvalidRequest)
	checkError(2, "10", rpc.CodeInvalidRequest)
	checkError(3, "11", rpc.CodeMethodNotFound)
	checkError(4, "12", rpc.CodeInvalidParams)
	err := checkError(5, "13", rpc.CodeInvalidParams)
	if code := errorDataCode(t, err); code != service.CodeInvalidParams {
		t.Fatalf("error data code = %q, want %q", code, service.CodeInvalidParams)
	}

	if string(msgs[6].ID) != "14" || msgs[6].Error != nil {
		t.Fatalf("unexpected ping response: %+v", msgs[6])
	}
	ping := resultMap(t, msgs[6])
	if ping["pong"] != true || ping["version"] != config.Version {
		t.Fatalf("unexpected ping result: %#v", ping)
	}

	if string(msgs[7].ID) != "15" || msgs[7].Error != nil {
		t.Fatalf("unexpected config response: %+v", msgs[7])
	}
	cfg := resultMap(t, msgs[7])
	if cfg["version"] != config.Version || cfg["mode"] != config.Mode || cfg["model"] != config.Model {
		t.Fatalf("unexpected config result: %#v", cfg)
	}
	if _, exists := cfg["maxSteps"]; exists {
		t.Fatalf("config.get leaked internal maxSteps: %#v", cfg)
	}

	if string(msgs[8].ID) != "16" || msgs[8].Error != nil {
		t.Fatalf("unexpected stop response: %+v", msgs[8])
	}
	stop := resultMap(t, msgs[8])
	if stop["ok"] != true {
		t.Fatalf("unexpected stop result: %#v", stop)
	}
}

func TestSidecarPreviewCancelUnknownPreview(t *testing.T) {
	svc := service.New(config.Default(), model.NewMockModel(), desktop.NewMockBridge(), nil)
	defer svc.Shutdown(time.Second)

	input := `{"jsonrpc":"2.0","id":1,"method":"preview.cancel","params":{"previewId":"preview-gone"}}`
	var out bytes.Buffer
	srv := buildServer(strings.NewReader(input), &out, svc)
	if err := srv.Serve(context.Background()); err != nil {
		t.Fatalf("Serve(): %v", err)
	}

	msgs := parseWireLines(t, out.String())
	if len(msgs) != 1 || msgs[0].Error == nil {
		t.Fatalf("want one error response, got: %s", out.String())
	}
	if msgs[0].Error.Code != rpc.CodePreviewNotFound {
		t.Fatalf("error code = %d, want %d: %s", msgs[0].Error.Code, rpc.CodePreviewNotFound, out.String())
	}
	if code := errorDataCode(t, msgs[0].Error); code != service.CodePreviewNotFound {
		t.Fatalf("error data code = %q, want %q", code, service.CodePreviewNotFound)
	}
}

type blockingModel struct {
	started chan struct{}
	once    sync.Once
}

func newBlockingModel() *blockingModel {
	return &blockingModel{started: make(chan struct{})}
}

func (m *blockingModel) Stream(ctx context.Context, _ model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	m.once.Do(func() { close(m.started) })
	<-ctx.Done()
	return model.ModelResponse{}, ctx.Err()
}

func TestSidecarStopAndBusy(t *testing.T) {
	blocking := newBlockingModel()
	h := newHarness(t, blocking, desktop.NewMockBridge())

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "task.submit",
		"params":  map[string]any{"text": "slow task"},
	})
	select {
	case <-blocking.started:
	case <-time.After(2 * time.Second):
		t.Fatal("blocking model did not start")
	}

	gotSubmitResp := false
	gotPlanning := false
	for !gotSubmitResp || !gotPlanning {
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "1" || msg.Error != nil {
				t.Fatalf("unexpected task.submit response: %+v", msg)
			}
			var res struct {
				TaskID   string `json:"taskId"`
				Accepted bool   `json:"accepted"`
			}
			if err := json.Unmarshal(msg.Result, &res); err != nil {
				t.Fatalf("unmarshal task.submit result: %v", err)
			}
			if !res.Accepted || res.TaskID != "task_1" {
				t.Fatalf("unexpected task.submit result: %+v", res)
			}
			gotSubmitResp = true
			continue
		}
		ev := decodeEvent(t, msg)
		if ev.Type == agent.EventState && ev.State == agent.StatePlanning && ev.TaskID == "task_1" {
			gotPlanning = true
			continue
		}
		t.Fatalf("unexpected event while task is blocked: %+v", ev)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "task.submit",
		"params":  map[string]any{"text": "second"},
	})
	resp := h.nextMessage()
	if string(resp.ID) != "2" || resp.Error == nil || resp.Error.Code != rpc.CodeTaskBusy {
		t.Fatalf("unexpected busy response: %+v", resp)
	}
	if code := errorDataCode(t, resp.Error); code != service.CodeTaskBusy {
		t.Fatalf("busy error data code = %q", code)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "stop",
		"params":  map[string]any{"taskId": "task_999"},
	})
	resp = h.nextMessage()
	if string(resp.ID) != "3" || resp.Error == nil || resp.Error.Code != rpc.CodeTaskNotFound {
		t.Fatalf("unexpected mismatched stop response: %+v", resp)
	}
	if code := errorDataCode(t, resp.Error); code != service.CodeTaskNotFound {
		t.Fatalf("stop error data code = %q", code)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "stop",
		"params":  map[string]any{"taskId": "task_1"},
	})
	gotStopResp := false
	var finalEvents []agent.Event
	deadline := time.Now().Add(2 * time.Second)
	for !gotStopResp || len(finalEvents) == 0 || finalEvents[len(finalEvents)-1].Type != agent.EventRunEnd {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for stopped task; events=%+v", finalEvents)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "4" || msg.Error != nil {
				t.Fatalf("unexpected stop response: %+v", msg)
			}
			result := resultMap(t, msg)
			if result["ok"] != true {
				t.Fatalf("unexpected stop result: %#v", result)
			}
			gotStopResp = true
			continue
		}
		finalEvents = append(finalEvents, decodeEvent(t, msg))
	}
	if len(finalEvents) != 2 {
		t.Fatalf("got %d events after stop, want 2: %+v", len(finalEvents), finalEvents)
	}
	if finalEvents[0].Type != agent.EventState || finalEvents[0].State != agent.StateStopped || finalEvents[0].TaskID != "task_1" {
		t.Fatalf("unexpected stopped state event: %+v", finalEvents[0])
	}
	end := finalEvents[1]
	if end.Type != agent.EventRunEnd || end.TaskID != "task_1" || end.FinishReason != agent.FinishStopped ||
		end.Iterations != 1 || end.Error != "" {
		t.Fatalf("unexpected stopped run_end: %+v", end)
	}
}

func TestRunPingWithJournalFlag(t *testing.T) {
	journalPath := filepath.Join(t.TempDir(), "nested", "journal.jsonl")
	var stdout, stderr bytes.Buffer
	input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")

	code := run([]string{"--journal", journalPath, "--max-steps", "5", "--bridge", "mock"}, input, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() exit code = %d, stderr = %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}

	msgs := parseWireLines(t, stdout.String())
	if len(msgs) != 1 || string(msgs[0].ID) != "1" || msgs[0].Error != nil {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
	var result struct {
		Pong    bool   `json:"pong"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(msgs[0].Result, &result); err != nil || !result.Pong || result.Version != config.Version {
		t.Fatalf("unexpected ping result %s: %v", msgs[0].Result, err)
	}
	if _, err := os.Stat(journalPath); err != nil {
		t.Fatalf("journal file was not created: %v", err)
	}
}

type approvalFlowModel struct {
	mu    sync.Mutex
	calls int
}

func (m *approvalFlowModel) Stream(ctx context.Context, _ model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	m.mu.Lock()
	call := m.calls
	m.calls++
	m.mu.Unlock()
	switch call {
	case 0:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_1", Name: "observe", Input: json.RawMessage(`{}`)}},
			FinishReason: "tool_call",
		}, nil
	case 1:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_2", Name: "click", Input: json.RawMessage(`{"x":500,"y":400}`)}},
			FinishReason: "tool_call",
		}, nil
	default:
		return model.ModelResponse{
			ToolCalls:    []model.ToolCall{{ID: "call_3", Name: "done", Input: json.RawMessage(`{"summary":"approved"}`)}},
			FinishReason: "tool_call",
		}, nil
	}
}

func TestSidecarApprovalFlow(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Policy = config.PolicyReview
	cfg.MinActionInterval = 0
	cfg.MaxDuration = 5 * time.Second
	cfg.ApprovalTimeout = 2 * time.Second

	bridge := desktop.NewMockBridge()
	h := newHarnessWithConfig(t, cfg, &approvalFlowModel{}, bridge)

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "task.submit",
		"params":  map[string]any{"text": "click approve"},
	})

	gotSubmit := false
	var approvalRequest *agent.Event
	deadline := time.Now().Add(2 * time.Second)
	for !gotSubmit || approvalRequest == nil {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for approval request; gotSubmit=%v approval=%+v", gotSubmit, approvalRequest)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "1" || msg.Error != nil {
				t.Fatalf("unexpected task.submit response: %+v", msg)
			}
			var res struct {
				TaskID   string `json:"taskId"`
				Accepted bool   `json:"accepted"`
			}
			if err := json.Unmarshal(msg.Result, &res); err != nil || !res.Accepted || res.TaskID != "task_1" {
				t.Fatalf("unexpected task.submit result: %s err=%v", msg.Result, err)
			}
			gotSubmit = true
			continue
		}
		ev := decodeEvent(t, msg)
		if ev.Type == agent.EventApprovalRequest {
			copied := ev
			approvalRequest = &copied
		}
	}
	if approvalRequest.ToolCallID != "call_2" || approvalRequest.Name != "click" || approvalRequest.RequestID == "" {
		t.Fatalf("unexpected approval_request: %+v", *approvalRequest)
	}
	if !strings.Contains(approvalRequest.Reason, "review mode") {
		t.Fatalf("unexpected approval reason: %+v", *approvalRequest)
	}
	if actions := bridge.Actions(); len(actions) != 0 {
		t.Fatalf("click executed before approval: %+v", actions)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "confirm.response",
		"params":  map[string]any{"requestId": approvalRequest.RequestID, "allow": true},
	})

	gotConfirm := false
	var events []agent.Event
	deadline = time.Now().Add(2 * time.Second)
	for !gotConfirm || len(events) == 0 || events[len(events)-1].Type != agent.EventRunEnd {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for approved task; events=%+v", events)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "2" || msg.Error != nil {
				t.Fatalf("unexpected confirm.response response: %+v", msg)
			}
			res := resultMap(t, msg)
			if res["ok"] != true {
				t.Fatalf("unexpected confirm result: %#v", res)
			}
			gotConfirm = true
			continue
		}
		events = append(events, decodeEvent(t, msg))
	}

	actions := bridge.Actions()
	if len(actions) != 1 || actions[0].Type != "click" || actions[0].NormX != 500 || actions[0].NormY != 400 {
		t.Fatalf("unexpected actions after approval: %+v", actions)
	}

	foundResolved := false
	foundClickResult := false
	foundFrameF2 := false
	for _, ev := range events {
		switch ev.Type {
		case agent.EventApprovalResolved:
			if ev.RequestID == approvalRequest.RequestID && ev.Allowed != nil && *ev.Allowed {
				foundResolved = true
			}
		case agent.EventToolResult:
			if ev.Name == "click" && ev.OK != nil && *ev.OK {
				foundClickResult = true
			}
		case agent.EventFrame:
			if ev.FrameID == "f_2" {
				foundFrameF2 = true
			}
		}
	}
	if !foundResolved || !foundClickResult || !foundFrameF2 {
		t.Fatalf("missing expected events: resolved=%v clickResult=%v frameF2=%v events=%+v",
			foundResolved, foundClickResult, foundFrameF2, events)
	}
	end := events[len(events)-1]
	if end.FinishReason != agent.FinishDone || end.Summary != "approved" {
		t.Fatalf("unexpected run_end: %+v", end)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "confirm.response",
		"params":  map[string]any{"requestId": "apr_missing", "allow": true},
	})
	resp := h.nextMessage()
	if string(resp.ID) != "3" || resp.Error == nil || resp.Error.Code != rpc.CodeApprovalNotFound {
		t.Fatalf("unexpected unknown approval response: %+v", resp)
	}
	if code := errorDataCode(t, resp.Error); code != service.CodeApprovalNotFound {
		t.Fatalf("approval error data code = %q", code)
	}
}

func TestSidecarApprovalStop(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Policy = config.PolicyReview
	cfg.MinActionInterval = 0
	cfg.MaxDuration = 5 * time.Second
	cfg.ApprovalTimeout = 2 * time.Second

	bridge := desktop.NewMockBridge()
	h := newHarnessWithConfig(t, cfg, &approvalFlowModel{}, bridge)

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "task.submit",
		"params":  map[string]any{"text": "click then stop"},
	})
	var approvalRequestID string
	gotSubmit := false
	deadline := time.Now().Add(2 * time.Second)
	for !gotSubmit || approvalRequestID == "" {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for approval request")
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "1" || msg.Error != nil {
				t.Fatalf("unexpected task.submit response: %+v", msg)
			}
			gotSubmit = true
			continue
		}
		ev := decodeEvent(t, msg)
		if ev.Type == agent.EventApprovalRequest {
			approvalRequestID = ev.RequestID
		}
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "stop",
		"params":  map[string]any{"taskId": "task_1"},
	})
	gotStop := false
	var events []agent.Event
	deadline = time.Now().Add(2 * time.Second)
	for !gotStop || len(events) == 0 || events[len(events)-1].Type != agent.EventRunEnd {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for stopped approval task; events=%+v", events)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "2" || msg.Error != nil {
				t.Fatalf("unexpected stop response: %+v", msg)
			}
			gotStop = true
			continue
		}
		events = append(events, decodeEvent(t, msg))
	}
	if actions := bridge.Actions(); len(actions) != 0 {
		t.Fatalf("action executed after stop during approval: %+v", actions)
	}
	end := events[len(events)-1]
	if end.FinishReason != agent.FinishStopped {
		t.Fatalf("unexpected run_end after stop: %+v", end)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "confirm.response",
		"params":  map[string]any{"requestId": approvalRequestID, "allow": true},
	})
	resp := h.nextMessage()
	if string(resp.ID) != "3" || resp.Error == nil || resp.Error.Code != rpc.CodeApprovalNotFound {
		t.Fatalf("confirm after stop response: %+v", resp)
	}
}

func TestSidecarTaskTimeout(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.MaxDuration = 30 * time.Millisecond
	cfg.MinActionInterval = 0

	h := newHarnessWithConfig(t, cfg, newBlockingModel(), desktop.NewMockBridge())
	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "task.submit",
		"params":  map[string]any{"text": "slow task"},
	})
	gotResp := false
	var events []agent.Event
	deadline := time.Now().Add(2 * time.Second)
	for !gotResp || len(events) == 0 || events[len(events)-1].Type != agent.EventRunEnd {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for task timeout; events=%+v", events)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "1" || msg.Error != nil {
				t.Fatalf("unexpected task.submit response: %+v", msg)
			}
			gotResp = true
			continue
		}
		events = append(events, decodeEvent(t, msg))
	}
	end := events[len(events)-1]
	if end.FinishReason != agent.FinishTimeout || !strings.Contains(end.Error, "timed out") {
		t.Fatalf("unexpected timeout run_end: %+v", end)
	}
	foundErrorState := false
	for _, ev := range events {
		if ev.Type == agent.EventState && ev.State == agent.StateError {
			foundErrorState = true
		}
	}
	if !foundErrorState {
		t.Fatalf("missing error state for timeout: %+v", events)
	}
}

func TestPerRunJournalCreated(t *testing.T) {
	dataDir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = dataDir
	h := newHarnessWithConfig(t, cfg, model.NewMockModel(), desktop.NewMockBridge())

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "task.submit",
		"params":  map[string]any{"text": "journal test"},
	})
	gotResp := false
	var events []agent.Event
	deadline := time.Now().Add(2 * time.Second)
	for !gotResp || len(events) == 0 || events[len(events)-1].Type != agent.EventRunEnd {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for task; events=%+v", events)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "1" || msg.Error != nil {
				t.Fatalf("unexpected task.submit response: %+v", msg)
			}
			gotResp = true
			continue
		}
		events = append(events, decodeEvent(t, msg))
	}

	matches, err := filepath.Glob(filepath.Join(dataDir, "runs", "*", "journal.jsonl"))
	if err != nil {
		t.Fatalf("glob journals: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("got %d per-run journals, want 1: %v", len(matches), matches)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read journal: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != len(events) {
		t.Fatalf("journal has %d lines, want %d", len(lines), len(events))
	}
	var last map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("unmarshal last journal line: %v", err)
	}
	if last["type"] != "run_end" || last["finishReason"] != "done" {
		t.Fatalf("unexpected last journal event: %#v", last)
	}
}

func TestResolveModelConfig(t *testing.T) {
	cfg, m, err := resolveModelConfig("mock", "", "", "", config.Default())
	if err != nil {
		t.Fatalf("mock provider: %v", err)
	}
	if cfg.Mode != config.Mode || cfg.Model != config.Model || cfg.BaseURL != "" || m == nil {
		t.Fatalf("unexpected mock config: %+v", cfg)
	}

	baseURL := "http://127.0.0.1:11434/v1"
	cfg, m, err = resolveModelConfig("openai-compatible", baseURL, "vlm-model", "secret", config.Default())
	if err != nil {
		t.Fatalf("openai-compatible provider: %v", err)
	}
	if cfg.Mode != config.ModeOpenAICompatible || cfg.Model != "vlm-model" || cfg.BaseURL != baseURL || m == nil {
		t.Fatalf("unexpected openai config: %+v", cfg)
	}

	if _, _, err := resolveModelConfig("openai-compatible", "", "vlm-model", "", config.Default()); err == nil || !strings.Contains(err.Error(), "base-url") {
		t.Fatalf("expected missing base-url error, got %v", err)
	}
	if _, _, err := resolveModelConfig("openai-compatible", baseURL, "", "", config.Default()); err == nil || !strings.Contains(err.Error(), "model") {
		t.Fatalf("expected missing model error, got %v", err)
	}
	if _, _, err := resolveModelConfig("unknown", "", "", "", config.Default()); err == nil || !strings.Contains(err.Error(), "unknown provider") {
		t.Fatalf("expected unknown provider error, got %v", err)
	}
}

func TestConfigGetIncludesBaseURLWithoutSecrets(t *testing.T) {
	cfg := config.Default()
	cfg.Mode = config.ModeOpenAICompatible
	cfg.Model = "vlm-model"
	cfg.BaseURL = "http://127.0.0.1:11434/v1"

	svc := service.New(cfg, model.NewMockModel(), desktop.NewMockBridge(), nil)
	defer svc.Shutdown(time.Second)

	var out bytes.Buffer
	srv := buildServer(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"config.get"}`+"\n"), &out, svc)
	if err := srv.Serve(context.Background()); err != nil {
		t.Fatalf("Serve(): %v", err)
	}
	msgs := parseWireLines(t, out.String())
	if len(msgs) != 1 {
		t.Fatalf("got %d responses, want 1", len(msgs))
	}
	result := resultMap(t, msgs[0])
	if result["mode"] != config.ModeOpenAICompatible || result["model"] != "vlm-model" || result["baseUrl"] != cfg.BaseURL {
		t.Fatalf("unexpected config.get result: %#v", result)
	}
	if _, exists := result["apiKey"]; exists {
		t.Fatalf("config.get leaked apiKey: %#v", result)
	}
}

func TestRunRejectsUnknownProvider(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--provider", "missing", "--bridge", "mock"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 {
		t.Fatalf("run() exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "unknown provider") {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
}

func TestRunRejectsUnknownPolicy(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--policy", "bogus"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 {
		t.Fatalf("run() exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "policy config error") {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
}

func TestRunProbeDesktopMock(t *testing.T) {
	dataDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := run([]string{"--probe-desktop", "--bridge", "mock", "--data-dir", dataDir}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() exit code = %d, stderr = %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}

	var payload struct {
		Window desktop.WindowInfo `json:"window"`
		Frame  desktop.Frame      `json:"frame"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &payload); err != nil {
		t.Fatalf("unmarshal probe output %q: %v", stdout.String(), err)
	}
	if payload.Window.ID != "mock-win" || payload.Window.Title != "Mock Window" {
		t.Fatalf("unexpected probe window: %+v", payload.Window)
	}
	if payload.Frame.ID != "f_1" || payload.Frame.WindowID != "mock-win" ||
		payload.Frame.MimeType != "image/jpeg" || payload.Frame.Width != 320 || payload.Frame.Height != 180 {
		t.Fatalf("unexpected probe frame: %+v", payload.Frame)
	}
	if _, err := os.Stat(payload.Frame.Path); err != nil {
		t.Fatalf("probe frame file missing: %v", err)
	}
	if !strings.HasPrefix(payload.Frame.Path, dataDir) {
		t.Fatalf("probe frame path %q is not under data dir %q", payload.Frame.Path, dataDir)
	}
}

type slowCheckModel struct {
	model.Model
	delay time.Duration
}

func (m slowCheckModel) Check(context.Context) model.CheckResult {
	time.Sleep(m.delay)
	return model.CheckResult{OK: true}
}

func TestSidecarModelCheckDoesNotHoldBackLaterRequests(t *testing.T) {
	slow := slowCheckModel{Model: model.NewMockModel(), delay: 300 * time.Millisecond}
	svc := service.New(config.Default(), slow, desktop.NewMockBridge(), nil)
	defer svc.Shutdown(time.Second)

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"model.check"}`,
		`{"jsonrpc":"2.0","id":2,"method":"stop"}`,
	}, "\n")
	var out bytes.Buffer
	srv := buildServer(strings.NewReader(input), &out, svc)
	if err := srv.Serve(context.Background()); err != nil {
		t.Fatalf("Serve(): %v", err)
	}

	msgs := parseWireLines(t, out.String())
	if len(msgs) != 2 || string(msgs[0].ID) != "2" || string(msgs[1].ID) != "1" {
		t.Fatalf("want stop answered before the model check, got: %s", out.String())
	}
}
