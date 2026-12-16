package anthropic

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
	defaultMaxTokens      = 8192
	defaultVersion        = "2023-06-01"
	defaultAuthScheme     = "x-api-key"
	defaultImageMimeType  = "image/jpeg"
	maxErrorBodyBytes     = 1 << 20
	maxImageBytes         = 20 << 20
	maxModelsResponseSize = 8 << 20
	maxSSELineBytes       = 10 << 20
	checkTimeout          = 8 * time.Second
)

type Config struct {
	BaseURL    string
	APIKey     string
	Model      string
	MaxTokens  int
	Version    string
	AuthScheme string
	HTTPClient *http.Client
}

type Client struct {
	baseURL        string
	endpoint       string
	modelsEndpoint string
	apiKey         string
	model          string
	maxTokens      int
	version        string
	authScheme     string
	httpClient     *http.Client
}

func New(cfg Config) (*Client, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		return nil, errors.New("anthropic: base URL is required")
	}
	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		return nil, errors.New("anthropic: model is required")
	}
	version := strings.TrimSpace(cfg.Version)
	if version == "" {
		version = defaultVersion
	}
	authScheme := strings.ToLower(strings.TrimSpace(cfg.AuthScheme))
	if authScheme == "" {
		authScheme = defaultAuthScheme
	}
	switch authScheme {
	case "x-api-key", "bearer":
	default:
		return nil, fmt.Errorf("anthropic: unsupported auth scheme %q (want x-api-key or bearer)", cfg.AuthScheme)
	}
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}

	base := strings.TrimRight(baseURL, "/")
	var endpoint, modelsEndpoint string
	switch {
	case strings.HasSuffix(base, "/v1/messages"):
		endpoint = base
		modelsEndpoint = strings.TrimSuffix(base, "/messages") + "/models"
	case strings.HasSuffix(base, "/v1"):
		endpoint = base + "/messages"
		modelsEndpoint = base + "/models"
	default:
		endpoint = base + "/v1/messages"
		modelsEndpoint = base + "/v1/models"
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		baseURL:        base,
		endpoint:       endpoint,
		modelsEndpoint: modelsEndpoint,
		apiKey:         strings.TrimSpace(cfg.APIKey),
		model:          modelName,
		maxTokens:      maxTokens,
		version:        version,
		authScheme:     authScheme,
		httpClient:     httpClient,
	}, nil
}

func (c *Client) setAuthHeaders(req *http.Request) {
	req.Header.Set("anthropic-version", c.version)
	if c.apiKey == "" {
		return
	}
	if c.authScheme == "bearer" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
		return
	}
	req.Header.Set("x-api-key", c.apiKey)
}

