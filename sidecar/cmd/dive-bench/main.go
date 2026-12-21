// dive-bench is the offline and real-provider evaluation runner for iCode Dive.
//
// Credentials are never accepted as flags or stored in outputs. Real providers
// read ICODE_DIVE_LIVE_API_KEY from the environment of the child sidecar.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/eval"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	switch args[0] {
	case "conformance":
		return runConformance(args[1:])
	case "run":
		return runBenchmark(args[1:])
	case "fixture":
		return runFixture(args[1:])
	case "clarify":
		return runClarify(args[1:])
	case "-h", "--help", "help":
		usage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", args[0])
		usage()
		return 2
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `dive-bench — iCode Dive Realtime evaluation runner

Usage:
  dive-bench conformance [--sidecar PATH] [--data-dir DIR] [--out FILE]
      Offline protocol/harness check using the mock provider. No API key needed.

  dive-bench fixture [--addr 127.0.0.1:9777] [--open-browser]
      Serve the deterministic fixture web page used for visual-grounding tasks.

  dive-bench clarify [--cases FILE] [--url URL --model ID] [--logprobs] [--out FILE]
      Score the clarification gate offline on labelled commands: rules alone
      and, with an OpenAI-compatible endpoint (e.g. Ollama), the model alone
      and composed with the rules. No realtime provider is used.

  dive-bench run --tasks eval/tasks-voice.json --out eval-results/qwen [flags]
      Run tasks against a provider. For real providers, set
      ICODE_DIVE_LIVE_API_KEY in the environment; it is never accepted as a flag
      or written to reports.

Run flags:
  --provider mock|qwen|gemini|doubao|glm   Provider id (default mock)
  --model ID                    Model id (provider default if empty)
  --region REGION               Provider region (qwen: cn-beijing or cn-singapore)
  --workspace-id ID             Qwen Workspace ID (required for qwen)
  --policy MODE                 dry-run|review|auto (default auto)
  --video                       Enable screen frames (default true)
  --fps N                       Screen frame FPS (default 1)
  --output-audio                Request spoken replies (default true)
  --bridge MODE                 auto|mock|fixture|windows|linux|macos (default auto)
  --disable-features LIST       Ablate stale,verifier,fencing,risk
  --clarify-gate MODE           off|shadow|enforce clarification gate
  --sidecar-arg ARG             Extra sidecar flag (repeatable)
  --sidecar PATH                Sidecar binary (default: search bin/...)
  --data-dir DIR                Sidecar data directory (default OUT/sidecar-data)
  --task-timeout DURATION       Per-task timeout (default 90s)
  --fixture-addr ADDR           Fixture listen address (default 127.0.0.1:0)
  --open-browser                Open the fixture page automatically (default true)
  --fixture-wait DURATION       Wait for the fixture page to load (default 2m)
  --only IDS                    Comma-separated task ids to run (default all)
  --repeat N                    Repeat the selected tasks N times (default 1)
  --min-success-rate FLOAT      Exit non-zero below this pass rate (0 = off)
`)
}

