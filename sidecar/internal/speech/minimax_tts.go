package speech

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultMiniMaxTTSBaseURL    = "https://api.minimax.io/v1"
	DefaultMiniMaxTTSModel      = "speech-2.8-turbo"
	DefaultMiniMaxTTSVoice      = "English_Graceful_Lady"
	DefaultMiniMaxTTSSampleRate = 24000
	DefaultMiniMaxTTSTimeout    = 60 * time.Second
	maxTTSTextRunes             = 10000
)

// MiniMaxSynthesizerConfig configures the MiniMax T2A v2 client.
type MiniMaxSynthesizerConfig struct {
	BaseURL    string
	Model      string
	VoiceID    string
	APIKey     string
	SampleRate int
	Timeout    time.Duration
	HTTPClient *http.Client
}

// MiniMaxSynthesizer calls MiniMax's synchronous /v1/t2a_v2 endpoint.
type MiniMaxSynthesizer struct {
	baseURL    string
	model      string
	voiceID    string
	apiKey     string
	sampleRate int
	client     *http.Client
}

// NewMiniMaxSynthesizer builds a MiniMax text-to-speech client.
func NewMiniMaxSynthesizer(cfg MiniMaxSynthesizerConfig) (*MiniMaxSynthesizer, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = DefaultMiniMaxTTSBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("minimax tts: invalid base URL %q", baseURL)
	}
	modelID := strings.TrimSpace(cfg.Model)
	if modelID == "" {
		modelID = DefaultMiniMaxTTSModel
	}
	voiceID := strings.TrimSpace(cfg.VoiceID)
	if voiceID == "" {
		voiceID = DefaultMiniMaxTTSVoice
	}
	sampleRate := cfg.SampleRate
	if sampleRate == 0 {
		sampleRate = DefaultMiniMaxTTSSampleRate
	}
	switch sampleRate {
	case 8000, 16000, 22050, 24000, 32000, 44100:
	default:
		return nil, fmt.Errorf("minimax tts: invalid sample rate %d", sampleRate)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultMiniMaxTTSTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &MiniMaxSynthesizer{
		baseURL:    baseURL,
		model:      modelID,
		voiceID:    voiceID,
		apiKey:     strings.TrimSpace(cfg.APIKey),
		sampleRate: sampleRate,
		client:     client,
	}, nil
}

type miniMaxTTSRequest struct {
	Model         string              `json:"model"`
	Text          string              `json:"text"`
	Stream        bool                `json:"stream"`
	OutputFormat  string              `json:"output_format"`
	LanguageBoost string              `json:"language_boost,omitempty"`
	VoiceSetting  miniMaxVoiceSetting `json:"voice_setting"`
	AudioSetting  miniMaxAudioSetting `json:"audio_setting"`
}

type miniMaxVoiceSetting struct {
	VoiceID string  `json:"voice_id"`
	Speed   float64 `json:"speed,omitempty"`
	Vol     float64 `json:"vol,omitempty"`
	Pitch   float64 `json:"pitch,omitempty"`
}

type miniMaxAudioSetting struct {
	SampleRate int    `json:"sample_rate"`
	Format     string `json:"format"`
	Channel    int    `json:"channel"`
}

type miniMaxTTSResponse struct {
	Data *struct {
		Audio  string `json:"audio"`
		Status int    `json:"status"`
	} `json:"data"`
	ExtraInfo struct {
		AudioSampleRate int    `json:"audio_sample_rate"`
		AudioFormat     string `json:"audio_format"`
		AudioChannel    int    `json:"audio_channel"`
	} `json:"extra_info"`
	TraceID  string `json:"trace_id"`
	BaseResp struct {
		StatusCode int    `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
}

// Synthesize converts text to mono PCM16 audio at the configured sample rate.
func (t *MiniMaxSynthesizer) Synthesize(ctx context.Context, text string) (Audio, error) {
	if t == nil {
		return Audio{}, errors.New("minimax tts: nil client")
	}
	if strings.TrimSpace(t.apiKey) == "" {
		return Audio{}, errors.New("minimax tts: API key is not configured (set ICODE_DIVE_TTS_API_KEY or ICODE_DIVE_PLANNER_API_KEY)")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Audio{}, errors.New("minimax tts: empty text")
	}
	if len([]rune(text)) > maxTTSTextRunes {
		return Audio{}, fmt.Errorf("minimax tts: text exceeds %d characters", maxTTSTextRunes)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload := miniMaxTTSRequest{
		Model:         t.model,
		Text:          text,
		Stream:        false,
		OutputFormat:  "hex",
		LanguageBoost: "auto",
		VoiceSetting: miniMaxVoiceSetting{
			VoiceID: t.voiceID,
			Speed:   1,
			Vol:     1,
			Pitch:   0,
		},
		AudioSetting: miniMaxAudioSetting{
			SampleRate: t.sampleRate,
			Format:     "pcm",
			Channel:    1,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Audio{}, fmt.Errorf("minimax tts: encode request: %w", err)
	}
	endpoint := strings.TrimRight(t.baseURL, "/")
	if !strings.HasSuffix(endpoint, "/t2a_v2") {
		endpoint += "/t2a_v2"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Audio{}, fmt.Errorf("minimax tts: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.apiKey)

	resp, err := t.client.Do(req)
	if err != nil {
		return Audio{}, fmt.Errorf("minimax tts: request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Audio{}, fmt.Errorf("minimax tts: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := truncateSpeechError(string(respBody), 600)
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return Audio{}, fmt.Errorf("minimax tts: HTTP 401 (check API key and region/base URL: global https://api.minimax.io/v1 vs China https://api.minimaxi.com/v1): %s", msg)
		case http.StatusPaymentRequired:
			return Audio{}, fmt.Errorf("minimax tts: HTTP 402 (insufficient balance or quota): %s", msg)
		default:
			return Audio{}, fmt.Errorf("minimax tts: HTTP %d: %s", resp.StatusCode, msg)
		}
	}
	var decoded miniMaxTTSResponse
	if err := json.Unmarshal(respBody, &decoded); err != nil {
		return Audio{}, fmt.Errorf("minimax tts: decode response: %w", err)
	}
	if decoded.BaseResp.StatusCode != 0 {
		msg := decoded.BaseResp.StatusMsg
		switch decoded.BaseResp.StatusCode {
		case 1004:
			msg = "authentication failed: " + msg
		case 1002:
			msg = "rate limited: " + msg
		case 1039:
			msg = "TPM rate limit: " + msg
		case 2013:
			msg = "invalid input parameters: " + msg
		}
		return Audio{}, fmt.Errorf("minimax tts: status %d: %s", decoded.BaseResp.StatusCode, msg)
	}
	if decoded.Data == nil || strings.TrimSpace(decoded.Data.Audio) == "" {
		return Audio{}, errors.New("minimax tts: response has no audio")
	}
	pcm, err := hex.DecodeString(strings.TrimSpace(decoded.Data.Audio))
	if err != nil {
		return Audio{}, fmt.Errorf("minimax tts: decode hex audio: %w", err)
	}
	if len(pcm) == 0 {
		return Audio{}, errors.New("minimax tts: decoded audio is empty")
	}
	sampleRate := decoded.ExtraInfo.AudioSampleRate
	if sampleRate <= 0 {
		sampleRate = t.sampleRate
	}
	channels := decoded.ExtraInfo.AudioChannel
	if channels <= 0 {
		channels = 1
	}
	return Audio{PCM: pcm, SampleRate: sampleRate, Channels: channels}, nil
}
