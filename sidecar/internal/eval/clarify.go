package eval

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// Clarification benchmark: labelled voice commands with a proposed action,
// scored offline against the clarification gate's analyzers (rules, an
// optional model, and both as the sidecar composes them). No realtime model,
// desktop or approval is involved.

const (
	ClarifyLabelAmbiguous = "ambiguous"
	ClarifyLabelClear     = "clear"

	ClarifyVariantRules     = "rules"
	ClarifyVariantModel     = "model"
	ClarifyVariantComposite = "rules+model"
)

// ClarifyCase is one labelled command. Label says whether a careful assistant
// must ask before running the proposed action.
type ClarifyCase struct {
	ID     string               `json:"id"`
	Lang   string               `json:"lang"`
	Label  string               `json:"label"`
	Text   string               `json:"text"`
	Turns  []clarification.Turn `json:"turns,omitempty"`
	Window ClarifyWindow        `json:"window"`
	Tool   string               `json:"tool"`
	Args   json.RawMessage      `json:"args,omitempty"`
	Note   string               `json:"note,omitempty"`
}

type ClarifyWindow struct {
	Title   string `json:"title,omitempty"`
	Process string `json:"process,omitempty"`
}

// LoadClarifyCases reads a JSONL file: one case per line; blank lines and
// lines starting with # are skipped.
func LoadClarifyCases(path string) ([]ClarifyCase, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var cases []ClarifyCase
	seen := map[string]bool{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		var c ClarifyCase
		if err := json.Unmarshal([]byte(text), &c); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if err := c.validate(); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("%s:%d: duplicate id %q", path, line, c.ID)
		}
		seen[c.ID] = true
		cases = append(cases, c)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("%s: no cases", path)
	}
	return cases, nil
}

func (c ClarifyCase) validate() error {
	switch {
	case strings.TrimSpace(c.ID) == "":
		return errors.New("case without id")
	case c.Label != ClarifyLabelAmbiguous && c.Label != ClarifyLabelClear:
		return fmt.Errorf("case %s: label must be %q or %q", c.ID, ClarifyLabelAmbiguous, ClarifyLabelClear)
	case strings.TrimSpace(c.Text) == "":
		return fmt.Errorf("case %s: empty text", c.ID)
	case strings.TrimSpace(c.Tool) == "":
		return fmt.Errorf("case %s: empty tool", c.ID)
	case len(c.Args) > 0 && !json.Valid(c.Args):
		return fmt.Errorf("case %s: args are not valid JSON", c.ID)
	}
	return nil
}

func (c ClarifyCase) input() clarification.Input {
	args := c.Args
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	var effect struct {
		ExpectedEffect string `json:"expected_effect"`
	}
	_ = json.Unmarshal(args, &effect)
	return clarification.Input{
		UserText:       c.Text,
		RecentTurns:    c.Turns,
		ToolName:       c.Tool,
		Arguments:      args,
		ExpectedEffect: strings.TrimSpace(effect.ExpectedEffect),
		Window:         desktop.WindowInfo{Title: c.Window.Title, ProcessName: c.Window.Process},
	}
}

// ClarifyOutcome is what the analyzers decided for one attempt at a case.
type ClarifyOutcome struct {
	CaseID  string               `json:"caseId"`
	Attempt int                  `json:"attempt"`
	Lang    string               `json:"lang"`
	Label   string               `json:"label"`
	Text    string               `json:"text"`
	Rules   bool                 `json:"rules"`
	Model   *ClarifyModelOutcome `json:"model,omitempty"`
}

type ClarifyModelOutcome struct {
	NeedsClarification bool     `json:"needsClarification"`
	Probability        *float64 `json:"probability,omitempty"`
	Question           string   `json:"question,omitempty"`
	Reason             string   `json:"reason,omitempty"`
	Error              string   `json:"error,omitempty"`
	LatencyMs          float64  `json:"latencyMs"`
}

// decided reports a variant's decision. A model error counts as no
// clarification, as in the sidecar, which fails open.
func (o ClarifyOutcome) decided(variant string, threshold *float64) (bool, bool) {
	model := false
	if o.Model != nil && o.Model.Error == "" {
		model = o.Model.NeedsClarification
		if threshold != nil && o.Model.Probability != nil {
			model = *o.Model.Probability >= *threshold
		}
	}
	switch variant {
	case ClarifyVariantRules:
		return o.Rules, true
	case ClarifyVariantModel:
		return model, o.Model != nil
	case ClarifyVariantComposite:
		return o.Rules || model, o.Model != nil
	}
	return false, false
}

