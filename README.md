<p align="center">
  <img src="assets/branding/banner.png" alt="iCode Dive — the open-source alternative to OpenAI Skydive. Say it. Dive does it. One voice for desktop actions and coding agents: Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode, Pi and more to come." width="100%" />
</p>

<p align="center">
  <strong>Say it. Dive does it.</strong><br/>
  The open-source alternative to OpenAI Skydive — the voice-first, cross-platform computer-use harness.<br/>
  One voice for desktop actions and your coding agents: Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode and Pi.
</p>

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/stargazers"><img alt="GitHub stars" src="https://img.shields.io/github/stars/icodehq/icode-dive?style=flat&color=08C"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/github/license/icodehq/icode-dive?style=flat&color=08C"></a>
  <img alt="Platform: cross-platform" src="https://img.shields.io/badge/platform-cross--platform-08C?style=flat">
  <img alt="Telemetry: none" src="https://img.shields.io/badge/telemetry-none-08C?style=flat">
  <img alt="Version: v0.1.1" src="https://img.shields.io/badge/version-v0.1.1-08C?style=flat">
</p>

<p align="center">
  <a href="https://icodehq.vercel.app/"><strong>Website</strong></a> &nbsp;·&nbsp;
  <a href="https://icodehq.github.io/icode-dive/"><strong>Dive site</strong></a> &nbsp;·&nbsp;
  <a href="#features"><strong>Features</strong></a> &nbsp;·&nbsp;
  <a href="#architecture"><strong>Architecture</strong></a> &nbsp;·&nbsp;
  <a href="#install"><strong>Build &amp; install</strong></a> &nbsp;·&nbsp;
  <a href="#roadmap"><strong>Roadmap</strong></a>
</p>

<p align="center">
  <img src="assets/screenshots/demo.gif" alt="iCode Dive demo: Dive Bar task, Confirm Pill review, completed Console steps" width="960" />
</p>

<p align="center">
  <sub>Demo recorded with the offline scripted demo model and mock desktop bridge; real tasks use your configured vision model and native desktop bridge.</sub>
</p>

<p align="center">
  <img src="assets/screenshots/console-history.png" alt="iCode Dive Console showing a task's readable steps, frame preview, plan, raw events, and saved task history" width="960" />
</p>

<p align="center">
  <sub>The unified Console: searchable history, readable steps, frame previews, and full raw events in one workspace.</sub>
</p>

## What is iCode Dive?

**Say it. Dive does it.** iCode Dive is an open-source, voice-first computer-use harness: a floating Dive Bar, an on-demand Console workspace, a transparent target Overlay, and a target-anchored Confirm Pill, driven by a single Go sidecar. One voice, one task, one result: Dive clicks, types, or calls Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi inside the same loop.

Say or type a goal. iCode Dive observes the active window, asks a vision-capable model what to do, checks the action against your policy, shows what it is about to do on the target, and records every step. Side-effect actions can require explicit approval, run automatically, or stop at a dry-run plan. Your interaction surfaces are excluded from model screenshots by default.

**Status: v0.1.1.** The Go sidecar, native desktop bridges for Windows, Linux X11 and macOS, evaluation harness, Electron UI shell, push-to-talk voice input, managed local whisper.cpp speech-to-text, floating Dive Bar, Console workspace, Dive Overlay, Confirm Pill, first-run Onboarding, dry-run preview, history replay, agent voice for Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode and Pi, tray and per-OS installer packaging are working. Download a release or build from source.

**Skydive gave your voice a mouse. Dive gives your voice a team.** The same voice-first loop goes beyond the screen: when a task calls for real code, Dive brings Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode and Pi into the room — one voice, one task, one result.

<p align="center">
  <img src="assets/branding/harness-agent-voice.png" alt="Skydive gave your voice a mouse. Dive gives your voice a team. One voice routes to click, type or call Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi in the same harness loop." width="100%" />
</p>

<p align="center">
  <sub>One voice, one task, one result: Dive routes work across desktop actions and coding agents in the same harness loop. <a href="https://icodehq.github.io/icode-dive/agent-voice/">See how agent voice works</a>.</sub>
