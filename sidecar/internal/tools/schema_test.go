package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestRegistryValidateCall(t *testing.T) {
	registry := NewRegistry(ClickTool{}, ObserveTool{})
	cases := []struct {
		name  string
		call  model.ToolCall
		valid bool
		want  string
	}{
		{name: "valid click", call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"target":{"point":{"x":500,"y":250}},"expected_effect":"opened"}`)}, valid: true},
		{name: "missing target", call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"x":500}`)}, want: "target: is required"},
		{name: "out of range", call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"target":{"point":{"x":1001,"y":250}}}`)}, want: "x: must be <= 1000"},
		{name: "extra field", call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"target":{"point":{"x":500,"y":250}},"bogus":1}`)}, want: "bogus: is not allowed"},
		{name: "wrong type", call: model.ToolCall{Name: "click", Input: json.RawMessage(`{"target":{"point":{"x":"nope","y":250}}}`)}, want: "x: expected number"},
		{name: "unknown tool", call: model.ToolCall{Name: "nope", Input: json.RawMessage(`{}`)}, want: "unknown tool"},
		{name: "bad json", call: model.ToolCall{Name: "observe", Input: json.RawMessage(`not-json`)}, want: "invalid input JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := registry.ValidateCall(tc.call)
			if tc.valid {
				if err != nil {
					t.Fatalf("expected valid, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want contains %q", err, tc.want)
			}
		})
	}
}