func (c *Client) Stream(ctx context.Context, req model.ModelRequest, emit func(model.ModelEvent) error) (model.ModelResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	payload, err := buildRequest(c.model, c.maxTokens, req)
	if err != nil {
		return model.ModelResponse{}, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return model.ModelResponse{}, fmt.Errorf("anthropic: encode request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return model.ModelResponse{}, fmt.Errorf("anthropic: create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	c.setAuthHeaders(httpReq)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return model.ModelResponse{}, fmt.Errorf("anthropic: request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := readErrorDetail(resp.Body)
		if detail != "" {
			return model.ModelResponse{}, fmt.Errorf("anthropic: request failed with status %d: %s", resp.StatusCode, detail)
		}
		return model.ModelResponse{}, fmt.Errorf("anthropic: request failed with status %d", resp.StatusCode)
	}
	return parseStream(ctx, resp.Body, emit)
}

type apiRequest struct {
	Model     string       `json:"model"`
	MaxTokens int          `json:"max_tokens"`
	System    string       `json:"system,omitempty"`
	Messages  []apiMessage `json:"messages"`
	Tools     []apiTool    `json:"tools,omitempty"`
	Stream    bool         `json:"stream"`
}

type apiMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

type apiTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema"`
}

func buildRequest(modelName string, maxTokens int, req model.ModelRequest) (apiRequest, error) {
	messages, system, err := buildMessages(req.Messages)
	if err != nil {
		return apiRequest{}, err
	}
	tools := make([]apiTool, 0, len(req.Tools))
	for _, def := range req.Tools {
		schema := def.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		tools = append(tools, apiTool{Name: def.Name, Description: def.Description, InputSchema: schema})
	}
	return apiRequest{
		Model:     modelName,
		MaxTokens: maxTokens,
		System:    system,
		Messages:  messages,
		Tools:     tools,
		Stream:    true,
	}, nil
}

func buildMessages(messages []model.Message) ([]apiMessage, string, error) {
	var systemParts []string
	out := make([]apiMessage, 0, len(messages))
	appendMessage := func(role string, blocks []any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, blocks...)
			return
		}
		out = append(out, apiMessage{Role: role, Content: blocks})
	}

	for i, msg := range messages {
		switch msg.Role {
		case model.RoleSystem:
			for _, part := range msg.Parts {
				if part.Type != "text" {
					return nil, "", fmt.Errorf("anthropic: message %d: system part %q is not supported", i, part.Type)
				}
				if part.Text != "" {
					systemParts = append(systemParts, part.Text)
				}
			}

		case model.RoleUser:
			blocks := make([]any, 0, len(msg.Parts))
			for _, part := range msg.Parts {
				switch part.Type {
				case "text":
					if part.Text != "" {
						blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
					}
				case "image":
					mediaType, data, err := imageSource(part)
					if err != nil {
						return nil, "", fmt.Errorf("anthropic: message %d: %w", i, err)
					}
					blocks = append(blocks, map[string]any{
						"type": "image",
						"source": map[string]any{
							"type":       "base64",
							"media_type": mediaType,
							"data":       data,
						},
					})
				default:
					return nil, "", fmt.Errorf("anthropic: message %d: user part %q is not supported", i, part.Type)
				}
			}
			appendMessage("user", blocks)

		case model.RoleAssistant:
			blocks := make([]any, 0, len(msg.Parts))
			for _, part := range msg.Parts {
				switch part.Type {
				case "text":
					if part.Text != "" {
						blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
					}
				case "tool_call":
					if part.ToolCallID == "" {
						return nil, "", fmt.Errorf("anthropic: message %d: assistant tool_call is missing id", i)
					}
					if part.Name == "" {
						return nil, "", fmt.Errorf("anthropic: message %d: assistant tool_call is missing name", i)
					}
					input := any(map[string]any{})
					if len(bytes.TrimSpace(part.Input)) > 0 {
						if err := json.Unmarshal(part.Input, &input); err != nil {
							return nil, "", fmt.Errorf("anthropic: message %d: tool_call %q has invalid input: %w", i, part.Name, err)
						}
						if _, ok := input.(map[string]any); !ok {
							return nil, "", fmt.Errorf("anthropic: message %d: tool_call %q input must be a JSON object", i, part.Name)
						}
					}
					blocks = append(blocks, map[string]any{
						"type":  "tool_use",
						"id":    part.ToolCallID,
						"name":  part.Name,
						"input": input,
					})
				default:
					return nil, "", fmt.Errorf("anthropic: message %d: assistant part %q is not supported", i, part.Type)
				}
			}
			appendMessage("assistant", blocks)

		case model.RoleTool:
			blocks := make([]any, 0, len(msg.Parts))
			for _, part := range msg.Parts {
				if part.Type != "tool_result" {
					return nil, "", fmt.Errorf("anthropic: message %d: tool part %q is not supported", i, part.Type)
				}
				if part.ToolCallID == "" {
					return nil, "", fmt.Errorf("anthropic: message %d: tool_result is missing toolCallId", i)
				}
				content := part.Output
				if content == "" {
					content = part.Text
				}
				block := map[string]any{
					"type":        "tool_result",
					"tool_use_id": part.ToolCallID,
					"content":     content,
				}
				if part.OK != nil && !*part.OK {
					block["is_error"] = true
				}
				blocks = append(blocks, block)
			}
			appendMessage("user", blocks)

		default:
			return nil, "", fmt.Errorf("anthropic: message %d: unsupported role %q", i, msg.Role)
		}
	}
	return out, strings.Join(systemParts, "\n"), nil
}