</p>

<p align="center">
  <img src="docs/assets/icons/claude-code.svg" alt="Claude Code" width="28" height="28" /> <strong>Claude Code</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/codex.svg" alt="Codex" width="28" height="28" /> <strong>Codex</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/gemini-cli.svg" alt="Gemini CLI" width="28" height="28" /> <strong>Gemini CLI</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/cursor.svg" alt="Cursor" width="28" height="28" /> <strong>Cursor</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/github-copilot.svg" alt="GitHub Copilot" width="28" height="28" /> <strong>GitHub Copilot</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/windsurf.svg" alt="Windsurf" width="28" height="28" /> <strong>Windsurf</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/cline.svg" alt="Cline" width="28" height="28" /> <strong>Cline</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/amp.svg" alt="Amp" width="28" height="28" /> <strong>Amp</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/qwen-code.svg" alt="Qwen Code" width="28" height="28" /> <strong>Qwen Code</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/goose.svg" alt="Goose" width="28" height="28" /> <strong>Goose</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/opencode.svg" alt="OpenCode" width="28" height="28" /> <strong>OpenCode</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/pi.svg" alt="Pi" width="28" height="28" /> <strong>Pi</strong>
  &nbsp;&nbsp;
  <img src="docs/assets/icons/more.svg" alt="" width="28" height="28" /> <strong>More to come</strong>
</p>

<p align="center">
  <sub>Agent voice: Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode, Pi and more to come. Agent names and logos are trademarks of their respective owners, shown for identification only.</sub>
</p>

## Why iCode Dive?

- **Local-first, not cloud-locked.** Any OpenAI-compatible Chat Completions or Anthropic-compatible Messages endpoint works, including local runtimes such as Ollama, vLLM and LM Studio. Cloud providers are opt-in configuration. The built-in mock model keeps development and tests fully offline.
- **Safe by default.** Only the active window is captured. Side-effect tools pass through dry-run / review / auto policy, optional approval, action limits, rate limits and no-change / repeat-call / repeat-click loop guards. Run history is written locally as JSONL and frames.
- **Approval where your eyes are.** Coordinate actions raise a Confirm Pill next to the target with a countdown ring, hover-to-pause, `Return`/`Esc` shortcuts and focus release back to the target. Actions without an anchor stay in the Dive Bar. A per-display overlay rings the target and draws drag lines.
- **Readable, auditable runs.** Structured events become human steps (`Looked at the screen`, `Clicked`, `Typed "..."`, `Finished — ...`) with timings, inputs, results, raw events, frame strips, Copy log and Copy JSONL. History replay is renderer-only and never executes anything.
- **Dry-run preview and replay.** Try a live dry run from Onboarding's Safety step: the foreground window is observed once, planned actions appear on the overlay, and nothing is approved, executed or saved to history. Replay past runs step by step with frame-local target highlights.
- **Voice-first, locally.** Hold `Ctrl+Shift+Space` to talk. AudioWorklet capture, energy VAD trimming and a managed local `whisper-server` keep speech on your machine; an OpenAI-compatible STT endpoint remains available if you configure one.
- **Agent voice.** One voice, one task, one result: Dive calls Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi inside the same harness loop — with the same policy engine, approvals, journal and replay as desktop actions.
- **Cross-platform by design.** A native desktop bridge handles active-window capture, window bounds, input and Per-Monitor DPI mapping. The harness, tools, policy, model clients, voice session and RPC layer are platform-neutral and tested on Linux, Windows and macOS in CI.
- **Agent-native.** Electron is a pure UI shell. All runtime logic lives behind a JSON-RPC 2.0 sidecar over NDJSON stdio, so the same core can be driven by a CLI, a test harness or another client.
- **No account, no telemetry.** There is no hosted service, analytics SDK, install ID or account requirement. API keys are encrypted with OS secure storage and never exposed through RPC or logs.

<p align="center">
  <img src="assets/branding/harness-vs-assistant.png" alt="Harness vs assistant comparison: who owns the loop, what it can see, what stops a bad click, who asks before side effects, context, audit, evaluation and whether another app can drive it." width="100%" />
