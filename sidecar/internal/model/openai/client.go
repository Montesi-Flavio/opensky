package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	defaultImageMimeType = "image/jpeg"
	maxErrorBodyBytes    = 1 << 20
	maxImageBytes        = 20 << 20
	maxSSELineBytes      = 10 << 20
)

type Config struct {
	BaseURL    string
	APIKey     string
	Model      string
	HTTPClient *http.Client
}

type Client struct {
	baseURL        string
	endpoint       string
	modelsEndpoint string
	apiKey         string
	model          string
	httpClient     *http.Client
}

func New(cfg Config) (*Client, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		return nil, errors.New("openai: base URL is required")
	}
	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		return nil, errors.New("openai: model is required")
	}
	base := strings.TrimRight(baseURL, "/")
	displayBase := base
	var endpoint, modelsEndpoint string
	if strings.HasSuffix(base, "/chat/completions") {
		endpoint = base
		displayBase = strings.TrimSuffix(base, "/chat/completions")
		modelsEndpoint = displayBase + "/models"
	} else {
		endpoint = base + "/chat/completions"
		modelsEndpoint = base + "/models"
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		baseURL:        displayBase,
		endpoint:       endpoint,
		modelsEndpoint: modelsEndpoint,
		apiKey:         strings.TrimSpace(cfg.APIKey),
		model:          modelName,
		httpClient:     httpClient,
	}, nil
}

func (c *Client) Stream(ctx context.Context, req model.ModelRequest, emit func(model.ModelEvent) error) (model.ModelResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	messages, err := buildMessages(req.Messages)
	if err != nil {
		return model.ModelResponse{}, err
	}
	payload := apiRequest{
		Model:    c.model,
		Stream:   true,
		Messages: messages,
		Tools:    buildTools(req.Tools),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return model.ModelResponse{}, fmt.Errorf("openai: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return model.ModelResponse{}, fmt.Errorf("openai: create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return model.ModelResponse{}, fmt.Errorf("openai: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := readErrorDetail(resp.Body)
		if detail != "" {
			return model.ModelResponse{}, fmt.Errorf("openai: request failed with status %d: %s", resp.StatusCode, detail)
		}
		return model.ModelResponse{}, fmt.Errorf("openai: request failed with status %d", resp.StatusCode)
	}

	return parseStream(ctx, resp.Body, emit)
}

type apiRequest struct {
	Model    string       `json:"model"`
	Stream   bool         `json:"stream"`
	Messages []apiMessage `json:"messages"`
	Tools    []apiTool    `json:"tools,omitempty"`
}

type apiMessage struct {
	Role       string        `json:"role"`
	Content    any           `json:"content"`
	ToolCalls  []apiToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
}

type apiContentPart struct {
	Type     string       `json:"type"`
	Text     string       `json:"text,omitempty"`
	ImageURL *apiImageURL `json:"image_url,omitempty"`
}

type apiImageURL struct {
	URL string `json:"url"`
}

type apiTool struct {
	Type     string          `json:"type"`
	Function apiToolFunction `json:"function"`
}

type apiToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters"`
}

type apiToolCall struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Function apiCallFunction `json:"function"`
}

type apiCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type toolCallDelta struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}

type streamChunk struct {
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Content   string          `json:"content,omitempty"`
			ToolCalls []toolCallDelta `json:"tool_calls,omitempty"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason,omitempty"`
	} `json:"choices"`
	Error *streamError `json:"error,omitempty"`
}

type streamError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    any    `json:"code"`
}

type toolCallBuilder struct {
	id   string
	name strings.Builder
	args strings.Builder
}

