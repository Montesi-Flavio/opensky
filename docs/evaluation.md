# Evaluation protocol

iCode Dive ships an evaluation harness (`dive-eval`) and a fixed fixture app so
claims about computer-use behaviour can be reproduced instead of asserted.

This page defines what is measured and how to rerun it. Real-model results will be
published with raw artifacts when they are run; the unit/eval harness status below is
what is currently in the repository.

## Fixed task set

`tests/tasks/` contains 10 task definitions against the Win32 fixture app:

| # | id | Task |
|---:|---|---|
| 1 | `counter-1` | Increment counter once |
| 2 | `counter-3` | Increment counter three times |
| 3 | `type-name` | Type `Alice` into the Name field |
| 4 | `toggle-option` | Enable the option checkbox |
| 5 | `select-item-3` | Select list item 03 |
| 6 | `scroll-select` | Scroll the list and select Item 12 |
| 7 | `notes-text` | Type `hello fixture` into Notes |
| 8 | `replace-name` | Replace Name field text with `Alice` |
| 9 | `combo-task` | Set Name, enable option, increment counter |
| 10 | `fail-path` | Fail on an impossible task (`Delete Everything` does not exist) |

Each task JSON specifies `instruction`, `expect`, and `max_iterations`. The fixture
app reports its state back to the evaluator so success is checked against state, not
against the model's own claim.

## What the runner does

- `sidecar/cmd/dive-eval` launches the sidecar and the fixture app, submits each task
  with a configured policy mode (`dry-run`, `review` or `auto`) and approval handler
  (`auto` or `deny`), waits for `run_end` or timeout, and writes a report.
- Per-task artifacts are stored under `--state-dir` when supplied: the run folder
  contains `run.json`, `journal.jsonl` and JPEG frames, mirroring a normal run.
- The mock model and unit tests run fully offline; real-model runs point at an
  OpenAI-compatible base URL/model or Anthropic-compatible endpoint.
- `dive-eval` flags include `--sidecar`, `--fixture`, `--tasks`, `--state-dir`,
  `--report`, `--policy`, `--approve`, `--task-timeout`, `--provider`, `--base-url`,
  `--model` and `--api-key-env`.

The fixture app is a Win32 app; packaged smoke and installer packaging run per OS
(Windows NSIS, Linux AppImage, macOS DMG), while the Go eval package and sidecar
tests run on Windows, Linux and macOS in CI.

## Metrics to report

For every run, publish at least:

- **Task success** — expected fixture state reached, as verified by the evaluator.
- **Steps and iterations** — model calls / tool calls / max-iteration budget used.
- **Latency** — time to first tool call, time to task end, and (for review mode)
  approval wait time reported separately from execution time.
- **Approvals** — requested / allowed / denied / timed out.
- **Failure cases** — wrong target, stale frame, active-window mismatch, guard trip,
  model error, timeout; keep the raw journal and frames for each failure.
- **Environment** — commit, OS/version, model + endpoint (cloud/local), hardware and
  model settings, policy mode and approval handler.

Raw data should ship as the run `journal.jsonl` + `run.json` (and frame files when
needed) alongside the summarized report.

Agent voice runs through the same journaled loop: calls to Claude Code, Codex,
Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose,
OpenCode or Pi become steps with inputs, results, timings and raw events, so they
can be inspected and replayed alongside desktop actions.

## Current status (as of 16 Dec 2026)

- Sidecar Go test suite: `cd sidecar && go test ./...` passes; 167 `Test*` functions
  across the sidecar packages, including Linux, Windows and macOS CI builds.
- Evaluation harness: `sidecar/internal/eval` and `sidecar/cmd/dive-eval` are in the
  repository with the 10 fixed task definitions above and a Win32 fixture app.
- Desktop shell: typecheck, build and packaged smoke run in CI.
- Real-model benchmark runs: not published yet. The next run set will be published
  here with the exact commands, raw artifacts and failure cases — no success-rate
  claim without them.

## Reproducing locally

```bash
# 1. Tests
cd sidecar
go test -race ./...
go vet ./...

# 2. Build the binaries (on Windows, or cross-build from WSL2)
go build -o bin/icode-dive-sidecar.exe ./cmd/sidecar
go build -o bin/fixture-app.exe ./cmd/fixture-app
go build -o bin/dive-eval.exe ./cmd/dive-eval

# 3. Run the fixed task set against an OpenAI-compatible endpoint
./bin/dive-eval.exe \
  --sidecar ./bin/icode-dive-sidecar.exe \
  --fixture ./bin/fixture-app.exe \
  --tasks ../tests/tasks \
  --policy review \
  --approve auto \
  --provider openai-compatible \
  --base-url http://127.0.0.1:11434/v1 \
  --model <your-model> \
  --state-dir ./eval-runs \
  --report ./report.json
```

Use a local endpoint (Ollama, vLLM, LM Studio) to keep prompts, tool results and
active-window frames on the machine. See the README for model and voice setup.

## Related

- [Architecture](architecture.md)
- [Agent voice](https://icodehq.github.io/icode-dive/agent-voice/)
- [Protocol](protocol.md)
- [README · Desktop bridge and evaluation](../README.md#desktop-bridge-and-evaluation)
