package windows

import "testing"

func TestBGRAtoRGBA(t *testing.T) {
	// Two pixels: BGRA(1,2,3,0), BGRA(4,5,6,7).
	pixels := []byte{1, 2, 3, 0, 4, 5, 6, 7}
	img, err := bgraToRGBA(pixels, 2, 1)
	if err != nil {
		t.Fatalf("bgraToRGBA(): %v", err)
	}
	if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 {
		t.Fatalf("unexpected bounds: %v", img.Bounds())
	}
	c0 := img.RGBAAt(0, 0)
	if c0.R != 3 || c0.G != 2 || c0.B != 1 || c0.A != 255 {
		t.Fatalf("pixel 0 = %+v, want RGBA(3,2,1,255)", c0)
	}
	c1 := img.RGBAAt(1, 0)
	if c1.R != 6 || c1.G != 5 || c1.B != 4 || c1.A != 255 {
		t.Fatalf("pixel 1 = %+v, want RGBA(6,5,4,255)", c1)
	}
}

func TestBGRAtoRGBAValidation(t *testing.T) {
	if _, err := bgraToRGBA(nil, 0, 1); err == nil {
		t.Fatal("expected error for zero width")
	}
	if _, err := bgraToRGBA([]byte{1, 2, 3, 4}, 2, 1); err == nil {
		t.Fatal("expected error for short pixel buffer")
	}
}
