package planner

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/session"
)

// openAIProfile describes the provider-specific parts of an OpenAI-compatible
// Chat Completions planner client. The harness only maps canonical functions
// and messages; DeepSeek's server-side tools (web search, OCR, fetch) are never
// included unless a caller explicitly builds them into Request.Tools.
type openAIProfile struct {
	name             string
	apiKeyEnvHint    string
	baseURL          string
	model            string
	apiKey           string
	reasoningEffort  string
	maxTokens        int
	maxTokensField   string // "max_completion_tokens" (MiniMax) or "max_tokens" (DeepSeek)
	thinking         *openAIThinking
	imageDetail      string
	requestByteLimit int
	statusHints      map[int]string
	client           *http.Client
}

type openAIPlanner struct {
	profile openAIProfile
}

func (p *openAIPlanner) Model() string {
	if p == nil {
		return ""
	}
	return p.profile.model
}

func (p *openAIPlanner) Complete(ctx context.Context, req Request) (Response, error) {
	if p == nil {
		return Response{}, errors.New("planner: nil client")
	}
	profile := p.profile
	if strings.TrimSpace(profile.apiKey) == "" {
		return Response{}, fmt.Errorf("%s: API key is not configured (set %s)", profile.name, profile.apiKeyEnvHint)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload := p.buildRequest(req)
	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, fmt.Errorf("%s: encode request: %w", profile.name, err)
	}
	if profile.requestByteLimit > 0 && len(body) > profile.requestByteLimit {
		return Response{}, fmt.Errorf("%s: request body exceeds %d MiB limit", profile.name, profile.requestByteLimit/(1024*1024))
	}
	endpoint := strings.TrimRight(profile.baseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("%s: build request: %w", profile.name, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+profile.apiKey)

	httpResp, err := profile.client.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("%s: request failed: %w", profile.name, err)
	}
	defer httpResp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(httpResp.Body, 16<<20))
	if err != nil {
		return Response{}, fmt.Errorf("%s: read response: %w", profile.name, err)
	}
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		body := truncateForError(string(respBody), 600)
		if hint, ok := profile.statusHints[httpResp.StatusCode]; ok {
			return Response{}, fmt.Errorf("%s: %s: %s", profile.name, hint, body)
		}
		return Response{}, fmt.Errorf("%s: HTTP %d: %s", profile.name, httpResp.StatusCode, body)
	}
	var decoded openAIChatResponse
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Response{}, fmt.Errorf("%s: decode response: %w", profile.name, err)
	}
	if len(decoded.Choices) == 0 {
		return Response{}, fmt.Errorf("%s: response has no choices", profile.name)
	}
	choice := decoded.Choices[0]
	out := Response{
		Text:       choice.Message.Content,
		Reasoning:  choice.Message.ReasoningContent,
		StopReason: choice.FinishReason,
		Usage: session.Usage{
			InputTokens:  decoded.Usage.PromptTokens,
			OutputTokens: decoded.Usage.CompletionTokens,
		},
	}
	if len(choice.Message.ToolCalls) > 0 {
		out.ToolCalls = make([]model.ToolCall, 0, len(choice.Message.ToolCalls))
		for _, tc := range choice.Message.ToolCalls {
			args := strings.TrimSpace(tc.Function.Arguments)
			if args == "" {
				args = "{}"
			}
			out.ToolCalls = append(out.ToolCalls, model.ToolCall{
				ID:    tc.ID,
				Name:  tc.Function.Name,
				Input: json.RawMessage(args),
			})
		}
	}
	return out, nil
}

type openAIChatRequest struct {
	Model               string          `json:"model"`
	Messages            []openAIMessage `json:"messages"`
	Tools               []openAITool    `json:"tools,omitempty"`
	ReasoningEffort     string          `json:"reasoning_effort,omitempty"`
	MaxCompletionTokens int             `json:"max_completion_tokens,omitempty"`
	MaxTokens           int             `json:"max_tokens,omitempty"`
	Thinking            *openAIThinking `json:"thinking,omitempty"`
}

type openAIThinking struct {
	Type string `json:"type"`
}

type openAIMessage struct {
	Role             string           `json:"role"`
	Content          any              `json:"content,omitempty"`
	ReasoningContent string           `json:"reasoning_content,omitempty"`
	ToolCalls        []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string           `json:"tool_call_id,omitempty"`
}

type openAIToolCall struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Function openAIToolFunction `json:"function"`
}

type openAIToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type openAITool struct {
	Type     string         `json:"type"`
	Function openAIToolSpec `json:"function"`
}

type openAIToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type openAIContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *openAIImageURL `json:"image_url,omitempty"`
}

type openAIImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message      openAIResponseMessage `json:"message"`
		FinishReason string                `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

type openAIResponseMessage struct {
	Role             string           `json:"role"`
	Content          string           `json:"content"`
	ReasoningContent string           `json:"reasoning_content"`
	ToolCalls        []openAIToolCall `json:"tool_calls"`
}

func (p *openAIPlanner) buildRequest(req Request) openAIChatRequest {
	payload := openAIChatRequest{
		Model:           p.profile.model,
		ReasoningEffort: p.profile.reasoningEffort,
		Thinking:        p.profile.thinking,
		Messages:        buildOpenAIMessages(req, p.profile.imageDetail),
	}
	switch p.profile.maxTokensField {
	case "max_tokens":
		payload.MaxTokens = p.profile.maxTokens
	default:
		payload.MaxCompletionTokens = p.profile.maxTokens
	}
	if len(req.Tools) > 0 {
		payload.Tools = make([]openAITool, 0, len(req.Tools))
		for _, def := range req.Tools {
			schema := def.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object"}
			}
			payload.Tools = append(payload.Tools, openAITool{
				Type: "function",
				Function: openAIToolSpec{
					Name:        def.Name,
					Description: def.Description,
					Parameters:  schema,
				},
			})
		}
	}
	return payload
}

func buildOpenAIMessages(req Request, imageDetail string) []openAIMessage {
	var out []openAIMessage
	system := strings.TrimSpace(req.Instructions)
	for _, msg := range req.Messages {
		if msg.Role == RoleSystem {
			if text := strings.TrimSpace(msg.Text); text != "" {
				if system != "" {
					system += "\n\n" + text
				} else {
					system = text
				}
			}
		}
	}
	if system != "" {
		out = append(out, openAIMessage{Role: "system", Content: system})
	}

	var pendingImages []openAIContentPart
	var pendingImageNames []string
	flushImages := func() {
		if len(pendingImages) == 0 {
			return
		}
		text := "Screenshot(s) from the previous tool result"
		if len(pendingImageNames) == 1 {
			text = "Screenshot from the previous " + pendingImageNames[0] + " result"
		} else if len(pendingImageNames) > 1 {
			text = "Screenshots from the previous tool results: " + strings.Join(pendingImageNames, ", ")
		}
		parts := []openAIContentPart{{Type: "text", Text: text + "."}}
		parts = append(parts, pendingImages...)
		out = append(out, openAIMessage{Role: "user", Content: parts})
		pendingImages = nil
		pendingImageNames = nil
	}

	for _, msg := range req.Messages {
		switch msg.Role {
		case RoleSystem:
			continue
		case RoleUser:
			flushImages()
			out = append(out, openAIMessage{Role: "user", Content: buildOpenAIContent(msg, imageDetail)})
		case RoleAssistant:
			flushImages()
			assistant := openAIMessage{
				Role:             "assistant",
				ReasoningContent: msg.Reasoning,
			}
			if msg.Text != "" {
				assistant.Content = msg.Text
			}
			if len(msg.ToolCalls) > 0 {
				assistant.ToolCalls = make([]openAIToolCall, 0, len(msg.ToolCalls))
				for _, call := range msg.ToolCalls {
					args := strings.TrimSpace(string(call.Input))
					if args == "" || args == "null" {
						args = "{}"
					}
					assistant.ToolCalls = append(assistant.ToolCalls, openAIToolCall{
						ID:   call.ID,
						Type: "function",
						Function: openAIToolFunction{
							Name:      call.Name,
							Arguments: args,
						},
					})
				}
			}
			out = append(out, assistant)
		case RoleTool:
			message := openAIMessage{
				Role:       "tool",
				Content:    msg.Text,
				ToolCallID: msg.ToolCallID,
			}
			if msg.IsError && msg.Text == "" {
				message.Content = "tool failed"
			}
			out = append(out, message)
			for _, image := range msg.Images {
				part, ok := openAIImagePart(image, imageDetail)
				if !ok {
					continue
				}
				pendingImages = append(pendingImages, part)
				name := strings.TrimSpace(msg.ToolName)
				if name == "" {
					name = "tool"
				}
				pendingImageNames = append(pendingImageNames, name)
			}
		}
	}
	flushImages()
	return out
}

func buildOpenAIContent(msg Message, imageDetail string) any {
	if len(msg.Images) == 0 {
		return msg.Text
	}
	parts := make([]openAIContentPart, 0, len(msg.Images)+1)
	if msg.Text != "" {
		parts = append(parts, openAIContentPart{Type: "text", Text: msg.Text})
	}
	for _, image := range msg.Images {
		if part, ok := openAIImagePart(image, imageDetail); ok {
			parts = append(parts, part)
		}
	}
	if len(parts) == 1 && parts[0].Type == "text" {
		return parts[0].Text
	}
	return parts
}

func openAIImagePart(image Image, detail string) (openAIContentPart, bool) {
	if len(image.Data) == 0 {
		return openAIContentPart{}, false
	}
	mime := strings.TrimSpace(image.MIME)
	if mime == "" {
		mime = "image/jpeg"
	}
	dataURL := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image.Data)
	return openAIContentPart{
		Type: "image_url",
		ImageURL: &openAIImageURL{
			URL:    dataURL,
			Detail: detail,
		},
	}, true
}

func truncateForError(value string, max int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}
