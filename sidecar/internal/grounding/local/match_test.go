package local

import (
	"errors"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
)

var testWindow = desktop.Rect{X: 100, Y: 50, Width: 1000, Height: 500}

func TestNormalizeQueryDropsRoleWords(t *testing.T) {
	cases := map[string]string{
		"Pausa":             "pausa",
		"pulsante Pausa":    "pausa",
		"Save button":       "save",
		"  Salva  con nome": "salva con nome",
		"button":            "button",
		"⏸ Pausa!":          "pausa",
		"Riepilogo, giorno": "riepilogo giorno",
	}
	for in, want := range cases {
		if got := normalizeQuery(in); got != want {
			t.Errorf("normalizeQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScoreLabel(t *testing.T) {
	if s := scoreLabel("pausa", "Pausa"); s != 1 {
		t.Fatalf("exact = %v", s)
	}
	if s := scoreLabel("pausa", "pause Pausa"); s < 0.6 || s >= 1 {
		t.Fatalf("icon ligature + label = %v", s)
	}
	if s := scoreLabel("pausa", "Pausa effettuata"); s >= ocrThresholds.other || s < 0.5 {
		t.Fatalf("label inside a longer heading = %v", s)
	}
	if s := scoreLabel("salva", "Salvataggio"); s != 0.55 {
		t.Fatalf("prefix = %v", s)
	}
	if s := scoreLabel("pausa", "Uscita"); s != 0 {
		t.Fatalf("unrelated = %v", s)
	}
}

func TestPickExactInteractiveWins(t *testing.T) {
	cands := []candidate{
		{text: "Pausa effettuata", bounds: desktop.Rect{X: 900, Y: 100, Width: 150, Height: 20}},
		{text: "Pausa", bounds: desktop.Rect{X: 200, Y: 300, Width: 100, Height: 40}, interactive: true},
		// The button's own text element, inside the button: same place.
		{text: "Pausa", bounds: desktop.Rect{X: 230, Y: 310, Width: 40, Height: 20}},
	}
	res, err := pick("accessibility", "pulsante Pausa", cands, testWindow, nil, uiaThresholds)
	if err != nil {
		t.Fatal(err)
	}
	if res.Bounds == nil || *res.Bounds != (desktop.Rect{X: 200, Y: 300, Width: 100, Height: 40}) {
		t.Fatalf("bounds = %v", res.Bounds)
	}
	if res.NormX != grounding.ClampNorm(250, 100, 1000) || res.NormY != grounding.ClampNorm(320, 50, 500) {
		t.Fatalf("norm = %d,%d", res.NormX, res.NormY)
	}
	if res.Confidence != 1 || res.Label != "Pausa (accessibility)" {
		t.Fatalf("confidence %v label %q", res.Confidence, res.Label)
	}
}

func TestPickIgnoresPartialStaticNames(t *testing.T) {
	cands := []candidate{
		// A status icon whose name only contains the query.
		{text: "In pausa", bounds: desktop.Rect{X: 200, Y: 100, Width: 12, Height: 12}},
	}
	if _, err := pick("accessibility", "Pausa", cands, testWindow, nil, uiaThresholds); !errors.Is(err, grounding.ErrNotFound) {
		t.Fatalf("static partial name matched: %v", err)
	}
	cands[0].interactive = true
	if _, err := pick("accessibility", "Pausa", cands, testWindow, nil, uiaThresholds); err != nil {
		t.Fatalf("a button whose name is mostly the query must match: %v", err)
	}
	ligature := []candidate{{text: "pause Pausa", bounds: desktop.Rect{X: 200, Y: 100, Width: 90, Height: 30}, interactive: true}}
	if _, err := pick("accessibility", "Pausa", ligature, testWindow, nil, uiaThresholds); err != nil {
		t.Fatalf("icon ligature + label: %v", err)
	}
	// The resume button of a paused timer mentions the pause but is the
	// opposite action.
	resume := []candidate{{text: "Riprendi In pausa dalle 17:01 · 5m", bounds: desktop.Rect{X: 200, Y: 100, Width: 280, Height: 80}, interactive: true}}
	if _, err := pick("accessibility", "Pausa", resume, testWindow, nil, uiaThresholds); !errors.Is(err, grounding.ErrNotFound) {
		t.Fatalf("a long button name containing the query matched: %v", err)
	}
}

func TestPickAmbiguousAndMissing(t *testing.T) {
	cands := []candidate{
		{text: "Elimina", bounds: desktop.Rect{X: 200, Y: 100, Width: 80, Height: 30}, interactive: true},
		{text: "Elimina", bounds: desktop.Rect{X: 200, Y: 400, Width: 80, Height: 30}, interactive: true},
		{text: "Fuori", bounds: desktop.Rect{X: 2000, Y: 100, Width: 80, Height: 30}},
	}
	if _, err := pick("accessibility", "Elimina", cands, testWindow, nil, uiaThresholds); !errors.Is(err, grounding.ErrLowConfidence) {
		t.Fatalf("ambiguous: %v", err)
	}
	roi := &desktop.Rect{X: 150, Y: 350, Width: 300, Height: 150}
	res, err := pick("accessibility", "Elimina", cands, testWindow, roi, uiaThresholds)
	if err != nil || res.Bounds.Y != 400 {
		t.Fatalf("roi: %+v %v", res, err)
	}
	if _, err := pick("accessibility", "Fuori", cands, testWindow, nil, uiaThresholds); !errors.Is(err, grounding.ErrNotFound) {
		t.Fatalf("outside the window must not match: %v", err)
	}
	if _, err := pick("accessibility", "   ", cands, testWindow, nil, uiaThresholds); !errors.Is(err, grounding.ErrNotFound) {
		t.Fatalf("empty query: %v", err)
	}
}

func TestOCRPhrasesAndLinePenalty(t *testing.T) {
	words := []ocrWord{
		{line: 0, text: "PAUSA", rect: ocrRect{X: 900, Y: 100, Width: 50, Height: 12}},
		{line: 0, text: "EFFETTUATA", rect: ocrRect{X: 955, Y: 100, Width: 90, Height: 12}},
		{line: 1, text: "Il", rect: ocrRect{X: 210, Y: 315, Width: 8, Height: 12}},
		{line: 1, text: "Pausa", rect: ocrRect{X: 225, Y: 315, Width: 40, Height: 12}},
		{line: 2, text: "Riepilogo", rect: ocrRect{X: 600, Y: 200, Width: 70, Height: 12}},
		{line: 2, text: "giornata", rect: ocrRect{X: 675, Y: 200, Width: 60, Height: 12}},
	}
	identity := func(r ocrRect) desktop.Rect {
		return desktop.Rect{X: int(r.X), Y: int(r.Y), Width: int(r.Width), Height: int(r.Height)}
	}
	cands := phraseCandidates(words, identity)

	res, err := pick("on-screen text", "Pausa", cands, testWindow, nil, ocrThresholds)
	if err != nil {
		t.Fatal(err)
	}
	if res.Bounds.X != 210 && res.Bounds.X != 225 {
		t.Fatalf("matched the heading instead of the button: %v", res.Bounds)
	}
	res, err = pick("on-screen text", "Riepilogo giornata", cands, testWindow, nil, ocrThresholds)
	if err != nil || *res.Bounds != (desktop.Rect{X: 600, Y: 200, Width: 135, Height: 12}) {
		t.Fatalf("phrase: %+v %v", res.Bounds, err)
	}
	// With the button unread, a short label inside a longer heading is not
	// trusted: clicking the heading would be wrong.
	headingOnly := phraseCandidates(words[:2], identity)
	if _, err := pick("on-screen text", "Pausa", headingOnly, testWindow, nil, ocrThresholds); !errors.Is(err, grounding.ErrNotFound) {
		t.Fatalf("heading matched as the button: %v", err)
	}
}

func TestAppendPassKeepsLinesApart(t *testing.T) {
	a := []ocrWord{{line: 0, text: "Salva"}}
	b := []ocrWord{{line: 0, text: "con"}, {line: 0, text: "nome"}}
	all := appendPass(a, b, 100000)
	if len(all) != 3 || all[1].line != 100000 || all[0].line != 0 {
		t.Fatalf("appendPass = %+v", all)
	}
}
