//go:build windows

package local

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"time"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
)

// WinRT identifiers, from the Windows SDK winrt headers
// (windows.media.ocr.h, windows.graphics.imaging.h,
// windows.security.cryptography.h, asyncinfo.h).
var (
	iidIOcrEngineStatics           = mustGUID("5bffa85a-3384-3540-9940-699120d428a8")
	iidISoftwareBitmapStatics      = mustGUID("df0385db-672f-4a9d-806e-c2442f343e86")
	iidICryptographicBufferStatics = mustGUID("320b7e22-3cb0-4cdf-8663-1d28910065eb")
	iidIAsyncInfo                  = mustGUID("00000036-0000-0000-c000-000000000046")
)

const (
	// Vtable slots; 0-5 are IUnknown and IInspectable.
	ocrStaticsMaxImageDimension = 6
	ocrStaticsTryCreateFromUser = 10
	ocrEngineRecognizeAsync     = 6
	ocrResultLines              = 6
	ocrLineWords                = 6
	ocrWordBoundingRect         = 6
	ocrWordText                 = 7
	vectorGetAt                 = 6
	vectorSize                  = 7
	asyncOpGetResults           = 8
	asyncInfoStatus             = 7
	asyncInfoCancel             = 9
	bitmapCreateCopyFromBuffer  = 9
	cryptoCreateFromByteArray   = 9

	bitmapPixelFormatBgra8 = 87
	asyncStarted           = 0
	asyncCompleted         = 1

	ocrTimeout = 5 * time.Second
)

// OCRGrounder finds visible text in the window screenshot with the OCR
// engine built into Windows (Windows.Media.Ocr), using the user's profile
// languages. It works for any app, including ones without accessibility,
// but only for text, not icons.
type OCRGrounder struct{}

func NewOCR() *OCRGrounder {
	return &OCRGrounder{}
}

func (*OCRGrounder) Name() string { return "windows-ocr" }

func (g *OCRGrounder) Locate(ctx context.Context, req grounding.Request) (grounding.Result, error) {
	places, err := g.places(ctx, req)
	if err != nil {
		return grounding.Result{}, err
	}
	if len(places) > 1 {
		return grounding.Result{}, ambiguous(ocrSource, req.Query, len(places))
	}
	return resultFor(ocrSource, places[0], req.Window.Rect), nil
}

const ocrSource = "on-screen text"

// places returns every best-matching place of the query in the screenshot.
func (g *OCRGrounder) places(ctx context.Context, req grounding.Request) ([]place, error) {
	if req.Image == nil {
		return nil, fmt.Errorf("%w: no screenshot to read", grounding.ErrNotFound)
	}
	window := req.Window.Rect
	if window.Width <= 0 || window.Height <= 0 {
		return nil, fmt.Errorf("%w: window has no geometry", grounding.ErrNotFound)
	}
	ctx, cancel := context.WithTimeout(ctx, ocrTimeout)
	defer cancel()
	var words []ocrWord
	if err := onCOMThread(ctx, func() error {
		var err error
		words, err = recognize(ctx, req.Image)
		return err
	}); err != nil {
		return nil, fmt.Errorf("windows ocr: %w", err)
	}
	bounds := req.Image.Bounds()
	// OCR boxes are in image pixels; the image spans the whole window.
	sx := float64(window.Width) / float64(bounds.Dx())
	sy := float64(window.Height) / float64(bounds.Dy())
	toDesktop := func(r ocrRect) desktop.Rect {
		x0 := window.X + int(math.Floor(float64(r.X)*sx))
		y0 := window.Y + int(math.Floor(float64(r.Y)*sy))
		x1 := window.X + int(math.Ceil(float64(r.X+r.Width)*sx))
		y1 := window.Y + int(math.Ceil(float64(r.Y+r.Height)*sy))
		return desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
	}
	return rankPlaces(ocrSource, req.Query, phraseCandidates(words, toDesktop), window, req.ROI, ocrThresholds)
}