func imageSource(part model.ContentPart) (string, string, error) {
	mimeType := strings.TrimSpace(part.MimeType)
	if mimeType == "" {
		mimeType = defaultImageMimeType
	}
	if part.Data != "" {
		if strings.HasPrefix(part.Data, "data:") {
			comma := strings.Index(part.Data, ",")
			if comma < 0 {
				return "", "", fmt.Errorf("invalid data URL for image %q", part.FrameID)
			}
			header := part.Data[len("data:"):comma]
			if !strings.HasSuffix(header, ";base64") {
				return "", "", fmt.Errorf("image data URL for %q is not base64 encoded", part.FrameID)
			}
			if media := strings.TrimSuffix(header, ";base64"); media != "" {
				mimeType = media
			}
			return mimeType, part.Data[comma+1:], nil
		}
		return mimeType, part.Data, nil
	}
	if part.Path == "" {
		return "", "", fmt.Errorf("image part %q has no path or data", part.FrameID)
	}
	info, err := os.Stat(part.Path)
	if err != nil {
		return "", "", fmt.Errorf("read image %q: %w", part.FrameID, err)
	}
	if info.Size() > maxImageBytes {
		return "", "", fmt.Errorf("image %q exceeds %d bytes", part.FrameID, maxImageBytes)
	}
	data, err := os.ReadFile(part.Path)
	if err != nil {
		return "", "", fmt.Errorf("read image %q: %w", part.FrameID, err)
	}
	return mimeType, base64.StdEncoding.EncodeToString(data), nil
}

type toolBlock struct {
	id   string
	name string
	args strings.Builder
}

type contentBlockStart struct {
	Type     string          `json:"type"`
	ID       string          `json:"id,omitempty"`
	Name     string          `json:"name,omitempty"`
	Text     string          `json:"text,omitempty"`
	Thinking string          `json:"thinking,omitempty"`
	Input    json.RawMessage `json:"input,omitempty"`
}

type streamDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text,omitempty"`
	PartialJSON string `json:"partial_json,omitempty"`
	StopReason  string `json:"stop_reason,omitempty"`
	Thinking    string `json:"thinking,omitempty"`
}

type streamError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type streamEvent struct {
	Type         string             `json:"type"`
	Index        *int               `json:"index,omitempty"`
	ContentBlock *contentBlockStart `json:"content_block,omitempty"`
	Delta        *streamDelta       `json:"delta,omitempty"`
	Error        *streamError       `json:"error,omitempty"`
}

