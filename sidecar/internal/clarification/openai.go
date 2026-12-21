package clarification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultClarifyTimeout = 3 * time.Second

// logprobsMaxTokens covers `{"needs_clarification": true` in any common
// tokenizer, with room for a code fence before it.
const logprobsMaxTokens = 16

type OpenAIConfig struct {
	BaseURL string
	Model   string
	APIKey  string
	Timeout time.Duration
	// Logprobs asks the endpoint for token log-probabilities and decides
	// from the probability of needs_clarification=true instead of the
	// generated value. Not every endpoint supports it; without them the
	// generated value is used.
	Logprobs bool
	// Threshold is the probability at or above which a decision with
	// Logprobs asks for clarification. Zero means 0.5.
	Threshold float64
}

// OpenAI asks a text model whether the proposed side-effect matches an
// unambiguous user intent. Credentials are passed in memory only.
type OpenAI struct {
	endpoint  string
	model     string
	apiKey    string
	client    *http.Client
	logprobs  bool
	threshold float64
}

func NewOpenAI(cfg OpenAIConfig) (*OpenAI, error) {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		return nil, errors.New("clarification: base URL is required")
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("clarification: invalid base URL %q", base)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("clarification: model is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultClarifyTimeout
	}
	threshold := cfg.Threshold
	if threshold == 0 {
		threshold = 0.5
	}
	if math.IsNaN(threshold) || threshold <= 0 || threshold > 1 {
		return nil, fmt.Errorf("clarification: threshold must be in (0, 1], got %v", cfg.Threshold)
	}
	endpoint := strings.TrimRight(base, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	return &OpenAI{
		endpoint:  endpoint,
		model:     model,
		apiKey:    strings.TrimSpace(cfg.APIKey),
		client:    &http.Client{Timeout: timeout},
		logprobs:  cfg.Logprobs,
		threshold: threshold,
	}, nil
}

func (a *OpenAI) Assess(ctx context.Context, in Input) (Decision, error) {
	if a == nil {
		return Decision{}, errors.New("clarification: analyzer is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	userText := strings.TrimSpace(in.UserText)
	if userText == "" {
		return Decision{}, nil
	}
	payload := map[string]any{
		"model":       a.model,
		"temperature": 0,
		"max_tokens":  160,
		"messages": []map[string]any{
			{"role": "system", "content": clarifySystemPrompt},
			{"role": "user", "content": buildClarifyPrompt(in)},
		},
	}
	if a.logprobs {
		payload["logprobs"] = true
		payload["top_logprobs"] = 5
		// The decision is the value right after the first key: stop there
		// instead of generating the question and reason, which takes most
		// of the time on a local model. The gate's caller asks the realtime
		// model to phrase its own question.
		payload["max_tokens"] = logprobsMaxTokens
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return Decision{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(data))
	if err != nil {
		return Decision{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.apiKey)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return Decision{}, fmt.Errorf("clarification request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Decision{}, fmt.Errorf("clarification read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := truncateText(string(body), 300)
		if a.apiKey != "" {
			message = strings.ReplaceAll(message, a.apiKey, "[REDACTED]")
		}
		return Decision{}, fmt.Errorf("clarification http %d: %s", resp.StatusCode, message)
	}
	text, err := extractContent(body)
	if err != nil {
		return Decision{}, err
	}
	var wire struct {
		NeedsClarification *bool  `json:"needs_clarification"`
		Question           string `json:"question"`
		Reason             string `json:"reason"`
	}
	parseErr := unmarshalObject(text, &wire)
	decision := Decision{Source: "model"}
	if a.logprobs {
		if p, ok := clarificationProbability(body); ok {
			// The output may stop mid-object (see logprobsMaxTokens); the
			// probability alone decides.
			decision.Probability = &p
			decision.NeedsClarification = p >= a.threshold
			if decision.NeedsClarification {
				decision.Reason = fmt.Sprintf("model probability %.2f", p)
			}
		}
	}
	if decision.Probability == nil {
		if parseErr != nil {
			return Decision{}, parseErr
		}
		if wire.NeedsClarification == nil {
			return Decision{}, errors.New("clarification: response missing needs_clarification")
		}
		decision.NeedsClarification = *wire.NeedsClarification
	}
	if parseErr == nil {
		decision.Question = strings.TrimSpace(wire.Question)
		if reason := strings.TrimSpace(wire.Reason); reason != "" {
			decision.Reason = reason
		}
	}
	if decision.NeedsClarification && decision.Question == "" {
		decision.Question = "Could you clarify what you want me to do?"
	}
	return decision, nil
}

const clarifySystemPrompt = `You are a pre-action ambiguity gate for a voice-first desktop agent.
Decide whether the user's latest instruction is clear enough to execute the proposed desktop action without guessing.
Return needs_clarification=true when:
- the target is ambiguous or unspecified (for example "click the button" or "move to Australia") and recent context does not resolve it;
- the action would require inventing a destination, object, or intent;
- multiple interpretations are plausible given the recent turns and active window.
Return needs_clarification=false for clear, specific commands, even when short.
Return strict JSON only: {"needs_clarification": false, "question": "", "reason": "short reason"}.
When true, question must be one concise question the assistant should ask the user.`

func buildClarifyPrompt(in Input) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Latest user transcript: %q\n", strings.TrimSpace(in.UserText))
	if len(in.RecentTurns) > 0 {
		b.WriteString("Recent turns:\n")
		start := len(in.RecentTurns) - 6
		if start < 0 {
			start = 0
		}
		for _, turn := range in.RecentTurns[start:] {
			fmt.Fprintf(&b, "- %s: %s\n", turn.Role, turn.Text)
		}
	}
	if in.Window.Title != "" {
		fmt.Fprintf(&b, "Active window: %q (%s)\n", in.Window.Title, in.Window.ProcessName)
	}
	fmt.Fprintf(&b, "Proposed action: %s %s\n", in.ToolName, strings.TrimSpace(string(in.Arguments)))
	if in.ExpectedEffect != "" {
		fmt.Fprintf(&b, "Expected effect: %s\n", in.ExpectedEffect)
	}
	return b.String()
}

func extractContent(body []byte) (string, error) {
	var payload struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("decode clarification response: %w", err)
	}
	if len(payload.Choices) == 0 {
		return "", errors.New("clarification: response has no choices")
	}
	raw := payload.Choices[0].Message.Content
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text), nil
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var b strings.Builder
		for _, part := range parts {
			b.WriteString(part.Text)
		}
		if b.Len() > 0 {
			return strings.TrimSpace(b.String()), nil
		}
	}
	return "", errors.New("clarification: response content is not text")
}

// clarificationProbability reads P(needs_clarification = true) from the
// response's token log-probabilities: at the token that holds the value after
// the "needs_clarification" key, it compares the alternatives that spell true
// and false. ok is false when the response has no usable log-probabilities.
func clarificationProbability(body []byte) (float64, bool) {
	type alternative struct {
		Token   string  `json:"token"`
		Logprob float64 `json:"logprob"`
	}
	var payload struct {
		Choices []struct {
			Logprobs *struct {
				Content []struct {
					alternative
					TopLogprobs []alternative `json:"top_logprobs"`
				} `json:"content"`
			} `json:"logprobs"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || len(payload.Choices) == 0 || payload.Choices[0].Logprobs == nil {
		return 0, false
	}
	const key = `"needs_clarification"`
	var text strings.Builder
	for _, item := range payload.Choices[0].Logprobs.Content {
		seen := text.String()
		text.WriteString(item.Token)
		at := strings.Index(seen, key)
		if at < 0 {
			continue
		}
		// The value token follows the key, the colon and any spaces.
		rest := strings.TrimSpace(seen[at+len(key):])
		if rest != ":" {
			continue
		}
		value := strings.ToLower(strings.TrimSpace(item.Token))
		if value == "" {
			continue
		}
		if !strings.HasPrefix("true", value) && !strings.HasPrefix("false", value) &&
			!strings.HasPrefix(value, "true") && !strings.HasPrefix(value, "false") {
			return 0, false
		}
		alternatives := item.TopLogprobs
		if len(alternatives) == 0 {
			alternatives = []alternative{item.alternative}
		}
		var pTrue, pFalse float64
		for _, alt := range alternatives {
			token := strings.ToLower(strings.TrimSpace(alt.Token))
			if token == "" || math.IsNaN(alt.Logprob) {
				continue
			}
			switch {
			case strings.HasPrefix("true", token) || strings.HasPrefix(token, "true"):
				pTrue += math.Exp(alt.Logprob)
			case strings.HasPrefix("false", token) || strings.HasPrefix(token, "false"):
				pFalse += math.Exp(alt.Logprob)
			}
		}
		if pTrue+pFalse == 0 {
			return 0, false
		}
		return pTrue / (pTrue + pFalse), true
	}
	return 0, false
}

func unmarshalObject(text string, out any) error {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	start := strings.IndexByte(text, '{')
	end := strings.LastIndexByte(text, '}')
	if start >= 0 && end > start {
		text = text[start : end+1]
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("clarification: parse model JSON: %w", err)
	}
	return nil
}

func truncateText(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= max {
		return text
	}
	return text[:max] + "..."
}
