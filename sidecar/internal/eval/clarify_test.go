package eval

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
)

type fakeClarifier func(in clarification.Input) (clarification.Decision, error)

func (f fakeClarifier) Assess(_ context.Context, in clarification.Input) (clarification.Decision, error) {
	return f(in)
}

func TestLoadClarifyCases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cases.jsonl")
	content := strings.Join([]string{
		"# comment",
		`{"id":"a","lang":"en","label":"ambiguous","text":"click the button","tool":"click","args":{"target":{"x":1,"y":2}}}`,
		"",
		`{"id":"b","lang":"en","label":"clear","text":"press Enter","tool":"press"}`,
	}, "\n")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cases, err := LoadClarifyCases(path)
	if err != nil || len(cases) != 2 {
		t.Fatalf("cases=%d err=%v", len(cases), err)
	}

	bad := map[string]string{
		"label":     `{"id":"x","label":"maybe","text":"t","tool":"click"}`,
		"duplicate": `{"id":"x","label":"clear","text":"t","tool":"click"}` + "\n" + `{"id":"x","label":"clear","text":"t","tool":"click"}`,
		"no tool":   `{"id":"x","label":"clear","text":"t"}`,
	}
	for name, body := range bad {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadClarifyCases(path); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestRunClarifyScoresVariants(t *testing.T) {
	cases := []ClarifyCase{
		// Rules catch this one; the model does not.
		{ID: "a1", Lang: "en", Label: ClarifyLabelAmbiguous, Text: "click the button", Tool: "click"},
		// Rules miss this one; the model catches it.
		{ID: "a2", Lang: "it", Label: ClarifyLabelAmbiguous, Text: "clicca il pulsante", Tool: "click"},
		// Clear; the model wrongly blocks it.
		{ID: "c1", Lang: "en", Label: ClarifyLabelClear, Text: "press Enter", Tool: "press"},
		// Clear; the model call fails, which counts as not blocking.
		{ID: "c2", Lang: "en", Label: ClarifyLabelClear, Text: "type hello", Tool: "type"},
	}
	p := func(v float64) *float64 { return &v }
	model := fakeClarifier(func(in clarification.Input) (clarification.Decision, error) {
		switch in.UserText {
		case "clicca il pulsante":
			return clarification.Decision{NeedsClarification: true, Probability: p(0.9)}, nil
		case "press Enter":
			return clarification.Decision{NeedsClarification: true, Probability: p(0.6)}, nil
		case "type hello":
			return clarification.Decision{}, errors.New("timeout")
		}
		return clarification.Decision{Probability: p(0.1)}, nil
	})
	report := RunClarify(context.Background(), cases, model, 2, nil)

	if len(report.Outcomes) != 8 {
		t.Fatalf("outcomes = %d, want 8", len(report.Outcomes))
	}
	rules := report.Variants[ClarifyVariantRules]
	if rules.Caught != 2 || rules.Ambiguous != 4 || rules.FalseBlocks != 0 {
		t.Fatalf("rules = %+v", rules.ClarifyCounts)
	}
	modelOnly := report.Variants[ClarifyVariantModel]
	if modelOnly.Caught != 2 || modelOnly.FalseBlocks != 2 {
		t.Fatalf("model = %+v", modelOnly.ClarifyCounts)
	}
	composite := report.Variants[ClarifyVariantComposite]
	if composite.Caught != 4 || composite.FalseBlocks != 2 || composite.Recall != 1 {
		t.Fatalf("composite = %+v", composite.ClarifyCounts)
	}
	if got := composite.ByLang["it"]; got.Caught != 2 || got.Ambiguous != 2 {
		t.Fatalf("composite it = %+v", got)
	}
	if strings.Join(composite.Wrong, ",") != "c1" {
		t.Fatalf("composite wrong = %v", composite.Wrong)
	}
	if report.Latency == nil || report.Latency.Calls != 8 || report.Latency.Errors != 2 {
		t.Fatalf("latency = %+v", report.Latency)
	}
	// One case has no probability (the error), so the sweep needs all of
	// the successful calls to carry one: they do.
	if len(report.Thresholds) == 0 {
		t.Fatal("expected a threshold sweep")
	}
	for _, point := range report.Thresholds {
		if point.Variant == ClarifyVariantComposite && point.Threshold == 0.7 {
			if point.Recall != 1 || point.FalseBlockRate != 0 {
				t.Fatalf("at 0.7: %+v", point)
			}
		}
	}
}

func TestRunClarifyRulesOnly(t *testing.T) {
	report := RunClarify(context.Background(), []ClarifyCase{
		{ID: "a", Lang: "en", Label: ClarifyLabelAmbiguous, Text: "click the button", Tool: "click"},
	}, nil, 1, nil)
	if _, ok := report.Variants[ClarifyVariantModel]; ok {
		t.Fatal("model variant without a model")
	}
	if report.Latency != nil {
		t.Fatal("latency without a model")
	}
	if report.Variants[ClarifyVariantRules].Caught != 1 {
		t.Fatalf("rules = %+v", report.Variants[ClarifyVariantRules])
	}
}
