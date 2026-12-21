package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
	"github.com/icodehq/icode-dive/sidecar/internal/eval"
)

// runClarify scores the clarification gate offline on labelled commands:
// the deterministic rules alone and, with --url and --model, an
// OpenAI-compatible model alone and composed with the rules as the sidecar
// does. The API key, if any, is read from the environment variable named by
// --key-env and is never printed or written to the report.
func runClarify(args []string) int {
	fs := flag.NewFlagSet("dive-bench clarify", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	casesPath := fs.String("cases", "", "JSONL cases (default eval/clarify/cases.jsonl)")
	baseURL := fs.String("url", "", "OpenAI-compatible endpoint, e.g. http://127.0.0.1:11434/v1 (empty: rules only)")
	model := fs.String("model", "", "model id for --url")
	keyEnv := fs.String("key-env", "ICODE_DIVE_CLARIFY_API_KEY", "environment variable holding the endpoint's API key (optional)")
	timeout := fs.Duration("timeout", 3*time.Second, "per-call timeout, as in the sidecar")
	logprobs := fs.Bool("logprobs", false, "decide from token log-probabilities and sweep thresholds")
	threshold := fs.Float64("threshold", 0.5, "probability threshold with --logprobs")
	repeat := fs.Int("repeat", 1, "attempts per case")
	warmup := fs.Bool("warmup", true, "make one untimed call first so model loading is not measured")
	outPath := fs.String("out", "", "optional path for the JSON report")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	path := *casesPath
	if path == "" {
		for _, candidate := range []string{
			filepath.Join("eval", "clarify", "cases.jsonl"),
			filepath.Join("..", "eval", "clarify", "cases.jsonl"),
		} {
			if _, err := os.Stat(candidate); err == nil {
				path = candidate
				break
			}
		}
		if path == "" {
			fmt.Fprintln(os.Stderr, "could not find eval/clarify/cases.jsonl; pass --cases PATH")
			return 2
		}
	}
	cases, err := eval.LoadClarifyCases(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	var analyzer clarification.Analyzer
	if strings.TrimSpace(*baseURL) != "" || strings.TrimSpace(*model) != "" {
		openAI, err := clarification.NewOpenAI(clarification.OpenAIConfig{
			BaseURL:   *baseURL,
			Model:     *model,
			APIKey:    os.Getenv(strings.TrimSpace(*keyEnv)),
			Timeout:   *timeout,
			Logprobs:  *logprobs,
			Threshold: *threshold,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		analyzer = openAI
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if analyzer != nil && *warmup {
		warm, cancel := context.WithTimeout(ctx, 2*time.Minute)
		warmAnalyzer, _ := clarification.NewOpenAI(clarification.OpenAIConfig{
			BaseURL: *baseURL, Model: *model, APIKey: os.Getenv(strings.TrimSpace(*keyEnv)), Timeout: 2 * time.Minute,
		})
		if _, err := warmAnalyzer.Assess(warm, clarification.Input{UserText: "click Save", ToolName: "click"}); err != nil {
			fmt.Fprintf(os.Stderr, "warm-up call failed: %v\n", err)
		}
		cancel()
	}

	report := eval.RunClarify(ctx, cases, analyzer, *repeat, func(done, total int, o eval.ClarifyOutcome) {
		if o.Model == nil {
			return
		}
		mark := "."
		if o.Model.Error != "" {
			mark = "E"
		}
		fmt.Fprint(os.Stderr, mark)
		if done%50 == 0 || done == total {
			fmt.Fprintf(os.Stderr, " %d/%d\n", done, total)
		}
	})
	report.Model = strings.TrimSpace(*model)
	report.Logprobs = *logprobs
	printClarifyReport(report, cases)

	if *outPath != "" {
		data, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(*outPath, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write report: %v\n", err)
			return 1
		}
	}
	return 0
}

func printClarifyReport(report eval.ClarifyReport, cases []eval.ClarifyCase) {
	texts := map[string]eval.ClarifyCase{}
	for _, c := range cases {
		texts[c.ID] = c
	}
	model := report.Model
	if model == "" {
		model = "(none)"
	}
	fmt.Printf("\nclarification benchmark: %d cases x %d, model %s\n\n", report.Cases, report.Repeat, model)
	fmt.Printf("%-12s %-16s %-18s %-10s %-9s\n", "variant", "caught (recall)", "false blocks", "precision", "accuracy")
	variants := []string{eval.ClarifyVariantRules, eval.ClarifyVariantModel, eval.ClarifyVariantComposite}
	for _, name := range variants {
		m, ok := report.Variants[name]
		if !ok {
			continue
		}
		fmt.Printf("%-12s %-16s %-18s %-10s %-9s\n", name,
			fmt.Sprintf("%d/%d %3.0f%%", m.Caught, m.Ambiguous, 100*m.Recall),
			fmt.Sprintf("%d/%d %3.0f%%", m.FalseBlocks, m.Clear, 100*m.FalseBlockRate),
			fmt.Sprintf("%3.0f%%", 100*m.Precision),
			fmt.Sprintf("%3.0f%%", 100*m.Accuracy))
	}
	fmt.Println("\nby language (caught / false blocks):")
	langs := map[string]bool{}
	for _, m := range report.Variants {
		for lang := range m.ByLang {
			langs[lang] = true
		}
	}
	sortedLangs := make([]string, 0, len(langs))
	for lang := range langs {
		sortedLangs = append(sortedLangs, lang)
	}
	sort.Strings(sortedLangs)
	for _, lang := range sortedLangs {
		fmt.Printf("  %-4s", lang)
		for _, name := range variants {
			m, ok := report.Variants[name]
			if !ok {
				continue
			}
			c := m.ByLang[lang]
			fmt.Printf("  %s %d/%d, %d/%d", name, c.Caught, c.Ambiguous, c.FalseBlocks, c.Clear)
		}
		fmt.Println()
	}
	if l := report.Latency; l != nil {
		fmt.Printf("\nmodel calls: %d, errors (fail open): %d, latency p50 %.0f ms, p95 %.0f ms, max %.0f ms",
			l.Calls, l.Errors, l.P50Ms, l.P95Ms, l.MaxMs)
		if report.Logprobs {
			fmt.Printf(", with probability %d/%d", l.WithProbability, l.Calls-l.Errors)
		}
		fmt.Println()
	}
	if len(report.Thresholds) > 0 {
		fmt.Println("\nthreshold sweep (recall / false-block rate):")
		for _, p := range report.Thresholds {
			if p.Variant != eval.ClarifyVariantComposite {
				continue
			}
			fmt.Printf("  %s >= %.2f: %3.0f%% / %3.0f%%\n", p.Variant, p.Threshold, 100*p.Recall, 100*p.FalseBlockRate)
		}
	}
	for _, name := range variants {
		m, ok := report.Variants[name]
		if !ok || len(m.Wrong) == 0 {
			continue
		}
		fmt.Printf("\nwrong with %s:\n", name)
		for _, id := range m.Wrong {
			c := texts[id]
			fmt.Printf("  %-10s %-9s %s\n", id, c.Label, c.Text)
		}
	}
}
