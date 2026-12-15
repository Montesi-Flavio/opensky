package desktop

import "image"

const (
	ThumbnailWidth         = 32
	ThumbnailHeight        = 18
	DefaultPixelThreshold  = 12
	DefaultChangeThreshold = 0.001
)

type Thumbnail struct {
	Width  int
	Height int
	Gray   []byte
}

type DiffOptions struct {
	PixelThreshold  int
	ChangeThreshold float64
}

func DefaultDiffOptions() DiffOptions {
	return DiffOptions{
		PixelThreshold:  DefaultPixelThreshold,
		ChangeThreshold: DefaultChangeThreshold,
	}
}

type DirtyRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type DiffResult struct {
	Changed    bool
	Ratio      float64
	DirtyRects []DirtyRect
}

// ThumbnailFromImage builds a fixed-size grayscale thumbnail by averaging each
// grid cell's luminance.
func ThumbnailFromImage(img image.Image) Thumbnail {
	if img == nil {
		return Thumbnail{}
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return Thumbnail{}
	}

	thumb := Thumbnail{
		Width:  ThumbnailWidth,
		Height: ThumbnailHeight,
		Gray:   make([]byte, ThumbnailWidth*ThumbnailHeight),
	}
	for ty := 0; ty < ThumbnailHeight; ty++ {
		y0 := bounds.Min.Y + ty*height/ThumbnailHeight
		y1 := bounds.Min.Y + (ty+1)*height/ThumbnailHeight
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for tx := 0; tx < ThumbnailWidth; tx++ {
			x0 := bounds.Min.X + tx*width/ThumbnailWidth
			x1 := bounds.Min.X + (tx+1)*width/ThumbnailWidth
			if x1 <= x0 {
				x1 = x0 + 1
			}
			sum, count := 0, 0
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					sum += pixelGray(img, x, y)
					count++
				}
			}
			if count > 0 {
				thumb.Gray[ty*ThumbnailWidth+tx] = byte(sum / count)
			}
		}
	}
	return thumb
}

func pixelGray(img image.Image, x, y int) int {
	if rgba, ok := img.(*image.RGBA); ok {
		if !image.Pt(x, y).In(rgba.Rect) {
			return 0
		}
		offset := rgba.PixOffset(x, y)
		r := int(rgba.Pix[offset])
		g := int(rgba.Pix[offset+1])
		b := int(rgba.Pix[offset+2])
		return (299*r + 587*g + 114*b) / 1000
	}
	r, g, b, _ := img.At(x, y).RGBA()
	rr, gg, bb := int(r>>8), int(g>>8), int(b>>8)
	return (299*rr + 587*gg + 114*bb) / 1000
}

func CompareThumbnails(prev, next Thumbnail, opts DiffOptions) DiffResult {
	if opts.PixelThreshold <= 0 {
		opts.PixelThreshold = DefaultPixelThreshold
	}
	if opts.ChangeThreshold <= 0 {
		opts.ChangeThreshold = DefaultChangeThreshold
	}
	if prev.Width <= 0 || prev.Height <= 0 || next.Width <= 0 || next.Height <= 0 ||
		prev.Width != next.Width || prev.Height != next.Height ||
		len(prev.Gray) != prev.Width*prev.Height || len(next.Gray) != next.Width*next.Height {
		return DiffResult{
			Changed:    true,
			Ratio:      1,
			DirtyRects: []DirtyRect{{X: 0, Y: 0, Width: 1000, Height: 1000}},
		}
	}

	total := prev.Width * prev.Height
	changedGrid := make([]bool, total)
	changedCount := 0
	for i := 0; i < total; i++ {
		diff := int(prev.Gray[i]) - int(next.Gray[i])
		if diff < 0 {
			diff = -diff
		}
		if diff > opts.PixelThreshold {
			changedGrid[i] = true
			changedCount++
		}
	}
	ratio := float64(changedCount) / float64(total)
	if ratio < opts.ChangeThreshold {
		return DiffResult{Ratio: ratio}
	}
	return DiffResult{
		Changed:    true,
		Ratio:      ratio,
		DirtyRects: collectDirtyRects(changedGrid, prev.Width, prev.Height),
	}
}

func collectDirtyRects(grid []bool, width, height int) []DirtyRect {
	visited := make([]bool, len(grid))
	var rects []DirtyRect
	queue := make([]int, 0)
	for idx := range grid {
		if !grid[idx] || visited[idx] {
			continue
		}
		visited[idx] = true
		queue = queue[:0]
		queue = append(queue, idx)
		minX, maxX, minY, maxY := width, -1, height, -1
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			x := cur % width
			y := cur / width
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
			neighbors := [][2]int{{x - 1, y}, {x + 1, y}, {x, y - 1}, {x, y + 1}}
			for _, n := range neighbors {
				nx, ny := n[0], n[1]
				if nx < 0 || nx >= width || ny < 0 || ny >= height {
					continue
				}
				ni := ny*width + nx
				if grid[ni] && !visited[ni] {
					visited[ni] = true
					queue = append(queue, ni)
				}
			}
		}
		x0 := minX * 1000 / width
		y0 := minY * 1000 / height
		x1 := (maxX + 1) * 1000 / width
		y1 := (maxY + 1) * 1000 / height
		if x1 > 1000 {
			x1 = 1000
		}
		if y1 > 1000 {
			y1 = 1000
		}
		if x1-x0 < 1 {
			x1 = x0 + 1
		}
		if y1-y0 < 1 {
			y1 = y0 + 1
		}
		rects = append(rects, DirtyRect{
			X:      x0,
			Y:      y0,
			Width:  x1 - x0,
			Height: y1 - y0,
		})
	}
	return rects
}