// recognize runs Windows OCR on img and returns its words with boxes in img
// pixels.
func recognize(ctx context.Context, img image.Image) ([]ocrWord, error) {
	statics, err := activationFactory("Windows.Media.Ocr.OcrEngine", &iidIOcrEngineStatics)
	if err != nil {
		return nil, err
	}
	defer statics.release()
	var maxDim uint32
	if err := statics.call(ocrStaticsMaxImageDimension, uintptr(unsafe.Pointer(&maxDim))); err != nil || maxDim == 0 {
		maxDim = 2600
	}
	var engine *comObject
	if err := statics.call(ocrStaticsTryCreateFromUser, uintptr(unsafe.Pointer(&engine))); err != nil {
		return nil, fmt.Errorf("create OCR engine: %w", err)
	}
	if engine == nil {
		return nil, errors.New("no OCR language is installed for the user's languages")
	}
	defer engine.release()

	b := img.Bounds()
	var all []ocrWord
	for pass, scale := range ocrScales(b.Dx(), b.Dy(), int(maxDim)) {
		pixels, width, height := bgraPixels(img, scale)
		words, err := recognizePixels(ctx, engine, pixels, width, height)
		if err != nil {
			if pass == 0 {
				return nil, err
			}
			break
		}
		// Boxes come back in pass pixels; bring them to image pixels.
		for k := range words {
			r := words[k].rect
			words[k].rect = ocrRect{X: r.X / float32(scale), Y: r.Y / float32(scale), Width: r.Width / float32(scale), Height: r.Height / float32(scale)}
		}
		all = appendPass(all, words, pass*100000)
	}
	return all, nil
}

func recognizePixels(ctx context.Context, engine *comObject, pixels []byte, width, height int) ([]ocrWord, error) {
	bitmap, err := softwareBitmap(pixels, width, height)
	if err != nil {
		return nil, err
	}
	defer bitmap.release()
	var op *comObject
	if err := engine.call(ocrEngineRecognizeAsync, uintptr(unsafe.Pointer(bitmap)), uintptr(unsafe.Pointer(&op))); err != nil {
		return nil, fmt.Errorf("recognize: %w", err)
	}
	defer op.release()
	if err := awaitAsync(ctx, op); err != nil {
		return nil, err
	}
	var result *comObject
	if err := op.call(asyncOpGetResults, uintptr(unsafe.Pointer(&result))); err != nil || result == nil {
		return nil, fmt.Errorf("OCR result: %v", err)
	}
	defer result.release()
	return readWords(result)
}

