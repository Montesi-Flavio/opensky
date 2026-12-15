package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

const (
	maxSTTResponseBytes = 1 << 20
	maxSTTErrorBytes    = 64 << 10
)

// OpenAIConfig configures an OpenAI-compatible /audio/transcriptions client.
type OpenAIConfig struct {
	BaseURL    string
	APIKey     string
	Model      string
	Language   string
	HTTPClient *http.Client
}

// OpenAIClient transcribes audio via POST {baseURL}/audio/transcriptions.
type OpenAIClient struct {
	endpoint   string
	apiKey     string
	model      string
	language   string
	httpClient *http.Client
}

func NewOpenAIClient(cfg OpenAIConfig) (*OpenAIClient, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		return nil, errors.New("voice: STT base URL is required")
	}
	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		return nil, errors.New("voice: STT model is required")
	}
	endpoint := strings.TrimRight(baseURL, "/")
	if !strings.HasSuffix(endpoint, "/audio/transcriptions") {
		endpoint += "/audio/transcriptions"
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &OpenAIClient{
		endpoint:   endpoint,
		apiKey:     strings.TrimSpace(cfg.APIKey),
		model:      modelName,
		language:   strings.TrimSpace(cfg.Language),
		httpClient: httpClient,
	}, nil
}

func (c *OpenAIClient) Transcribe(ctx context.Context, clip AudioClip) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(clip.PCM) == 0 {
		return "", nil
	}

	sampleRate := clip.SampleRate
	if sampleRate <= 0 {
		sampleRate = SampleRate
	}
	wav := EncodeWAV(clip.PCM, sampleRate)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", fmt.Errorf("voice: build STT request: %w", err)
	}
	if _, err := part.Write(wav); err != nil {
		return "", fmt.Errorf("voice: build STT request: %w", err)
	}
	if err := writer.WriteField("model", c.model); err != nil {
		return "", fmt.Errorf("voice: build STT request: %w", err)
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return "", fmt.Errorf("voice: build STT request: %w", err)
	}
	if c.language != "" {
		if err := writer.WriteField("language", c.language); err != nil {
			return "", fmt.Errorf("voice: build STT request: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("voice: build STT request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, &body)
	if err != nil {
		return "", fmt.Errorf("voice: create STT request: %w", err)
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	httpReq.Header.Set("Accept", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("voice: STT request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := readLimitedString(io.LimitReader(resp.Body, maxSTTErrorBytes))
		detail = truncate(detail, 512)
		if detail != "" {
			return "", fmt.Errorf("voice: STT request failed with status %d: %s", resp.StatusCode, detail)
		}
		return "", fmt.Errorf("voice: STT request failed with status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSTTResponseBytes))
	if err != nil {
		return "", fmt.Errorf("voice: read STT response: %w", err)
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("voice: decode STT response: %w", err)
	}
	return strings.TrimSpace(parsed.Text), nil
}

func readLimitedString(r io.Reader) string {
	data, err := io.ReadAll(r)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
