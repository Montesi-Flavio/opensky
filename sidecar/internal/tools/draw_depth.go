package tools

import (
	"fmt"
	"math"
)

// A figure with depth is drawn as a solid: every shape of the front goes back
// to the upper right, and only the edges in sight are drawn. Models get this
// wrong when they work the lines out themselves.

const (
	depthRight, depthUp = 0.8, 0.4 // shift of the back for one unit of depth
	depthRaySteps       = 120
	depthEdgeSamples    = 160 // per shape
	depthCorner         = 0.5 // turn, in radians, from which a vertex is a corner
)

// solidEdges returns the edges behind the figure that can be seen. It is empty
// when no stroke encloses a shape.
func solidEdges(figure [][]drawPoint, depth float64) [][]drawPoint {
	var shapes [][]drawPoint
	size := 0.0
	for _, stroke := range figure {
		if len(stroke) > 2 {
			shapes = append(shapes, stroke)
			for _, p := range stroke {
				size = math.Max(size, math.Hypot(p.X-stroke[0].X, p.Y-stroke[0].Y))
			}
		}
	}
	if size == 0 {
		return nil
	}
	back := func(p drawPoint, z float64) drawPoint {
		return drawPoint{p.X + z*depthRight, p.Y - z*depthUp}
	}
	// What is at p, z deep, is hidden if the way to the viewer goes through a shape.
	visible := func(p drawPoint, z float64) bool {
		for k := 1; k <= depthRaySteps; k++ {
			q := back(p, z*float64(k)/depthRaySteps)
			for _, shape := range shapes {
				if wellInside(shape, q, size/1000) {
					return false
				}
			}
		}
		return true
	}

	var out [][]drawPoint
	seen := map[string]bool{}
	add := func(line []drawPoint) {
		a, b := line[0], line[len(line)-1]
		key := fmt.Sprintf("%.0f,%.0f,%.0f,%.0f,%d", a.X/size*200, a.Y/size*200, b.X/size*200, b.Y/size*200, len(line))
		if len(line) > 1 && lineLength(line) > size/50 && !seen[key] {
			seen[key] = true
			out = append(out, line)
		}
	}
	for _, shape := range shapes {
		n := len(shape)
		closed := math.Hypot(shape[0].X-shape[n-1].X, shape[0].Y-shape[n-1].Y) < size/1000
		// The outline of the back.
		step := lineLength(shape) / depthEdgeSamples
		var run, first []drawPoint
		for i := 0; i < n-1; i++ {
			a, b := shape[i], shape[i+1]
			parts := max(1, int(math.Ceil(math.Hypot(b.X-a.X, b.Y-a.Y)/math.Max(step, 1e-9))))
			at := func(k int) drawPoint {
				t := float64(k) / float64(parts)
				return drawPoint{a.X + (b.X-a.X)*t, a.Y + (b.Y-a.Y)*t}
			}
			for k := 0; k < parts; k++ {
				from, to := at(k), at(k+1)
				if !visible(drawPoint{(from.X + to.X) / 2, (from.Y + to.Y) / 2}, depth) {
					if len(run) > 0 && closed && run[0] == back(shape[0], depth) {
						first = run // may go on from the last one
					} else if len(run) > 0 {
						add(run)
					}
					run = nil
					continue
				}
				if len(run) == 0 {
					run = append(run, back(from, depth))
				} else if k > 0 && len(run) > 1 {
					run = run[:len(run)-1] // same edge: move its end
				}
				run = append(run, back(to, depth))
			}
		}
		if len(run) > 0 && len(first) > 0 {
			run, first = append(run, first[1:]...), nil
		}
		for _, line := range [][]drawPoint{first, run} {
			if len(line) > 0 {
				add(line)
			}
		}
		// The edges from the front to the back: at corners, and where a round
		// shape turns out of sight.
		for i := 0; i < n; i++ {
			if closed && i == n-1 {
				break
			}
			if !closed && (i == 0 || i == n-1) || isDepthEdge(shape[(i-1+n)%n], shape[i], shape[(i+1)%n], closed && i == 0, shape[max(n-2, 0)]) {
				const parts = 40
				start := -1
				for k := 0; k <= parts; k++ {
					if k < parts && visible(shape[i], depth*(float64(k)+0.5)/parts) {
						if start < 0 {
							start = k
						}
					} else if start >= 0 {
						add([]drawPoint{back(shape[i], depth*float64(start)/parts), back(shape[i], depth*float64(k)/parts)})
						start = -1
					}
				}
			}
		}
	}
	return out
}

// isDepthEdge reports whether the outline turns at p sharply, or away from the
// direction of the depth. The first point of a closed shape comes after its
// last but one.
func isDepthEdge(before, p, after drawPoint, first bool, lastButOne drawPoint) bool {
	if first {
		before = lastButOne
	}
	in, out := drawPoint{p.X - before.X, p.Y - before.Y}, drawPoint{after.X - p.X, after.Y - p.Y}
	turn := math.Abs(math.Atan2(in.X*out.Y-in.Y*out.X, in.X*out.X+in.Y*out.Y))
	side := func(v drawPoint) bool { return v.X*-depthUp-v.Y*depthRight > 0 }
	return turn > depthCorner || side(in) != side(out)
}

// wellInside reports whether q is inside the shape and farther than margin from
// its outline.
func wellInside(shape []drawPoint, q drawPoint, margin float64) bool {
	inside := false
	for i, j := 0, len(shape)-1; i < len(shape); j, i = i, i+1 {
		a, b := shape[i], shape[j]
		if (a.Y > q.Y) != (b.Y > q.Y) && q.X < (b.X-a.X)*(q.Y-a.Y)/(b.Y-a.Y)+a.X {
			inside = !inside
		}
	}
	if !inside {
		return false
	}
	for i, j := 0, len(shape)-1; i < len(shape); j, i = i, i+1 {
		a, b := shape[i], shape[j]
		dx, dy := b.X-a.X, b.Y-a.Y
		t := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			t = math.Min(1, math.Max(0, ((q.X-a.X)*dx+(q.Y-a.Y)*dy)/l))
		}
		if math.Hypot(q.X-a.X-t*dx, q.Y-a.Y-t*dy) <= margin {
			return false
		}
	}
	return true
}

func lineLength(line []drawPoint) float64 {
	total := 0.0
	for i := 1; i < len(line); i++ {
		total += math.Hypot(line[i].X-line[i-1].X, line[i].Y-line[i-1].Y)
	}
	return total
}
