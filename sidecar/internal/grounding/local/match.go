// Package local grounds target queries without a vision model: by the
// accessibility names Windows UI Automation reports for the active window's
// controls, and by the words Windows OCR reads in its screenshot. Both run on
// this machine, cost nothing and send nothing anywhere. They find controls by
// their visible text, so they complement, not replace, a vision model for
// unlabeled icons.
package local

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
)

// thresholds are the weakest matches a grounder acts on, for controls the
// user can act on and for anything else.
type thresholds struct {
	interactive, other float64
}

var (
	// uiaThresholds accept a button or link whose name is mostly the query
	// ("pause Pausa", an icon ligature plus the label) but not one where the
	// query is a small part ("Riprendi · In pausa dalle 17:01" is the resume
	// button), and only a near-exact name for static elements, so "Pausa"
	// never lands on a small "In pausa" status icon.
	uiaThresholds = thresholds{interactive: 0.65, other: 0.8}
	// ocrThresholds: OCR splits and merges labels, so only a near-exact
	// line is trusted.
	ocrThresholds = thresholds{interactive: 0.7, other: 0.7}
)

const (
	// ocrMaxPhraseWords bounds the word spans matched against a query.
	ocrMaxPhraseWords = 6
)

// candidate is one labeled area found on screen.
type candidate struct {
	text        string
	bounds      desktop.Rect // desktop pixels
	interactive bool         // a control the user can act on (button, link, …)
	// line is the whole OCR line a word span was taken from; a span that is
	// only part of a line scores no better than the line as a whole, so
	// "Pausa" does not match the heading "PAUSA EFFETTUATA" as if exact.
	line string
}

// roleWords are generic words a model adds to a label ("Save button",
// "pulsante Pausa") that never appear in the control's own text.
var roleWords = map[string]bool{
	"button": true, "btn": true, "icon": true, "link": true, "tab": true, "menu": true,
	"item": true, "field": true, "checkbox": true, "option": true, "the": true,
	"pulsante": true, "bottone": true, "tasto": true, "icona": true, "collegamento": true,
	"scheda": true, "campo": true, "voce": true, "il": true, "la": true,
	"botón": true, "boton": true, "icono": true, "enlace": true, "pestaña": true, "el": true,
	"按钮": true, "图标": true, "链接": true,
}

// normalizeLabel lowercases s and keeps letters and digits, so punctuation,
// icons and spacing differences do not matter.
func normalizeLabel(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		} else {
			space = true
		}
	}
	return b.String()
}

// normalizeQuery is normalizeLabel without role words, unless the query is
// nothing but role words.
func normalizeQuery(q string) string {
	words := strings.Fields(normalizeLabel(q))
	kept := words[:0:0]
	for _, w := range words {
		if !roleWords[w] {
			kept = append(kept, w)
		}
	}
	if len(kept) == 0 {
		kept = words
	}
	return strings.Join(kept, " ")
}

// scoreLabel rates how well a control's text matches the query: 1 for the
// same text, less for word-level containment either way or a prefix.
func scoreLabel(query, text string) float64 {
	q, t := query, normalizeLabel(text)
	if q == "" || t == "" {
		return 0
	}
	if t == q {
		return 1
	}
	if strings.Contains(" "+t+" ", " "+q+" ") {
		// The query is a whole-word part of a longer label.
		return 0.8 - 0.2*float64(len(t)-len(q))/float64(len(t))
	}
	if len([]rune(t)) >= 3 && strings.Contains(" "+q+" ", " "+t+" ") {
		// The label is a whole-word part of a longer query.
		return 0.7 - 0.2*float64(len(q)-len(t))/float64(len(q))
	}
	if len([]rune(q)) >= 3 && strings.HasPrefix(t, q) {
		return 0.55
	}
	return 0
}

// place is one spot on screen matching a query, with its match score.
type place struct {
	candidate
	score float64
}

// rankPlaces returns the best-matching places for query inside the window
// (and the ROI, when given). Overlapping candidates are one place on screen,
// so a button and its own text count once. All returned places share the top
// score; ErrNotFound when nothing passes the thresholds.
func rankPlaces(source, query string, candidates []candidate, window desktop.Rect, roi *desktop.Rect, limits thresholds) ([]place, error) {
	q := normalizeQuery(query)
	if q == "" {
		return nil, fmt.Errorf("%w: empty query", grounding.ErrNotFound)
	}
	var best []place
	bestScore := 0.0
	for _, c := range candidates {
		if c.bounds.Width <= 0 || c.bounds.Height <= 0 {
			continue
		}
		cx, cy := center(c.bounds)
		if !contains(window, cx, cy) || (roi != nil && !contains(*roi, cx, cy)) {
			continue
		}
		s := scoreLabel(q, c.text)
		if c.line != "" && normalizeLabel(c.line) != normalizeLabel(c.text) {
			s = min(s, scoreLabel(q, c.line))
		}
		if (c.interactive && s < limits.interactive) || (!c.interactive && s < limits.other) {
			continue
		}
		if c.interactive {
			s += 0.05
		}
		switch {
		case s > bestScore+1e-9:
			bestScore = s
			best = append(best[:0], place{c, s})
		case s > bestScore-1e-9:
			best = append(best, place{c, s})
		}
	}
	if len(best) == 0 {
		return nil, fmt.Errorf("%w: no %s matches %q", grounding.ErrNotFound, source, query)
	}
	var places []place
	for _, s := range best {
		merged := false
		for i, p := range places {
			sx, sy := center(s.bounds)
			px, py := center(p.bounds)
			if contains(p.bounds, sx, sy) || contains(s.bounds, px, py) {
				if (s.interactive && !p.interactive) || (s.interactive == p.interactive && area(s.bounds) > area(p.bounds)) {
					places[i] = s
				}
				merged = true
				break
			}
		}
		if !merged {
			places = append(places, s)
		}
	}
	return places, nil
}