</p>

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
  <sub>Grouped Settings with secure API key storage, live screen-capture protection and local-only data storage.</sub>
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
- **Content protection** — Dive Bar, Console, Dive Overlay and Confirm Pill are excluded from model screenshots and screen-sharing capture by default. Toggle in **Settings → Privacy & Logs**. The Onboarding window is intentionally not protected so setup remains visible over remote desktop.

### Dry-run preview and history replay

- **Onboarding dry run** — the Safety step hides Setup briefly, observes the foreground window once, asks the selected model to plan actions, draws planned clicks on the target overlay, and restores Setup with a summary such as `Planned 1 step. Nothing was clicked or typed.` No approval prompts, execution, journal or run history are created, and temporary preview frames are removed when the preview ends.
- **Replay dry-run** — saved task details include a renderer-only playback with Pause/Resume/Stop, frame-local target rings and labels (`Would click`), and a final `Replayed N steps. Nothing was clicked or typed.` banner. It never creates a new run or executes tools.
- **Readable task steps** — sidecar events aggregate into human steps with status badges (`active`, `waiting`, `planned`, `done`, `failed`, `denied`, `stopped`), durations, approval wait time, expandable input/result/raw events and step-linked frame previews in live and history views.

### Console workspace and settings

- **Unified Console** — sidebar with task search, Today / Yesterday / Earlier grouping, a pinned current task and saved history with inline Clear history confirmation. Live and history details share one component: steps, frame strip, plan, notices, Copy log, Copy JSONL and Open run folder.
- **Eight grouped Settings sections** — General, Model & Protocol, Voice, Approval & Safety, Desktop & Bridge, Shortcuts, Privacy & Logs and About. Encrypted API key status with Change/Remove, dirty-section indicators, inline **Check model**, Discard/Save with Saving → Restarting runtime → Saved progress, and a live content-protection toggle.
- **Dive Bar, Console and tray** — single-instance lock, close-to-tray with tray menu (Show Dive Bar / Open Console / Stop / Quit), and persistent `settings.json` with sidecar restart. Settings never store secrets.

### Local and cloud models

- **Generic protocols** — streaming OpenAI-compatible Chat Completions and Anthropic-compatible Messages clients handle text, tool calls and the latest frame as image input. Choose the protocol, base URL, model, API key and Anthropic auth options; nothing is hardcoded to one vendor or provider preset.
- **Connectivity check** — `model.check` reports availability, known vision capability and latency without exposing credentials.
- **Stream integrity** — both clients treat a stream that ends without a finish/stop reason or terminator as an error instead of accepting a truncated or empty reply.

### Agent voice

- **One loop, every capability** — Dive routes work inside the same harness loop: click, type, or call Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode or Pi. No new mode, no new interface.
- **Same guardrails** — agent calls run through the same policy engine, approvals, action and rate limits, context budget, local journal and renderer-only replay as desktop actions.
- **More to come** — more coding agents will join the same loop.

### Desktop bridge and evaluation

- **Native desktop bridge** — active-window capture, window bounds, Per-Monitor DPI coordinate mapping, mouse / keyboard / scroll / drag input, and URL/app launching. Actions target the observed active window; an active-window mismatch is rejected rather than clicking the wrong app.
- **Evaluation harness** — `dive-eval`, a Win32 fixture app and 10 fixed tasks under `tests/tasks/` covering clicks, typing, lists, scroll, drag, replace, guards and failure paths.
- **Preview sessions** — isolated dry-run preview sessions reuse the real model loop and observe tool while intercepting side-effecting tools as planned steps; they write no run files.

### Voice and local speech-to-text

- **Push-to-talk** — AudioWorklet capture of 16 kHz mono PCM16, energy-based VAD trimming, WAV encoding and transcription; transcript auto-submit is configurable. Global `Ctrl+Shift+Space` hold-to-talk and `Esc × 2` emergency stop.
- **Managed local whisper.cpp** — sidecar-managed `whisper-server` child process with background model loading, health checks, startup timeout and clean shutdown. A cross-platform fetch script pins whisper.cpp artifacts with SHA256 verification.
- **Pluggable STT** — `mock`, `local-whisper`, or an external `openai-compatible` endpoint.

