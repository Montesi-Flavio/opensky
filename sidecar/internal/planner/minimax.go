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
	"net/url"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/session"
)

const (
	DefaultMiniMaxBaseURL           = "https://api.minimax.io/v1"
	DefaultMiniMaxModel             = "MiniMax-M4"
	DefaultMiniMaxReasoningEffort   = "low"
	DefaultMiniMaxMaxCompletionToks = 8192
	DefaultMiniMaxTimeout           = 180 * time.Second
)

// MiniMaxConfig configures the MiniMax M4 OpenAI-compatible planner client.
type MiniMaxConfig struct {
	BaseURL             string
	Model               string
	APIKey              string
	ReasoningEffort     string
	MaxCompletionTokens int
	Timeout             time.Duration
	HTTPClient          *http.Client
}

// MiniMax is a turn-based planner backed by MiniMax's OpenAI-compatible chat
// completions API (M4 supports text, image and video inputs, not audio).
type MiniMax struct {
	baseURL             string
	model               string
	apiKey              string
	reasoningEffort     string
	maxCompletionTokens int
	client              *http.Client
}

// NewMiniMax builds a MiniMax planner client.
func NewMiniMax(cfg MiniMaxConfig) (*MiniMax, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultMiniMaxBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("minimax planner: invalid base URL %q", baseURL)
	}
	modelID := strings.TrimSpace(cfg.Model)
	if modelID == "" {
		modelID = DefaultMiniMaxModel
	}
	effort := strings.ToLower(strings.TrimSpace(cfg.ReasoningEffort))
	if effort == "" {
		effort = DefaultMiniMaxReasoningEffort
	}
	switch effort {
	case "low", "medium", "high", "xhigh", "max":
	default:
		return nil, fmt.Errorf("minimax planner: invalid reasoning effort %q", cfg.ReasoningEffort)
	}
	maxTokens := cfg.MaxCompletionTokens
	if maxTokens < 0 {
		return nil, errors.New("minimax planner: max completion tokens must not be negative")
	}
	if maxTokens == 0 {
		maxTokens = DefaultMiniMaxMaxCompletionToks
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultMiniMaxTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &MiniMax{
		baseURL:             baseURL,
		model:               modelID,
		apiKey:              strings.TrimSpace(cfg.APIKey),
		reasoningEffort:     effort,
		maxCompletionTokens: maxTokens,
		client:              client,
	}, nil
}

// Model returns the configured model id.
func (m *MiniMax) Model() string {
	if m == nil {
		return ""
	}
	return m.model
}

