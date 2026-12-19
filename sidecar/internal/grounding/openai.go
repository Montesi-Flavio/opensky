package grounding

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

const (
	defaultGroundingTimeout       = 20 * time.Second
	defaultGroundingMinConfidence = 0.55
	defaultGroundingMaxWidth      = 1280
	groundingCacheTTL             = 20 * time.Second
	groundingCacheMaxEntries      = 32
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

	mu       sync.Mutex
	cache    map[string]groundingCacheEntry
	inflight map[string]*groundingInflight
}

type groundingCacheEntry struct {
	result  Result
	err     error
	expires time.Time
}

type groundingInflight struct {
	done   chan struct{}
	result Result
	err    error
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
		cache:         make(map[string]groundingCacheEntry),
		inflight:      make(map[string]*groundingInflight),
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
	if ctx == nil {
		ctx = context.Background()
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
	imageBytes := encoded.Bytes()

	roiKey := ""
	if req.ROI != nil {
		roiKey = fmt.Sprintf("%d,%d,%d,%d", req.ROI.X, req.ROI.Y, req.ROI.Width, req.ROI.Height)
	}
	sum := sha256.Sum256(imageBytes)
	key := fmt.Sprintf("%x|%s|%s", sum[:16], query, roiKey)

	g.mu.Lock()
	if entry, ok := g.cache[key]; ok {
		if time.Now().Before(entry.expires) {
			g.mu.Unlock()
			return entry.result, entry.err
		}
		delete(g.cache, key)
	}
	if call, ok := g.inflight[key]; ok {
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-call.done:
			return call.result, call.err
		}
	}
	call := &groundingInflight{done: make(chan struct{})}
	g.inflight[key] = call
	g.mu.Unlock()

	result, err := g.fetchAndConvert(ctx, query, imageBytes, scaledW, scaledH, cropRect, imgW, imgH, window)

	g.mu.Lock()
	if shouldCacheGrounding(err) {
		if len(g.cache) >= groundingCacheMaxEntries {
			for staleKey := range g.cache {
				delete(g.cache, staleKey)
				break
			}
		}
		g.cache[key] = groundingCacheEntry{result: result, err: err, expires: time.Now().Add(groundingCacheTTL)}
	}
	call.result = result
	call.err = err
	delete(g.inflight, key)
	close(call.done)
	g.mu.Unlock()
	return result, err
}

func shouldCacheGrounding(err error) bool {
	if err == nil {
		return true
	}
	// Do not cache malformed grounding responses: the model may return a
	// usable answer on the next attempt, and reusing a parse failure only
	// makes repeated attempts fail faster.
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrLowConfidence)
}

