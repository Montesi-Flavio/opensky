package grounding

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func testImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 40, G: 90, B: 160, A: 255})
		}
	}
	return img
}

func chatResponse(content string) string {
	payload := map[string]any{
		"choices": []any{
			map[string]any{
				"message": map[string]any{"role": "assistant", "content": content},
			},
		},
	}
	data, _ := json.Marshal(payload)
	return string(data)
}

func TestOpenAIGrounderLocateSuccess(t *testing.T) {
	var sawAuth string
	var sawBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		sawAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&sawBody)
		content := `{"found":true,"point":{"x":50,"y":40},"bounds":{"x":45,"y":35,"width":10,"height":10},"confidence":0.92,"label":"Launch button"}`
		_, _ = w.Write([]byte(chatResponse(content)))
	}))
	defer server.Close()

	g, err := NewOpenAI(OpenAIConfig{
		BaseURL: server.URL + "/v1",
		Model:   "vision-test",
		APIKey:  "secret-value",
	})
	if err != nil {
		t.Fatal(err)
	}
	window := desktop.WindowInfo{
		ID:   "win",
		Rect: desktop.Rect{X: 100, Y: 50, Width: 1000, Height: 800},
	}
	result, err := g.Locate(context.Background(), Request{
		Query:  "Launch button",
		Image:  testImage(100, 80),
		Window: window,
	})
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if sawAuth != "Bearer secret-value" {
		t.Fatalf("authorization header = %q", sawAuth)
	}
	if result.NormX != 500 || result.NormY != 500 {
		t.Fatalf("normalized point = (%d,%d), want (500,500)", result.NormX, result.NormY)
	}
	if result.Bounds == nil || result.Bounds.X != 550 || result.Bounds.Y != 400 || result.Bounds.Width != 100 || result.Bounds.Height != 100 {
		t.Fatalf("bounds = %+v", result.Bounds)
	}
	if result.Confidence != 0.92 || result.Label != "Launch button" {
		t.Fatalf("result metadata = %+v", result)
	}
	if sawBody["model"] != "vision-test" {
		t.Fatalf("request model = %#v", sawBody["model"])
	}
}

func TestOpenAIGrounderCropsROI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := `{"found":true,"point":{"x":25,"y":20},"bounds":{"x":20,"y":15,"width":10,"height":10},"confidence":0.9,"label":"Target"}`
		_, _ = w.Write([]byte(chatResponse(content)))
	}))
	defer server.Close()
	g, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL, Model: "vision-test"})
	if err != nil {
		t.Fatal(err)
	}
	window := desktop.WindowInfo{Rect: desktop.Rect{X: 100, Y: 50, Width: 1000, Height: 800}}
	roi := &desktop.Rect{X: 100, Y: 50, Width: 500, Height: 400}
	result, err := g.Locate(context.Background(), Request{
		Query:  "Target",
		Image:  testImage(100, 80),
		Window: window,
		ROI:    roi,
	})
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	// Crop is 50x40 image pixels covering half the window. A point at (25,20)
	// in the crop maps to the center of the full window.
	if result.NormX != 250 || result.NormY != 250 {
		t.Fatalf("normalized point = (%d,%d), want (250,250)", result.NormX, result.NormY)
	}
}

func TestOpenAIGrounderFailClosed(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		content string
		wantErr error
	}{
		{name: "not found", content: `{"found":false,"confidence":0.99}`, wantErr: ErrNotFound},
		{name: "low confidence", content: `{"found":true,"point":{"x":10,"y":10},"bounds":{"x":5,"y":5,"width":10,"height":10},"confidence":0.2}`, wantErr: ErrLowConfidence},
		{name: "no point or bounds", content: `{"found":true,"confidence":0.9}`, wantErr: ErrInvalidResponse},
		{name: "bad json", content: "not json", wantErr: ErrInvalidResponse},
		{name: "http error", status: http.StatusUnauthorized, content: "{}", wantErr: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				_, _ = w.Write([]byte(chatResponse(tc.content)))
			}))
			defer server.Close()
			g, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL, Model: "vision-test", APIKey: "secret-value"})
			if err != nil {
				t.Fatal(err)
			}
			window := desktop.WindowInfo{Rect: desktop.Rect{Width: 1000, Height: 800}}
			_, err = g.Locate(context.Background(), Request{Query: "button", Image: testImage(100, 80), Window: window})
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if strings.Contains(err.Error(), "secret-value") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}

