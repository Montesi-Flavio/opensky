package live

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScriptedMockReplaysCalls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script.json")
	if err := os.WriteFile(path, []byte(`{"save it": [
		{"calls": [{"name": "observe"}]},
		{"wait_ms": 1, "calls": [
			{"name": "click", "input": {"target": {"element_id": "@textfield:^(file name|nome file)"}}},
			{"name": "press", "input": {"keys": ["enter"]}}]}
	], "lost": [{"calls": [{"name": "click", "input": {"target": {"element_id": "@button:^nope$"}}}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewScriptedMockAdapter(path)
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan Event, 32)
	session, err := adapter.Open(context.Background(), Config{}, SinkFunc(func(ev Event) { events <- ev }))
	if err != nil {
		t.Fatal(err)
	}
	next := func(kind string) Event {
		t.Helper()
		return waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == kind })
	}
	ctx := context.Background()
	if err := session.SendText(ctx, "save it"); err != nil {
		t.Fatal(err)
	}
	observe := next(EventToolCall)
	if observe.Name != "observe" || string(observe.Arguments) != "{}" {
		t.Fatalf("first call: %+v", observe)
	}
	_ = session.SendToolResult(ctx, ToolResult{CallID: observe.CallID, OK: true,
		ResultJSON: `{"elements":[{"id":"e1","role":"text","name":"Nome file:"},{"id":"e2","role":"textfield","name":"Nome file:"}]}`})
	click, press := next(EventToolCall), next(EventToolCall)
	if string(click.Arguments) != `{"target": {"element_id": "e2"}}` {
		t.Fatalf("click: %s", click.Arguments)
	}
	if click.BatchID != press.BatchID || click.BatchSize != 2 || press.BatchIndex != 1 {
		t.Fatalf("not one batch: %+v %+v", click, press)
	}
	_ = session.SendToolResult(ctx, ToolResult{CallID: click.CallID, OK: true})
	_ = session.SendToolResult(ctx, ToolResult{CallID: press.CallID})
	next(EventTurnEnd)

	if err := session.SendText(ctx, "lost"); err != nil {
		t.Fatal(err)
	}
	said := ""
	for {
		ev := <-events
		if ev.Type == EventToolCall {
			t.Fatalf("called without its element: %+v", ev)
		}
		said += ev.Delta
		if ev.Type == EventTurnEnd {
			break
		}
	}
	if !strings.Contains(said, "no element matches") {
		t.Fatalf("said %q", said)
	}

	// Without a script for it, a text gets the usual reply.
	if err := session.SendText(ctx, "hello"); err != nil {
		t.Fatal(err)
	}
	next(EventTurnEnd)
}

func TestScriptedMockRejectsABadScript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script.json")
	for _, content := range []string{"", "[]", `{"x": [{"calls": []}]}`} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewScriptedMockAdapter(path); err == nil {
			t.Errorf("%q accepted", content)
		}
	}
}
