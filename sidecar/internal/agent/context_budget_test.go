package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func buildHistory(unitCount int, failedUnit int, longOutput bool) []model.Message {
	messages := []model.Message{model.TextMessage(model.RoleUser, "original task text")}
	for i := 1; i <= unitCount; i++ {
		callID := fmt.Sprintf("call_%d", i)
		assistant := model.Message{
			Role: model.RoleAssistant,
			Parts: []model.ContentPart{{
				Type:       "tool_call",
				ToolCallID: callID,
				Name:       "click",
				Input:      json.RawMessage(fmt.Sprintf(`{"x":%d,"y":%d}`, i*10, i*10)),
			}},
		}
		ok := i != failedUnit
		output := fmt.Sprintf("result %d", i)
		if longOutput {
			output = fmt.Sprintf("result %d %s", i, strings.Repeat("output ", 100))
		}
		if !ok {
			output = "FAILED boom failure details"
		}
		toolMsg := model.Message{
			Role: model.RoleTool,
			Parts: []model.ContentPart{{
				Type:       "tool_result",
				ToolCallID: callID,
				Name:       "click",
				OK:         &ok,
				Output:     output,
			}},
		}
		obsParts := []model.ContentPart{{Type: "text", Text: fmt.Sprintf("Current observation: frame f_%d", i)}}
		if i == unitCount {
			obsParts = append(obsParts, model.ImagePart(fmt.Sprintf("f_%d", i), "/tmp/frame.jpg", "image/jpeg"))
		}
		obs := model.Message{Role: model.RoleUser, Parts: obsParts}
		messages = append(messages, assistant, toolMsg, obs)
	}
	return messages
}

func checkToolPairing(t *testing.T, messages []model.Message) {
	t.Helper()
	calls := map[string]int{}
	results := map[string]int{}
	for _, msg := range messages {
		for _, part := range msg.Parts {
			switch part.Type {
			case "tool_call":
				calls[part.ToolCallID]++
			case "tool_result":
				results[part.ToolCallID]++
			}
		}
	}
	for id, n := range calls {
		if results[id] != n {
			t.Errorf("tool_call %q has %d matching results, want %d", id, results[id], n)
		}
	}
	for id, n := range results {
		if calls[id] != n {
			t.Errorf("tool_result %q has %d matching calls, want %d", id, calls[id], n)
		}
	}
}

func TestProjectContextNoCompactionWithinBudget(t *testing.T) {
	messages := buildHistory(2, 0, false)
	cfg := ContextConfig{MaxTokens: 100000, KeepRecentUnits: 3}
	out, compacted, dropped, estimated := projectContext(messages, cfg)
	if compacted || dropped != 0 {
		t.Fatalf("unexpected compaction: compacted=%v dropped=%d", compacted, dropped)
	}
	if len(out) != len(messages) {
		t.Fatalf("message count changed: got %d want %d", len(out), len(messages))
	}
	if estimated != EstimateTokens(messages) {
		t.Fatalf("estimate = %d, want %d", estimated, EstimateTokens(messages))
	}
}

func TestProjectContextCompactsAndKeepsLatestImage(t *testing.T) {
	messages := buildHistory(5, 0, true)
	originalEstimate := EstimateTokens(messages)
	cfg := ContextConfig{MaxTokens: 300, KeepRecentUnits: 2}

	out, compacted, dropped, estimated := projectContext(messages, cfg)
	if !compacted {
		t.Fatal("expected compaction")
	}
	if dropped == 0 {
		t.Fatal("expected dropped messages")
	}
	if estimated >= originalEstimate {
		t.Fatalf("estimated tokens did not decrease: before=%d after=%d", originalEstimate, estimated)
	}
	if len(out) == 0 || out[0].Role != model.RoleUser || out[0].Parts[0].Text != "original task text" {
		t.Fatalf("task message was not preserved: %+v", out)
	}

	summaryFound := false
	for _, msg := range out {
		for _, part := range msg.Parts {
			if part.Type == "text" && strings.Contains(part.Text, "[Compacted history:") {
				summaryFound = true
				if !strings.Contains(part.Text, "click(") {
					t.Fatalf("summary missing tool lines: %q", part.Text)
				}
			}
		}
	}
	if !summaryFound {
		t.Fatalf("missing compacted summary: %+v", out)
	}

	images := imageParts(out)
	if len(images) != 1 || images[0].FrameID != "f_5" {
		t.Fatalf("images = %+v, want only latest f_5", images)
	}
	checkToolPairing(t, out)
}

