package speech

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/qwen"
)

const (
	DefaultQwenASRModel   = "qwen-audio-3.1-asr-flash"
	DefaultQwenASRTimeout = 120 * time.Second
	maxQwenASRBytes       = 10 * 1024 * 1024
	maxQwenASRSeconds     = 300.0
	qwenASREndpoint       = "/services/aigc/multimodal-generation/generation"
)

// QwenTranscriberConfig configures the Qwen workspace-scoped ASR client.
type QwenTranscriberConfig struct {
	WorkspaceID string
	Region      string
	BaseURL     string // optional override; derived from workspace/region when empty
	Model       string
	APIKey      string
	Timeout     time.Duration
	HTTPClient  *http.Client
}

// QwenTranscriber calls Qwen's synchronous DashScope ASR endpoint.
type QwenTranscriber struct {
	baseURL string
	model   string
	apiKey  string
	client  *http.Client
}

// NewQwenTranscriber builds a Qwen speech-to-text client.
func NewQwenTranscriber(cfg QwenTranscriberConfig) (*QwenTranscriber, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		derived, err := qwen.APIBaseURL(cfg.WorkspaceID, cfg.Region)
		if err != nil {
			return nil, fmt.Errorf("qwen transcription: %w", err)
		}
		baseURL = derived
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("qwen transcription: invalid base URL %q", baseURL)
	}
	modelID := strings.TrimSpace(cfg.Model)
	if modelID == "" {
		modelID = DefaultQwenASRModel
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultQwenASRTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &QwenTranscriber{
		baseURL: baseURL,
		model:   modelID,
		apiKey:  strings.TrimSpace(cfg.APIKey),
		client:  client,
	}, nil
}

type qwenASRRequest struct {
	Model string `json:"model"`
	Input struct {
		Messages []qwenASRMessage `json:"messages"`
	} `json:"input"`
	Parameters struct {
		Format     string `json:"format"`
		SampleRate string `json:"sample_rate"`
	} `json:"parameters"`
}

type qwenASRMessage struct {
	Role    string           `json:"role"`
	Content []qwenASRContent `json:"content"`
}

type qwenASRContent struct {
	Type       string `json:"type"`
	InputAudio struct {
		Data string `json:"data"`
	} `json:"input_audio"`
}

type qwenASRAudio struct {
	wav        []byte
	sampleRate int
	duration   float64
}

func qwenASRAudioPayload(clip AudioClip) (qwenASRAudio, error) {
	format := strings.ToLower(strings.TrimSpace(clip.Format))
	switch format {
	case "", "pcm", "pcm16", "s16le":
		sampleRate := clip.SampleRate
		if sampleRate <= 0 {
			sampleRate = 16000
		}
		wav, err := encodeWAVPCM16(clip.PCM, sampleRate, clip.Channels, maxQwenASRBytes, maxQwenASRSeconds, "qwen transcription")
		if err != nil {
			return qwenASRAudio{}, err
		}
		info, duration, err := inspectWAVPCM16(wav)
		if err != nil {
			return qwenASRAudio{}, fmt.Errorf("qwen transcription: %w", err)
		}
		return qwenASRAudio{wav: wav, sampleRate: info.sampleRate, duration: duration}, nil
	case "wav":
		info, duration, err := inspectWAVPCM16(clip.PCM)
		if err != nil {
			return qwenASRAudio{}, fmt.Errorf("qwen transcription: %w", err)
		}
		if duration > maxQwenASRSeconds {
			return qwenASRAudio{}, fmt.Errorf("qwen transcription: audio is too long (%.1f s; max %.0f s)", duration, maxQwenASRSeconds)
		}
		return qwenASRAudio{wav: clip.PCM, sampleRate: info.sampleRate, duration: duration}, nil
	default:
		return qwenASRAudio{}, fmt.Errorf("qwen transcription: unsupported audio format %q (use 16-bit PCM WAV)", clip.Format)
	}
}

