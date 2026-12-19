package media

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestFitJPEGToBase64Limit(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 160; x++ {
			v := uint32(x*2654435761 + y*2246822519)
			v = (v ^ (v >> 15)) * 3266489917
			img.SetRGBA(x, y, color.RGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode fixture: %v", err)
	}
	original := buf.Bytes()
	same, err := FitJPEGToBase64Limit(original, 1<<20)
	if err != nil {
		t.Fatalf("fits unchanged: %v", err)
	}
	if !bytes.Equal(same, original) {
		t.Fatal("jpeg within limit must be returned unchanged")
	}
	const limit = 4096
	fitted, err := FitJPEGToBase64Limit(original, limit)
	if err != nil {
		t.Fatalf("fit: %v", err)
	}
	if base64.StdEncoding.EncodedLen(len(fitted)) > limit {
		t.Fatalf("fitted payload exceeds limit: %d", base64.StdEncoding.EncodedLen(len(fitted)))
	}
	if _, err := jpeg.Decode(bytes.NewReader(fitted)); err != nil {
		t.Fatalf("fitted payload is not decodable: %v", err)
	}
	if _, err := FitJPEGToBase64Limit(nil, limit); err == nil {
		t.Fatal("empty jpeg should error")
	}
	if _, err := FitJPEGToBase64Limit([]byte("not a jpeg"), 1); err == nil {
		t.Fatal("invalid oversized jpeg should error")
	}
}