func TestOpenAIGrounderPointFirstFallback(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantBounds bool
	}{
		{name: "missing bounds uses point", content: `{"found":true,"point":{"x":50,"y":40},"confidence":0.9,"label":"Launch"}`, wantBounds: false},
		{name: "bounds outside image dropped", content: `{"found":true,"point":{"x":50,"y":40},"bounds":{"x":0,"y":0,"width":500,"height":500},"confidence":0.9}`, wantBounds: false},
		{name: "point outside bounds drops bounds", content: `{"found":true,"point":{"x":50,"y":40},"bounds":{"x":5,"y":5,"width":10,"height":10},"confidence":0.9}`, wantBounds: false},
		{name: "invalid point uses bounds center", content: `{"found":true,"point":{"x":500,"y":40},"bounds":{"x":40,"y":30,"width":20,"height":20},"confidence":0.9}`, wantBounds: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(chatResponse(tc.content)))
			}))
			defer server.Close()
			g, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL, Model: "vision-test"})
			if err != nil {
				t.Fatal(err)
			}
			window := desktop.WindowInfo{Rect: desktop.Rect{Width: 1000, Height: 800}}
			result, err := g.Locate(context.Background(), Request{Query: "button", Image: testImage(100, 80), Window: window})
			if err != nil {
				t.Fatalf("Locate: %v", err)
			}
			if (result.Bounds != nil) != tc.wantBounds {
				t.Fatalf("bounds = %+v, wantBounds=%v", result.Bounds, tc.wantBounds)
			}
		})
	}
}

func TestOpenAIGrounderCachesSameFrameAndQuery(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		content := `{"found":true,"point":{"x":50,"y":40},"bounds":{"x":45,"y":35,"width":10,"height":10},"confidence":0.9}`
		_, _ = w.Write([]byte(chatResponse(content)))
	}))
	defer server.Close()
	g, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL, Model: "vision-test"})
	if err != nil {
		t.Fatal(err)
	}
	window := desktop.WindowInfo{Rect: desktop.Rect{Width: 1000, Height: 800}}
	img := testImage(100, 80)
	if _, err := g.Locate(context.Background(), Request{Query: "Launch button", Image: img, Window: window}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Locate(context.Background(), Request{Query: "Launch button", Image: img, Window: window}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("cache calls = %d want 1", calls)
	}
	if _, err := g.Locate(context.Background(), Request{Query: "Issues button", Image: img, Window: window}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("different query calls = %d want 2", calls)
	}
}

func TestOpenAIGrounderRequiresConfig(t *testing.T) {
	if _, err := NewOpenAI(OpenAIConfig{BaseURL: "not a url", Model: "m"}); err == nil {
		t.Fatal("expected invalid URL error")
	}
	if _, err := NewOpenAI(OpenAIConfig{BaseURL: "http://example.test"}); err == nil {
		t.Fatal("expected missing model error")
	}
	g, err := NewOpenAI(OpenAIConfig{BaseURL: "http://example.test", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Locate(context.Background(), Request{}); err == nil {
		t.Fatal("expected query validation error")
	}
}

func TestOpenAIGrounderAcceptsArrayPoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := `{"found":true,"point":[50,40],"confidence":0.92,"label":"Launch button"}`
		_, _ = w.Write([]byte(chatResponse(content)))
	}))
	defer server.Close()
	g, err := NewOpenAI(OpenAIConfig{BaseURL: server.URL, Model: "vision-test"})
	if err != nil {
		t.Fatal(err)
	}
	window := desktop.WindowInfo{
		ID:   "win",
		Rect: desktop.Rect{X: 100, Y: 50, Width: 1000, Height: 800},
	}
	result, err := g.Locate(context.Background(), Request{
		Query:  "Launch button",
		Image:  testImage(100, 80),
		Window: window,
	})
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if result.NormX != 500 || result.NormY != 500 {
		t.Fatalf("normalized point = (%d,%d), want (500,500)", result.NormX, result.NormY)
	}
}