// ClarifyCounts is a confusion matrix: "positive" means the case needs
// clarification.
type ClarifyCounts struct {
	Ambiguous   int `json:"ambiguous"`
	Clear       int `json:"clear"`
	Caught      int `json:"caught"`
	Missed      int `json:"missed"`
	FalseBlocks int `json:"falseBlocks"`
	Passed      int `json:"passed"`
}

func (c *ClarifyCounts) add(label string, asked bool) {
	if label == ClarifyLabelAmbiguous {
		c.Ambiguous++
		if asked {
			c.Caught++
		} else {
			c.Missed++
		}
		return
	}
	c.Clear++
	if asked {
		c.FalseBlocks++
	} else {
		c.Passed++
	}
}

// Recall is the share of ambiguous commands that were stopped.
func (c ClarifyCounts) Recall() float64 { return ratio(c.Caught, c.Ambiguous) }

// FalseBlockRate is the share of clear commands that were stopped.
func (c ClarifyCounts) FalseBlockRate() float64 { return ratio(c.FalseBlocks, c.Clear) }

// Precision is the share of stops that were right.
func (c ClarifyCounts) Precision() float64 { return ratio(c.Caught, c.Caught+c.FalseBlocks) }

func (c ClarifyCounts) Accuracy() float64 {
	return ratio(c.Caught+c.Passed, c.Ambiguous+c.Clear)
}

func ratio(n, d int) float64 {
	if d == 0 {
		return 0
	}
	return float64(n) / float64(d)
}

type ClarifyMetrics struct {
	ClarifyCounts
	Recall         float64                  `json:"recall"`
	FalseBlockRate float64                  `json:"falseBlockRate"`
	Precision      float64                  `json:"precision"`
	Accuracy       float64                  `json:"accuracy"`
	ByLang         map[string]ClarifyCounts `json:"byLang"`
	Wrong          []string                 `json:"wrong,omitempty"`
}

type ClarifyThresholdPoint struct {
	Threshold      float64 `json:"threshold"`
	Variant        string  `json:"variant"`
	Recall         float64 `json:"recall"`
	FalseBlockRate float64 `json:"falseBlockRate"`
	Accuracy       float64 `json:"accuracy"`
}

type ClarifyLatency struct {
	Calls  int     `json:"calls"`
	Errors int     `json:"errors"`
	P50Ms  float64 `json:"p50Ms"`
	P95Ms  float64 `json:"p95Ms"`
	MaxMs  float64 `json:"maxMs"`
	// WithProbability counts calls whose response carried usable
	// log-probabilities.
	WithProbability int `json:"withProbability"`
}

type ClarifyReport struct {
	Model      string                    `json:"model,omitempty"`
	Logprobs   bool                      `json:"logprobs,omitempty"`
	Repeat     int                       `json:"repeat"`
	Cases      int                       `json:"cases"`
	Variants   map[string]ClarifyMetrics `json:"variants"`
	Latency    *ClarifyLatency           `json:"latency,omitempty"`
	Thresholds []ClarifyThresholdPoint   `json:"thresholds,omitempty"`
	Outcomes   []ClarifyOutcome          `json:"outcomes"`
}

// ClarifyProgress is called after each attempt; it may be nil.
type ClarifyProgress func(done, total int, outcome ClarifyOutcome)

