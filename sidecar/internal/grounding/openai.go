package grounding

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

const (
	defaultGroundingTimeout       = 4 * time.Second
	defaultGroundingMinConfidence = 0.55
	defaultGroundingMaxWidth      = 1280
)

// OpenAIConfig configures an OpenAI-compatible vision chat-completions
// endpoint. The API key is supplied by the caller from an environment variable
// and is never written to disk or included in error messages.
type OpenAIConfig struct {
	BaseURL       string
	Model         string
	APIKey        string
	Timeout       time.Duration
	MinConfidence float64
	MaxWidth      int
}

// OpenAI is a visual Grounder backed by an OpenAI-compatible chat endpoint.
type OpenAI struct {
	endpoint      string
	model         string
	apiKey        string
	minConfidence float64
	maxWidth      int
	client        *http.Client
}

func NewOpenAI(cfg OpenAIConfig) (*OpenAI, error) {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		return nil, errors.New("grounding: base URL is required")
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("grounding: invalid base URL %q", base)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("grounding: model is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultGroundingTimeout
	}
	minConfidence := cfg.MinConfidence
	if minConfidence <= 0 {
		minConfidence = defaultGroundingMinConfidence
	}
	if minConfidence > 1 {
		return nil, errors.New("grounding: min confidence must be between 0 and 1")
	}
	maxWidth := cfg.MaxWidth
	if maxWidth <= 0 {
		maxWidth = defaultGroundingMaxWidth
	}
	endpoint := strings.TrimRight(base, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	return &OpenAI{
		endpoint:      endpoint,
		model:         model,
		apiKey:        strings.TrimSpace(cfg.APIKey),
		minConfidence: minConfidence,
		maxWidth:      maxWidth,
		client:        &http.Client{Timeout: timeout},
	}, nil
}

// Locate asks the configured vision model for one bounded target answer and
// validates every returned coordinate before it can reach the desktop bridge.
func (g *OpenAI) Locate(ctx context.Context, req Request) (Result, error) {
	if g == nil {
		return Result{}, errors.New("grounding: model is not configured")
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		return Result{}, errors.New("grounding: query is required")
	}
	if req.Image == nil {
		return Result{}, errors.New("grounding: screenshot is required")
	}
	window := req.Window
	if window.Rect.Width <= 0 || window.Rect.Height <= 0 {
		return Result{}, errors.New("grounding: active window has no geometry")
	}

	img := zeroBased(req.Image)
	imgW, imgH := img.Bounds().Dx(), img.Bounds().Dy()
	if imgW <= 0 || imgH <= 0 {
		return Result{}, errors.New("grounding: screenshot is empty")
	}

	cropRect := image.Rect(0, 0, imgW, imgH)
	if req.ROI != nil && req.ROI.Width > 0 && req.ROI.Height > 0 {
		x0 := int(math.Round(float64(req.ROI.X-window.Rect.X) * float64(imgW) / float64(window.Rect.Width)))
		y0 := int(math.Round(float64(req.ROI.Y-window.Rect.Y) * float64(imgH) / float64(window.Rect.Height)))
		x1 := int(math.Round(float64(req.ROI.X+req.ROI.Width-window.Rect.X) * float64(imgW) / float64(window.Rect.Width)))
		y1 := int(math.Round(float64(req.ROI.Y+req.ROI.Height-window.Rect.Y) * float64(imgH) / float64(window.Rect.Height)))
		x0 = clampInt(x0, 0, imgW)
		y0 = clampInt(y0, 0, imgH)
		x1 = clampInt(x1, 0, imgW)
		y1 = clampInt(y1, 0, imgH)
		if x1 > x0 && y1 > y0 {
			cropRect = image.Rect(x0, y0, x1, y1)
		}
	}
	cropped := cropImage(img, cropRect)
	scaled := store.ScaleToFit(cropped, g.maxWidth)
	scaledW, scaledH := scaled.Bounds().Dx(), scaled.Bounds().Dy()
	if scaledW <= 0 || scaledH <= 0 {
		return Result{}, errors.New("grounding: cropped screenshot is empty")
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, scaled, &jpeg.Options{Quality: 80}); err != nil {
		return Result{}, fmt.Errorf("grounding: encode screenshot: %w", err)
	}

	prompt := groundingPrompt(query, scaledW, scaledH, req.ROI != nil)
	content := []map[string]any{
		{"type": "text", "text": prompt},
		{"type": "image_url", "image_url": map[string]any{
			"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes()),
		}},
	}
	body := map[string]any{
		"model":       g.model,
		"temperature": 0,
		"max_tokens":  300,
		"messages": []map[string]any{
			{"role": "system", "content": "You are a precise GUI grounding model. Return strict JSON only."},
			{"role": "user", "content": content},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Result{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(payload))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if g.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+g.apiKey)
	}
	resp, err := g.client.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("grounding request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return Result{}, fmt.Errorf("grounding read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := truncateForError(string(respBody), 300)
		if g.apiKey != "" {
			message = strings.ReplaceAll(message, g.apiKey, "[REDACTED]")
		}
		return Result{}, fmt.Errorf("grounding http %d: %s", resp.StatusCode, message)
	}
	text, err := extractChatContent(respBody)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	var wire wireGrounding
	if err := unmarshalJSONObject(text, &wire); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	return g.convert(wire, cropRect, scaledW, scaledH, imgW, imgH, window)
}

func groundingPrompt(query string, width, height int, cropped bool) string {
	scope := "the full active window"
	if cropped {
		scope = "the cropped region of the active window"
	}
	return fmt.Sprintf(`Locate the UI target from this voice instruction: %q.
The screenshot shows %s and is %dx%d pixels. Coordinates are image pixels with origin at the top-left.
If the target is not clearly visible, return found=false. Never invent a target.
If several targets could match, choose the best one and lower confidence.
Return strict JSON only, with exactly this shape:
{"found":true,"point":{"x":0,"y":0},"bounds":{"x":0,"y":0,"width":0,"height":0},"confidence":0.0,"label":"short target label"}`,
		query, scope, width, height)
}

type wireGrounding struct {
	Found      *bool       `json:"found"`
	Point      *wirePoint  `json:"point"`
	Bounds     *wireBounds `json:"bounds"`
	Confidence *float64    `json:"confidence"`
	Label      string      `json:"label"`
}

type wirePoint struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}

