package speech

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/icodehq/icode-dive/sidecar/internal/qwen"
)

const (
	DefaultQwenTTSModel      = "qwen-audio-3.1-tts-plus"
	DefaultQwenTTSVoice      = "longanhuan_v3.1"
	DefaultQwenTTSSampleRate = 24000
	DefaultQwenTTSTimeout    = 120 * time.Second
	qwenTTSEndpoint          = "/services/audio/tts/SpeechSynthesizer"
	qwenTTSSentenceChunk     = 2000
	maxQwenTTSSSEBytes       = 64 << 20
	maxQwenTTSSSEScanToken   = 16 << 20
)

// QwenSynthesizerConfig configures the Qwen workspace-scoped TTS client.
type QwenSynthesizerConfig struct {
	WorkspaceID string
	Region      string
	BaseURL     string // optional override; derived from workspace/region when empty
	Model       string
	VoiceID     string
	APIKey      string
	Timeout     time.Duration
	HTTPClient  *http.Client
}

// QwenSynthesizer calls Qwen's DashScope streaming TTS endpoint and returns
// 24 kHz 16-bit mono PCM.
type QwenSynthesizer struct {
	baseURL string
	model   string
	voiceID string
	apiKey  string
	client  *http.Client
}

// NewQwenSynthesizer builds a Qwen text-to-speech client.
func NewQwenSynthesizer(cfg QwenSynthesizerConfig) (*QwenSynthesizer, error) {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		derived, err := qwen.APIBaseURL(cfg.WorkspaceID, cfg.Region)
		if err != nil {
			return nil, fmt.Errorf("qwen tts: %w", err)
		}
		baseURL = derived
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("qwen tts: invalid base URL %q", baseURL)
	}
	modelID := strings.TrimSpace(cfg.Model)
	if modelID == "" {
		modelID = DefaultQwenTTSModel
	}
	voiceID := strings.TrimSpace(cfg.VoiceID)
	if voiceID == "" {
		voiceID = DefaultQwenTTSVoice
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultQwenTTSTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &QwenSynthesizer{
		baseURL: baseURL,
		model:   modelID,
		voiceID: voiceID,
		apiKey:  strings.TrimSpace(cfg.APIKey),
		client:  client,
	}, nil
}

type qwenTTSRequest struct {
	Model string `json:"model"`
	Input struct {
		Text       string `json:"text"`
		Voice      string `json:"voice"`
		Format     string `json:"format"`
		SampleRate int    `json:"sample_rate"`
	} `json:"input"`
}

type qwenTTSEvent struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Output  struct {
		Type  string `json:"type"`
		Audio struct {
			Data string `json:"data"`
		} `json:"audio"`
	} `json:"output"`
}

