package planner

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/session"
)

const (
	DefaultClaudeBaseURL   = "https://api.anthropic.com"
	DefaultClaudeModel     = "claude-opus-5-6"
	DefaultClaudeEffort    = "medium"
	DefaultClaudeMaxTokens = 64000
	DefaultClaudeTimeout   = 300 * time.Second
	claudeMaxTokensLimit   = 128000
)

// ClaudeConfig configures a Claude planner backed by the Anthropic Messages
// API. The adapter is implemented against the official Anthropic Go SDK and is
// covered by mock HTTP tests; live Claude verification requires a separate
// API key and is opt-in.
type ClaudeConfig struct {
	BaseURL    string
	Model      string
	APIKey     string
	Effort     string
	MaxTokens  int
	Timeout    time.Duration
	HTTPClient *http.Client
	// MaxRetries overrides the SDK's default retry count when non-nil.
	MaxRetries *int
}

// Claude is a turn-based planner backed by Anthropic's Messages API.
type Claude struct {
	model     string
	effort    anthropic.BetaOutputConfigEffort
	maxTokens int
	client    *anthropic.Client
}

type claudeProviderState struct {
	Message anthropic.BetaMessageParam
	Model   string
}

// NewClaude builds a Claude planner client. An empty API key still constructs
// the value, but Complete returns a configuration error without creating an
// SDK client (so ambient Anthropic credentials are never picked up).
func NewClaude(cfg ClaudeConfig) (*Claude, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultClaudeBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("claude planner: invalid base URL %q", baseURL)
	}
	modelID := strings.TrimSpace(cfg.Model)
	if modelID == "" {
		modelID = DefaultClaudeModel
	}
	if strings.ContainsAny(modelID, " \t\r\n") {
		return nil, fmt.Errorf("claude planner: invalid model id %q", modelID)
	}
	effort, err := normalizeClaudeEffort(cfg.Effort)
	if err != nil {
		return nil, err
	}
	maxTokens := cfg.MaxTokens
	if maxTokens < 0 {
		return nil, errors.New("claude planner: max tokens must not be negative")
	}
	if maxTokens == 0 {
		maxTokens = DefaultClaudeMaxTokens
	}
	if maxTokens > claudeMaxTokensLimit {
		return nil, fmt.Errorf("claude planner: max tokens must not exceed %d", claudeMaxTokensLimit)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultClaudeTimeout
	}
	planner := &Claude{
		model:     modelID,
		effort:    effort,
		maxTokens: maxTokens,
	}
	apiKey := strings.TrimSpace(cfg.APIKey)
	if apiKey == "" {
		return planner, nil
	}
	opts := []option.RequestOption{
		option.WithAPIKey(apiKey),
		option.WithBaseURL(baseURL),
		option.WithRequestTimeout(timeout),
	}
	if cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(cfg.HTTPClient))
	}
	if cfg.MaxRetries != nil {
		opts = append(opts, option.WithMaxRetries(*cfg.MaxRetries))
	}
	client := anthropic.NewClient(opts...)
	planner.client = &client
	return planner, nil
}

func normalizeClaudeEffort(raw string) (anthropic.BetaOutputConfigEffort, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "medium":
		return anthropic.BetaOutputConfigEffortMedium, nil
	case "low":
		return anthropic.BetaOutputConfigEffortLow, nil
	case "high":
		return anthropic.BetaOutputConfigEffortHigh, nil
	case "xhigh":
		return anthropic.BetaOutputConfigEffortXhigh, nil
	case "max":
		return anthropic.BetaOutputConfigEffortMax, nil
	default:
		return "", fmt.Errorf("claude planner: invalid effort %q (want low, medium, high, xhigh, or max)", raw)
	}
}

// Model returns the configured model id.
func (c *Claude) Model() string {
	if c == nil {
		return ""
	}
	return c.model
}