func parseStream(ctx context.Context, r io.Reader, emit func(model.ModelEvent) error) (model.ModelResponse, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), maxSSELineBytes)

	var text strings.Builder
	builders := make(map[int]*toolCallBuilder)
	var order []int
	finishReason := ""
	sawDone := false

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return model.ModelResponse{}, err
		}
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		if payload == "[DONE]" {
			sawDone = true
			break
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return model.ModelResponse{}, fmt.Errorf("openai: decode stream chunk: %w", err)
		}
		if chunk.Error != nil {
			detail := chunk.Error.Message
			if chunk.Error.Type != "" {
				if detail != "" {
					detail = chunk.Error.Type + ": " + detail
				} else {
					detail = chunk.Error.Type
				}
			}
			if detail == "" {
				detail = "unknown error"
			}
			return model.ModelResponse{}, fmt.Errorf("openai: stream error: %s", detail)
		}

		for _, choice := range chunk.Choices {
			if len(chunk.Choices) > 1 && choice.Index != 0 {
				continue
			}
			if choice.Delta.Content != "" {
				text.WriteString(choice.Delta.Content)
				if emit != nil {
					if err := emit(model.ModelEvent{Type: "text_delta", Text: choice.Delta.Content}); err != nil {
						return model.ModelResponse{}, err
					}
				}
			}
			for _, delta := range choice.Delta.ToolCalls {
				idx := resolveToolIndex(delta, builders, order)
				builder, ok := builders[idx]
				if !ok {
					builder = &toolCallBuilder{}
					builders[idx] = builder
					order = append(order, idx)
				}
				if delta.ID != "" {
					builder.id = delta.ID
				}
				// Some compatible servers resend the whole name on every delta.
				if name := delta.Function.Name; name != "" && name != builder.name.String() {
					builder.name.WriteString(name)
				}
				if delta.Function.Arguments != "" {
					builder.args.WriteString(delta.Function.Arguments)
				}
			}
			if choice.FinishReason != nil && *choice.FinishReason != "" {
				finishReason = *choice.FinishReason
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return model.ModelResponse{}, fmt.Errorf("openai: read stream: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	// A reply that ends with neither a finish_reason nor [DONE] was cut off
	// (or was not an event stream at all). Report it instead of returning
	// partial text, which the agent loop would treat as a finished answer.
	if !sawDone && finishReason == "" {
		return model.ModelResponse{}, errors.New("openai: stream ended before completion (no finish_reason or [DONE])")
	}

	calls := make([]model.ToolCall, 0, len(order))
	for i, idx := range order {
		builder := builders[idx]
		id := builder.id
		if id == "" {
			id = fmt.Sprintf("call_%d", i+1)
		}
		name := builder.name.String()
		args := strings.TrimSpace(builder.args.String())
		if args == "" {
			args = "{}"
		}
		if !json.Valid([]byte(args)) {
			return model.ModelResponse{}, fmt.Errorf("openai: invalid arguments for tool %q: %s", name, args)
		}
		calls = append(calls, model.ToolCall{
			ID:    id,
			Name:  name,
			Input: json.RawMessage(args),
		})
	}

	if emit != nil {
		if err := emit(model.ModelEvent{Type: "finish", FinishReason: finishReason}); err != nil {
			return model.ModelResponse{}, err
		}
	}
	return model.ModelResponse{
		Text:         text.String(),
		ToolCalls:    calls,
		FinishReason: finishReason,
	}, nil
}

func resolveToolIndex(delta toolCallDelta, builders map[int]*toolCallBuilder, order []int) int {
	if delta.Index != nil {
		return *delta.Index
	}
	if delta.ID != "" {
		for idx, builder := range builders {
			if builder.id == delta.ID {
				return idx
			}
		}
		for idx := 0; ; idx++ {
			if _, exists := builders[idx]; !exists {
				return idx
			}
		}
	}
	if len(order) > 0 {
		return order[len(order)-1]
	}
	return 0
}

func buildMessages(messages []model.Message) ([]apiMessage, error) {
	out := make([]apiMessage, 0, len(messages))
	for i, msg := range messages {
		switch msg.Role {
		case model.RoleSystem:
			texts := make([]string, 0, len(msg.Parts))
			for _, part := range msg.Parts {
				if part.Type != "text" {
					return nil, fmt.Errorf("openai: message %d: system part %q is not supported", i, part.Type)
				}
				if part.Text != "" {
					texts = append(texts, part.Text)
				}
			}
			out = append(out, apiMessage{Role: "system", Content: strings.Join(texts, "\n")})

		case model.RoleUser:
			content, err := buildUserContent(msg.Parts)
			if err != nil {
				return nil, fmt.Errorf("openai: message %d: %w", i, err)
			}
			out = append(out, apiMessage{Role: "user", Content: content})

		case model.RoleAssistant:
			assistant, err := buildAssistantMessage(msg.Parts)
			if err != nil {
				return nil, fmt.Errorf("openai: message %d: %w", i, err)
			}
			out = append(out, assistant)

		case model.RoleTool:
			toolMessages, err := buildToolMessages(msg.Parts)
			if err != nil {
				return nil, fmt.Errorf("openai: message %d: %w", i, err)
			}
			out = append(out, toolMessages...)

		default:
			return nil, fmt.Errorf("openai: message %d: unsupported role %q", i, msg.Role)
		}
	}
	return out, nil
}

func buildUserContent(parts []model.ContentPart) (any, error) {
	hasImage := false
	for _, part := range parts {
		switch part.Type {
		case "text":
		case "image":
			hasImage = true
		default:
			return nil, fmt.Errorf("user part %q is not supported", part.Type)
		}
	}
	if !hasImage {
		texts := make([]string, 0, len(parts))
		for _, part := range parts {
			if part.Text != "" {
				texts = append(texts, part.Text)
			}
		}
		return strings.Join(texts, "\n"), nil
	}

	content := make([]apiContentPart, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case "text":
			if part.Text != "" {
				content = append(content, apiContentPart{Type: "text", Text: part.Text})
			}
		case "image":
			url, err := imageDataURL(part)
			if err != nil {
				return nil, err
			}
			content = append(content, apiContentPart{
				Type:     "image_url",
				ImageURL: &apiImageURL{URL: url},
			})
		}
	}
	return content, nil
}

func buildAssistantMessage(parts []model.ContentPart) (apiMessage, error) {
	var texts []string
	var toolCalls []apiToolCall
	for _, part := range parts {
		switch part.Type {
		case "text":
			if part.Text != "" {
				texts = append(texts, part.Text)
			}
		case "tool_call":
			if part.ToolCallID == "" {
				return apiMessage{}, errors.New("assistant tool_call is missing id")
			}
			if part.Name == "" {
				return apiMessage{}, fmt.Errorf("assistant tool_call %q is missing name", part.ToolCallID)
			}
			args := strings.TrimSpace(string(part.Input))
			if args == "" {
				args = "{}"
			}
			if !json.Valid([]byte(args)) {
				return apiMessage{}, fmt.Errorf("assistant tool_call %q has invalid input JSON", part.Name)
			}
			toolCalls = append(toolCalls, apiToolCall{
				ID:   part.ToolCallID,
				Type: "function",
				Function: apiCallFunction{
					Name:      part.Name,
					Arguments: args,
				},
			})
		default:
			return apiMessage{}, fmt.Errorf("assistant part %q is not supported", part.Type)
		}
	}

	text := strings.Join(texts, "\n")
	var content any
	if text != "" {
		content = text
	} else if len(toolCalls) == 0 {
		content = ""
	}
	return apiMessage{
		Role:      "assistant",
		Content:   content,
		ToolCalls: toolCalls,
	}, nil
}

func buildToolMessages(parts []model.ContentPart) ([]apiMessage, error) {
	var out []apiMessage
	for _, part := range parts {
		if part.Type != "tool_result" {
			return nil, fmt.Errorf("tool part %q is not supported", part.Type)
		}
		if part.ToolCallID == "" {
			return nil, errors.New("tool_result is missing toolCallId")
		}
		content := part.Output
		if content == "" {
			content = part.Text
		}
		out = append(out, apiMessage{
			Role:       "tool",
			Content:    content,
			ToolCallID: part.ToolCallID,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("tool message has no tool_result parts")
	}
	return out, nil
}

func buildTools(defs []model.ToolDefinition) []apiTool {
	if len(defs) == 0 {
		return nil
	}
	out := make([]apiTool, 0, len(defs))
	for _, def := range defs {
		params := def.InputSchema
		if params == nil {
			params = map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			}
		}
		out = append(out, apiTool{
			Type: "function",
			Function: apiToolFunction{
				Name:        def.Name,
				Description: def.Description,
				Parameters:  params,
			},
		})
	}
	return out
}

func imageDataURL(part model.ContentPart) (string, error) {
	mimeType := part.MimeType
	if mimeType == "" {
		mimeType = defaultImageMimeType
	}
	if part.Data != "" {
		if strings.HasPrefix(part.Data, "data:") {
			return part.Data, nil
		}
		return "data:" + mimeType + ";base64," + part.Data, nil
	}
	if part.Path == "" {
		return "", fmt.Errorf("image part %q has no path or data", part.FrameID)
	}
	info, err := os.Stat(part.Path)
	if err != nil {
		return "", fmt.Errorf("read image %q: %w", part.FrameID, err)
	}
	if info.Size() > maxImageBytes {
		return "", fmt.Errorf("image %q exceeds %d bytes", part.FrameID, maxImageBytes)
	}
	data, err := os.ReadFile(part.Path)
	if err != nil {
		return "", fmt.Errorf("read image %q: %w", part.FrameID, err)
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func readErrorDetail(r io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(r, maxErrorBodyBytes))
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return ""
	}
	var parsed struct {
		Error *streamError `json:"error"`
	}
	if json.Unmarshal(data, &parsed) == nil && parsed.Error != nil {
		detail := parsed.Error.Message
		if parsed.Error.Type != "" {
			if detail != "" {
				detail = parsed.Error.Type + ": " + detail
			} else {
				detail = parsed.Error.Type
			}
		}
		if detail != "" {
			return detail
		}
	}
	if len(text) > 2000 {
		text = text[:2000] + "..."
	}
	return text
}

const checkTimeout = 8 * time.Second

// Check verifies connectivity and, when the provider exposes /models,
// reports whether the configured model is available and image-capable.
func (c *Client) Check(ctx context.Context) model.CheckResult {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	res := model.CheckResult{
		Provider: "openai-compatible",
		Model:    c.model,
		BaseURL:  c.baseURL,
	}
	checkCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, c.modelsEndpoint, nil)
	if err != nil {
		res.Detail = err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	req.Header.Set("Accept", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		res.Detail = fmt.Sprintf("models request failed: %v", err)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
		return c.checkWithChatProbe(checkCtx, start, res)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Detail = fmt.Sprintf("models endpoint returned status %d", resp.StatusCode)
		if detail := readErrorDetail(resp.Body); detail != "" {
			res.Detail += ": " + detail
		}
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		res.Detail = fmt.Sprintf("read models response: %v", err)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	var parsed struct {
		Data []struct {
			ID              string   `json:"id"`
			InputModalities []string `json:"input_modalities"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		res.Detail = fmt.Sprintf("decode models response: %v", err)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	res.OK = true
	for _, entry := range parsed.Data {
		if entry.ID != c.model {
			continue
		}
		res.Available = true
		if len(entry.InputModalities) > 0 {
			vision := false
			for _, modality := range entry.InputModalities {
				if strings.EqualFold(modality, "image") {
					vision = true
					break
				}
			}
			res.Vision = &vision
		}
		break
	}
	if !res.Available {
		res.Detail = fmt.Sprintf("model %q not found in /models response", c.model)
	}
	res.LatencyMs = time.Since(start).Milliseconds()
	return res
}

func (c *Client) checkWithChatProbe(ctx context.Context, start time.Time, res model.CheckResult) model.CheckResult {
	payload, err := json.Marshal(map[string]any{
		"model":      c.model,
		"messages":   []map[string]string{{"role": "user", "content": "ping"}},
		"max_tokens": 1,
		"stream":     false,
	})
	if err != nil {
		res.Detail = err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		res.Detail = err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		res.Detail = fmt.Sprintf("chat probe failed: %v", err)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Detail = fmt.Sprintf("chat probe failed with status %d", resp.StatusCode)
		if detail := readErrorDetail(resp.Body); detail != "" {
			res.Detail += ": " + detail
		}
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	res.OK = true
	res.Available = true
	res.Detail = "models endpoint unavailable; verified with minimal chat probe"
	res.LatencyMs = time.Since(start).Milliseconds()
	return res
}
