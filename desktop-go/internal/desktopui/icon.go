package desktopui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

// ProbeIconPNG returns a small circular tray icon for the Phase 0 host probe.
func ProbeIconPNG() ([]byte, error) {
	const size = 32
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	center := float32(size) / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float32(x) + 0.5 - center
			dy := float32(y) + 0.5 - center
			if dx*dx+dy*dy <= 13*13 {
				img.SetRGBA(x, y, color.RGBA{R: 56, G: 189, B: 248, A: 255})
			} else if dx*dx+dy*dy <= 15*15 {
				img.SetRGBA(x, y, color.RGBA{R: 17, G: 24, B: 39, A: 190})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