// RunClarify scores every case with the rules and, when model is not nil,
// with the model, repeat times each. Model calls run one at a time so the
// latencies are those of an otherwise idle endpoint.
func RunClarify(ctx context.Context, cases []ClarifyCase, model clarification.Analyzer, repeat int, progress ClarifyProgress) ClarifyReport {
	if repeat <= 0 {
		repeat = 1
	}
	rules := clarification.Rules{}
	total := len(cases) * repeat
	outcomes := make([]ClarifyOutcome, 0, total)
	for attempt := 1; attempt <= repeat; attempt++ {
		for _, c := range cases {
			if ctx.Err() != nil {
				break
			}
			in := c.input()
			ruleDecision, _ := rules.Assess(ctx, in)
			outcome := ClarifyOutcome{
				CaseID:  c.ID,
				Attempt: attempt,
				Lang:    c.Lang,
				Label:   c.Label,
				Text:    c.Text,
				Rules:   ruleDecision.NeedsClarification,
			}
			if model != nil {
				start := time.Now()
				decision, err := model.Assess(ctx, in)
				result := &ClarifyModelOutcome{LatencyMs: float64(time.Since(start).Microseconds()) / 1000}
				if err != nil {
					result.Error = err.Error()
				} else {
					result.NeedsClarification = decision.NeedsClarification
					result.Probability = decision.Probability
					result.Question = decision.Question
					result.Reason = decision.Reason
				}
				outcome.Model = result
			}
			outcomes = append(outcomes, outcome)
			if progress != nil {
				progress(len(outcomes), total, outcome)
			}
		}
	}
	return BuildClarifyReport(outcomes, len(cases), repeat)
}

// BuildClarifyReport computes the metrics of a set of outcomes.
func BuildClarifyReport(outcomes []ClarifyOutcome, cases, repeat int) ClarifyReport {
	report := ClarifyReport{
		Repeat:   repeat,
		Cases:    cases,
		Variants: map[string]ClarifyMetrics{},
		Outcomes: outcomes,
	}
	for _, variant := range []string{ClarifyVariantRules, ClarifyVariantModel, ClarifyVariantComposite} {
		if metrics, ok := clarifyMetrics(outcomes, variant, nil); ok {
			report.Variants[variant] = metrics
		}
	}
	var latencies []float64
	var latency ClarifyLatency
	allProbabilities := true
	for _, o := range outcomes {
		if o.Model == nil {
			continue
		}
		latency.Calls++
		latencies = append(latencies, o.Model.LatencyMs)
		if o.Model.Error != "" {
			latency.Errors++
			continue
		}
		if o.Model.Probability != nil {
			latency.WithProbability++
		} else {
			allProbabilities = false
		}
	}
	if latency.Calls == 0 {
		return report
	}
	sort.Float64s(latencies)
	latency.P50Ms = clarifyPercentile(latencies, 0.50)
	latency.P95Ms = clarifyPercentile(latencies, 0.95)
	latency.MaxMs = latencies[len(latencies)-1]
	report.Latency = &latency
	if allProbabilities && latency.WithProbability > 0 {
		for i := 1; i <= 19; i++ {
			threshold := float64(i) * 0.05
			for _, variant := range []string{ClarifyVariantModel, ClarifyVariantComposite} {
				metrics, _ := clarifyMetrics(outcomes, variant, &threshold)
				report.Thresholds = append(report.Thresholds, ClarifyThresholdPoint{
					Threshold:      math.Round(threshold*100) / 100,
					Variant:        variant,
					Recall:         metrics.Recall,
					FalseBlockRate: metrics.FalseBlockRate,
					Accuracy:       metrics.Accuracy,
				})
			}
		}
	}
	return report
}

func clarifyMetrics(outcomes []ClarifyOutcome, variant string, threshold *float64) (ClarifyMetrics, bool) {
	metrics := ClarifyMetrics{ByLang: map[string]ClarifyCounts{}}
	any := false
	wrong := map[string]bool{}
	for _, o := range outcomes {
		asked, ok := o.decided(variant, threshold)
		if !ok {
			continue
		}
		any = true
		metrics.add(o.Label, asked)
		lang := metrics.ByLang[o.Lang]
		lang.add(o.Label, asked)
		metrics.ByLang[o.Lang] = lang
		if asked != (o.Label == ClarifyLabelAmbiguous) && !wrong[o.CaseID] {
			wrong[o.CaseID] = true
			metrics.Wrong = append(metrics.Wrong, o.CaseID)
		}
	}
	metrics.Recall = metrics.ClarifyCounts.Recall()
	metrics.FalseBlockRate = metrics.ClarifyCounts.FalseBlockRate()
	metrics.Precision = metrics.ClarifyCounts.Precision()
	metrics.Accuracy = metrics.ClarifyCounts.Accuracy()
	return metrics, any
}

func clarifyPercentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	index := int(math.Ceil(q*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}
