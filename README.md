<p align="center">
  <img src="assets/logo/opensky-banner.png" alt="OpenSky — the open-source, local-first computer-use runtime" width="100%">
</p>

# OpenSky

**OpenAI Skydive is closed, macOS-only, cloud-only and tied to a ChatGPT plan.
OpenSky is the open-source alternative: local-first, cross-platform and safe by default.**

OpenSky started right after OpenAI Skydive's launch. We are building a
computer-use runtime that turns a spoken or typed goal into completed desktop
actions — on Windows first, with local models, explicit permissions and an
agent-native CLI.

**Status:** early development — Phase 3C. The Go sidecar runtime, Windows
desktop bridge, evaluation harness, Electron UI shell, push-to-talk voice
input, managed local whisper.cpp speech-to-text, floating Dive Bar, on-demand
Console workspace, Dive Overlay, target-anchored Confirm Pill, first-run
Onboarding, dry-run preview and history replay, tray and Windows x64 NSIS
installer packaging are in place. There is no signed public release yet.

## Why OpenSky?

Skydive proved one thing: people want to tell the computer what to do and watch
it get done. OpenSky is an open-source attempt to make that idea practical.
Our design targets:

- **Local-first** — local models (Ollama / vLLM / LM Studio and other
  OpenAI-compatible or Anthropic-compatible endpoints) are a primary path, not
  an afterthought; cloud providers are opt-in.
- **Cross-platform** — Windows first, then Linux and macOS.
- **Safe by default** — active-window capture, change detection, dry-run,
  review approval for side-effect actions, loop guards, local audit log and a
  global stop.
- **Agent-native** — CLI and a JSON-RPC sidecar that other clients can drive.
- **Measured, not hyped** — we publish the test setup and raw results behind
  every performance or success-rate claim.

## Architecture

Electron is a pure UI shell. All logic lives in a single Go sidecar process.

```text
Screen + voice/text
        │
        ▼
Electron UI shell  ── React renderer: Dive Bar (floating command/status),
        │             on-demand Console workspace (task sidebar, live/history
        │             detail, frame preview, approvals, grouped settings),
        │             Dive Overlay, Confirm Pill, tray
        │  JSON-RPC 2.0 over NDJSON stdio (Electron main ↔ sidecar)
        ▼
Go sidecar
  ├─ harness loop        plan → tool call → policy gate → execute → observe
  ├─ model client        mock + OpenAI-compatible Chat Completions and
  │                      Anthropic-compatible Messages streaming clients
  ├─ tools               observe, observe_region, wait_for_change, plan, mark,
  │                      click, type, press, scroll, drag, open_url, open_app,
  │                      done, fail
  ├─ policy & approvals  dry-run / review / auto, per-action limits, timeouts
  ├─ desktop bridge      Windows GDI capture, DWM bounds, SendInput, DPI mapping
  └─ run storage         per-run run.json metadata, journal.jsonl and JPEG frames
```

Each loop step observes the active window, compares a small thumbnail against
the previous frame to detect change, keeps only the latest frame in model
context, and reports every decision and action as a structured event.

Voice input is a separate path: the Electron renderer captures 16 kHz mono
PCM16 frames with an AudioWorklet, streams them to the Go sidecar
(`voice.start` / `voice.pcm` / `voice.stop` / `voice.cancel`), and the sidecar
trims silence with an energy VAD, encodes a WAV, and transcribes it. The
built-in `local-whisper` provider manages a local `whisper-server` child
process (pinned whisper.cpp release on Windows, source build via cmake on
Linux/macOS); an external `openai-compatible` STT endpoint is still available.
The resulting transcript is emitted back to the UI and submitted as task text;
the planning model only receives text and screenshots. On Windows a global
keyboard hook provides hold-to-talk (`Ctrl+Shift+Space`) and double-`Esc`
emergency stop.

Platform-specific code lives behind adapters (`internal/desktop/windows`,
`voice/ptt_windows.go`, Electron `platform.ts`), while the harness, voice
session, STT client, VAD, UI, and RPC layers are platform-neutral.

## What works today

- **Go sidecar runtime** — plan/act/observe loop, structured events, tool
  registry, review approvals with single-use request IDs, dry-run/auto modes,
  action limits and rate limits, no-change/repeat-call/repeat-click loop
  guards, context budget and compaction, per-run journals and frames.
- **Windows desktop bridge** — active-window capture, Per-Monitor DPI aware
  coordinate mapping, mouse/keyboard/scroll/drag input, URL/app launching.
- **Model providers** — deterministic mock model, streaming
  OpenAI-compatible Chat Completions client, and streaming
  Anthropic-compatible Messages client (text, tool calls, and latest frame as
  image input). Provider, base URL, model, and auth scheme are configuration,
  not hardcoded vendors; `model.check` reports connectivity and known vision
  capability.
