package planner

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultDeepSeekBaseURL         = "https://api.deepseek.com"
	DefaultDeepSeekModel           = "deepseek-flash"
	DefaultDeepSeekReasoningEffort = "low"
	DefaultDeepSeekMaxTokens       = 16384
	DefaultDeepSeekTimeout         = 180 * time.Second
	deepSeekMaxRequestBytes        = 48 << 20
	deepSeekMaxTokensLimit         = 393216
)

// DeepSeekConfig configures the DeepSeek V4.1 Flash OpenAI-compatible planner
// client. Thinking mode is enabled by default; set DisableThinking (or
// ReasoningEffort "none") to use non-thinking mode.
type DeepSeekConfig struct {
	BaseURL         string
	Model           string
	APIKey          string
	ReasoningEffort string
	DisableThinking bool
	MaxTokens       int
	Timeout         time.Duration
	HTTPClient      *http.Client
}

// DeepSeek is a turn-based planner backed by DeepSeek's OpenAI-compatible Chat
// Completions API. DeepSeek server-side tools (web search, OCR, fetch) are
// intentionally not enabled; the harness owns all tools and policy.
type DeepSeek struct {
	client *openAIPlanner
}

// NewDeepSeek builds a DeepSeek planner client.
func NewDeepSeek(cfg DeepSeekConfig) (*DeepSeek, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultDeepSeekBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("deepseek planner: invalid base URL %q", baseURL)
	}
	modelID := strings.TrimSpace(cfg.Model)
	if modelID == "" {
		modelID = DefaultDeepSeekModel
	}
	effort, err := normalizeDeepSeekEffort(cfg.ReasoningEffort)
	if err != nil {
		return nil, err
	}
	maxTokens := cfg.MaxTokens
	if maxTokens < 0 {
		return nil, errors.New("deepseek planner: max tokens must not be negative")
	}
	if maxTokens == 0 {
		maxTokens = DefaultDeepSeekMaxTokens
	}
	if maxTokens > deepSeekMaxTokensLimit {
		return nil, fmt.Errorf("deepseek planner: max tokens must not exceed %d", deepSeekMaxTokensLimit)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultDeepSeekTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	thinking := &openAIThinking{Type: "enabled"}
	if cfg.DisableThinking || effort == "none" {
		thinking.Type = "disabled"
		effort = ""
	}
	return &DeepSeek{client: &openAIPlanner{profile: openAIProfile{
		name:             "deepseek planner",
		apiKeyEnvHint:    "ICODE_DIVE_DEEPSEEK_API_KEY",
		baseURL:          baseURL,
		model:            modelID,
		apiKey:           strings.TrimSpace(cfg.APIKey),
		reasoningEffort:  effort,
		maxTokens:        maxTokens,
		maxTokensField:   "max_tokens",
		thinking:         thinking,
		imageDetail:      "high",
		requestByteLimit: deepSeekMaxRequestBytes,
		client:           client,
		statusHints: map[int]string{
			http.StatusBadRequest:         "HTTP 400 (check request format; when tools are sent, prior assistant reasoning_content must be preserved)",
			http.StatusUnauthorized:       "HTTP 401 (check API key)",
			http.StatusPaymentRequired:    "HTTP 402 (insufficient balance)",
			http.StatusTooManyRequests:    "HTTP 429 (too many requests or quota exceeded)",
			http.StatusServiceUnavailable: "HTTP 503 (DeepSeek service is busy; retry later)",
			http.StatusGatewayTimeout:     "HTTP 504 (DeepSeek request timed out; retry later)",
		},
	}}}, nil
}

// normalizeDeepSeekEffort accepts DeepSeek's current effort values plus the
// compatibility aliases documented by DeepSeek (minimal→low, medium/xhigh→high,
// ultra→max). "none" disables thinking mode.
func normalizeDeepSeekEffort(raw string) (string, error) {
	effort := strings.ToLower(strings.TrimSpace(raw))
	switch effort {
	case "":
		return DefaultDeepSeekReasoningEffort, nil
	case "low", "minimal":
		return "low", nil
	case "high", "medium", "xhigh":
		return "high", nil
	case "max", "ultra":
		return "max", nil
	case "none":
		return "none", nil
	default:
		return "", fmt.Errorf("deepseek planner: invalid reasoning effort %q (want low, high, or max)", raw)
	}
}

// Model returns the configured model id.
func (d *DeepSeek) Model() string {
	if d == nil || d.client == nil {
		return ""
	}
	return d.client.Model()
}

// Complete sends one canonical planner request to DeepSeek and maps the first
// choice back to the canonical response. Assistant reasoning_content is sent
// back on later tool-calling turns as required by DeepSeek's thinking mode.
func (d *DeepSeek) Complete(ctx context.Context, req Request) (Response, error) {
	if d == nil || d.client == nil {
		return Response{}, errors.New("deepseek planner: nil client")
	}
	return d.client.Complete(ctx, req)
}
