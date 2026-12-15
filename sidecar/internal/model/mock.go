package model

import (
	"context"
	"encoding/json"
	"fmt"
)

const mockDoneSummary = "demo complete"

// MockModel is a stateless scripted model for Phase 0A.
//
// On the first turn it calls observe. Once an observe result is present in
// history it calls done. It derives its decision from the request history so
// retries and multiple runs behave deterministically.
type MockModel struct{}

func NewMockModel() *MockModel {
	return &MockModel{}
}

func (m *MockModel) Stream(ctx context.Context, req ModelRequest, emit func(ModelEvent) error) (ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return ModelResponse{}, err
	}

	toolResults := collectToolResults(req.Messages)
	nextID := nextToolCallID(req.Messages)

	if len(toolResults) == 0 {
		call := ToolCall{
			ID:    nextID,
			Name:  "observe",
			Input: json.RawMessage(`{}`),
		}
		return m.emitToolCall(ctx, emit, call)
	}

	if result, ok := toolResults["observe"]; ok {
		if result.OK {
			input, err := json.Marshal(map[string]string{"summary": mockDoneSummary})
			if err != nil {
				return ModelResponse{}, err
			}
			call := ToolCall{
				ID:    nextID,
				Name:  "done",
				Input: input,
			}
			return m.emitToolCall(ctx, emit, call)
		}
		return m.emitText(ctx, emit, "unable to observe the active window")
	}

	if _, ok := toolResults["done"]; ok {
		return m.emitText(ctx, emit, mockDoneSummary)
	}

	// Unexpected history: stop cleanly instead of looping forever.
	return m.emitText(ctx, emit, "no further action")
}

func (m *MockModel) emitToolCall(ctx context.Context, emit func(ModelEvent) error, call ToolCall) (ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return ModelResponse{}, err
	}
	if emit != nil {
		callCopy := call
		if err := emit(ModelEvent{Type: "tool_call", ToolCall: &callCopy}); err != nil {
			return ModelResponse{}, err
		}
		if err := emit(ModelEvent{Type: "finish", FinishReason: "tool_call"}); err != nil {
			return ModelResponse{}, err
		}
	}
	return ModelResponse{
		ToolCalls:    []ToolCall{call},
		FinishReason: "tool_call",
	}, nil
}

func (m *MockModel) emitText(ctx context.Context, emit func(ModelEvent) error, text string) (ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return ModelResponse{}, err
	}
	if emit != nil {
		if err := emit(ModelEvent{Type: "text_delta", Text: text}); err != nil {
			return ModelResponse{}, err
		}
		if err := emit(ModelEvent{Type: "finish", FinishReason: "stop"}); err != nil {
			return ModelResponse{}, err
		}
	}
	return ModelResponse{
		Text:         text,
		FinishReason: "stop",
	}, nil
}

type mockToolResult struct {
	OK bool
}

func collectToolResults(messages []Message) map[string]mockToolResult {
	results := make(map[string]mockToolResult)
	for _, msg := range messages {
		if msg.Role != RoleTool {
			continue
		}
		for _, part := range msg.Parts {
			if part.Type != "tool_result" || part.Name == "" {
				continue
			}
			ok := false
			if part.OK != nil {
				ok = *part.OK
			}
			results[part.Name] = mockToolResult{OK: ok}
		}
	}
	return results
}

func nextToolCallID(messages []Message) string {
	count := 0
	for _, msg := range messages {
		for _, part := range msg.Parts {
			if part.Type == "tool_call" {
				count++
			}
		}
	}
	return fmt.Sprintf("call_%d", count+1)
}

func (m *MockModel) Check(ctx context.Context) CheckResult {
	if err := ctx.Err(); err != nil {
		return CheckResult{OK: false, Provider: "mock", Available: false, Detail: err.Error()}
	}
	return CheckResult{
		OK:        true,
		Provider:  "mock",
		Available: true,
		Detail:    "mock model",
	}
}
