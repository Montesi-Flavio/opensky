<h1 align="center">
  <img src="assets/logo/opensky-icon.png" alt="iCode Dive" width="64" valign="middle" />
  iCode Dive
</h1>

<p align="center">
  <strong>Open-source, local-first computer-use runtime for Windows.</strong><br/>
  Turn a spoken or typed goal into desktop actions you can watch, approve, and audit —
  with local or cloud models, and your own controls out of the model's view.
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/icodehq/icode-dive?style=flat&color=08C"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/github/license/icodehq/icode-dive?style=flat&color=08C"></a>
  <img alt="Platform: Windows x64" src="https://img.shields.io/badge/platform-Windows%20x64-08C?style=flat">
  <img alt="Telemetry: none" src="https://img.shields.io/badge/telemetry-none-08C?style=flat">
  <img alt="Status: Phase 3C pre-1.0" src="https://img.shields.io/badge/status-pre--1.0-orange?style=flat">
</p>

<p align="center">
  <a href="https://icodehq.vercel.app/"><strong>Website</strong></a> &nbsp;·&nbsp;
  <a href="#how-it-compares"><strong>How it compares</strong></a> &nbsp;·&nbsp;
  <a href="#features"><strong>Features</strong></a> &nbsp;·&nbsp;
  <a href="#architecture"><strong>Architecture</strong></a> &nbsp;·&nbsp;
  <a href="#install"><strong>Build &amp; install</strong></a> &nbsp;·&nbsp;
  <a href="#roadmap"><strong>Roadmap</strong></a>
</p>

<p align="center">
  <sub>Formerly OpenSky · open-source, local-first computer-use runtime for Windows.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/console-history.png" alt="iCode Dive Console showing a task's readable steps, frame preview, plan, raw events, and saved task history" width="960" />
</p>

<p align="center">
  <sub>The unified Console: searchable history, readable steps, frame previews, and full raw events in one workspace.</sub>
</p>

## What is iCode Dive?

iCode Dive is an open-source computer-use runtime: a floating Dive Bar, an on-demand Console workspace, a transparent target Overlay, and a target-anchored Confirm Pill, driven by a single Go sidecar.

Say or type a goal. iCode Dive observes the active window, asks a vision-capable model what to do, checks the action against your policy, shows what it is about to do on the target, and records every step. Side-effect actions can require explicit approval, run automatically, or stop at a dry-run plan. Your interaction surfaces are excluded from model screenshots by default.

**Status: Phase 3C (pre-1.0).** The Go sidecar, Windows desktop bridge, evaluation harness, Electron UI shell, push-to-talk voice input, managed local whisper.cpp speech-to-text, floating Dive Bar, Console workspace, Dive Overlay, Confirm Pill, first-run Onboarding, dry-run preview, history replay, tray and Windows x64 NSIS packaging are working. There is no signed public release yet.

## Why iCode Dive?