// Synthesize converts text to mono PCM16 audio at 24 kHz. Long text is split
// at sentence boundaries into bounded requests and the resulting PCM is
// concatenated.
func (t *QwenSynthesizer) Synthesize(ctx context.Context, text string) (Audio, error) {
	if t == nil {
		return Audio{}, errors.New("qwen tts: nil client")
	}
	if strings.TrimSpace(t.apiKey) == "" {
		return Audio{}, errors.New("qwen tts: API key is not configured (set ICODE_DIVE_QWEN_API_KEY)")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Audio{}, errors.New("qwen tts: empty text")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	chunks := splitQwenTTSText(text, qwenTTSSentenceChunk)
	var pcm []byte
	for _, chunk := range chunks {
		part, err := t.synthesizeChunk(ctx, chunk)
		if err != nil {
			return Audio{}, err
		}
		pcm = append(pcm, part...)
	}
	if len(pcm) == 0 {
		return Audio{}, errors.New("qwen tts: response has no audio")
	}
	if len(pcm)%2 != 0 {
		return Audio{}, errors.New("qwen tts: response audio is truncated (odd PCM16 byte count)")
	}
	return Audio{PCM: pcm, SampleRate: DefaultQwenTTSSampleRate, Channels: 1}, nil
}

func (t *QwenSynthesizer) synthesizeChunk(ctx context.Context, text string) ([]byte, error) {
	var payload qwenTTSRequest
	payload.Model = t.model
	payload.Input.Text = text
	payload.Input.Voice = t.voiceID
	payload.Input.Format = "pcm"
	payload.Input.SampleRate = DefaultQwenTTSSampleRate
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("qwen tts: encode request: %w", err)
	}
	endpoint := qwen.APIEndpoint(t.baseURL, qwenTTSEndpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("qwen tts: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+t.apiKey)
	req.Header.Set("X-DashScope-SSE", "enable")

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("qwen tts: request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		msg := truncateSpeechError(string(respBody), 600)
		switch resp.StatusCode {
		case http.StatusBadRequest:
			return nil, fmt.Errorf("qwen tts: HTTP 400 (no readable text, invalid voice/model, or content review failed): %s", msg)
		case http.StatusUnauthorized:
			return nil, fmt.Errorf("qwen tts: HTTP 401 (check Qwen API key, workspace ID and region): %s", msg)
		case http.StatusPaymentRequired:
			return nil, fmt.Errorf("qwen tts: HTTP 402 (insufficient balance): %s", msg)
		case http.StatusRequestEntityTooLarge:
			return nil, fmt.Errorf("qwen tts: HTTP 413 (request too large): %s", msg)
		case http.StatusTooManyRequests:
			return nil, fmt.Errorf("qwen tts: HTTP 429 (rate limit): %s", msg)
		case http.StatusServiceUnavailable:
			return nil, fmt.Errorf("qwen tts: HTTP 503 (Qwen service is busy; retry later): %s", msg)
		case http.StatusGatewayTimeout:
			return nil, fmt.Errorf("qwen tts: HTTP 504 (synthesis timed out; retry later): %s", msg)
		default:
			return nil, fmt.Errorf("qwen tts: HTTP %d: %s", resp.StatusCode, msg)
		}
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		return nil, fmt.Errorf("qwen tts: expected SSE stream, got content-type %q: %s", resp.Header.Get("Content-Type"), truncateSpeechError(string(respBody), 600))
	}

	scanner := bufio.NewScanner(io.LimitReader(resp.Body, maxQwenTTSSSEBytes+1))
	scanner.Buffer(make([]byte, 64*1024), maxQwenTTSSSEScanToken)
	var pcm []byte
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(line[len("data:"):])
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev qwenTTSEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil, fmt.Errorf("qwen tts: decode SSE event: %w", err)
		}
		if strings.TrimSpace(ev.Code) != "" {
			msg := strings.TrimSpace(ev.Message)
			if msg == "" {
				msg = "synthesis failed"
			}
			return nil, fmt.Errorf("qwen tts: %s: %s", ev.Code, msg)
		}
		chunk := strings.TrimSpace(ev.Output.Audio.Data)
		if chunk == "" {
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(chunk)
		if err != nil {
			return nil, fmt.Errorf("qwen tts: decode audio chunk: %w", err)
		}
		pcm = append(pcm, decoded...)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("qwen tts: read SSE stream: %w", err)
	}
	if len(pcm) == 0 {
		return nil, errors.New("qwen tts: response has no audio")
	}
	return pcm, nil
}

// splitQwenTTSText splits text into chunks no larger than maxBilled characters
// (Chinese characters count as 2), preferring sentence boundaries.
func splitQwenTTSText(text string, maxBilled int) []string {
	if maxBilled <= 0 {
		maxBilled = qwenTTSSentenceChunk
	}
	runes := []rune(strings.TrimSpace(text))
	var chunks []string
	for len(runes) > 0 {
		billed := 0
		cut := 0
		lastSentence := 0
		lastSpace := 0
		for i, r := range runes {
			units := 1
			if unicode.Is(unicode.Han, r) {
				units = 2
			}
			if billed+units > maxBilled {
				break
			}
			billed += units
			cut = i + 1
			if isQwenTTSBoundary(r) {
				lastSentence = cut
			} else if unicode.IsSpace(r) {
				lastSpace = cut
			}
		}
		if cut == 0 {
			// A single rune somehow exceeds the limit; take one rune to make
			// progress (the limit is always > 2 in practice).
			cut = 1
		}
		if cut < len(runes) {
			if lastSentence > 0 {
				cut = lastSentence
			} else if lastSpace > 0 {
				cut = lastSpace
			}
		}
		chunk := strings.TrimSpace(string(runes[:cut]))
		if chunk != "" {
			chunks = append(chunks, chunk)
		}
		runes = []rune(strings.TrimSpace(string(runes[cut:])))
	}
	if len(chunks) == 0 && strings.TrimSpace(text) != "" {
		chunks = []string{strings.TrimSpace(text)}
	}
	return chunks
}

func isQwenTTSBoundary(r rune) bool {
	switch r {
	case '.', '!', '?', '。', '！', '？', ';', '；', '\n':
		return true
	default:
		return false
	}
}
