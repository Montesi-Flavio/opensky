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
	client *openAIPlanner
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
	return &MiniMax{client: &openAIPlanner{profile: openAIProfile{
		name:            "minimax planner",
		apiKeyEnvHint:   "ICODE_DIVE_PLANNER_API_KEY",
		baseURL:         baseURL,
		model:           modelID,
		apiKey:          strings.TrimSpace(cfg.APIKey),
		reasoningEffort: effort,
		maxTokens:       maxTokens,
		maxTokensField:  "max_completion_tokens",
		imageDetail:     "default",
		client:          client,
		statusHints: map[int]string{
			http.StatusUnauthorized:    "HTTP 401 (check API key and region/base URL: global https://api.minimax.io/v1 vs China https://api.minimaxi.com/v1)",
			http.StatusPaymentRequired: "HTTP 402 (insufficient balance or quota; top up or use a funded key)",
		},
	}}}, nil
}

// Model returns the configured model id.
func (m *MiniMax) Model() string {
	if m == nil || m.client == nil {
		return ""
	}
	return m.client.Model()
}

// Complete sends one canonical planner request to MiniMax and maps the first
// choice back to the canonical response.
func (m *MiniMax) Complete(ctx context.Context, req Request) (Response, error) {
	if m == nil || m.client == nil {
		return Response{}, errors.New("minimax planner: nil client")
	}
	return m.client.Complete(ctx, req)
}
