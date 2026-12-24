package speech

import (
	"bytes"
	"context"
	"encoding/binary"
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
		wav, err := EncodeWAVPCM16(clip.PCM, clip.SampleRate, clip.Channels)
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

// EncodeWAVPCM16 wraps raw PCM16 little-endian samples in a WAV container.
func EncodeWAVPCM16(pcm []byte, sampleRate, channels int) ([]byte, error) {
	if len(pcm) == 0 {
		return nil, errors.New("minimax transcription: empty PCM")
	}
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	if channels <= 0 {
		channels = 1
	}
	if channels > 2 {
		return nil, fmt.Errorf("minimax transcription: unsupported channel count %d", channels)
	}
	blockAlign := channels * 2
	if len(pcm)%blockAlign != 0 {
		return nil, errors.New("minimax transcription: PCM length is not aligned to 16-bit frames")
	}
	if len(pcm) > maxTranscribeBytes {
		return nil, fmt.Errorf("minimax transcription: audio is too large (max %d MB)", maxTranscribeBytes/(1024*1024))
	}
	seconds := float64(len(pcm)) / float64(sampleRate*blockAlign)
	if seconds > maxTranscribeSeconds {
		return nil, fmt.Errorf("minimax transcription: audio is too long (%.1f s; max %.0f s)", seconds, maxTranscribeSeconds)
	}
	byteRate := sampleRate * blockAlign
	out := make([]byte, 44+len(pcm))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+len(pcm)))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1)
	binary.LittleEndian.PutUint16(out[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(out[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(byteRate))
	binary.LittleEndian.PutUint16(out[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(len(pcm)))
	copy(out[44:], pcm)
	return out, nil
}

func truncateSpeechError(value string, max int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}