type wireBounds struct {
	X      *float64 `json:"x"`
	Y      *float64 `json:"y"`
	Width  *float64 `json:"width"`
	Height *float64 `json:"height"`
}

func (g *OpenAI) convert(
	wire wireGrounding,
	cropRect image.Rectangle,
	scaledW, scaledH, imgW, imgH int,
	window desktop.WindowInfo,
) (Result, error) {
	if wire.Found == nil {
		return Result{}, fmt.Errorf("%w: missing found field", ErrInvalidResponse)
	}
	if !*wire.Found {
		return Result{}, ErrNotFound
	}
	if wire.Confidence == nil {
		return Result{}, fmt.Errorf("%w: missing confidence", ErrInvalidResponse)
	}
	confidence := *wire.Confidence
	if math.IsNaN(confidence) || math.IsInf(confidence, 0) || confidence < 0 || confidence > 1 {
		return Result{}, fmt.Errorf("%w: invalid confidence %v", ErrInvalidResponse, confidence)
	}
	if confidence < g.minConfidence {
		return Result{}, fmt.Errorf("%w: confidence %.2f below %.2f", ErrLowConfidence, confidence, g.minConfidence)
	}
	if wire.Point == nil || wire.Point.X == nil || wire.Point.Y == nil {
		return Result{}, fmt.Errorf("%w: missing point", ErrInvalidResponse)
	}
	if wire.Bounds == nil || wire.Bounds.X == nil || wire.Bounds.Y == nil ||
		wire.Bounds.Width == nil || wire.Bounds.Height == nil {
		return Result{}, fmt.Errorf("%w: missing bounds", ErrInvalidResponse)
	}

	pointX, pointY := *wire.Point.X, *wire.Point.Y
	bx, by, bw, bh := *wire.Bounds.X, *wire.Bounds.Y, *wire.Bounds.Width, *wire.Bounds.Height
	for _, v := range []float64{pointX, pointY, bx, by, bw, bh} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return Result{}, fmt.Errorf("%w: non-finite coordinate", ErrInvalidResponse)
		}
	}
	if pointX < 0 || pointX > float64(scaledW) || pointY < 0 || pointY > float64(scaledH) {
		return Result{}, fmt.Errorf("%w: point outside image", ErrInvalidResponse)
	}
	if bw <= 0 || bh <= 0 || bx < 0 || by < 0 || bx+bw > float64(scaledW)+0.5 || by+bh > float64(scaledH)+0.5 {
		return Result{}, fmt.Errorf("%w: bounds outside image", ErrInvalidResponse)
	}

	scaleX := float64(cropRect.Dx()) / float64(scaledW)
	scaleY := float64(cropRect.Dy()) / float64(scaledH)
	desktopX := func(x float64) int {
		imageX := float64(cropRect.Min.X) + x*scaleX
		value := window.Rect.X + int(math.Round(imageX*float64(window.Rect.Width)/float64(imgW)))
		return clampInt(value, window.Rect.X, window.Rect.X+window.Rect.Width)
	}
	desktopY := func(y float64) int {
		imageY := float64(cropRect.Min.Y) + y*scaleY
		value := window.Rect.Y + int(math.Round(imageY*float64(window.Rect.Height)/float64(imgH)))
		return clampInt(value, window.Rect.Y, window.Rect.Y+window.Rect.Height)
	}

	x := desktopX(pointX)
	y := desktopY(pointY)
	x0 := desktopX(bx)
	y0 := desktopY(by)
	x1 := desktopX(bx + bw)
	y1 := desktopY(by + bh)
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	bounds := desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
	if x < x0 || x > x1 || y < y0 || y > y1 {
		return Result{}, fmt.Errorf("%w: point is outside returned bounds", ErrInvalidResponse)
	}
	return Result{
		NormX:      ClampNorm(x, window.Rect.X, window.Rect.Width),
		NormY:      ClampNorm(y, window.Rect.Y, window.Rect.Height),
		Bounds:     &bounds,
		Confidence: confidence,
		Label:      strings.TrimSpace(wire.Label),
	}, nil
}

