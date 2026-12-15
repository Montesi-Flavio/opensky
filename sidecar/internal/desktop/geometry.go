package desktop

import "math"

const (
	MaxNormalizedCoordinate = 1000
	virtualDesktopMax       = 65535
)

// NormalizeToWindowPixel maps a 0-1000 normalized coordinate to a pixel offset
// within a window of the given physical size.
func NormalizeToWindowPixel(norm, size int) int {
	if size <= 1 {
		return 0
	}
	if norm < 0 {
		norm = 0
	} else if norm > MaxNormalizedCoordinate {
		norm = MaxNormalizedCoordinate
	}
	return int(math.Round(float64(norm) * float64(size-1) / float64(MaxNormalizedCoordinate)))
}

// WindowToScreen maps normalized window-relative coordinates to screen pixels.
func WindowToScreen(rect Rect, normX, normY int) (int, int) {
	return rect.X + NormalizeToWindowPixel(normX, rect.Width),
		rect.Y + NormalizeToWindowPixel(normY, rect.Height)
}

// ScreenToVirtualDesktopAbs maps screen pixels to the 0-65535 absolute
// coordinate space used by SendInput with MOUSEEVENTF_VIRTUALDESK.
func ScreenToVirtualDesktopAbs(x, y, virtualLeft, virtualTop, virtualWidth, virtualHeight int) (int, int) {
	return virtualDesktopCoordinate(x-virtualLeft, virtualWidth),
		virtualDesktopCoordinate(y-virtualTop, virtualHeight)
}

func virtualDesktopCoordinate(offset, size int) int {
	if size <= 1 {
		return 0
	}
	if offset < 0 {
		offset = 0
	} else if offset > size-1 {
		offset = size - 1
	}
	return int(math.Round(float64(offset) * float64(virtualDesktopMax) / float64(size-1)))
}