- **Local-first, not cloud-locked.** Any OpenAI-compatible Chat Completions or Anthropic-compatible Messages endpoint works, including local runtimes such as Ollama, vLLM and LM Studio. Cloud providers are opt-in configuration. The built-in mock model keeps development and tests fully offline.
- **Safe by default.** Only the active window is captured. Side-effect tools pass through dry-run / review / auto policy, optional approval, action limits, rate limits and no-change / repeat-call / repeat-click loop guards. Run history is written locally as JSONL and frames.
- **Approval where your eyes are.** Coordinate actions raise a Confirm Pill next to the target with a countdown ring, hover-to-pause, `Return`/`Esc` shortcuts and focus release back to the target. Actions without an anchor stay in the Dive Bar. A per-display overlay rings the target and draws drag lines.
- **Readable, auditable runs.** Structured events become human steps (`Looked at the screen`, `Clicked`, `Typed "..."`, `Finished — ...`) with timings, inputs, results, raw events, frame strips, Copy log and Copy JSONL. History replay is renderer-only and never executes anything.
- **Dry-run preview and replay.** Try a live dry run from Onboarding's Safety step: the foreground window is observed once, planned actions appear on the overlay, and nothing is approved, executed or saved to history. Replay past runs step by step with frame-local target highlights.
- **Voice included, locally.** Hold `Ctrl+Shift+Space` to talk. AudioWorklet capture, energy VAD trimming and a managed local `whisper-server` keep speech on your machine; an OpenAI-compatible STT endpoint remains available if you configure one.
- **Windows-first, cross-platform core.** The Windows desktop bridge is native (GDI capture, DWM bounds, `SendInput`, Per-Monitor DPI mapping). The harness, tools, policy, model clients, voice session and RPC layer are platform-neutral and tested on Linux and macOS in CI.
- **Agent-native.** Electron is a pure UI shell. All runtime logic lives behind a JSON-RPC 2.0 sidecar over NDJSON stdio, so the same core can be driven by a CLI, a test harness or another client.
- **No account, no telemetry.** There is no hosted service, analytics SDK, install ID or account requirement. API keys are read from environment variables and never exposed through RPC or logs.

## How it compares

Public information as of **December 16, 2026**; check each project for current details.

| Project | Source / license | Platforms | Models & data path | Control & safety |
|---|---|---|---|---|
| **OpenAI Skydive** | Closed source | macOS in the ChatGPT desktop app; Windows planned | Cloud-only GPT-6.1 Terra; streams live desktop video and raw audio tokens to the model | Move the mouse to take over; double-`Esc`, on-screen button or shortcut stop; brief review before some actions; usage via ChatGPT Pro / Business Premium plans |
| **iCode Dive** | Apache-2.0 | Windows x64 desktop app and NSIS installer; Linux/macOS sidecar builds tested in CI, native bridges planned | Any OpenAI-compatible or Anthropic-compatible endpoint, local or cloud, plus mock; screenshot-per-step active-window capture, latest frame in context | Dry-run / review / auto policies; Confirm Pill and Dive Bar approvals; target Overlay; dry-run preview and replay; loop guards; local audit logs; app UI content protection |
| **Agent S** | Apache-2.0 | macOS, Windows and Linux (framework and desktop installers) | Ollama, OpenRouter and cloud endpoints; vision/screen-driven agent framework with local VM sandbox options | Action approvals in "This Mac" mode; sandboxed local Linux VM option; research-oriented benchmark work |
| **UI-TARS Desktop** | Apache-2.0 | Windows, macOS and browser | Open-weight UI-TARS / Seed vision-language models; local and remote computer operators plus SDK | Vision-driven GUI agent and browser operator; repository is a public read-only archive since November 2026 |
| **Cua** | MIT core; some components FSL-1.1-MIT | Windows, macOS and Linux drivers; local VMs and containers | Bring your own agent and model; drivers, SDKs, CLI/MCP and sandbox runtime | Sandbox-first isolation, Spaces VMs, evaluation and trajectory tooling; not a turnkey assistant |

**Where Skydive is ahead.** Skydive's continuous live video and audio-token streaming to GPT-6.1 Terra is a genuinely faster interaction model: OpenAI reports 17× faster response on Default, 26× on Fastest, and OSWorld 2.1 task times around 2 minutes versus 11 minutes for its previous computer-use stack. iCode Dive currently observes one active-window screenshot per step, has not published an OSWorld 2.1 score, and is Windows-first while Linux and macOS native bridges are still pending.

**Where iCode Dive differs.** Skydive is closed-source, macOS-first, cloud-only, plan-gated and streams the whole desktop to ChatGPT. iCode Dive is Apache-2.0, Windows-first today, points at local models as easily as cloud endpoints, captures only the active window, and puts explicit approvals, target overlays, dry-run preview/replay and local audit logs at the center of the experience.

