package planner

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/qwen"
)

const (
	DefaultQwenModel           = "qwen3.8-max"
	DefaultQwenReasoningEffort = "medium"
	DefaultQwenMaxTokens       = 32768
	DefaultQwenTimeout         = 180 * time.Second
	qwenMaxTokensLimit         = 131072
	qwenMaxRequestBytes        = 48 << 20
)

// QwenConfig configures a Qwen planner backed by the workspace-scoped
// OpenAI-compatible Chat Completions endpoint.
type QwenConfig struct {
	WorkspaceID     string
	Region          string
	BaseURL         string // optional override; derived from workspace/region when empty
	Model           string
	APIKey          string
	ReasoningEffort string
	MaxTokens       int
	Timeout         time.Duration
	HTTPClient      *http.Client
}

// Qwen is a turn-based planner backed by a Qwen model such as Qwen3.8-Max.
// Thinking and assistant reasoning_content round-trip are preserved through the
// shared OpenAI-compatible request mapper.
type Qwen struct {
	client *openAIPlanner
}

// NewQwen builds a Qwen planner client.
func NewQwen(cfg QwenConfig) (*Qwen, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		derived, err := qwen.OpenAIBaseURL(cfg.WorkspaceID, cfg.Region)
		if err != nil {
			return nil, fmt.Errorf("qwen planner: %w", err)
		}
		baseURL = derived
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("qwen planner: invalid base URL %q", baseURL)
	}
	modelID := strings.TrimSpace(cfg.Model)
	if modelID == "" {
		modelID = DefaultQwenModel
	}
	effort, err := normalizeQwenEffort(cfg.ReasoningEffort)
	if err != nil {
		return nil, err
	}
	maxTokens := cfg.MaxTokens
	if maxTokens < 0 {
		return nil, errors.New("qwen planner: max tokens must not be negative")
	}
	if maxTokens == 0 {
		maxTokens = DefaultQwenMaxTokens
	}
	if maxTokens > qwenMaxTokensLimit {
		return nil, fmt.Errorf("qwen planner: max tokens must not exceed %d", qwenMaxTokensLimit)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultQwenTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	profile := openAIProfile{
		name:             "qwen planner",
		apiKeyEnvHint:    "ICODE_DIVE_QWEN_API_KEY",
		baseURL:          baseURL,
		model:            modelID,
		apiKey:           strings.TrimSpace(cfg.APIKey),
		reasoningEffort:  effort,
		maxTokens:        maxTokens,
		maxTokensField:   "max_tokens",
		imageDetail:      "high",
		requestByteLimit: qwenMaxRequestBytes,
		client:           client,
		statusHints: map[int]string{
			http.StatusBadRequest:         "HTTP 400 (check image/tool payload; with tools, prior assistant reasoning_content must be preserved)",
			http.StatusUnauthorized:       "HTTP 401 (check Qwen API key, workspace ID and region)",
			http.StatusPaymentRequired:    "HTTP 402 (insufficient balance or quota)",
			http.StatusTooManyRequests:    "HTTP 429 (rate limit or quota exceeded)",
			http.StatusServiceUnavailable: "HTTP 503 (Qwen service is busy; retry later)",
			http.StatusGatewayTimeout:     "HTTP 504 (Qwen request timed out; retry later)",
		},
	}
	if effort == "none" {
		// Qwen3.8-Omni-Flash accepts reasoning_effort "none" to disable
		// thinking; Qwen3.8-Max does not support disabling thinking and will
		// surface a provider error if configured that way.
		profile.reasoningEffort = "none"
	}
	return &Qwen{client: &openAIPlanner{profile: profile}}, nil
}

func normalizeQwenEffort(raw string) (string, error) {
	effort := strings.ToLower(strings.TrimSpace(raw))
	switch effort {
	case "":
		return DefaultQwenReasoningEffort, nil
	case "low":
		return "low", nil
	case "medium":
		return "medium", nil
	case "high", "xhigh", "max":
		return "xhigh", nil
	case "none":
		return "none", nil
	default:
		return "", fmt.Errorf("qwen planner: invalid reasoning effort %q (want low, medium, or xhigh)", raw)
	}
}

// Model returns the configured model id.
func (q *Qwen) Model() string {
	if q == nil || q.client == nil {
		return ""
	}
	return q.client.Model()
}

// Complete sends one canonical planner request to Qwen and maps the first
// choice back to the canonical response.
func (q *Qwen) Complete(ctx context.Context, req Request) (Response, error) {
	if q == nil || q.client == nil {
		return Response{}, errors.New("qwen planner: nil client")
	}
	return q.client.Complete(ctx, req)
}
