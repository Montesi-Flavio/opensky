package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultDeepSeekASRBaseURL = "https://api.deepseek.com"
	DefaultDeepSeekASRTimeout = 120 * time.Second
	maxDeepSeekASRBytes       = 8 * 1024 * 1024
	maxDeepSeekASRSeconds     = 120.0
)

// DeepSeekTranscriberConfig configures the DeepSeek speech-to-text client.
// DeepSeek ASR has no model or language parameter; the language is detected
// from the audio.
type DeepSeekTranscriberConfig struct {
	BaseURL    string
	APIKey     string
	Timeout    time.Duration
	HTTPClient *http.Client
}

// DeepSeekTranscriber calls DeepSeek's /v1/tools/asr endpoint.
type DeepSeekTranscriber struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// NewDeepSeekTranscriber builds a DeepSeek speech-to-text client.
func NewDeepSeekTranscriber(cfg DeepSeekTranscriberConfig) (*DeepSeekTranscriber, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultDeepSeekASRBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("deepseek transcription: invalid base URL %q", baseURL)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultDeepSeekASRTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &DeepSeekTranscriber{
		baseURL: baseURL,
		apiKey:  strings.TrimSpace(cfg.APIKey),
		client:  client,
	}, nil
}

// Transcribe sends one recorded utterance to DeepSeek and returns its text.
// Raw PCM16 clips are wrapped in a 16-bit WAV container; WAV and Ogg Opus
// containers are validated/passed through as provided. DeepSeek accepts at
// most 8 MiB and 120 seconds per request and does not stream recognition.
func (t *DeepSeekTranscriber) Transcribe(ctx context.Context, clip AudioClip) (Transcript, error) {
	if t == nil {
		return Transcript{}, errors.New("deepseek transcription: nil client")
	}
	if strings.TrimSpace(t.apiKey) == "" {
		return Transcript{}, errors.New("deepseek transcription: API key is not configured (set ICODE_DIVE_DEEPSEEK_API_KEY)")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	data, filename, contentType, err := deepSeekAudioPayload(clip)
	if err != nil {
		return Transcript{}, err
	}
	if len(data) == 0 {
		return Transcript{}, errors.New("deepseek transcription: empty audio")
	}
	if len(data) > maxDeepSeekASRBytes {
		return Transcript{}, fmt.Errorf("deepseek transcription: audio is too large (max %d MB)", maxDeepSeekASRBytes/(1024*1024))
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename))
	header.Set("Content-Type", contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return Transcript{}, fmt.Errorf("deepseek transcription: create file part: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return Transcript{}, fmt.Errorf("deepseek transcription: write audio: %w", err)
	}
	if err := writer.Close(); err != nil {
		return Transcript{}, fmt.Errorf("deepseek transcription: close multipart: %w", err)
	}

	endpoint := deepSeekToolEndpoint(t.baseURL, "asr")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return Transcript{}, fmt.Errorf("deepseek transcription: build request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.apiKey)

	resp, err := t.client.Do(req)
	if err != nil {
		return Transcript{}, fmt.Errorf("deepseek transcription: request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Transcript{}, fmt.Errorf("deepseek transcription: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := truncateSpeechError(string(respBody), 600)
		switch resp.StatusCode {
		case http.StatusBadRequest:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP 400 (audio must be 16-bit PCM WAV or Ogg Opus, within 120 s and 8 MiB, with a file field): %s", msg)
		case http.StatusUnauthorized:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP 401 (check API key): %s", msg)
		case http.StatusPaymentRequired:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP 402 (insufficient balance): %s", msg)
		case http.StatusRequestTimeout:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP 408 (upload timed out): %s", msg)
		case http.StatusRequestEntityTooLarge:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP 413 (audio exceeds 8 MiB): %s", msg)
		case http.StatusTooManyRequests:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP 429 (too many requests in progress): %s", msg)
		case http.StatusServiceUnavailable:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP 503 (DeepSeek service is busy; retry later): %s", msg)
		case http.StatusGatewayTimeout:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP 504 (recognition timed out; retry later): %s", msg)
		default:
			return Transcript{}, fmt.Errorf("deepseek transcription: HTTP %d: %s", resp.StatusCode, msg)
		}
	}
	var decoded struct {
		RequestID  string  `json:"request_id"`
		Text       string  `json:"text"`
		DurationMS float64 `json:"duration_ms"`
	}
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Transcript{}, fmt.Errorf("deepseek transcription: decode response: %w", err)
	}
	duration := 0.0
	if decoded.DurationMS > 0 {
		duration = decoded.DurationMS / 1000
	}
	return Transcript{
		Text:            decoded.Text,
		DurationSeconds: duration,
	}, nil
}

func deepSeekAudioPayload(clip AudioClip) ([]byte, string, string, error) {
	format := strings.ToLower(strings.TrimSpace(clip.Format))
	switch format {
	case "", "pcm", "pcm16", "s16le":
		sampleRate := clip.SampleRate
		if sampleRate <= 0 {
			sampleRate = 16000
		}
		if !deepSeekWAVSampleRate(sampleRate) {
			return nil, "", "", fmt.Errorf("deepseek transcription: unsupported WAV sample rate %d (want 8000, 16000, 22050, 24000, 32000, 44100, or 48000)", sampleRate)
		}
		wav, err := encodeWAVPCM16(clip.PCM, sampleRate, clip.Channels, maxDeepSeekASRBytes, maxDeepSeekASRSeconds, "deepseek transcription")
		if err != nil {
			return nil, "", "", err
		}
		if len(wav) > maxDeepSeekASRBytes {
			return nil, "", "", fmt.Errorf("deepseek transcription: audio is too large (max %d MB)", maxDeepSeekASRBytes/(1024*1024))
		}
		return wav, "audio.wav", "audio/wav", nil
	case "wav":
		info, duration, err := inspectWAVPCM16(clip.PCM)
		if err != nil {
			return nil, "", "", fmt.Errorf("deepseek transcription: %w", err)
		}
		if !deepSeekWAVSampleRate(info.sampleRate) {
			return nil, "", "", fmt.Errorf("deepseek transcription: unsupported WAV sample rate %d", info.sampleRate)
		}
		if duration > maxDeepSeekASRSeconds {
			return nil, "", "", fmt.Errorf("deepseek transcription: audio is too long (%.1f s; max %.0f s)", duration, maxDeepSeekASRSeconds)
		}
		return clip.PCM, "audio.wav", "audio/wav", nil
	case "ogg", "opus":
		return clip.PCM, "audio.ogg", "audio/ogg", nil
	default:
		return nil, "", "", fmt.Errorf("deepseek transcription: unsupported audio format %q (use 16-bit PCM WAV or Ogg Opus)", clip.Format)
	}
}

func deepSeekWAVSampleRate(sampleRate int) bool {
	switch sampleRate {
	case 8000, 16000, 22050, 24000, 32000, 44100, 48000:
		return true
	default:
		return false
	}
}

// deepSeekToolEndpoint resolves the /v1/tools/<name> endpoint from a base URL
// that may be https://api.deepseek.com or https://api.deepseek.com/v1.
func deepSeekToolEndpoint(baseURL, tool string) string {
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	suffix := "/v1/tools/" + tool
	if strings.HasSuffix(endpoint, suffix) || strings.HasSuffix(endpoint, "/tools/"+tool) {
		return endpoint
	}
	if strings.HasSuffix(endpoint, "/v1") {
		return endpoint + "/tools/" + tool
	}
	return endpoint + suffix
}
