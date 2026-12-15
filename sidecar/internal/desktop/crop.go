package desktop

import (
	"image"
	"image/draw"
)

// CropNormalized crops a normalized 0-1000 rectangular region out of img.
func CropNormalized(img image.Image, x, y, width, height int) image.Image {
	if img == nil || width <= 0 || height <= 0 {
		return nil
	}
	bounds := img.Bounds()
	imgWidth, imgHeight := bounds.Dx(), bounds.Dy()
	if imgWidth <= 0 || imgHeight <= 0 {
		return nil
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x > MaxNormalizedCoordinate {
		x = MaxNormalizedCoordinate
	}
	if y > MaxNormalizedCoordinate {
		y = MaxNormalizedCoordinate
	}
	if x+width > MaxNormalizedCoordinate {
		width = MaxNormalizedCoordinate - x
	}
	if y+height > MaxNormalizedCoordinate {
		height = MaxNormalizedCoordinate - y
	}
	if width <= 0 || height <= 0 {
		return nil
	}

	x0 := bounds.Min.X + x*imgWidth/MaxNormalizedCoordinate
	y0 := bounds.Min.Y + y*imgHeight/MaxNormalizedCoordinate
	x1 := bounds.Min.X + (x+width)*imgWidth/MaxNormalizedCoordinate
	y1 := bounds.Min.Y + (y+height)*imgHeight/MaxNormalizedCoordinate
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	if x0 >= bounds.Max.X {
		x0 = bounds.Max.X - 1
	}
	if y0 >= bounds.Max.Y {
		y0 = bounds.Max.Y - 1
	}
	if x1 > bounds.Max.X {
		x1 = bounds.Max.X
	}
	if y1 > bounds.Max.Y {
		y1 = bounds.Max.Y
	}
	if x1 <= x0 || y1 <= y0 {
		return nil
	}

	dst := image.NewRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	draw.Draw(dst, dst.Bounds(), img, image.Pt(x0, y0), draw.Src)
	return dst
}