func extractChatContent(body []byte) (string, error) {
	var payload struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if len(payload.Choices) == 0 {
		return "", errors.New("response has no choices")
	}
	raw := payload.Choices[0].Message.Content
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text), nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var b strings.Builder
		for _, part := range parts {
			if part.Text != "" {
				b.WriteString(part.Text)
			}
		}
		if b.Len() > 0 {
			return strings.TrimSpace(b.String()), nil
		}
	}
	return "", errors.New("response content is not text")
}

func unmarshalJSONObject(text string, out any) error {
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
		return fmt.Errorf("parse model JSON: %w", err)
	}
	return nil
}

func zeroBased(src image.Image) *image.RGBA {
	bounds := src.Bounds()
	if rgba, ok := src.(*image.RGBA); ok && bounds.Min.X == 0 && bounds.Min.Y == 0 {
		return rgba
	}
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Src)
	return dst
}

func cropImage(src *image.RGBA, rect image.Rectangle) image.Image {
	if rect.Min.X == 0 && rect.Min.Y == 0 && rect.Dx() == src.Bounds().Dx() && rect.Dy() == src.Bounds().Dy() {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(dst, dst.Bounds(), src, rect.Min, draw.Src)
	return dst
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func truncateForError(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= max {
		return text
	}
	return text[:max] + "..."
}