Other open-source options worth knowing: [Open Interpreter](https://github.com/OpenInterpreter/open-interpreter) (AGPL-3.0, code-execution and GUI hybrid) and accessibility-tree-first Windows agents such as [Windows-Use](https://github.com/Jeomon/Windows-Use) (MIT, UI Automation based) take different trade-offs from iCode Dive's screenshot-based, policy-first runtime.

<sub>Comparison sources: [OpenAI — Meet Skydive](https://openai.com/index/meet-skydive/) · [Agent S](https://github.com/simular-ai/agent-s) · [UI-TARS Desktop](https://github.com/bytedance/UI-TARS-desktop) · [Cua](https://github.com/trycua/cua). Figures are vendor-reported; no benchmark claim is ours until it is measured and published.</sub>

## Product tour

<p align="center">
  <img src="assets/screenshots/onboarding-dry-run.png" alt="iCode Dive Setup Safety step showing a completed dry run that planned one click without executing it" width="380" />
  &nbsp;&nbsp;
  <img src="assets/screenshots/confirm-pill.png" alt="Confirm Pill asking to review a Click action with Deny and Allow buttons and a countdown" width="470" />
</p>

<p align="center">
  <sub>First-run Onboarding can run a live dry-run preview; side-effect actions raise a target-anchored Confirm Pill with countdown, Deny and Allow.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/console-replay.png" alt="Console Replay dry-run showing step 2 of 3 with a target highlight on the frame and Pause and Stop controls" width="960" />
</p>

<p align="center">
  <sub>Replay dry-run plays a saved task inside the renderer with frame-local target highlights — no actions run and no new history is created.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/settings-privacy.png" alt="Privacy & Logs settings showing screen capture protection enabled and the local data directory" width="960" />
</p>

<p align="center">
  <sub>Grouped Settings with environment locks, live screen-capture protection and local-only data storage.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/dive-bar.png" alt="The floating Dive Bar with ask input, history and settings buttons, microphone button, and hold-to-talk shortcut hint" width="560" />
</p>

<p align="center">
  <sub>The Dive Bar stays out of the way for typing or push-to-talk, then reports progress, approvals and results.</sub>
</p>

## Features

### Safe approvals and visual feedback

- **Confirm Pill** — approvals for coordinate-bearing actions appear next to the target (below it, or above when space is tight) with a countdown ring, hover-to-pause, `Return`/`Esc` when focused, automatic denial on timeout and focus release back to the target. Actions without an anchor stay in the Dive Bar approval card.
- **Dive Overlay** — a per-display transparent click-through overlay draws target rings, drag lines and model `mark` labels. It never takes focus, is excluded from screen capture and hides while Console is open.
- **Inline approvals** — Allow/Deny with a readable action summary and input preview; no forced Console popup. The target window regains foreground before the task resumes.
- **Dry-run policy** — `dry-run`, `review` and `auto` modes with per-action limits, rate limits, single-use request IDs and loop guards. Dry-run mode keeps read-only observation working while blocking side-effect execution.
- **Content protection** — Dive Bar, Console, Dive Overlay and Confirm Pill are excluded from model screenshots and screen-sharing capture by default. Toggle in **Settings → Privacy & Logs**, or set `ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1` for remote demos. The Onboarding window is intentionally not protected so setup remains visible over remote desktop.

### Dry-run preview and history replay

- **Onboarding dry run** — the Safety step hides Setup briefly, observes the foreground window once, asks the selected model to plan actions, draws planned clicks on the target overlay, and restores Setup with a summary such as `Planned 1 step. Nothing was clicked or typed.` No approval prompts, execution, journal or run history are created, and temporary preview frames are removed when the preview ends.
- **Replay dry-run** — saved task details include a renderer-only playback with Pause/Resume/Stop, frame-local target rings and labels (`Would click`), and a final `Replayed N steps. Nothing was clicked or typed.` banner. It never creates a new run or executes tools.
- **Readable task steps** — sidecar events aggregate into human steps with status badges (`active`, `waiting`, `planned`, `done`, `failed`, `denied`, `stopped`), durations, approval wait time, expandable input/result/raw events and step-linked frame previews in live and history views.

### Console workspace and settings

- **Unified Console** — sidebar with task search, Today / Yesterday / Earlier grouping, a pinned current task and saved history with inline Clear history confirmation. Live and history details share one component: steps, frame strip, plan, notices, Copy log, Copy JSONL and Open run folder.
- **Eight grouped Settings sections** — General, Model & Protocol, Voice, Approval & Safety, Desktop & Bridge, Shortcuts, Privacy & Logs and About. Field-level environment-variable locks, dirty-section indicators, inline **Check model**, Discard/Save with Saving → Restarting runtime → Saved progress, and a live content-protection toggle.
- **Dive Bar, Console and tray** — single-instance lock, close-to-tray with tray menu (Show Dive Bar / Open Console / Stop / Quit), and persistent `settings.json` with sidecar restart. Settings never store secrets.

### Local and cloud models

- **Generic protocols** — streaming OpenAI-compatible Chat Completions and Anthropic-compatible Messages clients handle text, tool calls and the latest frame as image input. Choose protocol, base URL, model, auth scheme and API-key environment variable; nothing is hardcoded to one vendor.
- **Connectivity check** — `model.check` reports availability, known vision capability and latency without exposing credentials.
- **Stream integrity** — both clients treat a stream that ends without a finish/stop reason or terminator as an error instead of accepting a truncated or empty reply.

### Desktop bridge and evaluation

- **Windows bridge** — active-window GDI capture, DWM window bounds, Per-Monitor DPI coordinate mapping, mouse / keyboard / scroll / drag input, and URL/app launching. Actions target the observed active window; an active-window mismatch is rejected rather than clicking the wrong app.
- **Evaluation harness** — `dive-eval`, a Win32 fixture app and 10 fixed tasks under `tests/tasks/` covering clicks, typing, lists, scroll, drag, replace, guards and failure paths.
- **Preview sessions** — isolated dry-run preview sessions reuse the real model loop and observe tool while intercepting side-effecting tools as planned steps; they write no run files.

### Voice and local speech-to-text

- **Push-to-talk** — AudioWorklet capture of 16 kHz mono PCM16, energy-based VAD trimming, WAV encoding and transcription; transcript auto-submit is configurable. Global `Ctrl+Shift+Space` hold-to-talk and `Esc × 2` emergency stop on Windows.
- **Managed local whisper.cpp** — sidecar-managed `whisper-server` child process with background model loading, health checks, startup timeout and clean shutdown. A cross-platform fetch script pins whisper.cpp artifacts with SHA256 verification.
- **Pluggable STT** — `mock`, `local-whisper`, or an external `openai-compatible` endpoint.

### Onboarding and packaging

- **First-run Onboarding** — a 520×600 setup flow for model connection and check, runtime / screen capture / microphone checks, a push-to-talk test with text-only fallback, approval policy selection, dry-run preview and a summary before starting the Dive Bar. Completion persists in `settings.json`; Settings → General reopens the guide. Set `ICODE_DIVE_SKIP_ONBOARDING=1` for automated runs.
- **Windows x64 packaging** — electron-builder NSIS installer bundles the compiled sidecar, whisper.cpp runtime and base model, icon, `LICENSE` and `THIRD_PARTY_NOTICES.md`. A packaged smoke run checks sidecar ping, bundled whisper discovery, Dive Bar render and a screenshot before upload. Unsigned builds are the default; `WINDOWS_CSC_LINK` / `WINDOWS_CSC_KEY_PASSWORD` enable signing and Authenticode verification in CI.

## Privacy by default

iCode Dive has no hosted account service, no analytics SDK and no telemetry endpoint. Settings, run journals and frames stay in the local app data directory.

| Path | When | What leaves the machine | Where |
|---|---|---|---|
| **Model request** | A task, dry-run preview or **Check model** | Task text, conversation context, tool results and the latest active-window frame image | The endpoint you configured — a local URL stays local; a cloud provider receives it under your agreement with that provider |
| **Local speech-to-text** | Voice input with `local-whisper` | Recorded audio is processed by the local `whisper-server` child process | Your machine |
| **External speech-to-text** | Only if you configure `openai-compatible` STT | Recorded speech audio | The STT endpoint you configured |
| **Asset download** | Only when you run `fetch-whisper.mjs` | Standard HTTPS request for pinned whisper.cpp/model artifacts | GitHub Releases or source hosts |

- API keys stay in environment variables. They are never returned through RPC, rendered in the UI, or written to logs.
- Active-window capture is the default observation boundary; iCode Dive does not stream the whole desktop or microphone continuously.
- The `mock` model and mock STT provider keep development, onboarding checks and E2E tests fully offline.
- If privacy behavior ever changes, it will be opt-in, off by default and recorded in the changelog.

## Architecture

Electron is a pure UI shell. All runtime logic lives in one Go sidecar process.

```text
       Text or push-to-talk voice
                  │
                  ▼
┌──────────────────────────────────────────────┐
│ Electron UI shell (React renderer + preload) │
│  Dive Bar · Console · Dive Overlay ·         │
│  Confirm Pill · Onboarding · Tray            │
└──────────────────┬───────────────────────────┘
                   │ JSON-RPC 2.0 over NDJSON stdio
                   ▼
┌──────────────────────────────────────────────┐
│ Go sidecar                                   │
│  harness loop     plan → tool call → policy  │
│                   → execute → observe        │
│  context budget   thumbnails, latest frame,  │
│                   compaction summaries        │
│  model clients    OpenAI-compatible,         │
│                   Anthropic-compatible, mock │
│  tools            observe, observe_region,   │
│                   wait_for_change, plan,     │
│                   mark, click, type, press,  │
│                   scroll, drag, open_url,    │
│                   open_app, done, fail       │
│  policy           dry-run / review / auto,   │
│                   limits, guards, approvals  │
│  desktop bridge   Windows GDI/DWM/SendInput  │
│                   or mock                    │
│  storage          run.json, journal.jsonl,   │
│                   JPEG frames; preview temp  │
│  voice            VAD/WAV, whisper.cpp, STT  │
└──────────────────────────────────────────────┘
```

### How a task runs

1. **Submit** from the Dive Bar by typing or releasing push-to-talk. Electron hands focus back to the target window before calling `task.submit`.
2. **Plan** — the model receives the task, recent history and the latest frame. It returns text or tool calls through the configured streaming protocol.
3. **Gate** — the policy engine allows read-only tools, may require approval for side effects, or denies/limits actions. Review approvals are delivered as events; the UI raises a Confirm Pill or Bar approval card and returns a single-use `confirm.response`.
4. **Act** — the sidecar verifies the active window still matches the observation, runs pre-action waits, executes the tool through the desktop bridge and emits structured events (`tool_call`, `state`, `frame`, `tool_result`, `plan_updated`, `mark`, `approval_request`, `approval_resolved`, `run_end`).
5. **Remember** — only thumbnails and the latest frame stay in model context; older rounds compact into summaries, carrying earlier summaries and failure evidence forward across repeated compaction.
6. **Record** — every event is written to the run journal; settings, copy log, JSONL export and history replay read from local data.

Preview sessions use the same loop with a dry-run task: read-only tools run normally, side-effecting tools are intercepted as planned steps, approvals are never requested, no journal or run metadata is written, and temporary frames are cleaned before `preview.end`.

### Security and trust boundaries

- The renderer runs with `contextIsolation: true` and `nodeIntegration: false`; preload exposes named operations only.
- The sidecar owns tools, policy, model calls, storage and approvals; the renderer cannot execute tools directly.
- Approval request IDs are single-use and time-bounded; loop guards stop repeated no-change or repeated-click patterns.
- Run folders and frame reads stay inside the local data directory; frame paths are validated before reading or revealing.
- Content protection excludes app windows from model screenshots and screen capture on Windows; remote-demo opt-out is explicit.
- The sidecar is a local child process speaking NDJSON over stdio, not a network service.

## Install

There is **no signed public release yet**. The `release.yml` workflow builds a GitHub Release installer when a matching `v<package.json version>` tag is pushed; local builds produce the same NSIS installer with `npm run package`.

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/releases"><img alt="GitHub Releases" src="https://img.shields.io/badge/releases-coming%20soon-2b3440?style=flat"></a>
  <a href="#build-from-source"><img alt="Build from source" src="https://img.shields.io/badge/build-from%20source-08C?style=flat"></a>
</p>

Unsigned Windows builds trigger SmartScreen on first launch. CI signs and verifies Authenticode when `WINDOWS_CSC_LINK` and `WINDOWS_CSC_KEY_PASSWORD` are configured.

<details>
<summary><strong>Build from source</strong></summary>

**Requirements:** Go 1.26+, Node.js 24+ (`.nvmrc` pins 24) and Git; building the Windows target works on Windows or from WSL2.

```bash
# 1. Sidecar tests and Windows cross-build
cd sidecar
go test ./...
GOOS=windows GOARCH=amd64 go build -o bin/icode-dive-sidecar.exe ./cmd/sidecar

# 2. Desktop shell
cd ../desktop
npm install
npm run typecheck
npm run build
npm start

# 3. Windows x64 NSIS installer + packaged smoke
cd ..
node sidecar/scripts/fetch-whisper.mjs --platform win32-x64 --model base
cd desktop
npm run package -- --platform win --arch x64
# Outputs:
#   release/iCode-Dive-<version>-win-x64-setup.exe
#   release/smoke-bar.png
```

From WSL without a Windows Go toolchain, cross-build the sidecar first and skip the rebuild step inside packaging:

```bash
GOOS=windows GOARCH=amd64 go build -o sidecar/bin/icode-dive-sidecar.exe ./cmd/sidecar
cd desktop
npm run package -- --platform win --arch x64 --skip-build
```

Local E2E probe scripts currently live outside the repository because they need an interactive Windows desktop; CI covers unit tests, cross-platform builds, desktop builds, packaging and packaged smoke.

</details>

### Model configuration

Two generic streaming protocols; no vendor is hardcoded:

```bash
# OpenAI-compatible Chat Completions (OpenAI, DeepSeek, local vLLM/LM Studio, ...)
ICODE_DIVE_PROVIDER=openai-compatible
ICODE_DIVE_BASE_URL=https://api.deepseek.com/v1
ICODE_DIVE_MODEL=deepseek-flash
ICODE_DIVE_API_KEY=...

# Anthropic-compatible Messages
ICODE_DIVE_PROVIDER=anthropic-compatible
ICODE_DIVE_BASE_URL=https://api.deepseek.com/anthropic
ICODE_DIVE_MODEL=deepseek-flash[1m]
ICODE_DIVE_API_KEY=...
ICODE_DIVE_AUTH_SCHEME=bearer          # or x-api-key (default)
ICODE_DIVE_ANTHROPIC_VERSION=2023-06-01
ICODE_DIVE_MAX_TOKENS=8192
```

- `ICODE_DIVE_API_KEY_ENV` (or `--api-key-env`) selects which environment variable holds the API key; the key is never exposed through RPC or logs.
- For a local OpenAI-compatible server, point `ICODE_DIVE_BASE_URL` at its `/v1` endpoint; use a vision-capable model since the latest active-window frame is sent as image input.
- For local development, copy `desktop/.env.example` to `desktop/.env.local` (gitignored); Electron loads it in dev mode only.
- First-run Onboarding appears for fresh profiles until completed. For automated runs, set `ICODE_DIVE_SKIP_ONBOARDING=1`; packaged smoke bypasses onboarding automatically.
- **Settings** persists non-secret settings to `userData/settings.json` and restarts the sidecar on save; environment variables take precedence and appear as locked fields.
- **Check model** in Settings or Onboarding calls `model.check` and reports availability, vision capability and latency.

### Voice configuration

Local transcription is the default path once whisper assets are present:

```bash
# Windows x64: downloads the pinned whisper.cpp build + base model
# Linux/macOS: builds whisper-server from the pinned source with cmake
node sidecar/scripts/fetch-whisper.mjs --model base

# The desktop app auto-detects sidecar/bin/whisper/manifest.json and starts
# the sidecar with --stt-provider local-whisper. Manual invocation:
#   --stt-provider local-whisper --whisper-bin <path> --whisper-model <path>
#   --whisper-threads 0 (auto) --stt-language auto|zh|en
```

External OpenAI-compatible STT remains available:

```bash
ICODE_DIVE_STT_PROVIDER=openai-compatible
ICODE_DIVE_STT_BASE_URL=http://127.0.0.1:8080/v1
ICODE_DIVE_STT_MODEL=whisper-large-v3-turbo
# optional: ICODE_DIVE_STT_API_KEY (read from the environment only)
```

### CI and releases

<details>
<summary><strong>Workflow details</strong></summary>

`.github/workflows/ci.yml` runs on pushes to `master`, pull requests, manual dispatch, and via `workflow_call` from the release workflow:

- **Sidecar** — Linux runs `go mod tidy -diff`, `gofmt`, `go vet`, `go test -race ./...`, `go build ./cmd/...` and cross-platform `go vet`; Windows runs `go vet`, `go test` and `go build`; macOS runs x64 and arm64 with `-race`.
- **Desktop build** — Linux runs `npm ci`, `npm run typecheck`, `npm run build` and uploads the output; Windows compiles the sidecar via `npm run build:sidecar`, verifies the bundle and uploads it.
- **Windows installer** — fetches and caches pinned whisper.cpp artifacts, builds the NSIS installer with `npm run package`, runs the packaged smoke and uploads `windows-installer` (setup exe, blockmap, smoke screenshot).
- **CI gate** — aggregates required jobs so branch protection only needs one required status check.

`.github/workflows/release.yml` runs on `v*` tags or manual dispatch of an existing tag: it checks that the tag matches `desktop/package.json`, calls `ci.yml` via `workflow_call`, downloads the installer artifact and publishes a GitHub Release (prerelease for hyphenated versions).

Dependabot checks npm (`desktop`), Go (`sidecar`) and GitHub Actions weekly.

</details>

## Repository layout

```text
sidecar/        Go runtime, Windows bridge, tools, policy, model clients, eval and fixture app
desktop/        Electron + React + TypeScript UI shell, preload bridges and electron-builder packaging
tests/tasks/    10 fixed evaluation task definitions
assets/         Logo, branding and README screenshots
.github/        CI, release workflow, Dependabot and PR template
```

<details>
<summary><strong>Sidecar and desktop internals</strong></summary>

- `sidecar/internal/agent` — loop, structured events, context budget, compaction and loop guards.
- `sidecar/internal/model` — OpenAI-compatible and Anthropic-compatible streaming clients, mock model and connectivity checks.
- `sidecar/internal/tools` — observation, coordinate actions and terminal tools; `policy` holds mode evaluation, limits and approval requests.
- `sidecar/internal/service` — task lifecycle, preview sessions, approvals, run history, voice sessions and shutdown.
- `sidecar/internal/desktop` — bridge interfaces, thumbnail diffing and the Windows implementation; `cmd/fixture-app` is the Win32 evaluation target.
- `sidecar/internal/voice` — AudioWorklet protocol helpers, VAD/WAV encoding, whisper.cpp process manager and OpenAI-compatible STT client.
- `sidecar/scripts/fetch-whisper.mjs` — pinned cross-platform whisper.cpp/model fetch with checksums.
- `desktop/src/main` — Electron windows, sidecar lifecycle, focus restoration, Confirm Pill, Overlay, settings persistence, IPC and packaged smoke.
- `desktop/src/preload` — named API bridges for main window, Dive Bar, Overlay and Confirm Pill.
- `desktop/src/renderer` — React apps for Console, Dive Bar, Onboarding, Overlay and Confirm Pill; shared components for task details, steps and settings.
- `desktop/src/shared` — RPC types, settings schema, run-event aggregation, task log export and overlay/pill contracts.
- `desktop/scripts/package.mjs` — Windows x64 packaging, resource staging, artifact verification and packaged smoke.

</details>

## Development

Before sending a change:

```bash
cd sidecar
gofmt -l .
go vet ./...
go test -race ./...

cd ../desktop
npm run typecheck
npm run build
```

Model, voice, and capture environment variables used by E2E runs:

| Variable | Purpose |
|---|---|
| `ICODE_DIVE_BRIDGE` | `windows`, `mock`, or `auto` (default: Windows bridge on Windows, mock elsewhere) |
| `ICODE_DIVE_PROVIDER` / `_BASE_URL` / `_MODEL` / `_API_KEY_ENV` | Model protocol and endpoint selection |
| `ICODE_DIVE_POLICY` | `review` (default), `auto`, or `dry-run` |
| `ICODE_DIVE_PTT` | Set `off` to disable the global push-to-talk hook in automated runs |
| `ICODE_DIVE_STT_PROVIDER` | `mock`, `local-whisper`, or `openai-compatible` |
| `ICODE_DIVE_SKIP_ONBOARDING=1` | Skip the first-run setup window for fresh profiles |
| `ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1` | Temporarily disable capture exclusion for remote demos |
| `ICODE_DIVE_SMOKE=1` | Run the packaged smoke test at startup |
| `ICODE_DIVE_CONFIRM_TIMEOUT_MS` | Override Confirm Pill timeout in tests (clamped 1s–5m) |

## Roadmap

- **UI-4.3 interaction polish** — user-takeover pause when you start using mouse or keyboard, multi-display layout for Pill/Overlay/Bar, and Reduce Motion / accessibility improvements.
- **Signed release and updates** — CHANGELOG, signed Windows installer, update metadata and public GitHub Release.
- **Real-model evaluation** — reproducible DeepSeek-Flash and local vision-model runs against the fixture tasks, plus a published benchmark protocol.
- **Cross-platform desktop** — native Linux and macOS bridges and push-to-talk hooks; the sidecar and UI contracts are already platform-neutral.

## Known limitations

- Windows-only native bridge and installer today; Linux/macOS desktop bridges and global push-to-talk are not implemented yet.
- One active task at a time; no concurrent task queue.
- Screenshot-per-step loop rather than live video/audio streaming, so latency depends on the model and endpoint.
- No published OSWorld 2.1 score yet; the checked-in evaluation fixture is a 10-task Windows smoke/eval set.
- Pre-1.0: settings schema, run storage format and UI may still change; unsigned builds warn on first launch.

## Community and support

- **Website:** [icodehq.vercel.app](https://icodehq.vercel.app/)
- **Issues:** [github.com/icodehq/icode-dive/issues](https://github.com/icodehq/icode-dive/issues)
- **License:** Apache-2.0 — see [LICENSE](LICENSE)
- **Third-party notices:** [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
- **Security / privacy:** open an issue with the `security` label for concerns; do not paste API keys or private screen contents.

## Non-goals

- Replacing APIs. If reliable API access exists, it is faster, cheaper and safer.
- Bypassing quotas, reverse-engineering closed services or reusing private OAuth tokens.
- Unattended execution of high-risk or irreversible actions.
- Being a general-purpose "AI employee" before reliability and safety are proven.

## License

Apache-2.0. See [LICENSE](LICENSE). Third-party components are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