- **Evaluation harness** — `dive-eval` plus a Win32 fixture app and 10 fixed
  tasks covering clicks, typing, lists, scroll, drag, replace, guard and
  failure paths.
- **Electron desktop shell** — sidecar lifecycle management, JSON-RPC bridge,
  floating Dive Bar (typing, push-to-talk, run state, stop, result summary;
  click-through while working and excluded from screen captures),
  unified Console workspace with fallback approval cards, inline Dive Bar
  approvals (Allow/Deny with a readable action summary, no forced Console
  popup), a target-anchored Confirm Pill and native focus release back to the
  target window before the task resumes.
- **Console & History workspace** — sidebar with task search, Today / Yesterday
  / Earlier grouping, a pinned current task and saved history; shared live and
  history detail with readable steps, frame strip, plan, Copy log, Copy JSONL,
  Open run folder and inline Clear history confirmation. Closing Console no
  longer loses the current workspace, and there are no nested History or
  Settings modals.
- **Grouped Settings** — sidebar sections for General, Model & Protocol, Voice,
  Approval & Safety, Desktop & Bridge, Shortcuts, Privacy & Logs and About;
  field-level environment-variable locks, dirty-section indicators, inline
  Check model, Discard/Save with Saving → Restarting runtime → Saved progress,
  and a live screen-capture protection toggle.
- **Dive Bar, Console and tray** — single-instance lock, close-to-tray with
  tray menu (Show Dive Bar / Open Console / Stop / Quit), and persistent
  `settings.json` with sidecar restart.
- **Readable task steps** — sidecar events are aggregated into human steps
  (`Looked at the screen`, `Clicked`, `Typed "..."`, `Finished — ...`) with
  status, per-step duration, approval wait time, expandable input/result/raw
  events and step-linked frame previews in both live and history views.
- **Dive Overlay** — a per-display transparent click-through overlay draws
  target rings, drag lines and model `mark` labels for the action being
  performed; it never takes focus, is excluded from screen capture, and hides
  while Console is open.
- **Confirm Pill** — approvals for coordinate-bearing actions appear next to
  the target (below it, or above when space is tight) with a countdown ring,
  hover-to-pause, Deny/Allow buttons, `Return`/`Esc` when focused, automatic
  denial on timeout and focus release back to the target; actions without a
  target anchor stay in the Dive Bar approval card. The Pill is excluded from
  screen capture and hides while Console is open.
- **Push-to-talk voice input** — AudioWorklet capture, VAD/WAV trimming,
  pluggable STT (`mock`, `local-whisper`, or `openai-compatible`), transcript
  auto-submit, global `Ctrl+Shift+Space` hold-to-talk and `Esc × 2` stop.
- **Local whisper.cpp STT** — sidecar-managed `whisper-server` child process
  with background model loading, health checks, startup timeout, stderr error
  reporting and clean shutdown; cross-platform fetch script with pinned
  versions and SHA256 verification.
- **First-run Onboarding** — a compact 520×600 setup window walks through
  connecting the model (inline connection check), runtime / screen capture /
  microphone checks, a push-to-talk voice test with a text-only fallback,
  approval policy selection and a final summary before starting the Dive Bar
  and tray. Completion is persisted in `settings.json`; Settings → General can
  reopen the setup guide. Development and E2E runs can set
  `ICODE_DIVE_SKIP_ONBOARDING=1`.
- **Dry-run Preview & Replay** — Onboarding’s Safety step can run a live
  dry-run preview: the setup window hides, the foreground window is observed
  once, and side-effecting tools are planned on the target overlay without
  approval prompts, execution, or history files. Past runs in Console include
  **Replay dry-run**, a renderer-only step-by-step playback with Pause/Resume/
  Stop and frame-local target highlights that never executes actions or creates
  new run history.
- **Windows packaging** — electron-builder NSIS installer for Windows x64
  bundles the Go sidecar, whisper.cpp runtime + base model, app icon, `LICENSE`
  and `THIRD_PARTY_NOTICES.md`. `ICODE_DIVE_SMOKE=1` runs a packaged smoke
  (sidecar ping, bundled whisper discovery, Dive Bar render and screenshot)
  before the installer artifact is uploaded by CI. Unsigned builds are
  produced by default; `WINDOWS_CSC_LINK` / `WINDOWS_CSC_KEY_PASSWORD` enable
  signing and Authenticode verification.

Next: advanced interaction polish, signed public release and update metadata,
real-model evaluation, and native Linux/macOS desktop bridges and
push-to-talk hooks.

## Repository layout

```text
sidecar/     Go runtime, Windows bridge, tools, policy, eval and fixture app
desktop/     Electron + React + TypeScript UI shell and electron-builder packaging
tests/tasks/ Fixed evaluation task definitions
assets/      Logo and branding assets
```

## Development

