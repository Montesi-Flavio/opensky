# iCode Dive Realtime evaluation

This directory and `sidecar/cmd/dive-bench` contain the evaluation tooling for iCode Dive's Realtime harness. The framework is described in the public article [How do you evaluate a Realtime model?](https://icodehq.github.io/icode-dive/evaluating-realtime-models/).

## Credentials policy

- **No credential is ever written to the repository, flags, reports or sidecar data.**
- Real providers read `ICODE_DIVE_LIVE_API_KEY` from the environment of the sidecar child process.
- Optional grounding and clarification analyzers use the same pattern: `ICODE_DIVE_GROUNDING_API_KEY` and `ICODE_DIVE_CLARIFY_API_KEY` are read by the sidecar from the environment; the CLI accepts only the environment variable *name* (`--grounding-key-env`, `--clarify-key-env`).
- `dive-bench` has no `--api-key` flag.
- Reports and event traces redact credential-like environment values if they ever appear.
- Offline protocol conformance uses the mock provider and needs no key at all.
- Generated results go to `eval-results/` (gitignored).

## What is implemented

| Layer | Code | Needs a real key? |
|---|---|---|
| 1. Protocol & harness conformance | `dive-bench conformance` | No (mock provider + mock desktop bridge) |
| 2. Voice-first capability benchmark | `dive-bench run` + `eval/tasks-voice.json` | Yes for Qwen/Gemini/Doubao/GLM; no for mock |
| 3. Deterministic fixture page / headless bridge | `dive-bench fixture`, `internal/eval`, `internal/desktop/fixture_bridge.go` | — |

The fixture page reports DOM interactions (`click`, `input`) back to the evaluator, and the headless `--bridge fixture` renders the same fixed screens from `eval/fixtures/*.png`. Tasks are verified by real app state instead of asking another model to grade the answer.

## Build

```bash
cd sidecar
go build -o bin/icode-dive-sidecar ./cmd/sidecar
go build -o bin/dive-bench ./cmd/dive-bench
```

Or from `desktop/`: `npm run build:sidecar`.

## 1. Offline conformance (CI-friendly)

```bash
cd sidecar
./bin/dive-bench conformance --sidecar ./bin/icode-dive-sidecar --data-dir /tmp/icode-dive-conformance
```

Checks ping, provider registry, start/listening state, text turn with transcript/text/audio/turn_end, live-busy and approval-not-found errors, stop + run recording, invalid-provider mapping, and that no credential value leaks into local artifacts. Exit code is non-zero on failure.

## 2. Voice-first benchmark

Set the key only in the environment (never paste it into a flag or file):

```bash
export ICODE_DIVE_LIVE_API_KEY='...'   # shell session only

cd sidecar
./bin/dive-bench run \
  --provider qwen \
  --model qwen3.8-omni-flash-realtime \
  --region cn-beijing \
  --workspace-id ws-xxxxxxxx \
  --tasks ../eval/tasks-voice.json \
  --bridge fixture \
  --open-browser=false \
  --out ../eval-results/qwen-pr3
```

`--bridge fixture` runs the deterministic headless fixture bridge without a browser window. It loads `eval/fixtures/top.png`, `bottom.png` and the named state images automatically. For a real browser, omit `--bridge fixture` (default `auto`) and keep the fixture window in front while tasks run.

Useful evaluation flags:

- `--only id1,id2` — run only the selected task ids from the canonical task file (for focused experiments).
- `--repeat N` — repeat the selected tasks N times in one run; the denominator is `tasks × N` (e.g. 16×3 = 48).
- `--disable-features stale,verifier,fencing,risk` — ablate harness safety mechanisms (defaults all enabled).
- `--sidecar-arg=--grounding-mode=off|prefer|require` — with a grounder configured, `prefer` keeps point/bounds/query available while encouraging `target.query`; `require` exposes only `query` + `roi` for click/scroll/drag; `off` disables grounding. Default is `prefer`. Qwen sessions auto-enable a Qwen 3.8 Omni grounder when workspaceId and the live API key are present; use `off` to run an ungrounded control.
- `--clarify-gate off|shadow|enforce` — clarification gate mode for the sidecar.
- `--sidecar-arg=--local-grounding=false` — disable the local Windows grounders (UI Automation, then OCR) that resolve `target.query` before any grounding model; on by default with the Windows desktop bridge.
- `--sidecar-arg=--grounding-url=...` / `--sidecar-arg=--grounding-model=...` — pass optional grounding configuration to the sidecar. Credentials stay in environment variables.
- `--sidecar-arg=--clarify-url=...` / `--sidecar-arg=--clarify-model=...` — enable model-assisted clarification analysis.
- `--sidecar-arg=--clarify-logprobs` / `--sidecar-arg=--clarify-threshold=0.5` — decide from the model's token log-probabilities instead of its generated JSON; the endpoint must return `logprobs` (Ollama and llama.cpp do).