func TestProjectContextKeepsSystemPromptAndTask(t *testing.T) {
	history := buildHistory(5, 0, true)
	messages := append([]model.Message{model.TextMessage(model.RoleSystem, "SYSTEM PROMPT")}, history...)
	cfg := ContextConfig{MaxTokens: 300, KeepRecentUnits: 2}

	out, compacted, dropped, _ := projectContext(messages, cfg)
	if !compacted || dropped == 0 {
		t.Fatalf("expected compaction: compacted=%v dropped=%d", compacted, dropped)
	}
	if len(out) < 2 || out[0].Role != model.RoleSystem || out[0].Parts[0].Text != "SYSTEM PROMPT" {
		t.Fatalf("system prompt was not preserved: %+v", out)
	}
	if out[1].Role != model.RoleUser || out[1].Parts[0].Text != "original task text" {
		t.Fatalf("task message was not preserved after the system prompt: %+v", out)
	}
	if compactedSummaryText(out) == "" {
		t.Fatalf("missing compacted summary: %+v", out)
	}
}

func TestProjectContextPreservesFailureEvidence(t *testing.T) {
	messages := buildHistory(4, 1, false)
	cfg := ContextConfig{MaxTokens: 200, KeepRecentUnits: 1}
	out, compacted, _, _ := projectContext(messages, cfg)
	if !compacted {
		t.Fatal("expected compaction")
	}
	summary := ""
	for _, msg := range out {
		for _, part := range msg.Parts {
			if part.Type == "text" && strings.Contains(part.Text, "[Compacted history:") {
				summary = part.Text
			}
		}
	}
	if summary == "" {
		t.Fatalf("missing summary in %+v", out)
	}
	if !strings.Contains(summary, "FAILED") || !strings.Contains(summary, "boom failure details") {
		t.Fatalf("failure evidence missing from summary: %q", summary)
	}
	images := imageParts(out)
	if len(images) != 1 || images[0].FrameID != "f_4" {
		t.Fatalf("latest image was not preserved: %+v", images)
	}
}

func TestEstimateTokens(t *testing.T) {
	ascii := model.TextMessage(model.RoleUser, strings.Repeat("a", 40))
	nonASCII := model.TextMessage(model.RoleUser, strings.Repeat("中", 10))
	if EstimateTokens([]model.Message{ascii}) != EstimateTokens([]model.Message{nonASCII}) {
		t.Fatalf("expected similar estimates for 40 ASCII chars and 10 CJK chars: %d vs %d",
			EstimateTokens([]model.Message{ascii}), EstimateTokens([]model.Message{nonASCII}))
	}
	withImage := model.Message{
		Role:  model.RoleUser,
		Parts: []model.ContentPart{model.ImagePart("f_1", "/tmp/f.jpg", "image/jpeg")},
	}
	if EstimateTokens([]model.Message{withImage}) < ImageTokenCost {
		t.Fatal("image token cost not included")
	}
}

func compactedSummaryText(messages []model.Message) string {
	for _, msg := range messages {
		for _, part := range msg.Parts {
			if part.Type == "text" && strings.HasPrefix(part.Text, compactedHistoryPrefix) {
				return part.Text
			}
		}
	}
	return ""
}

// The loop projects the already-compacted messages again on later iterations.
// The second summary must keep what the first one recorded, including failures.
func TestProjectContextSecondCompactionKeepsEarlierSummary(t *testing.T) {
	cfg := ContextConfig{MaxTokens: 150, KeepRecentUnits: 1}
	first, compacted, _, _ := projectContext(buildHistory(6, 1, false), cfg)
	if !compacted {
		t.Fatal("expected the first compaction")
	}
	firstSummary := compactedSummaryText(first)
	if !strings.Contains(firstSummary, "5 earlier tool rounds") || !strings.Contains(firstSummary, "boom failure details") {
		t.Fatalf("unexpected first summary: %q", firstSummary)
	}

	ok := true
	next := append([]model.Message(nil), first...)
	next = append(next,
		model.Message{Role: model.RoleAssistant, Parts: []model.ContentPart{{
			Type: "tool_call", ToolCallID: "call_7", Name: "click", Input: json.RawMessage(`{"x":70,"y":70}`)}}},
		model.Message{Role: model.RoleTool, Parts: []model.ContentPart{{
			Type: "tool_result", ToolCallID: "call_7", Name: "click", OK: &ok, Output: "result 7"}}},
		model.Message{Role: model.RoleUser, Parts: []model.ContentPart{{Type: "text", Text: "Current observation: frame f_7"}}},
	)
	second, compacted, _, _ := projectContext(next, cfg)
	if !compacted {
		t.Fatal("expected the second compaction")
	}
	summary := compactedSummaryText(second)
	if !strings.Contains(summary, "boom failure details") {
		t.Fatalf("second summary lost the earlier failure: %q", summary)
	}
	if !strings.Contains(summary, "6 earlier tool rounds") {
		t.Fatalf("second summary should cover 6 rounds: %q", summary)
	}
	if strings.Count(summary, compactedHistoryPrefix) != 1 {
		t.Fatalf("summary should not nest the earlier header: %q", summary)
	}
	checkToolPairing(t, second)
}
