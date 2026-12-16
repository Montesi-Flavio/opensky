//go:build linux

package linux

import (
	"errors"
	"fmt"
	"image"
	"math/bits"
)

// x11ImageToRGBA converts an X11 ZPixmap image buffer into an opaque RGBA
// image using the visual's channel masks.
func x11ImageToRGBA(data []byte, width, height, bytesPerPixel, stride int, redMask, greenMask, blueMask uint32) (*image.RGBA, error) {
	if width <= 0 || height <= 0 || bytesPerPixel <= 0 || bytesPerPixel > 4 {
		return nil, errors.New("invalid image dimensions or pixel size")
	}
	if stride < width*bytesPerPixel {
		stride = width * bytesPerPixel
	}
	if len(data) < stride*height {
		return nil, fmt.Errorf("pixel buffer too small: got %d bytes, need %d", len(data), stride*height)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		row := y * stride
		dstRow := y * img.Stride
		for x := 0; x < width; x++ {
			off := row + x*bytesPerPixel
			var value uint32
			for i := 0; i < bytesPerPixel; i++ {
				value |= uint32(data[off+i]) << (8 * i)
			}
			dst := dstRow + x*4
			img.Pix[dst] = channelValue(value, redMask)
			img.Pix[dst+1] = channelValue(value, greenMask)
			img.Pix[dst+2] = channelValue(value, blueMask)
			img.Pix[dst+3] = 255
		}
	}
	return img, nil
}

func channelValue(pixel, mask uint32) byte {
	if mask == 0 {
		return 0
	}
	shift := bits.TrailingZeros32(mask)
	width := bits.OnesCount32(mask)
	if width <= 0 {
		return 0
	}
	value := (pixel & mask) >> shift
	maxValue := uint32(1)<<width - 1
	if width >= 8 {
		return byte(value >> (width - 8))
	}
	return byte((value*255 + maxValue/2) / maxValue)
}