func parseStream(ctx context.Context, r io.Reader, emit func(model.ModelEvent) error) (model.ModelResponse, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), maxSSELineBytes)

	var text strings.Builder
	stopReason := ""
	sawStop := false
	blocks := make(map[int]*toolBlock)
	order := make([]int, 0)

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return model.ModelResponse{}, err
		}
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		var event streamEvent
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return model.ModelResponse{}, fmt.Errorf("anthropic: decode stream event: %w", err)
		}
		switch event.Type {
		case "content_block_start":
			idx := eventIndex(event.Index)
			if event.ContentBlock == nil {
				continue
			}
			switch event.ContentBlock.Type {
			case "tool_use":
				blocks[idx] = &toolBlock{id: event.ContentBlock.ID, name: event.ContentBlock.Name}
				order = append(order, idx)
			case "text":
				if event.ContentBlock.Text != "" {
					text.WriteString(event.ContentBlock.Text)
					if emit != nil {
						if err := emit(model.ModelEvent{Type: "text_delta", Text: event.ContentBlock.Text}); err != nil {
							return model.ModelResponse{}, err
						}
					}
				}
			default:
				// Ignore thinking/signature or unknown blocks.
			}
		case "content_block_delta":
			idx := eventIndex(event.Index)
			if event.Delta == nil {
				continue
			}
			switch event.Delta.Type {
			case "text_delta":
				if event.Delta.Text != "" {
					text.WriteString(event.Delta.Text)
					if emit != nil {
						if err := emit(model.ModelEvent{Type: "text_delta", Text: event.Delta.Text}); err != nil {
							return model.ModelResponse{}, err
						}
					}
				}
			case "input_json_delta":
				if block := blocks[idx]; block != nil {
					block.args.WriteString(event.Delta.PartialJSON)
				}
			default:
				// Ignore thinking_delta/signature_delta or unknown deltas.
			}
		case "message_delta":
			if event.Delta != nil && event.Delta.StopReason != "" {
				stopReason = event.Delta.StopReason
			}
		case "message_stop":
			sawStop = true
		case "error":
			detail := "unknown error"
			if event.Error != nil {
				detail = event.Error.Message
				if event.Error.Type != "" {
					if detail != "" {
						detail = event.Error.Type + ": " + detail
					} else {
						detail = event.Error.Type
					}
				}
			}
			return model.ModelResponse{}, fmt.Errorf("anthropic: stream error: %s", detail)
		default:
			// message_start, content_block_stop, ping.
		}
	}
	if err := scanner.Err(); err != nil {
		return model.ModelResponse{}, fmt.Errorf("anthropic: read stream: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	// A reply that ends with neither a stop_reason nor message_stop was cut
	// off (or was not an event stream at all). Report it instead of returning
	// partial text, which the agent loop would treat as a finished answer.
	if !sawStop && stopReason == "" {
		return model.ModelResponse{}, errors.New("anthropic: stream ended before completion (no stop_reason or message_stop)")
	}

	calls := make([]model.ToolCall, 0, len(order))
	for i, idx := range order {
		block := blocks[idx]
		id := block.id
		if id == "" {
			id = fmt.Sprintf("call_%d", i+1)
		}
		args := strings.TrimSpace(block.args.String())
		if args == "" {
			args = "{}"
		}
		if !json.Valid([]byte(args)) {
			return model.ModelResponse{}, fmt.Errorf("anthropic: invalid input for tool %q: %s", block.name, args)
		}
		calls = append(calls, model.ToolCall{
			ID:    id,
			Name:  block.name,
			Input: json.RawMessage(args),
		})
	}
	finishReason := mapStopReason(stopReason)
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

func eventIndex(index *int) int {
	if index == nil {
		return 0
	}
	return *index
}

func mapStopReason(reason string) string {
	switch reason {
	case "end_turn", "stop_sequence":
		return "stop"
	case "tool_use":
		return "tool_calls"
	case "max_tokens":
		return "length"
	default:
		return reason
	}
}

func (c *Client) Check(ctx context.Context) model.CheckResult {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	res := model.CheckResult{
		Provider: "anthropic-compatible",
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
	c.setAuthHeaders(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		res.Detail = fmt.Sprintf("models request failed: %v", err)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
		return c.checkWithMessageProbe(checkCtx, start, res)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Detail = fmt.Sprintf("models endpoint returned status %d", resp.StatusCode)
		if detail := readErrorDetail(resp.Body); detail != "" {
			res.Detail += ": " + detail
		}
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxModelsResponseSize))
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

func (c *Client) checkWithMessageProbe(ctx context.Context, start time.Time, res model.CheckResult) model.CheckResult {
	payload, err := json.Marshal(map[string]any{
		"model":      c.model,
		"max_tokens": 16,
		"stream":     false,
		"messages": []map[string]any{
			{"role": "user", "content": []map[string]any{{"type": "text", "text": "ping"}}},
		},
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
	c.setAuthHeaders(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		res.Detail = fmt.Sprintf("messages probe failed: %v", err)
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Detail = fmt.Sprintf("messages probe failed with status %d", resp.StatusCode)
		if detail := readErrorDetail(resp.Body); detail != "" {
			res.Detail += ": " + detail
		}
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	res.OK = true
	res.Available = true
	res.Detail = "models endpoint unavailable; verified with minimal messages probe"
	res.LatencyMs = time.Since(start).Milliseconds()
	return res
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
		Error *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &parsed) == nil && parsed.Error != nil {
		detail := strings.TrimSpace(parsed.Error.Message)
		if parsed.Error.Type != "" {
			if detail != "" {
				detail = parsed.Error.Type + ": " + detail
			} else {
				detail = parsed.Error.Type
			}
		}
		if detail != "" {
			return truncate(detail, 512)
		}
	}
	return truncate(text, 512)
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