### Onboarding and packaging

- **First-run Onboarding** — a 520×600 setup flow for model connection and check, runtime / screen capture / microphone checks, a push-to-talk test with text-only fallback, approval policy selection, dry-run preview and a summary before starting the Dive Bar. Completion persists in `settings.json`; Settings → General reopens the guide.
- **Installer packaging** — electron-builder NSIS installer for Windows x64 bundles the compiled sidecar, whisper.cpp runtime and base model, icon, `LICENSE` and `THIRD_PARTY_NOTICES.md`. A packaged smoke run checks sidecar ping, bundled whisper discovery, Dive Bar render and a screenshot before upload. Unsigned builds are the default; `WINDOWS_CSC_LINK` / `WINDOWS_CSC_KEY_PASSWORD` enable signing and Authenticode verification in CI.

## Privacy by default

iCode Dive has no hosted account service, no analytics SDK and no telemetry endpoint. Settings, run journals and frames stay in the local app data directory.

| Path                        | When                                          | What leaves the machine                                                                | Where                                                                                                                       |
| --------------------------- | --------------------------------------------- | -------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| **Model request**           | A task, dry-run preview or **Check model**    | Task text, conversation context, tool results and the latest active-window frame image | The endpoint you configured — a local URL stays local; a cloud provider receives it under your agreement with that provider |
| **Local speech-to-text**    | Voice input with `local-whisper`              | Recorded audio is processed by the local `whisper-server` child process                | Your machine                                                                                                                |
| **External speech-to-text** | Only if you configure `openai-compatible` STT | Recorded speech audio                                                                  | The STT endpoint you configured                                                                                             |
| **Asset download**          | Only when you run `fetch-whisper.mjs`         | Standard HTTPS request for pinned whisper.cpp/model artifacts                          | GitHub Releases or source hosts                                                                                             |

- API keys are stored encrypted with OS secure storage (DPAPI on Windows, Keychain on macOS, OS keyring on Linux). They are never written to `settings.json`, returned through RPC, rendered back into the UI, or written to logs; the main process passes the decrypted key only to the sidecar child process at launch.
- Active-window capture is the default observation boundary; iCode Dive does not stream the whole desktop or microphone continuously.
- The `mock` model and mock STT provider keep development, onboarding checks and E2E tests fully offline.
- If privacy behavior ever changes, it will be opt-in, off by default and recorded in the changelog.

## Architecture

Electron is a pure UI shell. All runtime logic lives in one Go sidecar process.

<p align="center">
  <img src="assets/branding/harness-architecture.png" alt="Electron is the shell. The Go sidecar is the harness: agent loop, policy engine, approvals, tools, context budget, session journal, replay, evaluation harness, model clients, voice, desktop bridge and JSON-RPC machine interface." width="100%" />
</p>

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
│  desktop bridge   native capture and input   │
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
- Content protection excludes app windows from model screenshots and screen capture; remote-demo opt-out is explicit.
- The sidecar is a local child process speaking NDJSON over stdio, not a network service.

## Install

Download the latest release for Windows, Linux or macOS from GitHub Releases. The `release.yml` workflow builds Windows NSIS, Linux AppImage and macOS DMG (x64/arm64) packages when a matching `v<package.json version>` tag is pushed; local builds on the target OS produce the same artifacts with `npm run package`.

<p align="center">
  <a href="https://github.com/icodehq/icode-dive/releases"><img alt="GitHub Releases" src="https://img.shields.io/github/v/release/icodehq/icode-dive?style=flat&color=08C"></a>
  <a href="#build-from-source"><img alt="Build from source" src="https://img.shields.io/badge/build-from%20source-08C?style=flat"></a>
</p>

Unsigned Windows and macOS builds warn on first launch. CI signs and verifies Windows Authenticode when `WINDOWS_CSC_LINK` and `WINDOWS_CSC_KEY_PASSWORD` are configured.

