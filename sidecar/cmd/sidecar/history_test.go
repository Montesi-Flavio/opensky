package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
)

func TestSidecarRunHistoryRPC(t *testing.T) {
	h := newHarness(t, model.NewMockModel(), desktop.NewMockBridge())

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "task.submit",
		"params":  map[string]any{"text": "history task"},
	})
	gotSubmit := false
	gotEnd := false
	deadline := time.Now().Add(3 * time.Second)
	for !gotSubmit || !gotEnd {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for task; submit=%v end=%v", gotSubmit, gotEnd)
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
		if ev.Type == agent.EventRunEnd {
			gotEnd = true
		}
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "runs.list", "params": map[string]any{"limit": 10}})
	resp := h.nextMessage()
	if string(resp.ID) != "2" || resp.Error != nil {
		t.Fatalf("unexpected runs.list response: %+v", resp)
	}
	var list struct {
		Runs []struct {
			RunID        string `json:"runId"`
			TaskID       string `json:"taskId"`
			Text         string `json:"text"`
			FinishReason string `json:"finishReason"`
			Summary      string `json:"summary"`
			Iterations   int    `json:"iterations"`
			FinishedAt   string `json:"finishedAt"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(resp.Result, &list); err != nil {
		t.Fatalf("unmarshal runs.list: %v", err)
	}
	if len(list.Runs) != 1 {
		t.Fatalf("runs = %+v", list.Runs)
	}
	run := list.Runs[0]
	if run.RunID == "" || run.TaskID != "task_1" || run.Text != "history task" ||
		run.FinishReason != "done" || run.Summary != "demo complete" || run.Iterations != 2 || run.FinishedAt == "" {
		t.Fatalf("unexpected run meta: %+v", run)
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "runs.get", "params": map[string]any{"runId": run.RunID}})
	resp = h.nextMessage()
	if string(resp.ID) != "3" || resp.Error != nil {
		t.Fatalf("unexpected runs.get response: %+v", resp)
	}
	var got struct {
		Meta   map[string]any   `json:"meta"`
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(resp.Result, &got); err != nil {
		t.Fatalf("unmarshal runs.get: %v", err)
	}
	if got.Meta["runId"] != run.RunID || len(got.Events) != 11 {
		t.Fatalf("runs.get meta=%+v events=%d", got.Meta, len(got.Events))
	}
	if got.Events[len(got.Events)-1]["type"] != "run_end" {
		t.Fatalf("last event = %+v", got.Events[len(got.Events)-1])
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "runs.get", "params": map[string]any{"runId": "../escape"}})
	resp = h.nextMessage()
	if string(resp.ID) != "4" || resp.Error == nil || resp.Error.Code != rpc.CodeInvalidParams {
		t.Fatalf("unexpected traversal response: %+v", resp)
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "runs.get", "params": map[string]any{"runId": "missing_run"}})
	resp = h.nextMessage()
	if string(resp.ID) != "5" || resp.Error == nil || resp.Error.Code != rpc.CodeRunNotFound {
		t.Fatalf("unexpected missing run response: %+v", resp)
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "runs.clear"})
	resp = h.nextMessage()
	if string(resp.ID) != "6" || resp.Error != nil {
		t.Fatalf("unexpected runs.clear response: %+v", resp)
	}
	if res := resultMap(t, resp); res["ok"] != true {
		t.Fatalf("unexpected clear result: %#v", res)
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "runs.list"})
	resp = h.nextMessage()
	if string(resp.ID) != "7" || resp.Error != nil {
		t.Fatalf("unexpected runs.list after clear: %+v", resp)
	}
	var after struct {
		Runs []any `json:"runs"`
	}
	if err := json.Unmarshal(resp.Result, &after); err != nil || len(after.Runs) != 0 {
		t.Fatalf("runs after clear = %s err=%v", resp.Result, err)
	}
	if strings.Contains(string(resp.Result), "history task") {
		t.Fatalf("cleared history leaked into response: %s", resp.Result)
	}
}