// Complete sends one canonical planner request to Claude and maps the
// accumulated streaming response back to the canonical response. The full
// Anthropic assistant message (including thinking and fallback blocks) is kept
// in Response.ProviderState so subsequent tool-loop turns can replay it
// verbatim.
func (c *Claude) Complete(ctx context.Context, req Request) (Response, error) {
	if c == nil || c.client == nil {
		return Response{}, errors.New("claude planner: API key is not configured (set ICODE_DIVE_CLAUDE_API_KEY)")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	params, err := c.buildParams(req)
	if err != nil {
		return Response{}, err
	}
	stream := c.client.Beta.Messages.NewStreaming(ctx, params)
	defer func() { _ = stream.Close() }()
	var msg anthropic.BetaMessage
	for stream.Next() {
		if err := msg.Accumulate(stream.Current()); err != nil {
			return Response{}, fmt.Errorf("claude planner: accumulate stream: %w", err)
		}
	}
	if err := stream.Err(); err != nil {
		return Response{}, claudePlannerError(err)
	}
	return claudeResponse(&msg)
}

func (c *Claude) buildParams(req Request) (anthropic.BetaMessageNewParams, error) {
	system, err := claudeSystem(req.Instructions, req.Messages)
	if err != nil {
		return anthropic.BetaMessageNewParams{}, err
	}
	messages, err := claudeMessages(req.Messages)
	if err != nil {
		return anthropic.BetaMessageNewParams{}, err
	}
	if len(messages) == 0 {
		return anthropic.BetaMessageNewParams{}, errors.New("claude planner: request has no messages")
	}
	tools, err := claudeTools(req.Tools)
	if err != nil {
		return anthropic.BetaMessageNewParams{}, err
	}
	adaptive := anthropic.BetaThinkingConfigAdaptiveParam{
		Display: anthropic.BetaThinkingConfigAdaptiveDisplaySummarized,
	}
	params := anthropic.BetaMessageNewParams{
		Model:        anthropic.Model(c.model),
		MaxTokens:    int64(c.maxTokens),
		Messages:     messages,
		Thinking:     anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &adaptive},
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: c.effort},
		// Preserve the Anthropic recommendation to retry policy refusals on a
		// server-selected fallback model within the same provider.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	if system != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: system}}
	}
	if len(tools) > 0 {
		params.Tools = tools
	}
	return params, nil
}