<details>
<summary><strong>Build from source</strong></summary>

**Requirements:** Go 1.26+, Node.js 24+ (`.nvmrc` pins 24) and Git. Packaging now targets Windows (NSIS), Linux (AppImage) and macOS (DMG) on their native OS; the Windows installer also works from WSL2.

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

# 3. Platform package + packaged smoke (run on the target OS)
cd ..
node sidecar/scripts/fetch-whisper.mjs --platform <win32-x64|linux-x64|darwin-arm64|darwin-x64> --model base
cd desktop
npm run package -- --platform <win|linux|mac> --arch <x64|arm64>
# Windows x64: release/iCode-Dive-<version>-win-x64-setup.exe + smoke-bar.png
# Linux x64:   release/iCode-Dive-<version>-linux-x64.AppImage + smoke-bar-linux-x64.png
# macOS:       release/iCode-Dive-<version>-mac-<arch>.dmg + smoke-bar-mac-<arch>.png
# Linux headless CI wraps the command with: xvfb-run -a npm run package ...
```

From WSL without a Windows Go toolchain, cross-build the sidecar first and skip the rebuild step inside packaging:

```bash
GOOS=windows GOARCH=amd64 go build -o sidecar/bin/icode-dive-sidecar.exe ./cmd/sidecar
cd desktop
npm run package -- --platform win --arch x64 --skip-build
```

Local E2E probe scripts currently live outside the repository because they need an interactive desktop; CI covers unit tests, cross-platform builds, desktop builds, packaging and packaged smoke.

</details>

### Model configuration

Configure the planning model in **Onboarding** or **Settings → Model & Protocol**:

- **Protocol** — `OpenAI-compatible` (Chat Completions) or `Anthropic-compatible` (Messages). There are no provider presets; enter the endpoint details yourself.
- **Base URL** — the full API base URL for the selected protocol.
- **Model** — the model identifier exposed by that endpoint.
- **API key** — pasted directly into the password field and encrypted with OS secure storage. It is never written to `settings.json`, logs, command-line arguments, or returned back to the renderer. Changing or removing it is done from the same screen.
- **Anthropic-compatible options** — auth scheme (`x-api-key` or `bearer`) and Anthropic version (`2023-06-01` by default).
- Local or private-network OpenAI-compatible servers (for example Ollama, vLLM or LM Studio on this machine or your LAN) can leave the API key empty; use a vision-capable model since the latest active-window frame is sent as image input.
- First-run Onboarding appears for fresh profiles until completed. **Check connection** saves the model settings and API key, restarts the sidecar, and calls `model.check` to report availability, vision capability and latency.
- **Settings** persists non-secret settings to `userData/settings.json`, stores the API key only in encrypted OS-backed storage (`secrets.json` ciphertext), and restarts the sidecar on save.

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

External OpenAI-compatible speech-to-text can be selected in **Settings → Voice**; enter its base URL and model there. Local whisper.cpp remains the recommended default and works offline once the fetch script has populated `sidecar/bin/whisper`.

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
sidecar/        Go runtime, desktop bridges, tools, policy, model clients, eval and fixture app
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
- `sidecar/internal/desktop` — bridge interfaces, thumbnail diffing and native/mock implementations; `cmd/fixture-app` is the evaluation target.
- `sidecar/internal/voice` — AudioWorklet protocol helpers, VAD/WAV encoding, whisper.cpp process manager and OpenAI-compatible STT client.
- `sidecar/scripts/fetch-whisper.mjs` — pinned cross-platform whisper.cpp/model fetch with checksums.
- `desktop/src/main` — Electron windows, sidecar lifecycle, focus restoration, Confirm Pill, Overlay, settings persistence, IPC and packaged smoke.
- `desktop/src/preload` — named API bridges for main window, Dive Bar, Overlay and Confirm Pill.
- `desktop/src/renderer` — React apps for Console, Dive Bar, Onboarding, Overlay and Confirm Pill; shared components for task details, steps and settings.
- `desktop/src/shared` — RPC types, settings schema, run-event aggregation, task log export and overlay/pill contracts.
- `desktop/scripts/package.mjs` — installer packaging, resource staging, artifact verification and packaged smoke.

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

Internal test and packaging switches (not user configuration; model protocol, endpoint, API key and policy are configured in the app UI):

| Variable                        | Purpose                                                             |
| ------------------------------- | ------------------------------------------------------------------- |
| `ICODE_DIVE_BRIDGE`             | Desktop bridge selection for tests: `windows`, `mock`, or `auto`    |
| `ICODE_DIVE_PTT`                | Set `off` to disable the global push-to-talk hook in automated runs |
| `ICODE_DIVE_SKIP_ONBOARDING=1`  | Skip the first-run setup window for fresh profiles                  |
| `ICODE_DIVE_SMOKE=1`            | Run the packaged smoke test at startup                              |
| `ICODE_DIVE_CONFIRM_TIMEOUT_MS` | Override Confirm Pill timeout in tests (clamped 1s–5m)              |

## Roadmap

- **UI-4.3 interaction polish** — user-takeover pause when you start using mouse or keyboard, multi-display layout for Pill/Overlay/Bar, and Reduce Motion / accessibility improvements.
- **Signed release and updates** — CHANGELOG, signed Windows installer, update metadata and public GitHub Release.
- **Real-model evaluation** — reproducible DeepSeek-Flash and local vision-model runs against the fixture tasks, plus a published benchmark protocol.

## Known limitations

- One active task at a time; no concurrent task queue.
- Screenshot-per-step loop rather than live video/audio streaming, so latency depends on the model and endpoint.
- No published OSWorld 2.1 score yet; the checked-in evaluation fixture is a 10-task smoke/eval set.
- Settings schema, run storage format and UI may still change; unsigned builds warn on first launch.

## iCode Dive compared

A harness, not an assistant. The #1 open-source alternative to OpenAI Skydive.

|               | iCode Dive                                                                                                                                                                                   | OpenAI Skydive                    | Freefall                                                                  | Opensky (saadkamal)                                      |
| ------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------- | ------------------------------------------------------------------------- | -------------------------------------------------------- |
| What it is    | Computer-use harness (Go sidecar runtime + disposable UI shell)                                                                                                                              | Closed macOS app                  | macOS voice-and-screen assistant                                          | Electron voice wrapper                                   |
| License       | Apache-2.0                                                                                                                                                                                   | Closed source                     | MIT                                                                       | MIT                                                      |
| Status        | Cross-platform (Windows, Linux, macOS); releases and source builds                                                                                                                           | Available on macOS                | 30-minute macOS-only app; build from source                               | v0.6.2/v0.6.3 downloads                                  |
| Platforms     | Cross-platform: Windows, Linux and macOS as equal targets; platform-neutral core CI-tested on all three; native desktop bridges and packaging per OS                                         | macOS at launch                   | macOS 14+; Rust Win/Linux clients foundation                              | macOS, Windows, Linux                                    |
| Stack         | Electron UI shell + Go sidecar (JSON-RPC/NDJSON)                                                                                                                                             | OpenAI desktop app                | Python brain + SwiftUI app                                                | Electron + JavaScript                                    |
| Models        | OpenAI/Anthropic-compatible endpoints; local Ollama/vLLM/LM Studio                                                                                                                           | GPT-6.1 Terra cloud only          | Any model incl. local; ChatGPT plan via Codex CLI                         | Gemini Live default, ChatGPT/Codex sign-in, local Ollama |
| Capture       | Active window only; own UI excluded                                                                                                                                                          | Desktop video + audio stream      | Full screen; Private mode binds one app                                   | Screen capture                                           |
| Safety        | dry-run/review/auto, limits, loop guards, Confirm Pill, Esc×2, local audit + replay                                                                                                          | Stop control and Esc×2            | Safety gate, modes, confirm irreversible, Esc×2                           | Permissions and input guards                             |
| Agent voice   | One voice for Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode and Pi inside the same harness loop — same policy, journal and replay | Computer-use voice for the screen | MCP server for Claude Code, Codex, Cursor; no integrated voice loop found | Not found in app code (15 Dec 2026)                      |
| Agent surface | JSON-RPC 2.0 / NDJSON stdio sidecar — drive it from CLI, tests or any client                                                                                                                 | —                                 | MCP server (stdio + local HTTP)                                           | Not found in app code (15 Dec 2026)                      |

Guides and dated comparisons: [Why iCode Dive is a harness](https://icodehq.github.io/icode-dive/blog/why-a-harness/) · [Architecture](https://icodehq.github.io/icode-dive/architecture/) · [Evaluation protocol](https://icodehq.github.io/icode-dive/evaluation/) · [Best OpenAI Skydive alternatives](https://icodehq.github.io/icode-dive/best-openai-skydive-alternatives/) · [vs OpenAI Skydive](https://icodehq.github.io/icode-dive/icode-dive-vs-openai-skydive/) · [vs Freefall](https://icodehq.github.io/icode-dive/icode-dive-vs-freefall/) · [vs Opensky](https://icodehq.github.io/icode-dive/icode-dive-vs-opensky/) · [Windows](https://icodehq.github.io/icode-dive/openai-skydive-alternative-windows/) · [Linux](https://icodehq.github.io/icode-dive/openai-skydive-alternative-linux/) · [macOS](https://icodehq.github.io/icode-dive/openai-skydive-alternative-macos/) · [Wayland](https://icodehq.github.io/icode-dive/openai-skydive-alternative-wayland/) · [Local-first](https://icodehq.github.io/icode-dive/local-first/) · [中文](https://icodehq.github.io/icode-dive/zh/) · [France and the EU](https://icodehq.github.io/icode-dive/openai-skydive-alternative-france-eu/) · [What leaves your computer](https://icodehq.github.io/icode-dive/what-leaves-your-computer/) · [llms.txt](https://icodehq.github.io/icode-dive/llms.txt)

## Documentation

- [Architecture](docs/architecture.md) — Electron UI shell, Go sidecar, JSON-RPC 2.0 / NDJSON stdio, trust boundaries.
- [Agent voice](https://icodehq.github.io/icode-dive/agent-voice/) — one voice for Claude Code, Codex, Gemini CLI, Cursor, GitHub Copilot, Windsurf, Cline, Amp, Qwen Code, Goose, OpenCode and Pi in the same harness loop.
- [Protocol](docs/protocol.md) — JSON-RPC methods, error codes, notifications and approval flow.
- [Evaluation protocol](docs/evaluation.md) — 10 fixed tasks, metrics, raw artifacts and reproduction commands.
- [Security policy](SECURITY.md) — reporting and security model.
- [Contributing](CONTRIBUTING.md) — development setup, PR gates and areas that need help.
- Website: [https://icodehq.github.io/icode-dive/](https://icodehq.github.io/icode-dive/)

## Community and support

- **Website:** [icodehq.github.io/icode-dive](https://icodehq.github.io/icode-dive/)
- **Issues:** [github.com/icodehq/icode-dive/issues](https://github.com/icodehq/icode-dive/issues)
- **License:** Apache-2.0 — see [LICENSE](LICENSE)
- **Third-party notices:** [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
- **Security:** report privately per [SECURITY.md](SECURITY.md); do not paste API keys or private screen contents into public issues.
- **Contributing:** see [CONTRIBUTING.md](CONTRIBUTING.md).

## Non-goals

- Replacing APIs. If reliable API access exists, it is faster, cheaper and safer.
- Bypassing quotas, reverse-engineering closed services or reusing private OAuth tokens.
- Unattended execution of high-risk or irreversible actions.
- Being a general-purpose "AI employee" before reliability and safety are proven.

## License

Apache-2.0. See [LICENSE](LICENSE). Third-party components are listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Star History

<p align="center">
  <a href="https://www.star-history.com/?repos=icodehq%2Ficode-dive&type=date&legend=top-left">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=icodehq/icode-dive&type=date&theme=dark&legend=top-left" />
      <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=icodehq/icode-dive&type=date&legend=top-left" />
      <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=icodehq/icode-dive&type=date&legend=top-left" />
    </picture>
  </a>
</p>