// Complete sends one canonical planner request to MiniMax and maps the first
// choice back to the canonical response.
func (m *MiniMax) Complete(ctx context.Context, req Request) (Response, error) {
	if m == nil {
		return Response{}, errors.New("minimax planner: nil client")
	}
	if strings.TrimSpace(m.apiKey) == "" {
		return Response{}, errors.New("minimax planner: API key is not configured (set ICODE_DIVE_PLANNER_API_KEY)")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload := m.buildRequest(req)
	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, fmt.Errorf("minimax planner: encode request: %w", err)
	}
	endpoint := strings.TrimRight(m.baseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("minimax planner: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+m.apiKey)

	httpResp, err := m.client.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("minimax planner: request failed: %w", err)
	}
	defer httpResp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(httpResp.Body, 16<<20))
	if err != nil {
		return Response{}, fmt.Errorf("minimax planner: read response: %w", err)
	}
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		body := truncateForError(string(respBody), 600)
		switch httpResp.StatusCode {
		case http.StatusUnauthorized:
			return Response{}, fmt.Errorf("minimax planner: HTTP 401 (check API key and region/base URL: global https://api.minimax.io/v1 vs China https://api.minimaxi.com/v1): %s", body)
		case http.StatusPaymentRequired:
			return Response{}, fmt.Errorf("minimax planner: HTTP 402 (insufficient balance or quota; top up or use a funded key): %s", body)
		default:
			return Response{}, fmt.Errorf("minimax planner: HTTP %d: %s", httpResp.StatusCode, body)
		}
	}
	var decoded miniMaxChatResponse
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Response{}, fmt.Errorf("minimax planner: decode response: %w", err)
	}
	if len(decoded.Choices) == 0 {
		return Response{}, errors.New("minimax planner: response has no choices")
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

type miniMaxChatRequest struct {
	Model               string           `json:"model"`
	Messages            []miniMaxMessage `json:"messages"`
	Tools               []miniMaxTool    `json:"tools,omitempty"`
	ReasoningEffort     string           `json:"reasoning_effort,omitempty"`
	MaxCompletionTokens int              `json:"max_completion_tokens,omitempty"`
	Thinking            *miniMaxThinking `json:"thinking,omitempty"`
}

type miniMaxThinking struct {
	Type string `json:"type"`
}

type miniMaxMessage struct {
	Role             string            `json:"role"`
	Content          any               `json:"content,omitempty"`
	ReasoningContent string            `json:"reasoning_content,omitempty"`
	ToolCalls        []miniMaxToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string            `json:"tool_call_id,omitempty"`
}

type miniMaxToolCall struct {
	ID       string              `json:"id"`
	Type     string              `json:"type"`
	Function miniMaxToolFunction `json:"function"`
}

type miniMaxToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type miniMaxTool struct {
	Type     string          `json:"type"`
	Function miniMaxToolSpec `json:"function"`
}

type miniMaxToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type miniMaxContentPart struct {
	Type     string           `json:"type"`
	Text     string           `json:"text,omitempty"`
	ImageURL *miniMaxImageURL `json:"image_url,omitempty"`
}

type miniMaxImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

type miniMaxChatResponse struct {
	Choices []struct {
		Message      miniMaxResponseMessage `json:"message"`
		FinishReason string                 `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

type miniMaxResponseMessage struct {
	Role             string            `json:"role"`
	Content          string            `json:"content"`
	ReasoningContent string            `json:"reasoning_content"`
	ToolCalls        []miniMaxToolCall `json:"tool_calls"`
}

func (m *MiniMax) buildRequest(req Request) miniMaxChatRequest {
	payload := miniMaxChatRequest{
		Model:               m.model,
		ReasoningEffort:     m.reasoningEffort,
		MaxCompletionTokens: m.maxCompletionTokens,
		Messages:            buildMiniMaxMessages(req),
	}
	if len(req.Tools) > 0 {
		payload.Tools = make([]miniMaxTool, 0, len(req.Tools))
		for _, def := range req.Tools {
			schema := def.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object"}
			}
			payload.Tools = append(payload.Tools, miniMaxTool{
				Type: "function",
				Function: miniMaxToolSpec{
					Name:        def.Name,
					Description: def.Description,
					Parameters:  schema,
				},
			})
		}
	}
	return payload
}

func buildMiniMaxMessages(req Request) []miniMaxMessage {
	var out []miniMaxMessage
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
		out = append(out, miniMaxMessage{Role: "system", Content: system})
	}

	var pendingImages []miniMaxContentPart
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
		parts := []miniMaxContentPart{{Type: "text", Text: text + "."}}
		parts = append(parts, pendingImages...)
		out = append(out, miniMaxMessage{Role: "user", Content: parts})
		pendingImages = nil
		pendingImageNames = nil
	}

	for _, msg := range req.Messages {
		switch msg.Role {
		case RoleSystem:
			continue
		case RoleUser:
			flushImages()
			out = append(out, miniMaxMessage{Role: "user", Content: buildContent(msg)})
		case RoleAssistant:
			flushImages()
			assistant := miniMaxMessage{
				Role:             "assistant",
				ReasoningContent: msg.Reasoning,
			}
			if msg.Text != "" {
				assistant.Content = msg.Text
			}
			if len(msg.ToolCalls) > 0 {
				assistant.ToolCalls = make([]miniMaxToolCall, 0, len(msg.ToolCalls))
				for _, call := range msg.ToolCalls {
					args := strings.TrimSpace(string(call.Input))
					if args == "" || args == "null" {
						args = "{}"
					}
					assistant.ToolCalls = append(assistant.ToolCalls, miniMaxToolCall{
						ID:   call.ID,
						Type: "function",
						Function: miniMaxToolFunction{
							Name:      call.Name,
							Arguments: args,
						},
					})
				}
			}
			out = append(out, assistant)
		case RoleTool:
			message := miniMaxMessage{
				Role:       "tool",
				Content:    msg.Text,
				ToolCallID: msg.ToolCallID,
			}
			if msg.IsError && msg.Text == "" {
				message.Content = "tool failed"
			}
			out = append(out, message)
			for _, image := range msg.Images {
				part, ok := imagePart(image)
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

func buildContent(msg Message) any {
	if len(msg.Images) == 0 {
		return msg.Text
	}
	parts := make([]miniMaxContentPart, 0, len(msg.Images)+1)
	if msg.Text != "" {
		parts = append(parts, miniMaxContentPart{Type: "text", Text: msg.Text})
	}
	for _, image := range msg.Images {
		if part, ok := imagePart(image); ok {
			parts = append(parts, part)
		}
	}
	if len(parts) == 1 && parts[0].Type == "text" {
		return parts[0].Text
	}
	return parts
}

func imagePart(image Image) (miniMaxContentPart, bool) {
	if len(image.Data) == 0 {
		return miniMaxContentPart{}, false
	}
	mime := strings.TrimSpace(image.MIME)
	if mime == "" {
		mime = "image/jpeg"
	}
	dataURL := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image.Data)
	return miniMaxContentPart{
		Type: "image_url",
		ImageURL: &miniMaxImageURL{
			URL:    dataURL,
			Detail: "default",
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