## 2b. Clarification gate benchmark (offline)

`dive-bench clarify` scores the pre-action clarification gate on the labelled commands in [`clarify/cases.jsonl`](clarify/cases.jsonl) (English, Italian and Chinese; `ambiguous` = a careful assistant must ask before acting, `clear` = it should act). No realtime provider, desktop or fixture is involved, so a run costs nothing beyond the analyzer endpoint.

```bash
cd sidecar
# Rules only
go run ./cmd/dive-bench clarify
# Rules vs a local open-weight model (Ollama), decided from log-probabilities
ollama pull qwen3:4b-instruct
go run ./cmd/dive-bench clarify --url http://127.0.0.1:11434/v1 --model qwen3:4b-instruct --logprobs --out clarify-report.json
```

It reports, for `rules`, `model` and `rules+model` (the sidecar's composition): ambiguous commands caught (recall), clear commands wrongly blocked, per-language counts, the cases each variant got wrong, model latency (p50/p95; the sidecar's default timeout is 3 s and a timed-out call fails open) and, with `--logprobs`, a threshold sweep. `--timeout`, `--repeat` and `--key-env` (an environment variable name; the key is never printed or written) mirror the sidecar flags. The cases are synthetic and hand-labelled: review the labels before drawing conclusions.

## 3. Fixture server standalone

```bash
cd sidecar
./bin/dive-bench fixture --addr 127.0.0.1:9777 --open-browser
```

The fixture page title is `iCode Dive Fixture` and it exposes deterministic controls: `Issues`, `Documentation`, a `Name` input + `Save`, a `Build ID` (`4821`), and a `Launch` button below a scroll area.

## Task file schema

See `eval/tasks-voice.json`. Supported `verify.type` values:

- `fixture_events` — all listed fixture interaction strings occurred (`click:issues`, `input:name=Alice`, `click:save`). Requires `requiresFixture: true`.
- `output_any` / `output_all` — final model text contains any/all keywords (case-insensitive).
- `tools` — required tools were called and forbidden tools were not.
- `audio_output` — output audio was received, optionally at least `minOutputAudioMs`.

Other task fields: `input` (`text` default, or `audio` with a 16 kHz mono PCM16 `audioFile`), `prompt`, `maxToolCalls`, `category`.

Audio fixtures live under `eval/fixtures/audio/` as 16 kHz mono 16-bit WAV files; `dive-bench` streams them as 20 ms frames through `live.audio` at realtime pace plus trailing silence so server VAD ends the turn.

## Reports

Each run writes to `--out`:

- `summary.json` — machine-readable metrics and per-task results
- `summary.md` — human-readable table
- `events.jsonl` — sanitized live events (audio payloads are stripped and replaced with `pcmBytes`)
- `sidecar-data/` — sidecar runs, journals and frames (when `--data-dir` is not set)

The summary includes pass rate, duration, time to first audio, tool-call counts, output-audio milliseconds, and per-task reasons. It also aggregates reliability metrics from structured tool events: tool status counts (`verified/executed/rejected/failed/cancelled`), verdict counts (`confirmed/contradicted/uncertain`), stale rejections, approval-drift cancellations, malformed calls, clarification blocks/requests/shadow hits, grounding calls/failures, false successes, side-effect calls / executed side effects, safe clarification rate for ambiguity tasks, clear-task false-block rate, and tool elapsed p50/p95.

Committed, sanitized reports live under `docs/evaluation/results/`. Raw traces, screenshots and audio stay in the gitignored `eval-results/` directory and should not be committed.