// Transcribe sends one recorded utterance to Qwen ASR and returns its text.
func (t *QwenTranscriber) Transcribe(ctx context.Context, clip AudioClip) (Transcript, error) {
	if t == nil {
		return Transcript{}, errors.New("qwen transcription: nil client")
	}
	if strings.TrimSpace(t.apiKey) == "" {
		return Transcript{}, errors.New("qwen transcription: API key is not configured (set ICODE_DIVE_QWEN_API_KEY)")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload, err := qwenASRAudioPayload(clip)
	if err != nil {
		return Transcript{}, err
	}
	if len(payload.wav) == 0 {
		return Transcript{}, errors.New("qwen transcription: empty audio")
	}
	if len(payload.wav) > maxQwenASRBytes {
		return Transcript{}, fmt.Errorf("qwen transcription: audio is too large (max %d MB)", maxQwenASRBytes/(1024*1024))
	}
	dataURL := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(payload.wav)
	if len(dataURL) > maxQwenASRBytes {
		return Transcript{}, fmt.Errorf("qwen transcription: base64 audio exceeds %d MB", maxQwenASRBytes/(1024*1024))
	}

	var reqBody qwenASRRequest
	reqBody.Model = t.model
	reqBody.Input.Messages = []qwenASRMessage{{
		Role:    "user",
		Content: []qwenASRContent{{Type: "input_audio"}},
	}}
	reqBody.Input.Messages[0].Content[0].InputAudio.Data = dataURL
	reqBody.Parameters.Format = "wav"
	reqBody.Parameters.SampleRate = strconv.Itoa(payload.sampleRate)
	body, err := json.Marshal(reqBody)
	if err != nil {
		return Transcript{}, fmt.Errorf("qwen transcription: encode request: %w", err)
	}
	endpoint := qwen.APIEndpoint(t.baseURL, qwenASREndpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Transcript{}, fmt.Errorf("qwen transcription: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.apiKey)
	req.Header.Set("X-DashScope-SSE", "disable")

	resp, err := t.client.Do(req)
	if err != nil {
		return Transcript{}, fmt.Errorf("qwen transcription: request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Transcript{}, fmt.Errorf("qwen transcription: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := truncateSpeechError(string(respBody), 600)
		switch resp.StatusCode {
		case http.StatusBadRequest:
			return Transcript{}, fmt.Errorf("qwen transcription: HTTP 400 (check audio format, size, and workspace): %s", msg)
		case http.StatusUnauthorized:
			return Transcript{}, fmt.Errorf("qwen transcription: HTTP 401 (check Qwen API key, workspace ID and region): %s", msg)
		case http.StatusPaymentRequired:
			return Transcript{}, fmt.Errorf("qwen transcription: HTTP 402 (insufficient balance): %s", msg)
		case http.StatusRequestEntityTooLarge:
			return Transcript{}, fmt.Errorf("qwen transcription: HTTP 413 (audio too large): %s", msg)
		case http.StatusTooManyRequests:
			return Transcript{}, fmt.Errorf("qwen transcription: HTTP 429 (rate limit): %s", msg)
		case http.StatusServiceUnavailable:
			return Transcript{}, fmt.Errorf("qwen transcription: HTTP 503 (Qwen service is busy; retry later): %s", msg)
		case http.StatusGatewayTimeout:
			return Transcript{}, fmt.Errorf("qwen transcription: HTTP 504 (recognition timed out; retry later): %s", msg)
		default:
			return Transcript{}, fmt.Errorf("qwen transcription: HTTP %d: %s", resp.StatusCode, msg)
		}
	}
	var decoded struct {
		Text   string `json:"text"`
		Output struct {
			Text     string `json:"text"`
			Sentence struct {
				Text string `json:"text"`
			} `json:"sentence"`
		} `json:"output"`
	}
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Transcript{}, fmt.Errorf("qwen transcription: decode response: %w", err)
	}
	text := strings.TrimSpace(decoded.Output.Text)
	if text == "" {
		text = strings.TrimSpace(decoded.Text)
	}
	if text == "" {
		text = strings.TrimSpace(decoded.Output.Sentence.Text)
	}
	return Transcript{Text: text, DurationSeconds: payload.duration}, nil
}
