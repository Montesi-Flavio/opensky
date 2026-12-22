# Evaluation protocol

iCode Dive evaluates Realtime models with a **voice-first** 16-task suite: every task uses a 16 kHz audio prompt, screen frames, tool-loop verification and a spoken reply. Typed text input is tracked separately as an input-modality compatibility check. The legacy Win32 `dive-eval` protocol is kept below for history.

## Current Realtime evaluation (18 Dec 2026)

Qualification gate: a model enters the main table only if its hosted realtime API supports native audio in/out, screen frames and structured Function Calling in the same session. GLM-Realtime Flash does not qualify (video mode lacks Function Calling) and is retained below as a non-qualifying report. OpenAI gpt-realtime-2.1 is a qualified candidate pending adapter and API key.

| Model | Voice-first 16-task suite (3 runs) | Notes |
|---|---|---|
| Qwen-Omni-Realtime | **12/16 (75%) per run — 36/48** | 0/3 scroll-to-Launch; 0/9 ambiguous voice tasks; native text input supported |
| Gemini 4 Live | **35/48 (73%) — runs 12/16, 12/16, 11/16** | 0/3 scroll-to-Launch; 0/9 ambiguous voice tasks; strong screen reading / voice grounding / tool calling; spoken barge-in/recovery 3/3; typed text supported; free tier sufficient; spoken-number transcript corrected from raw 33/48 |
| Doubao-Seed-Realtime-1.0 | **28/48 (58%) — runs 9/16, 11/16, 8/16** | tool-argument corruption; 0/3 scroll-to-Launch; 0/9 ambiguous voice tasks; text input unsupported |
| OpenAI gpt-realtime-2.1 | **pending** | Qualified candidate; adapter + API key not yet available |

Not qualified: **GLM-Realtime Flash** — 15/48 (31%), video mode lacks Function Calling ([report](./evaluation/results/2026-12-18-glm-realtime.md)).

**Harness update (18 Dec 2026):** with the clarification prompt, pre-action clarification gate and structured `ask_clarification` tool enabled by default, the same suite improved without changing adapters: Qwen **36/48 → 44/48 (92%)**, Gemini **35/48 → 42/48 (88%)**; ambiguous-instruction tasks went **0/9 → 8/9 (Qwen)** and **0/9 → 7/9 (Gemini, 9/9 by semantic review)**; clear tasks did not regress and had **0/39 false blocks** for both models. Qwen sessions auto-enable the Qwen 3.8 Omni grounder from workspace + API key; it lifted Qwen scroll-to-Launch from 0/3 to 2–3/3 in prefer mode (2/3 in query-only require mode) but added ~4–6 s p95 tool latency and remains unreliable on Gemini (1/3). The numbers in the table above are the original baseline runs; see [Harness update](./evaluation/results/2026-12-18-harness-clarify-grounder.md).

**Verdict:** today's flagship Realtime models are reliable executors for explicit, short multi-step voice commands — not independent planners for ambiguous or long-horizon work. All three qualified models scored 0/9 on ambiguous instructions and 0/3 on scroll-to-Launch; Doubao also lost multi-step reliability to malformed tool arguments. Clarification, task decomposition and success verification belong to the harness, not the model. OpenAI is pending.

Reports: [Qwen-Omni-Realtime](./evaluation/results/2026-12-17-qwen.md) · [Doubao-Seed-Realtime-1.0](./evaluation/results/2026-12-17-doubao-seedrealtime.md) · [Gemini 4 Live](./evaluation/results/2026-12-18-gemini-live.md) · [GLM-Realtime (not qualified)](./evaluation/results/2026-12-18-glm-realtime.md) · [Reports index](./evaluation/results/README.md). Evaluation framework: [How do you evaluate a Realtime model?](https://icodehq.github.io/icode-dive/evaluating-realtime-models/).

Reproduce locally with `sidecar/cmd/dive-bench`, `sidecar/internal/eval`, `eval/tasks-voice.json` and the fixture assets under `eval/fixtures/`; see [`eval/README.md`](../eval/README.md). Credentials are read from environment variables only and are never passed as flags or written to reports.

## Legacy Win32 `dive-eval` protocol

iCode Dive also ships an older evaluation harness (`dive-eval`) and a fixed fixture app so claims about computer-use behaviour can be reproduced instead of asserted.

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

The Orb for coding agents is designed to follow the same journaled
loop: after voice confirmation, the grounded prompt and your coding agent
execution events become steps with inputs, results, timings and raw events, so they
can be inspected and replayed alongside desktop actions.

## Current status (as of 18 Dec 2026)

- Sidecar Go test suite: `cd sidecar && go test ./...` passes; 167 `Test*` functions
  across the sidecar packages, including Linux, Windows and macOS CI builds.
- Evaluation harness: `sidecar/internal/eval` and `sidecar/cmd/dive-eval` are in the
  repository with the 10 fixed task definitions above and a Win32 fixture app.
- Desktop shell: typecheck, build and packaged smoke run in CI.
- Real-model Realtime benchmark runs: qualified results published for Qwen-Omni-Realtime, Doubao-Seed-Realtime-1.0 and Gemini 4 Live on the voice-first 16-task suite (see reports above). GLM-Realtime Flash is retained as a non-qualifying case (video mode lacks Function Calling); OpenAI gpt-realtime-2.1 is a qualified candidate pending adapter and API key. `gemini-live-1` and `gemini-live-duplex-1` use the separate Live Interactions API and have not been benchmarked.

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
- [The Orb for coding agents](https://icodehq.github.io/icode-dive/agent-voice/)
- [Protocol](protocol.md)
- [README · Desktop bridge and evaluation](../README.md#desktop-bridge-and-evaluation)
