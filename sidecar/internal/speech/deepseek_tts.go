package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const (
	DefaultDeepSeekTTSBaseURL    = "https://api.deepseek.com"
	DefaultDeepSeekTTSVoice      = "stella"
	DefaultDeepSeekTTSSampleRate = 24000
	DefaultDeepSeekTTSTimeout    = 120 * time.Second
	maxDeepSeekTTSTextBilled     = 10000
	maxDeepSeekTTSRequestBytes   = 64 * 1024
	maxDeepSeekTTSAudioBytes     = 90 * 1024 * 1024
)

// DeepSeekSynthesizerConfig configures the DeepSeek full-text TTS client.
type DeepSeekSynthesizerConfig struct {
	BaseURL    string
	VoiceID    string
	APIKey     string
	Timeout    time.Duration
	HTTPClient *http.Client
}

// DeepSeekSynthesizer calls DeepSeek's synchronous /v1/tools/tts endpoint and
// returns raw 24 kHz 16-bit mono PCM.
type DeepSeekSynthesizer struct {
	baseURL string
	voiceID string
	apiKey  string
	client  *http.Client
}

// NewDeepSeekSynthesizer builds a DeepSeek text-to-speech client.
func NewDeepSeekSynthesizer(cfg DeepSeekSynthesizerConfig) (*DeepSeekSynthesizer, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultDeepSeekTTSBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("deepseek tts: invalid base URL %q", baseURL)
	}
	voiceID := strings.TrimSpace(cfg.VoiceID)
	if voiceID == "" {
		voiceID = DefaultDeepSeekTTSVoice
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultDeepSeekTTSTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &DeepSeekSynthesizer{
		baseURL: baseURL,
		voiceID: voiceID,
		apiKey:  strings.TrimSpace(cfg.APIKey),
		client:  client,
	}, nil
}

type deepSeekTTSRequest struct {
	Text           string `json:"text"`
	VoiceID        string `json:"voice_id"`
	Format         string `json:"format"`
	FilterMarkdown bool   `json:"filter_markdown"`
}

// Synthesize converts text to mono PCM16 audio at 24 kHz.
func (t *DeepSeekSynthesizer) Synthesize(ctx context.Context, text string) (Audio, error) {
	if t == nil {
		return Audio{}, errors.New("deepseek tts: nil client")
	}
	if strings.TrimSpace(t.apiKey) == "" {
		return Audio{}, errors.New("deepseek tts: API key is not configured (set ICODE_DIVE_DEEPSEEK_API_KEY)")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Audio{}, errors.New("deepseek tts: empty text")
	}
	if billed := deepSeekTTSCountedChars(text); billed > maxDeepSeekTTSTextBilled {
		return Audio{}, fmt.Errorf("deepseek tts: text exceeds %d billed characters (Chinese characters count as 2; got %d)", maxDeepSeekTTSTextBilled, billed)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	body, err := json.Marshal(deepSeekTTSRequest{
		Text:           text,
		VoiceID:        t.voiceID,
		Format:         "pcm",
		FilterMarkdown: true,
	})
	if err != nil {
		return Audio{}, fmt.Errorf("deepseek tts: encode request: %w", err)
	}
	if len(body) > maxDeepSeekTTSRequestBytes {
		return Audio{}, fmt.Errorf("deepseek tts: request body exceeds %d KiB", maxDeepSeekTTSRequestBytes/1024)
	}
	endpoint := deepSeekToolEndpoint(t.baseURL, "tts")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Audio{}, fmt.Errorf("deepseek tts: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "audio/pcm")
	req.Header.Set("Authorization", "Bearer "+t.apiKey)

	resp, err := t.client.Do(req)
	if err != nil {
		return Audio{}, fmt.Errorf("deepseek tts: request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxDeepSeekTTSAudioBytes+1))
	if err != nil {
		return Audio{}, fmt.Errorf("deepseek tts: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := truncateSpeechError(string(respBody), 600)
		switch resp.StatusCode {
		case http.StatusBadRequest:
			return Audio{}, fmt.Errorf("deepseek tts: HTTP 400 (no readable text, invalid request, or content review failed): %s", msg)
		case http.StatusUnauthorized:
			return Audio{}, fmt.Errorf("deepseek tts: HTTP 401 (check API key): %s", msg)
		case http.StatusPaymentRequired:
			return Audio{}, fmt.Errorf("deepseek tts: HTTP 402 (insufficient balance): %s", msg)
		case http.StatusRequestEntityTooLarge:
			return Audio{}, fmt.Errorf("deepseek tts: HTTP 413 (request body exceeds 64 KiB): %s", msg)
		case http.StatusTooManyRequests:
			return Audio{}, fmt.Errorf("deepseek tts: HTTP 429 (too many requests in progress): %s", msg)
		case http.StatusServiceUnavailable:
			return Audio{}, fmt.Errorf("deepseek tts: HTTP 503 (DeepSeek service is busy; retry later): %s", msg)
		case http.StatusGatewayTimeout:
			return Audio{}, fmt.Errorf("deepseek tts: HTTP 504 (synthesis timed out; retry later): %s", msg)
		default:
			return Audio{}, fmt.Errorf("deepseek tts: HTTP %d: %s", resp.StatusCode, msg)
		}
	}
	if len(respBody) > maxDeepSeekTTSAudioBytes {
		return Audio{}, fmt.Errorf("deepseek tts: response audio exceeds %d MB", maxDeepSeekTTSAudioBytes/(1024*1024))
	}
	if resp.ContentLength >= 0 && int64(len(respBody)) != resp.ContentLength {
		return Audio{}, fmt.Errorf("deepseek tts: response audio was truncated (got %d of %d bytes)", len(respBody), resp.ContentLength)
	}
	if len(respBody) == 0 {
		return Audio{}, errors.New("deepseek tts: response has no audio")
	}
	if len(respBody)%2 != 0 {
		return Audio{}, errors.New("deepseek tts: response audio is truncated (odd PCM16 byte count)")
	}
	return Audio{PCM: respBody, SampleRate: DefaultDeepSeekTTSSampleRate, Channels: 1}, nil
}

// deepSeekTTSCountedChars mirrors DeepSeek's billing counter: Chinese
// characters count as 2, every other character counts as 1.
func deepSeekTTSCountedChars(text string) int {
	total := 0
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			total += 2
		} else {
			total++
		}
	}
	return total
}