// awaitAsync polls a WinRT async operation until it completes.
func awaitAsync(ctx context.Context, op *comObject) error {
	info, err := op.queryInterface(&iidIAsyncInfo)
	if err != nil {
		return fmt.Errorf("async info: %w", err)
	}
	defer info.release()
	for {
		var status int32
		if err := info.call(asyncInfoStatus, uintptr(unsafe.Pointer(&status))); err != nil {
			return fmt.Errorf("async status: %w", err)
		}
		switch status {
		case asyncStarted:
		case asyncCompleted:
			return nil
		default:
			return fmt.Errorf("OCR ended with status %d", status)
		}
		select {
		case <-ctx.Done():
			_ = info.call(asyncInfoCancel)
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func readWords(result *comObject) ([]ocrWord, error) {
	var lines *comObject
	if err := result.call(ocrResultLines, uintptr(unsafe.Pointer(&lines))); err != nil || lines == nil {
		return nil, fmt.Errorf("OCR lines: %v", err)
	}
	defer lines.release()
	var lineCount uint32
	if err := lines.call(vectorSize, uintptr(unsafe.Pointer(&lineCount))); err != nil {
		return nil, err
	}
	var out []ocrWord
	for li := uint32(0); li < lineCount; li++ {
		var line *comObject
		if err := lines.call(vectorGetAt, uintptr(li), uintptr(unsafe.Pointer(&line))); err != nil || line == nil {
			continue
		}
		var words *comObject
		if err := line.call(ocrLineWords, uintptr(unsafe.Pointer(&words))); err == nil && words != nil {
			var wordCount uint32
			_ = words.call(vectorSize, uintptr(unsafe.Pointer(&wordCount)))
			for wi := uint32(0); wi < wordCount; wi++ {
				var word *comObject
				if err := words.call(vectorGetAt, uintptr(wi), uintptr(unsafe.Pointer(&word))); err != nil || word == nil {
					continue
				}
				var rect ocrRect
				var text hstring
				if word.call(ocrWordBoundingRect, uintptr(unsafe.Pointer(&rect))) == nil &&
					word.call(ocrWordText, uintptr(unsafe.Pointer(&text))) == nil {
					out = append(out, ocrWord{line: int(li), text: text.String(), rect: rect})
				}
				text.free()
				word.release()
			}
			words.release()
		}
		line.release()
	}
	return out, nil
}

// softwareBitmap copies BGRA pixels into a WinRT SoftwareBitmap.
func softwareBitmap(pixels []byte, width, height int) (*comObject, error) {
	crypto, err := activationFactory("Windows.Security.Cryptography.CryptographicBuffer", &iidICryptographicBufferStatics)
	if err != nil {
		return nil, err
	}
	defer crypto.release()
	var buffer *comObject
	if err := crypto.call(cryptoCreateFromByteArray, uintptr(len(pixels)), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&buffer))); err != nil {
		return nil, fmt.Errorf("pixel buffer: %w", err)
	}
	defer buffer.release()
	statics, err := activationFactory("Windows.Graphics.Imaging.SoftwareBitmap", &iidISoftwareBitmapStatics)
	if err != nil {
		return nil, err
	}
	defer statics.release()
	var bitmap *comObject
	if err := statics.call(bitmapCreateCopyFromBuffer, uintptr(unsafe.Pointer(buffer)), bitmapPixelFormatBgra8, uintptr(width), uintptr(height), uintptr(unsafe.Pointer(&bitmap))); err != nil {
		return nil, fmt.Errorf("software bitmap: %w", err)
	}
	return bitmap, nil
}

// ocrTargets are the longest-side sizes, in pixels, a screenshot is resized
// to for the OCR passes. Windows OCR misses UI text under about 20 pixels
// tall, so a typical window is read once near its own size, for large text,
// and once enlarged, for small labels and text on colored buttons.
var ocrTargets = []float64{2560, 5120}

// ocrScales returns the resize factor of each OCR pass for a w x h image,
// never shrinking it and never exceeding the engine's maxDim; passes whose
// factors are within 15% of each other run once.
func ocrScales(w, h, maxDim int) []float64 {
	longest := float64(max(w, h))
	if longest <= 0 {
		return nil
	}
	var out []float64
	for _, target := range ocrTargets {
		scale := math.Max(1, target/longest)
		if maxDim > 0 && longest*scale > float64(maxDim) {
			scale = math.Max(1, float64(maxDim)/longest)
		}
		if len(out) > 0 && scale < out[len(out)-1]*1.15 {
			continue
		}
		out = append(out, scale)
	}
	return out
}

// bgraPixels converts img to opaque BGRA rows resized by scale (bilinear).
func bgraPixels(img image.Image, scale float64) ([]byte, int, int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	src := make([]float32, w*h*3)
	rgba, isRGBA := img.(*image.RGBA)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			if isRGBA {
				p := rgba.PixOffset(b.Min.X+x, b.Min.Y+y)
				src[i], src[i+1], src[i+2] = float32(rgba.Pix[p]), float32(rgba.Pix[p+1]), float32(rgba.Pix[p+2])
			} else {
				r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				src[i], src[i+1], src[i+2] = float32(r>>8), float32(g>>8), float32(bl>>8)
			}
		}
	}
	out := make([]byte, ow*oh*4)
	for y := 0; y < oh; y++ {
		fy := math.Max(0, (float64(y)+0.5)/scale-0.5)
		y0 := min(h-1, int(fy))
		y1 := min(h-1, y0+1)
		wy := float32(fy - float64(y0))
		for x := 0; x < ow; x++ {
			fx := math.Max(0, (float64(x)+0.5)/scale-0.5)
			x0 := min(w-1, int(fx))
			x1 := min(w-1, x0+1)
			wx := float32(fx - float64(x0))
			var c [3]float32
			for k := 0; k < 3; k++ {
				top := src[(y0*w+x0)*3+k]*(1-wx) + src[(y0*w+x1)*3+k]*wx
				bottom := src[(y1*w+x0)*3+k]*(1-wx) + src[(y1*w+x1)*3+k]*wx
				c[k] = top*(1-wy) + bottom*wy
			}
			i := (y*ow + x) * 4
			out[i], out[i+1], out[i+2], out[i+3] = byte(c[2]+0.5), byte(c[1]+0.5), byte(c[0]+0.5), 0xFF
		}
	}
	return out, ow, oh
}