func (g *OpenAI) fetchAndConvert(
	ctx context.Context,
	query string,
	imageBytes []byte,
	scaledW, scaledH int,
	cropRect image.Rectangle,
	imgW, imgH int,
	window desktop.WindowInfo,
) (Result, error) {
	prompt := groundingPrompt(query, scaledW, scaledH, cropRect.Min.X != 0 || cropRect.Min.Y != 0 || cropRect.Dx() != imgW || cropRect.Dy() != imgH)
	content := []map[string]any{
		{"type": "text", "text": prompt},
		{"type": "image_url", "image_url": map[string]any{
			"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(imageBytes),
		}},
	}
	body := map[string]any{
		"model":       g.model,
		"temperature": 0,
		"max_tokens":  160,
		"messages": []map[string]any{
			{"role": "system", "content": "You are a precise GUI grounding model. Return strict JSON only."},
			{"role": "user", "content": content},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Result{}, err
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
		logGroundingRejection(g.apiKey, text, err)
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	result, err := g.convert(wire, cropRect, scaledW, scaledH, imgW, imgH, window)
	if err != nil && errors.Is(err, ErrInvalidResponse) {
		logGroundingRejection(g.apiKey, text, err)
	}
	return result, err
}

func logGroundingRejection(apiKey, text string, err error) {
	body := truncateForError(text, 500)
	if apiKey != "" {
		body = strings.ReplaceAll(body, apiKey, "[REDACTED]")
	}
	log.Printf("grounding response rejected: error=%v body=%q", err, body)
}

func groundingPrompt(query string, width, height int, cropped bool) string {
	scope := "the full active window"
	if cropped {
		scope = "the cropped region of the active window"
	}
	return fmt.Sprintf(`Locate the UI target from this voice instruction: %q.
The screenshot shows %s and is %dx%d pixels.
Use normalized coordinates on a 0..1000 grid relative to the screenshot: 0 is the left/top edge and 1000 is the right/bottom edge. Do NOT return pixel coordinates or 0..1 fractions. For example, the center of the image is x=500, y=500 and the bottom-left corner is x=0, y=1000.
If the target is not clearly visible, return found=false. Never invent a target.
If several targets could match, choose the best one and lower confidence.
point is required and must be a JSON object {"x":500,"y":500} (not an array). bounds is optional normalized x,y,width,height on the same 0..1000 grid, fully inside 0..1000.
Return strict JSON only, with this shape:
{"found":true,"point":{"x":500,"y":500},"bounds":{"x":450,"y":450,"width":100,"height":100},"confidence":0.0,"label":"short target label"}`,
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

// UnmarshalJSON accepts both {"x":..,"y":..} and the common model shortcut
// [x, y] without failing the whole grounding response.
func (p *wirePoint) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var values []float64
		if err := json.Unmarshal(trimmed, &values); err == nil && len(values) == 2 {
			p.X = &values[0]
			p.Y = &values[1]
			return nil
		}
	}
	type pointObject struct {
		X *float64 `json:"x"`
		Y *float64 `json:"y"`
	}
	var obj pointObject
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	p.X = obj.X
	p.Y = obj.Y
	return nil
}

type wireBounds struct {
	X      *float64 `json:"x"`
	Y      *float64 `json:"y"`
	Width  *float64 `json:"width"`
	Height *float64 `json:"height"`
}

// normalizePoint accepts the 0..1000 normalized coordinates requested from
// the grounding model, with rescues for 0..1 fractions and legacy pixel
// responses (values beyond 1000 that still fit the image). It returns pixel
// coordinates in the scaled screenshot.
func normalizePoint(rawX, rawY float64, scaledW, scaledH int) (float64, float64, bool) {
	if !finiteNumber(rawX) || !finiteNumber(rawY) || rawX < 0 || rawY < 0 {
		return 0, 0, false
	}
	if rawX <= 1 && rawY <= 1 && (isFractional(rawX) || isFractional(rawY)) {
		// Some Qwen grounding runs switch to 0..1 fractions. Map 1.0 to the
		// right/bottom edge; this agrees with 1000 on the normalized grid.
		x := rawX * float64(scaledW)
		y := rawY * float64(scaledH)
		if x <= float64(scaledW)+0.5 && y <= float64(scaledH)+0.5 {
			return clampFloat(x, 0, float64(scaledW)), clampFloat(y, 0, float64(scaledH)), true
		}
		return 0, 0, false
	}
	if rawX <= 1000 && rawY <= 1000 {
		x := rawX / 1000 * float64(scaledW)
		y := rawY / 1000 * float64(scaledH)
		return clampFloat(x, 0, float64(scaledW)), clampFloat(y, 0, float64(scaledH)), true
	}
	// Legacy pixel-space response. Only accept when it fits the screenshot.
	if rawX <= float64(scaledW) && rawY <= float64(scaledH) {
		return rawX, rawY, true
	}
	return 0, 0, false
}

// normalizeBounds is the bounds counterpart of normalizePoint. Coordinates
// are normalized 0..1000 x/y/width/height; converted bounds are pixels in the
// scaled screenshot and must stay inside it.
func normalizeBounds(rawX, rawY, rawW, rawH float64, scaledW, scaledH int) (float64, float64, float64, float64, bool) {
	values := []float64{rawX, rawY, rawW, rawH}
	for _, v := range values {
		if !finiteNumber(v) || v < 0 {
			return 0, 0, 0, 0, false
		}
	}
	if rawW <= 0 || rawH <= 0 {
		return 0, 0, 0, 0, false
	}
	var x, y, w, h float64
	switch {
	case rawX <= 1 && rawY <= 1 && rawW <= 1 && rawH <= 1 &&
		(isFractional(rawX) || isFractional(rawY) || isFractional(rawW) || isFractional(rawH)):
		x = rawX * float64(scaledW)
		y = rawY * float64(scaledH)
		w = rawW * float64(scaledW)
		h = rawH * float64(scaledH)
	case rawX <= 1000 && rawY <= 1000 && rawW <= 1000 && rawH <= 1000 && rawX+rawW <= 1000.5 && rawY+rawH <= 1000.5:
		x = rawX / 1000 * float64(scaledW)
		y = rawY / 1000 * float64(scaledH)
		w = rawW / 1000 * float64(scaledW)
		h = rawH / 1000 * float64(scaledH)
	case rawW > 1000 || rawH > 1000 || rawX > 1000 || rawY > 1000:
		// Legacy pixel-space bounds.
		x, y, w, h = rawX, rawY, rawW, rawH
	default:
		return 0, 0, 0, 0, false
	}
	if w <= 0 || h <= 0 || x < 0 || y < 0 ||
		x+w > float64(scaledW)+0.5 || y+h > float64(scaledH)+0.5 {
		return 0, 0, 0, 0, false
	}
	return x, y, w, h, true
}

func finiteNumber(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFractional(v float64) bool {
	return v != math.Trunc(v)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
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

	pointValid := false
	var pointX, pointY float64
	if wire.Point != nil && wire.Point.X != nil && wire.Point.Y != nil {
		pointX, pointY, pointValid = normalizePoint(*wire.Point.X, *wire.Point.Y, scaledW, scaledH)
	}

	boundsValid := false
	var bx, by, bw, bh float64
	if wire.Bounds != nil && wire.Bounds.X != nil && wire.Bounds.Y != nil &&
		wire.Bounds.Width != nil && wire.Bounds.Height != nil {
		bx, by, bw, bh, boundsValid = normalizeBounds(
			*wire.Bounds.X,
			*wire.Bounds.Y,
			*wire.Bounds.Width,
			*wire.Bounds.Height,
			scaledW,
			scaledH,
		)
	}

	if !pointValid && !boundsValid {
		return Result{}, fmt.Errorf("%w: missing valid point or bounds", ErrInvalidResponse)
	}
	if pointValid && boundsValid {
		// Point is the primary answer. If bounds do not contain it, keep the
		// point and drop the untrusted bounds instead of rejecting the call.
		if pointX < bx-0.5 || pointX > bx+bw+0.5 || pointY < by-0.5 || pointY > by+bh+0.5 {
			boundsValid = false
		}
	}
	if !pointValid {
		pointX = bx + bw/2
		pointY = by + bh/2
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
	var outBounds *desktop.Rect
	if boundsValid {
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
		if x >= x0-1 && x <= x1+1 && y >= y0-1 && y <= y1+1 {
			rect := desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
			outBounds = &rect
		}
	}
	return Result{
		NormX:      ClampNorm(x, window.Rect.X, window.Rect.Width),
		NormY:      ClampNorm(y, window.Rect.Y, window.Rect.Height),
		Bounds:     outBounds,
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
