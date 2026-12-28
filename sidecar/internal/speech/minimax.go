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
	DefaultMiniMaxTranscribeBaseURL = "https://api.minimax.io/v1"
	DefaultMiniMaxTranscribeModel   = "asr-1.0"
	DefaultMiniMaxTranscribeTimeout = 120 * time.Second
	maxTranscribeBytes              = 50 * 1024 * 1024
	maxTranscribeSeconds            = 500.0
)

// MiniMaxTranscriberConfig configures the MiniMax Speech-to-Text client.
type MiniMaxTranscriberConfig struct {
	BaseURL    string
	Model      string
	APIKey     string
	Language   string
	Timeout    time.Duration
	HTTPClient *http.Client
}

// MiniMaxTranscriber calls MiniMax's /v1/speech_to_text endpoint.
type MiniMaxTranscriber struct {
	baseURL  string
	model    string
	apiKey   string
	language string
	client   *http.Client
}

// NewMiniMaxTranscriber builds a MiniMax speech-to-text client.
func NewMiniMaxTranscriber(cfg MiniMaxTranscriberConfig) (*MiniMaxTranscriber, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultMiniMaxTranscribeBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("minimax transcription: invalid base URL %q", baseURL)
	}
	modelID := strings.TrimSpace(cfg.Model)
	if modelID == "" {
		modelID = DefaultMiniMaxTranscribeModel
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultMiniMaxTranscribeTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &MiniMaxTranscriber{
		baseURL:  baseURL,
		model:    modelID,
		apiKey:   strings.TrimSpace(cfg.APIKey),
		language: strings.TrimSpace(cfg.Language),
		client:   client,
	}, nil
}

// Transcribe sends one recorded utterance to MiniMax and returns its text.
// Raw PCM16 clips are wrapped in a WAV container; container formats are sent
// through as provided.
func (t *MiniMaxTranscriber) Transcribe(ctx context.Context, clip AudioClip) (Transcript, error) {
	if t == nil {
		return Transcript{}, errors.New("minimax transcription: nil client")
	}
	if strings.TrimSpace(t.apiKey) == "" {
		return Transcript{}, errors.New("minimax transcription: API key is not configured (set ICODE_DIVE_STT_API_KEY or ICODE_DIVE_PLANNER_API_KEY)")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	data, filename, contentType, err := miniMaxAudioPayload(clip)
	if err != nil {
		return Transcript{}, err
	}
	if len(data) == 0 {
		return Transcript{}, errors.New("minimax transcription: empty audio")
	}
	if len(data) > maxTranscribeBytes {
		return Transcript{}, fmt.Errorf("minimax transcription: audio is too large (max %d MB)", maxTranscribeBytes/(1024*1024))
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("model", t.model); err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: write model: %w", err)
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename))
	header.Set("Content-Type", contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: create file part: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: write audio: %w", err)
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: write response_format: %w", err)
	}
	if err := writer.Close(); err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: close multipart: %w", err)
	}

	endpoint := strings.TrimRight(t.baseURL, "/")
	if !strings.HasSuffix(endpoint, "/speech_to_text") {
		endpoint += "/speech_to_text"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: build request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.apiKey)
	if t.language != "" {
		req.Header.Set("language", t.language)
	}

	resp, err := t.client.Do(req)
	if err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := truncateSpeechError(string(respBody), 600)
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return Transcript{}, fmt.Errorf("minimax transcription: HTTP 401 (check API key and region/base URL: global https://api.minimax.io/v1 vs China https://api.minimaxi.com/v1): %s", msg)
		case http.StatusPaymentRequired:
			return Transcript{}, fmt.Errorf("minimax transcription: HTTP 402 (insufficient balance or quota): %s", msg)
		case http.StatusRequestEntityTooLarge:
			return Transcript{}, fmt.Errorf("minimax transcription: HTTP 413 (audio exceeds 50 MB): %s", msg)
		case http.StatusBadRequest:
			return Transcript{}, fmt.Errorf("minimax transcription: HTTP 400 (check audio format/duration; max 500 s): %s", msg)
		default:
			return Transcript{}, fmt.Errorf("minimax transcription: HTTP %d: %s", resp.StatusCode, msg)
		}
	}
	var decoded struct {
		Text     string  `json:"text"`
		Duration float64 `json:"duration"`
		TraceID  string  `json:"trace_id"`
	}
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Transcript{}, fmt.Errorf("minimax transcription: decode response: %w", err)
	}
	return Transcript{
		Text:            decoded.Text,
		Language:        t.language,
		DurationSeconds: decoded.Duration,
	}, nil
}

func miniMaxAudioPayload(clip AudioClip) ([]byte, string, string, error) {
	format := strings.ToLower(strings.TrimSpace(clip.Format))
	switch format {
	case "", "pcm", "pcm16", "s16le":
		wav, err := encodeWAVPCM16(clip.PCM, clip.SampleRate, clip.Channels, maxTranscribeBytes, maxTranscribeSeconds, "minimax transcription")
		if err != nil {
			return nil, "", "", err
		}
		return wav, "audio.wav", "audio/wav", nil
	case "wav", "aiff", "flac", "m4a", "alac", "mp3", "aac", "opus", "ogg":
		ext := format
		if ext == "alac" {
			ext = "m4a"
		}
		mime := "audio/" + ext
		if ext == "m4a" {
			mime = "audio/mp4"
		}
		return clip.PCM, "audio." + ext, mime, nil
	default:
		return nil, "", "", fmt.Errorf("minimax transcription: unsupported audio format %q", clip.Format)
	}
}

func truncateSpeechError(value string, max int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}