func runConformance(args []string) int {
	fs := flag.NewFlagSet("dive-bench conformance", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	sidecar := fs.String("sidecar", "", "sidecar binary path")
	dataDir := fs.String("data-dir", "", "data directory for conformance artifacts (default temporary)")
	outPath := fs.String("out", "", "optional path for the JSON report")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	bin, err := resolveSidecar(*sidecar)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	report, err := eval.RunConformance(ctx, eval.ConformanceOptions{
		SidecarBinary: bin,
		DataDir:       *dataDir,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "conformance failed to run: %v\n", err)
		return 1
	}
	for _, check := range report.Checks {
		status := "PASS"
		if !check.Passed {
			status = "FAIL"
		}
		fmt.Printf("[%s] %-28s %4dms  %s\n", status, check.Name, check.DurationMs, check.Detail)
	}
	if *outPath != "" {
		data, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(*outPath, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write report: %v\n", err)
			return 1
		}
	}
	if !report.Passed {
		return 1
	}
	fmt.Printf("conformance: PASS (sidecar %s)\n", report.Version)
	return 0
}

func runBenchmark(args []string) int {
	fs := flag.NewFlagSet("dive-bench run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	sidecar := fs.String("sidecar", "", "sidecar binary path")
	tasksPath := fs.String("tasks", "", "task suite JSON path")
	outDir := fs.String("out", "eval-results/run", "output directory")
	dataDir := fs.String("data-dir", "", "sidecar data directory (default OUT/sidecar-data)")
	provider := fs.String("provider", "mock", "provider id: mock, qwen, gemini, doubao, glm")
	model := fs.String("model", "", "model id")
	region := fs.String("region", "", "provider region")
	workspaceID := fs.String("workspace-id", "", "qwen workspace id")
	instructionsFile := fs.String("instructions-file", "", "optional file containing full system instructions (overrides default prompt)")
	policy := fs.String("policy", "auto", "policy mode: dry-run, review, auto")
	bridge := fs.String("bridge", "auto", "desktop bridge: auto, mock, fixture, windows, linux, macos")
	disableFeatures := fs.String("disable-features", "", "comma-separated safety features to disable for ablation: stale, verifier, fencing, risk")
	clarifyGate := fs.String("clarify-gate", "", "clarification gate mode passed to the sidecar: off, shadow, or enforce")
	var extraSidecarArgs stringList
	fs.Var(&extraSidecarArgs, "sidecar-arg", "extra argument passed to the sidecar (repeatable; e.g. --sidecar-arg=--grounding-url=http://...)")
	video := fs.Bool("video", true, "enable screen frames")
	fps := fs.Float64("fps", 1, "screen frame fps")
	outputAudio := fs.Bool("output-audio", true, "request spoken replies")
	taskTimeout := fs.Duration("task-timeout", 90*time.Second, "per-task timeout")
	fixtureAddr := fs.String("fixture-addr", "127.0.0.1:0", "fixture server listen address")
	openBrowser := fs.Bool("open-browser", true, "open the fixture page in the default browser")
	fixtureWait := fs.Duration("fixture-wait", 2*time.Minute, "wait for the fixture page to load")
	only := fs.String("only", "", "comma-separated task ids to run (default all)")
	repeat := fs.Int("repeat", 1, "number of times to repeat the selected tasks")
	minSuccess := fs.Float64("min-success-rate", 0, "exit non-zero if pass rate is below this value (0-1)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *repeat < 1 {
		fmt.Fprintln(os.Stderr, "--repeat must be at least 1")
		return 2
	}
	bin, err := resolveSidecar(*sidecar)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	taskFile := *tasksPath
	if taskFile == "" {
		taskFile, err = resolveTasks()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	tasks, err := eval.LoadTasks(taskFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load tasks: %v\n", err)
		return 2
	}
	if strings.TrimSpace(*only) != "" {
		tasks, err = eval.FilterTasks(tasks, []string{*only})
		if err != nil {
			fmt.Fprintf(os.Stderr, "filter tasks: %v\n", err)
			return 2
		}
	}
	prov := strings.ToLower(strings.TrimSpace(*provider))
	if prov != "mock" && strings.TrimSpace(os.Getenv("ICODE_DIVE_LIVE_API_KEY")) == "" {
		fmt.Fprintln(os.Stderr, "ICODE_DIVE_LIVE_API_KEY is not set in the environment; credentials are never passed as flags or stored in files")
		return 2
	}
	if prov == "qwen" && strings.TrimSpace(*workspaceID) == "" {
		fmt.Fprintln(os.Stderr, "qwen requires --workspace-id")
		return 2
	}
	var instructions string
	if *instructionsFile != "" {
		data, err := os.ReadFile(*instructionsFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read instructions file: %v\n", err)
			return 2
		}
		instructions = string(data)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var sidecarArgs []string
	if strings.TrimSpace(*disableFeatures) != "" {
		sidecarArgs = append(sidecarArgs, "--disable-features", strings.TrimSpace(*disableFeatures))
	}
	if strings.TrimSpace(*clarifyGate) != "" {
		sidecarArgs = append(sidecarArgs, "--clarify-gate", strings.TrimSpace(*clarifyGate))
	}
	sidecarArgs = append(sidecarArgs, extraSidecarArgs...)

	opts := eval.RunOptions{
		SidecarBinary: bin,
		Bridge:        *bridge,
		Policy:        *policy,
		DataDir:       *dataDir,
		OutDir:        *outDir,
		Provider:      prov,
		Model:         strings.TrimSpace(*model),
		Region:        strings.TrimSpace(*region),
		WorkspaceID:   strings.TrimSpace(*workspaceID),
		Instructions:  instructions,
		OutputAudio:   *outputAudio,
		VideoEnabled:  *video,
		VideoFPS:      *fps,
		TaskTimeout:   *taskTimeout,
		FixtureAddr:   *fixtureAddr,
		OpenBrowser:   *openBrowser,
		FixtureWait:   *fixtureWait,
		Repeat:        *repeat,
		SidecarArgs:   sidecarArgs,
		OnFixtureURL: func(url string) {
			fmt.Printf("Fixture page: %s\n", url)
			if !*openBrowser {
				fmt.Println("Open it in a browser and keep that window in front while tasks run.")
			}
		},
	}
	fmt.Printf("benchmark %q: provider=%s model=%s tasks=%d repeat=%d out=%s\n", tasks.Name, prov, opts.Model, len(tasks.Tasks), *repeat, *outDir)
	report, err := eval.RunBenchmark(ctx, opts, tasks)
	if err != nil {
		fmt.Fprintf(os.Stderr, "benchmark failed: %v\n", err)
		return 1
	}
	summary := report.Summary
	fmt.Printf("\nResult: %d/%d passed (%.0f%%) · avg %.0fms · avg first audio %.0fms\n",
		summary.Passed, summary.Scored, summary.PassRate*100, summary.AvgDurationMs, summary.AvgTimeToFirstAudio)
	fmt.Printf("Reports: %s\n", filepath.Join(report.OutDir, "summary.md"))
	if *minSuccess > 0 && summary.PassRate < *minSuccess {
		fmt.Fprintf(os.Stderr, "pass rate %.3f below minimum %.3f\n", summary.PassRate, *minSuccess)
		return 1
	}
	return 0
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, " ") }

func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func runFixture(args []string) int {
	fs := flag.NewFlagSet("dive-bench fixture", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "127.0.0.1:9777", "fixture listen address")
	openBrowser := fs.Bool("open-browser", false, "open the fixture page")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	server, err := eval.StartFixtureServer(*addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "start fixture server: %v\n", err)
		return 1
	}
	defer server.Close()
	fmt.Printf("Fixture page: %s\n", server.URL())
	if *openBrowser {
		if err := eval.OpenBrowser(server.URL()); err != nil {
			fmt.Fprintf(os.Stderr, "open browser: %v\n", err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	return 0
}

func resolveSidecar(flagValue string) (string, error) {
	if strings.TrimSpace(flagValue) != "" {
		if _, err := os.Stat(flagValue); err != nil {
			return "", fmt.Errorf("sidecar binary %s: %w", flagValue, err)
		}
		return flagValue, nil
	}
	return eval.FindSidecarBinary()
}

func resolveTasks() (string, error) {
	for _, candidate := range []string{
		filepath.Join("eval", "tasks.json"),
		filepath.Join("..", "eval", "tasks.json"),
	} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", errors.New("could not find eval/tasks.json; pass --tasks PATH")
}
