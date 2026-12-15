package windows

import (
	"errors"
	"fmt"
	"image"
)

// bgraToRGBA converts a top-down 32-bit BGRA pixel buffer (as returned by
// GetDIBits with a negative biHeight) into an opaque RGBA image.
func bgraToRGBA(pixels []byte, width, height int) (*image.RGBA, error) {
	if width <= 0 || height <= 0 {
		return nil, errors.New("invalid image dimensions")
	}
	required := width * height * 4
	if len(pixels) < required {
		return nil, fmt.Errorf("pixel buffer too small: got %d bytes, need %d", len(pixels), required)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		srcRow := y * width * 4
		dstRow := y * img.Stride
		for x := 0; x < width; x++ {
			src := srcRow + x*4
			dst := dstRow + x*4
			img.Pix[dst] = pixels[src+2]   // R
			img.Pix[dst+1] = pixels[src+1] // G
			img.Pix[dst+2] = pixels[src]   // B
			img.Pix[dst+3] = 255           // A (screen captures are opaque)
		}
	}
	return img, nil
}