Requirements: Go 1.26+, Node.js 24+ (Windows or WSL2 for the Windows target).

```bash
# Sidecar tests and cross-build for Windows
cd sidecar
go test ./...
GOOS=windows GOARCH=amd64 go build -o bin/icode-dive-sidecar.exe ./cmd/sidecar

# Desktop shell
cd ../desktop
npm install
npm run typecheck
npm run build
npm start

# Windows x64 NSIS installer + packaged smoke (requires Go on PATH and whisper assets)
node ../sidecar/scripts/fetch-whisper.mjs --platform win32-x64 --model base
npm run package -- --platform win --arch x64
# Outputs: release/iCode-Dive-<version>-win-x64-setup.exe, release/smoke-bar.png
# From WSL without Windows Go, cross-build the sidecar first and add --skip-build:
#   GOOS=windows GOARCH=amd64 go build -o sidecar/bin/icode-dive-sidecar.exe ./cmd/sidecar
#   npm run package -- --platform win --arch x64 --skip-build
```

### CI

`.github/workflows/ci.yml` runs on pushes to `master`, pull requests and manual
dispatches (and can be called by a future release workflow):

- **Sidecar** — Linux runs `go mod tidy -diff`, `gofmt`, `go vet`, `go test -race ./...`,
  `go build ./cmd/...` and cross-platform `go vet` for Windows, macOS and Linux
  arm64; Windows runs `go vet`, `go test` and `go build`; macOS runs both x64
  and arm64 with `-race`.
- **Desktop build** — Linux runs `npm ci`, `npm run typecheck` and `npm run build`
  and uploads the renderer/main output; a Windows job does the same, compiles
  `icode-dive-sidecar.exe` via `npm run build:sidecar`, verifies the full bundle
  and uploads it as an artifact.
- **Windows installer** — fetches/caches the pinned whisper.cpp base model and
  binaries, builds the NSIS installer via `npm run package`, runs the packaged
  smoke and uploads `windows-installer` (setup exe, blockmap, smoke screenshot).
  If `WINDOWS_CSC_LINK` is configured, the installer is signed and verified with
  Authenticode.
- **CI gate** — aggregates the required jobs so branch protection only needs
  one required status check.

`.github/workflows/release.yml` runs for `v*` tags or manual dispatch of an
existing tag: it checks that the tag matches `desktop/package.json`, calls
`ci.yml` via `workflow_call`, downloads the installer artifact and publishes a
GitHub Release (marked prerelease for hyphenated versions).

Dependabot checks npm (`desktop`), Go (`sidecar`) and GitHub Actions weekly.
The Windows desktop E2E suites currently live outside the repository and need
an interactive desktop, so they are not part of CI yet.

Model configuration (two generic streaming protocols):

```bash
# OpenAI-compatible Chat Completions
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
- For local development, copy `desktop/.env.example` to `desktop/.env.local` (gitignored); Electron loads it in dev mode only.
- Dive Bar, Console, Dive Overlay and Confirm Pill are content-protected by default so they stay out of model screenshots and screen capture. Toggle this in **Settings → Privacy & Logs**, or set `ICODE_DIVE_DISABLE_CONTENT_PROTECTION=1` when launching for demos over remote desktop or screen sharing; the default is protected. The Onboarding window is not content-protected so first-run setup remains visible over remote desktop.
- First-run Onboarding appears for fresh profiles until completed. For development or automated E2E runs with fresh profiles, set `ICODE_DIVE_SKIP_ONBOARDING=1`; the packaged smoke bypasses onboarding automatically.
- The Runtime panel includes a **Check model** button backed by the `model.check` RPC.
- The **Settings** workspace persists non-secret settings to `userData/settings.json` and restarts the sidecar on save; environment variables still take precedence and appear as locked fields. The **Tasks** sidebar lists live and saved runs from the sidecar data directory, with search, date grouping and Clear history.

Local voice transcription with the managed whisper.cpp provider:

```bash
# Windows x64: downloads the pinned whisper.cpp BLAS build + base model
# Linux/macOS: builds whisper-server from the pinned source tag with cmake
node sidecar/scripts/fetch-whisper.mjs --model base

# The desktop app auto-detects sidecar/bin/whisper/manifest.json and starts
# the sidecar with --stt-provider local-whisper. You can also run it manually:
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

## Non-goals

- Replacing APIs. If reliable API access exists, it is faster, cheaper and safer.
- Bypassing quotas, reverse-engineering closed services or reusing private OAuth
  tokens.
- Unattended execution of high-risk or irreversible actions.
- Being a general-purpose "AI employee" before reliability and safety are proven.

## Get involved

- Watch or star the repository to follow progress.
- Open an issue with a use case, an app you want supported, or a safety concern.
- Contributions and design feedback are welcome as the first prototype lands.

## License

Apache-2.0. See [LICENSE](LICENSE).