// ambiguous is the error for several equally good places.
func ambiguous(source, query string, n int) error {
	return fmt.Errorf("%w: %d places on screen match %q (%s); use a longer label, a ROI or target.point", grounding.ErrLowConfidence, n, query, source)
}

// pick chooses the single best place for query; more than one equally good
// place is ambiguous and fails with ErrLowConfidence so the model can refine
// the query or use a point.
func pick(source, query string, candidates []candidate, window desktop.Rect, roi *desktop.Rect, limits thresholds) (grounding.Result, error) {
	places, err := rankPlaces(source, query, candidates, window, roi, limits)
	if err != nil {
		return grounding.Result{}, err
	}
	if len(places) > 1 {
		return grounding.Result{}, ambiguous(source, query, len(places))
	}
	return resultFor(source, places[0], window), nil
}

// nearestPlace returns the place whose center is closest to (x, y).
func nearestPlace(places []place, x, y int) place {
	best, bestDist := places[0], -1
	for _, p := range places {
		cx, cy := center(p.bounds)
		if d := (cx-x)*(cx-x) + (cy-y)*(cy-y); bestDist < 0 || d < bestDist {
			best, bestDist = p, d
		}
	}
	return best
}

func resultFor(source string, chosen place, window desktop.Rect) grounding.Result {
	bounds := clip(chosen.bounds, window)
	cx, cy := center(bounds)
	confidence := chosen.score
	if confidence > 1 {
		confidence = 1
	}
	return grounding.Result{
		NormX:      grounding.ClampNorm(cx, window.X, window.Width),
		NormY:      grounding.ClampNorm(cy, window.Y, window.Height),
		Bounds:     &bounds,
		Confidence: confidence,
		Label:      strings.TrimSpace(chosen.text) + " (" + source + ")",
	}
}

func center(r desktop.Rect) (int, int) {
	return r.X + r.Width/2, r.Y + r.Height/2
}

func contains(r desktop.Rect, x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.Width && y < r.Y+r.Height
}

func area(r desktop.Rect) int {
	return r.Width * r.Height
}

func clip(r, window desktop.Rect) desktop.Rect {
	x0, y0 := max(r.X, window.X), max(r.Y, window.Y)
	x1, y1 := min(r.X+r.Width, window.X+window.Width), min(r.Y+r.Height, window.Y+window.Height)
	if x1 <= x0 || y1 <= y0 {
		return r
	}
	return desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

// appendPass adds the words of another OCR pass, offsetting its line
// numbers so lines of different passes never join into one phrase. Words of
// both passes are kept: pick merges the same label found twice in one place.
func appendPass(base, extra []ocrWord, lineOffset int) []ocrWord {
	for _, w := range extra {
		w.line += lineOffset
		base = append(base, w)
	}
	return base
}

type ocrRect struct{ X, Y, Width, Height float32 }

type ocrWord struct {
	line int
	text string
	rect ocrRect
}

// phraseCandidates turns OCR words into candidates for every run of up to
// consecutive words of a line, so multi-word labels match.
func phraseCandidates(words []ocrWord, toDesktop func(ocrRect) desktop.Rect) []candidate {
	lines := map[int][]string{}
	for _, w := range words {
		lines[w.line] = append(lines[w.line], w.text)
	}
	var out []candidate
	for i := range words {
		line := strings.Join(lines[words[i].line], " ")
		var text []string
		box := words[i].rect
		for j := i; j < len(words) && j < i+ocrMaxPhraseWords && words[j].line == words[i].line; j++ {
			text = append(text, words[j].text)
			if j > i {
				box = unionOCR(box, words[j].rect)
			}
			out = append(out, candidate{text: strings.Join(text, " "), bounds: toDesktop(box), line: line})
		}
	}
	return out
}

func unionOCR(a, b ocrRect) ocrRect {
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	x1, y1 := max(a.X+a.Width, b.X+b.Width), max(a.Y+a.Height, b.Y+b.Height)
	return ocrRect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}
