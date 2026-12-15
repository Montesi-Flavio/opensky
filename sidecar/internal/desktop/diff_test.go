package desktop

import (
	"image"
	"image/color"
	"testing"
)

func TestThumbnailFromImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 36))
	for y := 0; y < 36; y++ {
		for x := 0; x < 64; x++ {
			if x < 32 {
				img.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	thumb := ThumbnailFromImage(img)
	if thumb.Width != ThumbnailWidth || thumb.Height != ThumbnailHeight {
		t.Fatalf("thumbnail size = %dx%d", thumb.Width, thumb.Height)
	}
	if len(thumb.Gray) != ThumbnailWidth*ThumbnailHeight {
		t.Fatalf("gray len = %d", len(thumb.Gray))
	}
	if thumb.Gray[0] != 0 {
		t.Errorf("left cell gray = %d, want 0", thumb.Gray[0])
	}
	if thumb.Gray[ThumbnailWidth-1] != 255 {
		t.Errorf("right cell gray = %d, want 255", thumb.Gray[ThumbnailWidth-1])
	}

	if empty := ThumbnailFromImage(nil); empty.Width != 0 || empty.Height != 0 {
		t.Fatalf("nil image thumbnail = %+v", empty)
	}
	if empty := ThumbnailFromImage(image.NewRGBA(image.Rect(0, 0, 0, 0))); empty.Width != 0 {
		t.Fatalf("empty image thumbnail = %+v", empty)
	}
}

func makeThumb(width, height int, fill byte) Thumbnail {
	gray := make([]byte, width*height)
	for i := range gray {
		gray[i] = fill
	}
	return Thumbnail{Width: width, Height: height, Gray: gray}
}

func TestCompareThumbnails(t *testing.T) {
	base := makeThumb(10, 10, 100)
	same := makeThumb(10, 10, 100)
	if d := CompareThumbnails(base, same, DefaultDiffOptions()); d.Changed || d.Ratio != 0 {
		t.Fatalf("identical diff = %+v", d)
	}

	// One changed cell out of 100 is 1%, below a 5% threshold.
	small := makeThumb(10, 10, 100)
	small.Gray[0] = 200
	opts := DiffOptions{PixelThreshold: 12, ChangeThreshold: 0.05}
	if d := CompareThumbnails(base, small, opts); d.Changed || d.Ratio != 0.01 {
		t.Fatalf("small diff = %+v", d)
	}

	// Change a 3x3 block out of 100 -> 9%, above threshold.
	block := makeThumb(10, 10, 100)
	for y := 2; y < 5; y++ {
		for x := 3; x < 6; x++ {
			block.Gray[y*10+x] = 220
		}
	}
	d := CompareThumbnails(base, block, opts)
	if !d.Changed || d.Ratio != 0.09 {
		t.Fatalf("block diff = %+v", d)
	}
	if len(d.DirtyRects) != 1 {
		t.Fatalf("dirty rects = %+v, want 1", d.DirtyRects)
	}
	rect := d.DirtyRects[0]
	if rect.X != 300 || rect.Y != 200 || rect.Width != 300 || rect.Height != 300 {
		t.Fatalf("dirty rect = %+v, want {300 200 300 300}", rect)
	}

	// Size mismatch is always a change.
	mismatch := makeThumb(5, 5, 100)
	dm := CompareThumbnails(base, mismatch, opts)
	if !dm.Changed || dm.Ratio != 1 || len(dm.DirtyRects) != 1 {
		t.Fatalf("mismatch diff = %+v", dm)
	}

	// Pixel values under PixelThreshold are ignored.
	near := makeThumb(10, 10, 100)
	for i := range near.Gray {
		near.Gray[i] = 105
	}
	if d := CompareThumbnails(base, near, DefaultDiffOptions()); d.Changed {
		t.Fatalf("sub-threshold diff = %+v", d)
	}
}

func TestDefaultDiffDetectsSmallTextLikeChange(t *testing.T) {
	base := makeThumb(ThumbnailWidth, ThumbnailHeight, 100)
	small := makeThumb(ThumbnailWidth, ThumbnailHeight, 100)
	// Three cells changing by 16 gray levels model a small UI text change.
	for _, idx := range []int{0, 1, 2} {
		small.Gray[idx] = 116
	}
	if d := CompareThumbnails(base, small, DefaultDiffOptions()); !d.Changed {
		t.Fatalf("three-cell change not detected: %+v", d)
	}
	two := makeThumb(ThumbnailWidth, ThumbnailHeight, 100)
	two.Gray[0] = 116
	two.Gray[1] = 116
	if d := CompareThumbnails(base, two, DefaultDiffOptions()); d.Changed {
		t.Fatalf("two-cell change below ratio threshold should not trigger: %+v", d)
	}
}
