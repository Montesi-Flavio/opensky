package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestAskClarificationCountsRunesNotBytes(t *testing.T) {
	run := func(question string, options []string) ToolResult {
		input, err := json.Marshal(map[string]any{"question": question, "options": options})
		if err != nil {
			t.Fatal(err)
		}
		return (AskClarificationTool{}).Execute(context.Background(), model.ToolCall{Name: "ask_clarification", Input: input}, ToolEnv{})
	}

	if result := run(strings.Repeat("问", 300), nil); !result.OK {
		t.Fatalf("300 character Chinese question rejected: %s", result.Error)
	}
	if result := run(strings.Repeat("问", 301), nil); result.OK || result.Error != "question is too long" {
		t.Fatalf("301 character Chinese question: ok=%v error=%q", result.OK, result.Error)
	}
	if result := run("选哪个？", []string{strings.Repeat("选", 80)}); !result.OK {
		t.Fatalf("80 character Chinese option rejected: %s", result.Error)
	}
	if result := run("选哪个？", []string{strings.Repeat("选", 81)}); result.OK || result.Error != "option is too long" {
		t.Fatalf("81 character Chinese option: ok=%v error=%q", result.OK, result.Error)
	}
}
