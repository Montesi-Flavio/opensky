package desktop

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func writeFixturePNG(t *testing.T, path string, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1280, 758))
	for y := 0; y < 758; y++ {
		for x := 0; x < 1280; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFixtureBridgeClicksAndScroll(t *testing.T) {
	dir := t.TempDir()
	writeFixturePNG(t, filepath.Join(dir, "top.png"), color.RGBA{R: 10, G: 20, B: 30, A: 255})
	writeFixturePNG(t, filepath.Join(dir, "bottom.png"), color.RGBA{R: 200, G: 20, B: 30, A: 255})

	var mu sync.Mutex
	var events []map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ev map[string]string
		if err := json.NewDecoder(r.Body).Decode(&ev); err == nil {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv("ICODE_DIVE_FIXTURE_TOP_IMAGE", filepath.Join(dir, "top.png"))
	t.Setenv("ICODE_DIVE_FIXTURE_BOTTOM_IMAGE", filepath.Join(dir, "bottom.png"))
	t.Setenv("ICODE_DIVE_FIXTURE_EVENT_URL", server.URL)

	bridge, err := NewFixtureBridge()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	window, err := bridge.ActiveWindow(ctx)
	if err != nil || window.Title != "iCode Dive Fixture" {
		t.Fatalf("ActiveWindow: %+v err=%v", window, err)
	}
	if _, err := bridge.Execute(ctx, Action{Type: "scroll", Direction: "down", Amount: 3}); err != nil {
		t.Fatalf("scroll: %v", err)
	}
	capture, err := bridge.Capture(ctx, CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := capture.Image.At(5, 5).RGBA(); r>>8 != 200 {
		t.Fatalf("scrolled capture did not show bottom image: r=%d", r>>8)
	}
	// Launch box is x 560..720, y 320..368 after scrolling.
	if _, err := bridge.Execute(ctx, Action{Type: "click", NormX: 640 * 1000 / 1280, NormY: 344 * 1000 / 758}); err != nil {
		t.Fatalf("click launch: %v", err)
	}
	// Issues button box is x 1124..1256, y 24..68 in window pixels.
	if _, err := bridge.Execute(ctx, Action{Type: "click", NormX: 1190 * 1000 / 1280, NormY: 45 * 1000 / 758}); err != nil {
		t.Fatalf("click issues: %v", err)
	}
	mu.Lock()
	got := append([]map[string]string(nil), events...)
	mu.Unlock()
	if len(got) != 2 || got[0]["type"] != "click" || got[0]["id"] != "launch" || got[1]["id"] != "issues" {
		t.Fatalf("fixture events = %+v", got)
	}
}
