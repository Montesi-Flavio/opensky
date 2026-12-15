package store

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func testImage(width, height int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 40) % 255),
				G: uint8((y * 60) % 255),
				B: 128,
				A: 255,
			})
		}
	}
	return img
}

func TestFileFrameStoreSaveResolveAndScale(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "frames")
	store, err := NewFileFrameStore(FileFrameStoreOptions{
		Dir:          dir,
		MaxDimension: 2,
		JPEGQuality:  90,
	})
	if err != nil {
		t.Fatalf("NewFileFrameStore(): %v", err)
	}

	frame, err := store.Save(FrameMeta{WindowID: "win-1", Scale: 1.5}, testImage(4, 2))
	if err != nil {
		t.Fatalf("Save(): %v", err)
	}
	if frame.ID != "f_1" || frame.WindowID != "win-1" || frame.MimeType != "image/jpeg" {
		t.Fatalf("unexpected frame metadata: %+v", frame)
	}
	if frame.Width != 2 || frame.Height != 1 {
		t.Fatalf("scaled size = %dx%d, want 2x1", frame.Width, frame.Height)
	}
	if frame.Scale != 1.5 || len(frame.Hash) != 64 {
		t.Fatalf("unexpected scale/hash: %+v", frame)
	}
	if frame.Path == "" || !filepath.IsAbs(frame.Path) {
		t.Fatalf("frame path should be absolute: %q", frame.Path)
	}

	f, err := os.Open(frame.Path)
	if err != nil {
		t.Fatalf("open saved frame: %v", err)
	}
	decoded, err := jpeg.Decode(f)
	_ = f.Close()
	if err != nil {
		t.Fatalf("decode saved frame: %v", err)
	}
	if decoded.Bounds().Dx() != 2 || decoded.Bounds().Dy() != 1 {
		t.Fatalf("saved JPEG size = %dx%d, want 2x1", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}

	resolved, err := store.Resolve("f_1")
	if err != nil {
		t.Fatalf("Resolve(): %v", err)
	}
	if resolved != frame {
		t.Fatalf("Resolve() = %+v, want %+v", resolved, frame)
	}

	second, err := store.Save(FrameMeta{WindowID: "win-2"}, testImage(3, 3))
	if err != nil {
		t.Fatalf("second Save(): %v", err)
	}
	if second.ID != "f_2" {
		t.Fatalf("second frame ID = %q, want f_2", second.ID)
	}
	if second.Width != 2 || second.Height != 2 {
		t.Fatalf("second scaled size = %dx%d, want 2x2", second.Width, second.Height)
	}
}

func TestFileFrameStoreNoScalingNeeded(t *testing.T) {
	store, err := NewFileFrameStore(FileFrameStoreOptions{
		Dir:          filepath.Join(t.TempDir(), "frames"),
		MaxDimension: 10,
	})
	if err != nil {
		t.Fatalf("NewFileFrameStore(): %v", err)
	}
	frame, err := store.Save(FrameMeta{WindowID: "win"}, testImage(4, 2))
	if err != nil {
		t.Fatalf("Save(): %v", err)
	}
	if frame.Width != 4 || frame.Height != 2 {
		t.Fatalf("frame size = %dx%d, want 4x2", frame.Width, frame.Height)
	}
}

func TestFileFrameStoreValidation(t *testing.T) {
	if _, err := NewFileFrameStore(FileFrameStoreOptions{Dir: "   "}); err == nil {
		t.Fatal("expected error for empty directory")
	}

	store, err := NewFileFrameStore(FileFrameStoreOptions{Dir: filepath.Join(t.TempDir(), "frames")})
	if err != nil {
		t.Fatalf("NewFileFrameStore(): %v", err)
	}
	if _, err := store.Save(FrameMeta{}, nil); err == nil {
		t.Fatal("expected error for nil image")
	}
	if _, err := store.Save(FrameMeta{}, image.NewRGBA(image.Rect(0, 0, 0, 0))); err == nil {
		t.Fatal("expected error for empty image")
	}
	if _, err := store.Resolve("f_missing"); err == nil {
		t.Fatal("expected error for unknown frame")
	}
}
