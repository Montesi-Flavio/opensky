package model

import (
	"context"
	"encoding/json"
)

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// ContentPart is a provider-neutral piece of a model message.
type ContentPart struct {
	Type       string          `json:"type"` // text, image, tool_call, tool_result
	Text       string          `json:"text,omitempty"`
	FrameID    string          `json:"frameId,omitempty"`
	Path       string          `json:"path,omitempty"`
	MimeType   string          `json:"mimeType,omitempty"`
	Data       string          `json:"data,omitempty"`
	ToolCallID string          `json:"toolCallId,omitempty"`
	Name       string          `json:"name,omitempty"`
	Input      json.RawMessage `json:"input,omitempty"`
	OK         *bool           `json:"ok,omitempty"`
	Output     string          `json:"output,omitempty"`
}

func ImagePart(frameID, path, mimeType string) ContentPart {
	if mimeType == "" {
		mimeType = "image/jpeg"
	}
	return ContentPart{
		Type:     "image",
		FrameID:  frameID,
		Path:     path,
		MimeType: mimeType,
	}
}

type Message struct {
	Role  Role          `json:"role"`
	Parts []ContentPart `json:"parts"`
}

func TextMessage(role Role, text string) Message {
	return Message{
		Role:  role,
		Parts: []ContentPart{{Type: "text", Text: text}},
	}
}

func AssistantToolCallsMessage(calls []ToolCall) Message {
	parts := make([]ContentPart, 0, len(calls))
	for _, call := range calls {
		parts = append(parts, ContentPart{
			Type:       "tool_call",
			ToolCallID: call.ID,
			Name:       call.Name,
			Input:      call.Input,
		})
	}
	return Message{Role: RoleAssistant, Parts: parts}
}

func ToolResultMessage(callID, name, output string, ok bool) Message {
	return Message{
		Role: RoleTool,
		Parts: []ContentPart{{
			Type:       "tool_result",
			ToolCallID: callID,
			Name:       name,
			OK:         &ok,
			Output:     output,
		}},
	}
}

type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type ModelRequest struct {
	Messages []Message        `json:"messages"`
	Tools    []ToolDefinition `json:"tools,omitempty"`
}

type ModelEvent struct {
	Type         string    `json:"type"` // text_delta, reasoning_delta, tool_call, finish
	Text         string    `json:"text,omitempty"`
	ToolCall     *ToolCall `json:"toolCall,omitempty"`
	FinishReason string    `json:"finishReason,omitempty"`
}

type ModelResponse struct {
	Text         string     `json:"text,omitempty"`
	ToolCalls    []ToolCall `json:"toolCalls,omitempty"`
	FinishReason string     `json:"finishReason,omitempty"`
}

// Model is the provider-neutral streaming model boundary.
type Model interface {
	Stream(ctx context.Context, req ModelRequest, emit func(ModelEvent) error) (ModelResponse, error)
}

// CheckResult reports a lightweight, provider-neutral model connectivity and
// capability check. API keys are never included.
type CheckResult struct {
	OK        bool   `json:"ok"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	BaseURL   string `json:"baseUrl,omitempty"`
	Available bool   `json:"available"`
	Vision    *bool  `json:"vision,omitempty"`
	LatencyMs int64  `json:"latencyMs"`
	Detail    string `json:"detail,omitempty"`
}

// Checker is optionally implemented by a Model provider.
type Checker interface {
	Check(ctx context.Context) CheckResult
}