func claudeSystem(instructions string, messages []Message) (string, error) {
	parts := make([]string, 0, 2)
	if text := strings.TrimSpace(instructions); text != "" {
		parts = append(parts, text)
	}
	for _, msg := range messages {
		if msg.Role != RoleSystem {
			continue
		}
		if text := strings.TrimSpace(msg.Text); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

func claudeMessages(messages []Message) ([]anthropic.BetaMessageParam, error) {
	var out []anthropic.BetaMessageParam
	var expectedTools []string
	flushExpected := func() {
		if len(expectedTools) == 0 {
			return
		}
		blocks := make([]anthropic.BetaContentBlockParamUnion, 0, len(expectedTools))
		for _, id := range expectedTools {
			blocks = append(blocks, claudeSyntheticToolResult(id))
		}
		out = append(out, anthropic.NewBetaUserMessage(blocks...))
		expectedTools = nil
	}

	for i := 0; i < len(messages); i++ {
		msg := messages[i]
		switch msg.Role {
		case RoleSystem:
			continue
		case RoleAssistant:
			flushExpected()
			if state, ok := claudeStateFromMessage(msg); ok {
				if state.Message.OfAssistant == nil {
					return nil, errors.New("claude planner: invalid provider assistant state")
				}
				if len(state.Message.OfAssistant.Content) > 0 {
					out = append(out, state.Message)
				}
			} else {
				blocks, err := claudeAssistantBlocks(msg)
				if err != nil {
					return nil, err
				}
				if len(blocks) > 0 {
					out = append(out, anthropic.BetaMessageParam{
						OfAssistant: &anthropic.BetaAssistantMessageParam{Content: blocks},
					})
				}
			}
			expectedTools = claudeToolCallIDs(msg.ToolCalls)
		case RoleUser:
			flushExpected()
			blocks, err := claudeUserBlocks(msg)
			if err != nil {
				return nil, err
			}
			if len(blocks) > 0 {
				out = append(out, anthropic.NewBetaUserMessage(blocks...))
			}
		case RoleTool:
			blocks := make([]anthropic.BetaContentBlockParamUnion, 0, 2)
			answered := make(map[string]bool)
			for i < len(messages) && messages[i].Role == RoleTool {
				toolMsg := messages[i]
				block, err := claudeToolResultBlock(toolMsg)
				if err != nil {
					return nil, err
				}
				blocks = append(blocks, block)
				if id := strings.TrimSpace(toolMsg.ToolCallID); id != "" {
					answered[id] = true
				}
				i++
			}
			for _, id := range expectedTools {
				if !answered[id] {
					blocks = append(blocks, claudeSyntheticToolResult(id))
				}
			}
			expectedTools = nil
			if len(blocks) > 0 {
				out = append(out, anthropic.NewBetaUserMessage(blocks...))
			}
			i-- // the outer loop advances past the last consumed tool message
		default:
			return nil, fmt.Errorf("claude planner: unsupported message role %q", msg.Role)
		}
	}
	flushExpected()
	return out, nil
}

func claudeStateFromMessage(msg Message) (claudeProviderState, bool) {
	switch state := msg.ProviderState.(type) {
	case claudeProviderState:
		return state, true
	case *claudeProviderState:
		if state != nil {
			return *state, true
		}
	}
	return claudeProviderState{}, false
}

func claudeToolCallIDs(calls []model.ToolCall) []string {
	var ids []string
	for _, call := range calls {
		if id := strings.TrimSpace(call.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func claudeUserBlocks(msg Message) ([]anthropic.BetaContentBlockParamUnion, error) {
	blocks := make([]anthropic.BetaContentBlockParamUnion, 0, len(msg.Images)+1)
	if msg.Text != "" {
		blocks = append(blocks, anthropic.NewBetaTextBlock(msg.Text))
	}
	for _, image := range msg.Images {
		block, ok, err := claudeImageBlock(image)
		if err != nil {
			return nil, err
		}
		if ok {
			blocks = append(blocks, block)
		}
	}
	return blocks, nil
}

func claudeAssistantBlocks(msg Message) ([]anthropic.BetaContentBlockParamUnion, error) {
	blocks := make([]anthropic.BetaContentBlockParamUnion, 0, len(msg.ToolCalls)+1)
	if msg.Text != "" {
		blocks = append(blocks, anthropic.NewBetaTextBlock(msg.Text))
	}
	for _, call := range msg.ToolCalls {
		input, err := claudeToolInput(call.Input)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, anthropic.NewBetaToolUseBlock(call.ID, input, call.Name))
	}
	return blocks, nil
}

func claudeToolInput(raw json.RawMessage) (any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return map[string]any{}, nil
	}
	var input any
	if err := json.Unmarshal([]byte(trimmed), &input); err != nil {
		return nil, fmt.Errorf("claude planner: invalid tool call input: %w", err)
	}
	if input == nil {
		input = map[string]any{}
	}
	return input, nil
}

func claudeToolResultBlock(msg Message) (anthropic.BetaContentBlockParamUnion, error) {
	content := make([]anthropic.BetaToolResultBlockParamContentUnion, 0, len(msg.Images)+1)
	if msg.Text != "" || len(msg.Images) == 0 {
		content = append(content, anthropic.BetaToolResultBlockParamContentUnion{
			OfText: &anthropic.BetaTextBlockParam{Text: msg.Text},
		})
	}
	for _, image := range msg.Images {
		param, ok, err := claudeImageParam(image)
		if err != nil {
			return anthropic.BetaContentBlockParamUnion{}, err
		}
		if ok {
			content = append(content, anthropic.BetaToolResultBlockParamContentUnion{OfImage: &param})
		}
	}
	block := anthropic.BetaToolResultBlockParam{
		ToolUseID: msg.ToolCallID,
		Content:   content,
	}
	if msg.IsError {
		block.IsError = anthropic.Bool(true)
	}
	return anthropic.BetaContentBlockParamUnion{OfToolResult: &block}, nil
}

func claudeSyntheticToolResult(toolUseID string) anthropic.BetaContentBlockParamUnion {
	block := anthropic.BetaToolResultBlockParam{
		ToolUseID: toolUseID,
		IsError:   anthropic.Bool(true),
		Content: []anthropic.BetaToolResultBlockParamContentUnion{{
			OfText: &anthropic.BetaTextBlockParam{Text: "tool call was not executed (interrupted or session ended)"},
		}},
	}
	return anthropic.BetaContentBlockParamUnion{OfToolResult: &block}
}

func claudeImageBlock(image Image) (anthropic.BetaContentBlockParamUnion, bool, error) {
	param, ok, err := claudeImageParam(image)
	if err != nil || !ok {
		return anthropic.BetaContentBlockParamUnion{}, ok, err
	}
	return anthropic.BetaContentBlockParamUnion{OfImage: &param}, true, nil
}

func claudeImageParam(image Image) (anthropic.BetaImageBlockParam, bool, error) {
	if len(image.Data) == 0 {
		return anthropic.BetaImageBlockParam{}, false, nil
	}
	mediaType, err := claudeImageMediaType(image.MIME)
	if err != nil {
		return anthropic.BetaImageBlockParam{}, false, err
	}
	var param anthropic.BetaImageBlockParam
	param.Source.OfBase64 = &anthropic.BetaBase64ImageSourceParam{
		Data:      base64.StdEncoding.EncodeToString(image.Data),
		MediaType: mediaType,
	}
	return param, true, nil
}

func claudeImageMediaType(raw string) (anthropic.BetaBase64ImageSourceMediaType, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "image/jpeg", "image/jpg":
		return anthropic.BetaBase64ImageSourceMediaTypeImageJPEG, nil
	case "image/png":
		return anthropic.BetaBase64ImageSourceMediaTypeImagePNG, nil
	case "image/gif":
		return anthropic.BetaBase64ImageSourceMediaTypeImageGIF, nil
	case "image/webp":
		return anthropic.BetaBase64ImageSourceMediaTypeImageWebP, nil
	default:
		return "", fmt.Errorf("claude planner: unsupported image MIME type %q", raw)
	}
}

func claudeTools(defs []model.ToolDefinition) ([]anthropic.BetaToolUnionParam, error) {
	out := make([]anthropic.BetaToolUnionParam, 0, len(defs))
	for _, def := range defs {
		name := strings.TrimSpace(def.Name)
		if name == "" {
			continue
		}
		schema, err := claudeToolSchema(def.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("claude planner: tool %q: %w", name, err)
		}
		param := anthropic.BetaToolParam{Name: name, InputSchema: schema}
		if desc := strings.TrimSpace(def.Description); desc != "" {
			param.Description = anthropic.String(desc)
		}
		out = append(out, anthropic.BetaToolUnionParam{OfTool: &param})
	}
	return out, nil
}

func claudeToolSchema(raw map[string]any) (anthropic.BetaToolInputSchemaParam, error) {
	var schema anthropic.BetaToolInputSchemaParam
	if len(raw) == 0 {
		return schema, nil
	}
	if typ, ok := raw["type"].(string); ok && typ != "" && typ != "object" {
		return schema, fmt.Errorf("input schema type %q must be object", typ)
	}
	if props, ok := raw["properties"]; ok {
		schema.Properties = props
	}
	switch required := raw["required"].(type) {
	case []string:
		schema.Required = required
	case []any:
		schema.Required = make([]string, 0, len(required))
		for _, item := range required {
			if name, ok := item.(string); ok {
				schema.Required = append(schema.Required, name)
			}
		}
	}
	for key, value := range raw {
		switch key {
		case "type", "properties", "required":
			continue
		}
		if schema.ExtraFields == nil {
			schema.ExtraFields = make(map[string]any)
		}
		schema.ExtraFields[key] = value
	}
	return schema, nil
}

func claudeResponse(msg *anthropic.BetaMessage) (Response, error) {
	if msg == nil {
		return Response{}, errors.New("claude planner: empty response")
	}
	switch msg.StopReason {
	case anthropic.BetaStopReasonRefusal:
		category := strings.TrimSpace(string(msg.StopDetails.Category))
		if category == "" {
			category = "unspecified"
		}
		return Response{}, fmt.Errorf("claude planner: request refused (category=%s)", category)
	case anthropic.BetaStopReasonSchemaEnforcementFailed:
		return Response{}, errors.New("claude planner: schema enforcement failed")
	case anthropic.BetaStopReasonMaxTokens:
		return Response{}, fmt.Errorf("claude planner: response hit max_tokens (%d); increase max tokens", msg.Usage.OutputTokens)
	case anthropic.BetaStopReasonServerTimeout:
		return Response{}, errors.New("claude planner: server timeout")
	case anthropic.BetaStopReasonModelContextWindowExceeded:
		return Response{}, errors.New("claude planner: model context window exceeded")
	case anthropic.BetaStopReasonPauseTurn:
		return Response{}, errors.New("claude planner: unexpected pause_turn without server tools")
	case anthropic.BetaStopReasonToolUse, anthropic.BetaStopReasonEndTurn, anthropic.BetaStopReasonStopSequence:
	default:
		if msg.StopReason != "" {
			return Response{}, fmt.Errorf("claude planner: unexpected stop reason %q", msg.StopReason)
		}
	}
	if len(msg.IncompleteContent) > 0 {
		return Response{}, errors.New("claude planner: response was truncated before completing a content block")
	}

	lastFallback := -1
	for i, block := range msg.Content {
		if block.Type == "fallback" {
			lastFallback = i
		}
	}
	active := msg.Content
	if lastFallback >= 0 {
		active = msg.Content[lastFallback+1:]
	}

	var text strings.Builder
	var reasoning []string
	hasToolUse := false
	for _, block := range active {
		switch b := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			text.WriteString(b.Text)
		case anthropic.BetaThinkingBlock:
			if s := strings.TrimSpace(b.Thinking); s != "" {
				reasoning = append(reasoning, s)
			}
		case anthropic.BetaToolUseBlock:
			hasToolUse = true
		}
	}
	if msg.StopReason == anthropic.BetaStopReasonToolUse && !hasToolUse {
		return Response{}, errors.New("claude planner: stop_reason tool_use but no tool calls were returned")
	}

	var calls []model.ToolCall
	if msg.StopReason == anthropic.BetaStopReasonToolUse {
		for _, block := range active {
			b, ok := block.AsAny().(anthropic.BetaToolUseBlock)
			if !ok {
				continue
			}
			raw := strings.TrimSpace(b.JSON.Input.Raw())
			if raw == "" || raw == "null" {
				data, err := json.Marshal(b.Input)
				if err != nil {
					return Response{}, fmt.Errorf("claude planner: encode tool input: %w", err)
				}
				raw = string(data)
			}
			if raw == "" || raw == "null" {
				raw = "{}"
			}
			calls = append(calls, model.ToolCall{
				ID:    b.ID,
				Name:  b.Name,
				Input: json.RawMessage(raw),
			})
		}
	}

	state := claudeProviderStateFor(msg, lastFallback)
	return Response{
		Text:          text.String(),
		Reasoning:     strings.Join(reasoning, "\n\n"),
		ToolCalls:     calls,
		StopReason:    string(msg.StopReason),
		Usage:         session.Usage{InputTokens: int(msg.Usage.InputTokens), OutputTokens: int(msg.Usage.OutputTokens)},
		ProviderState: state,
	}, nil
}

func claudeProviderStateFor(msg *anthropic.BetaMessage, lastFallback int) claudeProviderState {
	full := msg.ToParam()
	state := claudeProviderState{Message: full, Model: string(msg.Model)}
	if lastFallback < 0 || full.OfAssistant == nil || len(full.OfAssistant.Content) != len(msg.Content) {
		return state
	}
	content := make([]anthropic.BetaContentBlockParamUnion, 0, len(msg.Content))
	for i, block := range msg.Content {
		if i < lastFallback && claudeDropBeforeFallback(block.Type) {
			continue
		}
		content = append(content, full.OfAssistant.Content[i])
	}
	full.OfAssistant = &anthropic.BetaAssistantMessageParam{
		Role:    full.OfAssistant.Role,
		Content: content,
	}
	state.Message = full
	return state
}

func claudeDropBeforeFallback(blockType string) bool {
	switch blockType {
	case "thinking", "redacted_thinking", "tool_use", "server_tool_use", "mcp_tool_use":
		return true
	default:
		return false
	}
}

func claudePlannerError(err error) error {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		body := truncateForError(apiErr.Message, 600)
		if body == "" {
			body = truncateForError(apiErr.RawJSON(), 600)
		}
		switch apiErr.StatusCode {
		case http.StatusBadRequest:
			return fmt.Errorf("claude planner: HTTP 400 (check request format, tool schemas, thinking config, or preserved thinking history): %s", body)
		case http.StatusUnauthorized:
			return fmt.Errorf("claude planner: HTTP 401 (check Anthropic API key): %s", body)
		case http.StatusForbidden:
			return fmt.Errorf("claude planner: HTTP 403 (API key or organization permission denied): %s", body)
		case http.StatusNotFound:
			return fmt.Errorf("claude planner: HTTP 404 (model id not found or unavailable): %s", body)
		case http.StatusRequestEntityTooLarge:
			return fmt.Errorf("claude planner: HTTP 413 (request too large): %s", body)
		case http.StatusTooManyRequests:
			return fmt.Errorf("claude planner: HTTP 429 (rate limit or quota exceeded): %s", body)
		case http.StatusInternalServerError:
			return fmt.Errorf("claude planner: HTTP 500 (Anthropic service error): %s", body)
		case http.StatusServiceUnavailable:
			return fmt.Errorf("claude planner: HTTP 503 (Anthropic service unavailable; retry later): %s", body)
		case 529:
			return fmt.Errorf("claude planner: HTTP 529 (Anthropic overloaded; retry later): %s", body)
		default:
			return fmt.Errorf("claude planner: HTTP %d: %s", apiErr.StatusCode, body)
		}
	}
	return fmt.Errorf("claude planner: request failed: %w", err)
}
