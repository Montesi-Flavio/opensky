package desktop

import (
	"image"
	"image/color"
	"testing"
)

func TestCropNormalized(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			r := uint8(0)
			if x >= 50 {
				r = 200
			}
			g := uint8(0)
			if y >= 50 {
				g = 150
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: 50, A: 255})
		}
	}

	crop := CropNormalized(img, 0, 0, 500, 500)
	if crop == nil {
		t.Fatal("crop is nil")
	}
	if crop.Bounds().Dx() != 50 || crop.Bounds().Dy() != 50 {
		t.Fatalf("crop size = %dx%d, want 50x50", crop.Bounds().Dx(), crop.Bounds().Dy())
	}
	c := color.RGBAModel.Convert(crop.At(10, 10)).(color.RGBA)
	if c.R != 0 || c.G != 0 || c.B != 50 {
		t.Fatalf("top-left crop pixel = %+v", c)
	}

	crop2 := CropNormalized(img, 500, 500, 500, 500)
	if crop2 == nil || crop2.Bounds().Dx() != 50 || crop2.Bounds().Dy() != 50 {
		t.Fatalf("unexpected bottom-right crop: %v", crop2)
	}
	c = color.RGBAModel.Convert(crop2.At(10, 10)).(color.RGBA)
	if c.R != 200 || c.G != 150 || c.B != 50 {
		t.Fatalf("bottom-right crop pixel = %+v", c)
	}

	if CropNormalized(nil, 0, 0, 100, 100) != nil {
		t.Fatal("nil image should return nil")
	}
	if CropNormalized(img, 0, 0, 0, 100) != nil {
		t.Fatal("zero width should return nil")
	}
	if CropNormalized(img, 900, 900, 500, 500) == nil {
		t.Fatal("partially out-of-range region should clamp")
	}
}
